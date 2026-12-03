package basic

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"TcNo-Acc-Switcher/internal/platform"
	"TcNo-Acc-Switcher/internal/security"
)

// A legacyLayoutMigration upgrades one saved account whose cache predates a
// descriptor change. It returns the account's new unique id ("" to keep the
// old one) or errNotLegacyLayout when the account needs nothing.
type legacyLayoutMigration func(d platform.Descriptor, platformKey, uniqueID, accountName string) (string, error)

var errNotLegacyLayout = errors.New("account is not in a legacy layout")

var legacyLayoutMigrations = map[string]legacyLayoutMigration{
	"riot games": migrateLegacyRiotAccount,
}

var legacyLayoutMigrated sync.Map // lower-case platform key -> struct{}

// migrateLegacyAccountLayouts runs a platform's layout migration once per
// process, before anything reads or writes its saved accounts.
func migrateLegacyAccountLayouts(platformKey string) {
	key := strings.ToLower(strings.TrimSpace(platformKey))
	migrate, ok := legacyLayoutMigrations[key]
	if !ok {
		return
	}
	if _, done := legacyLayoutMigrated.Load(key); done {
		return
	}
	if security.RequireUnlocked() != nil {
		return // retried once the vault is unlocked
	}
	legacyLayoutMigrated.Store(key, struct{}{})

	d, _, err := readDescriptor(platformKey)
	if err != nil {
		slog.Warn("legacy layout migration: read descriptor failed", "platform", platformKey, "err", err)
		return
	}
	runLegacyLayoutMigration(d, platformKey, migrate)
}

func runLegacyLayoutMigration(d platform.Descriptor, platformKey string, migrate legacyLayoutMigration) {
	log := slog.Default().With("component", "legacy-layout-migration", "platform", platformKey)
	ids, err := readIDs(platformKey)
	if err != nil {
		log.Warn("read saved accounts failed", "err", err)
		return
	}
	for oldID, name := range ids {
		newID, err := migrate(d, platformKey, oldID, name)
		switch {
		case errors.Is(err, errNotLegacyLayout):
			continue
		case err != nil:
			log.Warn("account migration failed; it must be saved again", "account", name, "err", err)
			continue
		}
		if newID == "" || newID == oldID {
			log.Info("migrated account layout", "account", name)
			continue
		}
		if err := rekeyAccountID(platformKey, oldID, newID); err != nil {
			log.Warn("account id rekey failed", "account", name, "err", err)
			continue
		}
		if security.SavedAccountDataEncrypted() {
			if err := security.RemoveAccountCache(platformKey, oldID, name, ""); err != nil {
				log.Warn("remove superseded encrypted session failed", "account", name, "err", err)
			}
		}
		log.Info("migrated account layout and id", "account", name)
	}
}

// riotSessionFiles maps each current cache path to where older catalogs saved
// it. Older catalogs copied the Data and Config folders were copied whole into cache
// folders named "RiotClientPrivateSettings.yaml" and "RiotClientSettings.yaml",
// with Cookies and Sessions also saved at the root.
var riotSessionFiles = []struct {
	current string
	legacy  []string
}{
	{"Data/RiotGamesPrivateSettings.yaml", []string{"RiotClientPrivateSettings.yaml/RiotGamesPrivateSettings.yaml"}},
	{"Data/RiotClientPrivateSettings.yaml", []string{"RiotClientPrivateSettings.yaml/RiotClientPrivateSettings.yaml"}},
	{"Data/Cookies", []string{"Cookies", "RiotClientPrivateSettings.yaml/Cookies"}},
	{"Data/Sessions", []string{"Sessions", "RiotClientPrivateSettings.yaml/Sessions"}},
	{"Config/RiotClientSettings.yaml", []string{"RiotClientSettings.yaml/RiotClientSettings.yaml"}},
}

// migrateLegacyRiotAccount moves a Riot account saved with a generated id file
// to the per-file layout keyed by its PUUID. An account whose cache already uses
// the new layout but still has an old id (an interrupted migration) is rekeyed.
func migrateLegacyRiotAccount(d platform.Descriptor, platformKey, oldID, name string) (string, error) {
	if !isYAMLSelect(d.UniqueIdFile) {
		return "", errNotLegacyLayout
	}
	query, err := parseYAMLSelect(d.UniqueIdFile)
	if err != nil {
		return "", err
	}
	normalDir, err := accountCacheDir(platformKey, name)
	if err != nil {
		return "", err
	}
	src, cleanup, err := security.AccountRestoreDir(platformKey, oldID, name, normalDir)
	if err != nil {
		return "", err
	}
	defer cleanup()

	legacy := isDir(filepath.Join(src, "RiotClientPrivateSettings.yaml"))
	dataDir := filepath.Join(src, "Data")
	if legacy {
		dataDir = filepath.Join(src, "RiotClientPrivateSettings.yaml")
	}
	newID, err := selectYAMLValue(query, filepath.Join(dataDir, filepath.Base(query.filePath)))
	if err != nil {
		if !legacy && !isDir(filepath.Join(src, "Data")) {
			return "", errNotLegacyLayout
		}
		return "", fmt.Errorf("no signed-in session in the saved files: %w", err)
	}
	if strings.EqualFold(newID, oldID) {
		return "", errNotLegacyLayout
	}
	if ids, err := readIDs(platformKey); err == nil {
		if _, taken := ids[newID]; taken {
			return "", fmt.Errorf("this Riot account is already saved under a newer entry")
		}
	}
	if !legacy && !security.SavedAccountDataEncrypted() {
		return newID, nil // files already in place; only the id moves
	}

	save, err := security.BeginAccountSave(platformKey, newID, name, normalDir)
	if err != nil {
		return "", err
	}
	defer security.CleanupAccountSave(save)
	copied := 0
	for _, f := range riotSessionFiles {
		for _, rel := range append([]string{f.current}, f.legacy...) {
			from := filepath.Join(src, filepath.FromSlash(rel))
			st, err := os.Stat(from)
			if err != nil {
				continue
			}
			to := filepath.Join(save.DestRoot, filepath.FromSlash(f.current))
			if st.IsDir() {
				err = copyDir(from, to)
			} else if err = os.MkdirAll(filepath.Dir(to), 0o755); err == nil {
				err = copyFile(from, to)
			}
			if err != nil {
				return "", fmt.Errorf("copy %s: %w", rel, err)
			}
			copied++
			break
		}
	}
	if copied == 0 {
		return "", fmt.Errorf("no session files found")
	}
	if err := security.CommitAccountSave(save, normalDir); err != nil {
		return "", err
	}
	return newID, nil
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}
