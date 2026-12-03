package basic

import (
	"fmt"
	"strings"

	"TcNo-Acc-Switcher/internal/platform"
	"TcNo-Acc-Switcher/internal/profileimage"
)

// rekeyAccountID moves everything stored under an account's unique id to a new
// id: the ids.json entry, last-used time, tags, sort order, note and avatar.
// The saved session itself is the caller's job (it may be encrypted per id).
func rekeyAccountID(platformKey, oldID, newID string) error {
	oldID, newID = strings.TrimSpace(oldID), strings.TrimSpace(newID)
	if oldID == "" || newID == "" || oldID == newID {
		return fmt.Errorf("invalid account id rekey %q -> %q", oldID, newID)
	}
	f, err := readIdsFile(platformKey)
	if err != nil {
		return err
	}
	name, ok := f.IDs[oldID]
	if !ok {
		return fmt.Errorf("account id %q is not saved", oldID)
	}
	if _, taken := f.IDs[newID]; taken {
		return fmt.Errorf("account id %q is already saved", newID)
	}
	delete(f.IDs, oldID)
	f.IDs[newID] = name
	if v, ok := f.LastUsed[oldID]; ok {
		delete(f.LastUsed, oldID)
		f.LastUsed[newID] = v
	}
	if v, ok := f.AccountTags[oldID]; ok {
		delete(f.AccountTags, oldID)
		f.AccountTags[newID] = v
	}
	if v, ok := f.AccountTagExpiries[oldID]; ok {
		delete(f.AccountTagExpiries, oldID)
		f.AccountTagExpiries[newID] = v
	}
	if err := writeIdsFile(platformKey, f); err != nil {
		return err
	}

	// The id is already moved; the rest is best-effort metadata.
	if order, err := readOrder(platformKey); err == nil {
		changed := false
		for i, id := range order {
			if id == oldID {
				order[i] = newID
				changed = true
			}
		}
		if changed {
			_ = writeOrder(platformKey, order)
		}
	}
	if ps, err := platform.LoadPlatformSettings(platformKey); err == nil {
		if note, ok := ps.AccountNotes[oldID]; ok {
			delete(ps.AccountNotes, oldID)
			ps.AccountNotes[newID] = note
			_ = platform.SavePlatformSettings(platformKey, ps)
		}
	}
	if src, ok := profileimage.CachedFilePath(platformKey, oldID); ok {
		manual := profileimage.HasManualProfileMarker(platformKey, oldID)
		if err := profileimage.CacheLocalFileForUser(platformKey, newID, src); err == nil {
			if manual {
				_ = profileimage.WriteManualProfileMarker(platformKey, newID)
			}
			_ = profileimage.DeleteCached(platformKey, oldID)
		}
	}
	return nil
}
