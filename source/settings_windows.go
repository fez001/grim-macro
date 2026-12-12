//go:build windows

package main

// The main window, kept compact. Left: hotkeys (change or turn off each
// one), the timed key press (key, delay, hold) and "Saving and window"
// (snapshots, clips, the console, the window's colours), and next to Save
// the game's resolution. Right: "In-game
// overlay" (where the ARMED label goes, and the stats box and its rows), then
// a live status line and the activity list - what the console used to show,
// apart from arming, disarming and the hotkeys.
//
// Windows' own checkboxes, buttons and group boxes ignore custom text colours
// when visual styles are on, so those are drawn here: buttons, checkboxes,
// round choice buttons and colour swatches are owner-drawn buttons, group
// frames are painted by the window, the resolution drop-down (next to Save)
// is an owner-drawn button that opens a menu, the status line is an
// owner-drawn static, and the key boxes are a small control of our own
// (click, then press a key). The activity list is a read-only rich edit
// control, so its text can be selected and copied like any text. The two
// number boxes are standard edit controls, coloured through
// WM_CTLCOLOREDIT. Every colour comes from the
// palette worked out from the text and background colours (options.go).
//
// Runs on its own thread and sleeps in GetMessage when untouched. The
// detection loop hands it new numbers four times a second while armed and
// log lines as they happen, through PostMessage, so it never waits for this
// window. Saving applies the settings at once (the loop picks them up through
// a channel) and writes them into detector.ini. While the window has focus
// the hotkeys are paused, so pressing a key to pick it doesn't also arm,
// take a screenshot, and so on. Closing the window quits.

import (
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	modComctl                    = syscall.NewLazyDLL("comctl32.dll")
	modDwm                       = syscall.NewLazyDLL("dwmapi.dll")
	modUxTheme                   = syscall.NewLazyDLL("uxtheme.dll")
	modComdlg                    = syscall.NewLazyDLL("comdlg32.dll")
	modShell                     = syscall.NewLazyDLL("shell32.dll")
	procInitCommonControlsEx     = modComctl.NewProc("InitCommonControlsEx")
	procDwmSetWindowAttribute    = modDwm.NewProc("DwmSetWindowAttribute")
	procSetWindowTheme           = modUxTheme.NewProc("SetWindowTheme")
	procChooseColorW             = modComdlg.NewProc("ChooseColorW")
	procShellExecuteW            = modShell.NewProc("ShellExecuteW")
	procCreateActCtxW            = modK32.NewProc("CreateActCtxW")
	procActivateActCtx           = modK32.NewProc("ActivateActCtx")
	procGetSystemDirectoryW      = modK32.NewProc("GetSystemDirectoryW")
	procGlobalAlloc              = modK32.NewProc("GlobalAlloc")
	procGlobalLock               = modK32.NewProc("GlobalLock")
	procGlobalUnlock             = modK32.NewProc("GlobalUnlock")
	procGlobalFree               = modK32.NewProc("GlobalFree")
	procRtlMoveMemory            = modK32.NewProc("RtlMoveMemory")
	procSendMessageW             = modUser.NewProc("SendMessageW")
	procPostMessageW             = modUser.NewProc("PostMessageW")
	procGetWindowTextW           = modUser.NewProc("GetWindowTextW")
	procSetWindowTextW           = modUser.NewProc("SetWindowTextW")
	procEnableWindow             = modUser.NewProc("EnableWindow")
	procIsWindowEnabled          = modUser.NewProc("IsWindowEnabled")
	procMoveWindow               = modUser.NewProc("MoveWindow")
	procIsDialogMessageW         = modUser.NewProc("IsDialogMessageW")
	procGetDpiForWindow          = modUser.NewProc("GetDpiForWindow")
	procGetDpiForSystem          = modUser.NewProc("GetDpiForSystem")
	procAdjustWindowRectEx       = modUser.NewProc("AdjustWindowRectEx")
	procAdjustWindowRectExForDpi = modUser.NewProc("AdjustWindowRectExForDpi")
	procLoadIconW                = modUser.NewProc("LoadIconW")
	procLoadImageW               = modUser.NewProc("LoadImageW")
	procFrameRect                = modUser.NewProc("FrameRect")
	procSetFocus                 = modUser.NewProc("SetFocus")
	procGetFocus                 = modUser.NewProc("GetFocus")
	procGetClientRect            = modUser.NewProc("GetClientRect")
	procRedrawWindow             = modUser.NewProc("RedrawWindow")
	procOpenClipboard            = modUser.NewProc("OpenClipboard")
	procEmptyClipboard           = modUser.NewProc("EmptyClipboard")
	procSetClipboardData         = modUser.NewProc("SetClipboardData")
	procCloseClipboard           = modUser.NewProc("CloseClipboard")
	procGetSystemMetrics         = modUser.NewProc("GetSystemMetrics")
	procDeleteObject             = modGDI.NewProc("DeleteObject")
	procSetBkColor               = modGDI.NewProc("SetBkColor")
	procCreatePen                = modGDI.NewProc("CreatePen")
	procMoveToEx                 = modGDI.NewProc("MoveToEx")
	procLineTo                   = modGDI.NewProc("LineTo")
	procEllipse                  = modGDI.NewProc("Ellipse")
	procPolygon                  = modGDI.NewProc("Polygon")
	procCreatePopupMenu          = modUser.NewProc("CreatePopupMenu")
	procAppendMenuW              = modUser.NewProc("AppendMenuW")
	procTrackPopupMenuEx         = modUser.NewProc("TrackPopupMenuEx")
	procDestroyMenu              = modUser.NewProc("DestroyMenu")
	procGetWindowRect            = modUser.NewProc("GetWindowRect")
	procGetScrollInfo            = modUser.NewProc("GetScrollInfo")
	procGetCapture               = modUser.NewProc("GetCapture")
	procGetParent                = modUser.NewProc("GetParent")
	procIsIconic                 = modUser.NewProc("IsIconic")
	procDestroyWindow            = modUser.NewProc("DestroyWindow")
	procSetWindowLongPtrW        = modUser.NewProc("SetWindowLongPtrW")
	procCallWindowProcW          = modUser.NewProc("CallWindowProcW")
	procTrackMouseEvent          = modUser.NewProc("TrackMouseEvent")
	modMsftedit                  = syscall.NewLazyDLL("Msftedit.dll") // the rich edit control
)

const (
	wmActivate        = 0x0006
	wmSetFocus        = 0x0007
	wmKillFocus       = 0x0008
	wmEnable          = 0x000A
	wmSetRedraw       = 0x000B
	wmClose           = 0x0010
	wmEndSession      = 0x0016
	wmSetFont         = 0x0030
	wmDrawItem        = 0x002B
	wmMeasureItem     = 0x002C
	wmGetDlgCode      = 0x0087
	wmChar            = 0x0102
	wmSysKeyDown      = 0x0104
	wmSysKeyUp        = 0x0105
	wmSysChar         = 0x0106
	wmCommand         = 0x0111
	wmCtlColorEdit    = 0x0133
	wmCtlColorListBox = 0x0134
	wmCtlColorStatic  = 0x0138
	wmDpiChanged      = 0x02E0
	wmUILog           = wmApp + 20 // new lines in the activity log
	wmUIStats         = wmApp + 21 // new live numbers
	wmUIPosPicked     = wmApp + 22 // the overlay's position was picked (wParam 1) or not (0)
	bnClicked         = 0
	bnDoubleClicked   = 5
	dlgcWantAllKeys   = 0x0004
	odsSelected       = 0x0001
	odsDisabled       = 0x0004
	odsFocus          = 0x0010
	odsNoFocusRect    = 0x0200
	odtListBox        = 2
	odtStatic         = 5
	lbAddString       = 0x0180
	lbDeleteString    = 0x0182
	lbResetContent    = 0x0184
	lbGetTopIndex     = 0x018E
	lbSetTopIndex     = 0x0197

	wsChild         = 0x40000000
	wsVisible       = 0x10000000
	wsTabStop       = 0x00010000
	wsVScroll       = 0x00200000
	wsCaption       = 0x00C00000
	wsSysMenu       = 0x00080000
	wsMinimizeBox   = 0x00020000
	wsExClientEdge  = 0x00000200
	ssRight         = 0x2
	enSetFocus      = 0x0100
	enKillFocus     = 0x0200
	wmMouseLeave    = 0x02A3
	tmeLeave        = 0x2
	gwlpWndProc     = ^uintptr(3) // GWLP_WNDPROC (-4)
	wsExControlPar  = 0x00010000
	bsOwnerDraw     = 0xB
	ssCenterImage   = 0x200
	ssOwnerDraw     = 0xD
	esAutoHScroll   = 0x80
	esMultiline     = 0x0004
	esAutoVScroll   = 0x0040
	esNoHideSel     = 0x0100 // the selection stays shown when another control has the focus
	esReadOnly      = 0x0800
	esNoScrollHide  = 0x2000 // ES_DISABLENOSCROLL: the scroll bar always takes its room
	swMinimize      = 6
	swShowNormal    = 1
	swpNoZOrder     = 0x4
	cwUseDefault    = 0x80000000
	iccStandard     = 0x4000
	actctxAsmDir    = 0x4
	actctxResName   = 0x8
	idcArrow        = 32512
	idcIBeam        = 32513
	idiApplication  = 32512
	dtLeft          = 0x0
	dtCalcRect      = 0x400
	dtNoPrefix      = 0x800
	dtEndEllipsis   = 0x8000
	dtEditControl   = 0x2000 // with dtWordBreak: a word too long for a line is broken too
	mfString        = 0x0
	mfGrayed        = 0x1
	mfChecked       = 0x8
	tpmLeftAlign    = 0x0
	tpmTopAlign     = 0x0
	tpmNoNotify     = 0x80
	tpmReturnCmd    = 0x100
	vkTab           = 0x09
	vkReturn        = 0x0D
	vkShift         = 0x10
	vkControl       = 0x11
	vkMenu          = 0x12
	ccRGBInit       = 0x1
	ccFullOpen      = 0x2
	ccAnyColor      = 0x100
	gmemMoveable    = 0x2
	cfUnicodeText   = 13
	rdwInvalidate   = 0x1
	rdwErase        = 0x4
	rdwAllChildren  = 0x80
	rdwFrame        = 0x400
	wsMaximizeBox   = 0x00010000
	wsThickFrame    = 0x00040000
	wsClipChildren  = 0x02000000
	wmSize          = 0x0005
	wmGetMinMaxInfo = 0x0024
	sizeRestored    = 0
	sizeMinimized   = 1
	smCxMaximized   = 61
	smCyMaximized   = 62
	settingsStyle   = wsCaption | wsSysMenu | wsMinimizeBox | wsMaximizeBox | wsThickFrame | wsClipChildren
	settingsExStyle = wsExControlPar
	settingsFontPt  = 9
	logShow         = 500 // lines in the activity list
)

// SettingsStart is what the main window starts with.
type SettingsStart struct {
	IniPath, Dir string
	Keys         Hotkeys
	Press        PressSettings
	Opts         Options
	WinW, WinH   int      // its size from detector.ini (at 100% scaling; 0 = the smallest)
	Overlay      *Overlay // nil if it isn't running
	Screen       ScreenChoice
	Replay       ReplaySettings // what the clip viewer detects with
	Area         [4]int         // the watch area, monitor pixels
	Res          [2]int         // the resolution settings: detector.ini's, detector_swatch.ini's (0 = auto)
	Tune         [2]TuneSet     // the brightness match (Tuning tab): detector.ini's, detector_swatch.ini's
}

// ScreenChoice is what the monitor picker shows.
type ScreenChoice struct {
	Mons     []Monitor
	Setting  int // monitor in detector.ini (-1 = the main one)
	Watching int // the one being watched (index in Mons)
}

// SettingsUpdate is sent to the detection loop when Save is pressed.
type SettingsUpdate struct {
	Keys  Hotkeys
	Press PressSettings
	Opts  Options
	Res   [2]int // the resolution settings: detector.ini's, detector_swatch.ini's
	Tune  [2]TuneSet
	// Retuned: detector_tuned.ini was (re)written (Tuning tab): read it again
	Retuned bool
}

// SettingsUI is used from the detection loop; the rest runs on the window's thread.
type SettingsUI struct {
	Updates chan SettingsUpdate
	active  atomic.Bool
	covered atomic.Bool // one of its windows is in front of the game over the watch area, seen by the detector
	logQ    atomic.Bool // a wmUILog is on its way
	statsQ  atomic.Bool // a wmUIStats is on its way
	mu      sync.Mutex
	stats   StatsView
	area    [4]int // the watch area, monitor pixels
}

// Active reports the main window has focus (hotkeys are paused then).
func (u *SettingsUI) Active() bool { return u.active.Load() }

// SetStats shows new live numbers in the status line.
func (u *SettingsUI) SetStats(v StatsView) {
	u.mu.Lock()
	u.stats = v
	u.mu.Unlock()
	if u.statsQ.CompareAndSwap(false, true) {
		if r, _, _ := procPostMessageW.Call(gSetHwnd, wmUIStats, 0, 0); r == 0 {
			u.statsQ.Store(false) // (not sent: the next one tries again)
		}
	}
}

type drawItem struct { // DRAWITEMSTRUCT
	ctlType, ctlID, itemID, itemAction, itemState uint32
	hwndItem, hdc                                 uintptr
	rc                                            rect
	itemData                                      uintptr
}

type measureItem struct { // MEASUREITEMSTRUCT
	ctlType, ctlID, itemID, itemWidth, itemHeight uint32
	itemData                                      uintptr
}

type trackMouse struct { // TRACKMOUSEEVENT
	size, flags uint32
	hwnd        uintptr
	hoverTime   uint32
}

type minMaxInfo struct { // MINMAXINFO
	reserved, maxSize, maxPosition, minTrack, maxTrack [2]int32
}

type chooseColor struct { // CHOOSECOLORW
	size       uint32
	owner      uintptr
	instance   uintptr
	rgbResult  uint32
	custColors *[16]uint32
	flags      uint32
	custData   uintptr
	hook       uintptr
	template   *uint16
}

// gQuit ends the program; main sets it. Closing the window calls it.
var gQuit func()

// window-thread state
var (
	gSet        *SettingsUI
	gSetOv      *Overlay
	gSetIni     string
	gSetDir     string
	gSetHwnd    uintptr
	gSetCtl     = map[int]uintptr{}  // control ID -> window
	gChecked    = map[int]bool{}     // owner-drawn checkboxes
	gKeyVK      = map[uintptr]int{}  // key box window -> key
	gKeyPicked  = map[uintptr]bool{} // a key was pressed since the box got focus
	gKeysNow    Hotkeys              // the settings as last saved (or loaded)
	gPressNow   PressSettings
	gOptsNow    Options
	gDefKeys    = DefaultHotkeys()
	gSetFont    uintptr
	gSetBold    uintptr
	gSetDPI     = 96
	gSetOK      bool // status line: fine or a problem (red)
	gSetClass   = syscall.StringToUTF16Ptr("SpawnDetectorSettings")
	gKeyClass   = syscall.StringToUTF16Ptr("SpawnDetectorKeyBox")
	gSetLayout  = settingsLayout()
	gPal        palette
	gPickText   uint32 // colours in the swatches (saved or not)
	gPickBack   uint32
	gRowCol     [numStatsRows]uint32 // ... the stats box rows' colours
	gPosX       int                  // the custom overlay position (last picked, or loaded)
	gPosY       int
	gStartInfo  SettingsStart       // what the window started with
	gScreen     ScreenChoice        // the monitors, and the one picked
	gRes        [2]int              // the resolution settings: detector.ini's, detector_swatch.ini's (saved at once)
	gCustColors = firstCustColors() // the colour picker's custom colours
	gBrBg       uintptr
	gBrBox      uintptr
	gBrBoxOff   uintptr
	gBrBorder   uintptr
	gBrAccent   uintptr
	gBrFrame    uintptr
	gBrButton   uintptr
	gBrButtonDn uintptr
	gBrSurface  uintptr                 // the cards
	gBrCache    = map[uint32]uintptr{}  // brushes by colour (0xRRGGBB), made again with the palette
	gSetTitle   uintptr                 // card titles
	gSetBig     uintptr                 // the live readout's figures
	gCtlSpec    = map[uintptr]ctlSpec{} // control window -> its layout entry
	gHover      uintptr                 // the button under the mouse (0: none)
	gOldProc    = map[uintptr]uintptr{} // owner-drawn buttons' own window procedures
	gHoverProc  uintptr                 // hoverProc, as a callback
	gPaintDC    uintptr                 // the window's off-screen picture, kept between paints
	gPaintBmp   uintptr
	gPaintW     int32
	gPaintH     int32

	// activity list
	gLogN      uint64    // log lines read so far
	gLogBuf    []logLine // reused for each batch
	gLogView   logView   // what the list shows (logview.go)
	gLogRich   bool      // the list is a rich edit (else, if that failed, a plain edit: no colours)
	gLogWait   bool      // new lines wait until the mouse button is let go (text being selected)
	gMeasureDC uintptr   // for measuring text
	gTimeW     int32     // width of the time column

	// the status line is drawn off screen here, then copied
	gStripDC, gStripBmp uintptr
	gStripW, gStripH    int32

	// window size
	gWantW, gWantH int   // size at the start (detector.ini, at 100% scaling; 0 = the smallest)
	gMinW, gMinH   int32 // smallest window (outer size, pixels)
	gExW, gExH     int   // how much bigger than the smallest the client area is (pixels)
	gNormW, gNormH int   // client size when last neither minimised nor maximised (pixels)
	gInDPI         bool
)

func sc(v int) int { return (v*gSetDPI + 48) / 96 }

// lparamPtr is the struct a message's lParam points to. Windows owns that
// memory (it isn't Go memory the garbage collector moves or frees), and it
// stays valid while the message is being handled.
func lparamPtr(lp uintptr) unsafe.Pointer { return unsafe.Pointer(lp) }

func StartSettings(st SettingsStart) (*SettingsUI, error) {
	gWantW, gWantH = st.WinW, st.WinH // (read by the window's thread once it starts)
	gStartInfo, gScreen, gRes, gTune = st, st.Screen, st.Res, st.Tune
	u := &SettingsUI{Updates: make(chan SettingsUpdate, 1), area: st.Area}
	ready := make(chan error, 1)
	go u.run(st, ready)
	if err := <-ready; err != nil {
		return nil, err
	}
	return u, nil
}

func (u *SettingsUI) run(st SettingsStart, ready chan error) {
	runtime.LockOSThread()
	keys, press, opts := st.Keys, st.Press, st.Opts
	gSet, gSetOv, gSetIni, gSetDir = u, st.Overlay, st.IniPath, st.Dir
	if ColorProblem(opts.TextColor, opts.BackColor) != "" {
		logf(logWarn, "WARNING: ui_text_color %s and ui_background_color %s in detector.ini are too close to read; using white on black.",
			FormatColor(opts.TextColor), FormatColor(opts.BackColor))
		def := DefaultOptions()
		opts.TextColor, opts.BackColor = def.TextColor, def.BackColor
	}
	enableVisualStyles()
	icc := [2]uint32{8, iccStandard} // INITCOMMONCONTROLSEX
	procInitCommonControlsEx.Call(uintptr(unsafe.Pointer(&icc[0])))
	gMeasureDC, _, _ = procCreateCompatibleDC.Call(0)

	inst, _, _ := procGetModuleHandleW.Call(0)
	arrow, _, _ := procLoadCursorW.Call(0, idcArrow)
	icon, iconSm := appIcon(inst, false), appIcon(inst, true)
	// No class background: WM_ERASEBKGND paints it in the current colour.
	wc := wndClassEx{cbSize: uint32(unsafe.Sizeof(wndClassEx{})), wndProc: syscall.NewCallback(setProc),
		instance: inst, icon: icon, iconSm: iconSm, cursor: arrow, className: gSetClass}
	if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		ready <- errors.New("RegisterClassEx: " + err.Error())
		return
	}
	beam, _, _ := procLoadCursorW.Call(0, idcIBeam)
	kc := wndClassEx{cbSize: uint32(unsafe.Sizeof(wndClassEx{})), wndProc: syscall.NewCallback(keyBoxProc),
		instance: inst, cursor: beam, className: gKeyClass}
	if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&kc))); r == 0 {
		ready <- errors.New("RegisterClassEx: " + err.Error())
		return
	}
	title := syscall.StringToUTF16Ptr("Spawn Detector " + version)
	gSetHwnd, _, _ = procCreateWindowExW.Call(settingsExStyle, uintptr(unsafe.Pointer(gSetClass)),
		uintptr(unsafe.Pointer(title)), settingsStyle, cwUseDefault, cwUseDefault, 400, 560, 0, 0, inst, 0)
	if gSetHwnd == 0 {
		ready <- errors.New("could not create the main window")
		return
	}
	gdipStart()
	gHoverProc = syscall.NewCallback(hoverProc)
	for _, s := range gSetLayout {
		if s.kind != kGroup { // group frames are painted, not windows
			h := createControl(s, inst)
			gSetCtl[s.id] = h
			gCtlSpec[h] = s
			switch s.kind {
			case kCheck, kRadio, kButton, kDefButton, kSwatch, kDrop, kTab:
				if old, _, _ := procSetWindowLongPtrW.Call(h, gwlpWndProc, gHoverProc); old != 0 {
					gOldProc[h] = old
				}
			}
		}
	}
	applyPalette(makePalette(opts.TextColor, opts.BackColor))
	dpi := uintptr(0)
	if procGetDpiForWindow.Find() == nil {
		dpi, _, _ = procGetDpiForWindow.Call(gSetHwnd)
	} else if procGetDpiForSystem.Find() == nil {
		dpi, _, _ = procGetDpiForSystem.Call()
	}
	applyDPI(int(dpi), nil)
	showPage(pageMain)
	fillUI(keys, press, opts)
	gKeysNow, gPressNow, gOptsNow = keys, press, opts
	lockDetection() // (the tuned profile locks the detection settings)
	setStatus("A key or monitor you pick is saved at once; other changes need Save.", true)
	streamAll() // (hidden from screen captures unless "Show on stream" says otherwise)
	if opts.OnStream {
		logMsg(logInfo, "Show on stream is on: OBS (Window Capture or Display Capture) and Discord can see the main window.")
	}
	// The activity list: everything logged so far, then each line as it comes.
	gLog.setNotify(func() {
		if u.logQ.CompareAndSwap(false, true) {
			if r, _, _ := procPostMessageW.Call(gSetHwnd, wmUILog, 0, 0); r == 0 {
				u.logQ.Store(false) // (not sent: the next line tries again)
			}
		}
	})
	drainLog()
	if opts.Console {
		if err := showConsole(gLogView.lines, false); err != nil {
			logf(logWarn, "WARNING: %v", err)
		}
	}
	procShowWindow.Call(gSetHwnd, swShowNormal)
	ready <- nil

	var msg winMsg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		// Tab between controls, Enter = Save
		if r, _, _ := procIsDialogMessageW.Call(gSetHwnd, uintptr(unsafe.Pointer(&msg))); r != 0 {
			continue
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

// appIcon is the program's own icon (icon group 1 in the .exe, from
// spawn.ico) at the size Windows uses for big or small icons, or Windows'
// default icon if it's missing.
func appIcon(inst uintptr, small bool) uintptr {
	const imageIcon, smCxIcon, smCyIcon, smCxSmIcon, smCySmIcon = 1, 11, 12, 49, 50
	mx, my := uintptr(smCxIcon), uintptr(smCyIcon)
	if small {
		mx, my = smCxSmIcon, smCySmIcon
	}
	w, _, _ := procGetSystemMetrics.Call(mx)
	h, _, _ := procGetSystemMetrics.Call(my)
	if ic, _, _ := procLoadImageW.Call(inst, 1, imageIcon, w, h, 0); ic != 0 {
		return ic
	}
	ic, _, _ := procLoadIconW.Call(0, idiApplication)
	return ic
}

// darkTitleBar asks Windows 10 (20H1+) / 11 for a dark (or light) title bar; ignored elsewhere.
func darkTitleBar(hwnd uintptr, dark bool) {
	if procDwmSetWindowAttribute.Find() != nil {
		return
	}
	on := int32(0)
	if dark {
		on = 1
	}
	for _, attr := range []uintptr{20, 19} { // DWMWA_USE_IMMERSIVE_DARK_MODE (19 on older builds)
		if r, _, _ := procDwmSetWindowAttribute.Call(hwnd, attr, uintptr(unsafe.Pointer(&on)), 4); r == 0 {
			return
		}
	}
}

type actCtxW struct {
	size    uint32
	flags   uint32
	source  *uint16
	arch    uint16
	lang    uint16
	asmDir  *uint16
	resName uintptr
	appName *uint16
	hModule uintptr
}

// enableVisualStyles gives the number boxes the normal Windows 10/11 look
// (common controls v6) without a manifest in the .exe: it activates the
// manifest Windows keeps in shell32.dll for exactly this. If anything fails
// the window still works, with the older look.
func enableVisualStyles() {
	if procCreateActCtxW.Find() != nil || procActivateActCtx.Find() != nil {
		return
	}
	var dir [260]uint16
	n, _, _ := procGetSystemDirectoryW.Call(uintptr(unsafe.Pointer(&dir[0])), uintptr(len(dir)))
	if n == 0 || n >= uintptr(len(dir)) {
		return
	}
	sys := syscall.UTF16ToString(dir[:n])
	src, _ := syscall.UTF16PtrFromString(sys + `\shell32.dll`)
	asmDir, _ := syscall.UTF16PtrFromString(sys)
	ac := actCtxW{flags: actctxResName | actctxAsmDir, source: src, asmDir: asmDir, resName: 124}
	ac.size = uint32(unsafe.Sizeof(ac))
	h, _, _ := procCreateActCtxW.Call(uintptr(unsafe.Pointer(&ac)))
	if h == 0 || h == ^uintptr(0) {
		return
	}
	var cookie uintptr
	procActivateActCtx.Call(h, uintptr(unsafe.Pointer(&cookie)))
}

func createControl(s ctlSpec, inst uintptr) uintptr {
	class, style, ex := "STATIC", uintptr(wsChild|wsVisible), uintptr(0)
	switch s.kind {
	case kLabel:
		style |= ssCenterImage
	case kHint:
		style |= ssCenterImage | ssRight
	case kNote, kStatus:
	case kStrip:
		style |= ssOwnerDraw
	case kLog:
		class, style = "EDIT", style|wsVScroll|esMultiline|esAutoVScroll|esNoHideSel|esReadOnly|esNoScrollHide
		if modMsftedit.Load() == nil {
			class = "RICHEDIT50W"
		}
	case kHotkey:
		class, style = "SpawnDetectorKeyBox", style|wsTabStop
	case kReport:
		class, style = "EDIT", style|wsTabStop|wsVScroll|esMultiline|esAutoVScroll|esReadOnly // (its rounded box is painted by the window)
	case kCheck, kRadio, kButton, kDefButton, kSwatch, kDrop, kTab:
		class, style = "BUTTON", style|wsTabStop|bsOwnerDraw
	case kEdit:
		class, style = "EDIT", style|wsTabStop|esAutoHScroll // (its rounded box is painted by the window)
	}
	c, _ := syscall.UTF16PtrFromString(class)
	t, _ := syscall.UTF16PtrFromString(s.text)
	h, _, _ := procCreateWindowExW.Call(ex, uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(t)), style,
		0, 0, 0, 0, gSetHwnd, uintptr(s.id), inst, 0)
	if s.kind == kLog {
		gLogRich = h != 0 && class != "EDIT"
		if h == 0 && class != "EDIT" { // (no rich edit: a plain one, without colours)
			c, _ = syscall.UTF16PtrFromString("EDIT")
			h, _, _ = procCreateWindowExW.Call(ex, uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(t)), style,
				0, 0, 0, 0, gSetHwnd, uintptr(s.id), inst, 0)
		}
	}
	return h
}

// applyDPI sets the fonts and sizes for dpi (0 = unknown: 96) and lays the
// window out again. suggested is the window rectangle Windows proposes after
// a DPI change (nil at the start: the size from detector.ini).
func applyDPI(dpi int, suggested *rect) {
	if dpi <= 0 {
		dpi = 96
	}
	gSetDPI = dpi
	face := syscall.StringToUTF16Ptr("Segoe UI")
	mk := func(pt, weight int) uintptr {
		f, _, _ := procCreateFontW.Call(uintptr(-(pt*dpi+36)/72), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face))) // DEFAULT_CHARSET, ClearType
		return f
	}
	font, bold := mk(settingsFontPt, 400), mk(settingsFontPt, 600)
	title, big := mk(settingsFontPt+1, 600), mk(15, 600)
	procSelectObject.Call(gMeasureDC, font)            // so the old fonts aren't in use when they're deleted
	for _, dc := range []uintptr{gStripDC, gPaintDC} { // (they may hold the old title or figure fonts)
		if dc != 0 {
			procSelectObject.Call(dc, font)
		}
	}
	for _, s := range gSetLayout {
		if hw := gSetCtl[s.id]; hw != 0 {
			procSendMessageW.Call(hw, wmSetFont, font, 0)
		}
	}
	for _, f := range []uintptr{gSetFont, gSetBold, gSetTitle, gSetBig} {
		if f != 0 {
			procDeleteObject.Call(f)
		}
	}
	gSetFont, gSetBold, gSetTitle, gSetBig = font, bold, title, big
	gTimeW = textWidth(gMeasureDC, gSetFont, "00:00:00") + int32(sc(10))
	reloadLog() // (its sizes are in points and twips: set again for this DPI)

	// The smallest window (the layout's size) and the one to use now.
	gMinW, gMinH = windowSize(settingsW, settingsH)
	var x, y, w, h int32
	flags := uintptr(swpNoZOrder | swpNoActivate)
	if suggested != nil {
		x, y, w, h = suggested.left, suggested.top, suggested.right-suggested.left, suggested.bottom-suggested.top
	} else {
		w, h = windowSize(max(gWantW, settingsW), max(gWantH, settingsH))
		mw, _, _ := procGetSystemMetrics.Call(smCxMaximized) // no bigger than the screen
		mh, _, _ := procGetSystemMetrics.Call(smCyMaximized)
		if mw > 0 && mh > 0 {
			w, h = min(w, int32(mw)), min(h, int32(mh))
		}
		flags |= swpNoMove
	}
	gInDPI = true // (WM_SIZE waits: everything is laid out below)
	procSetWindowPos.Call(gSetHwnd, 0, uintptr(x), uintptr(y), uintptr(max(w, gMinW)), uintptr(max(h, gMinH)), flags)
	gInDPI = false
	gExW, gExH = -1, -1
	fitToClient()
}

// windowSize is the window's outer size for a client area of w x h (at 100%
// scaling), at the current DPI.
func windowSize(w, h int) (int32, int32) {
	r := rect{0, 0, int32(sc(w)), int32(sc(h))}
	if procAdjustWindowRectExForDpi.Find() == nil {
		procAdjustWindowRectExForDpi.Call(uintptr(unsafe.Pointer(&r)), settingsStyle, 0, settingsExStyle, uintptr(gSetDPI))
	} else {
		procAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&r)), settingsStyle, 0, settingsExStyle)
	}
	return r.right - r.left, r.bottom - r.top
}

// ctlRect is where a control goes at the current DPI and window size.
func ctlRect(s ctlSpec) (x, y, w, h int) {
	return growRect(s.grow, sc(s.x), sc(s.y), sc(s.w), sc(s.h), gExW, gExH)
}

// childRect is where a control's window goes: its layout rectangle, apart
// from the text boxes, which sit inside a rounded box the window paints
// around them (boxRect).
func childRect(s ctlSpec) (x, y, w, h int) {
	x, y, w, h = ctlRect(s)
	switch s.kind {
	case kEdit: // one line of text, centred in its box
		th := sc(16)
		return x + sc(8), y + (h-th)/2, w - sc(16), th
	case kReport:
		return x + sc(8), y + sc(6), w - sc(10), h - sc(12)
	case kLog:
		return x + sc(4), y + sc(6), w - sc(6), h - sc(12)
	}
	return
}

// hasBox: the window paints a rounded box around this control (childRect).
func hasBox(k ctlKind) bool { return k == kEdit || k == kReport || k == kLog }

// fitToClient lays the controls out for the window's size: the right-hand
// column takes any room beyond the smallest size. The activity list wraps
// its lines again by itself, and stays at its end if it was there.
func fitToClient() {
	if gSetCtl[idLog] == 0 {
		return
	}
	var cr rect
	procGetClientRect.Call(gSetHwnd, uintptr(unsafe.Pointer(&cr)))
	exW, exH := max(int(cr.right)-sc(settingsW), 0), max(int(cr.bottom)-sc(settingsH), 0)
	if exW == gExW && exH == gExH {
		return
	}
	follow := logAtBottom()
	gExW, gExH = exW, exH
	for _, s := range gSetLayout {
		if hw := gSetCtl[s.id]; hw != 0 {
			x, y, w, h := childRect(s)
			procMoveWindow.Call(hw, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 1)
		}
	}
	if follow {
		logSend(wmVScroll, sbBottom, 0)
	}
	procInvalidateRect.Call(gSetHwnd, 0, 1)
}

// saveWindowSize remembers the window's size in detector.ini (if it changed).
func saveWindowSize() {
	if gNormW <= 0 || gNormH <= 0 {
		return
	}
	w, h := (gNormW*96+gSetDPI/2)/gSetDPI, (gNormH*96+gSetDPI/2)/gSetDPI
	if w <= settingsW {
		w = 0 // the smallest
	}
	if h <= settingsH {
		h = 0
	}
	if w != gWantW || h != gWantH {
		SaveWindowSize(gSetIni, w, h)
	}
}

// applyPalette switches the window to new colours.
func applyPalette(p palette) {
	gPal = p
	old := []uintptr{gBrBg, gBrBox, gBrBoxOff, gBrBorder, gBrAccent, gBrFrame, gBrButton, gBrButtonDn, gBrSurface}
	gBrBg, gBrBox, gBrBoxOff, gBrBorder = brush(cref(p.Bg)), brush(cref(p.Box)), brush(cref(p.BoxOff)), brush(cref(p.Border))
	gBrAccent, gBrFrame, gBrButton, gBrButtonDn = brush(cref(p.Accent)), brush(cref(p.Frame)), brush(cref(p.Button)), brush(cref(p.ButtonDn))
	gBrSurface = brush(cref(p.Surface))
	for _, b := range old {
		if b != 0 {
			procDeleteObject.Call(b)
		}
	}
	for c, b := range gBrCache {
		procDeleteObject.Call(b)
		delete(gBrCache, c)
	}
	darkTitleBar(gSetHwnd, !p.Light)
	if procSetWindowTheme.Find() == nil { // dark or light scroll bar for the activity list
		theme := "DarkMode_Explorer"
		if p.Light {
			theme = "Explorer"
		}
		t, _ := syscall.UTF16PtrFromString(theme)
		for _, id := range []int{idLog, idTuneRun, idTuneReport} {
			procSetWindowTheme.Call(gSetCtl[id], uintptr(unsafe.Pointer(t)), 0)
		}
	}
	reloadLog() // (the activity list's text has its colours in it)
	procRedrawWindow.Call(gSetHwnd, 0, 0, rdwInvalidate|rdwErase|rdwAllChildren|rdwFrame)
}

// ---- drawing ----

func drawText(hdc uintptr, s string, r rect, col uint32, font uintptr, flags uintptr) {
	u, _ := syscall.UTF16FromString(s)
	procSelectObject.Call(hdc, font)
	procSetBkMode.Call(hdc, 1) // transparent
	procSetTextColor.Call(hdc, uintptr(col))
	procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&u[0])), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags|dtNoPrefix)
}

// textWidth is how wide s is in font, in pixels.
func textWidth(hdc, font uintptr, s string) int32 {
	u, _ := syscall.UTF16FromString(s)
	procSelectObject.Call(hdc, font)
	r := rect{}
	procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&u[0])), ^uintptr(0), uintptr(unsafe.Pointer(&r)), dtCalcRect|dtSingleLine|dtNoPrefix)
	return r.right - r.left
}

func fillRect(hdc uintptr, r rect, br uintptr) {
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(&r)), br)
}
func frameRect(hdc uintptr, r rect, br uintptr) {
	procFrameRect.Call(hdc, uintptr(unsafe.Pointer(&r)), br)
}

// paintWindow paints the window's own part, off screen, then copies it in
// one go: the background, the cards (each a rounded panel a step lighter,
// with a hairline edge and its title at the top) and the rounded boxes
// around the text boxes. The controls draw themselves on top.
func paintWindow(hdc uintptr) {
	var cr rect
	procGetClientRect.Call(gSetHwnd, uintptr(unsafe.Pointer(&cr)))
	w, h := cr.right, cr.bottom
	if gPaintDC == 0 {
		gPaintDC, _, _ = procCreateCompatibleDC.Call(hdc)
	}
	if gPaintDC != 0 && (gPaintBmp == 0 || w != gPaintW || h != gPaintH) {
		if bmp, _, _ := procCreateCompatibleBitmap.Call(hdc, uintptr(max(w, 1)), uintptr(max(h, 1))); bmp != 0 {
			procSelectObject.Call(gPaintDC, bmp)
			if gPaintBmp != 0 {
				procDeleteObject.Call(gPaintBmp)
			}
			gPaintBmp, gPaintW, gPaintH = bmp, w, h
		}
	}
	mdc := gPaintDC
	if mdc == 0 || gPaintBmp == 0 {
		mdc = hdc
	}
	fillRect(mdc, cr, gBrBg)
	for _, s := range gSetLayout {
		if s.page != pageAll && s.page != gPage {
			continue
		}
		x, y, cw, ch := ctlRect(s)
		r := rect{int32(x), int32(y), int32(x + cw), int32(y + ch)}
		switch {
		case s.kind == kGroup:
			roundRect(mdc, r, sc(12), gPal.Surface, gPal.Frame)
			t := rect{r.left + int32(sc(16)), r.top + int32(sc(12)), r.right - int32(sc(16)), r.top + int32(sc(36))}
			drawText(mdc, s.text, t, cref(gPal.Text), gSetTitle, dtSingleLine|dtVCenter)
		case hasBox(s.kind):
			hw := gSetCtl[s.id]
			on, _, _ := procIsWindowEnabled.Call(hw)
			focus, _, _ := procGetFocus.Call()
			fill, line := gPal.Box, gPal.Frame
			switch {
			case s.kind == kLog:
				fill = gPal.Well
			case on == 0:
				fill = gPal.BoxOff
			case focus == hw && s.kind == kEdit:
				line = gPal.Accent
			}
			roundRect(mdc, r, sc(8), fill, line)
		}
	}
	if mdc != hdc {
		procBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), mdc, 0, 0, srcCopy)
	}
}

// surfaceOf is the colour under a control: its card's, or the window's.
func surfaceOf(s ctlSpec) uint32 {
	x, y, w, h := ctlRect(s)
	for _, g := range gSetLayout {
		if g.kind != kGroup || (g.page != s.page && g.page != pageAll) {
			continue
		}
		gx, gy, gw, gh := ctlRect(g)
		if x >= gx && y >= gy && x+w <= gx+gw && y+h <= gy+gh {
			return gPal.Surface
		}
	}
	return gPal.Bg
}

// brushOf is a brush of colour c (0xRRGGBB), kept until the colours change.
func brushOf(c uint32) uintptr {
	if b, ok := gBrCache[c]; ok {
		return b
	}
	b := brush(cref(c))
	gBrCache[c] = b
	return b
}

// hoverProc is the owner-drawn buttons' window procedure in front of their
// own: it notes which one the mouse is over (drawn a step lighter), and
// keeps Windows from painting their background first (no flicker).
func hoverProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case wmMouseMove:
		if gHover != hwnd {
			if old := gHover; old != 0 {
				procInvalidateRect.Call(old, 0, 0)
			}
			gHover = hwnd
			procInvalidateRect.Call(hwnd, 0, 0)
			tme := trackMouse{size: uint32(unsafe.Sizeof(trackMouse{})), flags: tmeLeave, hwnd: hwnd}
			procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
		}
	case wmMouseLeave:
		if gHover == hwnd {
			gHover = 0
			procInvalidateRect.Call(hwnd, 0, 0)
		}
	case wmEraseBkgnd:
		return 1
	}
	r, _, _ := procCallWindowProcW.Call(gOldProc[hwnd], hwnd, msg, wp, lp)
	return r
}

func specOf(id int) ctlSpec {
	for _, s := range gSetLayout {
		if s.id == id {
			return s
		}
	}
	return ctlSpec{}
}

// drawButton paints the owner-drawn buttons, checkboxes and colour swatches
// (spec is the control's, in the main window), off screen first. Every
// shape is rounded and smooth (gdip_windows.go); the button under the mouse
// is a step lighter, a pressed one a step more.
func drawButton(d *drawItem, spec ctlSpec) {
	buffered(d.hdc, d.rc, func(hdc uintptr, r rect) { paintButton(d, spec, hdc, r) })
}

func paintButton(d *drawItem, spec ctlSpec, hdc uintptr, r rect) {
	id := int(d.ctlID)
	off := d.itemState&odsDisabled != 0
	focus := d.itemState&odsFocus != 0 && d.itemState&odsNoFocusRect == 0 // (the ring only after a key: not after a click)
	down := d.itemState&odsSelected != 0
	hover := d.hwndItem == gHover && !off
	textCol := gPal.Text
	if off {
		textCol = gPal.TextOff
	}
	under := surfaceOf(spec)
	fillRect(hdc, r, brushOf(under))
	ring := func(box rect, rad int) { // the keyboard focus: an accent edge
		roundRect(hdc, rect{box.left - 2, box.top - 2, box.right + 2, box.bottom + 2}, rad+2, noColor, gPal.Accent)
	}
	fill := func(base uint32) uint32 { // a button's colour under the mouse / pressed
		switch {
		case down:
			return gPal.ButtonDn
		case hover:
			return gPal.Hover
		}
		return base
	}
	rad := sc(8)
	switch spec.kind {
	case kDrop: // a button: "Monitor: main" and a small chevron
		roundRect(hdc, r, rad, fill(gPal.Button), noColor)
		pad, aw := int32(sc(10)), int32(sc(8))
		drawText(hdc, spec.text+": "+monitorShort(gScreen.Setting), rect{r.left + pad, r.top, r.right - pad - aw - int32(sc(6)), r.bottom},
			cref(textCol), gSetFont, dtSingleLine|dtVCenter|dtLeft|dtEndEllipsis)
		cx, cy := float32(r.right-pad-aw/2), float32(r.top+r.bottom)/2
		u := float32(aw) / 2
		polyline(hdc, [][2]float32{{cx - u, cy - u/2}, {cx, cy + u/2}, {cx + u, cy - u/2}}, float32(sc(3))/2, gPal.TextOff)
		if focus {
			ring(rect{r.left + 2, r.top + 2, r.right - 2, r.bottom - 2}, rad-2)
		}
		return
	case kRadio, kCheck:
		bs := int32(sc(16))
		box := rect{r.left + 2, (r.top + r.bottom - bs) / 2, r.left + 2 + bs, (r.top+r.bottom-bs)/2 + bs}
		on := gChecked[id]
		edge := gPal.Border
		if hover {
			edge = gPal.TextOff
		}
		mark := gPal.Accent
		if off {
			mark = gPal.Border // ticked but turned off: grey
		}
		if spec.kind == kRadio {
			if on {
				circle(hdc, box, mark, noColor)
				in := bs * 5 / 16
				circle(hdc, rect{box.left + in, box.top + in, box.right - in, box.bottom - in}, gPal.AccentInk, noColor)
			} else {
				circle(hdc, box, gPal.Box, edge)
			}
			if focus {
				roundRect(hdc, rect{box.left - 2, box.top - 2, box.right + 2, box.bottom + 2}, int(bs), noColor, gPal.Accent)
			}
		} else {
			brad := sc(4)
			if on {
				roundRect(hdc, box, brad, mark, noColor)
				x, y, u := float32(box.left), float32(box.top), float32(bs)/16
				polyline(hdc, [][2]float32{{x + 4*u, y + 8.5*u}, {x + 7*u, y + 11.5*u}, {x + 12*u, y + 5*u}}, 1.75*u, gPal.AccentInk)
			} else {
				roundRect(hdc, box, brad, gPal.Box, edge)
			}
			if focus {
				ring(box, brad)
			}
		}
		tr := rect{box.right + int32(sc(8)), r.top, r.right, r.bottom}
		drawText(hdc, spec.text, tr, cref(textCol), gSetFont, dtSingleLine|dtVCenter|dtLeft|dtEndEllipsis)
		return
	case kSwatch:
		c, row := gPickText, id >= idRowCol && id < idRowCol+numStatsRows
		switch {
		case id == idBackCol:
			c = gPickBack
		case row:
			c = gRowCol[id-idRowCol]
			if off {
				c = mixRGB(under, c, 90) // its row isn't shown: faded
			}
		}
		srad := sc(6)
		if row {
			srad = sc(3)
		}
		edge := gPal.Border
		if hover {
			edge = gPal.Text
		}
		roundRect(hdc, r, srad, c, edge)
		if focus {
			ring(r, srad)
		}
		if row {
			return // (just the colour: a small square)
		}
		label := uint32(colWhite) // the code on the swatch, in black or white, whichever reads
		if luminance(c) > 0.4 {
			label = 0
		}
		drawText(hdc, FormatColor(c), r, label, gSetFont, dtSingleLine|dtVCenter|dtCenter)
		return
	case kTab: // a page button: the chosen one is a card-coloured step with an accent mark
		chosen := gChecked[id]
		col := gPal.TextOff
		switch {
		case chosen:
			roundRect(hdc, r, rad, gPal.Surface, gPal.Frame)
			mh := int32(sc(16))
			my := (r.top + r.bottom - mh) / 2
			roundRect(hdc, rect{r.left + int32(sc(6)), my, r.left + int32(sc(9)), my + mh}, sc(2), gPal.Accent, noColor)
			col = gPal.Text
		case hover || down:
			roundRect(hdc, r, rad, gPal.Surface, noColor)
			col = gPal.Text
		}
		drawText(hdc, spec.text, rect{r.left + int32(sc(16)), r.top, r.right, r.bottom}, cref(col), gSetFont, dtSingleLine|dtVCenter|dtLeft)
		if focus && !chosen {
			ring(rect{r.left + 2, r.top + 2, r.right - 2, r.bottom - 2}, rad-2)
		}
		return
	}
	// push button. The one main action of a page (Save, Start tuning) is
	// filled in the text colour with the background's colour on it.
	bg, ink := fill(gPal.Button), textCol
	if spec.kind == kDefButton && !off {
		bg, ink = gPal.Text, gPal.Bg
		switch {
		case down:
			bg = mixRGB(gPal.Text, gPal.Bg, 60)
		case hover:
			bg = mixRGB(gPal.Text, gPal.Bg, 28)
		}
	}
	roundRect(hdc, r, rad, bg, noColor)
	if focus {
		ring(rect{r.left + 2, r.top + 2, r.right - 2, r.bottom - 2}, rad-2)
	}
	drawText(hdc, spec.text, r, cref(ink), gSetFont, dtSingleLine|dtVCenter|dtCenter)
}

// drawStrip paints the live readout, the window's one bright spot: a dot
// that is lit while armed, then the figures in a large type with a small
// muted name over each - detections so far and, while armed, the fps (and
// the screen's, if it showed more frames than were checked) and the
// processing time. Drawn off screen, then copied in one go, so the updates
// four times a second don't flicker.
func drawStrip(d *drawItem) {
	w, h := d.rc.right-d.rc.left, d.rc.bottom-d.rc.top
	mdc := stripBuffer(d.hdc, w, h)
	if mdc == 0 {
		return
	}

	gSet.mu.Lock()
	v := gSet.stats
	gSet.mu.Unlock()
	all := rect{0, 0, w, h}
	fillRect(mdc, all, brushOf(gPal.Surface))
	roundRect(mdc, all, sc(10), gPal.Box, noColor)
	pad := int32(sc(16))

	// the state: a dot and a word
	dot, state, stateCol := gPal.Border, "Idle", gPal.TextOff
	if v.Armed {
		dot, state, stateCol = gPal.Good, "Armed", gPal.Text
	}
	if v.Testing { // (stays armed after a detection)
		state, stateCol = state+", testing mode", gPal.Warn
	}
	ds := int32(sc(8))
	circle(mdc, rect{pad, (h - ds) / 2, pad + ds, (h-ds)/2 + ds}, dot, noColor)
	drawText(mdc, state, rect{pad + ds + int32(sc(8)), 0, w, h}, cref(stateCol), gSetFont, dtSingleLine|dtVCenter|dtLeft)

	// the figures, from the right: name over number
	top, mid := int32(sc(8)), int32(sc(24))
	right := w - pad
	figure := func(name, val, unit string, col uint32) {
		vw := textWidth(mdc, gSetBig, val)
		uw := int32(0)
		if unit != "" {
			uw = textWidth(mdc, gSetFont, unit) + int32(sc(4))
		}
		cw := max(vw+uw, textWidth(mdc, gSetFont, name))
		x := right - cw
		drawText(mdc, name, rect{x, top, right, mid}, cref(gPal.TextOff), gSetFont, dtSingleLine|dtVCenter|dtLeft)
		drawText(mdc, val, rect{x, mid - int32(sc(2)), x + vw, h - int32(sc(4))}, cref(col), gSetBig, dtSingleLine|dtVCenter|dtLeft)
		if unit != "" {
			drawText(mdc, unit, rect{x + vw + int32(sc(4)), mid, right, h - int32(sc(6))}, cref(gPal.TextOff), gSetFont, dtSingleLine|dtVCenter|dtLeft)
		}
		right = x - int32(sc(28))
	}
	dash := "\u2013" // (not armed, or not measured yet)
	ms, fps, fpsUnit := dash, dash, ""
	if v.Running && v.Measured {
		ms = strconv.FormatFloat(float64(v.ProcUs)/1000, 'f', 1, 64)
		fps = itoa(v.FPS)
		if v.ScreenFPS > v.FPS+max(2, v.ScreenFPS/20) {
			fpsUnit = "of " + itoa(v.ScreenFPS)
		}
	}
	unit := func(u, val string) string {
		if val == dash {
			return ""
		}
		return u
	}
	figure("Processing", ms, unit("ms", ms), gPal.Text)
	figure("Frame rate", fps, fpsUnit, gPal.Text)
	figure("Detections", itoa(v.Spawns), "", gPal.Accent)

	procBitBlt.Call(d.hdc, uintptr(d.rc.left), uintptr(d.rc.top), uintptr(w), uintptr(h), mdc, 0, 0, srcCopy)
}

// stripBuffer is the off-screen picture the status line is drawn in, kept
// from one update to the next (made again only when the line changes size).
func stripBuffer(hdc uintptr, w, h int32) uintptr {
	if gStripDC == 0 {
		gStripDC, _, _ = procCreateCompatibleDC.Call(hdc)
		if gStripDC == 0 {
			return 0
		}
		procSetBkMode.Call(gStripDC, 1)
	}
	if gStripBmp == 0 || w != gStripW || h != gStripH {
		bmp, _, _ := procCreateCompatibleBitmap.Call(hdc, uintptr(max(w, 1)), uintptr(max(h, 1)))
		if bmp == 0 {
			return 0
		}
		procSelectObject.Call(gStripDC, bmp) // (the old one is no longer in use then)
		if gStripBmp != 0 {
			procDeleteObject.Call(gStripBmp)
		}
		gStripBmp, gStripW, gStripH = bmp, w, h
	}
	return gStripDC
}

func itoa(n int) string { return strconv.Itoa(n) }

// ---- activity list ----
//
// A read-only rich edit control: the text can be selected with the mouse
// and copied like any text (Ctrl+C, Ctrl+A, or the right-click menu). Each
// line is a paragraph: the time (dim), a tab, then the text in its colour
// (detections in bold); a line that wraps stays to the right of the time.
// It shows the newest logShow lines and follows new ones unless it has
// been scrolled up.

const (
	logPadX = 6 // left and right of the text
	logPadY = 2 // above and below each line

	wmUser            = 0x0400
	wmNotify          = 0x004E
	wmCopy            = 0x0301
	wmVScroll         = 0x0115
	wmRButtonUp       = 0x0205
	sbBottom          = 7
	sbVert            = 1
	sifAll            = 0x17
	emGetSel          = 0x00B0
	emSetSel          = 0x00B1
	emReplaceSel      = 0x00C2
	emSetLimitText    = 0x00C5
	emSetReadOnly     = 0x00CF
	emSetMargins      = 0x00D3
	ecMargins         = 0x3 // left and right
	emExLimitText     = wmUser + 53
	emSetBkgndColor   = wmUser + 67
	emSetCharFormat   = wmUser + 68
	emSetEventMask    = wmUser + 69
	emSetParaFormat   = wmUser + 71
	emSetTargetDevice = wmUser + 72
	emSetUndoLimit    = wmUser + 82
	emGetScrollPos    = wmUser + 221
	emSetScrollPos    = wmUser + 222
	scfSelection      = 0x1
	scfAll            = 0x4
	cfmBold           = 0x1
	cfmCharset        = 0x08000000
	cfmFace           = 0x20000000
	cfmColor          = 0x40000000
	cfmSize           = 0x80000000
	cfeBold           = 0x1
	pfmStartIndent    = 0x1
	pfmOffset         = 0x4
	pfmTabStops       = 0x10
	pfmSpaceBefore    = 0x40
	pfmSpaceAfter     = 0x80
	enmMouseEvents    = 0x00020000
	enMsgFilter       = 0x0700
	logCopy           = 1 // right-click menu items
	logSelectAll      = 2
)

type charFormat struct { // CHARFORMATW
	size, mask, effects uint32
	height, offset      int32
	color               uint32
	charSet, pitch      uint8
	face                [32]uint16
}

type paraFormat struct { // PARAFORMAT2
	size, mask                         uint32
	numbering, effects                 uint16
	startIndent, rightIndent, offset   int32
	alignment                          uint16
	tabCount                           int16
	tabs                               [32]int32
	spaceBefore, spaceAfter, lineSpace int32
	style                              int16
	lineRule, outline                  uint8
	shadeWeight, shadeStyle, numStart  uint16
	numStyle, numTab, borderSpace      uint16
	borderWidth, borders               uint16
}

type msgFilter struct { // MSGFILTER (an NMHDR, then the message)
	hwndFrom, idFrom uintptr
	code, _          uint32
	msg              uint32
	wParam, lParam   uintptr
}

type scrollInfo struct { // SCROLLINFO
	size, mask    uint32
	min, max      int32
	page          uint32
	pos, trackPos int32
}

func logColor(k logKind) uint32 {
	switch k {
	case logDim:
		return cref(gPal.TextOff)
	case logGood:
		return cref(gPal.Good)
	case logEvent:
		return cref(gPal.Event)
	case logWarn:
		return cref(gPal.Warn)
	case logBad:
		return cref(gPal.Bad)
	}
	return cref(gPal.Text)
}

func logSend(msg, wp, lp uintptr) uintptr {
	r, _, _ := procSendMessageW.Call(gSetCtl[idLog], msg, wp, lp)
	return r
}

// twips: rich edit sizes are in 1/1440 inch.
func twips(px int) int32 { return int32(px * 1440 / gSetDPI) }

// logAtBottom reports the list is scrolled to its end (or can't scroll).
func logAtBottom() bool {
	si := scrollInfo{mask: sifAll}
	si.size = uint32(unsafe.Sizeof(si))
	if r, _, _ := procGetScrollInfo.Call(gSetCtl[idLog], sbVert, uintptr(unsafe.Pointer(&si))); r == 0 {
		return true
	}
	return si.max <= 0 || si.pos+int32(si.page) >= si.max-int32(sc(2))
}

// winLog is the activity list control, for logView.
type winLog struct{}

func (winLog) SetSel(a, b int) { logSend(emSetSel, uintptr(a), uintptr(b)) } // (-1: the end)

func (winLog) Replace(s string, col uint32, bold bool) {
	if gLogRich {
		cf := charFormat{mask: cfmColor | cfmBold | cfmFace | cfmSize | cfmCharset, color: col, charSet: 1,
			height: int32(settingsFontPt * 20)} // (points x 20 = twips)
		if bold {
			cf.effects = cfeBold
		}
		copy(cf.face[:], utf16.Encode([]rune("Segoe UI")))
		cf.size = uint32(unsafe.Sizeof(cf))
		logSend(emSetCharFormat, scfSelection, uintptr(unsafe.Pointer(&cf)))
	}
	u := append(utf16.Encode([]rune(s)), 0)
	logSend(emReplaceSel, 0, uintptr(unsafe.Pointer(&u[0])))
}

// editLog makes a change to the list's text (change returns how many
// characters it took off the start) without disturbing what's selected,
// and keeps it where it was scrolled to, or at the end if it was there.
func editLog(change func() (cut int)) {
	ed := gSetCtl[idLog]
	follow := logAtBottom()
	var selA, selB uint32
	logSend(emGetSel, uintptr(unsafe.Pointer(&selA)), uintptr(unsafe.Pointer(&selB)))
	var pos [2]int32
	if gLogRich {
		logSend(emGetScrollPos, 0, uintptr(unsafe.Pointer(&pos)))
	}
	procSendMessageW.Call(ed, wmSetRedraw, 0, 0)
	logSend(emSetReadOnly, 0, 0)
	cut := change()
	logSend(emSetReadOnly, 1, 0)
	a, b := max(int(selA)-cut, 0), max(int(selB)-cut, 0)
	logSend(emSetSel, uintptr(min(a, gLogView.chars)), uintptr(min(b, gLogView.chars)))
	if follow {
		logSend(wmVScroll, sbBottom, 0)
	} else if gLogRich {
		logSend(emSetScrollPos, 0, uintptr(unsafe.Pointer(&pos)))
	}
	procSendMessageW.Call(ed, wmSetRedraw, 1, 0)
	procRedrawWindow.Call(ed, 0, 0, rdwInvalidate|rdwErase|rdwFrame) // (the scroll bar too)
}

// drainLog adds the lines logged since last time to the list (and the
// console), keeping the newest logShow. While text is being selected with
// the mouse they wait, and come in when the button is let go.
func drainLog() {
	gSet.logQ.Store(false)
	if c, _, _ := procGetCapture.Call(); c != 0 && c == gSetCtl[idLog] {
		gLogWait = true
		return
	}
	gLogWait = false
	lines, n := gLog.since(gLogN, gLogBuf[:0])
	gLogN, gLogBuf = n, lines[:0]
	if len(lines) == 0 {
		return
	}
	consoleWrite(lines)
	editLog(func() int { return gLogView.add(winLog{}, lines, logShow, logColor, cref(gPal.TextOff)) })
}

// reloadLog sets the list up (colours, margins, the time column) and puts
// every line in again: at the start, and after the colours or DPI changed.
func reloadLog() {
	ed := gSetCtl[idLog]
	if ed == 0 || gSetFont == 0 {
		return
	}
	if gLogRich {
		logSend(emExLimitText, 0, 1<<24)
		logSend(emSetUndoLimit, 0, 0)
		logSend(emSetEventMask, 0, enmMouseEvents)
		logSend(emSetTargetDevice, 0, 0) // wrap at the control's width
		logSend(emSetBkgndColor, 0, uintptr(cref(gPal.Well)))
	} else {
		logSend(emSetLimitText, 1<<24, 0)
	}
	logSend(emSetMargins, ecMargins, uintptr(sc(logPadX))|uintptr(sc(logPadX))<<16)
	gLogView.sep = "\r\n" // (a plain edit control)
	if gLogRich {
		gLogView.sep = "\r" // (a rich edit: one character)
	}
	editLog(func() int {
		cut := gLogView.reset(winLog{}, logColor, cref(gPal.TextOff))
		if gLogRich { // every paragraph: the text after the time, wrapped lines too
			logSend(emSetSel, 0, ^uintptr(0))
			pf := paraFormat{mask: pfmStartIndent | pfmOffset | pfmTabStops | pfmSpaceBefore | pfmSpaceAfter,
				offset: twips(int(gTimeW)), tabCount: 1, spaceBefore: twips(sc(logPadY)), spaceAfter: twips(sc(logPadY))}
			pf.tabs[0] = twips(int(gTimeW))
			pf.size = uint32(unsafe.Sizeof(pf))
			logSend(emSetParaFormat, 0, uintptr(unsafe.Pointer(&pf)))
		}
		return cut
	})
	logSend(wmVScroll, sbBottom, 0)
}

// logMenu is the activity list's right-click menu: Copy, Select all.
func logMenu() {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)
	var a, b uint32
	logSend(emGetSel, uintptr(unsafe.Pointer(&a)), uintptr(unsafe.Pointer(&b)))
	copyFlags := uintptr(mfString)
	if a == b {
		copyFlags |= mfGrayed // nothing selected
	}
	for _, it := range []struct {
		id    uintptr
		flags uintptr
		text  string
	}{{logCopy, copyFlags, "Copy\tCtrl+C"}, {logSelectAll, mfString, "Select all\tCtrl+A"}} {
		t, _ := syscall.UTF16PtrFromString(it.text)
		procAppendMenuW.Call(menu, it.flags, it.id, uintptr(unsafe.Pointer(t)))
	}
	var pt [2]int32
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt[0])))
	cmd, _, _ := procTrackPopupMenuEx.Call(menu, tpmLeftAlign|tpmTopAlign|tpmNoNotify|tpmReturnCmd,
		uintptr(pt[0]), uintptr(pt[1]), gSetHwnd, 0)
	switch cmd {
	case logCopy:
		logSend(wmCopy, 0, 0)
	case logSelectAll:
		procSetFocus.Call(gSetCtl[idLog])
		logSend(emSetSel, 0, ^uintptr(0))
	}
}

// openFolder shows the detector's folder (snapshots, clips, detections.csv) in Explorer.
func openFolder() bool {
	verb, _ := syscall.UTF16PtrFromString("open")
	dir, _ := syscall.UTF16PtrFromString(gSetDir)
	r, _, _ := procShellExecuteW.Call(gSetHwnd, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(dir)), 0, 0, swShowNormal)
	return r > 32
}

// firstCustColors starts the colour picker's custom colours with the stats
// box rows' own, so they're easy to go back to.
func firstCustColors() (c [16]uint32) {
	for i, rgb := range defaultRowColors {
		c[i] = cref(rgb)
	}
	for i := len(defaultRowColors); i < len(c); i++ {
		c[i] = cref(0xFFFFFF)
	}
	return c
}

// pickColor opens Windows' colour picker on c (0xRRGGBB).
func pickColor(c uint32) (uint32, bool) {
	cc := chooseColor{owner: gSetHwnd, rgbResult: cref(c), custColors: &gCustColors, flags: ccRGBInit | ccFullOpen | ccAnyColor}
	cc.size = uint32(unsafe.Sizeof(cc))
	if r, _, _ := procChooseColorW.Call(uintptr(unsafe.Pointer(&cc))); r == 0 {
		return c, false
	}
	return cref(cc.rgbResult), true
}

// previewColors shows the swatches' colours in the window, if they can be read.
func previewColors() bool {
	if ColorProblem(gPickText, gPickBack) != "" {
		return false
	}
	if p := makePalette(gPickText, gPickBack); p != gPal {
		applyPalette(p)
	}
	return true
}

// ---- key boxes: click, then press a key ----

// keyFromMsg turns a WM_(SYS)KEYDOWN into the key it means (left/right
// Shift, Ctrl and Alt told apart); 0 for keys that can't be used.
func keyFromMsg(wp, lp uintptr) int {
	vk := int(wp)
	ext := lp>>24&1 != 0
	switch vk {
	case vkShift:
		if (lp>>16)&0xff == 0x36 {
			vk = 0xA1
		} else {
			vk = 0xA0
		}
	case vkControl:
		vk = 0xA2
		if ext {
			vk = 0xA3
		}
	case vkMenu:
		vk = 0xA4
		if ext {
			vk = 0xA5
		}
	}
	if keyNames[vk] == "" {
		return 0
	}
	return vk
}

func keyBoxProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case wmGetDlgCode:
		// Tab moves on and Enter saves as usual; every other key is for the box.
		if lp != 0 {
			m := (*winMsg)(lparamPtr(lp))
			if m.message == wmKeyDown && (m.wParam == vkTab || m.wParam == vkReturn) {
				return 0
			}
		}
		return dlgcWantAllKeys
	case wmKeyDown, wmSysKeyDown:
		if wp == vkEscape { // cancel: back to the saved key
			gKeyVK[hwnd] = savedKey(hwnd)
			parent, _, _ := procGetParent.Call(hwnd)
			procSetFocus.Call(parent)
			procInvalidateRect.Call(hwnd, 0, 0)
			return 0
		}
		if vk := keyFromMsg(wp, lp); vk != 0 {
			gKeyVK[hwnd] = vk
			gKeyPicked[hwnd] = true
			procInvalidateRect.Call(hwnd, 0, 0)
			applyKey(hwnd, vk)
		}
		return 0
	case wmChar, wmSysChar, wmSysKeyUp: // no beeps, and Alt doesn't open the window menu
		return 0
	case wmLButtonDown:
		procSetFocus.Call(hwnd)
		return 0
	case wmMouseMove, wmMouseLeave: // (its edge a step brighter under the mouse)
		if msg == wmMouseMove && gHover != hwnd {
			if old := gHover; old != 0 {
				procInvalidateRect.Call(old, 0, 0)
			}
			gHover = hwnd
			tme := trackMouse{size: uint32(unsafe.Sizeof(trackMouse{})), flags: tmeLeave, hwnd: hwnd}
			procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			procInvalidateRect.Call(hwnd, 0, 0)
		} else if msg == wmMouseLeave && gHover == hwnd {
			gHover = 0
			procInvalidateRect.Call(hwnd, 0, 0)
		}
		return 0
	case wmSetFocus, wmKillFocus, wmEnable:
		if msg == wmSetFocus {
			gKeyPicked[hwnd] = false // "press a key" until one is pressed
		} else if msg == wmKillFocus && gKeyPicked[hwnd] && gKeyVK[hwnd] != savedKey(hwnd) {
			gKeyVK[hwnd] = savedKey(hwnd) // a key that wasn't saved (it clashed): back to the saved one
		}
		procInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		var cr rect
		procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr)))
		buffered(hdc, cr, func(hdc uintptr, r rect) {
			on, _, _ := procIsWindowEnabled.Call(hwnd)
			focus, _, _ := procGetFocus.Call()
			bg, edge, col := gPal.Box, gPal.Frame, gPal.Text
			switch {
			case on == 0:
				bg, col = gPal.BoxOff, gPal.TextOff
			case focus == hwnd:
				edge = gPal.Accent
			case gHover == hwnd:
				edge = gPal.Border
			}
			fillRect(hdc, r, brushOf(surfaceOf(gCtlSpec[hwnd])))
			roundRect(hdc, r, sc(8), bg, edge)
			name := KeyName(gKeyVK[hwnd])
			if focus == hwnd && !gKeyPicked[hwnd] {
				name, col = "Press a key", gPal.TextOff // then the key pressed (Esc = keep the old one)
			}
			tr := rect{r.left + int32(sc(10)), r.top, r.right - int32(sc(6)), r.bottom}
			drawText(hdc, name, tr, cref(col), gSetFont, dtSingleLine|dtVCenter|dtLeft|dtEndEllipsis)
		})
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
}

// ---- reading and filling the controls ----

func setCheck(id int, on bool) {
	gChecked[id] = on
	procInvalidateRect.Call(gSetCtl[id], 0, 0)
}

func isChecked(id int) bool { return gChecked[id] }

func setKey(id, vk int) {
	gKeyVK[gSetCtl[id]] = vk
	procInvalidateRect.Call(gSetCtl[id], 0, 0)
}

func getKey(id int) int { return gKeyVK[gSetCtl[id]] }

func setText(id int, s string) {
	u, _ := syscall.UTF16PtrFromString(s)
	procSetWindowTextW.Call(gSetCtl[id], uintptr(unsafe.Pointer(u)))
}

func getText(id int) string {
	var b [64]uint16
	n, _, _ := procGetWindowTextW.Call(gSetCtl[id], uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	return syscall.UTF16ToString(b[:n])
}

func enable(id int, on bool) {
	v := uintptr(0)
	if on {
		v = 1
	}
	procEnableWindow.Call(gSetCtl[id], v)
	if s := specOf(id); hasBox(s.kind) { // (its box is painted by the window)
		x, y, w, h := ctlRect(s)
		r := rect{int32(x), int32(y), int32(x + w), int32(y + h)}
		procInvalidateRect.Call(gSetHwnd, uintptr(unsafe.Pointer(&r)), 0)
	}
}

func setStatus(s string, ok bool) {
	gSetOK = ok
	setText(idStatus, s)
}

// fillUI shows settings in the controls.
func fillUI(keys Hotkeys, press PressSettings, opts Options) {
	def := DefaultHotkeys()
	for i, h := range hotkeyInfo {
		vk := *h.get(&keys)
		shown := vk
		if shown == 0 {
			shown = *h.get(&def) // greyed out, ready if it's turned back on
		}
		setKey(idHKKey+i, shown)
		setCheck(idHKCheck+i, vk != 0)
		enable(idHKKey+i, vk != 0)
	}
	setCheck(idPressOn, press.Enabled)
	pk := press.Key
	if pk == 0 {
		pk = DefaultPress().Key
	}
	setKey(idPressKey, pk)
	setText(idDelay, FormatSeconds(press.Delay))
	setText(idHold, FormatSeconds(press.Hold))
	enablePress(press.Enabled)
	setCheck(idSnaps, opts.SaveSnapshots)
	setCheck(idClips, opts.SaveClips)
	setCheck(idConsole, opts.Console)
	setCheck(idStatsBox, opts.StatsBox)
	setCheck(idStream, opts.OnStream)
	setCheck(idAreaStrm, opts.AreaOnStream)
	setCheck(idNvidia, opts.NvidiaClip)
	setCheck(idSwatch, opts.Swatch)
	showRes()
	for i := range statsRowNames {
		setCheck(idRow+i, opts.StatsRows&(1<<i) != 0)
	}
	gRowCol = opts.RowColors
	for i := range statsRowNames {
		procInvalidateRect.Call(gSetCtl[idRowCol+i], 0, 0)
	}
	enableStatsRows(opts.StatsBox)
	setCheck(idPosRight, opts.OverlayPos == posTopRight)
	setCheck(idPosPick, opts.OverlayPos == posCustom)
	setCheck(idPosCtr, !isChecked(idPosRight) && !isChecked(idPosPick))
	gPosX, gPosY = opts.OverlayX, opts.OverlayY
	gPickText, gPickBack = opts.TextColor, opts.BackColor
	procInvalidateRect.Call(gSetCtl[idTextCol], 0, 0)
	procInvalidateRect.Call(gSetCtl[idBackCol], 0, 0)
	previewColors()
}

// enableStatsRows greys the row boxes out while the stats box is off, and
// the colours of rows that aren't shown.
func enableStatsRows(on bool) {
	for i := range statsRowNames {
		enable(idRow+i, on)
		enable(idRowCol+i, on && isChecked(idRow+i))
	}
}

func enablePress(on bool) {
	enable(idPressKey, on)
	enable(idDelay, on)
	enable(idHold, on)
}

// readUI reads the controls; problem is "" if they make sense.
func readUI() (keys Hotkeys, press PressSettings, opts Options, problem string) {
	opts = Options{SaveSnapshots: isChecked(idSnaps), SaveClips: isChecked(idClips), StatsBox: isChecked(idStatsBox),
		OverlayPos: posTopCenter, OverlayX: gPosX, OverlayY: gPosY, RowColors: gRowCol,
		Console: isChecked(idConsole), TextColor: gPickText, BackColor: gPickBack, OnStream: isChecked(idStream),
		AreaOnStream: isChecked(idAreaStrm), Swatch: isChecked(idSwatch), NvidiaClip: isChecked(idNvidia),
		Tuned: gOptsNow.Tuned} // (set on the Tuning tab)
	if isChecked(idPosRight) {
		opts.OverlayPos = posTopRight
	} else if isChecked(idPosPick) {
		opts.OverlayPos = posCustom
	}
	for i := range statsRowNames {
		if isChecked(idRow + i) {
			opts.StatsRows |= 1 << i
		}
	}
	for i, h := range hotkeyInfo {
		if !isChecked(idHKCheck + i) {
			continue
		}
		vk := getKey(idHKKey + i)
		if vk == 0 {
			return keys, press, opts, h.label + ": click its box and press a key, or untick On."
		}
		*h.get(&keys) = vk
	}
	press.Enabled = isChecked(idPressOn)
	press.Key = getKey(idPressKey)
	var err error
	if press.Delay, err = ParseSeconds(getText(idDelay)); err != nil {
		return keys, press, opts, "Delay: type a number of seconds, like 15.7"
	}
	if press.Hold, err = ParseSeconds(getText(idHold)); err != nil {
		return keys, press, opts, "Hold for: type a number of seconds, like 2"
	}
	if problem = Validate(keys, press); problem == "" {
		problem = opts.Problem()
	}
	return keys, press, opts, problem
}

func save() {
	keys, press, opts, problem := readUI()
	if problem != "" {
		setStatus(problem, false)
		return
	}
	err := applySettings(keys, press, opts)
	previewColors()
	note := ""
	if opts.Console && !consoleOpen() {
		if err := showConsole(gLogView.lines, false); err != nil {
			note = " (" + err.Error() + ")"
		}
	} else if !opts.Console && consoleOpen() {
		hideConsole()
	}
	setText(idDelay, FormatSeconds(press.Delay))
	setText(idHold, FormatSeconds(press.Hold))
	if err != nil {
		setStatus("Applied, but could not write detector.ini: "+err.Error()+note, false)
		return
	}
	setStatus("Saved and applied at "+time.Now().Format("15:04:05")+"."+note, note == "")
}

// applySettings puts settings to use at once (the detection loop takes the
// newest) and writes them into detector.ini.
func applySettings(keys Hotkeys, press PressSettings, opts Options) error {
	retuned := gRetuned.Swap(false)
	select {
	case old := <-gSet.Updates: // (replaced by this one: keep its reload of detector_tuned.ini)
		retuned = retuned || old.Retuned
	default:
	}
	gSet.Updates <- SettingsUpdate{Keys: keys, Press: press, Opts: opts, Res: gRes, Tune: gTune, Retuned: retuned}
	if gSetOv != nil {
		gSetOv.SetAreaKey(keys.Area) // registered once this window loses focus
		gSetOv.SetLayout(opts.Layout())
	}
	if opts.OnStream != gOptsNow.OnStream {
		if opts.OnStream {
			logMsg(logInfo, "Show on stream is on: OBS (Window Capture or Display Capture) and Discord can see the main window now.")
		} else {
			logMsg(logInfo, "Show on stream is off: the main window is hidden from screen captures.")
		}
	}
	if opts.NvidiaClip != gOptsNow.NvidiaClip {
		if opts.NvidiaClip {
			logMsg(logInfo, "NVIDIA clipping is on: no window is hidden from screen captures, so Instant Replay's Desktop capture can run. The stats box shows in recordings and keeps clear of the watch area.")
		} else {
			logMsg(logInfo, "NVIDIA clipping is off: the detector's windows are hidden from screen captures again (NVIDIA Desktop capture will be blocked).")
		}
	}
	gKeysNow, gPressNow, gOptsNow = keys, press, opts
	streamAll() // ("Show on stream" may have changed)
	return SaveSettings(gSetIni, keys, press, opts)
}

// applyKey saves a key picked in a key box straight away, on its own: the
// other settings stay as they were saved (changes to them wait for Save).
func applyKey(hwnd uintptr, vk int) {
	slot := -2
	for i := range hotkeyInfo {
		if gSetCtl[idHKKey+i] == hwnd {
			slot = i
		}
	}
	if isPressKeyBox(hwnd) {
		slot = -1
	}
	if slot == -2 {
		return
	}
	say := setStatus
	keys, press, what, problem := PickKey(gKeysNow, gPressNow, slot, vk)
	if problem != "" {
		say(problem+" Not saved: pick another key.", false)
		return
	}
	if err := applySettings(keys, press, gOptsNow); err != nil {
		say(what+": "+KeyName(vk)+" in use, but could not write detector.ini: "+err.Error(), false)
		return
	}
	msg := what + ": " + KeyName(vk) + " - saved."
	if k, p, o, problem := readUI(); problem != "" || k != gKeysNow || p != gPressNow || o != gOptsNow {
		msg += " Your other changes still need Save."
	}
	say(msg, true)
}

// isPressKeyBox: the key box for the key to hold.
func isPressKeyBox(hwnd uintptr) bool {
	return hwnd != 0 && hwnd == gSetCtl[idPressKey]
}

// posPicked takes the spot double-clicked in game (ok; x, y from the
// watched monitor's top-left) as the custom overlay position and saves it
// straight away, on its own, like a key: other changes still wait for Save.
func posPicked(ok bool, x, y int) {
	if !ok {
		setStatus("Position not changed.", true)
		return
	}
	gPosX, gPosY = x, y
	setCheck(idPosCtr, false)
	setCheck(idPosRight, false)
	setCheck(idPosPick, true)
	opts := gOptsNow
	opts.OverlayPos, opts.OverlayX, opts.OverlayY = posCustom, x, y
	where := "Overlay position: " + itoa(x) + ", " + itoa(y)
	if err := applySettings(gKeysNow, gPressNow, opts); err != nil {
		setStatus(where+" in use, but could not write detector.ini: "+err.Error(), false)
		return
	}
	msg := where + " - saved."
	if k, p, o, problem := readUI(); problem != "" || k != gKeysNow || p != gPressNow || o != gOptsNow {
		msg += " Your other changes still need Save."
	}
	setStatus(msg, true)
}

// pickMonitor opens the monitor drop-down's menu under it: the main
// monitor, or one of them by number.
func pickMonitor() {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)
	item := func(cmd uintptr, text string, on bool) {
		flags := uintptr(mfString)
		if on {
			flags |= mfChecked
		}
		t, _ := syscall.UTF16PtrFromString(text)
		procAppendMenuW.Call(menu, flags, cmd, uintptr(unsafe.Pointer(t)))
	}
	item(1, "Main monitor", gScreen.Setting < 0)
	for i := range gScreen.Mons {
		item(uintptr(i)+2, monitorLabel(gScreen.Mons, i), gScreen.Setting == i)
	}
	var wr rect
	procGetWindowRect.Call(gSetCtl[idMon], uintptr(unsafe.Pointer(&wr)))
	cmd, _, _ := procTrackPopupMenuEx.Call(menu, tpmLeftAlign|tpmTopAlign|tpmNoNotify|tpmReturnCmd,
		uintptr(wr.left), uintptr(wr.bottom), gSetHwnd, 0)
	if cmd == 0 || int(cmd) > len(gScreen.Mons)+1 {
		return // closed without picking
	}
	if msg, ok, _ := chooseMonitor(int(cmd) - 2); msg != "" {
		setStatus(msg, ok)
	}
}

// chooseMonitor saves monitor setting n (-1 = the main one). If that's
// another monitor than the one being watched, it's watched from the next
// start (reopen = true): the screen capture and the overlay are set up for
// one monitor when the detector starts. It returns what to show in the
// status line, and whether that's fine (false: it couldn't be saved).
func chooseMonitor(n int) (msg string, ok, reopen bool) {
	if n == gScreen.Setting {
		return "", true, false
	}
	if err := SaveMonitor(gSetIni, n); err != nil {
		return "Could not write detector.ini: " + err.Error(), false, false
	}
	gScreen.Setting = n
	procInvalidateRect.Call(gSetCtl[idMon], 0, 0)
	what := "Monitor: " + monitorShort(n)
	if watchedMonitor(gScreen.Mons, n) == gScreen.Watching {
		return what + " - saved (that's the one being watched).", true, false
	}
	to := gScreen.Mons[watchedMonitor(gScreen.Mons, n)]
	logf(logInfo, "%s (%dx%d) - saved. Close the detector and open it again to watch it.", what, to.W, to.H)
	return what + " - saved. Close the detector and open it again to watch it.", true, true
}

// windowActive notes that one of this program's windows became active or
// stopped being so: the hotkeys are paused while one is (so they can be
// typed into its boxes), and Windows then lets the set-area key through.
func windowActive(on bool) {
	gSet.active.Store(on)
	if gSetOv != nil {
		gSetOv.PauseAreaKey(on)
	}
}

// savedKey is the key a key box had when it was last saved.
func savedKey(hwnd uintptr) int {
	vk, def := 0, 0
	for i, h := range hotkeyInfo {
		if gSetCtl[idHKKey+i] == hwnd {
			vk, def = *h.get(&gKeysNow), *h.get(&gDefKeys)
		}
	}
	if isPressKeyBox(hwnd) {
		vk, def = gPressNow.Key, DefaultPress().Key
	}
	if vk == 0 {
		return def // (a key that's off shows its default, greyed out)
	}
	return vk
}

func setProc(hwnd, msg, wp, lp uintptr) uintptr {
	streamMsg(hwnd, msg, wp, lp)
	switch msg {
	case wmEraseBkgnd:
		return 1 // (WM_PAINT paints it all, off screen first)
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		paintWindow(hdc)
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmUILog:
		drainLog()
		return 0
	case wmUIStats:
		gSet.statsQ.Store(false)
		procInvalidateRect.Call(gSetCtl[idStrip], 0, 0)
		return 0
	case wmUIPosPicked:
		posPicked(wp != 0, int(lp&0xffff), int(lp>>16&0xffff))
		return 0
	case wmUIReplay:
		replayReady()
		return 0
	case wmUIArea:
		streamAll()
		return 0
	case wmUITune:
		tuneReady()
		return 0
	case wmUITuneRun:
		tuneRunNews()
		return 0
	case wmNotify:
		// The activity list's mouse messages: the right-click menu, and
		// lines held back while text was being selected.
		if mf := (*msgFilter)(lparamPtr(lp)); mf.hwndFrom == gSetCtl[idLog] && mf.code == enMsgFilter {
			switch mf.msg {
			case wmRButtonUp:
				logMenu()
				return 1 // (handled: no other menu)
			case wmLButtonUp:
				if gLogWait {
					procPostMessageW.Call(hwnd, wmUILog, 0, 0)
				}
			}
		}
		return 0
	case wmDrawItem:
		d := (*drawItem)(lparamPtr(lp))
		switch d.ctlType {
		case odtStatic:
			drawStrip(d)
		default:
			drawButton(d, specOf(int(d.ctlID)))
		}
		return 1
	case wmCommand:
		id, code := int(wp&0xffff), (wp>>16)&0xffff
		if code == enSetFocus || code == enKillFocus { // a number box: its box's edge shows the focus
			if s := specOf(id); s.kind == kEdit {
				x, y, w, h := ctlRect(s)
				r := rect{int32(x), int32(y), int32(x + w), int32(y + h)}
				procInvalidateRect.Call(hwnd, uintptr(unsafe.Pointer(&r)), 0)
			}
			return 0
		}
		isRow := id >= idRow && id < idRow+len(statsRowNames)
		isRadio := id == idPosCtr || id == idPosRight || id == idPosPick
		isRes := id == idResAuto || id == idRes1080 || id == idRes1440
		isCheck := id == idPressOn || id == idSwatch || id == idTuneOn || id == idTunedOn || isRes || (id >= idHKCheck && id < idHKCheck+len(hotkeyInfo)) || isOptionCheck(id) || isRow || isRadio
		if code != bnClicked && !(isCheck && code == bnDoubleClicked) {
			break
		}
		switch {
		case id == idSave:
			save()
		case id == idDefaults:
			fillUI(DefaultHotkeys(), DefaultPress(), DefaultOptions())
			setCheck(idSwatch, gOptsNow.Swatch) // (these two apply at once: Defaults leaves them)
			showRes()
			setStatus("Defaults filled in. Press Save to use them.", true)
		case id == idMon:
			pickMonitor()
		case id == idReplay:
			openReplay()
		case id == idTabMain:
			showPage(pageMain)
		case id == idTabTune:
			showPage(pageTune)
		case id >= idTuneRecent && id <= idTuneClear:
			tuneCommand(id)
		case id >= idTuneStart && id <= idTunedOn:
			tuneRunCommand(id)
		case isRes:
			chooseRes(map[int]int{idResAuto: 0, idRes1080: 1080, idRes1440: 1440}[id])
		case id == idShowBox:
			if gSetOv == nil {
				setStatus("The in-game overlay isn't running, so there's no watch area to show.", false)
				break
			}
			gSetOv.ToggleBox()
			setStatus("The watch-area box shows or hides on the watched monitor ("+keyOrOff(gKeysNow.Box)+" in game).", true)
		case id == idSwatch: // applies at once, on its own (the rest waits for Save)
			on := !isChecked(id)
			setCheck(id, on)
			opts := gOptsNow
			opts.Swatch = on
			err := applySettings(gKeysNow, gPressNow, opts)
			showRes() // (each has its own resolution)
			showTune()
			if err != nil {
				setStatus("Applied, but could not write detector.ini: "+err.Error(), false)
			} else if on {
				setStatus("Swatch custom on: detecting with detector_swatch.ini.", true)
			} else {
				setStatus("Swatch custom off: detecting with detector.ini.", true)
			}
		case id == idPressOn:
			setCheck(id, !isChecked(id))
			enablePress(isChecked(id))
		case id >= idHKCheck && id < idHKCheck+len(hotkeyInfo):
			setCheck(id, !isChecked(id))
			enable(idHKKey+id-idHKCheck, isChecked(id))
		case id == idPosPick: // picked in game, then saved on its own (posPicked)
			if gSetOv == nil {
				setStatus("The in-game overlay isn't running, so there's nothing to place.", false)
				break
			}
			gSetOv.PickPosition(gSetHwnd)
			setStatus("Double-click in game where the top-left corner of the stats box goes. Esc cancels.", true)
		case isRadio:
			setCheck(idPosCtr, id == idPosCtr)
			setCheck(idPosRight, id == idPosRight)
			setCheck(idPosPick, false)
			setStatus("Press Save to use this.", true)
		case isCheck:
			setCheck(id, !isChecked(id))
			if id == idStatsBox || isRow {
				enableStatsRows(isChecked(idStatsBox))
			}
			setStatus("Press Save to use this.", true)
		case id >= idRowCol && id < idRowCol+numStatsRows:
			i := id - idRowCol
			if c, ok := pickColor(gRowCol[i]); ok {
				gRowCol[i] = c
				procInvalidateRect.Call(gSetCtl[id], 0, 0)
				if p := RowColorProblem(i, c); p != "" {
					setStatus(p, false)
				} else {
					setStatus(statsRowNames[i]+"'s colour changed. Press Save to keep it.", true)
				}
			}
		case id == idTextCol || id == idBackCol:
			cur := &gPickText
			if id == idBackCol {
				cur = &gPickBack
			}
			if c, ok := pickColor(*cur); ok {
				*cur = c
				procInvalidateRect.Call(gSetCtl[id], 0, 0)
				if previewColors() {
					setStatus("Colours changed. Press Save to keep them.", true)
				} else {
					setStatus(ColorProblem(gPickText, gPickBack), false)
				}
			}
		case id == idOpenDir:
			if !openFolder() {
				setStatus("Could not open the folder: "+gSetDir, false)
			}
		}
		return 0
	case wmActivate:
		windowActive(wp&0xffff != 0 && wp>>16 == 0) // active and not minimized
	case wmClose:
		saveWindowSize()
		if gQuit != nil {
			gQuit() // lets go of a held key, lets saves finish, ends the program
		}
		procShowWindow.Call(hwnd, swMinimize)
		return 0
	case wmEndSession:
		if wp != 0 { // Windows is shutting down or signing out
			shutdown()
		}
		return 0
	case wmCtlColorEdit, wmCtlColorStatic, wmCtlColorListBox:
		// Text on the background; number boxes in the box colour (darker
		// when off); the status line red when something's wrong.
		// Labels in the text colour on their card, notes muted, the
		// status line red when something's wrong; the text boxes in their
		// box's colour (paintWindow).
		spec := gCtlSpec[lp]
		col, bk := gPal.Text, surfaceOf(spec)
		switch {
		case msg == wmCtlColorEdit:
			bk = gPal.Box
		case spec.kind == kEdit: // turned-off number box
			col, bk = gPal.TextOff, gPal.BoxOff
		case spec.kind == kReport:
			bk = gPal.Box
		case spec.kind == kNote || spec.kind == kHint:
			col = gPal.TextOff
		case spec.kind == kStatus && !gSetOK:
			col = gPal.Bad
		}
		procSetTextColor.Call(wp, uintptr(cref(col)))
		procSetBkColor.Call(wp, uintptr(cref(bk)))
		return brushOf(bk)
	case wmSize:
		if wp == sizeRestored {
			var r rect
			procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
			gNormW, gNormH = int(r.right), int(r.bottom)
		}
		if wp != sizeMinimized && !gInDPI {
			fitToClient()
		}
		return 0
	case wmGetMinMaxInfo:
		if gMinW > 0 {
			mm := (*minMaxInfo)(lparamPtr(lp))
			mm.minTrack = [2]int32{gMinW, gMinH}
		}
		return 0
	case wmDpiChanged:
		applyDPI(int(wp>>16&0xffff), (*rect)(lparamPtr(lp)))
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
}

func isOptionCheck(id int) bool {
	for _, o := range optionChecks {
		if id == o {
			return true
		}
	}
	return false
}

// resSlot is which resolution setting the radios show and set: detector.ini's
// (0), or detector_swatch.ini's (1) while Swatch custom is on.
func resSlot() int {
	if gOptsNow.Swatch {
		return 1
	}
	return 0
}

// showRes ticks the resolution radio for the settings in use (none if the
// file has another height, like 1200p).
func showRes() {
	h := gRes[resSlot()]
	setCheck(idResAuto, h == 0)
	setCheck(idRes1080, h == 1080)
	setCheck(idRes1440, h == 1440)
}

// chooseRes sets the resolution of the detection settings in use to h
// (0 = auto) and saves it straight away, in detector.ini or (Swatch custom)
// detector_swatch.ini; the detector uses it from the next frame.
func chooseRes(h int) {
	slot := resSlot()
	if h == gRes[slot] {
		showRes()
		return
	}
	file, save := "detector.ini", func() error { return SaveResolution(gSetIni, h) }
	if slot == 1 {
		file, save = "detector_swatch.ini", func() error { return SaveSwatchResolution(SwatchPath(gSetIni), h) }
	}
	if err := save(); err != nil {
		showRes()
		setStatus("Could not write "+file+": "+err.Error(), false)
		return
	}
	gRes[slot] = h
	showRes()
	applySettings(gKeysNow, gPressNow, gOptsNow) // (the detection loop picks it up)
	msg := "Resolution " + FormatResolution(h) + " (" + file + ") - saved and in use."
	ok := true
	if w := gScreen.Watching; h > 0 && w >= 0 && w < len(gScreen.Mons) && gScreen.Mons[w].H != h {
		m := gScreen.Mons[w]
		msg += fmt.Sprintf(" But the watched monitor is %dx%d: unless the game runs at %s there, pick Auto.", m.W, m.H, FormatResolution(h))
		ok = false
	}
	setStatus(msg, ok)
}
