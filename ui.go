package main

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	modUser32 = syscall.NewLazyDLL("user32.dll")
	modGdi32  = syscall.NewLazyDLL("gdi32.dll")
	modDwmapi = syscall.NewLazyDLL("dwmapi.dll")

	procSetProcessDpiAwarenessContext = modUser32.NewProc("SetProcessDpiAwarenessContext")
	procGetDpiForSystem               = modUser32.NewProc("GetDpiForSystem")
	procRegisterClassExW              = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW               = modUser32.NewProc("CreateWindowExW")
	procDefWindowProcW                = modUser32.NewProc("DefWindowProcW")
	procShowWindow                    = modUser32.NewProc("ShowWindow")
	procUpdateWindow                  = modUser32.NewProc("UpdateWindow")
	procGetMessageW                   = modUser32.NewProc("GetMessageW")
	procTranslateMessage              = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW              = modUser32.NewProc("DispatchMessageW")
	procPostQuitMessage               = modUser32.NewProc("PostQuitMessage")
	procPostMessageW                  = modUser32.NewProc("PostMessageW")
	procDestroyWindow                 = modUser32.NewProc("DestroyWindow")
	procBeginPaint                    = modUser32.NewProc("BeginPaint")
	procEndPaint                      = modUser32.NewProc("EndPaint")
	procInvalidateRect                = modUser32.NewProc("InvalidateRect")
	procSetTimer                      = modUser32.NewProc("SetTimer")
	procKillTimer                     = modUser32.NewProc("KillTimer")
	procSetLayeredWindowAttributes    = modUser32.NewProc("SetLayeredWindowAttributes")
	procSystemParametersInfoW         = modUser32.NewProc("SystemParametersInfoW")
	procLoadCursorW                   = modUser32.NewProc("LoadCursorW")
	procFillRect                      = modUser32.NewProc("FillRect")
	procDrawTextW                     = modUser32.NewProc("DrawTextW")
	procGetClientRect                 = modUser32.NewProc("GetClientRect")

	procCreateCompatibleDC     = modGdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = modGdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject           = modGdi32.NewProc("SelectObject")
	procDeleteObject           = modGdi32.NewProc("DeleteObject")
	procDeleteDC               = modGdi32.NewProc("DeleteDC")
	procBitBlt                 = modGdi32.NewProc("BitBlt")
	procCreateSolidBrush       = modGdi32.NewProc("CreateSolidBrush")
	procCreatePen              = modGdi32.NewProc("CreatePen")
	procRoundRect              = modGdi32.NewProc("RoundRect")
	procEllipse                = modGdi32.NewProc("Ellipse")
	procCreateFontW            = modGdi32.NewProc("CreateFontW")
	procSetBkMode              = modGdi32.NewProc("SetBkMode")
	procSetTextColor           = modGdi32.NewProc("SetTextColor")

	procDwmSetWindowAttribute = modDwmapi.NewProc("DwmSetWindowAttribute")
	procGetModuleHandleW      = modKernel32.NewProc("GetModuleHandleW")
)

const (
	wsPopup           = 0x80000000
	wsExTopmost       = 0x00000008
	wsExToolWindow    = 0x00000080
	wsExLayered       = 0x00080000
	wsExNoActivate    = 0x08000000
	swShowNoActivate  = 4
	lwaAlpha          = 0x00000002
	spiGetWorkArea    = 0x0030
	idcHand           = 32649
	srccopy           = 0x00CC0020
	transparentBkMode = 1
	psSolid           = 0
	psNull            = 5
	dtLeft            = 0x00000000
	dtRight           = 0x00000002
	dtCenter          = 0x00000001
	dtVCenter         = 0x00000004
	dtSingleLine      = 0x00000020
	dtNoPrefix        = 0x00000800
	cleartypeQuality  = 5
	defaultCharset    = 1

	wmDestroy    = 0x0002
	wmPaint      = 0x000F
	wmEraseBkgnd = 0x0014
	wmTimer      = 0x0113
	wmLButtonUp  = 0x0202
	wmRButtonUp  = 0x0205
	wmAppDone    = 0x8001

	timerAnimID = 1
	timerHoldID = 2

	dwmwaWindowCornerPreference = 33
	dwmwcpRound                 = 2
	dwmwaBorderColor            = 34
)

type rect struct {
	Left, Top, Right, Bottom int32
}

type point struct {
	X, Y int32
}

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type paintStruct struct {
	Hdc         uintptr
	FErase      int32
	RcPaint     rect
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type toastState struct {
	hwnd      uintptr
	dpi       int32
	done      bool
	result    OptimizeResult
	alpha     int32
	fadingOut bool
	animTick  int32
	holdTicks int32
}

var appToast toastState

func rgb(r, g, b byte) uint32 {
	return uint32(r) | (uint32(g) << 8) | (uint32(b) << 16)
}

func scale(px int32) int32 {
	return px * appToast.dpi / 96
}

func formatBytes(b uint64) string {
	const (
		mb = 1024 * 1024
		gb = 1024 * 1024 * 1024
	)
	if b >= gb {
		return fmt.Sprintf("%.2f GB", float64(b)/float64(gb))
	}
	return fmt.Sprintf("%.0f MB", float64(b)/float64(mb))
}

// formatFreed renders a freed-byte delta; the delta is negative when nothing was released.
func formatFreed(freed int64) string {
	if freed < 0 {
		return formatBytes(0)
	}
	return formatBytes(uint64(freed))
}

// toastView is the pure presentation model for the completed-state toast card. It holds
// only text and 0..1 bar fractions; paintToast turns it into pixels. Keeping the display
// math here, off the real HDC, is what makes it testable.
type toastView struct {
	ModeDeep   bool
	ModeLabel  string
	Headline   string
	Released   bool
	BeforeFrac float64
	AfterFrac  float64
	Footer     string
}

func computeToastView(res OptimizeResult) toastView {
	v := toastView{}
	if res.Kernel == KernelCleaned {
		v.ModeDeep = true
		v.ModeLabel = "深度模式"
	} else {
		v.ModeLabel = "标准模式"
	}
	if res.FreedBytes >= 1024*1024 {
		v.Released = true
		v.Headline = "已释放 " + formatBytes(uint64(res.FreedBytes))
	} else {
		v.Headline = "内存已处于较佳状态"
	}
	v.BeforeFrac = clampPercent(res.Before.LoadPct)
	v.AfterFrac = clampPercent(res.After.LoadPct)
	v.Footer = fmt.Sprintf("占用 %d%% → %d%%   ·   可用 %s / %s",
		res.Before.LoadPct, res.After.LoadPct,
		formatBytes(res.After.AvailBytes), formatBytes(res.After.TotalBytes))
	return v
}

// clampPercent turns a load percentage into a 0..1 fraction, capping at 100%.
func clampPercent(p uint32) float64 {
	if p > 100 {
		p = 100
	}
	return float64(p) / 100
}

func makeFont(pt int32, weight int32) uintptr {
	face, _ := syscall.UTF16PtrFromString("Microsoft YaHei UI")
	height := -scale(pt)
	hFont, _, _ := procCreateFontW.Call(
		uintptr(height),
		0, 0, 0,
		uintptr(weight),
		0, 0, 0,
		defaultCharset,
		0, 0,
		cleartypeQuality,
		0,
		uintptr(unsafe.Pointer(face)),
	)
	return hFont
}

func drawText(hdc uintptr, text string, r rect, color uint32, hFont uintptr, flags uint32) {
	u16, _ := syscall.UTF16FromString(text)
	if len(u16) <= 1 {
		return
	}
	oldFont, _, _ := procSelectObject.Call(hdc, hFont)
	procSetTextColor.Call(hdc, uintptr(color))
	procSetBkMode.Call(hdc, transparentBkMode)
	procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)-1), uintptr(unsafe.Pointer(&r)), uintptr(flags|dtNoPrefix))
	procSelectObject.Call(hdc, oldFont)
}

func drawRoundRect(hdc uintptr, left, top, right, bottom, radius int32, fillColor uint32, borderColor uint32, hasBorder bool) {
	brush, _, _ := procCreateSolidBrush.Call(uintptr(fillColor))
	var pen uintptr
	if hasBorder {
		pen, _, _ = procCreatePen.Call(psSolid, 1, uintptr(borderColor))
	} else {
		pen, _, _ = procCreatePen.Call(psNull, 0, 0)
	}
	oldBrush, _, _ := procSelectObject.Call(hdc, brush)
	oldPen, _, _ := procSelectObject.Call(hdc, pen)
	procRoundRect.Call(hdc, uintptr(left), uintptr(top), uintptr(right), uintptr(bottom), uintptr(radius), uintptr(radius))
	procSelectObject.Call(hdc, oldBrush)
	procSelectObject.Call(hdc, oldPen)
	procDeleteObject.Call(brush)
	procDeleteObject.Call(pen)
}

func drawDot(hdc uintptr, cx, cy, r int32, color uint32) {
	brush, _, _ := procCreateSolidBrush.Call(uintptr(color))
	pen, _, _ := procCreatePen.Call(psNull, 0, 0)
	oldBrush, _, _ := procSelectObject.Call(hdc, brush)
	oldPen, _, _ := procSelectObject.Call(hdc, pen)
	procEllipse.Call(hdc, uintptr(cx-r), uintptr(cy-r), uintptr(cx+r), uintptr(cy+r))
	procSelectObject.Call(hdc, oldBrush)
	procSelectObject.Call(hdc, oldPen)
	procDeleteObject.Call(brush)
	procDeleteObject.Call(pen)
}

func paintToast(hwnd uintptr) {
	var ps paintStruct
	hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc == 0 {
		return
	}
	defer procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))

	var rc rect
	procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	w := rc.Right - rc.Left
	h := rc.Bottom - rc.Top

	memDC, _, _ := procCreateCompatibleDC.Call(hdc)
	memBmp, _, _ := procCreateCompatibleBitmap.Call(hdc, uintptr(w), uintptr(h))
	oldBmp, _, _ := procSelectObject.Call(memDC, memBmp)
	defer func() {
		procSelectObject.Call(memDC, oldBmp)
		procDeleteObject.Call(memBmp)
		procDeleteDC.Call(memDC)
	}()

	// Colors (sleek dark slate theme)
	bgColor := rgb(24, 26, 32)
	trackColor := rgb(44, 48, 58)
	textPrimary := rgb(245, 247, 250)
	textSecondary := rgb(156, 163, 175)
	accentCyan := rgb(56, 189, 248)
	accentGreen := rgb(52, 211, 153)
	badgeBg := rgb(36, 46, 56)
	ghostBarColor := rgb(78, 86, 104)

	bgBrush, _, _ := procCreateSolidBrush.Call(uintptr(bgColor))
	procFillRect.Call(memDC, uintptr(unsafe.Pointer(&rc)), bgBrush)
	procDeleteObject.Call(bgBrush)

	padX := scale(20)
	padY := scale(16)

	fHeader := makeFont(13, 600)
	fBadge := makeFont(11, 500)
	fBig := makeFont(22, 700)
	fSub := makeFont(12, 400)
	defer func() {
		procDeleteObject.Call(fHeader)
		procDeleteObject.Call(fBadge)
		procDeleteObject.Call(fBig)
		procDeleteObject.Call(fSub)
	}()

	if !appToast.done {
		// Optimizing state
		drawDot(memDC, padX+scale(5), padY+scale(9), scale(4), accentCyan)
		drawText(memDC, "正在优化内存...", rect{padX + scale(15), padY, w - padX, padY + scale(20)}, textPrimary, fHeader, dtLeft|dtVCenter|dtSingleLine)

		drawText(memDC, "正在清理进程工作集与系统缓存", rect{padX, padY + scale(30), w - padX, padY + scale(52)}, textSecondary, fSub, dtLeft|dtVCenter|dtSingleLine)

		// Indeterminate sliding bar
		barTop := padY + scale(68)
		barH := scale(8)
		barW := w - padX*2
		drawRoundRect(memDC, padX, barTop, padX+barW, barTop+barH, barH, trackColor, 0, false)

		segW := barW / 3
		cycle := (appToast.animTick * 10) % (barW + segW)
		segLeft := padX + cycle - segW
		segRight := segLeft + segW
		if segLeft < padX {
			segLeft = padX
		}
		if segRight > padX+barW {
			segRight = padX + barW
		}
		if segRight > segLeft {
			drawRoundRect(memDC, segLeft, barTop, segRight, barTop+barH, barH, accentCyan, 0, false)
		}

		drawText(memDC, "请稍候片刻", rect{padX, h - scale(28), w - padX, h - scale(10)}, textSecondary, fSub, dtLeft|dtVCenter|dtSingleLine)
	} else {
		res := appToast.result

		// Top row: status dot + title + mode badge
		drawDot(memDC, padX+scale(5), padY+scale(9), scale(4), accentGreen)
		drawText(memDC, "内存优化完成", rect{padX + scale(15), padY, w - scale(95), padY + scale(20)}, textPrimary, fHeader, dtLeft|dtVCenter|dtSingleLine)

		view := computeToastView(res)

		modeText := view.ModeLabel
		modeColor := textSecondary
		if view.ModeDeep {
			modeColor = accentGreen
		}
		badgeW := scale(64)
		badgeH := scale(20)
		badgeLeft := w - padX - badgeW
		drawRoundRect(memDC, badgeLeft, padY, badgeLeft+badgeW, padY+badgeH, scale(10), badgeBg, 0, false)
		drawText(memDC, modeText, rect{badgeLeft, padY, badgeLeft + badgeW, padY + badgeH}, modeColor, fBadge, dtCenter|dtVCenter|dtSingleLine)

		// Headline: freed amount
		headline := view.Headline
		var headlineColor uint32 = accentCyan
		if view.Released {
			headlineColor = accentGreen
		}
		drawText(memDC, headline, rect{padX, padY + scale(26), w - padX, padY + scale(58)}, headlineColor, fBig, dtLeft|dtVCenter|dtSingleLine)

		// Progress bar comparing Before (ghost) vs After (solid)
		barTop := padY + scale(68)
		barH := scale(8)
		barW := w - padX*2
		drawRoundRect(memDC, padX, barTop, padX+barW, barTop+barH, barH, trackColor, 0, false)

		if view.BeforeFrac > view.AfterFrac {
			ghostW := int32(float64(barW) * view.BeforeFrac)
			if ghostW > barH {
				drawRoundRect(memDC, padX, barTop, padX+ghostW, barTop+barH, barH, ghostBarColor, 0, false)
			}
		}
		afterW := int32(float64(barW) * view.AfterFrac)
		if afterW > 0 {
			if afterW < barH {
				afterW = barH
			}
			drawRoundRect(memDC, padX, barTop, padX+afterW, barTop+barH, barH, accentGreen, 0, false)
		}

		// Footer stats
		drawText(memDC, view.Footer, rect{padX, barTop + scale(14), w - padX, h - scale(10)}, textSecondary, fSub, dtLeft|dtVCenter|dtSingleLine)
	}

	procBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), memDC, 0, 0, srccopy)
}

func toastWndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	switch uMsg {
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		paintToast(hwnd)
		return 0
	case wmAppDone:
		appToast.done = true
		appToast.holdTicks = 0
		procInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmTimer:
		if wParam == timerAnimID {
			appToast.animTick++
			if !appToast.fadingOut {
				if appToast.alpha < 245 {
					appToast.alpha += 25
					if appToast.alpha > 245 {
						appToast.alpha = 245
					}
					procSetLayeredWindowAttributes.Call(hwnd, 0, uintptr(appToast.alpha), lwaAlpha)
				}
				if !appToast.done {
					procInvalidateRect.Call(hwnd, 0, 0)
				} else {
					appToast.holdTicks++
					// Hold for ~4.2 seconds (140 * 30ms)
					if appToast.holdTicks >= 140 {
						appToast.fadingOut = true
					}
				}
			} else {
				appToast.alpha -= 22
				if appToast.alpha <= 0 {
					procKillTimer.Call(hwnd, timerAnimID)
					procDestroyWindow.Call(hwnd)
					return 0
				}
				procSetLayeredWindowAttributes.Call(hwnd, 0, uintptr(appToast.alpha), lwaAlpha)
			}
		}
		return 0
	case wmLButtonUp, wmRButtonUp:
		if appToast.done {
			appToast.fadingOut = true
		}
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
	return ret
}

// RunToastUI displays the floating toast card and runs the optimization in a background goroutine.
func RunToastUI(worker func() OptimizeResult) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// Enable Per-Monitor V2 DPI awareness (-4)
	dpiCtx := ^uintptr(3)
	procSetProcessDpiAwarenessContext.Call(dpiCtx)

	dpiVal, _, _ := procGetDpiForSystem.Call()
	if dpiVal == 0 {
		dpiVal = 96
	}
	appToast = toastState{
		dpi:   int32(dpiVal),
		alpha: 15,
	}

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString("AntirayMemOptToastClass")
	cursor, _, _ := procLoadCursorW.Call(0, idcHand)

	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		LpfnWndProc:   syscall.NewCallback(toastWndProc),
		HInstance:     hInst,
		HCursor:       cursor,
		LpszClassName: className,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	winW := scale(368)
	winH := scale(126)
	margin := scale(18)

	var workArea rect
	procSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&workArea)), 0)
	posX := workArea.Right - winW - margin
	posY := workArea.Bottom - winH - margin
	if posX < 0 {
		posX = margin
	}
	if posY < 0 {
		posY = margin
	}

	title, _ := syscall.UTF16PtrFromString("内存优化")
	hwnd, _, _ := procCreateWindowExW.Call(
		wsExTopmost|wsExToolWindow|wsExLayered|wsExNoActivate,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		wsPopup,
		uintptr(posX),
		uintptr(posY),
		uintptr(winW),
		uintptr(winH),
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		// Fallback: still run optimization even if window creation failed
		worker()
		return
	}
	appToast.hwnd = hwnd

	// Apply Windows 11 native rounded corners and subtle border
	cornerPref := uint32(dwmwcpRound)
	procDwmSetWindowAttribute.Call(hwnd, dwmwaWindowCornerPreference, uintptr(unsafe.Pointer(&cornerPref)), unsafe.Sizeof(cornerPref))
	borderCol := rgb(56, 62, 76)
	procDwmSetWindowAttribute.Call(hwnd, dwmwaBorderColor, uintptr(unsafe.Pointer(&borderCol)), unsafe.Sizeof(borderCol))

	procSetLayeredWindowAttributes.Call(hwnd, 0, uintptr(appToast.alpha), lwaAlpha)
	procShowWindow.Call(hwnd, swShowNoActivate)
	procUpdateWindow.Call(hwnd)
	procSetTimer.Call(hwnd, timerAnimID, 30, 0)

	go func() {
		res := worker()
		appToast.result = res
		procPostMessageW.Call(hwnd, wmAppDone, 0, 0)
	}()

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
