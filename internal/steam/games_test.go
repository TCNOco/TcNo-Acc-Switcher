package steam

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"TcNo-Acc-Switcher/internal/fsutil"
	"TcNo-Acc-Switcher/internal/paths"
)

func validSteamAppArrayJSON() []byte {
	return []byte(`{"730":"Counter-Strike 2","440":"Team Fortress 2"}`)
}

func TestSteamAppNameMapCacheExpired(t *testing.T) {
	dir := t.TempDir()
	paths.ResetForTest(dir)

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

	if steamAppNameMapCacheExpired() {
		t.Fatal("expected fresh cache not to be expired")
	}

	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(cachePath, old, old); err != nil {
		t.Fatal(err)
	}
	if !steamAppNameMapCacheExpired() {
		t.Fatal("expected old cache to be expired")
	}
}

// A decompressed payload over the format's cap has to error: the reader is
// bounded, so letting it through would parse a silently truncated array.
func TestDecompressSteamAppNameMapRejectsOversized(t *testing.T) {
	raw := validSteamAppArrayJSON()
	tiny := steamAppNameMapFormat{"json", len(raw) - 1, parseAppNameMapJSON}

	if _, err := decompressSteamAppNameMap(gzipForTest(t, raw), steamAppNameMapSource{codec: appNameMapCodecGzip, format: tiny}); err == nil {
		t.Fatal("expected the gzip rung to reject an oversized payload")
	}
	if _, err := decompressSteamAppNameMap(raw, steamAppNameMapSource{codec: appNameMapCodecPlain, format: tiny}); err == nil {
		t.Fatal("expected the plain rung to reject an oversized payload")
	}
}

func TestLookupCachedAppNamesReadsOnlyWhatIsAsked(t *testing.T) {
	writeAppNameCacheForTest(t)

	got, err := lookupCachedAppNames([]uint32{730})
	if err != nil {
		t.Fatal(err)
	}
	if got.name("730") != "Counter-Strike 2" || got.len() != 1 {
		t.Fatalf("lookup(730) = %q, %d entries", got.name("730"), got.len())
	}
	if n := steamAppNamesKnown(); n != 1 {
		t.Fatalf("remembered %d ids, want just the one asked for", n)
	}

	// A new id is read; an id the catalogue lacks is remembered as unknown, so it
	// does not force a read every time.
	got, err = lookupCachedAppNames([]uint32{730, 440, 999999})
	if err != nil {
		t.Fatal(err)
	}
	if got.name("440") != "Team Fortress 2" || got.name("999999") != "" {
		t.Fatalf("lookup: 440=%q 999999=%q", got.name("440"), got.name("999999"))
	}
	if n := steamAppNamesKnown(); n != 3 {
		t.Fatalf("remembered %d ids, want 3", n)
	}
}

func TestLookupCachedAppNamesFollowsTheFile(t *testing.T) {
	writeAppNameCacheForTest(t)
	if _, err := lookupCachedAppNames([]uint32{730}); err != nil {
		t.Fatal(err)
	}
	cachePath, err := appIdsUserPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := fsutil.WriteFileAtomic(cachePath, []byte(`{"730":"Counter-Strike Renamed"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// Coarse file times could leave the mod time unchanged; the size differs.
	got, err := lookupCachedAppNames([]uint32{730})
	if err != nil {
		t.Fatal(err)
	}
	if got.name("730") != "Counter-Strike Renamed" {
		t.Fatalf("a rewritten cache was not re-read: %q", got.name("730"))
	}
}

func TestLookupCachedAppNamesRejectsNamelessCache(t *testing.T) {
	writeAppNameCacheForTest(t)
	cachePath, err := appIdsUserPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := fsutil.WriteFileAtomic(cachePath, []byte(`{"730":"  "}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := lookupCachedAppNames([]uint32{730}); err == nil {
		t.Fatal("a cache with no names should be refused, so it is downloaded again")
	}
}

func writeManifest(t *testing.T, dir, appID, name string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "\"AppState\"\n{\n\t\"appid\"\t\t\"" + appID + "\"\n"
	if name != "" {
		body += "\t\"name\"\t\t\"" + name + "\"\n"
	}
	body += "\t\"installdir\"\t\t\"whatever\"\n}\n"
	path := filepath.Join(dir, "appmanifest_"+appID+".acf")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestInstalledAppIDsReadsManifestNames(t *testing.T) {
	root := t.TempDir()
	apps := filepath.Join(root, "steamapps")
	writeManifest(t, apps, "228980", "Steamworks Common Redistributables")
	writeManifest(t, apps, "730", "Counter-Strike 2")
	writeManifest(t, apps, "999999", "")

	got := installedAppIDs(root)
	if len(got) != 3 {
		t.Fatalf("expected 3 installed apps, got %d (%v)", len(got), got)
	}
	if got["228980"] != "Steamworks Common Redistributables" {
		t.Fatalf("manifest name not read: %q", got["228980"])
	}
	if got["999999"] != "" {
		t.Fatalf("nameless manifest should yield an empty name, got %q", got["999999"])
	}
}

// The manifest is preferred over the catalogue map because the map is built from
// store listings and goes stale the moment an app stops being sellable.
func TestNamedInstalledGamesPrefersManifestName(t *testing.T) {
	installed := map[string]string{
		"271590": "Grand Theft Auto V Legacy", // renamed after the map was built
		"730":    "",                          // no manifest name; map answers
		"584210": "",                          // neither source knows it
	}
	names := newAppNameCatalog(map[string]string{
		"271590": "Grand Theft Auto V",
		"730":    "Counter-Strike 2",
	})

	got := map[string]string{}
	for _, g := range namedInstalledGames(installed, names, nil) {
		got[g.AppID] = g.Name
	}
	if got["271590"] != "Grand Theft Auto V Legacy" {
		t.Fatalf("manifest name should win over the map: %q", got["271590"])
	}
	if got["730"] != "Counter-Strike 2" {
		t.Fatalf("map should fill in when the manifest has no name: %q", got["730"])
	}
	if got["584210"] != "App 584210" {
		t.Fatalf("unknown app should fall back to the id: %q", got["584210"])
	}
}

// A game installed in a second library folder must not blank the name read from
// the first.
func TestInstalledAppIDsKeepsNameAcrossLibraryFolders(t *testing.T) {
	root := t.TempDir()
	second := filepath.Join(t.TempDir(), "Library")
	apps := filepath.Join(root, "steamapps")
	if err := os.MkdirAll(apps, 0o755); err != nil {
		t.Fatal(err)
	}
	vdf := "\"libraryfolders\"\n{\n\t\"1\"\n\t{\n\t\t\"path\"\t\t\"" +
		strings.ReplaceAll(second, `\`, `\`) + "\"\n\t}\n}\n"
	if err := os.WriteFile(filepath.Join(apps, "libraryfolders.vdf"), []byte(vdf), 0o644); err != nil {
		t.Fatal(err)
	}
	writeManifest(t, apps, "440", "Team Fortress 2")
	writeManifest(t, filepath.Join(second, "steamapps"), "440", "")

	got := installedAppIDs(root)
	if got["440"] != "Team Fortress 2" {
		t.Fatalf("name lost to the nameless duplicate: %q", got["440"])
	}
}
