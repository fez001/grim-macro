//go:build windows

package main

// "Show on stream": the main window (and the clip
// viewer) can be seen by screen captures - OBS Window Capture, Discord,
// Display Capture - like any other window, focused or not. Off, they're
// hidden from captures (as before), so the detector never sees them.
//
// The detector captures the screen the same way, so with it on, a window
// of the program's in front of the game over the watch area is what the
// detector sees there. While that's so (WindowFromPoint at a grid of points
// where they overlap finds it on top), the window is "covering" the area:
// the detection loop lets nothing there count, and starts afresh once the
// game is back in front (main_windows.go). A window about to come to the
// front, move or grow there counts as covering before it does; whether it
// still is gets checked as it moves, is activated or not, and 10 times a
// second. The in-game overlay (red box, stats box) is always hidden from
// captures.

import "unsafe"

const (
	wmWindowPosChanging = 0x0046
	wmWindowPosChanged  = 0x0047
	wmUIArea            = wmApp + 24 // the watch area moved
	streamTimer         = 0x5D       // the main window's 10-times-a-second check
	gaRoot              = 2
)

var (
	procWindowFromPoint = modUser.NewProc("WindowFromPoint")
	procGetAncestor     = modUser.NewProc("GetAncestor")
	procIsWindowVisible = modUser.NewProc("IsWindowVisible")
)

type windowPos struct { // WINDOWPOS
	hwnd, after  uintptr
	x, y, cx, cy int32
	flags        uint32
}

var (
	gCaptured    = map[uintptr]bool{} // windows screen captures can see (else they're hidden)
	gStreamTimer bool
	gCoverWarned bool // said once that detection pauses while a window covers the area
)

// AreaChanged tells the main window where the watch area is now (monitor
// pixels; from the detection loop).
func (u *SettingsUI) AreaChanged(x, y, w, h int) {
	u.mu.Lock()
	u.area = [4]int{x, y, w, h}
	u.mu.Unlock()
	procPostMessageW.Call(gSetHwnd, wmUIArea, 0, 0)
}

// Covered reports that one of the program's windows is in front of the game
// over the watch area, seen by the detector there (from the detection loop).
func (u *SettingsUI) Covered() bool { return u.covered.Load() }

// watchArea is the watch area in screen pixels (false: not known).
func watchArea() ([4]int, bool) {
	if gSet == nil || gScreen.Watching >= len(gScreen.Mons) {
		return [4]int{}, false
	}
	gSet.mu.Lock()
	r := gSet.area
	gSet.mu.Unlock()
	m := gScreen.Mons[gScreen.Watching]
	return [4]int{m.X + r[0], m.Y + r[1], r[2], r[3]}, true
}

func windowRect(hwnd uintptr) [4]int {
	var wr rect
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr)))
	return [4]int{int(wr.left), int(wr.top), int(wr.right - wr.left), int(wr.bottom - wr.top)}
}

// inFrontOfArea reports that hwnd shows on screen over the watch area:
// it's visible, overlaps it, and is what's on top at one of the points
// there. (Area not known: assumed so.)
func inFrontOfArea(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	if v, _, _ := procIsWindowVisible.Call(hwnd); v == 0 {
		return false
	}
	if r, _, _ := procIsIconic.Call(hwnd); r != 0 {
		return false
	}
	area, ok := watchArea()
	if !ok {
		return true
	}
	over, ok := areaOverlap(windowRect(hwnd), area)
	if !ok {
		return false
	}
	for _, p := range samplePoints(over, 5) {
		pt := uintptr(uint32(int32(p[0]))) | uintptr(uint32(int32(p[1])))<<32 // POINT, passed by value
		h, _, _ := procWindowFromPoint.Call(pt)
		if h == 0 {
			continue
		}
		if root, _, _ := procGetAncestor.Call(h, gaRoot); root == hwnd || h == hwnd {
			return true
		}
	}
	return false
}

// setCaptured shows hwnd to screen captures (on) or hides it from them.
func setCaptured(hwnd uintptr, on bool) {
	if hwnd == 0 {
		return
	}
	if was, known := gCaptured[hwnd]; known && was == on {
		return
	}
	gCaptured[hwnd] = on
	if procSetWindowDisplayAffinity.Find() != nil {
		return // (before Windows 10 2004: always captured, as before)
	}
	aff := uintptr(wdaExclude)
	if on {
		aff = 0 // WDA_NONE
	}
	procSetWindowDisplayAffinity.Call(hwnd, aff)
}

// setCovered tells the detection loop whether a window covers the area.
func setCovered(on bool) {
	if gSet == nil {
		return
	}
	gSet.covered.Store(on)
	if on && !gCoverWarned {
		gCoverWarned = true
		logMsg(logDim, "Show on stream: while a window of the detector's is in front of the game over the watch area, the detector sees that window there, so nothing there counts until the game is back in front (click into the game before the spawn).")
	}
}

// checkCovered works out whether any of the program's windows covers the area.
func checkCovered() {
	c := false
	if gOptsNow.OnStream || gOptsNow.NvidiaClip {
		for _, h := range []uintptr{gSetHwnd, gViewHwnd} {
			c = c || inFrontOfArea(h)
		}
	}
	setCovered(c)
}

// streamAll shows the program's windows to captures or hides them, as
// "Show on stream" says, and checks whether they cover the area (10 times
// a second while it's on).
func streamAll() {
	for _, h := range []uintptr{gSetHwnd, gViewHwnd} {
		setCaptured(h, gOptsNow.OnStream || gOptsNow.NvidiaClip)
	}
	checkCovered()
	if on := gOptsNow.OnStream || gOptsNow.NvidiaClip; on != gStreamTimer && gSetHwnd != 0 {
		gStreamTimer = on
		if on {
			procSetTimer.Call(gSetHwnd, streamTimer, 100, 0)
		} else {
			procKillTimer.Call(gSetHwnd, streamTimer)
		}
	}
}

// streamMoving (WM_WINDOWPOSCHANGING): a captured window about to come to
// the front, or to move or grow, over the watch area covers it from now
// (checked again once it's done).
func streamMoving(hwnd, lp uintptr) {
	if !gCaptured[hwnd] {
		return
	}
	wp := (*windowPos)(lparamPtr(lp))
	area, ok := watchArea()
	r := windowRect(hwnd)
	if wp.flags&swpNoMove == 0 {
		r[0], r[1] = int(wp.x), int(wp.y)
	}
	if wp.flags&swpNoSize == 0 {
		r[2], r[3] = int(wp.cx), int(wp.cy)
	}
	if _, over := areaOverlap(r, area); over || !ok {
		setCovered(true)
	}
}

// streamMsg handles the messages "Show on stream" needs in each of the
// program's windows; the window procedure then goes on as usual.
func streamMsg(hwnd, msg, wp, lp uintptr) {
	switch msg {
	case wmWindowPosChanging:
		streamMoving(hwnd, lp)
	case wmWindowPosChanged, wmActivate:
		if gCaptured[hwnd] {
			checkCovered()
		}
	case wmTimer:
		if hwnd == gSetHwnd && wp == streamTimer {
			checkCovered()
		}
	case wmDestroy:
		delete(gCaptured, hwnd)
	}
}
