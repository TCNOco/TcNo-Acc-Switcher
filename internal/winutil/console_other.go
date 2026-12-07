//go:build !windows

package winutil

// AttachParentConsole is a no-op outside Windows.
func AttachParentConsole() {}
