package main

import (
	"math/rand"
	"testing"
)

// min_spread (detector.go, check 5): a spawn is a cloud of shards; HUD text
// appearing is a flat row of specks and a pole or a character's edge a thin
// column. With min_spread set, the rows and columns don't trigger, and a
// cloud triggers on the same frame with the same start as without it.

// shapeRun: frames every 16 ms over a plain background; from 300 ms on, the
// specks of shape(n) appear and stay (n grows each frame, like a spawn).
// Returns the trigger time, its onset, and the last reason a frame was held
// back.
func shapeRun(s Settings, shape func(rng *rand.Rand, n int) [][2]int) (trig, onset int64, why string) {
	const W, H = 400, 400
	rng := rand.New(rand.NewSource(2))
	d := NewDetector(s, W, H)
	var pts [][2]int
	for now := int64(0); now <= 900; now += 16 {
		var frame [][2]int
		for i := 0; i < 3; i++ { // stray specks anywhere, new each frame
			frame = append(frame, [2]int{10 + rng.Intn(180), 10 + rng.Intn(180)})
		}
		if now >= 300 && len(pts) < 120 {
			pts = shape(rng, len(pts)+20)
		}
		frame = append(frame, pts...)
		d.LoadGray(greyImage(W, H, 200, frame, 40), W)
		r := d.Process(now)
		if r.Suppressed != "" {
			why = r.Suppressed
		}
		if r.Triggered {
			return now, r.OnsetMs, why
		}
	}
	return -1, -1, why
}

// A cloud: separate specks scattered over a 60x60 half-res patch.
func cloudShape(rng *rand.Rand, n int) [][2]int {
	r := rand.New(rand.NewSource(9)) // the same specks each frame, plus new ones
	var p [][2]int
	for len(p) < n {
		p = append(p, [2]int{60 + 3*r.Intn(20), 60 + 3*r.Intn(20)})
	}
	return p
}

// A row, like a line of text: two lines of specks 3 px apart, 6 px tall.
func rowShape(rng *rand.Rand, n int) [][2]int {
	var p [][2]int
	for i := 0; len(p) < n && i < 40; i++ {
		p = append(p, [2]int{40 + 3*i, 100}, [2]int{40 + 3*i, 103})
	}
	return p
}

// A column: the same, standing up.
func columnShape(rng *rand.Rand, n int) [][2]int {
	var p [][2]int
	for i := 0; len(p) < n && i < 40; i++ {
		p = append(p, [2]int{100, 40 + 3*i}, [2]int{103, 40 + 3*i})
	}
	return p
}

func TestMinSpread(t *testing.T) {
	off := legacyConfig().Settings
	off.MinSpread = 0
	on := off
	on.MinSpread = 50 // screen px

	// a cloud: the same trigger and the same start either way
	t0, o0, _ := shapeRun(off, cloudShape)
	t1, o1, _ := shapeRun(on, cloudShape)
	if t0 < 0 {
		t.Fatal("the cloud didn't trigger at all")
	}
	if t1 != t0 || o1 != o0 {
		t.Errorf("cloud with min_spread: trigger %d onset %d, without: %d %d", t1, o1, t0, o0)
	}

	for name, shape := range map[string]func(*rand.Rand, int) [][2]int{"row": rowShape, "column": columnShape} {
		if tr, _, _ := shapeRun(off, shape); tr < 0 {
			t.Fatalf("%s: the test needs it to trigger without min_spread", name)
		}
		if tr, _, why := shapeRun(on, shape); tr >= 0 || why != "shape" {
			t.Errorf("%s with min_spread: triggered at %d (held back by %q)", name, tr, why)
		}
	}
}

// spread() measures the middle 80% of the specks in the densest clump square.
func TestSpreadMeasure(t *testing.T) {
	s := legacyConfig().Settings
	d := NewDetector(s, 400, 400)
	d.centers = d.centers[:0]
	for i := 0; i < 20; i++ {
		d.centers = append(d.centers, [2]int32{int32(50 + 2*i), int32(60 + i%2)}) // 40 px wide, 1 tall (half-res)
	}
	if w, h := d.spread(); w < 2*30 || w > 2*40 || h > 2*1 {
		t.Errorf("row: spread %d x %d screen px", w, h)
	}
	if n := testing.AllocsPerRun(50, func() { d.spread() }); n != 0 {
		t.Errorf("%v allocations", n)
	}
}
