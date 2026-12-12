package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A clip written by the recorder replays: its frames, the skipped repeats,
// and (for a clip with a real spawn) the detection and where it started.
func TestViewerReplay(t *testing.T) {
	const w, h = 64, 48
	var frames []clipFrame
	for i := 0; i < 30; i++ {
		pix := make([]byte, w*h)
		for k := range pix {
			pix[k] = 120
		}
		if i >= 10 && i < 20 && i%2 == 0 {
			copy(pix, frames[i-1].pix) // a repeat
		}
		frames = append(frames, clipFrame{t: int64(1000 + 16*i), pix: pix})
	}
	p := filepath.Join(t.TempDir(), "spawn_0001_120000.sdclip")
	if err := writeClip(p, w, h, 20, frames); err != nil {
		t.Fatal(err)
	}
	c := legacyConfig()
	r, err := replayClip(p, ReplaySettings{S: c.DetSettings(), MinSpecks: c.MinSpecks, RearmMs: c.RearmMs})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.frames) != 30 || len(r.pix) != 30 || r.trig != 20 || r.w != w || r.h != h || r.name != "spawn_0001_120000.sdclip" {
		t.Fatalf("replay: %d frames, trig %d, %dx%d %q", len(r.frames), r.trig, r.w, r.h, r.name)
	}
	if r.frames[20].t != 0 || r.frames[0].t != -320 {
		t.Errorf("times: %d %d", r.frames[20].t, r.frames[0].t)
	}
	same := 0
	for _, f := range r.frames {
		if f.same {
			same++
		}
	}
	// flat grey: every frame after the first is the same picture
	if same != 29 || r.fired != -1 || r.start != -1 || !strings.Contains(r.summary(), "no detection") {
		t.Errorf("same %d fired %d start %d: %s", same, r.fired, r.start, r.summary())
	}
	if a, b := r.frameText(20); !strings.Contains(a, "Frame 21 of 30") || !strings.Contains(a, "saved for this detection") || !strings.Contains(b, "Same picture") {
		t.Errorf("text: %q %q", a, b)
	}
	if _, err := replayClip(filepath.Join(t.TempDir(), "none.sdclip"), ReplaySettings{}); err == nil {
		t.Error("missing file")
	}
	os.WriteFile(p, []byte("nope"), 0644)
	if _, err := replayClip(p, ReplaySettings{}); err == nil {
		t.Error("not a clip")
	}
}

// The user's real clips (if present) replay the same as the detection did.
func TestViewerReplayReal(t *testing.T) {
	paths, _ := filepath.Glob(os.Getenv("REPLAY_CLIPS"))
	if len(paths) == 0 {
		t.Skip("REPLAY_CLIPS not set")
	}
	c := legacyConfig()
	if ini := os.Getenv("REPLAY_INI"); ini != "" {
		var err error
		if c, _, err = LoadConfig(tempCopy(t, ini)); err != nil {
			t.Fatal(err)
		}
	}
	c.SetScreen(1440)
	for _, p := range paths {
		r, err := replayClip(p, ReplaySettings{S: c.DetSettings(), MinSpecks: c.MinSpecks, RearmMs: c.RearmMs})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %s", r.name, r.summary())
		if r.fired < 0 {
			t.Errorf("%s: no detection", r.name)
		}
		for i := range r.frames {
			r.frameText(i)
		}
	}
}

// Two detectors at once (the live one and a clip being replayed) don't
// share any memory: each gets exactly what it gets alone.
func TestDetectorsAtOnce(t *testing.T) {
	const w, h = 200, 120
	frames := make([][]byte, 40)
	seed := uint32(7)
	for i := range frames {
		frames[i] = make([]byte, w*h)
		for k := range frames[i] {
			seed = seed*1664525 + 1013904223
			frames[i][k] = byte(110 + seed>>27) // bright, noisy
		}
		for k := 0; k < i*30 && k < len(frames[i]); k += 97 {
			frames[i][k] = 40 // dark specks
		}
	}
	s := legacyConfig().Settings.Scaled(1)
	run := func() []Result {
		d := NewDetector(s, w*2, h*2)
		d.Arm()
		var out []Result
		for i, f := range frames {
			copy(d.lum, f)
			out = append(out, d.Process(int64(i*8)))
		}
		return out
	}
	want := run()
	got := make(chan []Result, 4)
	for range 4 {
		go func() { got <- run() }()
	}
	for range 4 {
		g := <-got
		for i := range want {
			if g[i] != want[i] {
				t.Fatalf("frame %d differs when run at the same time: %+v vs %+v", i, g[i], want[i])
			}
		}
	}
}

// A wide clip (a big watch area, like 1228 x 710 on screen) fills the viewer
// instead of opening at 1x; small ones keep a whole-number zoom.
func TestViewZoom(t *testing.T) {
	for _, c := range []struct {
		aw, ah, w, h int
		want         float64
	}{
		{1280, 800, 200, 225, 3},            // the default watch area at 1440p: 3x
		{1280, 800, 614, 355, 1280.0 / 614}, // a wide one: as big as fits (~2.08 -> 2)
		{960, 640, 614, 355, 960.0 / 614},   // between 1x and 2x: as big as fits, not 1x
		{500, 300, 614, 355, 500.0 / 614},   // too big: shrunk to fit
		{0, 0, 10, 10, 1},
	} {
		want := c.want
		if want >= 2 {
			want = float64(int(want))
		}
		if got := viewZoom(c.aw, c.ah, c.w, c.h); got != want {
			t.Errorf("viewZoom(%d,%d,%d,%d) = %v, want %v", c.aw, c.ah, c.w, c.h, got, want)
		}
	}
}
