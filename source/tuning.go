package main

// The Tuning tab's measurement, without any Windows calls (tested on any
// OS): read the newest saved clips, measure their brightness against the
// reference (calib.go), and check the rest of the setup the clips show
// (watch area size, captured frame rate).

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// The reference setup's numbers (Hollow's 2560x1440 clips).
const (
	refAreaW    = 1228 // watch area, screen px (half of it in a clip: 614 x 355)
	refAreaH    = 710
	refFPSLow   = 60 // frame rates the reference clips were captured at
	refFPSHigh  = 130
	tuneClipsN  = 10 // newest clips measured
	tuneMinGrey = 4  // measured greys needed for a usable curve
)

// TuneReport is one measurement, for the Tuning tab.
type TuneReport struct {
	Clips  int // clips read
	Calib  CalibResult
	Curve  tuneCurve // nil: same as the reference, or not measurable
	FPS    float64   // captured frames per second (median)
	AreaW  int       // watch area, screen px
	AreaH  int
	Lines  []string // what to show, one line each
	Usable bool     // the brightness could be measured
}

// recentClips is the newest n .sdclip files in dir, newest first.
func recentClips(dir string, n int) []string {
	names, _ := filepath.Glob(filepath.Join(dir, "*.sdclip"))
	type f struct {
		p string
		t int64
	}
	var fs []f
	for _, p := range names {
		if st, err := os.Stat(p); err == nil {
			fs = append(fs, f{p, st.ModTime().UnixNano()})
		}
	}
	sort.Slice(fs, func(i, j int) bool { return fs[i].t > fs[j].t })
	var out []string
	for i := 0; i < len(fs) && i < n; i++ {
		out = append(out, fs[i].p)
	}
	return out
}

// MeasureClips measures the clips at paths (frames before each detection).
func MeasureClips(paths []string) TuneReport {
	var rep TuneReport
	var frames [][]byte
	var fw, fh int
	var dts []int64
	sizeMix := false
	for _, p := range paths {
		w, h, trig, fr, err := readClip(p)
		if err != nil || len(fr) < 2 {
			continue
		}
		if fw == 0 {
			fw, fh = w, h
		} else if w != fw || h != fh {
			sizeMix = true // (another watch area: measure only the newest's size)
			continue
		}
		rep.Clips++
		for i := 1; i < len(fr); i++ {
			if dt := fr[i].t - fr[i-1].t; dt > 0 && string(fr[i].pix) != string(fr[i-1].pix) {
				dts = append(dts, dt)
			}
		}
		// a few frames from before the detection (the view players stand in)
		step := max(1, trig/6)
		for i := 0; i < trig; i += step {
			frames = append(frames, fr[i].pix)
		}
	}
	if rep.Clips == 0 {
		rep.Lines = []string{"No clips to measure. Tick \"Save clips\" (Main tab), play until a few spawns were detected, then measure again."}
		return rep
	}
	rep.AreaW, rep.AreaH = fw*2, fh*2
	if len(dts) > 0 {
		sort.Slice(dts, func(i, j int) bool { return dts[i] < dts[j] })
		if md := dts[len(dts)/2]; md > 0 {
			rep.FPS = 1000 / float64(md)
		}
	}
	rep.Calib = Calibrate(frames, fw, fh)
	n := 0
	for _, v := range rep.Calib.Curve {
		if !math.IsNaN(v) {
			n++
		}
	}
	rep.Usable = rep.Calib.Err == "" && n >= tuneMinGrey
	if rep.Usable {
		rep.Curve = curveFrom(rep.Calib)
		if rep.Curve.LUT() == nil {
			rep.Curve = nil
		}
	}
	rep.Lines = rep.lines(sizeMix)
	return rep
}

func (r TuneReport) lines(sizeMix bool) []string {
	var l []string
	add := func(f string, a ...any) { l = append(l, fmt.Sprintf(f, a...)) }
	add("Measured %d clip%s: %d frames matched the reference's views (match %.0f%%).", r.Clips, plural(r.Clips), r.Calib.Frames, r.Calib.Quality*100)
	switch {
	case r.Calib.Err != "":
		add("Brightness: couldn't measure - %s.", r.Calib.Err)
	case !r.Usable:
		add("Brightness: too few greys could be measured. Measure clips where you stood looking at the spawn wall for a while.")
	case r.Curve == nil:
		add("Brightness: the same as the reference (within %d greys). Nothing to change.", tuneDeadband)
	default:
		add("Brightness against the reference: %s.", curveSummary(r.Curve))
		lut := r.Curve.LUT()
		d := int(lut[64]) - 64
		switch {
		case d > tuneDeadband:
			add("Your darks and mid greys are darker than the reference's: the wall texture looks rougher to the detector.")
		case d < -tuneDeadband:
			add("Your picture is brighter / more washed out than the reference's: shards look fainter to the detector.")
		}
		add("Usual causes: the in-game Brightness slider, HDR (in game or Windows), or GPU colour settings (digital vibrance, filters). The monitor's own settings don't reach the detector.")
	}
	row1, row2 := "Grey:", "Diff:"
	for i, L := range calibLevels {
		if i%2 == 1 {
			continue
		}
		row1 += fmt.Sprintf("%5d", L)
		if i < len(r.Calib.Curve) && !math.IsNaN(r.Calib.Curve[i]) {
			row2 += fmt.Sprintf("%+5.0f", r.Calib.Curve[i]-float64(L))
		} else {
			row2 += "    -"
		}
	}
	if r.Calib.Err == "" {
		l = append(l, row1, row2)
	}
	if r.FPS > 0 {
		s := fmt.Sprintf("Frames captured: about %.0f per second (reference %d-%d).", r.FPS, refFPSLow, refFPSHigh)
		if r.FPS > 200 {
			s += " That's above 200: frame generation or a very high refresh rate. Detection works in ms, but fast turns look different; Swatch custom is tuned for this."
		}
		add("%s", s)
	}
	if abs(r.AreaW-refAreaW) > 4 || abs(r.AreaH-refAreaH) > 4 {
		add("Watch area: %d x %d, the reference's is %d x %d (2560x1440, default area). A different size or resolution can't be compared exactly.", r.AreaW, r.AreaH, refAreaW, refAreaH)
	} else {
		add("Watch area: %d x %d, the same as the reference.", r.AreaW, r.AreaH)
	}
	if sizeMix {
		add("(Older clips with another watch area size were left out.)")
	}
	return l
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// tuneStatus is one line about a profile's brightness match.
func tuneStatus(on bool, curve string) string {
	c, err := parseTuneCurve(curve)
	switch {
	case err != nil:
		return "the saved measurement can't be read (" + err.Error() + ")"
	case len(c) == 0:
		return "nothing measured yet"
	case c.LUT() == nil:
		return "measured the same as the reference: nothing to apply"
	case on:
		return "ON: " + curveSummary(c)
	}
	return "off (measured: " + curveSummary(c) + ")"
}

// reportText is the report as text for a window (Windows line ends).
func reportText(l []string) string { return strings.Join(l, "\r\n") }
