package main

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")
	modPsapi    = syscall.NewLazyDLL("psapi.dll")
	modNtdll    = syscall.NewLazyDLL("ntdll.dll")
	modAdvapi32 = syscall.NewLazyDLL("advapi32.dll")
	modShell32  = syscall.NewLazyDLL("shell32.dll")

	procGlobalMemoryStatusEx         = modKernel32.NewProc("GlobalMemoryStatusEx")
	procCreateToolhelp32Snapshot     = modKernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW              = modKernel32.NewProc("Process32FirstW")
	procProcess32NextW               = modKernel32.NewProc("Process32NextW")
	procOpenProcess                  = modKernel32.NewProc("OpenProcess")
	procCloseHandle                  = modKernel32.NewProc("CloseHandle")
	procGetCurrentProcess            = modKernel32.NewProc("GetCurrentProcess")
	procCreateMutexW                 = modKernel32.NewProc("CreateMutexW")
	procEmptyWorkingSet              = modPsapi.NewProc("EmptyWorkingSet")
	procGetProcessMemoryInfo         = modPsapi.NewProc("GetProcessMemoryInfo")
	procNtSetSystemInformation       = modNtdll.NewProc("NtSetSystemInformation")
	procOpenProcessToken             = modAdvapi32.NewProc("OpenProcessToken")
	procLookupPrivilegeValueW        = modAdvapi32.NewProc("LookupPrivilegeValueW")
	procAdjustTokenPrivileges        = modAdvapi32.NewProc("AdjustTokenPrivileges")
	procGetTokenInformation          = modAdvapi32.NewProc("GetTokenInformation")
	procShellExecuteW                = modShell32.NewProc("ShellExecuteW")
	procSHQueryUserNotificationState = modShell32.NewProc("SHQueryUserNotificationState")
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

	qunsBusy                 = 2
	qunsRunningD3DFullScreen = 3
	qunsPresentationMode     = 4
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

type processMemoryCounters struct {
	Cb                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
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
// so the decision inspects the call's captured errno: only ERROR_SUCCESS (0) means granted.
func enableTokenPrivilege(name string) (bool, uintptr) {
	hProc, _, _ := procGetCurrentProcess.Call()
	var token uintptr
	r, _, err := procOpenProcessToken.Call(hProc, tokenAdjustPrivileges|tokenQuery, uintptr(unsafe.Pointer(&token)))
	if r == 0 {
		return false, errnoFromCall(err)
	}
	defer procCloseHandle.Call(token)

	namePtr, convErr := syscall.UTF16PtrFromString(name)
	if convErr != nil {
		return false, errorInvalidName
	}
	var id luid
	r, _, err = procLookupPrivilegeValueW.Call(0, uintptr(unsafe.Pointer(namePtr)), uintptr(unsafe.Pointer(&id)))
	if r == 0 {
		return false, errnoFromCall(err)
	}

	tp := tokenPrivileges{
		PrivilegeCount: 1,
		Privileges: [1]luidAndAttributes{
			{Luid: id, Attributes: sePrivilegeEnabled},
		},
	}
	r, _, err = procAdjustTokenPrivileges.Call(
		token,
		0,
		uintptr(unsafe.Pointer(&tp)),
		unsafe.Sizeof(tp),
		0,
		0,
	)
	if r == 0 {
		return false, errnoFromCall(err)
	}
	if code := errnoFromCall(err); code != 0 {
		return false, code
	}
	return true, 0
}

// errnoFromCall extracts the Win32 error code captured directly from LazyProc.Call.
func errnoFromCall(err error) uintptr {
	if errno, ok := err.(syscall.Errno); ok {
		return uintptr(errno)
	}
	return 0
}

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

func callSystemInformation(infoClass uintptr, buf unsafe.Pointer, size uintptr) uintptr {
	status, _, _ := procNtSetSystemInformation.Call(infoClass, uintptr(buf), size)
	return status
}

func getForegroundPID() uint32 {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return 0
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return pid
}

func isFullscreenOrBusy() bool {
	if procSHQueryUserNotificationState.Find() != nil {
		return false
	}
	var state uint32
	hr, _, _ := procSHQueryUserNotificationState.Call(uintptr(unsafe.Pointer(&state)))
	if hr != 0 {
		return false
	}
	return state == qunsBusy || state == qunsRunningD3DFullScreen || state == qunsPresentationMode
}

func queryProcessWorkingSet(pid uint32) uint64 {
	if pid <= 4 {
		return 0
	}
	hProc, _, _ := procOpenProcess.Call(processQueryLimitedInformation, 0, uintptr(pid))
	if hProc == 0 {
		return 0
	}
	defer procCloseHandle.Call(hProc)

	var pmc processMemoryCounters
	pmc.Cb = uint32(unsafe.Sizeof(pmc))
	r, _, _ := procGetProcessMemoryInfo.Call(hProc, uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.Cb))
	if r == 0 {
		return 0
	}
	return uint64(pmc.WorkingSetSize)
}

func listProcesses() []ProcessInfo {
	snap, _, _ := procCreateToolhelp32Snapshot.Call(th32csSnapProcess, 0)
	if snap == 0 || snap == ^uintptr(0) {
		return nil
	}
	defer procCloseHandle.Call(snap)

	var pe processEntry32W
	pe.Size = uint32(unsafe.Sizeof(pe))
	r, _, _ := procProcess32FirstW.Call(snap, uintptr(unsafe.Pointer(&pe)))
	if r == 0 {
		return nil
	}

	var procs []ProcessInfo
	for {
		procs = append(procs, ProcessInfo{
			PID:  pe.ProcessID,
			Name: syscall.UTF16ToString(pe.ExeFile[:]),
		})
		pe.Size = uint32(unsafe.Sizeof(pe))
		r, _, _ = procProcess32NextW.Call(snap, uintptr(unsafe.Pointer(&pe)))
		if r == 0 {
			break
		}
	}
	return procs
}

func trimSingleProcess(pid uint32) bool {
	if pid <= 4 {
		return false
	}
	hProc, _, _ := procOpenProcess.Call(processQueryInformation|processSetQuota, 0, uintptr(pid))
	if hProc == 0 {
		hProc, _, _ = procOpenProcess.Call(processQueryLimitedInformation|processSetQuota, 0, uintptr(pid))
	}
	if hProc == 0 {
		return false
	}
	defer procCloseHandle.Call(hProc)
	ok, _, _ := procEmptyWorkingSet.Call(hProc)
	return ok != 0
}

func liveSystemProbe(cfg Config, overrideForegroundPID uint32) systemProbe {
	normCfg := cfg.Normalize()
	guard := NewProcessGuardList(normCfg.ProtectedProcesses)
	selfPID := uint32(os.Getpid())
	return systemProbe{
		snapshot: getMemorySnapshot,
		elevated: isElevated,
		trim: func(tier CleanupTier, trigger TriggerSource) (int, int) {
			fgPID := overrideForegroundPID
			if fgPID == 0 {
				fgPID = getForegroundPID()
			}
			procs := listProcesses()
			opts := TrimOptions{
				Tier:               tier,
				Trigger:            trigger,
				SelfPID:            selfPID,
				ForegroundPID:      fgPID,
				MinWorkingSetBytes: normCfg.MinWorkingSetMB * 1024 * 1024,
				Workers:            normCfg.TrimWorkers,
				Guard:              guard,
				QueryWorkingSet:    queryProcessWorkingSet,
			}
			return TrimProcessesConcurrently(procs, opts, trimSingleProcess)
		},
	}
}

// RunMemoryOptimization executes the complete tiered memory optimization routine.
func RunMemoryOptimization(tier CleanupTier, trigger TriggerSource, cfg Config) OptimizeResult {
	return RunMemoryOptimizationWithForeground(tier, trigger, cfg, 0)
}

// RunMemoryOptimizationWithForeground executes optimization using a pre-captured foreground PID
// when invoked from UI surfaces such as a tray popup menu.
func RunMemoryOptimizationWithForeground(tier CleanupTier, trigger TriggerSource, cfg Config, foregroundPID uint32) OptimizeResult {
	return runMemoryOptimization(tier, trigger, grantKernelPrivileges, callSystemInformation, liveSystemProbe(cfg, foregroundPID))
}
