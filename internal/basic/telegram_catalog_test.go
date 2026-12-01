package basic

import (
	"os"
	"path/filepath"
	"testing"

	"TcNo-Acc-Switcher/internal/platform"
)

// telegramFlowContext runs the shipped Telegram Desktop descriptor against a
// fake install folder. Telegram keeps tdata beside Telegram.exe for both the
// installer and the portable build, so %Platform_Folder% is the install folder.
func telegramFlowContext(t *testing.T, env *flowTestEnv) FlowContext {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "Platforms.json"))
	if err != nil {
		t.Fatal(err)
	}
	d, err := platform.ParseDescriptor(raw, "Telegram Desktop")
	if err != nil {
		t.Fatal(err)
	}
	return FlowContext{
		PlatformKey: "TestPlatform",
		Descriptor:  d,
		Settings:    platform.PlatformSettings{ClosingMethod: "none"},
		Folder:      env.instDir,
		PathCtx:     platform.PathTokenContext{PlatformFolder: env.instDir},
	}
}

// writeTelegramSession lays out tdata the way Telegram Desktop does: key_datas,
// one 16-hex folder plus its "s" file per account slot (D877F783D5D3EF8C is
// "data", A7FDF864FBC10B77 is "data#2"), and global files and caches that are
// not part of any login.
func writeTelegramSession(t *testing.T, tdata, account string, secondSlot bool) {
	t.Helper()
	mustWrite(t, filepath.Join(tdata, "key_datas"), "key-"+account)
	mustWrite(t, filepath.Join(tdata, "D877F783D5D3EF8Cs"), "map-"+account)
	mustWrite(t, filepath.Join(tdata, "D877F783D5D3EF8C", "maps"), "maps-"+account)
	mustWrite(t, filepath.Join(tdata, "D877F783D5D3EF8C", "configs"), "configs-"+account)
	if secondSlot {
		mustWrite(t, filepath.Join(tdata, "A7FDF864FBC10B77s"), "map2-"+account)
		mustWrite(t, filepath.Join(tdata, "A7FDF864FBC10B77", "maps"), "maps2-"+account)
	}
}

func TestTelegramCatalogSwapsOnlySessionState(t *testing.T) {
	env := newFlowTestEnv(t)
	fc := telegramFlowContext(t, env)
	tdata := filepath.Join(env.instDir, "tdata")

	shared := map[string]string{
		filepath.Join(tdata, "settingss"):                 "global settings",
		filepath.Join(tdata, "shortcuts-default.json"):    "{}",
		filepath.Join(tdata, "emoji", "set_0"):            "emoji",
		filepath.Join(tdata, "user_data", "cache", "0"):   "media cache",
		filepath.Join(tdata, "user_data#2", "cache", "0"): "media cache 2",
	}
	for path, content := range shared {
		mustWrite(t, path, content)
	}

	writeTelegramSession(t, tdata, "A", true)
	if err := saveCurrentAfterKill(FlowDeps{}, "AccountA", fc); err != nil {
		t.Fatalf("save AccountA: %v", err)
	}
	idA, err := ReadUniqueID(fc.PlatformKey, fc.Descriptor, env.instDir)
	if err != nil || idA == "" {
		t.Fatalf("AccountA id = %q, %v", idA, err)
	}

	cacheA := filepath.Join(env.cacheDir("AccountA"), "tdata")
	for _, name := range []string{"key_datas", "D877F783D5D3EF8Cs", "A7FDF864FBC10B77s", filepath.Join("D877F783D5D3EF8C", "maps"), filepath.Join("A7FDF864FBC10B77", "maps")} {
		if !pathExists(t, filepath.Join(cacheA, name)) {
			t.Errorf("saved session is missing %s", name)
		}
	}
	for _, name := range []string{"settingss", "shortcuts-default.json", "emoji", "user_data", "user_data#2"} {
		if pathExists(t, filepath.Join(cacheA, name)) {
			t.Errorf("saved session holds non-session entry %s", name)
		}
	}

	// Add New: the session goes, global settings and caches stay.
	if err := ClearCurrentLogin(FlowDeps{}, fc); err != nil {
		t.Fatalf("clear: %v", err)
	}
	for _, name := range []string{"key_datas", "D877F783D5D3EF8Cs", "D877F783D5D3EF8C", "A7FDF864FBC10B77s", "A7FDF864FBC10B77", "TcNoAccSwitcher-ID.instance"} {
		if pathExists(t, filepath.Join(tdata, name)) {
			t.Errorf("clear left session entry %s", name)
		}
	}
	for path, content := range shared {
		if got := mustRead(t, path); got != content {
			t.Errorf("clear changed %s to %q", path, got)
		}
	}

	writeTelegramSession(t, tdata, "B", false)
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
	for name, want := range map[string]string{
		"key_datas":         "key-A",
		"D877F783D5D3EF8Cs": "map-A",
		filepath.Join("D877F783D5D3EF8C", "maps"):    "maps-A",
		filepath.Join("D877F783D5D3EF8C", "configs"): "configs-A",
		"A7FDF864FBC10B77s":                          "map2-A",
		filepath.Join("A7FDF864FBC10B77", "maps"):    "maps2-A",
	} {
		if got := mustRead(t, filepath.Join(tdata, name)); got != want {
			t.Errorf("restored %s = %q, want %q", name, got, want)
		}
	}
	if got, err := ReadUniqueID(fc.PlatformKey, fc.Descriptor, env.instDir); err != nil || got != idA {
		t.Errorf("restored id = %q, %v; want %q", got, err, idA)
	}

	// Back to B, which has no second slot: A's second account must not linger.
	if err := ClearCurrentLogin(FlowDeps{}, fc); err != nil {
		t.Fatalf("clear before restore: %v", err)
	}
	if err := Login(FlowDeps{}, fc, "AccountB"); err != nil {
		t.Fatalf("Login AccountB: %v", err)
	}
	if got := mustRead(t, filepath.Join(tdata, "key_datas")); got != "key-B" {
		t.Errorf("restored key_datas = %q, want key-B", got)
	}
	for _, name := range []string{"A7FDF864FBC10B77s", "A7FDF864FBC10B77"} {
		if pathExists(t, filepath.Join(tdata, name)) {
			t.Errorf("AccountA's %s survived the swap to AccountB", name)
		}
	}
	for path, content := range shared {
		if got := mustRead(t, path); got != content {
			t.Errorf("swaps changed %s to %q", path, got)
		}
	}
}
