//go:build !windows

package winutil

func SetStartupTrayTask(exePath string, enabled bool) error { return nil }
