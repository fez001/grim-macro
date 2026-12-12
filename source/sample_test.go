package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestChooseCadence(t *testing.T) {
	cases := []struct {
		p90  int64
		want int
		low  bool
	}{
		{2000, 240, false}, // 2 ms: 240 holds (slot 4.17 ms, 85% = 3.5 ms)
		{4000, 144, false}, // 4 ms: 144 (5.9 ms slot)
		{6500, 120, false}, // 6.5 ms: 120 (8.3 ms slot, 7.1 ms)
		{9000, 120, true},  // too slow even for 120
	}
	for _, c := range cases {
		got, low := chooseCadence(c.p90, 0)
		if got != c.want || low != c.low {
			t.Errorf("p90 %d us: %d low %v, want %d %v", c.p90, got, low, c.want, c.low)
		}
	}
}

// The game's own frame rate (D2 is CPU-bound: about 100-170 fps without
// frame generation): when this PC checks a frame well within the game's
// frame time, the rails take every frame the game draws.
func TestChooseCadenceEveryFrame(t *testing.T) {
	cases := []struct {
		p90, gap int64 // us
		want     int
		low      bool
	}{
		{4000, 6000, cadenceEvery, false}, // 166 fps game, 4 ms checks: every frame (85% of 6 ms = 5.1)
		{6500, 9000, cadenceEvery, false}, // 111 fps game, 6.5 ms: every frame
		{5500, 6000, 144, false},          // 5.5 ms > 5.1: doesn't keep up; 144 (85% of 6.9 ms = 5.9) holds
		{2000, 2083, 240, false},          // 480 fps frame gen: 240 is the cap
		{3000, 4000, 240, false},          // 250 fps game: above the cap, 240
		{9000, 9000, 120, true},           // can't keep up with anything
	}
	for _, c := range cases {
		got, low := chooseCadence(c.p90, c.gap)
		want := c.want
		if got != want || low != c.low {
			t.Errorf("p90 %d gap %d: %d low %v, want %d %v", c.p90, c.gap, got, low, want, c.low)
		}
	}
}

func TestSampleFpsBar(t *testing.T) {
	var s sampleSession
	s.start(0)
	for i := int64(0); i < 1200; i++ { // 5 s at 240 fps, 2 ms processing
		s.frame(i*1000/240, 2000, nil, false)
	}
	st := s.status(5000)
	if !st.FpsDone || st.Cadence != cadenceEvery || st.RealFps < 230 { // (a 240 fps game is at the cap: every frame)
		t.Fatalf("%+v", st)
	}
	var g sampleSession // a 160 fps game, 4 ms checks: every frame
	g.start(0)
	for i := int64(0); i < 800; i++ {
		g.frame(i*1000/160, 4000, nil, false)
	}
	if st := g.status(5000); st.Cadence != cadenceEvery || st.LowFps {
		t.Fatalf("160 fps game, 4 ms: %+v", st)
	}
	var q sampleSession
	q.start(0)
	for i := int64(0); i < 100; i++ {
		q.frame(i*1000/240, 2000, nil, false)
	}
	if q.status(400).FpsDone {
		t.Fatal("less than 5 s can't fill the fps bar")
	}
}

func TestSampleScreenChecks(t *testing.T) {
	var s sampleSession
	s.start(0)
	for i := int64(0); i < 300; i++ {
		s.frame(i*10, 1000, nil, true) // black for 3 s
	}
	if st := s.status(3000); st.Screen != screenBlack {
		t.Fatalf("black: %+v", st)
	}
	var q sampleSession
	q.start(0)
	q.frame(0, 1000, nil, false)
	if st := q.status(2500); st.Screen != screenStill {
		t.Fatalf("no new frames for 2.5 s: %+v", st)
	}
}

func TestSampleTimeoutAndTries(t *testing.T) {
	var s sampleSession
	s.start(0)
	for i := int64(0); i < 61*240; i++ {
		s.frame(i*1000/240, 2000, nil, false)
	}
	st := s.status(61000)
	if !st.TimedOut || st.ViewDone {
		t.Fatalf("%+v", st)
	}
}

const pmCSV = `Application,ProcessID,SwapChainAddress,PresentRuntime,SyncInterval,PresentFlags,AllowsTearing,PresentMode,FrameType,CPUStartTime,MsBetweenAppStart,MsCPUBusy,MsBetweenPresents,MsBetweenDisplayChange
destiny2.exe,100,0x1,DXGI,0,512,1,Hardware Composed: Independent Flip,Application,1.0,8.0,3.0,4.0,4.0
destiny2.exe,100,0x1,DXGI,0,512,1,Hardware Composed: Independent Flip,Application,9.0,8.0,3.0,4.0,4.0
destiny2.exe,100,0x1,DXGI,0,512,1,Hardware Composed: Independent Flip,Application,17.0,8.0,3.0,4.0,4.0
destiny2.exe,100,0x1,DXGI,0,512,1,Hardware Composed: Independent Flip,Application,25.0,8.0,3.0,4.0,4.0
`

func TestParsePresentMon(t *testing.T) {
	r, err := parsePresentMon(strings.NewReader(pmCSV))
	if err != nil {
		t.Fatal(err)
	}
	// the app starts a frame every 8 ms (125 fps) but presents every 4 ms: frame generation
	if !r.FrameGen || r.AppFps < 120 || r.AppFps > 130 || r.ShownFps < 240 {
		t.Fatalf("%+v", r)
	}
	g := strings.ReplaceAll(pmCSV, ",8.0,", ",4.0,")
	r, _ = parsePresentMon(strings.NewReader(g))
	if r.FrameGen {
		t.Fatalf("app and shown rates equal: no frame gen %+v", r)
	}
	x := strings.Replace(pmCSV, "Application,9.0", "AMD AFMF,9.0", 1)
	x = strings.ReplaceAll(x, ",8.0,", ",4.0,")
	r, _ = parsePresentMon(strings.NewReader(x))
	if !r.FrameGen {
		t.Fatal("a generated FrameType means frame generation")
	}
}

// The view bar fills from a real clip's frames (one of the reference's own
// setup: matched, and the same brightness), SPAWN_CLIPS.
func TestSampleViewBarRealClip(t *testing.T) {
	dir := os.Getenv("SPAWN_CLIPS")
	if dir == "" {
		t.Skip("set SPAWN_CLIPS")
	}
	w, h, _, fr, err := readClip(filepath.Join(dir, "spawn_up_430eebcb.sdclip"))
	if err != nil {
		t.Skip(err)
	}
	var s sampleSession
	s.start(fr[0].t)
	s.setSize(w, h)
	t0 := time.Now()
	for i, f := range fr {
		s.frame(f.t, 2000, f.pix, false)
		if i%100 == 0 {
			s.measureViews()
		}
	}
	s.measureViews()
	st := s.status(fr[len(fr)-1].t)
	t.Logf("%d frames, %d views, matched %d, view %d%%, curve %v, %s", len(fr), len(s.views), st.Matched, st.ViewPct, st.Curve, time.Since(t0))
	if st.Matched == 0 {
		t.Fatal("the reference's own clip should match its views")
	}
}

// The view match can run off the detection thread: take the frames, match
// them elsewhere, hand the result back.
func TestSampleViewsOffThread(t *testing.T) {
	var s sampleSession
	s.start(0)
	s.setSize(4, 4)
	for i := 0; i < 6; i++ {
		s.frame(int64(i*200), 100, make([]byte, 16), false)
	}
	v, w, h, ok := s.viewsToMeasure()
	if !ok || len(v) != 6 || w != 4 || h != 4 {
		t.Fatalf("views %d %dx%d %v", len(v), w, h, ok)
	}
	s.setCalib(CalibResult{Frames: 30}, len(v))
	if _, _, _, ok := s.viewsToMeasure(); ok {
		t.Fatal("same frames offered again")
	}
	if s.status(1000).Matched != 30 {
		t.Fatal("result not kept")
	}
}

// The sample's clock starts at its first frame, not when it was asked for
// (the frame clock may be far ahead after the capture was stopped).
func TestSampleClockStartsAtFirstFrame(t *testing.T) {
	var s sampleSession
	s.start(0) // asked at a stale time
	base := int64(9_000_000)
	for i := int64(0); i < 200; i++ { // 2 s of frames at 100 fps
		s.frame(base+i*10, 1000, nil, false)
	}
	st := s.status(base + 2000)
	if st.TimedOut {
		t.Fatal("timed out at once")
	}
	if st.FpsDone || st.FpsPct > 45 {
		t.Fatalf("fps bar %d%% after 2 s (needs 5 s)", st.FpsPct)
	}
	var e sampleSession
	e.start(0)
	if st := e.status(5_000_000); st.TimedOut || st.FpsPct != 0 || st.Screen != screenOK {
		t.Fatalf("no frames yet: %+v", st)
	}
}
