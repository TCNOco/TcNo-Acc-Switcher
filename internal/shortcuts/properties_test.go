package shortcuts

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"TcNo-Acc-Switcher/internal/paths"
	"TcNo-Acc-Switcher/internal/platform"
)

// Arguments must reach the game as they would from the same text in a Windows shortcut.
func TestSplitCommandLineArgs(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"   ", nil},
		{"--launch-product=league_of_legends --launch-patchline=live --allow-direct-launch",
			[]string{"--launch-product=league_of_legends", "--launch-patchline=live", "--allow-direct-launch"}},
		{`-novid  -console`, []string{"-novid", "-console"}},
		{`"C:\Program Files\x" -w 1920`, []string{`C:\Program Files\x`, "-w", "1920"}},
		{`-path="C:\Games\My Game"`, []string{`-path=C:\Games\My Game`}},
		{`C:\dir\ next`, []string{`C:\dir\`, "next"}},
		{`"C:\dir\\" next`, []string{`C:\dir\`, "next"}},
		{`a\"b`, []string{`a"b`}},
		{`a\\\"b`, []string{`a\"b`}},
		{`"say ""hi"""`, []string{`say "hi"`}},
		{`"" x`, []string{"", "x"}},
		{"a\tb", []string{"a", "b"}},
	}
	for _, c := range cases {
		if got := splitCommandLineArgs(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("splitCommandLineArgs(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestResolveOverrideValidates(t *testing.T) {
	dir := filepath.Clean(t.TempDir())
	exe := filepath.Join(dir, "Game.exe")
	if err := os.WriteFile(exe, []byte("stub"), 0o600); err != nil {
		t.Fatal(err)
	}
	doc := filepath.Join(dir, "readme.txt")
	if err := os.WriteFile(doc, []byte("stub"), 0o600); err != nil {
		t.Fatal(err)
	}

	target, args, wd, err := resolveOverride(&platform.ShortcutOverride{Target: exe, Arguments: `-novid -name "A B"`})
	if err != nil {
		t.Fatal(err)
	}
	if target != exe || wd != dir || !reflect.DeepEqual(args, []string{"-novid", "-name", "A B"}) {
		t.Fatalf("got %q %q %q", target, args, wd)
	}

	other := filepath.Clean(t.TempDir())
	if _, _, wd, err := resolveOverride(&platform.ShortcutOverride{Target: exe, WorkingDir: other}); err != nil || wd != other {
		t.Fatalf("start-in folder: %q, %v", wd, err)
	}

	bad := []struct {
		o    platform.ShortcutOverride
		want error
	}{
		{platform.ShortcutOverride{Target: ""}, ErrShortcutTargetMissing},
		{platform.ShortcutOverride{Target: "Game.exe"}, ErrShortcutTargetMissing},
		{platform.ShortcutOverride{Target: filepath.Join(dir, "Missing.exe")}, ErrShortcutTargetMissing},
		{platform.ShortcutOverride{Target: dir}, ErrShortcutTargetMissing},
		{platform.ShortcutOverride{Target: doc}, ErrShortcutTargetNotExe},
		{platform.ShortcutOverride{Target: exe, WorkingDir: filepath.Join(dir, "nope")}, ErrShortcutStartInMissing},
		{platform.ShortcutOverride{Target: exe, Arguments: "a\nb"}, ErrShortcutArgsInvalid},
	}
	for _, b := range bad {
		if _, _, _, err := resolveOverride(&b.o); !errors.Is(err, b.want) {
			t.Errorf("resolveOverride(%+v) = %v, want %v", b.o, err, b.want)
		}
	}
}

func TestTrimPathInput(t *testing.T) {
	for in, want := range map[string]string{
		`  "C:\Program Files\Game.exe" `: `C:\Program Files\Game.exe`,
		`C:\Game.exe`:                    `C:\Game.exe`,
		`"`:                              `"`,
	} {
		if got := trimPathInput(in); got != want {
			t.Errorf("trimPathInput(%q) = %q, want %q", in, got, want)
		}
	}
}

// An edit lives in settings, so reordering, rescans and reverting must keep or drop it as asked.
func TestShortcutOverrideStoredAndReverted(t *testing.T) {
	const platformKey = "TestPlatform"
	newShortcutEnv(t, platformKey, "Game.lnk")
	newShortcutFile(t, platformKey, "Other.lnk")
	exe := filepath.Join(t.TempDir(), "Game.exe")
	if err := os.WriteFile(exe, []byte("stub"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := saveEntries(platformKey, []platform.GameShortcutEntry{{FileName: "Game.lnk"}, {FileName: "Other.lnk", Pinned: true}}); err != nil {
		t.Fatal(err)
	}

	if err := saveShortcutProperties(platformKey, "Game.lnk", `"`+exe+`"`, "--allow-direct-launch", ""); err != nil {
		t.Fatal(err)
	}
	o := shortcutOverride(platformKey, "game.LNK")
	if o == nil || o.Target != exe || o.Arguments != "--allow-direct-launch" {
		t.Fatalf("override not stored: %+v", o)
	}
	p, err := getShortcutProperties(platformKey, "Game.lnk")
	if err != nil || !p.Customized || p.Arguments != "--allow-direct-launch" {
		t.Fatalf("properties: %+v, %v", p, err)
	}

	if err := (&Service{}).SaveShortcutOrder(platformKey, []string{"Game.lnk"}, []string{"Other.lnk"}); err != nil {
		t.Fatal(err)
	}
	if shortcutOverride(platformKey, "Game.lnk") == nil {
		t.Fatal("reordering dropped the edit")
	}

	if err := saveShortcutProperties(platformKey, "Other.lnk", exe, "x", ""); err != nil {
		t.Fatal(err)
	}
	if err := setShortcutOverride(platformKey, "Game.lnk", nil); err != nil {
		t.Fatal(err)
	}
	if shortcutOverride(platformKey, "Game.lnk") != nil {
		t.Fatal("revert kept the edit")
	}
	if shortcutOverride(platformKey, "Other.lnk") == nil {
		t.Fatal("revert touched another shortcut")
	}

	if err := saveShortcutProperties(platformKey, "Missing.lnk", exe, "", ""); err == nil {
		t.Fatal("saved an edit for a shortcut that is not listed")
	}
	if err := saveShortcutProperties(platformKey, "Store.url", exe, "", ""); !errors.Is(err, ErrShortcutPropsUnsupported) {
		t.Fatalf(".url edit: %v", err)
	}
}

func newShortcutFile(tb testing.TB, platformKey, fileName string) {
	tb.Helper()
	root, err := paths.LoginCacheDir(platformKey)
	if err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Shortcuts", fileName), []byte("lnk"), 0o644); err != nil {
		tb.Fatal(err)
	}
}
