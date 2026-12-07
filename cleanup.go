package main

import "unsafe"

const (
	// NtSetSystemInformation classes (same core Windows APIs as PCL2 / Mem Reduct)
	systemFileCacheInformation              = 21
	systemMemoryListInformation             = 80
	systemCombinePhysicalMemoryInformation  = 130
	systemRegistryReconciliationInformation = 155

	// SYSTEM_MEMORY_LIST_COMMAND values
	memoryEmptyWorkingSets            int32 = 2
	memoryFlushModifiedList           int32 = 3
	memoryPurgeStandbyList            int32 = 4
	memoryPurgeLowPriorityStandbyList int32 = 5

	// AdjustTokenPrivileges reports this when the token does not hold the privilege.
	errNotAllAssigned = 1300
	// ERROR_INVALID_NAME, reported for a privilege name that is not a valid wide string.
	errorInvalidName = 123
)

type systemFileCacheInfo struct {
	CurrentSize                           uintptr
	PeakSize                              uintptr
	PageFaultCount                        uint32
	MinimumWorkingSet                     uintptr
	MaximumWorkingSet                     uintptr
	CurrentSizeIncludingTransitionInPages uintptr
	PeakSizeIncludingTransitionInPages    uintptr
	TransitionRePurposeCount              uint32
	Flags                                 uint32
}

type memoryCombineInfoEx struct {
	Handle        uintptr
	PagesCombined uintptr
	Flags         uint64
}

// MemorySnapshot holds physical RAM statistics.
type MemorySnapshot struct {
	TotalBytes uint64
	AvailBytes uint64
	UsedBytes  uint64
	LoadPct    uint32
}

// KernelOutcome is the overall result of the kernel memory cleanup.
type KernelOutcome uint8

const (
	// KernelSkipped means the process is not elevated and cleanup never ran.
	KernelSkipped KernelOutcome = iota
	// KernelFailed means cleanup ran and every step failed.
	KernelFailed
	// KernelCleaned means cleanup ran and at least one step succeeded.
	KernelCleaned
)

func (o KernelOutcome) String() string {
	switch o {
	case KernelSkipped:
		return "skipped"
	case KernelFailed:
		return "failed"
	case KernelCleaned:
		return "cleaned"
	}
	return "unknown"
}

// KernelStep identifies one step of the kernel memory cleanup.
type KernelStep uint8

const (
	stepReleasePrivileges KernelStep = iota
	stepEmptyWorkingSets
	stepFlushFileCache
	stepFlushRegistryCache
	stepFlushModifiedList
	stepPurgeStandbyList
	stepPurgeLowPriorityStandbyList
	stepCombinePhysicalMemory
)

func (s KernelStep) String() string {
	switch s {
	case stepReleasePrivileges:
		return "privileges"
	case stepEmptyWorkingSets:
		return "empty-working-sets"
	case stepFlushFileCache:
		return "flush-file-cache"
	case stepFlushRegistryCache:
		return "flush-registry-cache"
	case stepFlushModifiedList:
		return "flush-modified-list"
	case stepPurgeStandbyList:
		return "purge-standby-list"
	case stepPurgeLowPriorityStandbyList:
		return "purge-low-priority-standby-list"
	case stepCombinePhysicalMemory:
		return "combine-physical-memory"
	}
	return "unknown"
}

// KernelFailure records why one step of the kernel memory cleanup failed.
type KernelFailure struct {
	Step   KernelStep
	Status uintptr
}

// OptimizeResult holds before/after results of memory optimization.
type OptimizeResult struct {
	Before       MemorySnapshot
	After        MemorySnapshot
	FreedBytes   int64
	Elevated     bool
	TrimmedProcs int
	SkippedProcs int
	Tier         CleanupTier
	Trigger      TriggerSource
	Kernel       KernelOutcome
	KernelFails  []KernelFailure
}

// enablePrivileges is the seam tests use to decide which privileges a token holds.
type enablePrivileges func(names []string) []KernelFailure

// privilegesForTier returns the least-privilege set required by the given tier.
func privilegesForTier(tier CleanupTier) []string {
	switch tier {
	case TierLight:
		return []string{
			"SeDebugPrivilege",
			"SeProfileSingleProcessPrivilege",
		}
	default:
		return []string{
			"SeDebugPrivilege",
			"SeProfileSingleProcessPrivilege",
			"SeIncreaseQuotaPrivilege",
		}
	}
}

// setSystemInformation is the seam around one NtSetSystemInformation call. It returns the
// NTSTATUS of the call.
type setSystemInformation func(infoClass uintptr, buf unsafe.Pointer, size uintptr) uintptr

// runKernelSteps runs the kernel cleanup steps matching tier.
// A failing step does not stop the remaining steps so failures remain observable.
func runKernelSteps(tier CleanupTier, includeGlobalEmptyWS bool, settle func(), setInfo setSystemInformation) (KernelOutcome, []KernelFailure) {
	failures := []KernelFailure{}
	succeeded := 0

	runStep := func(step KernelStep, infoClass uintptr, buf unsafe.Pointer, size uintptr) {
		if status := setInfo(infoClass, buf, size); status == 0 {
			succeeded++
		} else {
			failures = append(failures, KernelFailure{Step: step, Status: status})
		}
	}

	if includeGlobalEmptyWS {
		cmd := memoryEmptyWorkingSets
		runStep(stepEmptyWorkingSets, systemMemoryListInformation, unsafe.Pointer(&cmd), unsafe.Sizeof(cmd))
	}

	if tier == TierBalanced || tier == TierAggressive {
		cacheInfo := systemFileCacheInfo{
			MinimumWorkingSet: ^uintptr(0),
			MaximumWorkingSet: ^uintptr(0),
		}
		runStep(stepFlushFileCache, systemFileCacheInformation, unsafe.Pointer(&cacheInfo), unsafe.Sizeof(cacheInfo))
		runStep(stepFlushRegistryCache, systemRegistryReconciliationInformation, nil, 0)

		cmd := memoryFlushModifiedList
		runStep(stepFlushModifiedList, systemMemoryListInformation, unsafe.Pointer(&cmd), unsafe.Sizeof(cmd))
	}

	if tier == TierAggressive {
		cmd := memoryPurgeStandbyList
		runStep(stepPurgeStandbyList, systemMemoryListInformation, unsafe.Pointer(&cmd), unsafe.Sizeof(cmd))
	} else {
		// Light and Balanced only purge the low-priority standby list, avoiding eviction of hot standby pages.
		cmd := memoryPurgeLowPriorityStandbyList
		runStep(stepPurgeLowPriorityStandbyList, systemMemoryListInformation, unsafe.Pointer(&cmd), unsafe.Sizeof(cmd))
	}

	var combineInfo memoryCombineInfoEx
	runStep(stepCombinePhysicalMemory, systemCombinePhysicalMemoryInformation, unsafe.Pointer(&combineInfo), unsafe.Sizeof(combineInfo))

	if tier == TierAggressive {
		if settle != nil {
			settle()
		}
		cmd := memoryFlushModifiedList
		runStep(stepFlushModifiedList, systemMemoryListInformation, unsafe.Pointer(&cmd), unsafe.Sizeof(cmd))

		cmd = memoryPurgeStandbyList
		runStep(stepPurgeStandbyList, systemMemoryListInformation, unsafe.Pointer(&cmd), unsafe.Sizeof(cmd))
	}

	return kernelOutcome(succeeded), failures
}

func kernelOutcome(succeeded int) KernelOutcome {
	if succeeded > 0 {
		return KernelCleaned
	}
	return KernelFailed
}

// systemProbe is the seam around the external reads runMemoryOptimization needs.
type systemProbe struct {
	snapshot func() MemorySnapshot
	elevated func() bool
	trim     func(tier CleanupTier, trigger TriggerSource) (trimmed int, skipped int)
	settle   func()
}

// runMemoryOptimization orchestrates privilege setup -> working-set reclamation -> tiered kernel cleanup -> settle.
func runMemoryOptimization(tier CleanupTier, trigger TriggerSource, privileges enablePrivileges, setInfo setSystemInformation, probe systemProbe) OptimizeResult {
	before := probe.snapshot()
	elevated := probe.elevated()

	var privFails []KernelFailure
	if elevated {
		privFails = privileges(privilegesForTier(tier))
	}

	useGlobalKernelEmptyWS := elevated && tier == TierAggressive && trigger == TriggerManual

	var trimmed, skipped int
	if !useGlobalKernelEmptyWS {
		trimmed, skipped = probe.trim(tier, trigger)
	}

	kernel := KernelSkipped
	failures := []KernelFailure{}
	if elevated {
		var stepFails []KernelFailure
		kernel, stepFails = runKernelSteps(tier, useGlobalKernelEmptyWS, probe.settle, setInfo)
		failures = append(failures, privFails...)
		failures = append(failures, stepFails...)
	}

	if probe.settle != nil {
		probe.settle()
	}
	after := probe.snapshot()
	freed := int64(after.AvailBytes) - int64(before.AvailBytes)

	return OptimizeResult{
		Before:       before,
		After:        after,
		FreedBytes:   freed,
		Elevated:     elevated,
		TrimmedProcs: trimmed,
		SkippedProcs: skipped,
		Tier:         tier,
		Trigger:      trigger,
		Kernel:       kernel,
		KernelFails:  failures,
	}
}
