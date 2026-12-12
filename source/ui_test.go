package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The default colours give a graphite ramp: cards a step above the
// background, boxes and buttons above the cards, and readable muted text.
func TestPaletteDefaults(t *testing.T) {
	d := DefaultOptions()
	p := makePalette(d.TextColor, d.BackColor)
	if p.Light {
		t.Error("the default background counted as light")
	}
	steps := []uint32{p.Bg, p.Well, p.Surface, p.BoxOff, p.Frame, p.Box, p.Button, p.Hover, p.ButtonDn, p.Border, p.TextOff, p.Text}
	for i := 1; i < len(steps); i++ {
		if luminance(steps[i]) < luminance(steps[i-1]) {
			t.Errorf("step %d (%06X) darker than step %d (%06X)", i, steps[i], i-1, steps[i-1])
		}
	}
	if r := contrast(p.TextOff, p.Surface); r < 4.5 {
		t.Errorf("muted text on a card: contrast %.2f", r)
	}
	if r := contrast(p.AccentInk, p.Accent); r < 4.5 {
		t.Errorf("tick on the accent: contrast %.2f", r)
	}
	if r := contrast(p.Bg, p.Text); r < 4.5 { // the Save button: background colour on text colour
		t.Errorf("Save button: contrast %.2f", r)
	}
}

// Whatever two readable colours are picked, every highlight colour stays
// readable on the background, and the in-between shades stay in between.
func TestPaletteReadable(t *testing.T) {
	pairs := [][2]uint32{{0xFFFFFF, 0}, {0, 0xFFFFFF}, {0xE0E0E0, 0x202830}, {0x101010, 0xF4F1E8},
		{0xFFD700, 0x1A1A40}, {0x003300, 0xCCFFCC}, {0xFFFFFF, 0x7A1F1F}}
	for _, pr := range pairs {
		fg, bg := pr[0], pr[1]
		if ColorProblem(fg, bg) != "" {
			t.Fatalf("%06X on %06X rejected", fg, bg)
		}
		p := makePalette(fg, bg)
		for name, c := range map[string]uint32{"good": p.Good, "event": p.Event, "warn": p.Warn, "bad": p.Bad} {
			if r := contrast(c, bg); r < 2.5 {
				t.Errorf("%06X on %06X: %s %06X has contrast %.2f", fg, bg, name, c, r)
			}
		}
		for _, c := range []uint32{p.Box, p.BoxOff, p.Border, p.Frame, p.Button, p.ButtonDn, p.TextOff, p.Surface, p.Hover, p.Well} {
			for sh := 0; sh <= 16; sh += 8 {
				x, lo, hi := c>>sh&0xFF, min(fg>>sh&0xFF, bg>>sh&0xFF), max(fg>>sh&0xFF, bg>>sh&0xFF)
				if x < lo || x > hi {
					t.Errorf("%06X on %06X: shade %06X outside the two colours", fg, bg, c)
				}
			}
		}
	}
}

func TestColorProblem(t *testing.T) {
	for _, bad := range [][2]uint32{{0, 0}, {0xFFFFFF, 0xFFFFFF}, {0x777777, 0x888888}, {0xFFFF00, 0xFFFFFF}, {0x000080, 0}} {
		if ColorProblem(bad[0], bad[1]) == "" {
			t.Errorf("%06X on %06X accepted", bad[0], bad[1])
		}
	}
	if r := contrast(0xFFFFFF, 0); r < 20.9 || r > 21.1 {
		t.Errorf("white/black contrast %.2f", r)
	}
}

func TestColorParse(t *testing.T) {
	for in, want := range map[string]uint32{"#FFFFFF": 0xFFFFFF, "#000000": 0, " #1a2B3c ": 0x1A2B3C, "00FF80": 0x00FF80} {
		if got, err := ParseColor(in); err != nil || got != want {
			t.Errorf("ParseColor(%q) = %06X, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "#FFF", "#GGGGGG", "white", "#1234567", "#-12345", "0x123456"} {
		if _, err := ParseColor(bad); err == nil {
			t.Errorf("ParseColor(%q) should fail", bad)
		}
	}
	for _, c := range []uint32{0, 0xFFFFFF, 0x0078D7, 0x1A2B3C} {
		if got, _ := ParseColor(FormatColor(c)); got != c {
			t.Errorf("%06X -> %q -> %06X", c, FormatColor(c), got)
		}
	}
}

func TestEventLog(t *testing.T) {
	var l eventLog
	calls := 0
	l.setNotify(func() { calls++ })
	for i := 0; i < 5; i++ {
		l.add(logInfo, fmt.Sprint("line ", i))
	}
	got, n := l.since(0, nil)
	if n != 5 || len(got) != 5 || got[0].Text != "line 0" || got[4].Text != "line 4" || calls != 5 {
		t.Fatalf("n=%d got=%v calls=%d", n, got, calls)
	}
	got, n = l.since(3, got[:0])
	if n != 5 || len(got) != 2 || got[0].Text != "line 3" {
		t.Fatalf("since 3: n=%d %v", n, got)
	}
	// past what's kept: the newest logKeep lines, oldest first
	for i := 5; i < logKeep+250; i++ {
		l.add(logWarn, fmt.Sprint("line ", i))
	}
	got, n = l.since(0, nil)
	if n != logKeep+250 || len(got) != logKeep || got[0].Text != "line 250" || got[logKeep-1].Text != fmt.Sprint("line ", logKeep+249) {
		t.Fatalf("wrap: n=%d len=%d first=%q last=%q", n, len(got), got[0].Text, got[len(got)-1].Text)
	}
	if got, _ := l.since(n, nil); len(got) != 0 {
		t.Error("lines after the last one")
	}
	s := joinLines(got[:2])
	if strings.Count(s, "\r\n") != 2 || !strings.Contains(s, "  line 250\r\n") {
		t.Errorf("joinLines: %q", s)
	}
}

// Lines added from several goroutines at once all arrive, each once.
func TestEventLogConcurrent(t *testing.T) {
	var l eventLog
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				l.add(logInfo, fmt.Sprint(g, " ", i))
			}
		}(g)
	}
	seen := map[string]bool{}
	var read uint64
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	for finished := false; !finished; {
		select {
		case <-done:
			finished = true
		default:
		}
		var got []logLine
		got, read = l.since(read, nil)
		for _, ln := range got {
			if seen[ln.Text] {
				t.Fatalf("%q twice", ln.Text)
			}
			seen[ln.Text] = true
		}
	}
	if len(seen) != 800 {
		t.Errorf("%d of 800 lines", len(seen))
	}
}

func TestLiveStats(t *testing.T) {
	var s liveStats
	t0 := time.Unix(1000, 0)
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }

	// disarmed: nothing measured, and once shown nothing changes
	v, ch := s.tick(at(0), false, false, 12, 0)
	if !ch || v.Running || v.Measured || v.Armed {
		t.Fatalf("first: %+v %v", v, ch)
	}
	if _, ch := s.tick(at(10), false, false, 12, 0); ch {
		t.Error("changed while disarmed")
	}
	// armed: shown at once, numbers after a quarter second
	v, ch = s.tick(at(20), true, true, 12, 0)
	if !ch || !v.Armed || !v.Running || v.Measured {
		t.Fatalf("armed: %+v", v)
	}
	for i := 0; i < 30; i++ { // 30 frames, 8 ms apart: 125 fps; every 3rd unchanged (seen, not checked)
		s.received(1)
		if i%3 != 2 {
			s.frame(3*time.Millisecond, 1.5, i%7)
		}
		if _, ch := s.tick(at(28+i*8), true, true, 12, 0); ch && i < 28 {
			t.Fatalf("redrawn before a quarter second (frame %d)", i)
		}
	}
	v, ch = s.tick(at(270), true, true, 12, 0)
	if !ch || !v.Measured || v.FPS != 120 || v.ScreenFPS != 120 || v.ProcUs != 3000 || v.LatUs != 4500 || v.Shards != 6 || v.Need != 12 {
		t.Fatalf("measured (unchanged frames count in FPS): %+v", v)
	}
	// a detection shows at once, the numbers stay
	v, ch = s.tick(at(275), true, true, 12, 1)
	if !ch || v.Spawns != 1 || v.FPS != 120 {
		t.Fatalf("spawn: %+v", v)
	}
	// no new frames for a quarter second (game paused): 0 fps
	v, _ = s.tick(at(530), true, true, 12, 1)
	if !v.Measured || v.FPS != 0 || v.ProcUs != 0 || v.Shards != 0 {
		t.Fatalf("no frames: %+v", v)
	}
	// disarmed: numbers gone at once
	v, ch = s.tick(at(531), false, false, 12, 1)
	if !ch || v.Running || v.Measured || v.FPS != 0 || v.Spawns != 1 {
		t.Fatalf("disarmed: %+v", v)
	}
	// frames checked while disarmed (the clip's last 0.7 s) don't count later
	s.received(1)
	s.frame(time.Millisecond, 1, 50)
	s.tick(at(540), false, false, 12, 1)
	s.tick(at(550), true, true, 12, 1)
	v, _ = s.tick(at(800), true, true, 12, 1)
	if v.Shards != 0 || v.FPS != 0 {
		t.Fatalf("old frames counted: %+v", v)
	}
	// testing mode shows at once
	s.testing = true
	if v, ch := s.tick(at(810), true, true, 12, 1); !ch || !v.Testing {
		t.Fatalf("testing: %+v", v)
	}
}

func BenchmarkStatsFrame(b *testing.B) {
	var s liveStats
	now := time.Now()
	for i := 0; i < b.N; i++ {
		s.frame(3*time.Millisecond, 1.2, i&31)
		s.tick(now, true, true, 12, 0)
	}
}

func TestStatsRowsParse(t *testing.T) {
	for m := uint8(0); m <= allStatsRows; m++ {
		got, err := ParseStatsRows(FormatStatsRows(m))
		if err != nil || got != m {
			t.Errorf("%05b -> %q -> %05b, %v", m, FormatStatsRows(m), got, err)
		}
	}
	for in, want := range map[string]uint8{"fps, latency, shards, spawns": rowFPS | rowLatency | rowShards | rowSpawns,
		"FPS,Proc": rowFPS | rowProc, "  spawns   fps ": rowSpawns | rowFPS, "none": 0, "": 0, "latency,latency": rowLatency} {
		if got, err := ParseStatsRows(in); err != nil || got != want {
			t.Errorf("ParseStatsRows(%q) = %05b, %v; want %05b", in, got, err, want)
		}
	}
	for _, bad := range []string{"fps, nope", "age", "fps;proc"} {
		if _, err := ParseStatsRows(bad); err == nil {
			t.Errorf("ParseStatsRows(%q) should fail", bad)
		}
	}
	if FormatStatsRows(allStatsRows) != "fps, proc, latency, shards, spawns" || FormatStatsRows(0) != "none" {
		t.Errorf("format: %q %q", FormatStatsRows(allStatsRows), FormatStatsRows(0))
	}
}

func TestPositionParse(t *testing.T) {
	for in, want := range map[string]uint8{"top_center": posTopCenter, "TOP_CENTRE": posTopCenter, " center ": posTopCenter,
		"top_right": posTopRight, "right": posTopRight, "Custom": posCustom} {
		if got, err := ParsePosition(in); err != nil || got != want {
			t.Errorf("ParsePosition(%q) = %v, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "top_left", "bottom", "100,200"} {
		if _, err := ParsePosition(bad); err == nil {
			t.Errorf("ParsePosition(%q) should fail", bad)
		}
	}
	for p := uint8(0); p < numPositions; p++ {
		if got, _ := ParsePosition(FormatPosition(p)); got != p {
			t.Errorf("position %v doesn't survive a save", p)
		}
	}
}

func TestRowColors(t *testing.T) {
	if got, err := ParseRowColors(FormatRowColors(defaultRowColors)); err != nil || got != defaultRowColors {
		t.Errorf("defaults: %v %v", got, err)
	}
	if FormatRowColors(defaultRowColors) != "fps #4DA6FF, proc #FFBE46, latency #B48CFF, shards #5ADC78, spawns #FF7A7A" {
		t.Errorf("format: %s", FormatRowColors(defaultRowColors))
	}
	got, err := ParseRowColors(" SPAWNS #00ff00 ,fps #FFFFFF")
	want := defaultRowColors
	want[0], want[4] = 0xFFFFFF, 0x00FF00
	if err != nil || got != want {
		t.Errorf("partial: %v %v", got, err)
	}
	for _, bad := range []string{"fps", "age #FFFFFF", "fps #GGGGGG", "fps #FFFFFF #000000"} {
		if _, err := ParseRowColors(bad); err == nil {
			t.Errorf("ParseRowColors(%q) should fail", bad)
		}
	}
	o := DefaultOptions()
	o.RowColors[2] = 0x101010 // too dark on the black box
	if p := o.Problem(); !strings.Contains(p, "LATENCY") {
		t.Errorf("dark colour: %q", p)
	}
	o = DefaultOptions()
	o.OverlayPos, o.OverlayX, o.OverlayY = posCustom, 1200, 40
	if l := o.Layout(); l.Pos != posCustom || l.X != 1200 || l.Y != 40 || l.Colors != defaultRowColors || l.Rows != o.ShownStatsRows() {
		t.Errorf("layout %+v", l)
	}
	if !strings.Contains(OptionsSummary(o), "overlay at 1200, 40") {
		t.Errorf("summary: %s", OptionsSummary(o))
	}
}

func TestOptionsProblem(t *testing.T) {
	o := DefaultOptions()
	if o.Problem() != "" || o.ShownStatsRows() != rowFPS|rowLatency|rowShards|rowSpawns || o.OverlayPos != posTopCenter {
		t.Fatalf("defaults: %+v %q", o, o.Problem())
	}
	o.StatsRows = 0
	if o.Problem() == "" {
		t.Error("stats box on with no rows accepted")
	}
	o.StatsBox = false
	if o.Problem() != "" || o.ShownStatsRows() != 0 {
		t.Errorf("stats box off: %q %b", o.Problem(), o.ShownStatsRows())
	}
	o = DefaultOptions()
	o.StatsBox = false
	if o.ShownStatsRows() != 0 {
		t.Error("rows shown with the box off")
	}
	o = DefaultOptions()
	o.TextColor = o.BackColor
	if o.Problem() == "" {
		t.Error("unreadable colours accepted")
	}
	if !strings.Contains(OptionsSummary(DefaultOptions()), "stats box fps, latency, shards, spawns | overlay top center") {
		t.Errorf("summary: %s", OptionsSummary(DefaultOptions()))
	}
}

// The frame-rate report tells a slow screen from a detector that can't keep up.
func TestFrameRateReport(t *testing.T) {
	t0 := time.Unix(2000, 0)
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }
	run := func(hz, acc int, checkedEvery int) (string, logKind) {
		var s liveStats
		s.hz = hz
		s.tick(at(0), true, true, 12, 0)
		for i := 1; i < 1000; i++ {
			now := t0.Add(time.Duration(i*acc) * time.Second / 120) // a frame every acc screen frames of a 120 Hz screen
			s.received(acc)
			if i%checkedEvery == 0 {
				s.frame(3*time.Millisecond, 1, 0)
			}
			s.tick(now, true, true, 12, 0)
			if l, k, ok := s.report(now); ok {
				if _, _, again := s.report(now.Add(time.Second)); again {
					t.Error("reported twice")
				}
				return l, k
			}
		}
		t.Fatal("no report")
		return "", 0
	}
	l, k := run(120, 1, 1)
	if k != logInfo || !strings.Contains(l, "showed 120 frames a second (the monitor runs at 120 Hz) and the detector checked every one.") {
		t.Errorf("all checked: %q", l)
	}
	l, k = run(120, 2, 1) // every other frame went by: 60 checked of 120
	if k != logWarn || !strings.Contains(l, "showed 120 frames") || !strings.Contains(l, "checked 60") || !strings.Contains(l, "60 went by while it was still busy") {
		t.Errorf("missed: %q", l)
	}
	l, k = run(0, 1, 2) // half the frames unchanged in the watch area
	if k != logInfo || !strings.Contains(l, "checked 60; 60 had nothing new") || strings.Contains(l, "Hz") || strings.Contains(l, "busy") {
		t.Errorf("unchanged: %q", l)
	}
	// ScreenFPS in the view
	var s liveStats
	s.tick(at(0), true, true, 12, 0)
	for i := 1; i <= 30; i++ {
		s.received(2)
		s.frame(time.Millisecond, 1, 0)
		s.tick(at(i*16), true, true, 12, 0)
	}
	v, _ := s.tick(at(500), true, true, 12, 0)
	if v.FPS < 50 || v.FPS > 70 || v.ScreenFPS < 110 || v.ScreenFPS > 130 {
		t.Errorf("view: fps %d screen %d", v.FPS, v.ScreenFPS)
	}
	// disarmed and armed again: a new report
	s.tick(at(600), false, false, 12, 0)
	s.tick(at(700), true, true, 12, 0)
	s.received(1)
	if _, _, ok := s.report(at(4000)); !ok {
		t.Error("no report after arming again")
	}
}

// detections.csv lines are written in the order they came, and busy says
// when they all are.
func TestLineAppender(t *testing.T) {
	p := filepath.Join(t.TempDir(), "d.csv")
	os.WriteFile(p, []byte("header\n"), 0644)
	var busy atomic.Int32
	a := newLineAppender(p, &busy, nil)
	want := "header\n"
	for i := 0; i < 200; i++ {
		l := fmt.Sprintf("%d,line\n", i)
		a.add(l)
		want += l
	}
	for start := time.Now(); busy.Load() != 0; time.Sleep(time.Millisecond) {
		if time.Since(start) > 5*time.Second {
			t.Fatalf("still %d lines to write", busy.Load())
		}
	}
	if got, _ := os.ReadFile(p); string(got) != want {
		t.Errorf("file:\n%s", got)
	}
}
