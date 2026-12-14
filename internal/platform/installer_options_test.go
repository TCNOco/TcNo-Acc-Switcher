package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func newInstallerOptionsTest(t *testing.T) string {
	t.Helper()
	setTestAppData(t)
	exeDir := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(exeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	return exeDir
}

func writeInstallerOptions(t *testing.T, exeDir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(exeDir, installerOptionsFileName), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// resetForLaunch clears the cached paths too, which ResetPathSingletonsForTest
// points at the portable folder: these tests need settings to land in %AppData%.
func resetForLaunch(exeDir string) {
	ResetPathSingletonsForTest(exeDir)
	resolvedUserDataMu.Lock()
	resolvedUserDataDir, resolvedExeDir, pathsInitialized = "", "", false
	resolvedUserDataMu.Unlock()
}

// launch goes through the same startup path as main, with nothing cached.
func launch(t *testing.T, exeDir string) AppSettings {
	t.Helper()
	resetForLaunch(exeDir)
	if err := InitDataPaths(exeDir); err != nil {
		t.Fatal(err)
	}
	resetForLaunch(exeDir)
	s, err := LoadAppSettings(exeDir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func saveForTest(t *testing.T, exeDir string, s AppSettings) {
	t.Helper()
	if err := SaveAppSettings(exeDir, s); err != nil {
		t.Fatal(err)
	}
}

func TestInstallerOptionsApplyOnFirstLaunch(t *testing.T) {
	for _, tc := range []struct {
		name, content  string
		stats, offline bool
	}{
		{"stats unticked", `{"id":"{A}","disableStats":true,"offlineMode":false}`, false, false},
		{"offline ticked", `{"id":"{A}","disableStats":false,"offlineMode":true}`, true, true},
		{"both", `{"id":"{A}","disableStats":true,"offlineMode":true}`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exeDir := newInstallerOptionsTest(t)
			writeInstallerOptions(t, exeDir, tc.content)
			s := launch(t, exeDir)
			if s.StatsEnabled != tc.stats || s.StatsShare != tc.stats || s.OfflineMode != tc.offline {
				t.Fatalf("enabled=%v share=%v offline=%v", s.StatsEnabled, s.StatsShare, s.OfflineMode)
			}
		})
	}
}

// The app cannot rely on deleting the file, so a file that stays put must not
// keep overriding what the user sets in the app.
func TestInstallerOptionsApplyOncePerInstall(t *testing.T) {
	exeDir := newInstallerOptionsTest(t)
	writeInstallerOptions(t, exeDir, `{"id":"{A}","disableStats":true,"offlineMode":true}`)
	s := launch(t, exeDir)

	s.StatsEnabled, s.StatsShare, s.OfflineMode = true, true, false
	saveForTest(t, exeDir, s)
	if s = launch(t, exeDir); !s.StatsEnabled || !s.StatsShare || s.OfflineMode {
		t.Fatalf("same install reapplied: enabled=%v share=%v offline=%v", s.StatsEnabled, s.StatsShare, s.OfflineMode)
	}

	writeInstallerOptions(t, exeDir, `{"id":"{B}","disableStats":true,"offlineMode":false}`)
	if s = launch(t, exeDir); s.StatsEnabled || s.StatsShare || s.OfflineMode {
		t.Fatalf("new install not applied: enabled=%v share=%v offline=%v", s.StatsEnabled, s.StatsShare, s.OfflineMode)
	}
}

func TestInstallerOptionsApplyForEachUser(t *testing.T) {
	exeDir := newInstallerOptionsTest(t)
	writeInstallerOptions(t, exeDir, `{"id":"{A}","disableStats":true,"offlineMode":false}`)
	if s := launch(t, exeDir); s.StatsEnabled {
		t.Fatal("first user kept stats on")
	}
	setTestAppData(t) // another account's %AppData%
	if _, err := os.Stat(PortableUserDataDir(exeDir)); !os.IsNotExist(err) {
		t.Fatalf("settings were stored beside the exe, so both users share them: %v", err)
	}
	if s := launch(t, exeDir); s.StatsEnabled {
		t.Fatal("second user kept stats on")
	}
}

// What a silent install leaves (no file), and what files the app cannot use
// must come to: existing preferences stay as they are, and startup still works.
func TestInstallerOptionsLeavePreferencesAlone(t *testing.T) {
	for _, tc := range []struct{ name, content string }{
		{"no file", ""},
		{"malformed", `{"id":`},
		{"no id", `{"disableStats":true,"offlineMode":true}`},
		{"defaults only", `{"id":"{A}","disableStats":false,"offlineMode":false}`},
	} {
		for _, on := range []bool{true, false} {
			t.Run(tc.name, func(t *testing.T) {
				exeDir := newInstallerOptionsTest(t)
				resetForLaunch(exeDir)
				existing := defaultSettings()
				existing.StatsEnabled, existing.StatsShare, existing.OfflineMode = on, on, !on
				saveForTest(t, exeDir, existing)
				if tc.content != "" {
					writeInstallerOptions(t, exeDir, tc.content)
				}
				s := launch(t, exeDir)
				if s.StatsEnabled != on || s.StatsShare != on || s.OfflineMode != !on {
					t.Fatalf("preferences changed: enabled=%v share=%v offline=%v", s.StatsEnabled, s.StatsShare, s.OfflineMode)
				}
			})
		}
	}
}
