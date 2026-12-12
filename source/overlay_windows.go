//go:build windows

package main

// On-screen watch-area box, the F7 "drag a box" selector, the ARMED /
// DISARMED label and the stats box under it.
//
// Plain windows of our own, on their own thread:
//   - the overlay: transparent, click-through, always on top. Draws the red
//     watch-area outline (just OUTSIDE the area, so it can never end up in the
//     detection even if it were captured), and while selecting: a small
//     "SET WATCH AREA" box at the top and the box being dragged. It asks
//     Windows to leave it out of screen captures (also keeps it out of
//     Medal/OBS recordings).
//   - the selector: a nearly invisible full-screen window that only exists
//     while selecting. It takes focus so Windows gives the mouse back from the
//     game, shows a crosshair cursor, and receives the drag.
//   - the stats box: a small see-through-black window at the top centre or
//     the top right of the screen, left out of captures like the overlay,
//     with the rows picked in the main window and ARMED / DISARMED in small
//     letters at the bottom. It is redrawn when the detection loop hands it
//     new numbers (four times a second while armed, not at all while
//     disarmed). With the stats box turned off, the bigger ARMED / DISARMED
//     label shows there instead.
// Nothing here sends input or touches the game: it only reads clicks made on
// its own window, like the Snipping Tool.

import (
	"errors"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	modGDI = syscall.NewLazyDLL("gdi32.dll")

	procRegisterClassExW         = modUser.NewProc("RegisterClassExW")
	procCreateWindowExW          = modUser.NewProc("CreateWindowExW")
	procDefWindowProcW           = modUser.NewProc("DefWindowProcW")
	procGetMessageW              = modUser.NewProc("GetMessageW")
	procPeekMessageW             = modUser.NewProc("PeekMessageW")
	procTranslateMessage         = modUser.NewProc("TranslateMessage")
	procDispatchMessageW         = modUser.NewProc("DispatchMessageW")
	procPostThreadMessageW       = modUser.NewProc("PostThreadMessageW")
	procShowWindow               = modUser.NewProc("ShowWindow")
	procSetWindowPos             = modUser.NewProc("SetWindowPos")
	procSetLayeredWindowAttribs  = modUser.NewProc("SetLayeredWindowAttributes")
	procInvalidateRect           = modUser.NewProc("InvalidateRect")
	procBeginPaint               = modUser.NewProc("BeginPaint")
	procEndPaint                 = modUser.NewProc("EndPaint")
	procFillRect                 = modUser.NewProc("FillRect")
	procDrawTextW                = modUser.NewProc("DrawTextW")
	procLoadCursorW              = modUser.NewProc("LoadCursorW")
	procSetCapture               = modUser.NewProc("SetCapture")
	procReleaseCapture           = modUser.NewProc("ReleaseCapture")
	procSetForegroundWindow      = modUser.NewProc("SetForegroundWindow")
	procRegisterHotKey           = modUser.NewProc("RegisterHotKey")
	procUnregisterHotKey         = modUser.NewProc("UnregisterHotKey")
	procSetTimer                 = modUser.NewProc("SetTimer")
	procKillTimer                = modUser.NewProc("KillTimer")
	procSetWindowDisplayAffinity = modUser.NewProc("SetWindowDisplayAffinity")
	procClipCursor               = modUser.NewProc("ClipCursor")
	procGetCursorPos             = modUser.NewProc("GetCursorPos")
	procScreenToClient           = modUser.NewProc("ScreenToClient")
	procGetDC                    = modUser.NewProc("GetDC")
	procReleaseDC                = modUser.NewProc("ReleaseDC")
	procGetModuleHandleW         = modK32.NewProc("GetModuleHandleW")
	procGetCurrentThreadId       = modK32.NewProc("GetCurrentThreadId")
	procCreateSolidBrush         = modGDI.NewProc("CreateSolidBrush")
	procCreateCompatibleDC       = modGDI.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap   = modGDI.NewProc("CreateCompatibleBitmap")
	procSelectObject             = modGDI.NewProc("SelectObject")
	procBitBlt                   = modGDI.NewProc("BitBlt")
	procSetTextColor             = modGDI.NewProc("SetTextColor")
	procSetBkMode                = modGDI.NewProc("SetBkMode")
	procCreateFontW              = modGDI.NewProc("CreateFontW")
	procGetUpdateRgn             = modUser.NewProc("GetUpdateRgn")
	procCreateRectRgn            = modGDI.NewProc("CreateRectRgn")
	procFillRgn                  = modGDI.NewProc("FillRgn")
)

const (
	wmDestroy       = 0x0002
	wmPaint         = 0x000F
	wmEraseBkgnd    = 0x0014
	wmActivateApp   = 0x001C
	wmKeyDown       = 0x0100
	wmTimer         = 0x0113
	wmMouseMove     = 0x0200
	wmLButtonDown   = 0x0201
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonDown   = 0x0204
	wmHotKey        = 0x0312
	wmApp           = 0x8000
	wmAppEdit       = wmApp + 1
	wmAppROI        = wmApp + 2
	wmAppToggleBox  = wmApp + 3
	wmAppArmed      = wmApp + 4
	wmAppAreaKey    = wmApp + 5
	wmAppPauseKey   = wmApp + 6
	wmAppStats      = wmApp + 7
	wmAppLayout     = wmApp + 8
	wmAppPickPos    = wmApp + 9
	wmAppCountdown  = wmApp + 10

	wsPopup          = 0x80000000
	wsExTopmost      = 0x00000008
	wsExTransparent  = 0x00000020
	wsExToolWindow   = 0x00000080
	wsExLayered      = 0x00080000
	wsExNoActivate   = 0x08000000
	lwaColorKey      = 1
	lwaAlpha         = 2
	swHide           = 0
	swShow           = 5
	swShowNoActivate = 4
	swpNoSize        = 0x1
	swpNoMove        = 0x2
	swpNoActivate    = 0x10
	swpShowWindow    = 0x40
	hwndTopmost      = ^uintptr(0) // (HWND)-1
	idcCross         = 32515
	modNoRepeat      = 0x4000
	vkEscape         = 0x1B
	wdaExclude       = 0x11 // WDA_EXCLUDEFROMCAPTURE (Windows 10 2004+)
	srcCopy          = 0x00CC0020
	dtCenter         = 0x1
	dtVCenter        = 0x4
	dtSingleLine     = 0x20
	dtWordBreak      = 0x10
	dtRight          = 0x2

	colKey    = 0x00FF00FF // magenta = see-through (COLORREF is 0x00BBGGRR)
	colRed    = 0x002020FF
	colGreen  = 0x0000FF40
	colYellow = 0x0000FFFF
	colPanel  = 0x00302020
	colWhite  = 0x00FFFFFF
)

type wndClassEx struct {
	cbSize     uint32
	style      uint32
	wndProc    uintptr
	clsExtra   int32
	wndExtra   int32
	instance   uintptr
	icon       uintptr
	cursor     uintptr
	background uintptr
	menuName   *uint16
	className  *uint16
	iconSm     uintptr
}

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	ptX     int32
	ptY     int32
	private uint32
}

type paintStruct struct {
	hdc       uintptr
	erase     int32
	rcPaint   rect
	restore   int32
	incUpdate int32
	reserved  [32]byte
}

// Overlay is used from the main loop; everything else here runs on the GUI thread.
type Overlay struct {
	Results  chan [4]int // new watch area in monitor pixels: x, y, w, h
	hotkeyOK atomic.Bool // the set-area key is delivered by Windows (else the main loop polls it)
	editing  atomic.Bool
	statsQ   atomic.Bool // a wmAppStats is on its way
	tid      uintptr
	mu       sync.Mutex
	roi      [4]int
	stats    StatsView
	layout   OverlayLayout
	cdKey    int       // the countdown to the key press: which key,
	cdDown   time.Time // when it goes down
	cdUp     time.Time // and up
	note     string    // the tuning sample's bars, in place of ARMED / DISARMED ("" = none)
}

func (o *Overlay) Editing() bool  { return o.editing.Load() }
func (o *Overlay) HotkeyOK() bool { return o.hotkeyOK.Load() }

// SetAreaKey changes the set-watch-area hotkey (0 = none).
func (o *Overlay) SetAreaKey(vk int) {
	procPostThreadMessageW.Call(o.tid, wmAppAreaKey, uintptr(vk), 0)
}

// PauseAreaKey lets the key through to other windows (the settings window,
// so it can be picked as a new key) until called with false.
func (o *Overlay) PauseAreaKey(pause bool) {
	w := uintptr(0)
	if pause {
		w = 1
	}
	procPostThreadMessageW.Call(o.tid, wmAppPauseKey, w, 0)
}

// registerAreaKey runs on the GUI thread (hotkeys belong to the thread).
func (o *Overlay) registerAreaKey() {
	procUnregisterHotKey.Call(0, 1)
	ok := false
	if gAreaKey != 0 && !gAreaPaused {
		r, _, _ := procRegisterHotKey.Call(0, 1, modNoRepeat, uintptr(gAreaKey))
		ok = r != 0
	}
	o.hotkeyOK.Store(ok)
	gAreaKeyName = ""
	if gAreaKey != 0 {
		gAreaKeyName = KeyName(gAreaKey)
	}
}

func (o *Overlay) post(msg uint32) {
	procPostThreadMessageW.Call(o.tid, uintptr(msg), 0, 0)
}

// StartEdit opens (or cancels) the drag selector.
func (o *Overlay) StartEdit() { o.post(wmAppEdit) }

// ToggleBox shows/hides the watch-area outline permanently.
func (o *Overlay) ToggleBox() { o.post(wmAppToggleBox) }

// SetArmed updates the small ARMED / DISARMED label.
func (o *Overlay) SetArmed(on bool) {
	w := uintptr(0)
	if on {
		w = 1
	}
	procPostThreadMessageW.Call(o.tid, wmAppArmed, w, 0)
}

// SetStats shows new numbers in the stats box. At most one request is on
// its way at a time; it shows the newest numbers when it gets there.
func (o *Overlay) SetStats(v StatsView) {
	o.mu.Lock()
	o.stats = v
	o.mu.Unlock()
	if o.statsQ.CompareAndSwap(false, true) {
		if r, _, _ := procPostThreadMessageW.Call(o.tid, wmAppStats, 0, 0); r == 0 {
			o.statsQ.Store(false) // (not sent: the next one tries again)
		}
	}
}

// SetNote shows a short line (the tuning sample's bars) in place of
// ARMED / DISARMED; "" goes back to it.
func (o *Overlay) SetNote(s string) {
	o.mu.Lock()
	same := o.note == s
	o.note = s
	o.mu.Unlock()
	if same {
		return
	}
	if o.statsQ.CompareAndSwap(false, true) {
		if r, _, _ := procPostThreadMessageW.Call(o.tid, wmAppStats, 0, 0); r == 0 {
			o.statsQ.Store(false)
		}
	}
}

// SetLayout sets the stats box's rows (0 = no box: the label instead), where
// it goes and its colours.
func (o *Overlay) SetLayout(l OverlayLayout) {
	o.mu.Lock()
	o.layout = l
	o.mu.Unlock()
	o.post(wmAppLayout)
}

// PickPosition lets the user double-click where the stats box goes, with a
// small "SET POSITION" box at the top of the screen. The overlay moves there
// at once; the window notify then gets wmUIPosPicked: wParam 1 and the spot
// (lParam: x | y<<16, monitor pixels), or wParam 0 if it was cancelled.
func (o *Overlay) PickPosition(notify uintptr) {
	procPostThreadMessageW.Call(o.tid, wmAppPickPos, notify, 0)
}

// SetCountdown counts down to a key press in place of ARMED / DISARMED: the
// key vk goes down at down and up at up (countdown.go). A newer one replaces it.
func (o *Overlay) SetCountdown(vk int, down, up time.Time) {
	o.mu.Lock()
	o.cdKey, o.cdDown, o.cdUp = vk, down, up
	o.mu.Unlock()
	o.post(wmAppCountdown)
}

// SetROI tells the overlay where the watch area is (monitor pixels).
func (o *Overlay) SetROI(x, y, w, h int) {
	o.mu.Lock()
	o.roi = [4]int{x, y, w, h}
	o.mu.Unlock()
	o.post(wmAppROI)
}

// GUI-thread state
var (
	gOv                          *Overlay
	gOvMon                       Monitor
	gHwndOv, gHwndSel            uintptr
	gMemDC, gMemBmp              uintptr
	gBrKey, gBrRed, gBrGreen     uintptr
	gBrYellow, gBrPanel          uintptr
	gFont                        uintptr
	gFontSmall                   uintptr // the "SET WATCH AREA" box
	gDragging, gShowBox, gFlash  bool
	gSX, gSY, gCX, gCY           int
	gEverActive                  bool
	gOvClass                     = syscall.StringToUTF16Ptr("SpawnDetectorOverlay")
	gSelClass                    = syscall.StringToUTF16Ptr("SpawnDetectorSelect")
	gStClass                     = syscall.StringToUTF16Ptr("SpawnDetectorStatus")
	gHwndSt                      uintptr
	gArmed                       bool
	gStFont                      uintptr
	gAreaKey                     int // set-watch-area hotkey (0 = none)
	gAreaPaused                  bool
	gAreaKeyName                 string
	gSxClass                     = syscall.StringToUTF16Ptr("SpawnDetectorStats")
	gHwndSx                      uintptr       // the stats box
	gLay                         OverlayLayout // rows (0 = no box), position, colours
	gEditMode                    int           // what's being picked: editArea or editPos
	gPickNotify                  uintptr       // window told where the position was picked
	gSxDC, gSxBmp                uintptr       // drawn here, then copied: no flicker
	gSxFontL, gSxFontV, gSxFontS uintptr       // row names, numbers, the small ARMED / DISARMED
	gBrBlack, gBrRule            uintptr
	gOvShown                     bool    // the label / box has been shown (the first SetArmed)
	gCdTimer                     uintptr // the countdown's timer (0 = not running)
	gCdText                      string  // what it shows now ("" = ARMED / DISARMED)
	gCdPhase                     int
)

const (
	editArea = iota // dragging a new watch area
	editPos         // double-clicking where the stats box goes
)

func StartOverlay(m Monitor, x, y, w, h, areaKey int, layout OverlayLayout) (*Overlay, error) {
	if err := procSetLayeredWindowAttribs.Find(); err != nil {
		return nil, err
	}
	o := &Overlay{Results: make(chan [4]int, 1), roi: [4]int{x, y, w, h}, layout: layout}
	ready := make(chan error, 1)
	go o.run(m, areaKey, ready)
	if err := <-ready; err != nil {
		return nil, err
	}
	return o, nil
}

func (o *Overlay) run(m Monitor, areaKey int, ready chan error) {
	runtime.LockOSThread()
	gOv, gOvMon = o, m
	gLay = o.layout
	var msg winMsg
	// create this thread's message queue before anyone posts to it
	procPeekMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 0)
	tid, _, _ := procGetCurrentThreadId.Call()
	o.tid = tid

	inst, _, _ := procGetModuleHandleW.Call(0)
	cross, _, _ := procLoadCursorW.Call(0, idcCross)
	gBrKey = brush(colKey)
	gBrRed, gBrGreen, gBrYellow, gBrPanel = brush(colRed), brush(colGreen), brush(colYellow), brush(colPanel)
	face := syscall.StringToUTF16Ptr("Segoe UI")
	gFont, _, _ = procCreateFontW.Call(^uintptr(29), 0, 0, 0, 700, 0, 0, 0, 0, 0, 0, 4, 0, uintptr(unsafe.Pointer(face)))      // height -30, bold, antialiased
	gFontSmall, _, _ = procCreateFontW.Call(^uintptr(14), 0, 0, 0, 700, 0, 0, 0, 0, 0, 0, 4, 0, uintptr(unsafe.Pointer(face))) // height -15

	wc := wndClassEx{cbSize: uint32(unsafe.Sizeof(wndClassEx{})), wndProc: syscall.NewCallback(ovProc),
		instance: inst, background: gBrKey, className: gOvClass}
	if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		ready <- errors.New("RegisterClassEx: " + err.Error())
		return
	}
	const csDblClks = 0x0008 // double-clicks arrive (picking the stats box's position)
	wc2 := wndClassEx{cbSize: uint32(unsafe.Sizeof(wndClassEx{})), style: csDblClks, wndProc: syscall.NewCallback(selProc),
		instance: inst, cursor: cross, background: gBrPanel, className: gSelClass}
	if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc2))); r == 0 {
		ready <- errors.New("RegisterClassEx: " + err.Error())
		return
	}
	gHwndOv, _, _ = procCreateWindowExW.Call(wsExLayered|wsExTransparent|wsExTopmost|wsExToolWindow|wsExNoActivate,
		uintptr(unsafe.Pointer(gOvClass)), 0, wsPopup, uintptr(m.X), uintptr(m.Y), uintptr(m.W), uintptr(m.H), 0, 0, inst, 0)
	gHwndSel, _, _ = procCreateWindowExW.Call(wsExLayered|wsExTopmost|wsExToolWindow,
		uintptr(unsafe.Pointer(gSelClass)), 0, wsPopup, uintptr(m.X), uintptr(m.Y), uintptr(m.W), uintptr(m.H), 0, 0, inst, 0)
	// Status label: a small separate window at the top centre or top right,
	// so the big overlay can stay hidden. It is only redrawn when F5 is pressed.
	wc3 := wndClassEx{cbSize: uint32(unsafe.Sizeof(wndClassEx{})), wndProc: syscall.NewCallback(stProc),
		instance: inst, background: gBrPanel, className: gStClass}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc3)))
	gStFont, _, _ = procCreateFontW.Call(^uintptr(21), 0, 0, 0, 800, 0, 0, 0, 0, 0, 0, 4, 0, uintptr(unsafe.Pointer(face))) // height -22, heavy
	gHwndSt, _, _ = procCreateWindowExW.Call(wsExLayered|wsExTransparent|wsExTopmost|wsExToolWindow|wsExNoActivate,
		uintptr(unsafe.Pointer(gStClass)), 0, wsPopup, uintptr(statusX()), uintptr(overlayY()), statusW, statusH, 0, 0, inst, 0)
	if gHwndSt != 0 {
		procSetLayeredWindowAttribs.Call(gHwndSt, 0, 230, lwaAlpha)
		setOvAffinity(gHwndSt, false)
	}
	// Stats box: the same kind of window, just under the label, in black.
	wc4 := wndClassEx{cbSize: uint32(unsafe.Sizeof(wndClassEx{})), wndProc: syscall.NewCallback(sxProc),
		instance: inst, className: gSxClass}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc4)))
	gBrBlack, gBrRule = brush(0), brush(cref(0x333333))
	gSxFontS, _, _ = procCreateFontW.Call(^uintptr(10), 0, 0, 0, 700, 0, 0, 0, 0, 0, 0, 4, 0, uintptr(unsafe.Pointer(face))) // height -11, bold
	gSxFontL, _, _ = procCreateFontW.Call(^uintptr(12), 0, 0, 0, 700, 0, 0, 0, 0, 0, 0, 4, 0, uintptr(unsafe.Pointer(face))) // height -13, bold
	gSxFontV, _, _ = procCreateFontW.Call(^uintptr(14), 0, 0, 0, 700, 0, 0, 0, 0, 0, 0, 4, 0, uintptr(unsafe.Pointer(face))) // height -15, bold
	gHwndSx, _, _ = procCreateWindowExW.Call(wsExLayered|wsExTransparent|wsExTopmost|wsExToolWindow|wsExNoActivate,
		uintptr(unsafe.Pointer(gSxClass)), 0, wsPopup, uintptr(statusX()), uintptr(overlayY()), statusW, statsH, 0, 0, inst, 0)
	if gHwndSx != 0 {
		procSetLayeredWindowAttribs.Call(gHwndSx, 0, 230, lwaAlpha) // same see-through as the label
		setOvAffinity(gHwndSx, false)
		sdc, _, _ := procGetDC.Call(gHwndSx)
		gSxDC, _, _ = procCreateCompatibleDC.Call(sdc)
		gSxBmp, _, _ = procCreateCompatibleBitmap.Call(sdc, statusW, statsH)
		procSelectObject.Call(gSxDC, gSxBmp)
		procSetBkMode.Call(gSxDC, 1)
		procReleaseDC.Call(gHwndSx, sdc)
	}
	if gHwndOv == 0 || gHwndSel == 0 {
		ready <- errors.New("could not create the on-screen box window")
		return
	}
	procSetLayeredWindowAttribs.Call(gHwndOv, colKey, 255, lwaColorKey)
	procSetLayeredWindowAttribs.Call(gHwndSel, 0, 1, lwaAlpha) // 1/255: invisible but catches the mouse
	setBoxAffinity(false)
	setOvAffinity(gHwndSel, false)
	hdc, _, _ := procGetDC.Call(gHwndOv)
	gMemDC, _, _ = procCreateCompatibleDC.Call(hdc)
	gMemBmp, _, _ = procCreateCompatibleBitmap.Call(hdc, uintptr(m.W), uintptr(m.H))
	procSelectObject.Call(gMemDC, gMemBmp)
	procSelectObject.Call(gMemDC, gFont)
	procSetBkMode.Call(gMemDC, 1) // transparent text background
	procReleaseDC.Call(gHwndOv, hdc)

	gAreaKey = areaKey
	o.registerAreaKey()
	ready <- nil

	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		if msg.hwnd == 0 { // thread messages: hotkey and requests from the main loop
			switch msg.message {
			case wmHotKey, wmAppEdit:
				if o.editing.Load() {
					endEdit(false)
				} else {
					startEdit(editArea)
				}
			case wmAppPickPos:
				if gEditMode != editPos {
					endEdit(false) // (a watch area being dragged)
				}
				gPickNotify = msg.wParam
				startEdit(editPos) // (already picking: just back in front)
			case wmAppArmed:
				gArmed, gOvShown = msg.wParam != 0, true
				placeOverlay()
			case wmAppLayout:
				o.mu.Lock()
				gLay = o.layout
				o.mu.Unlock()
				// in screen captures or not: the watch-area box as "Show area on
				// stream" says; with NVIDIA clipping, every window
				setBoxAffinity(isVisible(gHwndOv))
				setOvAffinity(gHwndSt, false)
				setOvAffinity(gHwndSx, false)
				setOvAffinity(gHwndSel, false)
				placeOverlay()
			case wmAppStats:
				o.statsQ.Store(false)
				if boxOn() && gOvShown {
					procInvalidateRect.Call(gHwndSx, 0, 0)
				} else if gHwndSt != 0 && gOvShown {
					procInvalidateRect.Call(gHwndSt, 0, 1) // (TESTING on or off)
				}
			case wmAppAreaKey:
				gAreaKey = int(msg.wParam)
				o.registerAreaKey()
			case wmAppPauseKey:
				gAreaPaused = msg.wParam != 0
				o.registerAreaKey()
			case wmAppROI:
				repaint()
				placeOverlay() // (NVIDIA clipping: the label may have to move clear of it)
			case wmAppToggleBox:
				gShowBox = !gShowBox
				updateOverlay()
			case wmAppCountdown:
				if gCdTimer == 0 {
					gCdTimer, _, _ = procSetTimer.Call(0, 0, 50, 0) // (a thread timer: WM_TIMER comes here)
				}
				tickCountdown()
			case wmTimer:
				if msg.wParam == gCdTimer {
					tickCountdown()
				}
			}
			continue
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func brush(c uint32) uintptr {
	b, _, _ := procCreateSolidBrush.Call(uintptr(c))
	return b
}

func repaint() { procInvalidateRect.Call(gHwndOv, 0, 0) }

// updateOverlay shows the overlay if there is anything to show, else hides it.
func updateOverlay() {
	if gOv.editing.Load() || gShowBox || gFlash {
		setBoxAffinity(true) // (before it shows: never in a recording)
		procShowWindow.Call(gHwndOv, swShowNoActivate)
		procSetWindowPos.Call(gHwndOv, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate|swpShowWindow)
		repaint()
	} else {
		procShowWindow.Call(gHwndOv, swHide)
		setBoxAffinity(false)
	}
}

func cursorInMonitor() (int, int) {
	var pt [2]int32
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt[0])))
	procScreenToClient.Call(gHwndSel, uintptr(unsafe.Pointer(&pt[0])))
	return int(pt[0]), int(pt[1])
}

func startEdit(mode int) {
	gEditMode = mode
	gOv.editing.Store(true)
	gDragging, gEverActive = false, false
	procShowWindow.Call(gHwndSel, swShow)
	procSetWindowPos.Call(gHwndSel, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpShowWindow)
	procSetForegroundWindow.Call(gHwndSel) // takes focus, so Windows frees the mouse from the game
	procClipCursor.Call(0)
	gCX, gCY = cursorInMonitor()
	updateOverlay()
}

func endEdit(save bool) {
	if !gOv.editing.Load() {
		return
	}
	gOv.editing.Store(false)
	gDragging = false
	procReleaseCapture.Call()
	procShowWindow.Call(gHwndSel, swHide)
	if gEditMode == editPos { // cancelled (a double-click goes to pickedPos)
		procPostMessageW.Call(gPickNotify, wmUIPosPicked, 0, 0)
		updateOverlay()
		return
	}
	picked := false
	if save {
		x0, y0 := min(gSX, gCX), min(gSY, gCY)
		x1, y1 := max(gSX, gCX), max(gSY, gCY)
		x0, y0 = max(x0, 0), max(y0, 0)
		x1, y1 = min(x1, gOvMon.W), min(y1, gOvMon.H)
		if x1-x0 >= 32 && y1-y0 >= 32 {
			picked = true
			gOv.mu.Lock()
			gOv.roi = [4]int{x0, y0, x1 - x0, y1 - y0}
			gOv.mu.Unlock()
			select {
			case gOv.Results <- [4]int{x0, y0, x1 - x0, y1 - y0}:
			default:
			}
		}
	}
	// A new area: show it for 5 seconds. Cancelled: nothing stays on screen
	// (unless the box is turned on with its own key).
	procKillTimer.Call(gHwndOv, 1)
	gFlash = picked
	if gFlash {
		procSetTimer.Call(gHwndOv, 1, 5000, 0)
	}
	updateOverlay()
}

// pickedPos takes a double-clicked spot as the stats box's top-left corner
// (kept on the screen), moves the box there and tells the main window.
func pickedPos(x, y int) {
	if !gOv.editing.Load() || gEditMode != editPos {
		return
	}
	gOv.editing.Store(false)
	procReleaseCapture.Call()
	procShowWindow.Call(gHwndSel, swHide)
	x = min(max(x, 0), max(gOvMon.W-statusW, 0))
	y = min(max(y, 0), max(gOvMon.H-statsH, 0))
	gLay.Pos, gLay.X, gLay.Y = posCustom, x, y
	gOv.mu.Lock()
	gOv.layout = gLay
	gOv.mu.Unlock()
	placeOverlay()
	procPostMessageW.Call(gPickNotify, wmUIPosPicked, 1, uintptr(x)|uintptr(y)<<16)
	updateOverlay()
}

func lparamXY(lp uintptr) (int, int) {
	return int(int16(lp & 0xffff)), int(int16((lp >> 16) & 0xffff))
}

func selProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case wmLButtonDblClk:
		if gEditMode == editPos {
			x, y := lparamXY(lp)
			pickedPos(x, y)
		}
		return 0
	case wmLButtonDown:
		if gEditMode != editArea {
			return 0 // (picking a position takes a double-click)
		}
		gSX, gSY = lparamXY(lp)
		gCX, gCY = gSX, gSY
		gDragging = true
		procSetCapture.Call(hwnd)
		repaint()
		return 0
	case wmMouseMove:
		x, y := lparamXY(lp)
		if gDragging && (x != gCX || y != gCY) {
			// only the box's edges move: just they are drawn again, not the
			// whole screen (nothing else follows the mouse)
			invalidateEdges(gSX, gSY, gCX, gCY)
			gCX, gCY = x, y
			invalidateEdges(gSX, gSY, gCX, gCY)
		} else {
			gCX, gCY = x, y
		}
		return 0
	case wmLButtonUp:
		if gDragging {
			gCX, gCY = lparamXY(lp)
			endEdit(true)
		}
		return 0
	case wmRButtonDown:
		endEdit(false)
		return 0
	case wmKeyDown:
		if wp == vkEscape {
			endEdit(false)
		}
		return 0
	case wmActivateApp:
		if wp != 0 {
			gEverActive = true
		} else if gEverActive && gOv.editing.Load() {
			endEdit(false) // alt-tabbed away
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
}

// statusX and overlayY are where the label or the stats box goes, on the
// screen (overlay.go).
func statusX() int {
	x, _ := overlayPos(gLay, gOvMon.W, gOvMon.H)
	return gOvMon.X + x
}

func overlayY() int {
	_, y := overlayPos(gLay, gOvMon.W, gOvMon.H)
	return gOvMon.Y + y
}

// boxOn: the stats box is shown (else the label is).
func boxOn() bool { return gHwndSx != 0 && gLay.Rows&allStatsRows != 0 }

// Stats box colours: the row names' come from the options (the numbers are
// white, the fps number in its name's colour).
var (
	sxDash = cref(0x7A7A7A)

	sxAmberState = cref(0xFFB000) // TESTING
)

// cref turns 0xRRGGBB into a Windows COLORREF (0x00BBGGRR); it's its own inverse.
func cref(rgb uint32) uint32 { return rgb>>16&0xFF | rgb&0xFF00 | (rgb&0xFF)<<16 }

// placeOverlay shows the stats box (sized for its rows) or, if it's turned
// off, the label, on top and where they go; the other one is hidden. Both
// stay hidden until the first SetArmed.
func placeOverlay() {
	box := boxOn()
	h := statusH
	if box {
		h = statsHeight(gLay.Rows)
	}
	gOv.mu.Lock()
	roi := gOv.roi
	gOv.mu.Unlock()
	sx, sy, fits := overlaySpot(gLay, gOvMon.W, gOvMon.H, h, roi)
	if !fits && gOvShown && !gNoSpotWarned {
		gNoSpotWarned = true
		logMsg(logWarn, "NVIDIA clipping: there's no spot for the stats box clear of the watch area, so it's hidden.")
	}
	x, y := uintptr(gOvMon.X+sx), uintptr(gOvMon.Y+sy)
	if gHwndSt != 0 {
		if box || !gOvShown || !fits {
			procShowWindow.Call(gHwndSt, swHide)
		} else {
			procSetWindowPos.Call(gHwndSt, hwndTopmost, x, y, 0, 0, swpNoSize|swpNoActivate|swpShowWindow)
			procInvalidateRect.Call(gHwndSt, 0, 1)
		}
	}
	if gHwndSx != 0 {
		if !box || !gOvShown || !fits {
			procShowWindow.Call(gHwndSx, swHide)
		} else {
			procSetWindowPos.Call(gHwndSx, hwndTopmost, x, y, statusW, uintptr(statsHeight(gLay.Rows)), swpNoActivate|swpShowWindow)
			procInvalidateRect.Call(gHwndSx, 0, 0)
		}
	}
}

func sxProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		paintStats()
		procBitBlt.Call(hdc, 0, 0, statusW, uintptr(statsHeight(gLay.Rows)), gSxDC, 0, 0, srcCopy)
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
}

// paintStats draws the stats box's rows into gSxDC.
func paintStats() {
	gOv.mu.Lock()
	v := gOv.stats
	gOv.mu.Unlock()
	r := rect{0, 0, statusW, statsH}
	procFillRect.Call(gSxDC, uintptr(unsafe.Pointer(&r)), gBrBlack)
	ms := func(us int) string { return strconv.FormatFloat(float64(us)/1000, 'f', 1, 64) + " ms" }
	rows := [numStatsRows]struct { // in the order of statsRowNames
		lc     uint32
		val    string
		vc     uint32
		always bool // shown while disarmed too
	}{
		{cref(gLay.Colors[0]), strconv.Itoa(v.FPS), cref(gLay.Colors[0]), false}, // the fps number in its name's colour
		{cref(gLay.Colors[1]), ms(v.ProcUs), colWhite, false},
		{cref(gLay.Colors[2]), ms(v.LatUs), colWhite, false},
		{cref(gLay.Colors[3]), strconv.Itoa(v.Shards) + " / " + strconv.Itoa(v.Need), colWhite, false},
		{cref(gLay.Colors[4]), strconv.Itoa(v.Spawns), colWhite, true},
	}
	n := 0 // rows drawn so far
	for i, row := range rows {
		if gLay.Rows&(1<<i) == 0 {
			continue
		}
		if !row.always && !(v.Running && v.Measured) {
			row.val, row.vc = "\u2013", sxDash // en dash: nothing to show (disarmed)
		}
		y := int32(statsPad + n*statsRowH)
		n++
		drawStr(gSxDC, gSxFontL, statsRowNames[i], rect{statsPad + 3, y, statusW / 2, y + statsRowH}, row.lc, dtLeft|dtVCenter|dtSingleLine)
		drawStr(gSxDC, gSxFontV, row.val, rect{statusW / 2, y, statusW - statsPad - 3, y + statsRowH}, row.vc, dtRight|dtVCenter|dtSingleLine)
	}
	// at the bottom, small: ARMED / DISARMED, in the label's colours
	y := int32(statsPad + n*statsRowH + 3)
	rule := rect{statsPad + 3, y, statusW - statsPad - 3, y + 1}
	procFillRect.Call(gSxDC, uintptr(unsafe.Pointer(&rule)), gBrRule)
	state, col := armedState()
	drawStr(gSxDC, gSxFontS, state, rect{0, y + 1, statusW, y + statsFoot - 3}, col, dtCenter|dtVCenter|dtSingleLine)
}

// tickCountdown updates the countdown (20 times a second while it runs);
// the label or the stats box is only redrawn when its text changes.
func tickCountdown() {
	gOv.mu.Lock()
	vk, down, up := gOv.cdKey, gOv.cdDown, gOv.cdUp
	gOv.mu.Unlock()
	text, phase := countdownText(time.Now(), down, up, vk)
	if phase == cdOff && gCdTimer != 0 {
		procKillTimer.Call(0, gCdTimer)
		gCdTimer = 0
	}
	if text == gCdText {
		return
	}
	gCdText, gCdPhase = text, phase
	if boxOn() && gOvShown {
		procInvalidateRect.Call(gHwndSx, 0, 0)
	} else if gHwndSt != 0 && gOvShown {
		procInvalidateRect.Call(gHwndSt, 0, 1)
	}
}

// armedState is what the label or the bottom of the stats box says, and in
// which colour: the countdown to the key press while there is one (white,
// then green while the key is held), else DISARMED (red), ARMED (green), or
// TESTING (amber) when armed in testing mode.
func armedState() (string, uint32) {
	gOv.mu.Lock()
	testing, note := gOv.stats.Testing, gOv.note
	gOv.mu.Unlock()
	switch {
	case gCdPhase == cdWait:
		return gCdText, colWhite
	case gCdPhase == cdHeld:
		return gCdText, colGreen
	case note != "":
		return note, sxAmberState
	case !gArmed:
		return "DISARMED", colRed
	case testing:
		return "TESTING", sxAmberState
	}
	return "ARMED", colGreen
}

// drawStr draws a short string without allocating (all text here is in the
// Basic Multilingual Plane, one UTF-16 unit per character).
func drawStr(hdc, font uintptr, s string, r rect, col uint32, flags uintptr) {
	var buf [32]uint16
	n := 0
	for _, c := range s {
		if n == len(buf) {
			break
		}
		buf[n] = uint16(c)
		n++
	}
	if n == 0 {
		return
	}
	procSelectObject.Call(hdc, font)
	procSetTextColor.Call(hdc, uintptr(col))
	procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&buf[0])), uintptr(n), uintptr(unsafe.Pointer(&r)), flags)
}

func stProc(hwnd, msg, wp, lp uintptr) uintptr {
	if msg == wmPaint {
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		r := rect{0, 0, statusW, statusH}
		procFillRect.Call(hdc, uintptr(unsafe.Pointer(&r)), gBrPanel)
		label, col := armedState()
		u, _ := syscall.UTF16FromString(label)
		procSelectObject.Call(hdc, gStFont)
		procSetBkMode.Call(hdc, 1)
		procSetTextColor.Call(hdc, uintptr(col))
		procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&u[0])), ^uintptr(0), uintptr(unsafe.Pointer(&r)), dtCenter|dtVCenter|dtSingleLine)
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
}

func ovProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case wmEraseBkgnd:
		return 1
	case wmTimer:
		procKillTimer.Call(hwnd, 1)
		gFlash = false
		updateOverlay()
		return 0
	case wmPaint:
		// What needs drawing again (before BeginPaint, which clears it): the
		// whole screen, or while dragging just the edges of the box that moved.
		rgn, _, _ := procCreateRectRgn.Call(0, 0, 0, 0)
		kind := uintptr(0)
		if rgn != 0 {
			kind, _, _ = procGetUpdateRgn.Call(hwnd, rgn, 0)
		}
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		paintOverlay(rgn, kind)
		// (only the part that needs drawing reaches the screen: BeginPaint
		// limits hdc to it)
		procBitBlt.Call(hdc, 0, 0, uintptr(gOvMon.W), uintptr(gOvMon.H), gMemDC, 0, 0, srcCopy)
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if rgn != 0 {
			procDeleteObject.Call(rgn)
		}
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
}

func fill(x0, y0, x1, y1 int, br uintptr) {
	r := rect{int32(x0), int32(y0), int32(x1), int32(y1)}
	procFillRect.Call(gMemDC, uintptr(unsafe.Pointer(&r)), br)
}

// outlineRects are the four strips of a t-pixel frame just outside the
// rectangle [x0,x1) x [y0,y1).
func outlineRects(x0, y0, x1, y1, t int) [4]rect {
	r := func(a, b, c, d int) rect { return rect{int32(a), int32(b), int32(c), int32(d)} }
	return [4]rect{r(x0-t, y0-t, x1+t, y0), r(x0-t, y1, x1+t, y1+t), r(x0-t, y0, x0, y1), r(x1, y0, x1+t, y1)}
}

// outline draws that frame.
func outline(x0, y0, x1, y1, t int, br uintptr) {
	for _, r := range outlineRects(x0, y0, x1, y1, t) {
		procFillRect.Call(gMemDC, uintptr(unsafe.Pointer(&r)), br)
	}
}

// dragFrame is the green box being dragged, from where the drag started
// (sx, sy) to the mouse (cx, cy), as paintOverlay draws it.
func dragFrame(sx, sy, cx, cy int) [4]rect {
	return outlineRects(min(sx, cx), min(sy, cy), max(sx, cx), max(sy, cy), 3)
}

// invalidateEdges marks the dragged box's edges to be drawn again.
func invalidateEdges(sx, sy, cx, cy int) {
	for _, r := range dragFrame(sx, sy, cx, cy) {
		procInvalidateRect.Call(gHwndOv, uintptr(unsafe.Pointer(&r)), 0)
	}
}

func text(s string, x0, y0, x1, y1 int, color uint32) {
	u, _ := syscall.UTF16FromString(s)
	r := rect{int32(x0), int32(y0), int32(x1), int32(y1)}
	procSetTextColor.Call(gMemDC, uintptr(color))
	procDrawTextW.Call(gMemDC, uintptr(unsafe.Pointer(&u[0])), ^uintptr(0), uintptr(unsafe.Pointer(&r)), dtCenter|dtVCenter|dtSingleLine)
}

// paintOverlay draws the overlay into gMemDC. Only the update region rgn
// (kind: GetUpdateRgn's result) is cleared first; the rest of gMemDC isn't
// copied to the screen.
func paintOverlay(rgn, kind uintptr) {
	W, H := gOvMon.W, gOvMon.H
	const simpleRegion = 2 // (or 3, complex: it has something in it)
	if kind >= simpleRegion {
		procFillRgn.Call(gMemDC, rgn, gBrKey)
	} else {
		fill(0, 0, W, H, gBrKey)
	}
	gOv.mu.Lock()
	roi := gOv.roi
	gOv.mu.Unlock()
	rx, ry, rw, rh := roi[0], roi[1], roi[2], roi[3]

	if !gOv.editing.Load() {
		outline(rx, ry, rx+rw, ry+rh, 3, gBrRed)
		ly := ry - 40 // label above the box, or below it if there's no room
		if ly < 0 {
			ly = ry + rh + 3
		}
		fill(rx-3, ly, rx+220, ly+37, gBrPanel)
		text("Watch area", rx-3, ly, rx+220, ly+37, colWhite)
		return
	}
	// editing: just a small "SET WATCH AREA" (or "SET POSITION") box at the
	// top centre, and the box being dragged, in green
	label := "SET WATCH AREA"
	if gEditMode == editPos {
		label = "SET POSITION"
	}
	if gDragging {
		for _, r := range dragFrame(gSX, gSY, gCX, gCY) {
			procFillRect.Call(gMemDC, uintptr(unsafe.Pointer(&r)), gBrGreen)
		}
	}
	const bw, bh = 150, 26
	bx := (W - bw) / 2
	fill(bx, 20, bx+bw, 20+bh, gBrPanel)
	procSelectObject.Call(gMemDC, gFontSmall)
	text(label, bx, 20, bx+bw, 20+bh, colWhite)
	procSelectObject.Call(gMemDC, gFont)
}

var gNoSpotWarned bool

// setOvAffinity hides an overlay window from screen captures (so the
// detector never sees it), unless shown is set or NVIDIA clipping is on:
// NVIDIA Instant Replay's Desktop capture refuses to run while any window is
// hidden from captures ("... is preventing desktop capture").
func setOvAffinity(hwnd uintptr, shown bool) {
	if hwnd == 0 || procSetWindowDisplayAffinity.Find() != nil {
		return
	}
	aff := uintptr(wdaExclude)
	if shown || gLay.NvidiaClip {
		aff = 0 // WDA_NONE
	}
	procSetWindowDisplayAffinity.Call(hwnd, aff)
}

func isVisible(hwnd uintptr) bool {
	v, _, _ := procIsWindowVisible.Call(hwnd)
	return v != 0
}

// setBoxAffinity sets whether the red watch-area box shows in screen
// captures: as "Show area on stream" says. With NVIDIA clipping (and Show
// area on stream off) it's hidden from captures only while it's on screen,
// so it never gets into a clip, and NVIDIA's Desktop capture is blocked at
// most while the box is shown (setting the area, or the box key).
func setBoxAffinity(onScreen bool) {
	if gHwndOv == 0 || procSetWindowDisplayAffinity.Find() != nil {
		return
	}
	aff := uintptr(wdaExclude)
	if gLay.AreaOnStream || (gLay.NvidiaClip && !onScreen) {
		aff = 0 // WDA_NONE
	}
	procSetWindowDisplayAffinity.Call(gHwndOv, aff)
}
