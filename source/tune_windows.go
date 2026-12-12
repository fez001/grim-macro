//go:build windows

package main

// The main window's pages (Main, Tuning: the buttons on the left), and the
// Tuning tab: measuring saved clips against the reference (tuning.go), and
// the brightness match of the detection settings in use, saved at once in
// detector.ini or (Swatch custom) detector_swatch.ini.

import (
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

const (
	wmUITune             = wmApp + 25 // a measurement is done (gTuneDone)
	ofnAllowMultiSelect  = 0x00000200
	tuneMeasureClipsBusy = "Still measuring..."
)

// TuneSet is one profile's brightness match as kept in its ini.
type TuneSet struct {
	On    bool
	Curve string // tune_curve ("" = nothing measured)
}

var (
	gPage     = pageMain
	gTune     [2]TuneSet // detector.ini's, detector_swatch.ini's (saved at once)
	gTuneBusy bool
	gTuneMu   sync.Mutex
	gTuneDone *TuneReport
	gTuneLast *TuneReport // the last measurement shown (Use saves its curve)
	gRetuned  atomic.Bool // detector_tuned.ini was written: the loop reads it again
)

// showPage shows one page's controls and hides the other's.
func showPage(p int) {
	gPage = p
	for _, s := range gSetLayout {
		hw := gSetCtl[s.id]
		if hw == 0 || s.page == pageAll {
			continue
		}
		cmd := uintptr(swHide)
		if s.page == p {
			cmd = swShow
		}
		procShowWindow.Call(hw, cmd)
	}
	setCheck(idTabMain, p == pageMain)
	setCheck(idTabTune, p == pageTune)
	if p == pageTune {
		showTune()
		showTuneRun()
	}
	procInvalidateRect.Call(gSetHwnd, 0, 1) // (the group frames are painted per page)
}

// showTune fills in the brightness match of the settings in use.
func showTune() {
	slot := resSlot() // (0: detector.ini, 1: detector_swatch.ini: same as the resolution)
	file := "detector.ini (the default settings)"
	if slot == 1 {
		file = "detector_swatch.ini (Swatch custom is on)"
	}
	setText(idTuneProfile, "For the settings in use: "+file)
	t := gTune[slot]
	setCheck(idTuneOn, t.On)
	setText(idTuneState, "Saved match: "+tuneStatus(t.On, t.Curve))
	enable(idTuneUse, gTuneLast != nil && gTuneLast.Usable)
	enable(idTuneClear, t.Curve != "" || t.On)
}

// measureClips measures clips on another thread; tuneReady shows the result.
func measureClips(paths []string) {
	if gTuneBusy {
		setStatus(tuneMeasureClipsBusy, true)
		return
	}
	if len(paths) == 0 {
		setText(idTuneReport, "No clips found in "+filepath.Join(gSetDir, "clips")+". Tick \"Save clips\" on the Main tab, play until a few spawns were detected, then measure again.")
		return
	}
	gTuneBusy = true
	enable(idTuneRecent, false)
	enable(idTuneClip, false)
	setText(idTuneReport, fmt.Sprintf("Measuring %d clip%s... (takes up to a minute; detection keeps running)", len(paths), plural(len(paths))))
	go func() {
		lowPriority()
		var r TuneReport
		defer func() {
			if p := recover(); p != nil { // (a damaged file must never take the detector down)
				r = TuneReport{Lines: []string{fmt.Sprintf("Could not measure: a clip is damaged (%v).", p)}}
			}
			gTuneMu.Lock()
			gTuneDone = &r
			gTuneMu.Unlock()
			procPostMessageW.Call(gSetHwnd, wmUITune, 0, 0)
		}()
		r = MeasureClips(paths)
	}()
}

func tuneReady() {
	gTuneMu.Lock()
	r := gTuneDone
	gTuneDone = nil
	gTuneMu.Unlock()
	gTuneBusy = false
	enable(idTuneRecent, true)
	enable(idTuneClip, true)
	if r == nil {
		return
	}
	gTuneLast = r
	setText(idTuneReport, reportText(r.Lines))
	for _, l := range r.Lines {
		logMsg(logDim, "[Tuning] "+l)
	}
	showTune()
	switch {
	case !r.Usable:
		setStatus("Measured, but the brightness couldn't be compared (see the Tuning tab).", false)
	case r.Curve == nil:
		setStatus("Measured: brightness the same as the reference. Nothing to change.", true)
	default:
		setStatus("Measured: brightness differs from the reference. See the Tuning tab.", true)
	}
}

// saveTune saves the brightness match of the settings in use and has the
// detection loop use it from the next frame.
func saveTune(t TuneSet, msg string) {
	slot := resSlot()
	path, file := gSetIni, "detector.ini"
	if slot == 1 {
		path, file = SwatchPath(gSetIni), "detector_swatch.ini"
	}
	if err := SaveTune(path, slot == 1, t.On, t.Curve); err != nil {
		showTune()
		setStatus("Could not write "+file+": "+err.Error(), false)
		return
	}
	gTune[slot] = t
	showTune()
	applySettings(gKeysNow, gPressNow, gOptsNow) // (the detection loop picks it up)
	setStatus(msg+" ("+file+", saved and in use).", true)
}

func tuneCommand(id int) {
	slot := resSlot()
	t := gTune[slot]
	switch id {
	case idTuneRecent:
		measureClips(recentClips(filepath.Join(gSetDir, "clips"), tuneClipsN))
	case idTuneClip:
		if paths, ok := pickClipFiles(); ok {
			measureClips(paths)
		}
	case idTuneOn:
		if !t.On {
			c, err := parseTuneCurve(t.Curve)
			if err != nil || c.LUT() == nil {
				setStatus("Nothing to match yet: measure first, then press \"Use last measurement\".", false)
				showTune()
				return
			}
		}
		t.On = !t.On
		if t.On {
			saveTune(t, "Brightness match on")
		} else {
			saveTune(t, "Brightness match off")
		}
	case idTuneUse:
		if gTuneLast == nil || !gTuneLast.Usable {
			return
		}
		if gTuneLast.Curve == nil {
			saveTune(TuneSet{On: false, Curve: "off"}, "Measured the same as the reference: no match needed")
			return
		}
		saveTune(TuneSet{On: true, Curve: gTuneLast.Curve.String()}, "Brightness match on: "+curveSummary(gTuneLast.Curve))
	case idTuneClear:
		saveTune(TuneSet{}, "Brightness match cleared")
	}
}

// pickClipFiles is Windows' open-file dialog, in the clips folder, for one
// or more clips.
func pickClipFiles() ([]string, bool) {
	buf := make([]uint16, 32768)
	filter := utf16z("Spawn Detector clips (*.sdclip)", "*.sdclip", "All files", "*.*")
	dir, _ := syscall.UTF16PtrFromString(filepath.Join(gSetDir, "clips"))
	title, _ := syscall.UTF16PtrFromString("Measure clips (pick one or more)")
	ofn := openFileName{owner: gSetHwnd, filter: &filter[0], filterIndex: 1, file: &buf[0], maxFile: uint32(len(buf)),
		initialDir: dir, title: title, flags: ofnFileMustExist | ofnPathMustExist | ofnNoChangeDir | ofnHideReadOnly | ofnExplorer | ofnAllowMultiSelect}
	ofn.size = uint32(unsafe.Sizeof(ofn))
	if r, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn))); r == 0 {
		return nil, false
	}
	// one file: its path; several: the folder, then each name (0-separated)
	var parts []string
	start := 0
	for i, c := range buf {
		if c == 0 {
			if i == start {
				break
			}
			parts = append(parts, syscall.UTF16ToString(buf[start:i]))
			start = i + 1
		}
	}
	if len(parts) == 0 {
		return nil, false
	}
	if len(parts) == 1 {
		return parts, true
	}
	var out []string
	for _, n := range parts[1:] {
		out = append(out, filepath.Join(parts[0], n))
	}
	return out, true
}
