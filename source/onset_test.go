package main

import (
	"math/rand"
	"testing"
)

// Spawn onset (onset.go): on a trigger, OnsetMs must be the frame where the
// shards first jumped up near the clump - not the later frame where the
// trigger was confirmed, and not earlier frames that only had the usual
// stray specks.

// onsetRun: frames every 16 ms; a few stray specks scattered over the area
// every frame; from preFrom to spawnAt a drizzle of drizzle specks right
// where the spawn will be; from spawnAt the spawn grows (first frame 10
// specks, then 70, 120...). Returns the trigger time and its OnsetMs.
func onsetRun(t *testing.T, s Settings, spawnAt, preFrom int64, drizzle int) (trig, onset int64) {
	t.Helper()
	const W, H = 400, 400
	rng := rand.New(rand.NewSource(1))
	d := NewDetector(s, W, H)
	cluster := func(n int) [][2]int { // inside a 50x50 half-res patch at (70,70)
		pts := make([][2]int, n)
		for i := range pts {
			pts[i] = [2]int{70 + rng.Intn(50), 70 + rng.Intn(50)}
		}
		return pts
	}
	var spawn [][2]int // spawn shards stay once they appear
	for now := int64(0); now <= 900; now += 16 {
		var pts [][2]int
		for i := 0; i < 3; i++ { // stray specks anywhere, new each frame
			pts = append(pts, [2]int{10 + rng.Intn(180), 10 + rng.Intn(180)})
		}
		if preFrom >= 0 && now >= preFrom && now < spawnAt {
			pts = append(pts, cluster(drizzle)...)
		}
		if now >= spawnAt {
			switch {
			case now == spawnAt:
				spawn = append(spawn, cluster(10)...)
			case len(spawn) < 150:
				spawn = append(spawn, cluster(60)...)
			}
			pts = append(pts, spawn...)
		}
		d.LoadGray(greyImage(W, H, 200, pts, 40), W)
		if r := d.Process(now); r.Triggered {
			return now, r.OnsetMs
		}
	}
	return -1, -1
}

func TestOnsetFindsTheFirstFrame(t *testing.T) {
	s := legacyConfig().Settings
	trig, onset := onsetRun(t, s, 400, -1, 0)
	if trig < 0 {
		t.Fatal("spawn did not trigger")
	}
	t.Logf("first shards at 400, confirmed at %d, onset %d", trig, onset)
	if trig <= 400 {
		t.Fatalf("test needs the trigger after the first frame (got %d)", trig)
	}
	if onset != 400 {
		t.Errorf("onset %d, want 400 (the first frame of the shards)", onset)
	}
}

func TestOnsetIgnoresDrizzleBefore(t *testing.T) {
	// 5 stray specks per frame right where the spawn appears, for 200 ms
	// before it (like the first recorded run): not part of the spawn.
	s := legacyConfig().Settings
	trig, onset := onsetRun(t, s, 400, 200, 5)
	if trig < 0 {
		t.Fatal("spawn did not trigger")
	}
	t.Logf("drizzle 200-400, first shards at 400, confirmed at %d, onset %d", trig, onset)
	if onset != 400 {
		t.Errorf("onset %d, want 400", onset)
	}
}

func TestOnsetLimitedLookBack(t *testing.T) {
	// Straight on the look-back: the clump's spot had specks for a long
	// unbroken run before the trigger (some other effect there). The onset may
	// go back at most onsetMaxBack before the first frame above all thresholds,
	// and never later than it.
	mk := func(runFrom int64) int64 {
		d := NewDetector(legacyConfig().Settings, 400, 400)
		pts := make([][2]int32, 20)
		for i := range pts {
			pts[i] = [2]int32{int32(80 + i%5*8), int32(80 + i/5*8)}
		}
		d.centers = pts
		d.streakStart, d.runStart = 1000, 1000
		for tt := int64(600); tt <= 1048; tt += 16 {
			var p [][2]int32
			if tt >= runFrom {
				p = pts
			}
			d.onset = append(d.onset, onsetRec{t: tt, pts: p})
		}
		return d.findOnset(1048)
	}
	if got := mk(856); got != 1000-onsetMaxBack {
		t.Errorf("long run: onset %d, want %d (limited)", got, 1000-onsetMaxBack)
	}
	if got := mk(952); got != 952 {
		t.Errorf("short run: onset %d, want 952", got)
	}
	if got := mk(1032); got != 1000 {
		t.Errorf("run starting after the threshold frame: onset %d, want 1000", got)
	}
}

func TestOnsetWithConfirmMs(t *testing.T) {
	// confirm_ms delays the trigger, not the onset
	s := legacyConfig().Settings
	s.ConfirmMs = 34
	trig, onset := onsetRun(t, s, 400, -1, 0)
	t.Logf("confirm_ms 34: confirmed at %d, onset %d", trig, onset)
	if trig < 400+34 || onset != 400 {
		t.Errorf("trigger %d (want >= 434), onset %d (want 400)", trig, onset)
	}
}

func TestOnsetHighFpsDip(t *testing.T) {
	// The look-back on its own: frames every step ms, the clump's spot has
	// specks from runFrom on, except one frame at dipAt (counts flicker
	// below the cutoff for a frame at high frame rates). At 1440p, with frames
	// at most onsetGapMs apart around it, the dip doesn't break the run (50
	// fps and up); below that, and at other resolutions, it does, as before.
	mk := func(s Settings, step, runFrom, dipAt int64) int64 {
		d := NewDetector(s, 400, 400)
		pts := make([][2]int32, 20)
		for i := range pts {
			pts[i] = [2]int32{int32(80 + i%5*8), int32(80 + i/5*8)}
		}
		d.centers = pts
		d.streakStart, d.runStart = 1000, 1000
		var tt int64
		for tt = 700; tt <= 1048; tt += step {
			var p [][2]int32
			if tt >= runFrom && tt != dipAt {
				p = pts
			}
			d.onset = append(d.onset, onsetRec{t: tt, pts: p})
		}
		return d.findOnset(tt - step)
	}
	s := legacyConfig().Settings
	if got := mk(s, 2, 950, 970); got != 950 {
		t.Errorf("500 fps, one dipped frame: start %d, want 950", got)
	}
	if got := mk(s, 2, 950, -1); got != 950 {
		t.Errorf("500 fps, no dip: start %d, want 950", got)
	}
	if got := mk(s, 10, 950, 970); got != 950 {
		t.Errorf("100 fps, one dipped frame: start %d, want 950", got)
	}
	if got := mk(s, 20, 940, 980); got != 940 {
		t.Errorf("50 fps, one dipped frame: start %d, want 940", got)
	}
	if got := mk(s, 40, 900, 980); got != 1000 {
		t.Errorf("25 fps, one dipped frame: start %d, want 1000 (as before)", got)
	}
	if got := mk(s.Scaled(0.75), 2, 950, 970); got != 972 {
		t.Errorf("1080p 500 fps, one dipped frame: start %d, want 972 (as before)", got)
	}
}
