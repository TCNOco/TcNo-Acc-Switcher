//go:build windows

package winutil

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestUpdateNeedsElevationForWritableInstall(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	needsElevation, err := updateNeedsElevation(exe)
	if err != nil || needsElevation {
		t.Fatalf("an executable in the writable test directory should update directly, got (%t, %v)", needsElevation, err)
	}
}

func TestUpdateNeedsElevationForProtectedInstall(t *testing.T) {
	if IsProcessElevated() {
		t.Skip("a non-elevated token is required")
	}
	systemDir, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	needsElevation, err := updateNeedsElevation(filepath.Join(systemDir, "cmd.exe"))
	if err != nil || !needsElevation {
		t.Fatalf("an executable in the Windows system directory should require elevation, got (%t, %v)", needsElevation, err)
	}
}
