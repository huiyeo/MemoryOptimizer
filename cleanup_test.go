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
	value := *(*int32)(buf)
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
	outcome, failures := runKernelSteps(TierLight, setter.set)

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
	outcome, failures := runKernelSteps(TierBalanced, setter.set)

	if outcome != KernelCleaned || len(failures) != 0 {
		t.Fatalf("outcome=%s failures=%v, want cleaned/none", outcome, failures)
	}
	if len(setter.calls) != 3 {
		t.Fatalf("calls = %d, want 3", len(setter.calls))
	}
	if setter.calls[0].infoClass != systemFileCacheInformation {
		t.Fatalf("call 0 class = %d, want %d", setter.calls[0].infoClass, systemFileCacheInformation)
	}
	if setter.calls[1].infoClass != systemMemoryListInformation || setter.calls[1].value != memoryPurgeLowPriorityStandbyList {
		t.Fatalf("call 1 = %+v, want PurgeLowPriorityStandbyList", setter.calls[1])
	}
	if setter.calls[2].infoClass != systemCombinePhysicalMemoryInformation {
		t.Fatalf("call 2 class = %d, want %d", setter.calls[2].infoClass, systemCombinePhysicalMemoryInformation)
	}
}

func TestKernelStepsTierAggressiveSkipsEmptyWorkingSetsAndRedundantLowPriority(t *testing.T) {
	setter := &recordingSetter{}
	outcome, failures := runKernelSteps(TierAggressive, setter.set)

	if outcome != KernelCleaned || len(failures) != 0 {
		t.Fatalf("outcome=%s failures=%v, want cleaned/none", outcome, failures)
	}
	if len(setter.calls) != 4 {
		t.Fatalf("calls = %d, want 4", len(setter.calls))
	}
	if setter.calls[0].infoClass != systemFileCacheInformation {
		t.Fatalf("call 0 class = %d, want %d", setter.calls[0].infoClass, systemFileCacheInformation)
	}
	if setter.calls[1].infoClass != systemMemoryListInformation || setter.calls[1].value != memoryFlushModifiedList {
		t.Fatalf("call 1 = %+v, want FlushModifiedList", setter.calls[1])
	}
	if setter.calls[2].infoClass != systemMemoryListInformation || setter.calls[2].value != memoryPurgeStandbyList {
		t.Fatalf("call 2 = %+v, want PurgeStandbyList", setter.calls[2])
	}
	if setter.calls[3].infoClass != systemCombinePhysicalMemoryInformation {
		t.Fatalf("call 3 class = %d, want %d", setter.calls[3].infoClass, systemCombinePhysicalMemoryInformation)
	}
	for _, call := range setter.calls {
		if call.infoClass == systemMemoryListInformation && (call.value == 2 || call.value == memoryPurgeLowPriorityStandbyList) {
			t.Fatalf("unexpected redundant/unsafe memory list command %d in TierAggressive", call.value)
		}
	}
}

func TestKernelStepsRecordsEachFailedStep(t *testing.T) {
	setter := &recordingSetter{statuses: []uintptr{statusAccessDenied, 0, statusAccessDenied, 0}}
	outcome, failures := runKernelSteps(TierAggressive, setter.set)

	if outcome != KernelCleaned {
		t.Fatalf("outcome = %s, want cleaned because some steps succeeded", outcome)
	}
	want := []KernelFailure{
		{Step: stepFlushFileCache, Status: statusAccessDenied},
		{Step: stepPurgeStandbyList, Status: statusAccessDenied},
	}
	assertFailures(t, failures, want)
	if len(setter.calls) != 4 {
		t.Fatalf("calls = %d, want 4: a failed step must not stop later steps", len(setter.calls))
	}
}

func TestKernelStepsAllStepsFail(t *testing.T) {
	setter := &recordingSetter{statuses: []uintptr{statusAccessDenied, statusAccessDenied, statusAccessDenied, statusAccessDenied}}
	outcome, failures := runKernelSteps(TierAggressive, setter.set)

	if outcome != KernelFailed {
		t.Fatalf("outcome = %s, want failed", outcome)
	}
	if len(failures) != 4 {
		t.Fatalf("failures = %d, want 4", len(failures))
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
