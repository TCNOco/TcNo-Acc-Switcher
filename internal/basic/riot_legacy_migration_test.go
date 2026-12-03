package basic

import (
	"os"
	"path/filepath"
	"testing"

	"TcNo-Acc-Switcher/internal/platform"
	"TcNo-Acc-Switcher/internal/security"
)

func riotTestDescriptor(t *testing.T) platform.Descriptor {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "Platforms.json"))
	if err != nil {
		t.Fatal(err)
	}
	d, err := platform.ParseDescriptor(raw, "Riot Games")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func riotPrivateSettingsYAML(token string) string {
	return "psl:\n  authorization:\n    riot-client:\n      id_token: \"" + token + "\"\n"
}

// writeLegacyRiotCache recreates what the old catalog saved: Data and Config
// copied whole into folders named after single files, plus root Cookies/Sessions.
func writeLegacyRiotCache(t *testing.T, root, token string) {
	t.Helper()
	data := filepath.Join(root, "RiotClientPrivateSettings.yaml")
	mustWrite(t, filepath.Join(data, "RiotGamesPrivateSettings.yaml"), riotPrivateSettingsYAML(token))
	mustWrite(t, filepath.Join(data, "Cookies", "c"), "data-cookie")
	mustWrite(t, filepath.Join(root, "Cookies", "c"), "root-cookie")
	mustWrite(t, filepath.Join(root, "Sessions", "s"), "session")
	mustWrite(t, filepath.Join(root, "RiotClientSettings.yaml", "RiotClientSettings.yaml"), "install: {}\n")
	mustWrite(t, filepath.Join(root, "RiotClientSettings.yaml", "lockfile"), "Riot Client:1:2:pw:https")
	mustWrite(t, filepath.Join(root, "TcNoAccSwitcher-ID.instance"), "0123456789abcdef")
}

func TestRiotLegacyAccountsMigrateToPUUIDLayout(t *testing.T) {
	newFlowTestEnv(t)
	const pk = "Riot Games"
	d := riotTestDescriptor(t)

	// Two old accounts and one whose saved session never had a token.
	accounts := map[string]string{"0123456789abcdef": "Main", "fedcba9876543210": "Smurf", "aaaaaaaaaaaaaaaa": "Broken"}
	f := idsFile{IDs: accounts, LastUsed: map[string]string{"0123456789abcdef": "2026-01-01T00:00:00Z"}}
	normalizeTagMaps(&f)
	f.AccountTags["0123456789abcdef"] = []string{"tag1"}
	if err := writeIdsFile(pk, f); err != nil {
		t.Fatal(err)
	}
	if err := writeOrder(pk, []string{"fedcba9876543210", "0123456789abcdef"}); err != nil {
		t.Fatal(err)
	}
	mainDir, _ := accountCacheDir(pk, "Main")
	smurfDir, _ := accountCacheDir(pk, "Smurf")
	brokenDir, _ := accountCacheDir(pk, "Broken")
	writeLegacyRiotCache(t, mainDir, fakeJWT(t, `{"sub":"puuid-main"}`))
	writeLegacyRiotCache(t, smurfDir, fakeJWT(t, `{"sub":"puuid-smurf"}`))
	mustWrite(t, filepath.Join(brokenDir, "RiotClientPrivateSettings.yaml", "RiotGamesPrivateSettings.yaml"), "riot-login: {}\n")

	runLegacyLayoutMigration(d, pk, migrateLegacyRiotAccount)

	got, err := readIdsFile(pk)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"puuid-main": "Main", "puuid-smurf": "Smurf", "aaaaaaaaaaaaaaaa": "Broken"}
	if len(got.IDs) != len(want) {
		t.Fatalf("ids = %v", got.IDs)
	}
	for id, name := range want {
		if got.IDs[id] != name {
			t.Fatalf("ids = %v", got.IDs)
		}
	}
	if got.LastUsed["puuid-main"] == "" || len(got.AccountTags["puuid-main"]) != 1 {
		t.Fatalf("last used / tags not moved: %v %v", got.LastUsed, got.AccountTags)
	}
	if order, _ := readOrder(pk); len(order) != 2 || order[0] != "puuid-smurf" || order[1] != "puuid-main" {
		t.Fatalf("order = %v", order)
	}

	// New layout in place; legacy folders gone; root Cookies preferred over the Data copy.
	if s := mustRead(t, filepath.Join(mainDir, "Data", "RiotGamesPrivateSettings.yaml")); s == "" {
		t.Fatal("private settings not migrated")
	}
	if s := mustRead(t, filepath.Join(mainDir, "Data", "Cookies", "c")); s != "root-cookie" {
		t.Fatalf("cookies = %q", s)
	}
	mustRead(t, filepath.Join(mainDir, "Data", "Sessions", "s"))
	mustRead(t, filepath.Join(mainDir, "Config", "RiotClientSettings.yaml"))
	for _, stale := range []string{"RiotClientPrivateSettings.yaml", "RiotClientSettings.yaml", "Cookies", "TcNoAccSwitcher-ID.instance"} {
		if _, err := os.Stat(filepath.Join(mainDir, stale)); !os.IsNotExist(err) {
			t.Fatalf("%s still present: %v", stale, err)
		}
	}
	if _, err := os.Stat(filepath.Join(mainDir, "Config", "lockfile")); !os.IsNotExist(err) {
		t.Fatal("stale lockfile was migrated")
	}
	// The untouchable account is left as it was.
	if !isDir(filepath.Join(brokenDir, "RiotClientPrivateSettings.yaml")) {
		t.Fatal("broken account was modified")
	}

	// A second run is a no-op.
	runLegacyLayoutMigration(d, pk, migrateLegacyRiotAccount)
	if again, _ := readIDs(pk); again["puuid-main"] != "Main" || len(again) != 3 {
		t.Fatalf("second run changed ids: %v", again)
	}
}

func TestRiotLegacyMigrationReencryptsUnderPUUID(t *testing.T) {
	newFlowTestEnv(t)
	const pk = "Riot Games"
	d := riotTestDescriptor(t)
	if err := writeIdsFile(pk, idsFile{IDs: map[string]string{"0123456789abcdef": "Main"}}); err != nil {
		t.Fatal(err)
	}
	dir, _ := accountCacheDir(pk, "Main")
	writeLegacyRiotCache(t, dir, fakeJWT(t, `{"sub":"puuid-main"}`))

	// Turning encryption on packs the legacy folder into a blob under the old id.
	if err := security.SetAppPassword(benchVaultPassword); err != nil {
		t.Skipf("cannot set app password: %v", err)
	}
	if err := security.EnableSavedAccountEncryption(benchVaultPassword); err != nil {
		t.Skipf("cannot enable saved-account encryption: %v", err)
	}
	t.Cleanup(func() {
		_ = security.DisableSavedAccountEncryption(benchVaultPassword)
		_ = security.RemoveAppPassword(benchVaultPassword)
	})
	if !security.AccountBlobValid(pk, "0123456789abcdef") {
		t.Fatal("legacy blob missing after enabling encryption")
	}

	runLegacyLayoutMigration(d, pk, migrateLegacyRiotAccount)

	if ids, _ := readIDs(pk); ids["puuid-main"] != "Main" || len(ids) != 1 {
		t.Fatalf("ids = %v", ids)
	}
	if security.AccountBlobValid(pk, "0123456789abcdef") {
		t.Fatal("old blob still present")
	}
	restored, cleanup, err := security.AccountRestoreDir(pk, "puuid-main", "Main", dir)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	mustRead(t, filepath.Join(restored, "Data", "RiotGamesPrivateSettings.yaml"))
	mustRead(t, filepath.Join(restored, "Config", "RiotClientSettings.yaml"))
	if isDir(filepath.Join(restored, "RiotClientPrivateSettings.yaml")) {
		t.Fatal("legacy folder survived re-encryption")
	}
}

func TestRiotInterruptedMigrationOnlyRekeys(t *testing.T) {
	newFlowTestEnv(t)
	const pk = "Riot Games"
	d := riotTestDescriptor(t)
	if err := writeIdsFile(pk, idsFile{IDs: map[string]string{"0123456789abcdef": "Main"}}); err != nil {
		t.Fatal(err)
	}
	dir, _ := accountCacheDir(pk, "Main")
	// Files already moved, id not yet rewritten.
	mustWrite(t, filepath.Join(dir, "Data", "RiotGamesPrivateSettings.yaml"), riotPrivateSettingsYAML(fakeJWT(t, `{"sub":"puuid-main"}`)))

	runLegacyLayoutMigration(d, pk, migrateLegacyRiotAccount)

	if ids, _ := readIDs(pk); ids["puuid-main"] != "Main" || len(ids) != 1 {
		t.Fatalf("ids = %v", ids)
	}
}

func TestRiotMigrationSkipsAccountAlreadySavedUnderPUUID(t *testing.T) {
	newFlowTestEnv(t)
	const pk = "Riot Games"
	d := riotTestDescriptor(t)
	if err := writeIdsFile(pk, idsFile{IDs: map[string]string{"0123456789abcdef": "Old", "puuid-main": "New"}}); err != nil {
		t.Fatal(err)
	}
	dir, _ := accountCacheDir(pk, "Old")
	writeLegacyRiotCache(t, dir, fakeJWT(t, `{"sub":"puuid-main"}`))

	runLegacyLayoutMigration(d, pk, migrateLegacyRiotAccount)

	ids, _ := readIDs(pk)
	if ids["0123456789abcdef"] != "Old" || ids["puuid-main"] != "New" {
		t.Fatalf("ids = %v", ids)
	}
	if !isDir(filepath.Join(dir, "RiotClientPrivateSettings.yaml")) {
		t.Fatal("duplicate account was modified")
	}
}
