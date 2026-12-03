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

	procGlobalMemoryStatusEx      = modKernel32.NewProc("GlobalMemoryStatusEx")
	procCreateToolhelp32Snapshot  = modKernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW           = modKernel32.NewProc("Process32FirstW")
	procProcess32NextW            = modKernel32.NewProc("Process32NextW")
	procOpenProcess               = modKernel32.NewProc("OpenProcess")
	procCloseHandle               = modKernel32.NewProc("CloseHandle")
	procGetCurrentProcess         = modKernel32.NewProc("GetCurrentProcess")
	procEmptyWorkingSet           = modPsapi.NewProc("EmptyWorkingSet")
	procNtSetSystemInformation    = modNtdll.NewProc("NtSetSystemInformation")
	procOpenProcessToken          = modAdvapi32.NewProc("OpenProcessToken")
	procLookupPrivilegeValueW     = modAdvapi32.NewProc("LookupPrivilegeValueW")
	procAdjustTokenPrivileges     = modAdvapi32.NewProc("AdjustTokenPrivileges")
	procGetTokenInformation       = modAdvapi32.NewProc("GetTokenInformation")
	procShellExecuteW             = modShell32.NewProc("ShellExecuteW")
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
	memoryEmptyWorkingSets              int32 = 2
	memoryFlushModifiedList             int32 = 3
	memoryPurgeStandbyList              int32 = 4
	memoryPurgeLowPriorityStandbyList   int32 = 5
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

// OptimizeResult holds before/after results of memory optimization.
type OptimizeResult struct {
	Before        MemorySnapshot
	After         MemorySnapshot
	FreedBytes    int64
	Elevated      bool
	TrimmedProcs  int
	KernelCleaned bool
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

func enablePrivilege(name string) bool {
	hProc, _, _ := procGetCurrentProcess.Call()
	var token uintptr
	r, _, _ := procOpenProcessToken.Call(hProc, tokenAdjustPrivileges|tokenQuery, uintptr(unsafe.Pointer(&token)))
	if r == 0 {
		return false
	}
	defer procCloseHandle.Call(token)

	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return false
	}
	var id luid
	r, _, _ = procLookupPrivilegeValueW.Call(0, uintptr(unsafe.Pointer(namePtr)), uintptr(unsafe.Pointer(&id)))
	if r == 0 {
		return false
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
	return r != 0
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

func runKernelMemoryCleanup() bool {
	enablePrivilege("SeDebugPrivilege")
	enablePrivilege("SeProfileSingleProcessPrivilege")
	enablePrivilege("SeIncreaseQuotaPrivilege")

	anyOK := false

	// 1. Empty working sets of all user & system processes
	cmd := memoryEmptyWorkingSets
	if st, _, _ := procNtSetSystemInformation.Call(
		systemMemoryListInformation,
		uintptr(unsafe.Pointer(&cmd)),
		unsafe.Sizeof(cmd),
	); st == 0 {
		anyOK = true
	}

	// 2. Flush system file cache
	cacheInfo := systemFileCacheInfo{
		MinimumWorkingSet: ^uintptr(0),
		MaximumWorkingSet: ^uintptr(0),
	}
	if st, _, _ := procNtSetSystemInformation.Call(
		systemFileCacheInformation,
		uintptr(unsafe.Pointer(&cacheInfo)),
		unsafe.Sizeof(cacheInfo),
	); st == 0 {
		anyOK = true
	}

	// 3. Flush modified page list
	cmd = memoryFlushModifiedList
	if st, _, _ := procNtSetSystemInformation.Call(
		systemMemoryListInformation,
		uintptr(unsafe.Pointer(&cmd)),
		unsafe.Sizeof(cmd),
	); st == 0 {
		anyOK = true
	}

	// 4. Purge standby list
	cmd = memoryPurgeStandbyList
	if st, _, _ := procNtSetSystemInformation.Call(
		systemMemoryListInformation,
		uintptr(unsafe.Pointer(&cmd)),
		unsafe.Sizeof(cmd),
	); st == 0 {
		anyOK = true
	}

	// 5. Purge low-priority standby list
	cmd = memoryPurgeLowPriorityStandbyList
	if st, _, _ := procNtSetSystemInformation.Call(
		systemMemoryListInformation,
		uintptr(unsafe.Pointer(&cmd)),
		unsafe.Sizeof(cmd),
	); st == 0 {
		anyOK = true
	}

	// 6. Combine duplicate physical memory pages (Windows 10+)
	var combineInfo memoryCombineInfoEx
	if st, _, _ := procNtSetSystemInformation.Call(
		systemCombinePhysicalMemoryInformation,
		uintptr(unsafe.Pointer(&combineInfo)),
		unsafe.Sizeof(combineInfo),
	); st == 0 {
		anyOK = true
	}

	return anyOK
}

// RunMemoryOptimization executes the complete memory optimization routine.
func RunMemoryOptimization() OptimizeResult {
	before := getMemorySnapshot()
	elevated := isElevated()

	kernelCleaned := false
	if elevated {
		kernelCleaned = runKernelMemoryCleanup()
	}
	trimmed := trimAllProcessWorkingSets()

	after := getMemorySnapshot()
	freed := int64(after.AvailBytes) - int64(before.AvailBytes)

	return OptimizeResult{
		Before:        before,
		After:         after,
		FreedBytes:    freed,
		Elevated:      elevated,
		TrimmedProcs:  trimmed,
		KernelCleaned: kernelCleaned,
	}
}
