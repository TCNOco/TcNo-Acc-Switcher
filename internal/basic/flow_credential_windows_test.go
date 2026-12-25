//go:build windows

package basic

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"TcNo-Acc-Switcher/internal/platform"
	"TcNo-Acc-Switcher/internal/winutil"
)

func writeTestCredential(t *testing.T, target string, blob []byte) {
	t.Helper()
	if err := winutil.WriteCredential(winutil.Credential{TargetName: target, UserName: "tcno-test", Persist: 2, Blob: blob}); err != nil {
		t.Fatalf("WriteCredential: %v", err)
	}
	t.Cleanup(func() { _ = winutil.DeleteCredential(target) })
}

func TestFlow_CredentialInLoginFiles(t *testing.T) {
	env := newFlowTestEnv(t)
	target := "TcNoAccSwitcherFlowTest:" + time.Now().Format("150405.000000000")
	key := "CRED:" + target

	fc := env.flowContext()
	fc.Descriptor.LoginFiles[key] = "credential.dpapi"
	fc.Descriptor.PathListToClear = []string{key}
	mustWrite(t, filepath.Join(env.instDir, "%Platform_Folder%\\config.cfg"), "file-data")

	first := []byte(`{"token":"account-one"}`)
	writeTestCredential(t, target, first)
	if err := saveCurrentAfterKill(FlowDeps{}, "First", fc); err != nil {
		t.Fatalf("save First: %v", err)
	}
	sealed, err := os.ReadFile(filepath.Join(env.cacheDir("First"), "credential.dpapi"))
	if err != nil {
		t.Fatalf("read saved credential: %v", err)
	}
	if bytes.Contains(sealed, []byte("account-one")) {
		t.Fatal("saved credential is not sealed")
	}

	if err := ClearCurrentLogin(FlowDeps{}, fc); err != nil {
		t.Fatalf("ClearCurrentLogin: %v", err)
	}
	if _, err := winutil.ReadCredential(target); !errors.Is(err, winutil.ErrCredentialNotFound) {
		t.Fatalf("credential still present after clear: %v", err)
	}
	if err := ClearCurrentLogin(FlowDeps{}, fc); err != nil {
		t.Fatalf("clearing a missing credential should succeed: %v", err)
	}

	writeTestCredential(t, target, []byte(`{"token":"account-two"}`))
	if err := Login(FlowDeps{}, fc, "First"); err != nil {
		t.Fatalf("Login First: %v", err)
	}
	restored, err := winutil.ReadCredential(target)
	if err != nil {
		t.Fatalf("ReadCredential after Login: %v", err)
	}
	if !bytes.Equal(restored.Blob, first) || restored.UserName != "tcno-test" {
		t.Fatalf("restored credential = %q user %q, want the first account", restored.Blob, restored.UserName)
	}
}

func TestFlow_CredentialSaveNeedsSignIn(t *testing.T) {
	env := newFlowTestEnv(t)
	fc := env.flowContext()
	fc.Descriptor.LoginFiles["CRED:TcNoAccSwitcherFlowTest:missing-"+time.Now().Format("150405.000000000")] = "credential.dpapi"
	mustWrite(t, filepath.Join(env.instDir, "%Platform_Folder%\\config.cfg"), "file-data")

	err := saveCurrentAfterKill(FlowDeps{}, "Nobody", fc)
	if err == nil || !strings.Contains(err.Error(), "sign in before saving") {
		t.Fatalf("save without a credential: err = %v, want a sign-in error", err)
	}
}

func TestFlow_CredentialRestoreRejectsOtherTarget(t *testing.T) {
	stamp := time.Now().Format("150405.000000000")
	saved := "TcNoAccSwitcherFlowTest:saved-" + stamp
	other := "TcNoAccSwitcherFlowTest:other-" + stamp
	root := t.TempDir()

	writeTestCredential(t, saved, []byte("secret"))
	if err := saveCredentialLoginEntry("CRED:"+saved, "credential.dpapi", root); err != nil {
		t.Fatalf("save: %v", err)
	}
	err := restoreCredentialLoginEntry("CRED:"+other, "credential.dpapi", root)
	if err == nil {
		_ = winutil.DeleteCredential(other)
		t.Fatal("restore wrote a snapshot to a different credential target")
	}
}

func TestCredentialLoginTargetNeedsPlainFileName(t *testing.T) {
	for _, name := range []string{"", `..\credential.dpapi`, "sub/credential.dpapi", "CON"} {
		if _, _, err := credentialLoginTarget("CRED:app", name); err == nil {
			t.Errorf("file name %q was accepted", name)
		}
	}
	if _, _, err := credentialLoginTarget("CRED: ", "credential.dpapi"); err == nil {
		t.Error("an empty target was accepted")
	}
	target, name, err := credentialLoginTarget(" cred:gemini:antigravity ", "credential.dpapi")
	if err != nil || target != "gemini:antigravity" || name != "credential.dpapi" {
		t.Errorf("credentialLoginTarget = %q, %q, %v", target, name, err)
	}
}

func TestUniqueIDFromCredentialJSON(t *testing.T) {
	target := "TcNoAccSwitcherFlowTest:id-" + time.Now().Format("150405.000000000")
	d := platform.Descriptor{UniqueIdMethod: "CRED_JSON_SELECT", UniqueIdFile: "CRED_JSON_SELECT::" + target + "::id_token_email"}

	if _, err := ReadUniqueID("TestPlatform", d, t.TempDir()); err == nil {
		t.Fatal("a signed-out launcher (no credential) produced an account ID")
	}

	writeTestCredential(t, target, []byte(`{"token":"x","id_token_email":"one@example.com"}`))
	id, err := ReadUniqueID("TestPlatform", d, t.TempDir())
	if err != nil || id != "one@example.com" {
		t.Fatalf("ReadUniqueID = %q, %v; want the signed-in email", id, err)
	}

	// Signing in to another account outside the switcher changes the ID.
	writeTestCredential(t, target, []byte(`{"token":"y","id_token_email":"two@example.com"}`))
	if id, _ := ReadUniqueID("TestPlatform", d, t.TempDir()); id != "two@example.com" {
		t.Fatalf("ReadUniqueID after re-sign-in = %q, want two@example.com", id)
	}

	for _, blob := range []string{`not json`, `{"token":"z"}`, `{"id_token_email":""}`, `{"id_token_email":"has space@x"}`} {
		writeTestCredential(t, target, []byte(blob))
		if id, err := ReadUniqueID("TestPlatform", d, t.TempDir()); err == nil {
			t.Errorf("credential %q produced ID %q", blob, id)
		}
	}

	for _, ref := range []string{"CRED_JSON_SELECT::" + target, "CRED_JSON_SELECT::::id_token_email", "CRED_JSON_SELECT::" + target + "::", target + "::id_token_email"} {
		bad := platform.Descriptor{UniqueIdMethod: "CRED_JSON_SELECT", UniqueIdFile: ref}
		if _, err := ReadUniqueID("TestPlatform", bad, t.TempDir()); err == nil {
			t.Errorf("reference %q was accepted", ref)
		}
	}
}

func TestValidateSavedLoginSessionChecksCredentials(t *testing.T) {
	env := newFlowTestEnv(t)
	target := "TcNoAccSwitcherFlowTest:check-" + time.Now().Format("150405.000000000")
	fc := env.flowContext()
	fc.Descriptor.LoginFiles["CRED:"+target] = "credential.dpapi"
	mustWrite(t, filepath.Join(env.instDir, "%Platform_Folder%\\config.cfg"), "file-data")
	writeTestCredential(t, target, []byte(`{"token":"saved"}`))
	if err := saveCurrentAfterKill(FlowDeps{}, "Saved", fc); err != nil {
		t.Fatalf("save: %v", err)
	}
	ids, err := readIDs(fc.PlatformKey)
	if err != nil {
		t.Fatalf("readIDs: %v", err)
	}
	var uid string
	for id := range ids {
		uid = id
	}
	if err := validateSavedLoginSession(fc, "Saved", uid); err != nil {
		t.Fatalf("a good saved account failed validation: %v", err)
	}

	saved := filepath.Join(env.cacheDir("Saved"), "credential.dpapi")
	good, err := os.ReadFile(saved)
	if err != nil {
		t.Fatalf("read saved credential: %v", err)
	}
	if err := os.WriteFile(saved, []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := validateSavedLoginSession(fc, "Saved", uid); err == nil {
		t.Error("a damaged saved credential passed validation")
	}
	if err := os.Remove(saved); err != nil {
		t.Fatal(err)
	}
	if err := validateSavedLoginSession(fc, "Saved", uid); err == nil {
		t.Error("a missing saved credential passed validation")
	}
	if err := os.WriteFile(saved, good, 0o600); err != nil {
		t.Fatal(err)
	}
	other := fc
	other.Descriptor.LoginFiles = map[string]string{"CRED:TcNoAccSwitcherFlowTest:other": "credential.dpapi"}
	if err := validateSavedLoginSession(other, "Saved", uid); err == nil {
		t.Error("a credential saved for another target passed validation")
	}
}
