package main

import (
	"strings"
	"testing"
)

func TestPickTuneKey(t *testing.T) {
	k := DefaultHotkeys()
	if pickTuneKey(k, PressSettings{}) != 0x79 {
		t.Fatal("F10 not picked")
	}
	k.Test = 0x79
	if pickTuneKey(k, PressSettings{Key: 0x7A}) != 0x7B {
		t.Fatal("F12 not picked when F10/F11 are used")
	}
}

func TestCorrectedStart(t *testing.T) {
	if correctedStart(40, 8) != 48 || correctedStart(0, 8) != 0 || correctedStart(495, 8) != 500 || correctedStart(10, -20) != 0 {
		t.Fatal("offset not applied / clamped")
	}
}

func goodSample() SampleStatus {
	return SampleStatus{FpsDone: true, ViewDone: true, RealFps: 230, P90Us: 3000, Cadence: 240, Curve: tuneCurve{{60, 80}, {120, 140}, {180, 190}}}
}

func TestSampleVerdictGood(t *testing.T) {
	ts := newTuneState(0)
	v := sampleVerdict(goodSample(), &PresentMonResult{AppFps: 230, ShownFps: 230, Rows: 900}, nil, false, ts)
	if !v.Proceed || v.Retry || v.Cond.CadenceFps != 240 || v.Cond.Curve == nil {
		t.Fatalf("%+v", v)
	}
}

func TestSampleVerdictFrameGen(t *testing.T) {
	ts := newTuneState(0)
	pm := &PresentMonResult{AppFps: 120, ShownFps: 240, FrameGen: true, Rows: 900}
	for i := 0; i < 2; i++ {
		v := sampleVerdict(goodSample(), pm, nil, false, ts)
		if v.Proceed || !v.Retry || !strings.Contains(strings.ToLower(strings.Join(v.Lines, " ")), "frame generation") {
			t.Fatalf("try %d: %+v", i, v)
		}
	}
	v := sampleVerdict(goodSample(), pm, nil, false, ts) // 3rd: no dead end
	if !v.Proceed || v.Note == "" {
		t.Fatalf("after 2 tries: %+v", v)
	}
}

func TestSampleVerdictHDRAndScreen(t *testing.T) {
	ts := newTuneState(0)
	if v := sampleVerdict(goodSample(), nil, nil, true, ts); v.Proceed || !strings.Contains(strings.Join(v.Lines, " "), "HDR") {
		t.Fatalf("hdr: %+v", v)
	}
	st := goodSample()
	st.Screen = screenBlack
	if v := sampleVerdict(st, nil, nil, false, ts); v.Proceed || !v.Retry {
		t.Fatalf("black: %+v", v)
	}
}

func TestSampleVerdictNoViewAndNoPresentMon(t *testing.T) {
	ts := newTuneState(0)
	st := goodSample()
	st.ViewDone, st.TimedOut, st.Curve = false, true, nil
	if v := sampleVerdict(st, nil, errNoPresentMon, false, ts); v.Proceed || !v.Retry {
		t.Fatalf("first timeout should ask again: %+v", v)
	}
	sampleVerdict(st, nil, errNoPresentMon, false, ts)
	v := sampleVerdict(st, nil, errNoPresentMon, false, ts)
	if !v.Proceed || v.Cond.Curve != nil || !strings.Contains(v.Note, "brightness") {
		t.Fatalf("after 2 timeouts: %+v", v)
	}
	if !strings.Contains(strings.Join(v.Lines, " "), "PresentMon") {
		t.Fatalf("no PresentMon note: %+v", v.Lines)
	}
}

func TestSampleVerdictLowFps(t *testing.T) {
	st := goodSample()
	st.Cadence, st.LowFps = 120, true
	v := sampleVerdict(st, nil, nil, false, newTuneState(0))
	if !v.Proceed || !v.LowFps || v.Cond.CadenceFps != 120 {
		t.Fatalf("%+v", v)
	}
}

func TestLiveStartErr(t *testing.T) {
	// replay: fired at t=0, start at -40 ms; live said 32 ms: live 8 ms late
	r := &replay{fired: 2, start: 0, frames: []replayFrame{{t: -40}, {t: -20}, {t: 0}}}
	if e, ok := liveStartErr(32, r, 240); !ok || e != 8 {
		t.Fatalf("%d %v", e, ok)
	}
	r.frames[2].t = 30 // replay fired 30 ms after the saved frame: not the same detection
	if _, ok := liveStartErr(32, r, 240); ok {
		t.Fatal("different detection used")
	}
	r.fired = -1
	if _, ok := liveStartErr(32, r, 240); ok {
		t.Fatal("no detection used")
	}
	// every frame: "the same frame" is within one of the clip's own frame gaps
	r = &replay{fired: 8, start: 0}
	for i := int64(0); i < 12; i++ { // a 166 fps clip: frames 6 ms apart, -43 .. +23
		r.frames = append(r.frames, replayFrame{t: i*6 - 43})
	}
	if e, ok := liveStartErr(40, r, cadenceEvery); !ok || e != 8 { // fired at +5, start -43
		t.Fatalf("every frame, 5 ms off: %d %v", e, ok)
	}
	r.fired = 11 // +23 ms: about 4 frames off
	if _, ok := liveStartErr(10, r, cadenceEvery); ok {
		t.Fatal("every frame: 23 ms off is another detection")
	}
}

// A sample cut short before the fps bar fills gets 2 tries too: no endless loop.
func TestSampleVerdictFpsShortEnds(t *testing.T) {
	ts := newTuneState(0)
	st := goodSample()
	st.FpsDone = false
	for i := 0; i < 2; i++ {
		if v := sampleVerdict(st, nil, nil, false, ts); !v.Retry {
			t.Fatalf("try %d: %+v", i, v)
		}
	}
	if v := sampleVerdict(st, nil, nil, false, ts); !v.Proceed {
		t.Fatalf("still asking after 2 tries: %+v", v)
	}
}

func TestLiveStartErrNoLiveStart(t *testing.T) {
	r := &replay{fired: 2, start: 0, frames: []replayFrame{{t: -40}, {t: -20}, {t: 0}}}
	if _, ok := liveStartErr(0, r, 240); ok {
		t.Fatal("a live detection without a start was compared")
	}
}

// Honest tuning: the pack is replayed as this PC's game draws it.
func TestSampleVerdictGameFps(t *testing.T) {
	st := goodSample()
	st.GapUs = 8333 // a 120 fps game
	v := sampleVerdict(st, nil, nil, false, newTuneState(0))
	if v.Cond.GameFps != 120 {
		t.Fatalf("120 fps game: replayed at %d", v.Cond.GameFps)
	}
	st.GapUs = 0 // not measured: as recorded
	if v = sampleVerdict(st, nil, nil, false, newTuneState(0)); v.Cond.GameFps != 0 {
		t.Fatalf("unmeasured: %d", v.Cond.GameFps)
	}
}
