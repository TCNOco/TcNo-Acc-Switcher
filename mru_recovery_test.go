package tray

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadUsersRepairsTruncatedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Tray_Users.json")
	old := testTrayUsersPath
	testTrayUsersPath = path
	t.Cleanup(func() { testTrayUsersPath = old })

	// The final closing brace is missing, but the account is intact.
	raw := []byte(`{"Demo":[{"Name":"Example","Arg":"+demo:1"}]`)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	users, err := LoadUsers()
	if err != nil {
		t.Fatal(err)
	}
	want := TrayUser{Name: "Example", Arg: "+demo:1"}
	if list := users["Demo"]; len(list) != 1 || list[0] != want {
		t.Fatalf("recovered users = %v", users)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string][]TrayUser
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if list := saved["Demo"]; len(list) != 1 || list[0] != want {
		t.Fatalf("saved users = %v", saved)
	}
}
