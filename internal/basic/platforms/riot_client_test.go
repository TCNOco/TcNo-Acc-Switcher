package platforms

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func startFakeRiotClient(t *testing.T, body string) string {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "riot" || pass != "s3cret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/chat/v1/me" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(t.TempDir(), "lockfile")
	if err := os.WriteFile(lock, []byte(fmt.Sprintf("Riot Client:1234:%s:s3cret:https", u.Port())), 0o600); err != nil {
		t.Fatal(err)
	}
	return lock
}

func TestRiotClientAPIValue(t *testing.T) {
	lock := startFakeRiotClient(t, `{"puuid":"ABC-123","icon":29,"game_name":"Lumi"}`)
	ctx := context.Background()

	got, err := RiotClientAPIValue(ctx, lock, "/chat/v1/me", "icon", "")
	if err != nil || got != "29" {
		t.Fatalf("got %q, %v", got, err)
	}
	if got, err := RiotClientAPIValue(ctx, lock, "chat/v1/me", "icon", "abc-123"); err != nil || got != "29" {
		t.Fatalf("matching puuid: got %q, %v", got, err)
	}
	if _, err := RiotClientAPIValue(ctx, lock, "/chat/v1/me", "icon", "someone-else"); err == nil {
		t.Fatal("expected error when signed in as another account")
	}
	if _, err := RiotClientAPIValue(ctx, lock, "/chat/v1/me", "missing", ""); err == nil {
		t.Fatal("expected error for missing field")
	}
	if _, err := RiotClientAPIValue(ctx, filepath.Join(t.TempDir(), "nope"), "/chat/v1/me", "icon", ""); err == nil {
		t.Fatal("expected error when the client is not running")
	}
}

func TestParseRiotLockfile(t *testing.T) {
	l, err := ParseRiotLockfile("Riot Client:9920:51234:pw:https\r\n")
	if err != nil || l.Port != 51234 || l.Password != "pw" || l.Protocol != "https" {
		t.Fatalf("got %+v, %v", l, err)
	}
	for _, bad := range []string{"", "a:b:c", "Riot Client:1:notaport:pw:https", "Riot Client:1:5:pw:ftp", "Riot Client:1:5::https"} {
		if _, err := ParseRiotLockfile(bad); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}
