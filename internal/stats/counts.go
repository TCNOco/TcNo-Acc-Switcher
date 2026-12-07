package stats

import "strings"

// LookupPlatformAccountCount returns a stored account total when the platform exists in Statistics.json.
func LookupPlatformAccountCount(platformName string) (int, bool) {
	platformName = strings.TrimSpace(platformName)
	if platformName == "" || platformName == "_Total" {
		return 0, false
	}
	mu.Lock()
	defer mu.Unlock()
	if err := ensureLoadedLocked(); err != nil {
		return 0, false
	}
	row, ok := state.SwitcherStats[platformName]
	if !ok {
		return 0, false
	}
	return row.Accounts, true
}
