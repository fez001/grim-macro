package main

// Main window layout, in pixels at 100% Windows scaling (96 DPI); the window
// scales it to the monitor's DPI. This is its smallest size: made bigger,
// the right-hand column grows with it (the activity list most). Plain data
// so it can be tested.
//
// Far left: the page buttons (Main, Tuning). Main page, left: the settings
// (hotkeys, key press, saving and window). Right: the in-game overlay
// settings, then the activity list (everything the console used to show)
// under a live status line. Tuning page: measuring this setup against the
// reference, and the brightness match (tune_windows.go).

type ctlKind int

const (
	kGroup ctlKind = iota
	kLabel
	kHotkey
	kCheck
	kEdit
	kButton
	kDefButton
	kNote
	kStatus
	kSwatch // a colour: click to pick another
	kStrip  // live status line: armed, detections, fps
	kLog    // the activity list
	kRadio  // one of a set of choices
	kDrop   // a drop-down: shows the choice, click for a menu of the others
	kTab    // a page button on the left (Main, Tuning): the chosen one is filled
	kReport // read-only text box (the Tuning tab's measurement), can be copied
	kHint   // a note at the right of a card's title row, right-aligned
)

// The pages of the main window, picked with the tab buttons on the left.
const (
	pageAll  = 0 // the tab buttons and the status line: always shown
	pageMain = 1 // everything that was there before the Tuning tab
	pageTune = 2
)

type ctlSpec struct {
	id         int
	kind       ctlKind
	text       string
	x, y, w, h int
	grow       uint8 // what it does when the window is made bigger
	page       int   // which page it's on (pageAll: every page)
}

const (
	growW = 1 << iota // as much wider as the window
	growH             // as much taller
	moveY             // moves down as much
	moveX             // moves right as much
)

// growRect is a control's rectangle in a window dx wider and dy taller
// than its smallest size (any units, as long as they're the same).
func growRect(g uint8, x, y, w, h, dx, dy int) (int, int, int, int) {
	if g&growW != 0 {
		w += dx
	}
	if g&growH != 0 {
		h += dy
	}
	if g&moveY != 0 {
		y += dy
	}
	if g&moveX != 0 {
		x += dx
	}
	return x, y, w, h
}

const (
	idSave     = 1 // IDOK: Enter also saves
	idCancel   = 2 // IDCANCEL (Esc): ignored
	idHKCheck  = 101
	idHKKey    = 111
	idPressOn  = 120
	idPressKey = 121
	idDelay    = 122
	idHold     = 123
	idMon      = 125 // the monitor watched (drop-down, next to Save)
	idDefaults = 130
	idStatus   = 140
	idSnaps    = 150
	idClips    = 151
	idStatsBox = 152
	idConsole  = 153
	idTextCol  = 154
	idBackCol  = 155
	idStream   = 156 // this window shows on stream too
	idSwatch   = 157 // Swatch custom detection settings (applies at once)
	idAreaStrm = 158 // the watch-area box shows on stream too
	idNvidia   = 159 // NVIDIA clipping: no window hidden from captures
	idStrip    = 160
	idLog      = 161
	idOpenDir  = 163
	idReplay   = 164 // replay a saved clip
	idPosCtr   = 165 // overlay position: top centre
	idPosRight = 166 // ... top right
	idPosPick  = 167 // ... custom: double-click a spot in game
	idRow      = 170 // stats box rows: idRow + i for statsRowNames[i]
	idRowCol   = 180 // ... and their colours: idRowCol + i
	idResAuto  = 191 // resolution of the detection settings in use: auto
	idRes1080  = 192 // ... 1080p
	idRes1440  = 193 // ... 1440p
	idShowBox  = 195 // show or hide the watch-area box in game
	idTabMain  = 196 // the page buttons on the left
	idTabTune  = 197
	idLabel    = 200 // labels, notes and groups: no ID needed, just unique

	// the Tuning tab
	idTuneRecent  = 400 // measure the newest clips
	idTuneClip    = 401 // measure clips picked in a file dialog
	idTuneReport  = 402 // what the measurement found
	idTuneOn      = 403 // brightness match on (the profile in use), saved at once
	idTuneProfile = 404 // which ini it's for
	idTuneState   = 405 // the saved match, in words
	idTuneUse     = 406 // save the last measurement as the match, and turn it on
	idTuneClear   = 407 // forget the saved match
	idTuneStart   = 408 // Start tuning (in-game sample, then the clip pack)
	idTuneQuick   = 409 // Quick re-check
	idTuneReset   = 410 // Reset to tuned
	idTunedOn     = 411 // use the tuned profile
	idTuneRun     = 412 // the tuned profile's state, the sample's and tuning's progress
)

// tabW is the width of the page buttons' column on the left; the pages
// start right of it.
const tabW = 88

// Everything sits on a 4 px grid: 12 between cards and around the window,
// 16 inside a card, a title row at the top of each card (painted, 24 tall)
// with its contents 40 below the card's top, and rows 24 tall, 28 apart.
const settingsW, settingsH = 840, 660

// The option checkboxes (not the stats box rows), in order.
var optionChecks = []int{idSnaps, idClips, idConsole, idStatsBox, idStream, idAreaStrm, idNvidia}

// cardTop is how far below a card's top its contents start (under the title).
const cardTop = 40

func settingsLayout() []ctlSpec {
	const (
		m     = 12 // around the window and between cards
		pad   = 16 // inside a card
		gx    = 0  // left column (x counts from the page buttons' right edge)
		gw    = 320
		lx    = gx + pad // labels
		lw    = 136
		kx    = 156 // key boxes / number boxes
		kw    = 92
		cx    = 256 // "On" checkboxes
		cw    = 48
		rowH  = 24
		step  = 28
		g1y   = m
		g1h   = cardTop + 5*step - 4 + 12
		g2y   = g1y + g1h + m
		g2h   = cardTop + 4*step - 4 + 8 + 16 + 12
		g3y   = g2y + g2h + m
		g3h   = cardTop + 4*step - 4 + 12
		btnY  = g3y + g3h + m
		btnH  = 28
		statY = btnY + btnH + 8
		statH = 32
		rx    = gx + gw + m               // right column
		rw    = settingsW - tabW - m - rx // (x moves right of the page buttons)
		ix    = rx + pad                  // inside the right cards
		iw    = rw - 2*pad
	)
	var c []ctlSpec
	lbl := idLabel
	page := pageAll
	add := func(id int, k ctlKind, text string, x, y, w, h int) {
		if id == 0 {
			id = lbl
			lbl++
		}
		if page != pageAll {
			x += tabW // (right of the page buttons)
		}
		c = append(c, ctlSpec{id, k, text, x, y, w, h, 0, page})
	}

	add(idTabMain, kTab, "Main", m, m, tabW-2*m, 32)
	add(idTabTune, kTab, "Tuning", m, m+36, tabW-2*m, 32)
	page = pageMain
	grows := func(g uint8) { c[len(c)-1].grow = g } // for the control just added

	add(0, kGroup, "Hotkeys", gx, g1y, gw, g1h)
	add(0, kHint, "Click a box, then press a key", gx+120, g1y+12, gw-120-pad, rowH)
	for i, h := range hotkeyInfo {
		y := g1y + cardTop + i*step
		add(0, kLabel, h.label, lx, y, lw, rowH)
		add(idHKKey+i, kHotkey, "", kx, y, kw, rowH)
		add(idHKCheck+i, kCheck, "On", cx, y, cw, rowH)
	}

	add(0, kGroup, "Key press after a detection", gx, g2y, gw, g2h)
	add(idPressOn, kCheck, "Hold a key after each detection", lx, g2y+cardTop, gw-2*pad, rowH)
	const pw = 72 // (narrower than the hotkey boxes: room for the timings note)
	add(0, kLabel, "Key to hold", lx, g2y+cardTop+step, lw, rowH)
	add(idPressKey, kHotkey, "", kx, g2y+cardTop+step, pw, rowH)
	add(0, kNote, "NA  14.470\nEU  14.445", kx+pw+8, g2y+cardTop+step-4, gx+gw-pad-(kx+pw+8), 32)
	add(0, kLabel, "Delay (seconds)", lx, g2y+cardTop+2*step, lw, rowH)
	add(idDelay, kEdit, "", kx, g2y+cardTop+2*step, pw, rowH)
	add(0, kLabel, "Hold for (seconds)", lx, g2y+cardTop+3*step, lw, rowH)
	add(idHold, kEdit, "", kx, g2y+cardTop+3*step, pw, rowH)
	add(0, kNote, "Delay counts from the spawn's first frame", lx, g2y+cardTop+4*step+4, gw-2*pad, 16)

	add(0, kGroup, "Saving and window", gx, g3y, gw, g3h)
	const c2 = lx + 140 // second column of checkboxes
	add(idSnaps, kCheck, "Save snapshots", lx, g3y+cardTop, 136, rowH)
	add(idNvidia, kCheck, "NVIDIA clipping", c2, g3y+cardTop, gx+gw-pad-c2, rowH)
	add(idClips, kCheck, "Save clips", lx, g3y+cardTop+step, 136, rowH)
	add(idConsole, kCheck, "Show console window", c2, g3y+cardTop+step, gx+gw-pad-c2, rowH)
	add(idStream, kCheck, "Show on stream", lx, g3y+cardTop+2*step, 136, rowH)
	add(idAreaStrm, kCheck, "Show area on stream", c2, g3y+cardTop+2*step, gx+gw-pad-c2, rowH)
	add(0, kLabel, "Text", lx, g3y+cardTop+3*step, 36, rowH)
	add(idTextCol, kSwatch, "", lx+40, g3y+cardTop+3*step, 76, rowH)
	add(0, kLabel, "Background", c2, g3y+cardTop+3*step, 76, rowH)
	add(idBackCol, kSwatch, "", c2+80, g3y+cardTop+3*step, gx+gw-pad-(c2+80), rowH)

	add(idSave, kDefButton, "Save", gx, btnY, 88, btnH)
	add(idDefaults, kButton, "Defaults", gx+96, btnY, 88, btnH)
	add(idMon, kDrop, "Monitor", gx+192, btnY, gw-192, btnH)
	page = pageAll // (the status line shows on every page)
	add(idStatus, kStatus, "", tabW+gx+4, statY, gw-4, statH)
	page = pageMain

	add(0, kGroup, "In-game overlay", rx, g1y, rw, cardTop+3*step+16+8+16+12)
	grows(growW)
	oy := g1y + cardTop
	add(0, kLabel, "Position", ix, oy, 64, rowH)
	add(idPosCtr, kRadio, "Top center", ix+68, oy, 100, rowH)
	add(idPosRight, kRadio, "Top right", ix+172, oy, 92, rowH)
	add(idPosPick, kRadio, "Custom", ix+268, oy, 80, rowH)
	add(idStatsBox, kCheck, "Stats box, with ARMED / DISARMED under it", ix, oy+step, iw, rowH)
	x := ix // the rows, under it, each with its colour: a small square under its name
	for i, n := range statsRowNames {
		w := []int{46, 58, 80, 76, 78}[i]
		add(idRow+i, kCheck, n, x, oy+2*step, w, rowH)
		add(idRowCol+i, kSwatch, "", x+24, oy+2*step+rowH+2, 12, 12)
		x += w + 8
	}
	add(0, kNote, "Custom: double-click in game. Click a colour to change it", ix, oy+3*step+16+8, iw, 16)
	grows(growW)

	const dy = g1y + cardTop + 3*step + 16 + 8 + 16 + 12 + m // detection settings
	add(0, kGroup, "Detection settings", rx, dy, rw, cardTop+2*step-4+12)
	grows(growW)
	add(idSwatch, kCheck, "Swatch custom", ix, dy+cardTop, 128, rowH)
	add(0, kNote, "For a faint, washed-out picture", ix+132, dy+cardTop+4, iw-132, 16)
	grows(growW)
	// the resolution the settings in use are sized for (detector.ini's, or
	// with Swatch custom on, detector_swatch.ini's)
	add(0, kLabel, "Resolution", ix, dy+cardTop+step, 72, rowH)
	add(idResAuto, kRadio, "Auto", ix+76, dy+cardTop+step, 64, rowH)
	add(idRes1080, kRadio, "1080p", ix+144, dy+cardTop+step, 68, rowH)
	add(idRes1440, kRadio, "1440p", ix+216, dy+cardTop+step, 68, rowH)

	const ay = dy + cardTop + 2*step - 4 + 12 + m // activity
	add(0, kGroup, "Activity", rx, ay, rw, statY+statH-ay)
	grows(growW | growH)
	// its buttons on the title row, at the right
	const bw = 88
	add(idOpenDir, kButton, "Open folder", rx+rw-pad-3*bw-16, ay+10, bw, rowH+4)
	grows(moveX)
	add(idReplay, kButton, "Replay clip", rx+rw-pad-2*bw-8, ay+10, bw, rowH+4)
	grows(moveX)
	add(idShowBox, kButton, "Show box", rx+rw-pad-bw, ay+10, bw, rowH+4)
	grows(moveX)
	add(idStrip, kStrip, "", ix, ay+cardTop+4, iw, 56)
	grows(growW)
	add(idLog, kLog, "", ix, ay+cardTop+4+56+8, iw, statY+statH-pad-(ay+cardTop+4+56+8))
	grows(growW | growH)

	// The Tuning tab: measure this setup against the reference, and the
	// brightness match.
	page = pageTune
	const (
		tw   = settingsW - tabW - m // the page's width
		tiw  = tw - 2*pad
		tEnd = statY - m // (the status line is under the cards)
		t0y  = m
		t0h  = 220
		t1y  = t0y + t0h + m
		t1h  = 160
		t2y  = t1y + t1h + m
		t2h  = tEnd - t2y
	)
	add(0, kGroup, "Tune this PC", gx, t0y, tw, t0h)
	grows(growW)
	add(0, kNote, "Tunes the detection for this PC on Hollow's clip pack, so it detects like his setup. A 10 s sample in game, then up to about 45 minutes of replays (detection keeps working meanwhile).", lx, t0y+cardTop, tiw, 32)
	grows(growW)
	add(idTuneStart, kDefButton, "Start tuning", lx, t0y+cardTop+40, 112, 28)
	add(idTuneQuick, kButton, "Quick re-check", lx+120, t0y+cardTop+40, 120, 28)
	add(idTuneReset, kButton, "Reset to tuned", lx+248, t0y+cardTop+40, 120, 28)
	add(idTunedOn, kCheck, "Use the tuned profile", lx+384, t0y+cardTop+42, 180, rowH)
	add(idTuneRun, kReport, "", lx, t0y+cardTop+80, tiw, t0h-cardTop-80-pad)
	grows(growW)
	add(0, kGroup, "Measure this setup", gx, t1y, tw, t1h)
	grows(growW)
	add(0, kNote, "Compares your saved clips (Save clips on) with the reference: brightness, frame rate, watch area.", lx, t1y+cardTop, tiw, 16)
	grows(growW)
	add(idTuneRecent, kButton, "Measure last 10 clips", lx, t1y+cardTop+24, 160, 28)
	add(idTuneClip, kButton, "Measure clips\u2026", lx+168, t1y+cardTop+24, 128, 28)
	add(idTuneReport, kReport, "", lx, t1y+cardTop+60, tiw, t1h-cardTop-60-pad)
	grows(growW)
	add(0, kGroup, "Brightness match", gx, t2y, tw, t2h)
	grows(growW)
	add(idTuneProfile, kNote, "", lx, t2y+cardTop, tiw, 16)
	grows(growW)
	add(idTuneOn, kCheck, "Match brightness to the reference before detecting", lx, t2y+cardTop+20, tiw, rowH)
	add(idTuneState, kNote, "", lx, t2y+cardTop+48, tiw, 32)
	grows(growW)
	add(idTuneUse, kButton, "Use last measurement", lx, t2y+cardTop+88, 168, 28)
	add(idTuneClear, kButton, "Clear", lx+176, t2y+cardTop+88, 80, 28)
	add(0, kNote, "Off unless you turn it on. Applies at once to the settings in use (detector.ini, or detector_swatch.ini with Swatch custom). Clips keep the picture as captured.", lx+272, t2y+cardTop+84, tiw-272, 48)
	grows(growW)
	return c
}
