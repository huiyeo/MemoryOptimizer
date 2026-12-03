package main

import (
	"testing"
	"unsafe"
)

// 固定的 NTSTATUS 值，用于断言失败原因被原样带回 caller。
const statusAccessDenied uintptr = 0xC0000022

// recordingSetter 按调用顺序记录每个 (信息类, 缓冲区内容)，并按预先给定的状态码返回。
type recordingSetter struct {
	statuses []uintptr
	calls    []recordedCall
}

type recordedCall struct {
	infoClass uintptr
	value     int32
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

func TestKernelCleanupAllStepsSucceed(t *testing.T) {
	setter := &recordingSetter{}
	outcome, failures := runKernelMemoryCleanup(grantAll, setter.set)

	if outcome != KernelCleaned {
		t.Fatalf("outcome = %s, want cleaned", outcome)
	}
	if len(failures) != 0 {
		t.Fatalf("failures = %v, want none", failures)
	}
	if len(setter.calls) != 6 {
		t.Fatalf("calls = %d, want 6", len(setter.calls))
	}
	wantCommands := []int32{
		memoryEmptyWorkingSets,
		memoryFlushModifiedList,
		memoryPurgeStandbyList,
		memoryPurgeLowPriorityStandbyList,
	}
	memoryPositions := []int{0, 2, 3, 4}
	for i, want := range wantCommands {
		call := setter.calls[memoryPositions[i]]
		if call.infoClass != systemMemoryListInformation {
			t.Fatalf("call %d class = %d, want %d", memoryPositions[i], call.infoClass, systemMemoryListInformation)
		}
		if call.value != want {
			t.Fatalf("call %d command = %d, want %d", memoryPositions[i], call.value, want)
		}
	}
	if setter.calls[1].infoClass != systemFileCacheInformation {
		t.Fatalf("call 1 class = %d, want %d", setter.calls[1].infoClass, systemFileCacheInformation)
	}
	if setter.calls[5].infoClass != systemCombinePhysicalMemoryInformation {
		t.Fatalf("call 5 class = %d, want %d", setter.calls[5].infoClass, systemCombinePhysicalMemoryInformation)
	}
}

func TestKernelCleanupRecordsEachFailedStep(t *testing.T) {
	setter := &recordingSetter{statuses: []uintptr{0, statusAccessDenied, 0, statusAccessDenied, 0, 0}}
	outcome, failures := runKernelMemoryCleanup(grantAll, setter.set)

	if outcome != KernelCleaned {
		t.Fatalf("outcome = %s, want cleaned because some steps succeeded", outcome)
	}
	want := []KernelFailure{
		{Step: stepFlushFileCache, Status: statusAccessDenied},
		{Step: stepPurgeStandbyList, Status: statusAccessDenied},
	}
	assertFailures(t, failures, want)
	if len(setter.calls) != 6 {
		t.Fatalf("calls = %d, want 6: a failed step must not stop later steps", len(setter.calls))
	}
}

func TestKernelCleanupAllStepsFail(t *testing.T) {
	setter := &recordingSetter{statuses: []uintptr{statusAccessDenied, statusAccessDenied, statusAccessDenied, statusAccessDenied, statusAccessDenied, statusAccessDenied}}
	outcome, failures := runKernelMemoryCleanup(grantAll, setter.set)

	if outcome != KernelFailed {
		t.Fatalf("outcome = %s, want failed", outcome)
	}
	if len(failures) != 6 {
		t.Fatalf("failures = %d, want 6", len(failures))
	}
}

func TestKernelCleanupPrivilegesDenied(t *testing.T) {
	setter := &recordingSetter{}
	outcome, failures := runKernelMemoryCleanup(denyAll, setter.set)

	if outcome != KernelCleaned {
		t.Fatalf("outcome = %s, want cleaned", outcome)
	}
	if len(failures) != len(kernelPrivileges) {
		t.Fatalf("privilege failures = %d, want %d", len(failures), len(kernelPrivileges))
	}
	for _, failure := range failures {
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
