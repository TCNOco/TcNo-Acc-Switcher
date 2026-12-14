//go:build !windows

package winutil

// UpdateNeedsElevation reports whether the updater needs a Windows UAC handoff.
func UpdateNeedsElevation() (bool, error) {
	return false, nil
}
