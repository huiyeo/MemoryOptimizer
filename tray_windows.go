package main

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	procFindWindowW                 = modUser32.NewProc("FindWindowW")
	procRegisterWindowMessageW      = modUser32.NewProc("RegisterWindowMessageW")
	procChangeWindowMessageFilterEx = modUser32.NewProc("ChangeWindowMessageFilterEx")
	procCreatePopupMenu             = modUser32.NewProc("CreatePopupMenu")
	procAppendMenuW                 = modUser32.NewProc("AppendMenuW")
	procTrackPopupMenuEx            = modUser32.NewProc("TrackPopupMenuEx")
	procDestroyMenu                 = modUser32.NewProc("DestroyMenu")
	procGetCursorPos                = modUser32.NewProc("GetCursorPos")
	procSetForegroundWindow         = modUser32.NewProc("SetForegroundWindow")
	procGetSystemMetrics            = modUser32.NewProc("GetSystemMetrics")
	procMessageBoxW                 = modUser32.NewProc("MessageBoxW")
	procSetWinEventHook             = modUser32.NewProc("SetWinEventHook")
	procUnhookWinEvent              = modUser32.NewProc("UnhookWinEvent")
	procShellNotifyIconW            = modShell32.NewProc("Shell_NotifyIconW")
)

const (
	trayWindowClass = "AntirayMemOptTrayClass"

	wmAppTray             = 0x8010
	wmAppTriggerManual    = 0x8011
	wmAppOptimizeFinished = 0x8012
	wmAppAutoStartUpdated = 0x8013
	wmAppLowMemory        = 0x8014
	wmLButtonDblClk       = 0x0203

	timerSmartID  = 10
	timerEffectID = 11

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010

	niifWarning          = 0x00000002
	niifRespectQuietTime = 0x00000080

	mfString       = 0x00000000
	mfChecked      = 0x00000008
	mfGrayed       = 0x00000001
	mfSeparator    = 0x00000800
	tpmLeftAlign   = 0x0000
	tpmBottomAlign = 0x0020
	tpmRightButton = 0x0002

	smCxSmIcon    = 49
	msgfltAllow   = 1
	mbOK          = 0x00000000
	mbIconWarning = 0x00000030

	cmdOptimizeBalanced   = 1001
	cmdOptimizeAggressive = 1002
	cmdToggleSmart        = 1003
	cmdToggleAutoStart    = 1004
	cmdElevateRestart     = 1005
	cmdOpenConfigDir      = 1006
	cmdExit               = 1007

	eventSystemForeground  = 0x0003
	winEventOutOfContext   = 0x0000
	winEventSkipOwnProcess = 0x0002
)

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type notifyIconDataW struct {
	CbSize            uint32
	Hwnd              uintptr
	UID               uint32
	UFlags            uint32
	UCallbackMessage  uint32
	HIcon             uintptr
	SzTip             [128]uint16
	DwState           uint32
	DwStateMask       uint32
	SzInfo            [256]uint16
	UTimeoutOrVersion uint32
	SzInfoTitle       [64]uint16
	DwInfoFlags       uint32
	GuidItem          guid
	HBalloonIcon      uintptr
}

type pendingEffect struct {
	result       OptimizeResult
	baselineRate float64
	startedAt    time.Time
}

type trayAppState struct {
	hwnd               uintptr
	hIcon              uintptr
	mutexHandle        uintptr
	cfgPath            string
	cfgModTime         time.Time
	cfg                Config
	guard              *SmartGuard
	activity           *ActivityTracker
	leakWatch          *LeakWatch
	lastLeakSample     time.Time
	pendingLeakAlerts  []LeakSuspect
	currentInterval    time.Duration
	lowMemStopCh       chan struct{}
	lowMemStopOnce     sync.Once
	lowMemWg           sync.WaitGroup
	fgHook             uintptr
	fgHookCb           uintptr
	history            []HistoryEntry
	elevated           bool
	taskbarCreated     uint32
	queue              optimizeQueue
	toastHwnd          uintptr
	resultMu           sync.Mutex
	completedResult    OptimizeResult
	lastPaging         PagingCounters
	lastPagingAt       time.Time
	activeBaselineRate float64
	pendingEffect      *pendingEffect
	autoStartMu        sync.Mutex
	autoStartEnabled   bool
	autoStartBusy      bool
	autoStartErr       string
}

var appTray *trayAppState

func setUTF16Fixed(dst []uint16, text string) {
	for i := range dst {
		dst[i] = 0
	}
	u16, err := syscall.UTF16FromString(text)
	if err != nil {
		return
	}
	n := len(u16)
	if n > len(dst) {
		n = len(dst)
	}
	copy(dst[:n], u16[:n])
	if len(dst) > 0 {
		dst[len(dst)-1] = 0
	}
}

func setTipText(nid *notifyIconDataW, text string) {
	setUTF16Fixed(nid.SzTip[:], text)
}

func (s *trayAppState) showBalloon(title, body string) {
	nid := s.buildNID(nifInfo, "")
	setUTF16Fixed(nid.SzInfoTitle[:], title)
	setUTF16Fixed(nid.SzInfo[:], body)
	nid.DwInfoFlags = niifWarning | niifRespectQuietTime
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (s *trayAppState) buildNID(flags uint32, tip string) notifyIconDataW {
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.Hwnd = s.hwnd
	nid.UID = 1
	nid.UFlags = flags
	nid.UCallbackMessage = wmAppTray
	nid.HIcon = s.hIcon
	if flags&nifTip != 0 {
		setTipText(&nid, tip)
	}
	return nid
}

func (s *trayAppState) addTrayIcon() {
	snap := getMemorySnapshot()
	nid := s.buildNID(nifMessage|nifIcon|nifTip, s.guard.FormatTooltip(snap))
	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
}

func (s *trayAppState) updateTrayTooltip(snap MemorySnapshot) {
	nid := s.buildNID(nifTip, s.guard.FormatTooltip(snap))
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (s *trayAppState) removeTrayIcon() {
	nid := s.buildNID(0, "")
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

func (s *trayAppState) reloadConfigIfChanged() {
	info, err := os.Stat(s.cfgPath)
	if err != nil {
		return
	}
	if !info.ModTime().After(s.cfgModTime) {
		return
	}
	if loaded, err := LoadConfig(s.cfgPath); err == nil {
		oldInterval := s.cfg.SampleIntervalSec
		s.cfg = loaded
		s.cfgModTime = info.ModTime()
		s.guard.UpdateConfig(loaded)
		if loaded.SampleIntervalSec != oldInterval && s.hwnd != 0 {
			s.setSampleInterval(time.Duration(loaded.SampleIntervalSec) * time.Second)
		}
	}
}

func (s *trayAppState) saveConfig() {
	if err := SaveConfig(s.cfgPath, s.cfg); err == nil {
		if info, statErr := os.Stat(s.cfgPath); statErr == nil {
			s.cfgModTime = info.ModTime()
		}
	}
}

func (s *trayAppState) refreshAutoStartAsync() {
	hwnd := s.hwnd
	go func() {
		enabled := IsAutoStartEnabled()
		s.autoStartMu.Lock()
		s.autoStartEnabled = enabled
		s.autoStartMu.Unlock()
		if hwnd != 0 {
			procPostMessageW.Call(hwnd, wmAppAutoStartUpdated, 0, 0)
		}
	}()
}

func (s *trayAppState) computeBaselineFaultRate(now time.Time, cur PagingCounters) float64 {
	if !s.lastPaging.Valid || !cur.Valid {
		return -1
	}
	elapsed := now.Sub(s.lastPagingAt).Seconds()
	if elapsed <= 0 {
		return -1
	}
	return float64(pagingDelta(s.lastPaging.HardFaultPages, cur.HardFaultPages)) / elapsed
}

func (s *trayAppState) finalizePendingEffect(unknown bool) {
	if s.pendingEffect == nil {
		return
	}
	pe := s.pendingEffect
	s.pendingEffect = nil
	if s.hwnd != 0 {
		procKillTimer.Call(s.hwnd, timerEffectID)
	}
	now := time.Now()
	assessment := EffectAssessment{Verdict: EffectUnknown}
	snap := MemorySnapshot{}
	if !unknown {
		snap = getMemorySnapshot()
		laterPaging := queryPagingCounters()
		pageSize := os.Getpagesize()
		if pageSize <= 0 {
			pageSize = int(defaultPageSize)
		}
		assessment = assessEffect(EffectObservation{
			Result:            pe.result,
			BaselineFaultRate: pe.baselineRate,
			Later:             snap,
			LaterPaging:       laterPaging,
			Elapsed:           now.Sub(pe.startedAt),
			PageSize:          uint64(pageSize),
		}, s.cfg)
	}
	s.guard.RecordAssessment(now, pe.result, assessment)
	entry := newHistoryEntry(now, pe.result, assessment)
	s.appendHistoryEntry(entry)
	if !unknown && snap.TotalBytes > 0 {
		s.updateTrayTooltip(snap)
	}
}

func (s *trayAppState) appendHistoryEntry(entry HistoryEntry) {
	maxEntries := s.cfg.HistoryMaxEntries
	_ = AppendHistory(HistoryPath(s.cfgPath), entry, maxEntries)
	s.history = append(s.history, entry)
	if maxEntries > 0 && len(s.history) > maxEntries {
		s.history = s.history[len(s.history)-maxEntries:]
	}
}

func (s *trayAppState) launchOptimization(req optimizeRequest) {
	s.reloadConfigIfChanged()
	if s.pendingEffect != nil {
		s.finalizePendingEffect(true)
	}
	now := time.Now()
	curPaging := queryPagingCounters()
	s.activeBaselineRate = s.computeBaselineFaultRate(now, curPaging)
	if curPaging.Valid {
		s.lastPaging = curPaging
		s.lastPagingAt = now
	}
	if req.ShowToast {
		s.toastHwnd = showToastWindow(false)
	}
	cfgSnapshot := s.cfg
	hwnd := s.hwnd
	ctx := trimContext{
		Activity: s.activity,
		MinIdle:  time.Duration(cfgSnapshot.IdleTrimMinSec) * time.Second,
	}
	go func() {
		res := RunMemoryOptimizationWithContext(req.Tier, req.Trigger, cfgSnapshot, req.ForegroundPID, ctx)
		s.resultMu.Lock()
		s.completedResult = res
		s.resultMu.Unlock()
		procPostMessageW.Call(hwnd, wmAppOptimizeFinished, 0, 0)
	}()
}

func (s *trayAppState) startOptimization(tier CleanupTier, trigger TriggerSource, showToast bool, foregroundPID uint32) {
	req := optimizeRequest{
		Tier:          tier,
		Trigger:       trigger,
		ShowToast:     showToast,
		ForegroundPID: foregroundPID,
	}
	if !s.queue.StartOrQueue(req) {
		if showToast && s.toastHwnd == 0 {
			s.toastHwnd = showToastWindow(false)
		}
		return
	}
	s.launchOptimization(req)
}

func appendMenuText(menu uintptr, flags uint32, id uintptr, text string) {
	u16, _ := syscall.UTF16PtrFromString(text)
	procAppendMenuW.Call(menu, uintptr(flags), id, uintptr(unsafe.Pointer(u16)))
}

func showWarningBox(hwnd uintptr, title, text string) {
	t, _ := syscall.UTF16PtrFromString(title)
	m, _ := syscall.UTF16PtrFromString(text)
	procMessageBoxW.Call(hwnd, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), mbOK|mbIconWarning)
}

func (s *trayAppState) showContextMenu() {
	// Capture the user's real active window BEFORE SetForegroundWindow moves focus to our tray window.
	prevFg := getForegroundPID()
	if prevFg == uint32(os.Getpid()) {
		prevFg = 0
	}

	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)

	appendMenuText(menu, mfString|mfGrayed, 0, formatHistorySummary(SummarizeDay(s.history, time.Now())))
	procAppendMenuW.Call(menu, mfSeparator, 0, 0)

	appendMenuText(menu, mfString, cmdOptimizeBalanced, "立即优化（均衡档）")
	appendMenuText(menu, mfString, cmdOptimizeAggressive, "强力优化")
	procAppendMenuW.Call(menu, mfSeparator, 0, 0)

	smartFlags := uint32(mfString)
	if s.cfg.SmartEnabled {
		smartFlags |= mfChecked
	}
	appendMenuText(menu, smartFlags, cmdToggleSmart, "智能自动优化")

	s.autoStartMu.Lock()
	autoEnabled := s.autoStartEnabled
	autoBusy := s.autoStartBusy
	s.autoStartMu.Unlock()

	autoFlags := uint32(mfString)
	if autoEnabled {
		autoFlags |= mfChecked
	}
	if autoBusy {
		autoFlags |= mfGrayed
	}
	appendMenuText(menu, autoFlags, cmdToggleAutoStart, "开机自动启动")

	if !s.elevated {
		procAppendMenuW.Call(menu, mfSeparator, 0, 0)
		appendMenuText(menu, mfString, cmdElevateRestart, "以管理员权限重启（开启深度模式）")
	}

	procAppendMenuW.Call(menu, mfSeparator, 0, 0)
	appendMenuText(menu, mfString, cmdOpenConfigDir, "打开配置目录")
	appendMenuText(menu, mfString, cmdExit, "退出")

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(s.hwnd)
	cmd, _, _ := procTrackPopupMenuEx.Call(
		menu,
		tpmLeftAlign|tpmBottomAlign|tpmRightButton|0x0100, // TPM_RETURNCMD
		uintptr(pt.X),
		uintptr(pt.Y),
		s.hwnd,
		0,
	)
	procPostMessageW.Call(s.hwnd, 0, 0, 0)

	if cmd != 0 {
		s.handleMenuCommand(cmd, prevFg)
	}
}

func (s *trayAppState) handleMenuCommand(cmd uintptr, prevFg uint32) {
	switch cmd {
	case cmdOptimizeBalanced:
		s.startOptimization(TierBalanced, TriggerManual, true, prevFg)
	case cmdOptimizeAggressive:
		s.startOptimization(TierAggressive, TriggerManual, true, prevFg)
	case cmdToggleSmart:
		s.cfg.SmartEnabled = !s.cfg.SmartEnabled
		s.guard.UpdateConfig(s.cfg)
		s.saveConfig()
		s.updateTrayTooltip(getMemorySnapshot())
	case cmdToggleAutoStart:
		exePath, err := os.Executable()
		if err != nil {
			return
		}
		s.autoStartMu.Lock()
		if s.autoStartBusy {
			s.autoStartMu.Unlock()
			return
		}
		target := !s.autoStartEnabled
		s.autoStartBusy = true
		s.autoStartMu.Unlock()

		elevated := s.elevated
		hwnd := s.hwnd
		go func() {
			setErr := SetAutoStart(target, elevated, exePath)
			actual := IsAutoStartEnabled()
			s.autoStartMu.Lock()
			s.autoStartEnabled = actual
			s.autoStartBusy = false
			if setErr != nil {
				s.autoStartErr = setErr.Error()
			}
			s.autoStartMu.Unlock()
			if hwnd != 0 {
				procPostMessageW.Call(hwnd, wmAppAutoStartUpdated, 0, 0)
			}
		}()
	case cmdElevateRestart:
		exePath, err := os.Executable()
		if err != nil {
			return
		}
		s.removeTrayIcon()
		if s.mutexHandle != 0 {
			procCloseHandle.Call(s.mutexHandle)
			s.mutexHandle = 0
		}
		if relaunchElevated(exePath, "--no-elevate --replace") {
			procDestroyWindow.Call(s.hwnd)
			return
		}
		// User cancelled UAC: restore mutex & tray icon so the running instance stays intact.
		if h, ok := acquireSingleInstance(); ok {
			s.mutexHandle = h
		}
		s.addTrayIcon()
	case cmdOpenConfigDir:
		if _, err := os.Stat(s.cfgPath); os.IsNotExist(err) {
			s.saveConfig()
		}
		verb, _ := syscall.UTF16PtrFromString("open")
		dir, _ := syscall.UTF16PtrFromString(filepath.Dir(s.cfgPath))
		procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(dir)), 0, 0, 1)
	case cmdExit:
		procDestroyWindow.Call(s.hwnd)
	}
}

func (s *trayAppState) setSampleInterval(d time.Duration) {
	if s.hwnd == 0 || d <= 0 || d == s.currentInterval {
		return
	}
	s.currentInterval = d
	procKillTimer.Call(s.hwnd, timerSmartID)
	procSetTimer.Call(s.hwnd, timerSmartID, uintptr(d.Milliseconds()), 0)
}

func (s *trayAppState) runSampleTick(forceFast bool) {
	s.reloadConfigIfChanged()
	now := time.Now()
	snap := getMemorySnapshot()
	if paging := queryPagingCounters(); paging.Valid {
		s.lastPaging = paging
		s.lastPagingAt = now
	}
	s.updateTrayTooltip(snap)
	power := getPowerState()
	ctx := EvalContext{Fullscreen: isFullscreenOrBusy(), Power: power}
	if !s.queue.busy {
		if tier, trigger := s.guard.Evaluate(now, snap, ctx); trigger {
			s.startOptimization(tier, TriggerAuto, false, 0)
		}
	}

	commitLevel, commitTrigger := s.guard.EvaluateCommit(now, snap)
	leakDue := s.cfg.LeakWatchEnabled && (s.lastLeakSample.IsZero() || now.Sub(s.lastLeakSample) >= time.Duration(s.cfg.LeakSampleIntervalSec)*time.Second)
	var procs []ProcessInfo
	if commitTrigger || leakDue {
		procs = listProcesses()
	}
	balloonSent := false
	if commitTrigger {
		title, body := formatCommitAlert(commitLevel, snap, topCommitProcesses(procs, commitAlertTopProcs))
		s.showBalloon(title, body)
		balloonSent = true
	}
	if leakDue {
		s.lastLeakSample = now
		guardList := NewProcessGuardList(s.cfg.ProtectedProcesses)
		suspects := s.leakWatch.Observe(now, procs, s.cfg, guardList, uint32(os.Getpid()))
		if len(suspects) > 0 {
			s.pendingLeakAlerts = append(s.pendingLeakAlerts, suspects...)
		}
	}
	if !balloonSent && len(s.pendingLeakAlerts) > 0 {
		next := s.pendingLeakAlerts[0]
		s.pendingLeakAlerts = s.pendingLeakAlerts[1:]
		title, body := formatLeakAlert(next)
		s.showBalloon(title, body)
	}

	nextInterval := s.guard.NextSampleInterval(snap, power)
	if forceFast && !(s.cfg.RespectBattery && power.OnBattery) {
		nextInterval = time.Duration(s.cfg.SampleIntervalSec) * time.Second
	}
	s.setSampleInterval(nextInterval)
}

func (s *trayAppState) startLowMemoryWatcher() {
	if procCreateMemoryResourceNotification.Find() != nil || procWaitForSingleObject.Find() != nil {
		return
	}
	h, _, _ := procCreateMemoryResourceNotification.Call(lowMemoryResourceNotification)
	if h == 0 || h == ^uintptr(0) {
		return
	}
	s.lowMemStopCh = make(chan struct{})
	hwnd := s.hwnd
	rearm := time.Duration(s.cfg.SampleIntervalSec) * time.Second
	stopCh := s.lowMemStopCh
	s.lowMemWg.Add(1)
	go func() {
		defer s.lowMemWg.Done()
		defer procCloseHandle.Call(h)
		for {
			select {
			case <-stopCh:
				return
			default:
			}
			res, _, _ := procWaitForSingleObject.Call(h, lowMemoryPollTimeoutMs)
			if res == waitObject0 {
				procPostMessageW.Call(hwnd, wmAppLowMemory, 0, 0)
				select {
				case <-stopCh:
					return
				case <-time.After(rearm):
				}
			}
		}
	}()
}

func (s *trayAppState) stopLowMemoryWatcher() {
	if s.lowMemStopCh == nil {
		return
	}
	s.lowMemStopOnce.Do(func() {
		close(s.lowMemStopCh)
	})
	s.lowMemWg.Wait()
}

func trayWndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	s := appTray
	if s != nil && s.taskbarCreated != 0 && uMsg == s.taskbarCreated {
		s.addTrayIcon()
		return 0
	}

	switch uMsg {
	case wmAppTray:
		switch uint32(lParam) {
		case wmLButtonDblClk:
			s.startOptimization(TierBalanced, TriggerManual, true, 0)
		case wmRButtonUp:
			s.showContextMenu()
		}
		return 0
	case wmAppTriggerManual:
		tier := CleanupTier(wParam)
		if tier != TierLight && tier != TierBalanced && tier != TierAggressive {
			tier = TierBalanced
		}
		s.startOptimization(tier, TriggerManual, true, 0)
		return 0
	case wmAppOptimizeFinished:
		s.resultMu.Lock()
		res := s.completedResult
		s.resultMu.Unlock()
		now := time.Now()
		s.guard.RecordResult(now, res)
		s.pendingEffect = &pendingEffect{
			result:       res,
			baselineRate: s.activeBaselineRate,
			startedAt:    now,
		}
		if s.hwnd != 0 {
			procSetTimer.Call(s.hwnd, timerEffectID, uintptr(s.cfg.ReboundWindowSec*1000), 0)
		}
		s.updateTrayTooltip(res.After)
		if next := s.queue.FinishCurrent(); next != nil {
			s.launchOptimization(*next)
			return 0
		}
		if s.toastHwnd != 0 {
			completeToastWindow(s.toastHwnd, res)
			s.toastHwnd = 0
		}
		return 0
	case wmAppAutoStartUpdated:
		s.autoStartMu.Lock()
		errMsg := s.autoStartErr
		s.autoStartErr = ""
		s.autoStartMu.Unlock()
		if errMsg != "" {
			showWarningBox(hwnd, "MemoryOptimizer", errMsg)
		}
		return 0
	case wmAppLowMemory:
		s.runSampleTick(true)
		return 0
	case wmTimer:
		if wParam == timerSmartID {
			s.runSampleTick(false)
		} else if wParam == timerEffectID {
			s.finalizePendingEffect(false)
		}
		return 0
	case wmDestroy:
		if s != nil {
			s.stopLowMemoryWatcher()
			if s.fgHook != 0 {
				procUnhookWinEvent.Call(s.fgHook)
				s.fgHook = 0
			}
			s.finalizePendingEffect(true)
			procKillTimer.Call(hwnd, timerSmartID)
			s.removeTrayIcon()
			destroyToastWindowIfOpen()
			if s.hIcon != 0 {
				procDestroyIcon.Call(s.hIcon)
				s.hIcon = 0
			}
			if s.mutexHandle != 0 {
				procCloseHandle.Call(s.mutexHandle)
				s.mutexHandle = 0
			}
		}
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
	return ret
}

func foregroundEventProc(hWinEventHook, event, hwnd, idObject, idChild, idEventThread, dwmsEventTime uintptr) uintptr {
	s := appTray
	if s == nil || s.activity == nil || hwnd == 0 {
		return 0
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid != 0 {
		s.activity.MarkForeground(pid, time.Now())
	}
	return 0
}

// RunTrayApp hosts the SmartGuard background monitor and system tray UI.
func RunTrayApp(cfg Config, cfgPath string, mutexHandle uintptr) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	enableDPIAwareness()
	normCfg := cfg.Normalize()

	var modTime time.Time
	if info, err := os.Stat(cfgPath); err == nil {
		modTime = info.ModTime()
	}

	smIcon, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	if smIcon == 0 {
		smIcon = 16
	}

	history, _ := LoadHistory(HistoryPath(cfgPath), normCfg.HistoryMaxEntries)
	activity := NewActivityTracker()
	if fg := getForegroundPID(); fg != 0 {
		activity.MarkForeground(fg, time.Now())
	}
	s := &trayAppState{
		mutexHandle: mutexHandle,
		cfgPath:     cfgPath,
		cfgModTime:  modTime,
		cfg:         normCfg,
		guard:       NewSmartGuard(normCfg),
		activity:    activity,
		leakWatch:   NewLeakWatch(),
		history:     history,
		elevated:    isElevated(),
		hIcon:       loadEmbeddedTrayIcon(int32(smIcon)),
	}
	appTray = s

	taskbarStr, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	tbMsg, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(taskbarStr)))
	s.taskbarCreated = uint32(tbMsg)

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString(trayWindowClass)
	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		LpfnWndProc:   syscall.NewCallback(trayWndProc),
		HInstance:     hInst,
		HIcon:         s.hIcon,
		HIconSm:       s.hIcon,
		LpszClassName: className,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	title, _ := syscall.UTF16PtrFromString("MemoryOptimizer")
	hwnd, _, _ := procCreateWindowExW.Call(
		wsExToolWindow,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		wsPopup,
		0, 0, 0, 0,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		if mutexHandle != 0 {
			procCloseHandle.Call(mutexHandle)
		}
		return
	}
	s.hwnd = hwnd

	// Allow medium-integrity second launches and Explorer TaskbarCreated broadcasts to reach an elevated tray instance.
	if procChangeWindowMessageFilterEx.Find() == nil {
		procChangeWindowMessageFilterEx.Call(hwnd, wmAppTriggerManual, msgfltAllow, 0)
		if s.taskbarCreated != 0 {
			procChangeWindowMessageFilterEx.Call(hwnd, uintptr(s.taskbarCreated), msgfltAllow, 0)
		}
	}

	s.addTrayIcon()
	if procSetWinEventHook.Find() == nil {
		s.fgHookCb = syscall.NewCallback(foregroundEventProc)
		hook, _, _ := procSetWinEventHook.Call(
			eventSystemForeground,
			eventSystemForeground,
			0,
			s.fgHookCb,
			0,
			0,
			winEventOutOfContext|winEventSkipOwnProcess,
		)
		s.fgHook = hook
	}
	s.refreshAutoStartAsync()
	s.startLowMemoryWatcher()
	s.setSampleInterval(time.Duration(normCfg.SampleIntervalSec) * time.Second)

	var m msg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}
