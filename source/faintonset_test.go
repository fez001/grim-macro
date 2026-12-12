package main

import (
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

// Faint first frames (onset.go): at 1440p the start search also counts the
// spawn's first, fainter frames, which detection's speck_contrast misses
// (washed-out pictures: high brightness/gamma, HDR, upscaling, frame gen).
// It never changes what triggers or when, and never runs at other
// resolutions.

// faintRun: frames every step ms over a wall of brightness 200. From spawnAt
// a cloud of shards fades in: its first frames only fade darker than the
// wall (wall-fade[0], wall-fade[1], ...), then full shards (40) that keep
// coming. extra adds anything else to a frame's picture. Returns every
// frame's trigger flag and the first trigger's time and OnsetMs.
func faintRun(t *testing.T, s Settings, step, spawnAt int64, fade []int, extra func(now int64, img []byte, rng *rand.Rand)) (trig []bool, at, onset int64) {
	t.Helper()
	const W, H = 400, 400
	rng := rand.New(rand.NewSource(7))
	d := NewDetector(s, W, H)
	d.Arm()
	var spawn [][2]int // half-res speck positions: shards stay once they appear
	at, onset = -1, -1
	for now := int64(0); now <= 1000; now += step {
		if now >= spawnAt && len(spawn) < 150 {
			n := 60
			if now == spawnAt {
				n = 14
			}
			for i := 0; i < n; i++ {
				spawn = append(spawn, [2]int{70 + rng.Intn(60), 70 + rng.Intn(60)})
			}
		}
		img := greyImage(W, H, 200, nil, 0)
		if now >= spawnAt {
			k := int((now - spawnAt) / step)
			v := uint8(40)
			if k < len(fade) {
				v = uint8(200 - fade[k])
			}
			for _, p := range spawn {
				for dy := 0; dy < 2; dy++ {
					for dx := 0; dx < 2; dx++ {
						img[(2*p[1]+dy)*W+2*p[0]+dx] = v
					}
				}
			}
		}
		if extra != nil {
			extra(now, img, rng)
		}
		d.LoadGray(img, W)
		r := d.Process(now)
		trig = append(trig, r.Triggered)
		if r.Triggered && at < 0 {
			at, onset = now, r.OnsetMs
		}
	}
	return
}

// both runs the same frames with the faint look-back off and on, and checks
// the triggers are the same.
func faintBoth(t *testing.T, s Settings, step, spawnAt int64, fade []int, extra func(int64, []byte, *rand.Rand)) (at, plain, faint int64) {
	t.Helper()
	faintOnsetEnabled = false
	tr0, at0, on0 := faintRun(t, s, step, spawnAt, fade, extra)
	faintOnsetEnabled = true
	tr1, at1, on1 := faintRun(t, s, step, spawnAt, fade, extra)
	if at0 < 0 {
		t.Fatal("spawn did not trigger")
	}
	if at0 != at1 || len(tr0) != len(tr1) {
		t.Fatalf("trigger changed: %d without the faint look-back, %d with it", at0, at1)
	}
	for i := range tr0 {
		if tr0[i] != tr1[i] {
			t.Fatalf("frame %d: triggered %v without the faint look-back, %v with it", i, tr0[i], tr1[i])
		}
	}
	return at0, on0, on1
}

func TestFaintOnsetFindsFadeIn(t *testing.T) {
	s := legacyConfig().Settings                // speck_contrast 24: the first two frames (14, 19 darker) don't pass it
	for _, step := range []int64{16, 8, 4, 2} { // 60 to 500 fps
		at, plain, faint := faintBoth(t, s, step, 400, []int{14, 19}, nil)
		t.Logf("every %d ms: trigger %d, start without %d, with %d", step, at, plain, faint)
		if plain != 400+2*step {
			t.Errorf("every %d ms: plain start %d, want %d (first frame past speck_contrast)", step, plain, 400+2*step)
		}
		if faint != 400 {
			t.Errorf("every %d ms: start %d, want 400 (the first faint frame)", step, faint)
		}
	}
}

func TestFaintOnsetNoFadeUnchanged(t *testing.T) {
	// shards dark from the first frame: nothing earlier to find
	at, plain, faint := faintBoth(t, legacyConfig().Settings, 8, 400, nil, nil)
	if plain != 400 || faint != 400 {
		t.Errorf("trigger %d: start %d / %d, want 400", at, plain, faint)
	}
}

func TestFaintOnsetOnlyAt1440p(t *testing.T) {
	for _, k := range []float64{0.75, 1.5} { // 1080p, 4K
		s := legacyConfig().Settings.Scaled(k)
		at, plain, faint := faintBoth(t, s, 8, 400, []int{14, 19}, nil)
		if faint != plain {
			t.Errorf("x%g: start %d with the faint look-back, %d without (trigger %d): must not change", k, faint, plain, at)
		}
	}
	if !faintOnsetOn(legacyConfig().Settings.Scaled(1)) || !faintOnsetOn(legacyConfig().Settings) {
		t.Error("faint look-back off at 1440p")
	}
}

func TestFaintOnsetIgnoresSomethingPassing(t *testing.T) {
	// a faint dark thing drifts through where the spawn appears, right up to
	// it: not shards fading in, so the start stays where the plain look-back has it
	extra := func(now int64, img []byte, _ *rand.Rand) {
		if now < 280 || now >= 400 {
			return
		}
		x0 := 140 + int(now-280)/4 // full-res px
		for y := 150; y < 230; y++ {
			for x := x0; x < x0+6; x++ {
				img[y*400+x] = 186
			}
		}
	}
	at, plain, faint := faintBoth(t, legacyConfig().Settings, 8, 400, nil, extra)
	t.Logf("trigger %d, start %d / %d", at, plain, faint)
	if faint < plain {
		t.Errorf("start moved earlier to %d (plain %d) by something passing through", faint, plain)
	}
}

func TestFaintOnsetNoisyPicture(t *testing.T) {
	// grain on the whole picture (noisy capture, film grain): the cutoff
	// rises above the noise; the start must never come out before the spawn
	extra := func(now int64, img []byte, rng *rand.Rand) {
		for i := range img {
			img[i] = uint8(int(img[i]) + rng.Intn(13) - 6)
		}
	}
	at, plain, faint := faintBoth(t, legacyConfig().Settings, 8, 400, []int{16, 22}, extra)
	t.Logf("trigger %d, start %d / %d", at, plain, faint)
	if faint < 400 || faint > plain {
		t.Errorf("start %d, want between 400 and %d", faint, plain)
	}
}

// The real clips this was made for (not shipped: 20 MB). With the ini they
// were recorded with, the start must land on the frame the shards first
// show (measured frame by frame), and the triggers must not change.
//
//	SPAWN_CLIPS=dir SPAWN_INI=detector.ini go test -run FaintOnsetRealClips -v
func TestFaintOnsetRealClips(t *testing.T) {
	dir, ini := os.Getenv("SPAWN_CLIPS"), os.Getenv("SPAWN_INI")
	if dir == "" || ini == "" {
		t.Skip("set SPAWN_CLIPS and SPAWN_INI")
	}
	cfg, _, err := LoadConfig(tempCopy(t, ini))
	if err != nil {
		t.Fatal(err)
	}
	s := cfg.DetSettings()
	want := map[string]int64{
		"spawn_0001_053537.sdclip": -85,  // ~100 fps capture, normal picture
		"spawn_0007_213538.sdclip": -127, // ~180 fps, 480 Hz frame gen, washed out
		// one video replayed three times (~60 fps): the same spawn, so the same
		// first frame; in 0008 a dipped frame put the trigger 66 ms later
		"spawn_0007_091835.sdclip": -135,
		"spawn_0008_091849.sdclip": -201,
		"spawn_0009_091901.sdclip": -135,
		// spawn right over the back wall's closing disc (moving seams); its
		// first frame is at about -85, the next captured frame -77
		"spawn_0010_094917.sdclip": -77,
	}
	for name, start := range want {
		w, h, ti, frames, err := readClip(filepath.Join(dir, name))
		if err != nil {
			t.Logf("%s: %v", name, err)
			continue
		}
		rs := ReplaySettings{S: s, MinSpecks: s.MinSpecks, RearmMs: cfg.RearmMs}
		faintOnsetEnabled = false
		a := runReplay(name, w, h, ti, frames, rs)
		faintOnsetEnabled = true
		b := runReplay(name, w, h, ti, frames, rs)
		for i := range a.frames {
			if a.frames[i].fired != b.frames[i].fired || a.frames[i].res.Triggered != b.frames[i].res.Triggered {
				t.Fatalf("%s frame %d: trigger changed", name, i)
			}
		}
		if b.fired < 0 {
			t.Fatalf("%s: no detection", name)
		}
		t.Logf("%s: detected %+d ms, start %+d ms (was %+d)", name, b.frames[b.fired].t, b.frames[b.start].t, a.frames[a.start].t)
		if b.frames[b.fired].t != 0 {
			t.Errorf("%s: detected at %+d ms, want 0 (the frame it was saved for)", name, b.frames[b.fired].t)
		}
		if b.frames[b.start].t != start {
			t.Errorf("%s: start %+d ms, want %+d", name, b.frames[b.start].t, start)
		}
	}
}

func TestFaintOnsetMovingSceneryBehind(t *testing.T) {
	// the back wall's disc closing behind the spawn: faint dark seams sliding
	// slowly across where the spawn appears, from long before it. They must
	// be left out, so the spawn's faint first frame is still found, and
	// the triggers must not change
	seams := func(now int64, img []byte, _ *rand.Rand) {
		for k := 0; k < 3; k++ {
			x0 := 120 + 40*k + int(now)/40 // full-res px, ~25 px a second
			for y := 130; y < 270; y++ {
				for x := x0; x < x0+3; x++ {
					if img[y*400+x] == 200 {
						img[y*400+x] = 186
					}
				}
			}
		}
	}
	for _, step := range []int64{16, 8, 4, 2} {
		run := func(on bool) ([]bool, int64, int64) {
			faintMovingOn = on
			defer func() { faintMovingOn = true }()
			return faintRun(t, legacyConfig().Settings, step, 400, []int{14, 19}, seams)
		}
		tr0, at0, old := run(false)
		tr1, at1, now := run(true)
		if at0 < 0 || at0 != at1 || len(tr0) != len(tr1) {
			t.Fatalf("every %d ms: trigger %d without, %d with", step, at0, at1)
		}
		for i := range tr0 {
			if tr0[i] != tr1[i] {
				t.Fatalf("every %d ms: frame %d trigger changed", step, i)
			}
		}
		t.Logf("every %d ms: trigger %d, start %d before, %d now", step, at0, old, now)
		if now != 400 {
			t.Errorf("every %d ms: start %d, want 400", step, now)
		}
	}
}

func TestFaintOnsetMovingNothingUnchanged(t *testing.T) {
	// nothing behind the spawn: exactly as without the moving-scenery check
	for _, step := range []int64{16, 8, 4, 2} {
		faintMovingOn = false
		_, _, a := faintRun(t, legacyConfig().Settings, step, 400, []int{14, 19}, nil)
		faintMovingOn = true
		_, _, b := faintRun(t, legacyConfig().Settings, step, 400, []int{14, 19}, nil)
		if a != b {
			t.Errorf("every %d ms: start %d, was %d", step, b, a)
		}
	}
}
