package main

// The live numbers in the stats box under ARMED / DISARMED and at the top of
// the main window. The detection loop adds each frame (a few additions) and,
// four times a second, hands over a new StatsView. While disarmed nothing
// changes, so nothing is redrawn.
//
// It also tells frames the detector missed from frames the screen never
// showed: Windows says how many screen frames each captured frame covers
// (more than 1 = some went by while the detector was still busy). Three
// seconds after arming, one line in the activity list says which it is.

import (
	"fmt"
	"math"
	"time"
)

const (
	statsEvery  = 250 * time.Millisecond
	reportAfter = 3 * time.Second
	missedShare = 10 // more than 1 in this many screen frames missed: shown as a warning
)

// StatsView is what the stats box shows.
type StatsView struct {
	Armed     bool
	Running   bool // armed and the capture is on
	Measured  bool // a quarter second of frames is in (until then the numbers show as -)
	FPS       int  // frames the detector saw per second (checked, or skipped as unchanged)
	ScreenFPS int  // frames the screen showed per second (Windows' count; more = some went by unseen)
	Testing   bool // testing mode: stays armed after a detection
	ProcUs    int  // average time to check a frame, microseconds
	LatUs     int  // average time from on screen to checked, microseconds
	Shards    int  // most new shards seen in one frame
	Need      int  // shards needed to trigger (min_specks)
	Spawns    int  // detections since the detector started
}

type liveStats struct {
	hz      int  // the monitor's refresh rate (0 = unknown), for the report
	testing bool // shown in the view
	frames  int  // this quarter second: frames checked,
	seen    int  // ... frames seen (checked or unchanged),
	screen  int  // ... and screen frames
	proc    time.Duration
	latMs   float64
	shards  int
	since   time.Time
	last    StatsView
	run     struct { // since the capture started, for the report
		since                   time.Time
		screen, checked, missed int
		proc                    time.Duration
		reported                bool
	}
}

// received adds a frame Windows handed over (checked or not); acc is how
// many screen frames it covers.
func (s *liveStats) received(acc int) {
	acc = max(acc, 1)
	s.seen++
	s.screen += acc
	s.run.screen += acc
	s.run.missed += acc - 1
}

// frame adds one checked frame: how long checking took, how old the frame
// was when it was captured (ms), and its new shards.
func (s *liveStats) frame(proc time.Duration, ageMs float64, shards int) {
	s.frames++
	s.proc += proc
	s.latMs += ageMs + float64(proc)/float64(time.Millisecond)
	s.shards = max(s.shards, shards)
	s.run.checked++
	s.run.proc += proc
}

func (s *liveStats) restart(now time.Time) {
	s.frames, s.seen, s.screen, s.proc, s.latMs, s.shards, s.since = 0, 0, 0, 0, 0, 0, now
}

// tick returns the view to show and whether it differs from the last one.
// The numbers are worked out every statsEvery while running; arming,
// disarming and a new detection show at once.
func (s *liveStats) tick(now time.Time, armed, running bool, need, spawns int) (StatsView, bool) {
	v := s.last
	v.Armed, v.Running, v.Need, v.Spawns, v.Testing = armed, running, need, spawns, s.testing
	if !running || !s.last.Running {
		// stopped, or just started: no numbers until a full quarter second is in
		v.Measured, v.FPS, v.ScreenFPS, v.ProcUs, v.LatUs, v.Shards = false, 0, 0, 0, 0, 0
		s.restart(now)
		s.run.since, s.run.screen, s.run.checked, s.run.missed, s.run.proc, s.run.reported = now, 0, 0, 0, 0, false
	} else if el := now.Sub(s.since); el >= statsEvery {
		v.Measured = true
		v.FPS = int(float64(s.seen)/el.Seconds() + 0.5)
		v.ScreenFPS = int(float64(s.screen)/el.Seconds() + 0.5)
		v.ProcUs, v.LatUs, v.Shards = 0, 0, s.shards
		if s.frames > 0 {
			v.ProcUs = int(s.proc.Microseconds() / int64(s.frames))
			v.LatUs = int(s.latMs * 1000 / float64(s.frames))
		}
		s.restart(now)
	}
	changed := v != s.last
	s.last = v
	return v, changed
}

// report is a one-off line, reportAfter into each armed stretch, on the
// frame rate: how many frames the screen showed, how many were checked, and
// why the rest weren't. ok = it's time for it (once per arming).
func (s *liveStats) report(now time.Time) (line string, kind logKind, ok bool) {
	r := &s.run
	if !s.last.Running || r.reported || now.Sub(r.since) < reportAfter {
		return "", 0, false
	}
	r.reported = true
	if r.screen == 0 {
		return "Frame rate: the screen showed no new frames for 3 s - is the game minimised or paused?", logWarn, true
	}
	sec := now.Sub(r.since).Seconds()
	per := func(n int) int { return int(math.Round(float64(n) / sec)) }
	line = fmt.Sprintf("Frame rate: the screen showed %d frames a second", per(r.screen))
	if s.hz > 0 {
		line += fmt.Sprintf(" (the monitor runs at %d Hz)", s.hz)
	}
	unchanged := max(r.screen-r.missed-r.checked, 0)
	if r.missed == 0 && unchanged == 0 {
		return line + " and the detector checked every one.", logInfo, true
	}
	line += fmt.Sprintf(". The detector checked %d", per(r.checked))
	if unchanged > 0 {
		line += fmt.Sprintf("; %d had nothing new in the watch area", per(unchanged))
	}
	kind = logInfo
	if r.missed > 0 {
		ms := 0.0
		if r.checked > 0 {
			ms = float64(r.proc.Microseconds()) / float64(r.checked) / 1000
		}
		line += fmt.Sprintf("; %d went by while it was still busy with the one before (checking one takes %.1f ms)", per(r.missed), ms)
		if r.missed*missedShare > r.screen {
			kind = logWarn
		}
	}
	return line + ".", kind, true
}
