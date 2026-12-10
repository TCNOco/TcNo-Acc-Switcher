package platform

import (
	"encoding/json"
	"testing"
)

// A shortcut edit must survive a settings save and load, and older files without one still load.
func TestGameShortcutEntryOverrideRoundTrip(t *testing.T) {
	in := []GameShortcutEntry{
		{FileName: "Game.lnk", Pinned: true, Override: &ShortcutOverride{Target: `C:\Games\Game.exe`, Arguments: `-novid "-x y"`, WorkingDir: `C:\Games`}},
		{FileName: "Plain.lnk"},
	}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out []GameShortcutEntry
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 || out[0].Override == nil || *out[0].Override != *in[0].Override || !out[0].Pinned {
		t.Fatalf("round trip lost the edit: %s -> %+v", b, out)
	}
	if out[1].Override != nil {
		t.Fatalf("plain entry gained an edit: %+v", out[1])
	}

	var legacy GameShortcutEntry
	if err := json.Unmarshal([]byte(`{"FileName":"Old.lnk","Pinned":true,"override":{"target":"  "}}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if legacy.FileName != "Old.lnk" || !legacy.Pinned || legacy.Override != nil {
		t.Fatalf("legacy entry: %+v", legacy)
	}
}
