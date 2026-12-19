package main

import (
	"os"
	"runtime"
	"syscall"
	"testing"
)

func TestEnableTokenPrivilegeRejectsUnknownName(t *testing.T) {
	// 特权名不是合法的 UTF-16 字符串时，必须在名字解析处返回 false，而不是继续调用令牌 API。
	granted, status := enableTokenPrivilege("\x00\x00broken")
	if granted {
		t.Fatalf("granted = true, want false")
	}
	if status != errorInvalidName {
		t.Fatalf("status = %#x, want %#x", status, errorInvalidName)
	}
}

func TestSelectBestICOImageFromEmbeddedAsset(t *testing.T) {
	img, ok := selectBestICOImage(embeddedAppICO, 16)
	if !ok || len(img) == 0 {
		t.Fatalf("expected embedded app.ico to yield a valid 16x16 image")
	}
}

func TestGetMemorySnapshotPopulatesCommitStats(t *testing.T) {
	snap := getMemorySnapshot()
	if snap.TotalBytes == 0 || snap.CommitLimitBytes == 0 {
		t.Fatalf("expected non-zero physical and commit totals, got %+v", snap)
	}
	if snap.CommitTotalBytes > snap.CommitLimitBytes || snap.CommitPct > 100 {
		t.Fatalf("invalid commit stats: %+v", snap)
	}
}

func TestSystemDiskSafeGuardRespectsDisabledThreshold(t *testing.T) {
	if !isSystemDiskSafeForFlush(0, 0) {
		t.Fatalf("disabled disk guard must return true")
	}
	// Smoke-test live Win32 probes (read-only, no system mutation).
	_ = isSystemDiskSafeForFlush(2048, 5)
	_ = isFullscreenOrBusy()
	if err := procGetSystemPowerStatus.Find(); err != nil {
		t.Fatalf("GetSystemPowerStatus not found: %v", err)
	}
	_ = getPowerState()
	stats := queryMemoryListStats()
	if stats.Valid && stats.FreeBytes == 0 && stats.StandbyBytes == 0 {
		t.Fatalf("unexpected all-zero valid kernel memory list stats: %+v", stats)
	}
}

func TestQueryPagingCountersValid(t *testing.T) {
	c := queryPagingCounters()
	if !c.Valid {
		t.Fatalf("queryPagingCounters returned Valid=false")
	}
}

func TestListProcessesNtIncludesSelf(t *testing.T) {
	procs, ok := listProcessesNt()
	if !ok || len(procs) == 0 {
		t.Fatalf("listProcessesNt returned ok=%v len=%d, want non-empty", ok, len(procs))
	}
	selfPID := uint32(os.Getpid())
	for _, p := range procs {
		if p.PID == selfPID {
			if p.WorkingSetBytes == 0 {
				t.Fatalf("self process %d has zero WorkingSetBytes: %+v", selfPID, p)
			}
			if p.PrivateBytes == 0 {
				t.Fatalf("self process %d has zero PrivateBytes: %+v", selfPID, p)
			}
			if p.CreateTime == 0 {
				t.Fatalf("self process %d has zero CreateTime: %+v", selfPID, p)
			}
			return
		}
	}
	t.Fatalf("self PID %d not found in %d processes", selfPID, len(procs))
}

func TestForegroundHookProcResolvableAndSafe(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := procSetWinEventHook.Find(); err != nil {
		t.Fatalf("SetWinEventHook not found: %v", err)
	}
	if err := procUnhookWinEvent.Find(); err != nil {
		t.Fatalf("UnhookWinEvent not found: %v", err)
	}
	cb := syscall.NewCallback(foregroundEventProc)
	hook, _, _ := procSetWinEventHook.Call(
		eventSystemForeground,
		eventSystemForeground,
		0,
		cb,
		0,
		0,
		winEventOutOfContext|winEventSkipOwnProcess,
	)
	if hook != 0 {
		procUnhookWinEvent.Call(hook)
	}
}

func TestLowMemoryNotificationHandleLifecycle(t *testing.T) {
	const waitFailed = 0xFFFFFFFF

	if err := procCreateMemoryResourceNotification.Find(); err != nil {
		t.Fatalf("CreateMemoryResourceNotification not found: %v", err)
	}
	if err := procWaitForSingleObject.Find(); err != nil {
		t.Fatalf("WaitForSingleObject not found: %v", err)
	}
	h, _, err := procCreateMemoryResourceNotification.Call(lowMemoryResourceNotification)
	if h == 0 || h == ^uintptr(0) {
		t.Fatalf("CreateMemoryResourceNotification failed: handle=%#x err=%v", h, err)
	}
	defer procCloseHandle.Call(h)

	res, _, _ := procWaitForSingleObject.Call(h, 0)
	if res == waitFailed {
		t.Fatalf("WaitForSingleObject returned WAIT_FAILED")
	}
}
