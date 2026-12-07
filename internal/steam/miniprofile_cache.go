package steam

import (
	"os"
	"path/filepath"

	"TcNo-Acc-Switcher/internal/paths"
)

func miniprofileCachePath(steamID64 string) (string, error) {
	r, err := paths.LoginCacheDir("Steam")
	if err != nil {
		return "", err
	}
	return filepath.Join(r, "MiniProfileCache", steamID64+".html"), nil
}

func ReadCachedMiniprofileHTML(steamID64 string) string {
	p, err := miniprofileCachePath(steamID64)
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(p)
	if err != nil || len(data) == 0 {
		return ""
	}
	return sanitizeMiniprofileHTML(string(data))
}

func deleteMiniprofileCache(steamID64 string) {
	p, err := miniprofileCachePath(steamID64)
	if err != nil {
		return
	}
	_ = os.Remove(p)
}
