package platforms

import (
	"path/filepath"
	"testing"
)

func TestEACacheLayouts(t *testing.T) {
	root := filepath.Join("testdata", "ea_desktop")
	legacy := filepath.Join(root, "CEF", "BrowserCache", "EADesktop", "Cache", "Cache_Data", "data_*")
	modern := filepath.Join(root, "CEF", "*", "EADesktop", "Default", "Cache", "Cache_Data", "data_*")
	for _, pattern := range []string{legacy, modern} {
		t.Run(pattern, func(t *testing.T) {
			files, err := cacheDataFiles(pattern, legacy, modern)
			if err != nil || len(files) != 2 {
				t.Fatalf("cache discovery = %v, %v; want both layouts without duplicates", files, err)
			}
			userPattern := filepath.Join(root, "user_*.ini")
			name, err := EASuggestedName(pattern, userPattern, legacy, modern)
			if err != nil || name != "CurrentPlayer" {
				t.Fatalf("name = %q, %v; want current user's display name", name, err)
			}
			image, err := EAImageSource(pattern, userPattern, legacy, modern)
			if err != nil || image.RemoteURL != "https://example.com/current.png" {
				t.Fatalf("image = %+v, %v; want current user's avatar", image, err)
			}
		})
	}
	// No implicit sibling discovery, even for a path inside CEF.
	files, err := cacheDataFiles(legacy)
	if err != nil || len(files) != 1 {
		t.Fatalf("custom pattern = %v, %v", files, err)
	}
	if _, err := cacheDataFiles("["); err == nil {
		t.Fatal("invalid glob should return an error")
	}
}


func TestEANameMatchesAccount(t *testing.T) {
	data := []byte("\x00" + `{"data":{"me":{"id":"12345","player":{"displayName":"CommunityName","nickname":"OldNickname"}}}}` + "\x00")
	if got := parseEANameForUserIDs(data, []string{"12345"}); got != "CommunityName" {
		t.Fatalf("name = %q; want display name", got)
	}
	if got := parseEANameForUserIDs(data, []string{"67890"}); got != "" {
		t.Fatalf("returned another account's name: %q", got)
	}
}
