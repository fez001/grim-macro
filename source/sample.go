package main

// The in-game sample (Tuning tab, tuning hotkey): a few seconds of the real
// game on this PC. Two bars fill: fps (real frames per second and how long
// each takes to process, which pick the rails' cadence) and view (frames
// matched to the reference's views, for the brightness match). It also
// checks the capture is seeing the game (not a black or frozen screen).
// No Windows calls here: the live loop feeds it frames, PresentMon's CSV is
// parsed here too (frame generation, the game's own frame rate).

import (
	"encoding/csv"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
)

const (
	sampleFpsMs     = 5000  // steady frame timing needed for the fps bar
	sampleFpsFrames = 100   // ...and at least this many new frames
	sampleViews     = 30    // matched frames for the view bar
	sampleViewEvery = 150   // ms between frames kept for the view match
	sampleKeep      = 120   // most frames kept for it
	sampleTimeoutMs = 60000 // the view bar gives up after this
	screenGoneMs    = 2000  // black or no new frame for this long: not seeing the game
)

// Screen check results.
const (
	screenOK    = ""
	screenBlack = "black"
	screenStill = "still"
)

// chooseCadence picks the rails' cadence for a PC that processes 90% of
// frames within p90Us, on a game whose typical (median) frame gap is gapUs
// (0: not known). Every frame (cadenceEvery) when the checks fit the game's
// own frame time with 15% to spare and the game draws at most 240 fps (the
// cap: frame generation above it is held to 240). Otherwise the highest of
// 240, 144, 120 whose slot it fits in with 15% to spare. low: not even 120
// fits (tuned at 120 anyway).
func chooseCadence(p90Us, gapUs int64) (fps int, low bool) {
	if gapUs >= cadenceCapGapUs*97/100 && p90Us <= gapUs*85/100 {
		return cadenceEvery, false
	}
	for _, f := range []int{240, 144, 120} {
		if p90Us <= int64(1000000/f)*85/100 {
			return f, false
		}
	}
	return 120, true
}

// sampleSession collects one in-game sample.
type sampleSession struct {
	t0         int64
	begun      bool    // a frame has come (t0 is the first frame's time)
	times      []int64 // new frames' times
	proc       []int64 // their processing (us)
	acc        []int64 // screen frames each covers (missed ones included)
	views      [][]byte
	lastView   int64
	lastNew    int64
	blackSince int64
	w, h       int
	calib      CalibResult
	calibAt    int // views measured in calib
}

// start begins a sample; its clock starts at the first frame (the frame
// clock may be far from nowMs after the capture was stopped).
func (s *sampleSession) start(nowMs int64) {
	*s = sampleSession{t0: nowMs, lastNew: nowMs, blackSince: -1, lastView: -sampleViewEvery}
}

// frame adds a new frame (a new picture) at tMs, processed in procUs; pix is
// its half-res brightness (w x h, nil: not kept), black: the whole area is black.
func (s *sampleSession) frame(tMs, procUs int64, pix []byte, black bool) {
	s.frameN(tMs, procUs, 1, pix, black)
}

// frameN: as frame, for a frame that covers acc screen frames (missed ones
// included), so the game's own frame rate is known on a PC that misses some.
func (s *sampleSession) frameN(tMs, procUs int64, acc int, pix []byte, black bool) {
	if !s.begun {
		s.begun, s.t0, s.lastView = true, tMs, tMs-sampleViewEvery
	}
	s.times = append(s.times, tMs)
	s.proc = append(s.proc, procUs)
	s.acc = append(s.acc, int64(max(acc, 1)))
	s.lastNew = tMs
	if black {
		if s.blackSince < 0 {
			s.blackSince = tMs
		}
		return
	}
	s.blackSince = -1
	if pix != nil && tMs-s.lastView >= sampleViewEvery && len(s.views) < sampleKeep {
		s.views = append(s.views, append([]byte(nil), pix...))
		s.lastView = tMs
	}
}

// setSize is the frames' size (half-res watch area).
func (s *sampleSession) setSize(w, h int) { s.w, s.h = w, h }

// SampleStatus is the overlay's bars and what the sample found.
type SampleStatus struct {
	FpsPct, ViewPct   int
	FpsDone, ViewDone bool
	RealFps           float64
	GapUs             int64 // the game's median frame gap (us)
	P90Us             int64
	Cadence           int
	LowFps            bool
	Matched           int
	Curve             tuneCurve // brightness against the reference (nil: same, or not measured)
	Screen            string
	TimedOut          bool // the view bar didn't fill in time
}

// measureViews runs the brightness match on the frames kept (call about
// once a second: it's the slow part).
func (s *sampleSession) measureViews() {
	if v, w, h, ok := s.viewsToMeasure(); ok {
		s.setCalib(Calibrate(v, w, h), len(v))
	}
}

// viewsToMeasure gives the frames kept so far for the view match, when
// there are new ones (ok). The frames are never changed once kept, so they
// can be matched on another thread while the sample goes on (setCalib hands
// the result back; the caller keeps the two apart with its own lock).
func (s *sampleSession) viewsToMeasure() (views [][]byte, w, h int, ok bool) {
	if len(s.views) < 5 || len(s.views) == s.calibAt || s.w == 0 {
		return nil, 0, 0, false
	}
	return s.views[:len(s.views):len(s.views)], s.w, s.h, true
}

// setCalib keeps a view match of the first n frames kept.
func (s *sampleSession) setCalib(r CalibResult, n int) { s.calib, s.calibAt = r, n }

func (s *sampleSession) status(nowMs int64) SampleStatus {
	var st SampleStatus
	if !s.begun { // no frame yet: nothing measured, nothing given up
		st.Cadence = 240
		return st
	}
	n := len(s.times)
	span := int64(0)
	if n > 1 {
		span = s.times[n-1] - s.times[0]
		dts := make([]int64, 0, n-1)
		for i := 1; i < n; i++ {
			if d := s.times[i] - s.times[i-1]; d > 0 {
				dts = append(dts, d)
			}
		}
		if len(dts) > 0 {
			st.RealFps = float64(n-1) * 1000 / float64(max(span, 1))
			st.GapUs = gameGapUs(s.times, s.acc)
		}
		p := append([]int64(nil), s.proc...)
		sort.Slice(p, func(i, j int) bool { return p[i] < p[j] })
		st.P90Us = p[len(p)*9/10]
	}
	st.FpsPct = int(min(100, min((nowMs-s.t0)*100/sampleFpsMs, int64(n*100/sampleFpsFrames))))
	st.FpsDone = st.FpsPct >= 100
	st.Cadence, st.LowFps = chooseCadence(st.P90Us, st.GapUs)
	st.Matched = s.calib.Frames
	levels := 0
	for _, v := range s.calib.Curve {
		if !math.IsNaN(v) {
			levels++
		}
	}
	st.ViewPct = min(100, st.Matched*100/sampleViews)
	st.ViewDone = s.calib.Err == "" && st.Matched >= sampleViews && levels >= tuneMinGrey
	if st.ViewDone {
		st.Curve = curveFrom(s.calib)
		if st.Curve.LUT() == nil {
			st.Curve = nil
		}
	} else if st.ViewPct >= 100 {
		st.ViewPct = 99 // (matched, but not enough greys yet)
	}
	switch {
	case s.blackSince >= 0 && nowMs-s.blackSince >= screenGoneMs:
		st.Screen = screenBlack
	case nowMs-s.lastNew >= screenGoneMs:
		st.Screen = screenStill
	}
	st.TimedOut = !st.ViewDone && nowMs-s.t0 >= sampleTimeoutMs
	return st
}

// PresentMonResult is what a few seconds of PresentMon on the game show.
type PresentMonResult struct {
	AppFps   float64 // frames the game itself renders per second
	ShownFps float64 // frames presented per second (generated ones too)
	FrameGen bool
	Rows     int
}

// parsePresentMon reads PresentMon's CSV (any metrics version): frame
// generation is on if any frame is marked as generated (FrameType), or the
// game presents about twice as many frames as it starts.
func parsePresentMon(r io.Reader) (PresentMonResult, error) {
	var res PresentMonResult
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	head, err := cr.Read()
	if err != nil {
		return res, err
	}
	col := map[string]int{}
	for i, h := range head {
		col[strings.TrimSpace(h)] = i
	}
	get := func(rec []string, name string) (float64, bool) {
		i, ok := col[name]
		if !ok || i >= len(rec) {
			return 0, false
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(rec[i]), 64)
		return v, err == nil && v > 0
	}
	var app, shown []float64
	generated := false
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return res, err
		}
		res.Rows++
		ft := ""
		if i, ok := col["FrameType"]; ok && i < len(rec) {
			ft = strings.TrimSpace(rec[i])
		}
		switch ft {
		case "", "Application", "NotSet", "Unspecified", "Repeated":
		default:
			generated = true
		}
		if v, ok := get(rec, "MsBetweenPresents"); ok {
			shown = append(shown, v)
		}
		if ft == "" || ft == "Application" || ft == "NotSet" || ft == "Unspecified" {
			if v, ok := get(rec, "MsBetweenAppStart"); ok {
				app = append(app, v)
			}
		}
	}
	med := func(a []float64) float64 {
		if len(a) == 0 {
			return 0
		}
		sort.Float64s(a)
		return a[len(a)/2]
	}
	if m := med(shown); m > 0 {
		res.ShownFps = 1000 / m
	}
	if m := med(app); m > 0 {
		res.AppFps = 1000 / m
	} else {
		res.AppFps = res.ShownFps
	}
	res.FrameGen = generated || (res.AppFps > 0 && res.ShownFps >= 1.7*res.AppFps)
	return res, nil
}
