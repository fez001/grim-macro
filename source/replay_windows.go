//go:build windows

package main

// The clip viewer: Replay clip in the main window opens a saved clip
// (.sdclip) and shows it frame by frame, as the detector saw it (its
// half-resolution brightness picture), with the new shards it found marked
// in red and its numbers for each frame underneath (replay.go). A strip
// along the bottom shows every frame: where the spawn started (blue), the
// detection (green) and the frame the clip was saved for (amber); click or
// drag in it to jump. It runs on the main window's thread, in its colours.

import (
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

var (
	procGetOpenFileNameW  = modComdlg.NewProc("GetOpenFileNameW")
	procStretchDIBits     = modGDI.NewProc("StretchDIBits")
	procSetStretchBltMode = modGDI.NewProc("SetStretchBltMode")
	procGetKeyState       = modUser.NewProc("GetKeyState")
)

const (
	wmUIReplay       = wmApp + 23 // a clip has been read and replayed (gReplayDone)
	wmMouseWheel     = 0x020A
	vkSpace          = 0x20
	vkPrior          = 0x21
	vkNext           = 0x22
	vkEnd            = 0x23
	vkHome           = 0x24
	vkLeft           = 0x25
	vkRight          = 0x27
	ofnFileMustExist = 0x1000
	ofnPathMustExist = 0x800
	ofnNoChangeDir   = 0x8
	ofnHideReadOnly  = 0x4
	ofnExplorer      = 0x80000
	colorOnColor     = 3
	viewerTimer      = 1
)

type openFileName struct { // OPENFILENAMEW
	size          uint32
	owner         uintptr
	instance      uintptr
	filter        *uint16
	customFilter  *uint16
	maxCustFilter uint32
	filterIndex   uint32
	file          *uint16
	maxFile       uint32
	fileTitle     *uint16
	maxFileTitle  uint32
	initialDir    *uint16
	title         *uint16
	flags         uint32
	fileOffset    uint16
	fileExtension uint16
	defExt        *uint16
	custData      uintptr
	hook          uintptr
	templateName  *uint16
	reserved      uintptr
	reserved2     uint32
	flagsEx       uint32
}

type bitmapInfo struct { // BITMAPINFOHEADER (+ the unused colour table entry)
	size                   uint32
	width, height          int32
	planes, bitCount       uint16
	compression, sizeImage uint32
	xPerMeter, yPerMeter   int32
	clrUsed, clrImportant  uint32
	colors                 [1]uint32
}

var (
	gViewHwnd   uintptr
	gViewClass  = syscall.StringToUTF16Ptr("SpawnDetectorReplay")
	gReplaySet  atomic.Pointer[ReplaySettings] // what the viewer detects with, if changed since the start
	gViewReg    bool
	gView       *replay
	gViewAt     int    // the frame shown
	gViewPix    []byte // it, as a BGRA picture with the shards marked
	gViewPlay   bool
	gViewDrag   bool    // dragging in the frame strip
	gViewStrip  rect    // where the frame strip is (client pixels)
	gViewDC     uintptr // drawn here, then copied: no flicker
	gViewBmp    uintptr
	gViewW      int32
	gViewH      int32
	gReplayMu   sync.Mutex
	gReplayDone *replay // a replay that's ready (or its error)
	gReplayErr  error
	gReplayBusy bool // one is being read
)

// openReplay asks for a clip, then reads and replays it on a low-priority
// thread of its own (it takes a moment, and must never slow detection down);
// the viewer opens when it's ready (wmUIReplay).
func openReplay() {
	if gReplayBusy {
		setStatus("Still reading the last clip...", true)
		return
	}
	path, ok := pickClipFile()
	if !ok {
		return
	}
	gReplayBusy = true
	setStatus("Reading "+filepath.Base(path)+"...", true)
	rs := gStartInfo.Replay
	if p := gReplaySet.Load(); p != nil {
		rs = *p // (Swatch custom changed since the start)
	}
	go func() {
		lowPriority()
		var r *replay
		var err error
		defer func() {
			if p := recover(); p != nil { // (a damaged file must never take the detector down)
				r, err = nil, fmt.Errorf("the file is damaged (%v)", p)
			}
			gReplayMu.Lock()
			gReplayDone, gReplayErr = r, err
			gReplayMu.Unlock()
			procPostMessageW.Call(gSetHwnd, wmUIReplay, 0, 0)
		}()
		r, err = replayClip(path, rs)
	}()
}

// replayReady shows a clip that has been read (on the window's thread).
func replayReady() {
	gReplayMu.Lock()
	r, err := gReplayDone, gReplayErr
	gReplayDone, gReplayErr = nil, nil
	gReplayMu.Unlock()
	gReplayBusy = false
	if err != nil {
		setStatus("Could not replay that clip: "+err.Error(), false)
		return
	}
	if r == nil {
		return
	}
	setStatus(r.name+": "+r.summary(), true)
	showReplay(r)
}

// pickClipFile is Windows' open-file dialog, in the clips folder.
func pickClipFile() (string, bool) {
	buf := make([]uint16, 1024)
	filter := utf16z("Spawn Detector clips (*.sdclip)", "*.sdclip", "All files", "*.*")
	dir, _ := syscall.UTF16PtrFromString(filepath.Join(gSetDir, "clips"))
	title, _ := syscall.UTF16PtrFromString("Replay a clip")
	ofn := openFileName{owner: gSetHwnd, filter: &filter[0], filterIndex: 1, file: &buf[0], maxFile: uint32(len(buf)),
		initialDir: dir, title: title, flags: ofnFileMustExist | ofnPathMustExist | ofnNoChangeDir | ofnHideReadOnly | ofnExplorer}
	ofn.size = uint32(unsafe.Sizeof(ofn))
	if r, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn))); r == 0 {
		return "", false
	}
	return syscall.UTF16ToString(buf), true
}

// utf16z is strings one after another, each ended by a 0, and a 0 after them
// all (the file dialog's list of file types).
func utf16z(ss ...string) []uint16 {
	var out []uint16
	for _, s := range ss {
		u, _ := syscall.UTF16FromString(s)
		out = append(out, u...)
	}
	return append(out, 0)
}

// showReplay opens the viewer on r (or shows r in the one that's open).
func showReplay(r *replay) {
	inst, _, _ := procGetModuleHandleW.Call(0)
	if !gViewReg {
		arrow, _, _ := procLoadCursorW.Call(0, idcArrow)
		wc := wndClassEx{cbSize: uint32(unsafe.Sizeof(wndClassEx{})), wndProc: syscall.NewCallback(viewProc),
			instance: inst, icon: appIcon(inst, false), iconSm: appIcon(inst, true), cursor: arrow, className: gViewClass}
		if a, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); a == 0 {
			setStatus("Could not open the clip viewer.", false)
			return
		}
		gViewReg = true
	}
	stopPlay()
	gView, gViewPix = r, make([]byte, r.w*r.h*4)
	gViewAt = r.trig
	if r.start >= 0 {
		gViewAt = r.start // where it's most interesting: the spawn's first frame
	}
	title, _ := syscall.UTF16PtrFromString("Replay - " + r.name)
	if gViewHwnd == 0 {
		// The picture as big as fits in 1280 x 800 (at 100% scaling), with the
		// strip and the text under it. A big watch area (a wide clip) used to
		// open at 1x and look tiny next to a small one shown at 2x or 3x.
		z := viewZoom(sc(1280), sc(800), r.w, r.h)
		cw, ch := int32(max(int(float64(r.w)*z), sc(560))+2*sc(10)), int32(int(float64(r.h)*z)+viewPanelH()+sc(10))
		wr := rect{0, 0, cw, ch}
		procAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&wr)), settingsStyle, 0, 0)
		gViewHwnd, _, _ = procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(gViewClass)), uintptr(unsafe.Pointer(title)),
			settingsStyle, cwUseDefault, cwUseDefault, uintptr(wr.right-wr.left), uintptr(wr.bottom-wr.top), gSetHwnd, 0, inst, 0)
		if gViewHwnd == 0 {
			setStatus("Could not open the clip viewer.", false)
			return
		}
		darkTitleBar(gViewHwnd, !gPal.Light)
		setCaptured(gViewHwnd, gOptsNow.OnStream || gOptsNow.NvidiaClip)
		procShowWindow.Call(gViewHwnd, swShowNormal)
	} else {
		procSetWindowTextW.Call(gViewHwnd, uintptr(unsafe.Pointer(title)))
		procShowWindow.Call(gViewHwnd, swShowNormal)
		procSetForegroundWindow.Call(gViewHwnd)
	}
	viewFrame(gViewAt)
}

// viewPanelH is the room under the picture: the strip and four lines.
func viewPanelH() int { return sc(10 + 18 + 8 + 4*19 + 6) }

// viewFrame shows frame i.
func viewFrame(i int) {
	r := gView
	if r == nil || gViewHwnd == 0 {
		return
	}
	i = min(max(i, 0), len(r.frames)-1)
	gViewAt = i
	px, out := r.pix[i], gViewPix
	for k, v := range px {
		out[4*k], out[4*k+1], out[4*k+2], out[4*k+3] = v, v, v, 255
	}
	for _, k := range r.frames[i].flags {
		out[4*k], out[4*k+1], out[4*k+2] = 40, 40, 255 // new shards: red
	}
	procInvalidateRect.Call(gViewHwnd, 0, 0)
}

func stopPlay() {
	if gViewPlay && gViewHwnd != 0 {
		procKillTimer.Call(gViewHwnd, viewerTimer)
	}
	gViewPlay = false
}

// playNext shows the next frame, at the speed it was recorded.
func playNext() {
	r := gView
	if r == nil || gViewAt >= len(r.frames)-1 {
		stopPlay()
		procInvalidateRect.Call(gViewHwnd, 0, 0)
		return
	}
	viewFrame(gViewAt + 1)
	if gViewAt < len(r.frames)-1 {
		dt := r.frames[gViewAt+1].t - r.frames[gViewAt].t
		procSetTimer.Call(gViewHwnd, viewerTimer, uintptr(min(max(dt, 10), 250)), 0)
	}
}

// stripFrame is the frame under x in the strip.
func stripFrame(x int32) int {
	n := int32(len(gView.frames))
	w := max(gViewStrip.right-gViewStrip.left, 1)
	return int(min(max((x-gViewStrip.left)*n/w, 0), n-1))
}

func viewProc(hwnd, msg, wp, lp uintptr) uintptr {
	streamMsg(hwnd, msg, wp, lp)
	switch msg {
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		paintViewer(hwnd, hdc)
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmSize:
		procInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmKeyDown:
		if gView == nil {
			return 0
		}
		step := 1
		if s, _, _ := procGetKeyState.Call(vkShift); int16(s) < 0 {
			step = 10
		}
		switch wp {
		case vkLeft:
			stopPlay()
			viewFrame(gViewAt - step)
		case vkRight:
			stopPlay()
			viewFrame(gViewAt + step)
		case vkPrior:
			stopPlay()
			viewFrame(gViewAt - 10)
		case vkNext:
			stopPlay()
			viewFrame(gViewAt + 10)
		case vkHome:
			stopPlay()
			viewFrame(0)
		case vkEnd:
			stopPlay()
			viewFrame(len(gView.frames) - 1)
		case 'S':
			if gView.start >= 0 {
				stopPlay()
				viewFrame(gView.start)
			}
		case 'D':
			if gView.fired >= 0 {
				stopPlay()
				viewFrame(gView.fired)
			}
		case vkSpace:
			if gViewPlay {
				stopPlay()
				procInvalidateRect.Call(hwnd, 0, 0)
			} else {
				if gViewAt >= len(gView.frames)-1 {
					viewFrame(0)
				}
				gViewPlay = true
				playNext()
			}
		case vkEscape:
			procDestroyWindow.Call(hwnd)
		}
		return 0
	case wmTimer:
		if wp == viewerTimer {
			procKillTimer.Call(hwnd, viewerTimer)
			if gViewPlay {
				playNext()
			}
		}
		return 0
	case wmMouseWheel:
		if gView != nil {
			stopPlay()
			if int16(wp>>16) < 0 {
				viewFrame(gViewAt + 1)
			} else {
				viewFrame(gViewAt - 1)
			}
		}
		return 0
	case wmLButtonDown:
		x, y := lparamXY(lp)
		if gView != nil && int32(y) >= gViewStrip.top && int32(y) < gViewStrip.bottom &&
			int32(x) >= gViewStrip.left && int32(x) < gViewStrip.right {
			stopPlay()
			gViewDrag = true
			procSetCapture.Call(hwnd)
			viewFrame(stripFrame(int32(x)))
		}
		return 0
	case wmMouseMove:
		if gViewDrag && gView != nil {
			x, _ := lparamXY(lp)
			if f := stripFrame(int32(x)); f != gViewAt {
				viewFrame(f)
			}
		}
		return 0
	case wmLButtonUp:
		if gViewDrag {
			gViewDrag = false
			procReleaseCapture.Call()
		}
		return 0
	case wmActivate:
		on := wp&0xffff != 0 && wp>>16 == 0
		windowActive(on)
	case wmDestroy:
		stopPlay()
		gViewHwnd, gView, gViewPix = 0, nil, nil
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
}

// viewBuffer is the off-screen picture the viewer is drawn in.
func viewBuffer(hdc uintptr, w, h int32) uintptr {
	if gViewDC == 0 {
		gViewDC, _, _ = procCreateCompatibleDC.Call(hdc)
		if gViewDC == 0 {
			return 0
		}
		procSetBkMode.Call(gViewDC, 1)
	}
	if gViewBmp == 0 || w != gViewW || h != gViewH {
		bmp, _, _ := procCreateCompatibleBitmap.Call(hdc, uintptr(max(w, 1)), uintptr(max(h, 1)))
		if bmp == 0 {
			return 0
		}
		procSelectObject.Call(gViewDC, bmp)
		if gViewBmp != 0 {
			procDeleteObject.Call(gViewBmp)
		}
		gViewBmp, gViewW, gViewH = bmp, w, h
	}
	return gViewDC
}

// paintViewer draws the frame, the strip of frames and the numbers.
func paintViewer(hwnd, hdc uintptr) {
	var cr rect
	procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr)))
	mdc := viewBuffer(hdc, cr.right, cr.bottom)
	r := gView
	if mdc == 0 || r == nil {
		fillRect(hdc, cr, gBrBg)
		return
	}
	fillRect(mdc, cr, gBrBg)
	m := int32(sc(10))
	f := r.frames[gViewAt]

	// the picture, as big as fits, a whole number of times its size if it
	// can be (the pixels stay sharp)
	aw, ah := cr.right-2*m, cr.bottom-int32(viewPanelH())-m
	if aw > 0 && ah > 0 {
		z := viewZoom(int(aw), int(ah), r.w, r.h)
		dw, dh := int32(float64(r.w)*z), int32(float64(r.h)*z)
		x, y := m+(aw-dw)/2, m+(ah-dh)/2
		frame := gBrFrame // a coloured edge on the frames that matter
		switch {
		case f.fired:
			frame = brush(cref(gPal.Good))
		case gViewAt == r.start:
			frame = brush(cref(gPal.Accent))
		}
		edge := int32(max(sc(2), 1))
		fillRect(mdc, rect{x - edge, y - edge, x + dw + edge, y + dh + edge}, frame)
		if frame != gBrFrame {
			procDeleteObject.Call(frame)
		}
		bi := bitmapInfo{size: 40, width: int32(r.w), height: -int32(r.h), planes: 1, bitCount: 32}
		procSetStretchBltMode.Call(mdc, colorOnColor)
		procStretchDIBits.Call(mdc, uintptr(x), uintptr(y), uintptr(dw), uintptr(dh), 0, 0, uintptr(r.w), uintptr(r.h),
			uintptr(unsafe.Pointer(&gViewPix[0])), uintptr(unsafe.Pointer(&bi)), 0, srcCopy)
	}

	// the strip: every frame, the marked ones in colour, this one in the text colour
	top := cr.bottom - int32(viewPanelH()) + m/2
	gViewStrip = rect{m, top, cr.right - m, top + int32(sc(18))}
	s := gViewStrip
	fillRect(mdc, s, gBrBox)
	n := int32(len(r.frames))
	w := s.right - s.left
	cell := func(i int, br uintptr, inset int32) {
		x0 := s.left + int32(i)*w/n
		x1 := max(s.left+int32(i+1)*w/n, x0+2)
		fillRect(mdc, rect{x0, s.top + inset, x1, s.bottom - inset}, br)
	}
	for i, fr := range r.frames {
		if fr.same {
			continue
		}
		if fr.res.Blobs > 0 { // some new shards: a faint mark
			cell(i, gBrBoxOff, int32(sc(6)))
		}
	}
	marks := []struct {
		i   int
		col uint32
	}{{r.trig, gPal.Warn}, {r.start, gPal.Accent}, {r.fired, gPal.Good}}
	for _, mk := range marks {
		if mk.i >= 0 {
			b := brush(cref(mk.col))
			cell(mk.i, b, 0)
			procDeleteObject.Call(b)
		}
	}
	cur := brush(cref(gPal.Text))
	cell(gViewAt, cur, 0)
	procDeleteObject.Call(cur)
	frameRect(mdc, s, gBrBorder)

	// the text: this frame, its numbers, the clip, the keys
	y := s.bottom + int32(sc(8))
	line := func(t string, col uint32, font uintptr) {
		drawText(mdc, t, rect{m, y, cr.right - m, y + int32(sc(19))}, cref(col), font, dtSingleLine|dtVCenter|dtLeft|dtEndEllipsis)
		y += int32(sc(19))
	}
	head, nums := r.frameText(gViewAt)
	headCol := gPal.Text
	switch {
	case f.fired:
		headCol = gPal.Good
	case gViewAt == r.start:
		headCol = gPal.Accent
	}
	line(head, headCol, gSetBold)
	line(nums, gPal.Text, gSetFont)
	line(r.summary(), gPal.TextOff, gSetFont)
	keys := "Left / Right: a frame (Shift: 10)   Home / End   Space: play   S: spawn start   D: detection   Esc: close"
	if gViewPlay {
		keys = "Playing at the recorded speed - Space stops"
	}
	line(keys, gPal.TextOff, gSetFont)

	procBitBlt.Call(hdc, 0, 0, uintptr(cr.right), uintptr(cr.bottom), mdc, 0, 0, srcCopy)
}
