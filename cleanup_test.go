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

func TestKernelStepsTierLight(t *testing.T) {
	privs := privilegesForTier(TierLight)
	if len(privs) != 2 || privs[0] != "SeDebugPrivilege" || privs[1] != "SeProfileSingleProcessPrivilege" {
		t.Fatalf("privilegesForTier(TierLight) = %v, want SeDebugPrivilege + SeProfileSingleProcessPrivilege", privs)
	}
	setter := &recordingSetter{}
	outcome, failures := runKernelSteps(TierLight, false, nil, setter.set)

	if outcome != KernelCleaned || len(failures) != 0 {
		t.Fatalf("outcome=%s failures=%v, want cleaned/none", outcome, failures)
	}
	if len(setter.calls) != 2 {
		t.Fatalf("calls = %d, want 2", len(setter.calls))
	}
	if setter.calls[0].infoClass != systemMemoryListInformation || setter.calls[0].value != memoryPurgeLowPriorityStandbyList {
		t.Fatalf("call 0 = %+v, want PurgeLowPriorityStandbyList", setter.calls[0])
	}
	if setter.calls[1].infoClass != systemCombinePhysicalMemoryInformation {
		t.Fatalf("call 1 class = %d, want %d", setter.calls[1].infoClass, systemCombinePhysicalMemoryInformation)
	}
}

func TestKernelStepsTierBalanced(t *testing.T) {
	privs := privilegesForTier(TierBalanced)
	if len(privs) != 3 {
		t.Fatalf("privilegesForTier(TierBalanced) = %v, want 3 privileges", privs)
	}
	setter := &recordingSetter{}
	outcome, failures := runKernelSteps(TierBalanced, false, nil, setter.set)

	if outcome != KernelCleaned || len(failures) != 0 {
		t.Fatalf("outcome=%s failures=%v, want cleaned/none", outcome, failures)
	}
	if len(setter.calls) != 5 {
		t.Fatalf("calls = %d, want 5 (FileCache, RegistryCache, ModifiedList, LowPriorityStandby, Combine)", len(setter.calls))
	}
	if setter.calls[0].infoClass != systemFileCacheInformation {
		t.Fatalf("call 0 class = %d, want %d", setter.calls[0].infoClass, systemFileCacheInformation)
	}
	if setter.calls[1].infoClass != systemRegistryReconciliationInformation {
		t.Fatalf("call 1 class = %d, want %d", setter.calls[1].infoClass, systemRegistryReconciliationInformation)
	}
	if setter.calls[2].infoClass != systemMemoryListInformation || setter.calls[2].value != memoryFlushModifiedList {
		t.Fatalf("call 2 = %+v, want FlushModifiedList", setter.calls[2])
	}
	if setter.calls[3].infoClass != systemMemoryListInformation || setter.calls[3].value != memoryPurgeLowPriorityStandbyList {
		t.Fatalf("call 3 = %+v, want PurgeLowPriorityStandbyList", setter.calls[3])
	}
	if setter.calls[4].infoClass != systemCombinePhysicalMemoryInformation {
		t.Fatalf("call 4 class = %d, want %d", setter.calls[4].infoClass, systemCombinePhysicalMemoryInformation)
	}
}

func TestKernelStepsTierAggressiveTwoPassWithGlobalEmptyWS(t *testing.T) {
	settled := 0
	setter := &recordingSetter{}
	outcome, failures := runKernelSteps(TierAggressive, true, func() { settled++ }, setter.set)

	if outcome != KernelCleaned || len(failures) != 0 {
		t.Fatalf("outcome=%s failures=%v, want cleaned/none", outcome, failures)
	}
	if settled != 1 {
		t.Fatalf("settled = %d, want 1 between pass 1 and pass 2", settled)
	}
	// Pass 1: EmptyWorkingSets, FileCache, RegistryCache, ModifiedList, StandbyList, Combine
	// Pass 2: ModifiedList, StandbyList
	if len(setter.calls) != 8 {
		t.Fatalf("calls = %d, want 8", len(setter.calls))
	}
	if setter.calls[0].infoClass != systemMemoryListInformation || setter.calls[0].value != memoryEmptyWorkingSets {
		t.Fatalf("call 0 = %+v, want MemoryEmptyWorkingSets", setter.calls[0])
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
	if setter.calls[4].infoClass != systemMemoryListInformation || setter.calls[4].value != memoryPurgeStandbyList {
		t.Fatalf("call 4 = %+v, want PurgeStandbyList", setter.calls[4])
	}
	if setter.calls[5].infoClass != systemCombinePhysicalMemoryInformation {
		t.Fatalf("call 5 class = %d, want %d", setter.calls[5].infoClass, systemCombinePhysicalMemoryInformation)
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

func TestKernelStepsRecordsEachFailedStep(t *testing.T) {
	setter := &recordingSetter{statuses: []uintptr{statusAccessDenied, 0, 0, statusAccessDenied, 0, 0, 0}}
	outcome, failures := runKernelSteps(TierAggressive, false, nil, setter.set)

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
	outcome, failures := runKernelSteps(TierAggressive, false, nil, setter.set)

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
