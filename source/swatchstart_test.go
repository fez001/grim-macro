package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The Swatch way of finding the start is on only for detector_swatch.ini's
// settings at 1440p: never for detector.ini's, never at 1080p.
func TestSwatchStartOnlySwatch1440(t *testing.T) {
	c, _, err := LoadConfig(filepath.Join(t.TempDir(), "detector.ini"))
	if err != nil || c.SwatchErr != "" {
		t.Fatal(err, c.SwatchErr)
	}
	if swatchStartOn(c.Settings) || swatchStartOn(c.Settings.Scaled(1)) {
		t.Error("on for detector.ini")
	}
	if !swatchStartOn(c.SwatchSet) || !swatchStartOn(c.SwatchSet.Scaled(1)) {
		t.Error("off for Swatch custom at 1440p")
	}
	if swatchStartOn(c.SwatchSet.Scaled(0.75)) {
		t.Error("on at 1080p")
	}
	// detector_swatch.ini that can't be used: detector.ini's settings, the old way
	ini := filepath.Join(t.TempDir(), "detector.ini")
	os.WriteFile(SwatchPath(ini), []byte("bogus = 1\n"), 0644)
	c2, _, _ := LoadConfig(ini)
	if c2.SwatchErr == "" || swatchStartOn(c2.SwatchSet) {
		t.Errorf("unusable swatch ini: err %q on %v", c2.SwatchErr, swatchStartOn(c2.SwatchSet))
	}
}

// Real clips (not shipped), Swatch custom: the starts checked frame by frame,
// and the false trigger in 0003. Detection with the Swatch way of finding
// the start must be exactly as without it (only the start may move).
//
//	SPAWN_CLIPS=dir go test -run SwatchRealStarts -v
func TestSwatchRealStarts(t *testing.T) {
	dir := os.Getenv("SPAWN_CLIPS")
	if dir == "" {
		t.Skip("set SPAWN_CLIPS")
	}
	c, _, err := LoadConfig(filepath.Join(t.TempDir(), "detector.ini"))
	if err != nil {
		t.Fatal(err)
	}
	s := c.SwatchSet
	old := s
	old.SwatchStart = false
	old.SteadyCloudShare, old.MinThickness = 0, 0
	want := map[string][2]int64{ // true start, how far off it may be (ms)
		"spawn_0001_222335": {-60, 6},
		"spawn_0002_223959": {-117, 6},
		"spawn_0005_224901": {-131, 6},
		"spawn_0007_213538": {-127, 6},
		"spawn_0006_232548": {-54, 3},
		"spawn_0008_232818": {-139, 3},
	}
	run := func(name string, s Settings) *replay {
		w, h, ti, fr, err := readClip(filepath.Join(dir, name+".sdclip"))
		if err != nil {
			t.Skip(err)
		}
		// (the live detector was watching before the clip began: arm 300 ms in)
		k := 0
		for k < len(fr) && fr[k].t-fr[0].t < 300 {
			k++
		}
		return runReplay(name, w, h, ti-k, fr[k:], ReplaySettings{S: s, MinSpecks: s.MinSpecks, RearmMs: c.RearmMs})
	}
	for name, w := range want {
		r, o := run(name, s), run(name, old)
		if r.fired < 0 || o.fired < 0 || r.frames[r.fired].t != o.frames[o.fired].t {
			t.Errorf("%s: detection moved", name)
			continue
		}
		st := r.frames[r.start].t
		if st < w[0]-w[1] || st > w[0]+w[1] {
			t.Errorf("%s: start %d, want %d", name, st, w[0])
		}
		t.Logf("%s: detected %d, start %d (true %d; before %d)", name, r.frames[r.fired].t, st, w[0], o.frames[o.start].t)
	}
	for _, n := range []string{"spawn_0003_224736", "spawn_0010_234648"} {
		if r := run(n, s); r.fired >= 0 {
			t.Errorf("%s: false trigger at %d", n, r.frames[r.fired].t)
		}
	}
	// a close spawn at the edge of the box, pillar edges around (steady_cloud_share)
	if r := run("spawn_0009_234418", s); r.fired < 0 || r.frames[r.fired].t > 0 {
		t.Errorf("0009: not detected by its recorded frame")
	} else {
		t.Logf("0009: detected %d, start %d (true -80)", r.frames[r.fired].t, r.frames[r.start].t)
	}
}

// Real clips (not shipped), Swatch custom, armed early: at the clip's first
// frame (0002: strafing past a near pillar; max_turn) and 900 ms before the
// recorded detection (0005: a carved ceiling while turning slowly; the
// streak-wide line check). Each must fire only on its real spawn.
//
//	SPAWN_CLIPS=dir go test -run SwatchArmedEarly -v
func TestSwatchArmedEarly(t *testing.T) {
	dir := os.Getenv("SPAWN_CLIPS")
	if dir == "" {
		t.Skip("set SPAWN_CLIPS")
	}
	c, _, err := LoadConfig(filepath.Join(t.TempDir(), "detector.ini"))
	if err != nil {
		t.Fatal(err)
	}
	s := c.SwatchSet
	for _, k := range []struct {
		name   string
		armMs  int64 // before the recorded detection (0: the clip's first frame)
		det    int64 // the real spawn's detection
		start  int64
		within int64
	}{
		{"spawn_0002_223959", 0, -47, -117, 3},
		{"spawn_0005_224901", 900, -12, -131, 3},
	} {
		w, h, ti, fr, err := readClip(filepath.Join(dir, k.name+".sdclip"))
		if err != nil {
			t.Skip(err)
		}
		i := 0
		for k.armMs > 0 && i < ti && fr[ti].t-fr[i].t > k.armMs {
			i++
		}
		r := runReplay(k.name, w, h, ti-i, fr[i:], ReplaySettings{S: s, MinSpecks: s.MinSpecks, RearmMs: c.RearmMs})
		if r.fired < 0 {
			t.Errorf("%s: not detected", k.name)
			continue
		}
		det, st := r.frames[r.fired].t, r.frames[r.start].t
		if det < k.det-k.within || det > k.det+k.within || st < k.start-k.within || st > k.start+k.within {
			t.Errorf("%s: detected %d start %d, want %d / %d", k.name, det, st, k.det, k.start)
		}
		t.Logf("%s armed %d ms early: detected %d, start %d", k.name, k.armMs, det, st)
	}
}

// TestSwatchFlickHighFps: 0005 has a flick 60 ms before the spawn. Replayed
// at 480/540 fps the flick moved too little per frame to count as one and
// the start came out at -190..-202 (true -131). With flickByRate: -144.
func TestSwatchFlickHighFps(t *testing.T) {
	dir := os.Getenv("SPAWN_CLIPS")
	if dir == "" {
		t.Skip("set SPAWN_CLIPS")
	}
	c, _, err := LoadConfig(filepath.Join(t.TempDir(), "detector.ini"))
	if err != nil {
		t.Fatal(err)
	}
	s := c.SwatchSet
	w, h, ti, fr, err := readClip(filepath.Join(dir, "spawn_0005_224901.sdclip"))
	if err != nil {
		t.Skip(err)
	}
	for _, fps := range []int{240, 480, 540} {
		rf, rti := resampleFrames(fr, ti, fps)
		r := runReplay("0005", w, h, rti, rf, ReplaySettings{S: s, MinSpecks: s.MinSpecks, RearmMs: c.RearmMs})
		if r.fired < 0 {
			t.Errorf("%d fps: not detected", fps)
			continue
		}
		off := rf[rti].t - fr[ti].t
		det, st := r.frames[r.fired].t+off, r.frames[r.start].t+off
		if st < -150 || st > -125 || det < -30 {
			t.Errorf("%d fps: detected %d start %d, want start -150..-125", fps, det, st)
		}
		t.Logf("%d fps: detected %d, start %d", fps, det, st)
	}
}

// TestFlickByRate: the same flick (and the same turn) gives the same answer
// at 150 and 540 fps; never outside Swatch custom at 1440p.
func TestFlickByRate(t *testing.T) {
	run := func(s Settings, dtMs float64, perMs float64) bool {
		d := NewDetector(s, 64, 64)
		hit := false
		prev := int64(1000)
		for i := 1; i < 20; i++ {
			now := int64(1000 + float64(i)*dtMs)
			mot := turnNoise + int(perMs*float64(now-prev))
			prev = now
			if d.flickByRate(now, mot) {
				hit = true
			}
		}
		return hit
	}
	sw := Settings{SwatchStart: true, Scale: 1}
	for _, dt := range []float64{1000.0 / 150, 1000.0 / 240, 1000.0 / 540} {
		if !run(sw, dt, 33) {
			t.Errorf("flick (33 per ms) at %.1f ms frames: not seen", dt)
		}
		if run(sw, dt, 14) {
			t.Errorf("fast turn (14 per ms) at %.1f ms frames: taken for a flick", dt)
		}
	}
	if run(Settings{Scale: 1}, 1000.0/540, 33) || run(Settings{SwatchStart: true, Scale: 0.75}, 1000.0/540, 33) {
		t.Error("flickByRate must be off outside Swatch custom at 1440p")
	}
}

// TestSwatchWarmTexture: a recorded clip armed 67 ms before a false trigger on
// a carved beam (no spawn): carved texture flickering from frame to frame read
// as new specks against the one frame since arming (see warmFrames).
func TestSwatchWarmTexture(t *testing.T) {
	dir := os.Getenv("SPAWN_CLIPS")
	if dir == "" {
		t.Skip("set SPAWN_CLIPS")
	}
	c, _, err := LoadConfig(filepath.Join(t.TempDir(), "detector.ini"))
	if err != nil {
		t.Fatal(err)
	}
	s := c.SwatchSet
	w, h, ti, fr, err := readClip(filepath.Join(dir, "spawn_0004_222427.sdclip"))
	if err != nil {
		t.Skip(err)
	}
	for _, arm := range []int64{67, 60, 50, 40} {
		i := 0
		for i < ti && fr[ti].t-fr[i].t > arm {
			i++
		}
		r := runReplay("0004", w, h, ti-i, fr[i:], ReplaySettings{S: s, MinSpecks: s.MinSpecks, RearmMs: c.RearmMs})
		if r.fired >= 0 {
			t.Errorf("armed %d ms early: false trigger at %d", arm, r.frames[r.fired].t)
		}
	}
}

// TestSwatchFaintAligned: clip spawn_0009_015051 (spawn's first shards at
// -83 ms, its frame-generation twin at -84). The faint look-back used to line
// old frames up by the running slide alone, which drifts on that carved wall:
// the start came out anywhere from -45 to -102 ms depending on when the
// detector was armed. Lined up directly, it is -84 (or one frame from it).
func TestSwatchFaintAligned(t *testing.T) {
	dir := os.Getenv("SPAWN_CLIPS")
	if dir == "" {
		t.Skip("set SPAWN_CLIPS")
	}
	c, _, err := LoadConfig(filepath.Join(t.TempDir(), "detector.ini"))
	if err != nil {
		t.Fatal(err)
	}
	s := c.SwatchSet
	w, h, ti, fr, err := readClip(filepath.Join(dir, "spawn_0009_015051.sdclip"))
	if err != nil {
		t.Skip(err)
	}
	tt := fr[ti].t
	for _, arm := range []int64{1600, 1200, 900, 700, 550, 400, 300, 200} {
		i := 0
		for i < ti && tt-fr[i].t > arm {
			i++
		}
		r := runReplay("0009", w, h, ti-i, fr[i:], ReplaySettings{S: s, MinSpecks: s.MinSpecks, RearmMs: c.RearmMs})
		if r.fired < 0 {
			t.Errorf("armed %d ms early: missed", arm)
			continue
		}
		if st := r.frames[r.start].t - r.frames[ti-i].t; st < -89 || st > -83 {
			t.Errorf("armed %d ms early: start %d, want -89..-83", arm, st)
		}
	}
}

// TestSwatchTeammate: clip spawn_0009_031621. A teammate jumps through the
// view around the clip's trigger (nobody spawns there); the real spawn's
// first shards are at +486 ms. Swatch custom must not fire on the teammate,
// and must catch the spawn from its first frame, wherever it was armed.
func TestSwatchTeammate(t *testing.T) {
	dir := os.Getenv("SPAWN_CLIPS")
	if dir == "" {
		t.Skip("set SPAWN_CLIPS")
	}
	c, _, err := LoadConfig(filepath.Join(t.TempDir(), "detector.ini"))
	if err != nil {
		t.Fatal(err)
	}
	s := c.SwatchSet
	w, h, ti, fr, err := readClip(filepath.Join(dir, "spawn_0009_031621.sdclip"))
	if err != nil {
		t.Skip(err)
	}
	tt := fr[ti].t
	for _, arm := range []int64{1 << 40, 1500, 900, 400, 300} {
		i := 0
		for i < ti && tt-fr[i].t > arm {
			i++
		}
		r := runReplay("0009t", w, h, ti-i, fr[i:], ReplaySettings{S: s, MinSpecks: s.MinSpecks, RearmMs: c.RearmMs})
		if r.fired < 0 {
			t.Errorf("armed %d ms early: real spawn missed", arm)
			continue
		}
		det, st := r.frames[r.fired].t, r.frames[r.start].t
		if det < 400 {
			t.Errorf("armed %d ms early: false trigger on the teammate at %d", arm, det)
		}
		if st != 486 {
			t.Errorf("armed %d ms early: start %d, want 486", arm, st)
		}
	}
}

// TestSwatchFaintYoung: 0001_021158 (wall slowly darkening near the spawn:
// start was 3 frames early) and 0002_021449 (3-pixel first frame: start was
// a frame late) land on their first shard frame at every arming.
func TestSwatchFaintYoung(t *testing.T) {
	dir := os.Getenv("SPAWN_CLIPS")
	if dir == "" {
		t.Skip("set SPAWN_CLIPS")
	}
	c, _, err := LoadConfig(filepath.Join(t.TempDir(), "detector.ini"))
	if err != nil {
		t.Fatal(err)
	}
	s := c.SwatchSet
	for _, tc := range []struct {
		clip string
		want int64
	}{{"0001_021158", -95}, {"0002_021449", -41}, {"0003_222257", -98}} {
		w, h, ti, fr, err := readClip(filepath.Join(dir, "spawn_"+tc.clip+".sdclip"))
		if err != nil {
			t.Log(err)
			continue
		}
		tt := fr[ti].t
		for _, arm := range []int64{1 << 40, 700, 550, 400, 300, 200} {
			i := 0
			for i < ti && tt-fr[i].t > arm {
				i++
			}
			r := runReplay(tc.clip, w, h, ti-i, fr[i:], ReplaySettings{S: s, MinSpecks: s.MinSpecks, RearmMs: c.RearmMs})
			if r.fired < 0 {
				t.Errorf("%s armed %d ms early: missed", tc.clip, arm)
				continue
			}
			if st := r.frames[r.start].t - r.frames[ti-i].t; st != tc.want {
				t.Errorf("%s armed %d ms early: start %d, want %d", tc.clip, arm, st, tc.want)
			}
		}
	}
}
