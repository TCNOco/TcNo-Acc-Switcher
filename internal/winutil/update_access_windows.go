//go:build windows

package winutil

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// UpdateNeedsElevation checks the access Wails needs to stage an update beside
// the executable and replace it. Opening existing paths leaves them untouched.
func UpdateNeedsElevation() (bool, error) {
	if IsProcessElevated() {
		return false, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return false, err
	}
	return updateNeedsElevation(exe)
}

func updateNeedsElevation(exe string) (bool, error) {
	const (
		addFile         = windows.FILE_WRITE_DATA
		addSubdirectory = windows.FILE_APPEND_DATA
	)
	if err := openForUpdate(filepath.Dir(exe), addFile|addSubdirectory); err != nil {
		if errors.Is(err, os.ErrPermission) {
			return true, nil
		}
		return false, err
	}

	// The swap helper renames the old executable after this process exits.
	err := openForUpdate(exe, windows.DELETE)
	switch {
	case errors.Is(err, os.ErrPermission):
		return true, nil
	case errors.Is(err, windows.ERROR_SHARING_VIOLATION):
		return false, nil
	default:
		return false, err
	}
}

func openForUpdate(path string, access uint32) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	const share = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE
	handle, err := windows.CreateFile(name, access, share, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return &os.PathError{Op: "open", Path: path, Err: err}
	}
	return windows.CloseHandle(handle)
}
