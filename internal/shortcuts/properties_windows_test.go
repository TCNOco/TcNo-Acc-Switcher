//go:build windows

package shortcuts

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"TcNo-Acc-Switcher/internal/platform"
	"TcNo-Acc-Switcher/internal/winutil"
)

// The editor starts from what the imported shortcut file says, and saving those same
// values back is no edit at all.
func TestShortcutPropertiesReadTheImportedFile(t *testing.T) {
	const platformKey = "TestPlatform"
	full := newShortcutEnv(t, platformKey, "League of Legends.lnk")
	exeDir := t.TempDir()
	exe := filepath.Join(exeDir, "RiotClientServices.exe")
	if err := os.WriteFile(exe, []byte("stub"), 0o600); err != nil {
		t.Fatal(err)
	}
	const args = "--launch-product=league_of_legends --launch-patchline=live"
	if err := winutil.WriteShortcutLnk(full, exe, args, exeDir, "", "", ""); err != nil {
		t.Skipf("shortcuts cannot be written here: %v", err)
	}
	if err := saveEntries(platformKey, []platform.GameShortcutEntry{{FileName: "League of Legends.lnk"}}); err != nil {
		t.Fatal(err)
	}

	p, err := getShortcutProperties(platformKey, "League of Legends.lnk")
	if err != nil {
		t.Fatal(err)
	}
	if p.OriginalTarget != exe || p.OriginalArguments != args || p.OriginalWorkingDir != exeDir || p.Customized {
		t.Fatalf("properties: %+v", p)
	}

	if err := saveShortcutProperties(platformKey, "League of Legends.lnk", exe, args+" --allow-direct-launch", exeDir); err != nil {
		t.Fatal(err)
	}
	if shortcutOverride(platformKey, "League of Legends.lnk") == nil {
		t.Fatal("edit not stored")
	}
	if got := overrideTargetExe(shortcutOverride(platformKey, "League of Legends.lnk")); got != "RiotClientServices.exe" {
		t.Fatalf("close target = %q", got)
	}
	if err := saveShortcutProperties(platformKey, "League of Legends.lnk", exe, args, exeDir); err != nil {
		t.Fatal(err)
	}
	if shortcutOverride(platformKey, "League of Legends.lnk") != nil {
		t.Fatal("saving the original values kept an edit")
	}
}

// Launching an edited shortcut starts the edited target with the edited arguments in the
// start-in folder, not the shortcut file.
func TestRunShortcutUsesTheEdit(t *testing.T) {
	const platformKey = "TestPlatform"
	newShortcutEnv(t, platformKey, "Game.lnk")
	if err := saveEntries(platformKey, []platform.GameShortcutEntry{{FileName: "Game.lnk"}}); err != nil {
		t.Fatal(err)
	}
	cmd := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	if _, err := os.Stat(cmd); err != nil {
		t.Skipf("no cmd.exe: %v", err)
	}
	startIn := filepath.Clean(t.TempDir())
	if err := saveShortcutProperties(platformKey, "Game.lnk", cmd, `/C "echo launched> made.txt"`, startIn); err != nil {
		t.Fatal(err)
	}
	if err := RunShortcut(platformKey, "Game.lnk", false); err != nil {
		t.Fatal(err)
	}
	made := filepath.Join(startIn, "made.txt")
	deadline := time.Now().Add(10 * time.Second)
	for {
		if b, err := os.ReadFile(made); err == nil && len(b) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the edited target did not run in the start-in folder")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
