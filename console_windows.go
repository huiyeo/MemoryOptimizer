package main

import (
	"os"
	"syscall"
)

var (
	procGetFileType   = modKernel32.NewProc("GetFileType")
	procAttachConsole = modKernel32.NewProc("AttachConsole")
)

const attachParentProcess = ^uintptr(0) // (DWORD)-1

// attachParentConsoleIfNeeded attaches to an existing parent console when built with
// -H=windowsgui, without ever allocating a new console window.
func attachParentConsoleIfNeeded() {
	hOut := syscall.Stdout
	if hOut != 0 && hOut != syscall.InvalidHandle {
		ft, _, _ := procGetFileType.Call(uintptr(hOut))
		if ft != 0 {
			return
		}
	}
	r, _, _ := procAttachConsole.Call(attachParentProcess)
	if r == 0 {
		return
	}
	if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		os.Stdout = f
		os.Stderr = f
	}
}
