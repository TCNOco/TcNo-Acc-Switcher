package basic

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"TcNo-Acc-Switcher/internal/fsutil"
	"TcNo-Acc-Switcher/internal/platform"
	"TcNo-Acc-Switcher/internal/winutil"
)

// A LoginFiles key of "CRED:<target>" saves one generic Windows Credential
// Manager entry with the account. Its value names the file, inside the account
// folder, that holds the entry sealed with DPAPI for the current Windows user.
// The entry is the sign-in itself, so it is always required.
const credentialLoginPrefix = "CRED:"

const savedLoginCredentialVersion = 1

type savedLoginCredential struct {
	Version     int    `json:"version"`
	TargetName  string `json:"targetName"`
	UserName    string `json:"userName,omitempty"`
	TargetAlias string `json:"targetAlias,omitempty"`
	Comment     string `json:"comment,omitempty"`
	Persist     uint32 `json:"persist"`
	Blob        []byte `json:"blob"`
}

func isCRED(key string) bool {
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(key)), credentialLoginPrefix)
}

func stripCRED(key string) string {
	k := strings.TrimSpace(key)
	if isCRED(k) {
		return strings.TrimSpace(k[len(credentialLoginPrefix):])
	}
	return k
}

// credentialLoginTarget returns the Credential Manager target of a CRED: key and
// the plain file name its snapshot is saved under.
func credentialLoginTarget(liveKey, cacheRel string) (target, fileName string, err error) {
	target = stripCRED(liveKey)
	if target == "" {
		return "", "", fmt.Errorf("credential login entry %q has no target", liveKey)
	}
	fileName = strings.TrimSpace(cacheRel)
	if !validCredentialSessionFileName(fileName) {
		return "", "", fmt.Errorf("credential login entry %q needs a plain file name, not %q", liveKey, cacheRel)
	}
	return target, fileName, nil
}

func saveCredentialLoginEntry(liveKey, cacheRel, destRoot string) error {
	target, fileName, err := credentialLoginTarget(liveKey, cacheRel)
	if err != nil {
		return err
	}
	platform.EmitActionBarStatusI18n("Status_UpdatingRegistry")
	credential, err := winutil.ReadCredential(target)
	if errors.Is(err, winutil.ErrCredentialNotFound) {
		return fmt.Errorf("no sign-in found in Windows Credential Manager for %s; sign in before saving", target)
	}
	if err != nil {
		return err
	}
	defer clear(credential.Blob)
	if len(credential.Blob) == 0 {
		return fmt.Errorf("the Windows credential %s is empty; sign in before saving", target)
	}
	plain, err := json.Marshal(savedLoginCredential{
		Version:     savedLoginCredentialVersion,
		TargetName:  credential.TargetName,
		UserName:    credential.UserName,
		TargetAlias: credential.TargetAlias,
		Comment:     credential.Comment,
		Persist:     credential.Persist,
		Blob:        credential.Blob,
	})
	if err != nil {
		return err
	}
	defer clear(plain)
	sealed, err := winutil.DPAPIProtect(plain)
	if err != nil {
		return fmt.Errorf("protect credential %s: %w", target, err)
	}
	if err := fsutil.WriteFileAtomic(filepath.Join(destRoot, fileName), sealed, 0o600); err != nil {
		return fmt.Errorf("write saved credential: %w", err)
	}
	return nil
}

// loadSavedCredential reads and unseals the credential saved for a CRED: entry.
// The caller must clear the returned blob.
func loadSavedCredential(liveKey, cacheRel, srcRoot string) (winutil.Credential, error) {
	target, fileName, err := credentialLoginTarget(liveKey, cacheRel)
	if err != nil {
		return winutil.Credential{}, err
	}
	sealed, err := os.ReadFile(filepath.Join(srcRoot, fileName))
	if os.IsNotExist(err) {
		return winutil.Credential{}, fmt.Errorf("the saved account has no Windows credential for %s; sign in and save it again", target)
	}
	if err != nil {
		return winutil.Credential{}, fmt.Errorf("read saved credential: %w", err)
	}
	plain, err := winutil.DPAPIUnprotect(sealed)
	if err != nil {
		return winutil.Credential{}, fmt.Errorf("unprotect saved credential %s (it can only be read by the Windows user that saved it): %w", target, err)
	}
	defer clear(plain)
	var saved savedLoginCredential
	if err := json.Unmarshal(plain, &saved); err != nil {
		return winutil.Credential{}, fmt.Errorf("saved credential %s is invalid: %w", target, err)
	}
	if saved.Version != savedLoginCredentialVersion {
		clear(saved.Blob)
		return winutil.Credential{}, fmt.Errorf("saved credential %s has unsupported version %d", target, saved.Version)
	}
	// The snapshot names the exact target it came from; never let it write
	// anywhere other than the target the descriptor asks for.
	if !winutil.CredentialTargetMatches(target, saved.TargetName) {
		clear(saved.Blob)
		return winutil.Credential{}, fmt.Errorf("saved credential is for %q, not %q", saved.TargetName, target)
	}
	if len(saved.Blob) == 0 {
		return winutil.Credential{}, fmt.Errorf("saved credential %s is empty", target)
	}
	return winutil.Credential{
		TargetName:  saved.TargetName,
		UserName:    saved.UserName,
		TargetAlias: saved.TargetAlias,
		Comment:     saved.Comment,
		Persist:     saved.Persist,
		Blob:        saved.Blob,
	}, nil
}

func restoreCredentialLoginEntry(liveKey, cacheRel, srcRoot string) error {
	platform.EmitActionBarStatusI18n("Status_UpdatingRegistry")
	credential, err := loadSavedCredential(liveKey, cacheRel, srcRoot)
	if err != nil {
		return err
	}
	defer clear(credential.Blob)
	return winutil.WriteCredential(credential)
}

// validateSavedCredentials checks every saved credential of an account can be
// restored, so a switch fails before the current sign-in is cleared.
func validateSavedCredentials(d platform.Descriptor, root string) error {
	for liveKey, cacheRel := range d.LoginFiles {
		if !isCRED(liveKey) {
			continue
		}
		credential, err := loadSavedCredential(liveKey, cacheRel, root)
		if err != nil {
			return err
		}
		clear(credential.Blob)
	}
	return nil
}

func hasCredentialLoginEntries(d platform.Descriptor) bool {
	for liveKey := range d.LoginFiles {
		if isCRED(liveKey) {
			return true
		}
	}
	return false
}

// uniqueFromCredentialJSONSelect resolves
// CRED_JSON_SELECT::<credential target>::<JSON path>: the account ID is read
// from a JSON credential, so it always names the account that is signed in.
// A missing credential is an error, so a signed-out launcher has no account.
func uniqueFromCredentialJSONSelect(d platform.Descriptor) (string, error) {
	raw := strings.TrimSpace(d.UniqueIdFile)
	const prefix = "CRED_JSON_SELECT::"
	if !strings.HasPrefix(strings.ToUpper(raw), prefix) {
		return "", errors.New("CRED_JSON_SELECT unique id requires a CRED_JSON_SELECT::<target>::<path> reference")
	}
	rest := raw[len(prefix):]
	cut := strings.LastIndex(rest, "::")
	if cut <= 0 {
		return "", errors.New("CRED_JSON_SELECT unique id needs a credential target and a JSON path")
	}
	target, jsonPath := strings.TrimSpace(rest[:cut]), strings.TrimSpace(rest[cut+2:])
	if target == "" || jsonPath == "" {
		return "", errors.New("CRED_JSON_SELECT unique id needs a credential target and a JSON path")
	}
	credential, err := winutil.ReadCredential(target)
	if err != nil {
		return "", fmt.Errorf("read credential %s: %w", target, err)
	}
	defer clear(credential.Blob)
	id, err := selectDescriptorJSON(credential.Blob, jsonPath)
	if err != nil {
		return "", fmt.Errorf("credential %s has no account ID: %w", target, err)
	}
	id = strings.TrimSpace(id)
	if err := validateDescriptorJSONUniqueID(id); err != nil {
		return "", err
	}
	return id, nil
}

// clearCredentialLoginEntry signs the launcher out by removing its credential.
// A credential that is already gone is not an error.
func clearCredentialLoginEntry(liveKey string) error {
	target := stripCRED(liveKey)
	if target == "" {
		return nil
	}
	platform.EmitActionBarStatusI18n("Status_UpdatingRegistry")
	if err := winutil.DeleteCredential(target); err != nil && !errors.Is(err, winutil.ErrCredentialNotFound) {
		return fmt.Errorf("clear credential %s: %w", target, err)
	}
	return nil
}
