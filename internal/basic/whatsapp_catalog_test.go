package basic

import (
	"os"
	"path/filepath"
	"testing"

	"TcNo-Acc-Switcher/internal/platform"
)

// whatsappFlowContext runs the shipped WhatsApp (Microsoft Store) descriptor against a
// fake package folder. WhatsApp is a Store app, so its data lives under
// %LocalAppData%\Packages, which the test points at a temp directory.
func whatsappFlowContext(t *testing.T, env *flowTestEnv) (FlowContext, string) {
	t.Helper()
	localAppData := filepath.Join(env.instDir, "LocalAppData")
	t.Setenv("LocalAppData", localAppData)
	raw, err := os.ReadFile(filepath.Join("..", "..", "Platforms.json"))
	if err != nil {
		t.Fatal(err)
	}
	d, err := platform.ParseDescriptor(raw, "WhatsApp (Microsoft Store)")
	if err != nil {
		t.Fatal(err)
	}
	fc := FlowContext{
		PlatformKey: "TestPlatform",
		Descriptor:  d,
		Settings:    platform.PlatformSettings{ClosingMethod: "none"},
		Folder:      env.instDir,
		PathCtx:     platform.PathTokenContext{PlatformFolder: env.instDir},
	}
	return fc, filepath.Join(localAppData, "Packages", "5319275A.WhatsAppDesktop_cv1g1gvanyjgm")
}

// writeWhatsAppSession lays out one login the way WhatsApp Desktop does: the
// web.whatsapp.com IndexedDB and Local Storage in its WebView2 profile, the
// session.db index, and a per-account folder under LocalState\sessions named
// after a hash of the account.
func writeWhatsAppSession(t *testing.T, pkg, account, sessionHash string) {
	t.Helper()
	web := filepath.Join(pkg, "LocalCache", "EBWebView", "Default")
	mustWrite(t, filepath.Join(web, "IndexedDB", "https_web.whatsapp.com_0.indexeddb.leveldb", "000003.log"), "idb-"+account)
	mustWrite(t, filepath.Join(web, "Local Storage", "leveldb", "000003.log"), "ls-"+account)
	mustWrite(t, filepath.Join(web, "Network", "Cookies"), "cookies-"+account)
	state := filepath.Join(pkg, "LocalState")
	mustWrite(t, filepath.Join(state, "session.db"), "session-"+account)
	mustWrite(t, filepath.Join(state, "session.db-wal"), "wal-"+account)
	mustWrite(t, filepath.Join(state, "sessions", sessionHash, "genericStorage.db"), "generic-"+account)
}

func TestWhatsAppCatalogSwapsOnlySessionState(t *testing.T) {
	env := newFlowTestEnv(t)
	fc, pkg := whatsappFlowContext(t, env)
	state := filepath.Join(pkg, "LocalState")
	web := filepath.Join(pkg, "LocalCache", "EBWebView", "Default")

	shared := map[string]string{
		filepath.Join(state, "wa_voip_history.json"):                 "voip",
		filepath.Join(web, "Cache", "Cache_Data", "data_0"):          "http cache",
		filepath.Join(web, "Service Worker", "ScriptCache", "index"): "sw",
		filepath.Join(web, "Network", "Network Persistent State"):    "nps",
		filepath.Join(pkg, "LocalCache", "EBWebView", "Local State"): "os_crypt",
		filepath.Join(pkg, "Settings", "settings.dat"):               "app settings",
	}
	for path, content := range shared {
		mustWrite(t, path, content)
	}

	const hashA, hashB = "AAAA0F42DB182D2B63238FA254A4C4E381AF8023", "BBBB0F42DB182D2B63238FA254A4C4E381AF8023"
	writeWhatsAppSession(t, pkg, "A", hashA)
	if err := saveCurrentAfterKill(FlowDeps{}, "AccountA", fc); err != nil {
		t.Fatalf("save AccountA: %v", err)
	}
	idA, err := ReadUniqueID(fc.PlatformKey, fc.Descriptor, env.instDir)
	if err != nil || idA == "" {
		t.Fatalf("AccountA id = %q, %v", idA, err)
	}

	// Add New: the login goes, app settings and caches stay.
	if err := ClearCurrentLogin(FlowDeps{}, fc); err != nil {
		t.Fatalf("clear: %v", err)
	}
	for _, path := range []string{
		filepath.Join(web, "IndexedDB"),
		filepath.Join(web, "Local Storage"),
		filepath.Join(web, "Network", "Cookies"),
		filepath.Join(state, "session.db"),
		filepath.Join(state, "session.db-wal"),
		filepath.Join(state, "sessions"),
		filepath.Join(state, "TcNoAccSwitcher-ID.instance"),
	} {
		if pathExists(t, path) {
			t.Errorf("clear left session entry %s", path)
		}
	}
	for path, content := range shared {
		if got := mustRead(t, path); got != content {
			t.Errorf("clear changed %s to %q", path, got)
		}
	}

	writeWhatsAppSession(t, pkg, "B", hashB)
	if err := saveCurrentAfterKill(FlowDeps{}, "AccountB", fc); err != nil {
		t.Fatalf("save AccountB: %v", err)
	}

	// Swap back to A the way SwapTo does: clear, then restore.
	if err := ClearCurrentLogin(FlowDeps{}, fc); err != nil {
		t.Fatalf("clear before restore: %v", err)
	}
	if err := Login(FlowDeps{}, fc, "AccountA"); err != nil {
		t.Fatalf("Login AccountA: %v", err)
	}
	for path, want := range map[string]string{
		filepath.Join(web, "IndexedDB", "https_web.whatsapp.com_0.indexeddb.leveldb", "000003.log"): "idb-A",
		filepath.Join(web, "Local Storage", "leveldb", "000003.log"):                                "ls-A",
		filepath.Join(web, "Network", "Cookies"):                                                    "cookies-A",
		filepath.Join(state, "session.db"):                                                          "session-A",
		filepath.Join(state, "session.db-wal"):                                                      "wal-A",
		filepath.Join(state, "sessions", hashA, "genericStorage.db"):                                "generic-A",
	} {
		if got := mustRead(t, path); got != want {
			t.Errorf("restored %s = %q, want %q", path, got, want)
		}
	}
	if pathExists(t, filepath.Join(state, "sessions", hashB)) {
		t.Errorf("AccountB's session folder survived the swap to AccountA")
	}
	if got, err := ReadUniqueID(fc.PlatformKey, fc.Descriptor, env.instDir); err != nil || got != idA {
		t.Errorf("restored id = %q, %v; want %q", got, err, idA)
	}
	for path, content := range shared {
		if got := mustRead(t, path); got != content {
			t.Errorf("swaps changed %s to %q", path, got)
		}
	}
}
