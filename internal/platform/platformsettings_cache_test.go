package platform

import (
	"os"
	"path/filepath"
	"testing"

	"TcNo-Acc-Switcher/internal/paths"
)

// A read that fails because another process briefly holds the file must not be
// cached: the next load has to go back to disk. This is the case a switch hit
// when it read <Platform>Settings.json while a concurrent save was replacing it.
func TestLoadPlatformSettings_doesNotCacheReadFailure(t *testing.T) {
	exeDir := t.TempDir()
	ResetPathSingletonsForTest(exeDir)
	paths.ResetForTest(filepath.Join(exeDir, "TcNo Account Switcher"))

	const key = "Cache Read Failure"
	platformSettingsCacheMu.Lock()
	delete(platformSettingsCache, key)
	platformSettingsCacheMu.Unlock()
	t.Cleanup(func() {
		platformSettingsCacheMu.Lock()
		delete(platformSettingsCache, key)
		platformSettingsCacheMu.Unlock()
	})

	path, err := platformSettingsJSONPath(key)
	if err != nil {
		t.Fatal(err)
	}
	// A directory where the file should be makes the read itself fail, standing
	// in for a sharing violation that outlived the retries.
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPlatformSettings(key); err == nil {
		t.Fatal("expected a read error while the path is unreadable")
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"TrayAccNumber": 5}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadPlatformSettings(key)
	if err != nil {
		t.Fatalf("load after the file became readable: %v", err)
	}
	if s.TrayAccNumber != 5 {
		t.Fatalf("TrayAccNumber = %d, want 5 from disk", s.TrayAccNumber)
	}
}
