package basic

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tidwall/gjson"
)

// A launcher can keep the signed-in user under a key that itself contains dots,
// such as Antigravity's "agy.onboarding.lastLoginUsername". An escaped path must
// save, clear and restore that one value and leave the rest of the file alone.
func TestFlow_JSONSelectDottedKey(t *testing.T) {
	env := newFlowTestEnv(t)
	storage := filepath.Join(env.instDir, "app_storage.json")
	mustWrite(t, storage, `{"agy.onboarding.lastLoginUsername":"one@example.com","layout":{"width":42}}`)
	const path = `agy\.onboarding\.lastLoginUsername`
	selectKey := `JSON_SELECT::%Platform_Folder%\app_storage.json::` + path
	empty := `JSON_EMPTY_VALUE::%Platform_Folder%\app_storage.json::` + path

	fc := env.flowContext()
	fc.Descriptor.LoginFiles = map[string]string{selectKey: "last-login-username.json"}
	fc.Descriptor.PathListToClear = []string{empty}
	if err := saveCurrentAfterKill(FlowDeps{}, "One", fc); err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := ClearCurrentLogin(FlowDeps{}, fc); err != nil {
		t.Fatalf("clear: %v", err)
	}
	read := func() []byte {
		data, err := os.ReadFile(storage)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	if got := gjson.GetBytes(read(), path).String(); got != "" {
		t.Fatalf("after clear the user is %q, want empty", got)
	}
	mustWrite(t, storage, `{"agy.onboarding.lastLoginUsername":"two@example.com","layout":{"width":7}}`)
	if err := Login(FlowDeps{}, fc, "One"); err != nil {
		t.Fatalf("Login: %v", err)
	}
	data := read()
	if got := gjson.GetBytes(data, path).String(); got != "one@example.com" {
		t.Errorf("restored user = %q, want one@example.com", got)
	}
	if got := gjson.GetBytes(data, "layout.width").Int(); got != 7 {
		t.Errorf("restore changed an unrelated value: layout.width = %d, want 7", got)
	}
	if gjson.GetBytes(data, "agy").Exists() {
		t.Error("restore wrote a nested agy object instead of the dotted key")
	}
}
