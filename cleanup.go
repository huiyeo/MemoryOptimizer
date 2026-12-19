package main

import (
	"strings"
	"unsafe"
)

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

const (
	// Pass-2 convergence thresholds for TierAggressive when NtQuerySystemInformation(80) succeeds.
	pass2MinModifiedBytes uint64 = 64 * 1024 * 1024  // 64 MB
	pass2MinStandbyBytes  uint64 = 128 * 1024 * 1024 // 128 MB
)

// MemorySnapshot holds physical RAM and commit-charge statistics.
type MemorySnapshot struct {
	TotalBytes       uint64
	AvailBytes       uint64
	UsedBytes        uint64
	LoadPct          uint32
	CommitTotalBytes uint64
	CommitLimitBytes uint64
	CommitPct        uint32
}

// MemoryListStats holds kernel page-list byte totals queried from SystemMemoryListInformation.
type MemoryListStats struct {
	Valid                   bool
	FreeBytes               uint64
	ModifiedBytes           uint64
	StandbyBytes            uint64
	LowPriorityStandbyBytes uint64
}

// PagingCounters holds cumulative system paging counters from SystemPerformanceInformation.
// Counters are 32-bit ULONG values in the kernel and wrap around; deltas must use uint32 arithmetic.
type PagingCounters struct {
	Valid          bool
	HardFaultPages uint32 // PageReadCount
	SoftFaults     uint32 // TransitionCount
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
	PagingBefore PagingCounters
	PagingAfter  PagingCounters
	ListsBefore  MemoryListStats
	ListsAfter   MemoryListStats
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

// shouldFlushModified gates FlushModifiedList so background Balanced runs avoid unnecessary
// SSD pagefile writes, and all tiers respect system disk free-space protection (ADR-0007).
func shouldFlushModified(tier CleanupTier, trigger TriggerSource, diskSafe bool) bool {
	if tier == TierLight || !diskSafe {
		return false
	}
	if tier == TierBalanced {
		return trigger == TriggerManual
	}
	return true
}

// pass2Decision decides which pass-2 steps TierAggressive needs after pass-1 settles.
// When kernel page-list stats are unavailable, it falls back to the unconditional ADR-0006 pass-2.
func pass2Decision(flushAllowed bool, stats MemoryListStats) (doFlush bool, doPurge bool) {
	if !stats.Valid {
		return flushAllowed, true
	}
	doFlush = flushAllowed && stats.ModifiedBytes >= pass2MinModifiedBytes
	doPurge = doFlush || stats.StandbyBytes >= pass2MinStandbyBytes
	return doFlush, doPurge
}

// computePercent calculates floor(used / total * 100), clamped to [0, 100].
func computePercent(used, total uint64) uint32 {
	if total == 0 || used == 0 {
		return 0
	}
	if used >= total {
		return 100
	}
	pct := uint32((float64(used) * 100.0) / float64(total))
	if pct > 100 {
		return 100
	}
	return pct
}

// isDiskSpaceSafe reports whether freeBytes/totalBytes meets both the absolute MB floor
// and free percentage floor configured for FlushModifiedList protection.
func isDiskSpaceSafe(freeBytes, totalBytes, minFreeMB uint64, minFreePct uint32) bool {
	if minFreeMB == 0 && minFreePct == 0 {
		return true
	}
	if minFreeMB > 0 && freeBytes < minFreeMB*1024*1024 {
		return false
	}
	if minFreePct > 0 && totalBytes > 0 && computePercent(freeBytes, totalBytes) < minFreePct {
		return false
	}
	return true
}

// isShellWindowClass reports whether className belongs to the Windows desktop or taskbar shell.
func isShellWindowClass(className string) bool {
	switch strings.ToLower(strings.TrimSpace(className)) {
	case "progman", "workerw", "shell_traywnd", "shell_secondarytraywnd":
		return true
	default:
		return false
	}
}

// isBorderlessFullscreenRect reports whether a foreground window covering monitor bounds
// represents a borderless fullscreen app rather than a normal maximized window over an auto-hide taskbar.
func isBorderlessFullscreenRect(winLeft, winTop, winRight, winBottom, monLeft, monTop, monRight, monBottom, workLeft, workTop, workRight, workBottom int32, hasCaption, hasThickFrame bool) bool {
	if monRight <= monLeft || monBottom <= monTop {
		return false
	}
	coversMonitor := winLeft <= monLeft && winTop <= monTop && winRight >= monRight && winBottom >= monBottom
	if !coversMonitor {
		return false
	}
	// If the taskbar visibly reserves work area, covering the full monitor proves the window sits over the taskbar.
	workEqualsMonitor := workLeft == monLeft && workTop == monTop && workRight == monRight && workBottom == monBottom
	if workEqualsMonitor && hasCaption && hasThickFrame {
		return false
	}
	return true
}

// kernelStepOptions configures the tiered kernel cleanup sequence.
type kernelStepOptions struct {
	Tier                 CleanupTier
	Trigger              TriggerSource
	IncludeGlobalEmptyWS bool
	DiskSafeForFlush     bool
	Settle               func()
	QueryMemoryList      func() MemoryListStats
}

func runCombinePhysicalMemory(setInfo setSystemInformation) (int, []KernelFailure) {
	var combineInfo memoryCombineInfoEx
	if status := setInfo(systemCombinePhysicalMemoryInformation, unsafe.Pointer(&combineInfo), unsafe.Sizeof(combineInfo)); status == 0 {
		return 1, nil
	} else {
		return 0, []KernelFailure{{Step: stepCombinePhysicalMemory, Status: status}}
	}
}

// runPostCombineKernelSteps runs the cache/list cleanup steps that execute after CombinePhysicalMemory
// and per-process working-set trimming (or global MemoryEmptyWorkingSets).
// It returns (succeededSteps, failures, alreadySettled).
func runPostCombineKernelSteps(opts kernelStepOptions, setInfo setSystemInformation) (int, []KernelFailure, bool) {
	failures := []KernelFailure{}
	succeeded := 0

	runStep := func(step KernelStep, infoClass uintptr, buf unsafe.Pointer, size uintptr) {
		if status := setInfo(infoClass, buf, size); status == 0 {
			succeeded++
		} else {
			failures = append(failures, KernelFailure{Step: step, Status: status})
		}
	}

	if opts.IncludeGlobalEmptyWS {
		cmd := memoryEmptyWorkingSets
		runStep(stepEmptyWorkingSets, systemMemoryListInformation, unsafe.Pointer(&cmd), unsafe.Sizeof(cmd))
	}

	flushAllowed := shouldFlushModified(opts.Tier, opts.Trigger, opts.DiskSafeForFlush)

	if opts.Tier == TierBalanced || opts.Tier == TierAggressive {
		cacheInfo := systemFileCacheInfo{
			MinimumWorkingSet: ^uintptr(0),
			MaximumWorkingSet: ^uintptr(0),
		}
		runStep(stepFlushFileCache, systemFileCacheInformation, unsafe.Pointer(&cacheInfo), unsafe.Sizeof(cacheInfo))
		runStep(stepFlushRegistryCache, systemRegistryReconciliationInformation, nil, 0)

		if flushAllowed {
			cmd := memoryFlushModifiedList
			runStep(stepFlushModifiedList, systemMemoryListInformation, unsafe.Pointer(&cmd), unsafe.Sizeof(cmd))
		}
	}

	if opts.Tier == TierAggressive {
		cmd := memoryPurgeStandbyList
		runStep(stepPurgeStandbyList, systemMemoryListInformation, unsafe.Pointer(&cmd), unsafe.Sizeof(cmd))
	} else {
		// Light and Balanced only purge the low-priority standby list, avoiding eviction of hot standby pages.
		cmd := memoryPurgeLowPriorityStandbyList
		runStep(stepPurgeLowPriorityStandbyList, systemMemoryListInformation, unsafe.Pointer(&cmd), unsafe.Sizeof(cmd))
	}

	alreadySettled := false
	if opts.Tier == TierAggressive {
		if opts.Settle != nil {
			opts.Settle()
		}
		var stats MemoryListStats
		if opts.QueryMemoryList != nil {
			stats = opts.QueryMemoryList()
		}
		doFlush, doPurge := pass2Decision(flushAllowed, stats)
		if doFlush {
			cmd := memoryFlushModifiedList
			runStep(stepFlushModifiedList, systemMemoryListInformation, unsafe.Pointer(&cmd), unsafe.Sizeof(cmd))
		}
		if doPurge {
			cmd := memoryPurgeStandbyList
			runStep(stepPurgeStandbyList, systemMemoryListInformation, unsafe.Pointer(&cmd), unsafe.Sizeof(cmd))
		}
		if !doFlush && !doPurge {
			alreadySettled = true
		}
	}

	return succeeded, failures, alreadySettled
}

// runKernelSteps runs the full kernel cleanup sequence (CombinePhysicalMemory first, then post-combine steps).
// A failing step does not stop the remaining steps so failures remain observable.
func runKernelSteps(opts kernelStepOptions, setInfo setSystemInformation) (KernelOutcome, []KernelFailure) {
	combineOK, combineFails := runCombinePhysicalMemory(setInfo)
	postOK, postFails, _ := runPostCombineKernelSteps(opts, setInfo)
	failures := make([]KernelFailure, 0, len(combineFails)+len(postFails))
	failures = append(failures, combineFails...)
	failures = append(failures, postFails...)
	return kernelOutcome(combineOK + postOK), failures
}

func kernelOutcome(succeeded int) KernelOutcome {
	if succeeded > 0 {
		return KernelCleaned
	}
	return KernelFailed
}

// systemProbe is the seam around the external reads runMemoryOptimization needs.
type systemProbe struct {
	snapshot        func() MemorySnapshot
	elevated        func() bool
	trim            func(tier CleanupTier, trigger TriggerSource) (trimmed int, skipped int)
	settle          func()
	canFlushDisk    func() bool
	memoryListStats func() MemoryListStats
	pagingCounters  func() PagingCounters
}

// runMemoryOptimization orchestrates privilege setup -> CombinePhysicalMemory -> working-set reclamation ->
// tiered kernel cleanup -> settle.
func runMemoryOptimization(tier CleanupTier, trigger TriggerSource, privileges enablePrivileges, setInfo setSystemInformation, probe systemProbe) OptimizeResult {
	before := probe.snapshot()
	var pagingBefore PagingCounters
	if probe.pagingCounters != nil {
		pagingBefore = probe.pagingCounters()
	}
	var listsBefore MemoryListStats
	if probe.memoryListStats != nil {
		listsBefore = probe.memoryListStats()
	}
	elevated := probe.elevated()

	var privFails []KernelFailure
	if elevated {
		privFails = privileges(privilegesForTier(tier))
	}

	useGlobalKernelEmptyWS := elevated && tier == TierAggressive && trigger == TriggerManual

	var combineOK int
	var combineFails []KernelFailure
	if elevated {
		// Deduplicate active resident pages before trimming/emptying working sets (ADR-0007).
		combineOK, combineFails = runCombinePhysicalMemory(setInfo)
	}

	var trimmed, skipped int
	if !useGlobalKernelEmptyWS {
		trimmed, skipped = probe.trim(tier, trigger)
	}

	kernel := KernelSkipped
	failures := []KernelFailure{}
	alreadySettled := false
	if elevated {
		diskSafe := true
		if shouldFlushModified(tier, trigger, true) && probe.canFlushDisk != nil {
			diskSafe = probe.canFlushDisk()
		}
		postOK, stepFails, settled := runPostCombineKernelSteps(kernelStepOptions{
			Tier:                 tier,
			Trigger:              trigger,
			IncludeGlobalEmptyWS: useGlobalKernelEmptyWS,
			DiskSafeForFlush:     diskSafe,
			Settle:               probe.settle,
			QueryMemoryList:      probe.memoryListStats,
		}, setInfo)
		alreadySettled = settled
		kernel = kernelOutcome(combineOK + postOK)
		failures = append(failures, privFails...)
		failures = append(failures, combineFails...)
		failures = append(failures, stepFails...)
	}

	if !alreadySettled && probe.settle != nil {
		probe.settle()
	}
	after := probe.snapshot()
	var pagingAfter PagingCounters
	if probe.pagingCounters != nil {
		pagingAfter = probe.pagingCounters()
	}
	var listsAfter MemoryListStats
	if probe.memoryListStats != nil {
		listsAfter = probe.memoryListStats()
	}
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
		PagingBefore: pagingBefore,
		PagingAfter:  pagingAfter,
		ListsBefore:  listsBefore,
		ListsAfter:   listsAfter,
	}
}
