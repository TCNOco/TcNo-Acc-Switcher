package steam

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"TcNo-Acc-Switcher/internal/fsutil"
	"TcNo-Acc-Switcher/internal/paths"
)

func TestAppNameCatalogLookup(t *testing.T) {
	c := newAppNameCatalog(map[string]string{"730": "Counter-Strike 2", "10": "Ten", "440": "", "not-an-id": "x"})
	cases := map[string]string{
		"730":   "Counter-Strike 2",
		"10":    "Ten",
		"440":   "",
		"0730":  "", // a map keyed "730" would miss this too
		"":      "",
		"-730":  "",
		"99999": "",
	}
	for id, want := range cases {
		if got := c.name(id); got != want {
			t.Errorf("name(%q) = %q, want %q", id, got, want)
		}
	}
	if c.len() != 3 {
		t.Fatalf("len = %d, want 3 (the non-numeric key is unreachable)", c.len())
	}
	var nilCatalog *appNameCatalog
	if nilCatalog.name("730") != "" || nilCatalog.len() != 0 || nilCatalog.looksValid() {
		t.Fatal("a nil catalogue must read as empty")
	}
}

// The streaming decoder replaced json.Unmarshal into a map, so it has to accept
// and resolve what that did.
func TestDecodeAppNameCatalogJSONMatchesMapUnmarshal(t *testing.T) {
	raw := []byte("{\"730\": \"Counter-Strike 2\", \"10\": \"Ten\", \"440\": null, \"name\": \"skipped\",\n" +
		"\"10\": \"Ten again\", \"570\": \"Dota \\u0032\", \"20\": \"bad \xff utf8\"}")
	c, err := decodeAppNameCatalogJSON(bytes.NewReader(raw), len(raw))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for id, want := range m {
		if id == "name" {
			continue
		}
		if got := c.name(id); got != want {
			t.Errorf("name(%q) = %q, map has %q", id, got, want)
		}
	}
	if c.len() != len(m)-1 {
		t.Fatalf("len = %d, want %d", c.len(), len(m)-1)
	}
}

func TestDecodeAppNameCatalogJSONRejects(t *testing.T) {
	for name, raw := range map[string]string{
		"array":         `["730"]`,
		"number value":  `{"730": 5}`,
		"truncated":     `{"730": "Counter`,
		"trailing data": `{"730": "Counter-Strike 2"} {}`,
		"empty input":   ``,
	} {
		if _, err := decodeAppNameCatalogJSON(strings.NewReader(raw), len(raw)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestAppNameCatalogJSONRoundTrip(t *testing.T) {
	want := map[string]string{"730": "Counter-Strike 2", "10": "Ten", "440": "", "570": `Quote " and <tag> & slash \`}
	raw := appendAppNameCatalogJSON(nil, newAppNameCatalog(want))
	var got map[string]string
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("written cache is not JSON an older build can read: %v\n%s", err, raw)
	}
	if len(got) != len(want) {
		t.Fatalf("got %d entries, want %d", len(got), len(want))
	}
	for id, name := range want {
		if got[id] != name {
			t.Errorf("%s: got %q, want %q", id, got[id], name)
		}
	}
	if string(appendAppNameCatalogJSON(nil, &appNameCatalog{})) != "{}" {
		t.Fatal("an empty catalogue should write {}")
	}
}

func writeAppNameCacheForTest(t *testing.T) {
	t.Helper()
	paths.ResetForTest(t.TempDir())
	resetSteamAppNameLookup()
	t.Cleanup(resetSteamAppNameLookup)
	cachePath, err := appIdsUserPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := fsutil.WriteFileAtomic(cachePath, validSteamAppArrayJSON(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The daily refresh runs in every install, Steam user or not, so it must leave
// the catalogue on disk, and a refresh must not leave names read from the old
// file behind.
func TestAppNameMapRefreshKeepsNoNamesInMemory(t *testing.T) {
	writeAppNameCacheForTest(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(validSteamAppArrayJSON())
	}))
	defer srv.Close()
	restore := steamAppNameMapSources
	steamAppNameMapSources = []steamAppNameMapSource{{url: srv.URL, codec: appNameMapCodecPlain, format: appNameMapFormatJSON}}
	t.Cleanup(func() { steamAppNameMapSources = restore })

	if err := downloadAndStoreAppNameMap(context.Background(), "startup-stale"); err != nil {
		t.Fatal(err)
	}
	if n := steamAppNamesKnown(); n != 0 {
		t.Fatalf("a background refresh read %d names into memory", n)
	}

	if _, err := lookupCachedAppNames([]uint32{730}); err != nil {
		t.Fatal(err)
	}
	if err := downloadAndStoreAppNameMap(context.Background(), "scheduled"); err != nil {
		t.Fatal(err)
	}
	if n := steamAppNamesKnown(); n != 0 {
		t.Fatalf("a refresh kept %d names read from the old file", n)
	}
}

func TestLookupAppNamesJSONMatchesFullDecode(t *testing.T) {
	raw := validSteamAppArrayJSON()
	full, err := decodeAppNameCatalogJSON(bytes.NewReader(raw), len(raw))
	if err != nil {
		t.Fatal(err)
	}
	want := map[uint32]struct{}{730: {}, 440: {}, 4294967295: {}}
	found, named, err := lookupAppNamesJSON(bytes.NewReader(raw), want)
	if err != nil {
		t.Fatal(err)
	}
	if !named {
		t.Fatal("named should be true for a catalogue with names")
	}
	for id := range want {
		key := strconv.FormatUint(uint64(id), 10)
		if found[id] != full.name(key) {
			t.Errorf("%d: lookup %q, full decode %q", id, found[id], full.name(key))
		}
	}
	if _, _, err := lookupAppNamesJSON(strings.NewReader(`{"730": 5}`), want); err == nil {
		t.Fatal("a non-string value should be an error, as in a full decode")
	}
}

func TestPreloadSteamAppNamesReadsNames(t *testing.T) {
	writeAppNameCacheForTest(t)
	restore := steamPreloadAppIDsFn
	steamPreloadAppIDsFn = func() []string { return []string{"730"} }
	t.Cleanup(func() { steamPreloadAppIDsFn = restore })

	preloadSteamAppNames()
	deadline := time.Now().Add(5 * time.Second)
	for steamAppNamesKnown() == 0 || steamAppNameMapPreloading.Load() {
		if time.Now().After(deadline) {
			t.Fatal("preload never read the names")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestReleaseSteamAppNamesDropsNamesUnlessPreloaded(t *testing.T) {
	writeAppNameCacheForTest(t)
	restore := steamAppNameMapIdleRelease
	steamAppNameMapIdleRelease = 20 * time.Millisecond
	restoreIDs := steamPreloadAppIDsFn
	steamPreloadAppIDsFn = func() []string { return []string{"730"} }
	t.Cleanup(func() {
		steamAppNameMapIdleRelease = restore
		steamPreloadAppIDsFn = restoreIDs
		cancelSteamAppNameMapRelease()
	})

	if _, err := lookupCachedAppNames([]uint32{730}); err != nil {
		t.Fatal(err)
	}
	// Leaving Steam and coming straight back keeps them.
	scheduleSteamAppNameMapRelease()
	preloadSteamAppNames()
	time.Sleep(80 * time.Millisecond)
	if steamAppNamesKnown() == 0 {
		t.Fatal("a preload after leaving Steam should cancel the release")
	}
	for steamAppNameMapPreloading.Load() {
		time.Sleep(5 * time.Millisecond)
	}

	scheduleSteamAppNameMapRelease()
	deadline := time.Now().Add(5 * time.Second)
	for steamAppNamesKnown() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("the names were never released")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
