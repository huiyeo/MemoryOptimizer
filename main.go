package main

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

var (
	procCreateMutexW = modKernel32.NewProc("CreateMutexW")
)

func acquireSingleInstance() (uintptr, bool) {
	name, _ := syscall.UTF16PtrFromString("Local\\AntirayMemoryOptimizerMutex")
	h, _, err := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if h == 0 {
		return 0, false
	}
	// ERROR_ALREADY_EXISTS = 183
	if errno, ok := err.(syscall.Errno); ok && errno == 183 {
		procCloseHandle.Call(h)
		return 0, false
	}
	return h, true
}

func main() {
	noElevate := false
	cliMode := false
	for _, arg := range os.Args[1:] {
		switch strings.ToLower(arg) {
		case "--no-elevate":
			noElevate = true
		case "--cli":
			cliMode = true
		}
	}

	// Auto-elevate to administrator for full PCL-grade kernel memory optimization.
	// If the user cancels UAC, gracefully fall back to standard user-mode optimization.
	if !noElevate && !isElevated() {
		exePath, err := os.Executable()
		if err == nil {
			extraArgs := "--no-elevate"
			if cliMode {
				extraArgs += " --cli"
			}
			if relaunchElevated(exePath, extraArgs) {
				return
			}
		}
	}

	mutex, ok := acquireSingleInstance()
	if !ok {
		return
	}
	defer procCloseHandle.Call(mutex)

	if cliMode {
		res := RunMemoryOptimization()
		fmt.Printf("Mode: elevated=%v kernel=%s trimmed=%d\n", res.Elevated, res.Kernel, res.TrimmedProcs)
		for _, failure := range res.KernelFails {
			fmt.Printf("Kernel fail: %s (%#x)\n", failure.Step, failure.Status)
		}
		fmt.Printf("Before: %d%% (%s avail / %s total)\n", res.Before.LoadPct, formatBytes(res.Before.AvailBytes), formatBytes(res.Before.TotalBytes))
		fmt.Printf("After:  %d%% (%s avail / %s total)\n", res.After.LoadPct, formatBytes(res.After.AvailBytes), formatBytes(res.After.TotalBytes))
		fmt.Printf("Freed:  %s\n", formatFreed(res.FreedBytes))
		return
	}

	RunToastUI(RunMemoryOptimization)
}
