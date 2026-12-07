//go:build windows

package winutil

import (
	"syscall"
)

var (
	kernel32          = syscall.NewLazyDLL("kernel32.dll")
	procAttachConsole = kernel32.NewProc("AttachConsole")
)

// AttachParentConsole attaches to the parent process console (CLI from cmd).
func AttachParentConsole() {
	const attachParentProcess = ^uintptr(0) // (DWORD)-1
	_, _, _ = procAttachConsole.Call(attachParentProcess)
}
