package main

import (
	"syscall"
	"unsafe"
)

var (
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")
	modPsapi    = syscall.NewLazyDLL("psapi.dll")
	modNtdll    = syscall.NewLazyDLL("ntdll.dll")
	modAdvapi32 = syscall.NewLazyDLL("advapi32.dll")
	modShell32  = syscall.NewLazyDLL("shell32.dll")

	procGlobalMemoryStatusEx     = modKernel32.NewProc("GlobalMemoryStatusEx")
	procCreateToolhelp32Snapshot = modKernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW          = modKernel32.NewProc("Process32FirstW")
	procProcess32NextW           = modKernel32.NewProc("Process32NextW")
	procOpenProcess              = modKernel32.NewProc("OpenProcess")
	procCloseHandle              = modKernel32.NewProc("CloseHandle")
	procGetCurrentProcess        = modKernel32.NewProc("GetCurrentProcess")
	procEmptyWorkingSet          = modPsapi.NewProc("EmptyWorkingSet")
	procNtSetSystemInformation   = modNtdll.NewProc("NtSetSystemInformation")
	procOpenProcessToken         = modAdvapi32.NewProc("OpenProcessToken")
	procLookupPrivilegeValueW    = modAdvapi32.NewProc("LookupPrivilegeValueW")
	procAdjustTokenPrivileges    = modAdvapi32.NewProc("AdjustTokenPrivileges")
	procGetTokenInformation      = modAdvapi32.NewProc("GetTokenInformation")
	procShellExecuteW            = modShell32.NewProc("ShellExecuteW")
)

const (
	th32csSnapProcess = 0x00000002

	processQueryInformation        = 0x0400
	processQueryLimitedInformation = 0x1000
	processSetQuota                = 0x0100

	tokenAdjustPrivileges = 0x0020
	tokenQuery            = 0x0008
	sePrivilegeEnabled    = 0x00000002
	tokenElevationClass   = 20

	// NtSetSystemInformation classes (same core Windows APIs as PCL2 / PCL2-CE MemSwapService)
	systemFileCacheInformation             = 21
	systemMemoryListInformation            = 80
	systemCombinePhysicalMemoryInformation = 130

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

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

type processEntry32W struct {
	Size            uint32
	Usage           uint32
	ProcessID       uint32
	DefaultHeapID   uintptr
	ModuleID        uint32
	Threads         uint32
	ParentProcessID uint32
	PriClassBase    int32
	Flags           uint32
	ExeFile         [260]uint16
}

type luid struct {
	LowPart  uint32
	HighPart int32
}

type luidAndAttributes struct {
	Luid       luid
	Attributes uint32
}

type tokenPrivileges struct {
	PrivilegeCount uint32
	Privileges     [1]luidAndAttributes
}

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
	Kernel       KernelOutcome
	KernelFails  []KernelFailure
}

func getMemorySnapshot() MemorySnapshot {
	var st memoryStatusEx
	st.Length = uint32(unsafe.Sizeof(st))
	r, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&st)))
	if r == 0 {
		return MemorySnapshot{}
	}
	used := uint64(0)
	if st.TotalPhys >= st.AvailPhys {
		used = st.TotalPhys - st.AvailPhys
	}
	return MemorySnapshot{
		TotalBytes: st.TotalPhys,
		AvailBytes: st.AvailPhys,
		UsedBytes:  used,
		LoadPct:    st.MemoryLoad,
	}
}

func isElevated() bool {
	hProc, _, _ := procGetCurrentProcess.Call()
	var token uintptr
	r, _, _ := procOpenProcessToken.Call(hProc, tokenQuery, uintptr(unsafe.Pointer(&token)))
	if r == 0 {
		return false
	}
	defer procCloseHandle.Call(token)

	var elevation uint32
	var retLen uint32
	r, _, _ = procGetTokenInformation.Call(
		token,
		tokenElevationClass,
		uintptr(unsafe.Pointer(&elevation)),
		unsafe.Sizeof(elevation),
		uintptr(unsafe.Pointer(&retLen)),
	)
	return r != 0 && elevation != 0
}

// enableTokenPrivilege asks the process token for one privilege and reports whether the
// token now holds it. AdjustTokenPrivileges returns non-zero even when it assigns nothing,
// so the decision needs GetLastError: only ERROR_SUCCESS means granted.
func enableTokenPrivilege(name string) (bool, uintptr) {
	hProc, _, _ := procGetCurrentProcess.Call()
	var token uintptr
	r, _, _ := procOpenProcessToken.Call(hProc, tokenAdjustPrivileges|tokenQuery, uintptr(unsafe.Pointer(&token)))
	if r == 0 {
		return false, uintptr(windowsLastError())
	}
	defer procCloseHandle.Call(token)

	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return false, errorInvalidName
	}
	var id luid
	r, _, _ = procLookupPrivilegeValueW.Call(0, uintptr(unsafe.Pointer(namePtr)), uintptr(unsafe.Pointer(&id)))
	if r == 0 {
		return false, uintptr(windowsLastError())
	}

	tp := tokenPrivileges{
		PrivilegeCount: 1,
		Privileges: [1]luidAndAttributes{
			{Luid: id, Attributes: sePrivilegeEnabled},
		},
	}
	r, _, _ = procAdjustTokenPrivileges.Call(
		token,
		0,
		uintptr(unsafe.Pointer(&tp)),
		unsafe.Sizeof(tp),
		0,
		0,
	)
	if r == 0 {
		return false, uintptr(windowsLastError())
	}
	if errno := windowsLastError(); errno != 0 {
		return false, uintptr(errno)
	}
	return true, 0
}

// windowsLastError reads the calling thread's last error; syscall.Errno(0) means no error.
func windowsLastError() syscall.Errno {
	err := syscall.GetLastError()
	if err == nil {
		return 0
	}
	return err.(syscall.Errno)
}

// enablePrivileges is the seam tests use to decide which privileges a token holds.
// kernelPrivileges are the privileges a successful kernel memory cleanup needs.
type enablePrivileges func(names []string) []KernelFailure

var kernelPrivileges = []string{
	"SeDebugPrivilege",
	"SeProfileSingleProcessPrivilege",
	"SeIncreaseQuotaPrivilege",
}

// grantKernelPrivileges enables every privilege in kernelPrivileges and records the
// privileges the token did not receive. An empty result means all are granted.
func grantKernelPrivileges(names []string) []KernelFailure {
	failures := []KernelFailure{}
	for _, name := range names {
		if granted, status := enableTokenPrivilege(name); !granted {
			failures = append(failures, KernelFailure{Step: stepReleasePrivileges, Status: status})
		}
	}
	return failures
}

func relaunchElevated(exePath string, args string) bool {
	verb, _ := syscall.UTF16PtrFromString("runas")
	file, _ := syscall.UTF16PtrFromString(exePath)
	var params *uint16
	if args != "" {
		params, _ = syscall.UTF16PtrFromString(args)
	}
	ret, _, _ := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(file)),
		uintptr(unsafe.Pointer(params)),
		0,
		1, // SW_SHOWNORMAL
	)
	return ret > 32
}

func trimAllProcessWorkingSets() int {
	snap, _, _ := procCreateToolhelp32Snapshot.Call(th32csSnapProcess, 0)
	if snap == 0 || snap == ^uintptr(0) {
		return 0
	}
	defer procCloseHandle.Call(snap)

	var pe processEntry32W
	pe.Size = uint32(unsafe.Sizeof(pe))

	r, _, _ := procProcess32FirstW.Call(snap, uintptr(unsafe.Pointer(&pe)))
	if r == 0 {
		return 0
	}

	trimmed := 0
	for {
		if pe.ProcessID > 4 {
			hProc, _, _ := procOpenProcess.Call(processQueryInformation|processSetQuota, 0, uintptr(pe.ProcessID))
			if hProc == 0 {
				hProc, _, _ = procOpenProcess.Call(processQueryLimitedInformation|processSetQuota, 0, uintptr(pe.ProcessID))
			}
			if hProc != 0 {
				ok, _, _ := procEmptyWorkingSet.Call(hProc)
				if ok != 0 {
					trimmed++
				}
				procCloseHandle.Call(hProc)
			}
		}
		pe.Size = uint32(unsafe.Sizeof(pe))
		r, _, _ = procProcess32NextW.Call(snap, uintptr(unsafe.Pointer(&pe)))
		if r == 0 {
			break
		}
	}
	return trimmed
}

// setSystemInformation is the seam around one NtSetSystemInformation call. It returns the
// NTSTATUS of the call.
type setSystemInformation func(infoClass uintptr, buf unsafe.Pointer, size uintptr) uintptr

func callSystemInformation(infoClass uintptr, buf unsafe.Pointer, size uintptr) uintptr {
	status, _, _ := procNtSetSystemInformation.Call(infoClass, uintptr(buf), size)
	return status
}

// runKernelMemoryCleanup enables the kernel privileges and runs every kernel memory step.
// A failing step does not stop the remaining steps: each outcome is recorded so callers can
// tell "nothing left to clean" from "cleaning was refused".
func runKernelMemoryCleanup(privileges enablePrivileges, setInfo setSystemInformation) (KernelOutcome, []KernelFailure) {
	failures := append([]KernelFailure{}, privileges(kernelPrivileges)...)
	succeeded := 0

	// 1. Empty working sets of all user & system processes
	memoryCmd := memoryEmptyWorkingSets
	if status := setInfo(systemMemoryListInformation, unsafe.Pointer(&memoryCmd), unsafe.Sizeof(memoryCmd)); status == 0 {
		succeeded++
	} else {
		failures = append(failures, KernelFailure{Step: stepEmptyWorkingSets, Status: status})
	}

	// 2. Flush system file cache
	cacheInfo := systemFileCacheInfo{
		MinimumWorkingSet: ^uintptr(0),
		MaximumWorkingSet: ^uintptr(0),
	}
	if status := setInfo(systemFileCacheInformation, unsafe.Pointer(&cacheInfo), unsafe.Sizeof(cacheInfo)); status == 0 {
		succeeded++
	} else {
		failures = append(failures, KernelFailure{Step: stepFlushFileCache, Status: status})
	}

	// 3. Flush modified page list
	memoryCmd = memoryFlushModifiedList
	if status := setInfo(systemMemoryListInformation, unsafe.Pointer(&memoryCmd), unsafe.Sizeof(memoryCmd)); status == 0 {
		succeeded++
	} else {
		failures = append(failures, KernelFailure{Step: stepFlushModifiedList, Status: status})
	}

	// 4. Purge standby list
	memoryCmd = memoryPurgeStandbyList
	if status := setInfo(systemMemoryListInformation, unsafe.Pointer(&memoryCmd), unsafe.Sizeof(memoryCmd)); status == 0 {
		succeeded++
	} else {
		failures = append(failures, KernelFailure{Step: stepPurgeStandbyList, Status: status})
	}

	// 5. Purge low-priority standby list
	memoryCmd = memoryPurgeLowPriorityStandbyList
	if status := setInfo(systemMemoryListInformation, unsafe.Pointer(&memoryCmd), unsafe.Sizeof(memoryCmd)); status == 0 {
		succeeded++
	} else {
		failures = append(failures, KernelFailure{Step: stepPurgeLowPriorityStandbyList, Status: status})
	}

	// 6. Combine duplicate physical memory pages (Windows 10+)
	var combineInfo memoryCombineInfoEx
	if status := setInfo(systemCombinePhysicalMemoryInformation, unsafe.Pointer(&combineInfo), unsafe.Sizeof(combineInfo)); status == 0 {
		succeeded++
	} else {
		failures = append(failures, KernelFailure{Step: stepCombinePhysicalMemory, Status: status})
	}

	return kernelOutcome(succeeded), failures
}

func kernelOutcome(succeeded int) KernelOutcome {
	if succeeded > 0 {
		return KernelCleaned
	}
	return KernelFailed
}

// systemProbe is the seam around the external reads runMemoryOptimization needs:
// a memory snapshot, the elevation check, and the working-set trim. Tests substitute
// each so the top-level orchestration is verified without touching Win32.
type systemProbe struct {
	snapshot func() MemorySnapshot
	elevated func() bool
	trim     func() int
}

func liveSystemProbe() systemProbe {
	return systemProbe{
		snapshot: getMemorySnapshot,
		elevated: isElevated,
		trim:     trimAllProcessWorkingSets,
	}
}

// RunMemoryOptimization executes the complete memory optimization routine.
func RunMemoryOptimization() OptimizeResult {
	return runMemoryOptimization(grantKernelPrivileges, callSystemInformation, liveSystemProbe())
}

func runMemoryOptimization(privileges enablePrivileges, setInfo setSystemInformation, probe systemProbe) OptimizeResult {
	before := probe.snapshot()
	elevated := probe.elevated()

	kernel := KernelSkipped
	failures := []KernelFailure{}
	if elevated {
		kernel, failures = runKernelMemoryCleanup(privileges, setInfo)
	}
	trimmed := probe.trim()

	after := probe.snapshot()
	freed := int64(after.AvailBytes) - int64(before.AvailBytes)

	return OptimizeResult{
		Before:       before,
		After:        after,
		FreedBytes:   freed,
		Elevated:     elevated,
		TrimmedProcs: trimmed,
		Kernel:       kernel,
		KernelFails:  failures,
	}
}
