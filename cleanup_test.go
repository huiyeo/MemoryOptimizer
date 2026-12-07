package main

import (
	"testing"
	"unsafe"
)

const statusAccessDenied uintptr = 0xC0000022

type recordedCall struct {
	infoClass uintptr
	value     int32
}

type recordingSetter struct {
	statuses []uintptr
	calls    []recordedCall
}

func (r *recordingSetter) set(infoClass uintptr, buf unsafe.Pointer, size uintptr) uintptr {
	var value int32
	if buf != nil && size >= unsafe.Sizeof(value) {
		value = *(*int32)(buf)
	}
	r.calls = append(r.calls, recordedCall{infoClass: infoClass, value: value})
	if len(r.statuses) == 0 {
		return 0
	}
	status := r.statuses[0]
	r.statuses = r.statuses[1:]
	return status
}

func grantAll(names []string) []KernelFailure {
	return nil
}

func denyAll(names []string) []KernelFailure {
	failures := []KernelFailure{}
	for range names {
		failures = append(failures, KernelFailure{Step: stepReleasePrivileges, Status: errNotAllAssigned})
	}
	return failures
}

func TestKernelStepsTierLightCombineFirst(t *testing.T) {
	privs := privilegesForTier(TierLight)
	if len(privs) != 2 || privs[0] != "SeDebugPrivilege" || privs[1] != "SeProfileSingleProcessPrivilege" {
		t.Fatalf("privilegesForTier(TierLight) = %v, want SeDebugPrivilege + SeProfileSingleProcessPrivilege", privs)
	}
	setter := &recordingSetter{}
	outcome, failures := runKernelSteps(kernelStepOptions{
		Tier:             TierLight,
		Trigger:          TriggerAuto,
		DiskSafeForFlush: true,
	}, setter.set)

	if outcome != KernelCleaned || len(failures) != 0 {
		t.Fatalf("outcome=%s failures=%v, want cleaned/none", outcome, failures)
	}
	if len(setter.calls) != 2 {
		t.Fatalf("calls = %d, want 2", len(setter.calls))
	}
	if setter.calls[0].infoClass != systemCombinePhysicalMemoryInformation {
		t.Fatalf("call 0 class = %d, want CombinePhysicalMemory (%d)", setter.calls[0].infoClass, systemCombinePhysicalMemoryInformation)
	}
	if setter.calls[1].infoClass != systemMemoryListInformation || setter.calls[1].value != memoryPurgeLowPriorityStandbyList {
		t.Fatalf("call 1 = %+v, want PurgeLowPriorityStandbyList", setter.calls[1])
	}
}

func TestKernelStepsTierBalancedManualFlushesModified(t *testing.T) {
	privs := privilegesForTier(TierBalanced)
	if len(privs) != 3 {
		t.Fatalf("privilegesForTier(TierBalanced) = %v, want 3 privileges", privs)
	}
	setter := &recordingSetter{}
	outcome, failures := runKernelSteps(kernelStepOptions{
		Tier:             TierBalanced,
		Trigger:          TriggerManual,
		DiskSafeForFlush: true,
	}, setter.set)

	if outcome != KernelCleaned || len(failures) != 0 {
		t.Fatalf("outcome=%s failures=%v, want cleaned/none", outcome, failures)
	}
	if len(setter.calls) != 5 {
		t.Fatalf("calls = %d, want 5 (Combine, FileCache, RegistryCache, ModifiedList, LowPriorityStandby)", len(setter.calls))
	}
	if setter.calls[0].infoClass != systemCombinePhysicalMemoryInformation {
		t.Fatalf("call 0 class = %d, want %d", setter.calls[0].infoClass, systemCombinePhysicalMemoryInformation)
	}
	if setter.calls[1].infoClass != systemFileCacheInformation {
		t.Fatalf("call 1 class = %d, want %d", setter.calls[1].infoClass, systemFileCacheInformation)
	}
	if setter.calls[2].infoClass != systemRegistryReconciliationInformation {
		t.Fatalf("call 2 class = %d, want %d", setter.calls[2].infoClass, systemRegistryReconciliationInformation)
	}
	if setter.calls[3].infoClass != systemMemoryListInformation || setter.calls[3].value != memoryFlushModifiedList {
		t.Fatalf("call 3 = %+v, want FlushModifiedList", setter.calls[3])
	}
	if setter.calls[4].infoClass != systemMemoryListInformation || setter.calls[4].value != memoryPurgeLowPriorityStandbyList {
		t.Fatalf("call 4 = %+v, want PurgeLowPriorityStandbyList", setter.calls[4])
	}
}

func TestKernelStepsTierBalancedAutoSkipsFlushModified(t *testing.T) {
	setter := &recordingSetter{}
	outcome, failures := runKernelSteps(kernelStepOptions{
		Tier:             TierBalanced,
		Trigger:          TriggerAuto,
		DiskSafeForFlush: true,
	}, setter.set)

	if outcome != KernelCleaned || len(failures) != 0 {
		t.Fatalf("outcome=%s failures=%v, want cleaned/none", outcome, failures)
	}
	if len(setter.calls) != 4 {
		t.Fatalf("calls = %d, want 4 (Combine, FileCache, RegistryCache, LowPriorityStandby)", len(setter.calls))
	}
	for _, call := range setter.calls {
		if call.infoClass == systemMemoryListInformation && call.value == memoryFlushModifiedList {
			t.Fatalf("auto TierBalanced must not invoke FlushModifiedList")
		}
	}
}

func TestKernelStepsDiskUnsafeSkipsFlushModifiedWithoutFailure(t *testing.T) {
	setter := &recordingSetter{}
	outcome, failures := runKernelSteps(kernelStepOptions{
		Tier:                 TierAggressive,
		Trigger:              TriggerManual,
		IncludeGlobalEmptyWS: true,
		DiskSafeForFlush:     false,
	}, setter.set)

	if outcome != KernelCleaned || len(failures) != 0 {
		t.Fatalf("outcome=%s failures=%v, want cleaned/none", outcome, failures)
	}
	// Pass 1: Combine, EmptyWorkingSets, FileCache, RegistryCache, PurgeStandbyList (5)
	// Pass 2 fallback (no query func): PurgeStandbyList only (1) -> total 6
	if len(setter.calls) != 6 {
		t.Fatalf("calls = %d, want 6", len(setter.calls))
	}
	for _, call := range setter.calls {
		if call.infoClass == systemMemoryListInformation && call.value == memoryFlushModifiedList {
			t.Fatalf("FlushModifiedList must be skipped when system disk is unsafe")
		}
	}
}

func TestKernelStepsTierAggressiveTwoPassFallbackWithGlobalEmptyWS(t *testing.T) {
	settled := 0
	setter := &recordingSetter{}
	outcome, failures := runKernelSteps(kernelStepOptions{
		Tier:                 TierAggressive,
		Trigger:              TriggerManual,
		IncludeGlobalEmptyWS: true,
		DiskSafeForFlush:     true,
		Settle:               func() { settled++ },
	}, setter.set)

	if outcome != KernelCleaned || len(failures) != 0 {
		t.Fatalf("outcome=%s failures=%v, want cleaned/none", outcome, failures)
	}
	if settled != 1 {
		t.Fatalf("settled = %d, want 1 between pass 1 and pass 2", settled)
	}
	// Pass 1: Combine, EmptyWorkingSets, FileCache, RegistryCache, ModifiedList, StandbyList
	// Pass 2 (fallback when QueryMemoryList is nil): ModifiedList, StandbyList
	if len(setter.calls) != 8 {
		t.Fatalf("calls = %d, want 8", len(setter.calls))
	}
	if setter.calls[0].infoClass != systemCombinePhysicalMemoryInformation {
		t.Fatalf("call 0 class = %d, want CombinePhysicalMemory (%d)", setter.calls[0].infoClass, systemCombinePhysicalMemoryInformation)
	}
	if setter.calls[1].infoClass != systemMemoryListInformation || setter.calls[1].value != memoryEmptyWorkingSets {
		t.Fatalf("call 1 = %+v, want MemoryEmptyWorkingSets", setter.calls[1])
	}
	if setter.calls[2].infoClass != systemFileCacheInformation {
		t.Fatalf("call 2 class = %d, want %d", setter.calls[2].infoClass, systemFileCacheInformation)
	}
	if setter.calls[3].infoClass != systemRegistryReconciliationInformation {
		t.Fatalf("call 3 class = %d, want %d", setter.calls[3].infoClass, systemRegistryReconciliationInformation)
	}
	if setter.calls[4].infoClass != systemMemoryListInformation || setter.calls[4].value != memoryFlushModifiedList {
		t.Fatalf("call 4 = %+v, want FlushModifiedList", setter.calls[4])
	}
	if setter.calls[5].infoClass != systemMemoryListInformation || setter.calls[5].value != memoryPurgeStandbyList {
		t.Fatalf("call 5 = %+v, want PurgeStandbyList", setter.calls[5])
	}
	if setter.calls[6].infoClass != systemMemoryListInformation || setter.calls[6].value != memoryFlushModifiedList {
		t.Fatalf("call 6 = %+v, want pass-2 FlushModifiedList", setter.calls[6])
	}
	if setter.calls[7].infoClass != systemMemoryListInformation || setter.calls[7].value != memoryPurgeStandbyList {
		t.Fatalf("call 7 = %+v, want pass-2 PurgeStandbyList", setter.calls[7])
	}
	for _, call := range setter.calls {
		if call.infoClass == systemMemoryListInformation && call.value == memoryPurgeLowPriorityStandbyList {
			t.Fatalf("unexpected redundant PurgeLowPriorityStandbyList in TierAggressive")
		}
	}
}

func TestKernelStepsTierAggressiveConditionalPass2(t *testing.T) {
	t.Run("skips pass-2 when residuals below thresholds", func(t *testing.T) {
		setter := &recordingSetter{}
		outcome, failures := runKernelSteps(kernelStepOptions{
			Tier:                 TierAggressive,
			Trigger:              TriggerManual,
			IncludeGlobalEmptyWS: true,
			DiskSafeForFlush:     true,
			QueryMemoryList: func() MemoryListStats {
				return MemoryListStats{
					Valid:         true,
					ModifiedBytes: 16 * 1024 * 1024,
					StandbyBytes:  32 * 1024 * 1024,
				}
			},
		}, setter.set)
		if outcome != KernelCleaned || len(failures) != 0 {
			t.Fatalf("outcome=%s failures=%v, want cleaned/none", outcome, failures)
		}
		if len(setter.calls) != 6 {
			t.Fatalf("calls = %d, want 6 (pass-2 skipped)", len(setter.calls))
		}
	})

	t.Run("runs standby-only pass-2 when only standby exceeds threshold", func(t *testing.T) {
		setter := &recordingSetter{}
		outcome, failures := runKernelSteps(kernelStepOptions{
			Tier:                 TierAggressive,
			Trigger:              TriggerManual,
			IncludeGlobalEmptyWS: true,
			DiskSafeForFlush:     true,
			QueryMemoryList: func() MemoryListStats {
				return MemoryListStats{
					Valid:         true,
					ModifiedBytes: 8 * 1024 * 1024,
					StandbyBytes:  256 * 1024 * 1024,
				}
			},
		}, setter.set)
		if outcome != KernelCleaned || len(failures) != 0 {
			t.Fatalf("outcome=%s failures=%v, want cleaned/none", outcome, failures)
		}
		if len(setter.calls) != 7 {
			t.Fatalf("calls = %d, want 7 (pass-2 PurgeStandbyList only)", len(setter.calls))
		}
		if setter.calls[6].infoClass != systemMemoryListInformation || setter.calls[6].value != memoryPurgeStandbyList {
			t.Fatalf("call 6 = %+v, want pass-2 PurgeStandbyList", setter.calls[6])
		}
	})

	t.Run("runs full pass-2 when modified exceeds threshold", func(t *testing.T) {
		setter := &recordingSetter{}
		outcome, failures := runKernelSteps(kernelStepOptions{
			Tier:                 TierAggressive,
			Trigger:              TriggerManual,
			IncludeGlobalEmptyWS: true,
			DiskSafeForFlush:     true,
			QueryMemoryList: func() MemoryListStats {
				return MemoryListStats{
					Valid:         true,
					ModifiedBytes: 128 * 1024 * 1024,
					StandbyBytes:  16 * 1024 * 1024,
				}
			},
		}, setter.set)
		if outcome != KernelCleaned || len(failures) != 0 {
			t.Fatalf("outcome=%s failures=%v, want cleaned/none", outcome, failures)
		}
		if len(setter.calls) != 8 {
			t.Fatalf("calls = %d, want 8 (pass-2 FlushModifiedList + PurgeStandbyList)", len(setter.calls))
		}
	})
}

func TestKernelStepsRecordsEachFailedStep(t *testing.T) {
	// Order without global EmptyWS: Combine, FileCache, RegistryCache, ModifiedList, StandbyList, Pass2 ModifiedList, Pass2 StandbyList
	setter := &recordingSetter{statuses: []uintptr{0, statusAccessDenied, 0, 0, statusAccessDenied, 0, 0}}
	outcome, failures := runKernelSteps(kernelStepOptions{
		Tier:             TierAggressive,
		Trigger:          TriggerAuto,
		DiskSafeForFlush: true,
	}, setter.set)

	if outcome != KernelCleaned {
		t.Fatalf("outcome = %s, want cleaned because some steps succeeded", outcome)
	}
	want := []KernelFailure{
		{Step: stepFlushFileCache, Status: statusAccessDenied},
		{Step: stepPurgeStandbyList, Status: statusAccessDenied},
	}
	assertFailures(t, failures, want)
	if len(setter.calls) != 7 {
		t.Fatalf("calls = %d, want 7: a failed step must not stop later steps", len(setter.calls))
	}
}

func TestKernelStepsAllStepsFail(t *testing.T) {
	setter := &recordingSetter{statuses: []uintptr{
		statusAccessDenied, statusAccessDenied, statusAccessDenied,
		statusAccessDenied, statusAccessDenied, statusAccessDenied, statusAccessDenied,
	}}
	outcome, failures := runKernelSteps(kernelStepOptions{
		Tier:             TierAggressive,
		Trigger:          TriggerAuto,
		DiskSafeForFlush: true,
	}, setter.set)

	if outcome != KernelFailed {
		t.Fatalf("outcome = %s, want failed", outcome)
	}
	if len(failures) != 7 {
		t.Fatalf("failures = %d, want 7", len(failures))
	}
}

func TestRunMemoryOptimizationRecordsDeniedPrivileges(t *testing.T) {
	probe := &fakeProbe{
		snapshots: []MemorySnapshot{{AvailBytes: 100}, {AvailBytes: 200}},
		elevated:  true,
		trimmed:   2,
	}
	setter := &recordingSetter{}
	res := runMemoryOptimization(TierBalanced, TriggerManual, denyAll, setter.set, probe.asProbe())

	if res.Kernel != KernelCleaned {
		t.Fatalf("Kernel = %s, want cleaned", res.Kernel)
	}
	wantPrivs := privilegesForTier(TierBalanced)
	if len(res.KernelFails) != len(wantPrivs) {
		t.Fatalf("privilege failures = %d, want %d", len(res.KernelFails), len(wantPrivs))
	}
	for _, failure := range res.KernelFails {
		if failure.Step != stepReleasePrivileges {
			t.Fatalf("step = %s, want privileges", failure.Step)
		}
		if failure.Status != uintptr(errNotAllAssigned) {
			t.Fatalf("status = %#x, want %#x", failure.Status, errNotAllAssigned)
		}
	}
}

func TestKernelOutcomeHasNoCleanedWhenNothingRan(t *testing.T) {
	if KernelSkipped == KernelCleaned || KernelSkipped == KernelFailed {
		t.Fatalf("KernelSkipped must be distinct from the cleanup outcomes")
	}
}

func TestDiskSpaceSafetyAndBorderlessHelpers(t *testing.T) {
	const gb = uint64(1024 * 1024 * 1024)
	if !isDiskSpaceSafe(10*gb, 100*gb, 2048, 5) {
		t.Fatalf("10GB / 100GB should be safe for flush")
	}
	if isDiskSpaceSafe(1*gb, 100*gb, 2048, 5) {
		t.Fatalf("1GB free must be rejected by 2048MB floor")
	}
	if isDiskSpaceSafe(4*gb, 100*gb, 2048, 5) {
		t.Fatalf("4%% free must be rejected by 5%% floor")
	}
	if !isDiskSpaceSafe(500*1024*1024, 100*gb, 0, 0) {
		t.Fatalf("disabled disk guard (0, 0) must allow flush")
	}

	if !isShellWindowClass("Progman") || !isShellWindowClass("workerw") || !isShellWindowClass("Shell_TrayWnd") {
		t.Fatalf("desktop/taskbar classes must be identified as shell windows")
	}
	if isShellWindowClass("UnrealWindow") {
		t.Fatalf("game window class must not be classified as shell window")
	}

	// Visible taskbar (work bottom < monitor bottom): covering full monitor is borderless fullscreen.
	if !isBorderlessFullscreenRect(0, 0, 1920, 1080, 0, 0, 1920, 1080, 0, 0, 1920, 1032, true, true) {
		t.Fatalf("window covering visible taskbar must be detected as borderless fullscreen")
	}
	// Normal maximized window above visible taskbar is NOT fullscreen.
	if isBorderlessFullscreenRect(0, 0, 1920, 1032, 0, 0, 1920, 1080, 0, 0, 1920, 1032, true, true) {
		t.Fatalf("normal maximized window above taskbar must not be fullscreen")
	}
	// Auto-hide taskbar (work == monitor): normal titled resizable window is NOT fullscreen, borderless IS.
	if isBorderlessFullscreenRect(0, 0, 1920, 1080, 0, 0, 1920, 1080, 0, 0, 1920, 1080, true, true) {
		t.Fatalf("normal titled resizable window over auto-hide taskbar must not be fullscreen")
	}
	if !isBorderlessFullscreenRect(0, 0, 1920, 1080, 0, 0, 1920, 1080, 0, 0, 1920, 1080, false, false) {
		t.Fatalf("borderless window over auto-hide taskbar must be detected as fullscreen")
	}
}

func assertFailures(t *testing.T, got []KernelFailure, want []KernelFailure) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("failures = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("failure %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
