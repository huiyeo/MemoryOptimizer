package main

import (
	"os"
	"strings"
	"syscall"
	"time"
	"unsafe"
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

func notifyRunningTray(tier CleanupTier) bool {
	className, _ := syscall.UTF16PtrFromString(trayWindowClass)
	hwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(className)), 0)
	if hwnd == 0 {
		return false
	}
	r, _, _ := procPostMessageW.Call(hwnd, wmAppTriggerManual, uintptr(tier), 0)
	return r != 0
}

func buildElevatedArgs(opts cliOptions) string {
	parts := []string{"--no-elevate"}
	if opts.Once {
		parts = append(parts, "--once")
	}
	if opts.Tier != TierBalanced {
		parts = append(parts, "--tier="+opts.Tier.String())
	}
	return strings.Join(parts, " ")
}

func main() {
	opts, err := parseCLIArgs(os.Args[1:])
	if err != nil {
		os.Exit(1)
	}

	cfgPath := DefaultConfigPath()
	cfg, _ := LoadConfig(cfgPath)

	// Second launch of default tray mode wakes the existing instance immediately without UAC.
	if !opts.Once && !opts.Replace && notifyRunningTray(opts.Tier) {
		return
	}

	// Auto-elevate on first launch for 深度模式; gracefully fall back to 标准模式 if UAC is cancelled.
	if !opts.NoElevate && !isElevated() {
		if exePath, exeErr := os.Executable(); exeErr == nil {
			if relaunchElevated(exePath, buildElevatedArgs(opts)) {
				return
			}
		}
	}

	if opts.Once {
		RunToastUI(func() OptimizeResult {
			res := RunMemoryOptimization(opts.Tier, TriggerManual, cfg)
			entry := newHistoryEntry(time.Now(), res, EffectAssessment{Verdict: EffectUnknown})
			_ = AppendHistory(HistoryPath(cfgPath), entry, cfg.HistoryMaxEntries)
			return res
		})
		return
	}

	mutex, ok := acquireSingleInstance()
	if !ok && opts.Replace {
		for i := 0; i < 20; i++ {
			time.Sleep(50 * time.Millisecond)
			if mutex, ok = acquireSingleInstance(); ok {
				break
			}
		}
	}
	if !ok {
		_ = notifyRunningTray(opts.Tier)
		return
	}

	RunTrayApp(cfg, cfgPath, mutex)
}
