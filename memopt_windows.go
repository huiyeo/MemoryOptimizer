package main

import (
	"os"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")
	modPsapi    = syscall.NewLazyDLL("psapi.dll")
	modNtdll    = syscall.NewLazyDLL("ntdll.dll")
	modAdvapi32 = syscall.NewLazyDLL("advapi32.dll")
	modShell32  = syscall.NewLazyDLL("shell32.dll")

	procGlobalMemoryStatusEx             = modKernel32.NewProc("GlobalMemoryStatusEx")
	procCreateToolhelp32Snapshot         = modKernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW                  = modKernel32.NewProc("Process32FirstW")
	procProcess32NextW                   = modKernel32.NewProc("Process32NextW")
	procOpenProcess                      = modKernel32.NewProc("OpenProcess")
	procCloseHandle                      = modKernel32.NewProc("CloseHandle")
	procGetCurrentProcess                = modKernel32.NewProc("GetCurrentProcess")
	procCreateMutexW                     = modKernel32.NewProc("CreateMutexW")
	procGetDiskFreeSpaceExW              = modKernel32.NewProc("GetDiskFreeSpaceExW")
	procCreateMemoryResourceNotification = modKernel32.NewProc("CreateMemoryResourceNotification")
	procWaitForSingleObject              = modKernel32.NewProc("WaitForSingleObject")
	procGetSystemPowerStatus             = modKernel32.NewProc("GetSystemPowerStatus")
	procEmptyWorkingSet                  = modPsapi.NewProc("EmptyWorkingSet")
	procGetProcessMemoryInfo             = modPsapi.NewProc("GetProcessMemoryInfo")
	procNtSetSystemInformation           = modNtdll.NewProc("NtSetSystemInformation")
	procNtQuerySystemInformation         = modNtdll.NewProc("NtQuerySystemInformation")
	procOpenProcessToken                 = modAdvapi32.NewProc("OpenProcessToken")
	procLookupPrivilegeValueW            = modAdvapi32.NewProc("LookupPrivilegeValueW")
	procAdjustTokenPrivileges            = modAdvapi32.NewProc("AdjustTokenPrivileges")
	procGetTokenInformation              = modAdvapi32.NewProc("GetTokenInformation")
	procShellExecuteW                    = modShell32.NewProc("ShellExecuteW")
	procSHQueryUserNotificationState     = modShell32.NewProc("SHQueryUserNotificationState")
	procGetDesktopWindow                 = modUser32.NewProc("GetDesktopWindow")
	procGetShellWindow                   = modUser32.NewProc("GetShellWindow")
	procGetWindowRect                    = modUser32.NewProc("GetWindowRect")
	procGetClassNameW                    = modUser32.NewProc("GetClassNameW")
	procMonitorFromWindow                = modUser32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW                  = modUser32.NewProc("GetMonitorInfoW")
	procIsWindowVisible                  = modUser32.NewProc("IsWindowVisible")
	procIsIconic                         = modUser32.NewProc("IsIconic")
	procGetWindowLongW                   = modUser32.NewProc("GetWindowLongW")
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

	monitorDefaultToNearest = 2
	gwlStyle                = ^uintptr(15) // GWL_STYLE (-16)
	wsCaption               = 0x00C00000
	wsThickFrame            = 0x00040000

	// settleDelay lets the memory manager finish list transitions before the after-snapshot.
	settleDelay = 150 * time.Millisecond

	systemPerformanceInformation = 2
	systemProcessInformation     = 5
	statusInfoLengthMismatch     = 0xC0000004
	perfInfoBufferSize           = 1024
	perfInfoMaxBufferSize        = 4096

	procInfoInitialBuffer = 512 << 10
	procInfoBufferSlack   = 64 << 10
	procInfoMaxAttempts   = 5
	procInfoMaxBuffer     = 64 << 20

	lowMemoryResourceNotification = 0
	waitObject0                   = 0
	lowMemoryPollTimeoutMs        = 500

	acLineOffline = 0
	acLineUnknown = 255
	powerSaverOn  = 1
)

type systemPowerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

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

// systemMemoryListInfo matches Windows 8/10/11 SYSTEM_MEMORY_LIST_INFORMATION.
type systemMemoryListInfo struct {
	ZeroPageCount             uintptr
	FreePageCount             uintptr
	ModifiedPageCount         uintptr
	ModifiedNoWritePageCount  uintptr
	BadPageCount              uintptr
	PageCountByPriority       [8]uintptr
	RepurposedPagesByPriority [8]uintptr
	ModifiedPageCountPageFile uintptr
}

type monitorInfo struct {
	Size    uint32
	Monitor rect
	Work    rect
	Flags   uint32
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
	commitLimit := st.TotalPageFile
	commitTotal := uint64(0)
	if commitLimit >= st.AvailPageFile {
		commitTotal = commitLimit - st.AvailPageFile
	}
	return MemorySnapshot{
		TotalBytes:       st.TotalPhys,
		AvailBytes:       st.AvailPhys,
		UsedBytes:        used,
		LoadPct:          st.MemoryLoad,
		CommitTotalBytes: commitTotal,
		CommitLimitBytes: commitLimit,
		CommitPct:        computePercent(commitTotal, commitLimit),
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

func queryMemoryListStats() MemoryListStats {
	if procNtQuerySystemInformation.Find() != nil {
		return MemoryListStats{}
	}
	var info systemMemoryListInfo
	var retLen uint32
	status, _, _ := procNtQuerySystemInformation.Call(
		systemMemoryListInformation,
		uintptr(unsafe.Pointer(&info)),
		unsafe.Sizeof(info),
		uintptr(unsafe.Pointer(&retLen)),
	)
	if status != 0 {
		return MemoryListStats{}
	}
	pageSize := uint64(os.Getpagesize())
	if pageSize == 0 {
		pageSize = 4096
	}
	var standbyPages uint64
	for _, count := range info.PageCountByPriority {
		standbyPages += uint64(count)
	}
	return MemoryListStats{
		Valid:                   true,
		FreeBytes:               (uint64(info.ZeroPageCount) + uint64(info.FreePageCount)) * pageSize,
		ModifiedBytes:           uint64(info.ModifiedPageCount) * pageSize,
		StandbyBytes:            standbyPages * pageSize,
		LowPriorityStandbyBytes: uint64(info.PageCountByPriority[0]) * pageSize,
	}
}

func queryPagingCounters() PagingCounters {
	if procNtQuerySystemInformation.Find() != nil {
		return PagingCounters{}
	}
	size := uintptr(perfInfoBufferSize)
	for attempt := 0; attempt < 2; attempt++ {
		buf := make([]byte, size)
		var retLen uint32
		status, _, _ := procNtQuerySystemInformation.Call(
			systemPerformanceInformation,
			uintptr(unsafe.Pointer(&buf[0])),
			size,
			uintptr(unsafe.Pointer(&retLen)),
		)
		if status == 0 {
			return parsePagingCounters(buf)
		}
		if status == statusInfoLengthMismatch && uintptr(retLen) > size && uintptr(retLen) <= perfInfoMaxBufferSize {
			size = uintptr(retLen)
			continue
		}
		return PagingCounters{}
	}
	return PagingCounters{}
}

func isSystemDiskSafeForFlush(minFreeMB uint64, minFreePct uint32) bool {
	if minFreeMB == 0 && minFreePct == 0 {
		return true
	}
	if procGetDiskFreeSpaceExW.Find() != nil {
		return true
	}
	drive := strings.TrimSpace(os.Getenv("SystemDrive"))
	if drive == "" {
		drive = "C:"
	}
	if !strings.HasSuffix(drive, `\`) {
		drive += `\`
	}
	rootPtr, err := syscall.UTF16PtrFromString(drive)
	if err != nil {
		return true
	}
	var freeAvail, totalBytes, totalFree uint64
	r, _, _ := procGetDiskFreeSpaceExW.Call(
		uintptr(unsafe.Pointer(rootPtr)),
		uintptr(unsafe.Pointer(&freeAvail)),
		uintptr(unsafe.Pointer(&totalBytes)),
		uintptr(unsafe.Pointer(&totalFree)),
	)
	if r == 0 {
		return true
	}
	return isDiskSpaceSafe(freeAvail, totalBytes, minFreeMB, minFreePct)
}

func isForegroundBorderlessFullscreen() bool {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return false
	}
	if desktop, _, _ := procGetDesktopWindow.Call(); hwnd == desktop {
		return false
	}
	if shell, _, _ := procGetShellWindow.Call(); hwnd == shell {
		return false
	}
	if vis, _, _ := procIsWindowVisible.Call(hwnd); vis == 0 {
		return false
	}
	if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
		return false
	}

	var classBuf [128]uint16
	if n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&classBuf[0])), uintptr(len(classBuf))); n > 0 {
		if isShellWindowClass(syscall.UTF16ToString(classBuf[:n])) {
			return false
		}
	}

	var winRect rect
	if r, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&winRect))); r == 0 {
		return false
	}
	hMon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
	if hMon == 0 {
		return false
	}
	var mi monitorInfo
	mi.Size = uint32(unsafe.Sizeof(mi))
	if r, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi))); r == 0 {
		return false
	}

	style, _, _ := procGetWindowLongW.Call(hwnd, gwlStyle)
	hasCaption := (style & wsCaption) == wsCaption
	hasThickFrame := (style & wsThickFrame) != 0

	return isBorderlessFullscreenRect(
		winRect.Left, winRect.Top, winRect.Right, winRect.Bottom,
		mi.Monitor.Left, mi.Monitor.Top, mi.Monitor.Right, mi.Monitor.Bottom,
		mi.Work.Left, mi.Work.Top, mi.Work.Right, mi.Work.Bottom,
		hasCaption, hasThickFrame,
	)
}

func getPowerState() PowerState {
	if procGetSystemPowerStatus.Find() != nil {
		return PowerState{}
	}
	var st systemPowerStatus
	r, _, _ := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&st)))
	if r == 0 {
		return PowerState{}
	}
	return PowerState{
		OnBattery: st.ACLineStatus == acLineOffline && st.ACLineStatus != acLineUnknown,
		Saver:     st.SystemStatusFlag == powerSaverOn,
	}
}

func isFullscreenOrBusy() bool {
	if procSHQueryUserNotificationState.Find() == nil {
		var state uint32
		hr, _, _ := procSHQueryUserNotificationState.Call(uintptr(unsafe.Pointer(&state)))
		if hr == 0 && (state == qunsBusy || state == qunsRunningD3DFullScreen || state == qunsPresentationMode) {
			return true
		}
	}
	return isForegroundBorderlessFullscreen()
}

func listProcessesNt() ([]ProcessInfo, bool) {
	if procNtQuerySystemInformation.Find() != nil {
		return nil, false
	}
	size := uintptr(procInfoInitialBuffer)
	for attempt := 0; attempt < procInfoMaxAttempts; attempt++ {
		if size > procInfoMaxBuffer {
			return nil, false
		}
		buf := make([]byte, size)
		var retLen uint32
		status, _, _ := procNtQuerySystemInformation.Call(
			systemProcessInformation,
			uintptr(unsafe.Pointer(&buf[0])),
			size,
			uintptr(unsafe.Pointer(&retLen)),
		)
		if status == 0 {
			used := len(buf)
			if retLen > 0 && int(retLen) < used {
				used = int(retLen)
			}
			procs := parseProcessBuffer(buf[:used], uintptr(unsafe.Pointer(&buf[0])))
			if len(procs) == 0 {
				return nil, false
			}
			return procs, true
		}
		if status == statusInfoLengthMismatch {
			nextSize := size * 2
			if uintptr(retLen) > size {
				nextSize = uintptr(retLen) + procInfoBufferSlack
			}
			size = nextSize
			continue
		}
		return nil, false
	}
	return nil, false
}

func listProcesses() []ProcessInfo {
	if procs, ok := listProcessesNt(); ok && len(procs) > 0 {
		return procs
	}
	return listProcessesToolhelp()
}

func listProcessesToolhelp() []ProcessInfo {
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

func trimSingleProcessWithThreshold(pid uint32, minWS uint64) (bool, bool) {
	if pid <= 4 {
		return false, false
	}
	hProc, _, _ := procOpenProcess.Call(processQueryLimitedInformation|processSetQuota, 0, uintptr(pid))
	if hProc == 0 {
		hProc, _, _ = procOpenProcess.Call(processQueryInformation|processSetQuota, 0, uintptr(pid))
	}
	if hProc == 0 {
		return false, false
	}
	defer procCloseHandle.Call(hProc)

	if minWS > 0 {
		var pmc processMemoryCounters
		pmc.Cb = uint32(unsafe.Sizeof(pmc))
		if r, _, _ := procGetProcessMemoryInfo.Call(hProc, uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.Cb)); r != 0 {
			if uint64(pmc.WorkingSetSize) > 0 && uint64(pmc.WorkingSetSize) < minWS {
				return false, true
			}
		}
	}

	ok, _, _ := procEmptyWorkingSet.Call(hProc)
	return ok != 0, false
}

type trimContext struct {
	Activity *ActivityTracker
	MinIdle  time.Duration
}

func liveSystemProbe(cfg Config, overrideForegroundPID uint32, ctx trimContext) systemProbe {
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
			if ctx.Activity != nil {
				ctx.Activity.Prune(procs)
			}
			opts := TrimOptions{
				Tier:               tier,
				Trigger:            trigger,
				SelfPID:            selfPID,
				ForegroundPID:      fgPID,
				MinWorkingSetBytes: normCfg.MinWorkingSetMB * 1024 * 1024,
				Workers:            normCfg.TrimWorkers,
				Guard:              guard,
				Activity:           ctx.Activity,
				MinIdle:            ctx.MinIdle,
				Now:                time.Now(),
			}
			return TrimProcessesConcurrently(procs, opts, trimSingleProcessWithThreshold)
		},
		settle: func() {
			time.Sleep(settleDelay)
		},
		canFlushDisk: func() bool {
			return isSystemDiskSafeForFlush(normCfg.MinDiskFreeMB, normCfg.MinDiskFreePct)
		},
		memoryListStats: queryMemoryListStats,
		pagingCounters:  queryPagingCounters,
	}
}

// RunMemoryOptimization executes the complete tiered memory optimization routine.
func RunMemoryOptimization(tier CleanupTier, trigger TriggerSource, cfg Config) OptimizeResult {
	return RunMemoryOptimizationWithContext(tier, trigger, cfg, 0, trimContext{})
}

// RunMemoryOptimizationWithForeground executes optimization using a pre-captured foreground PID
// when invoked from UI surfaces such as a tray popup menu.
func RunMemoryOptimizationWithForeground(tier CleanupTier, trigger TriggerSource, cfg Config, foregroundPID uint32) OptimizeResult {
	return RunMemoryOptimizationWithContext(tier, trigger, cfg, foregroundPID, trimContext{})
}

// RunMemoryOptimizationWithContext executes optimization with foreground override and optional idle tracking.
func RunMemoryOptimizationWithContext(tier CleanupTier, trigger TriggerSource, cfg Config, foregroundPID uint32, ctx trimContext) OptimizeResult {
	return runMemoryOptimization(tier, trigger, grantKernelPrivileges, callSystemInformation, liveSystemProbe(cfg, foregroundPID, ctx))
}
