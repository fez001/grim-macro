package main

import (
	"math/rand"
	"testing"
)

// min_cloud_share (detector.go, check 6): a spawn is one cloud, so nearly all
// of a frame's new specks are in one place. Turning past a detailed wall makes
// new specks appear all over the view with only a patch of them bunched up.
// With min_cloud_share set, that doesn't trigger, and a cloud triggers on the
// same frame with the same start as without it.

// shareRun is shapeRun (shape_test.go) on a bigger view (400 x 400 half-res
// px), so a square twice the clump size is a small part of it.
func shareRun(s Settings, shape func(rng *rand.Rand, n int) [][2]int) (trig, onset int64, why string) {
	const W, H = 800, 800
	rng := rand.New(rand.NewSource(2))
	d := NewDetector(s, W, H)
	var pts [][2]int
	for now := int64(0); now <= 900; now += 16 {
		var frame [][2]int
		for i := 0; i < 3; i++ { // stray specks anywhere, new each frame
			frame = append(frame, [2]int{10 + rng.Intn(380), 10 + rng.Intn(380)})
		}
		if now >= 300 && len(pts) < 160 {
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

// A wall going by: a small bunch of specks plus three times as many spread
// over the whole view.
func scatterShape(rng *rand.Rand, n int) [][2]int {
	r := rand.New(rand.NewSource(5)) // the same specks each frame, plus new ones
	var p [][2]int
	for len(p) < n/4 {
		p = append(p, [2]int{40 + 3*r.Intn(8), 40 + 3*r.Intn(8)})
	}
	for len(p) < n {
		p = append(p, [2]int{10 + 8*r.Intn(48), 10 + 8*r.Intn(48)})
	}
	return p
}

func TestMinCloudShare(t *testing.T) {
	off := legacyConfig().Settings
	off.MinCloudShare = 0
	on := off
	on.MinCloudShare = 50

	// a cloud: the same trigger and the same start either way
	t0, o0, _ := shareRun(off, cloudShape)
	t1, o1, _ := shareRun(on, cloudShape)
	if t0 < 0 {
		t.Fatal("the cloud didn't trigger at all")
	}
	if t1 != t0 || o1 != o0 {
		t.Errorf("cloud with min_cloud_share: trigger %d onset %d, without: %d %d", t1, o1, t0, o0)
	}

	// specks all over with a small bunch: triggers without, not with
	if tr, _, _ := shareRun(off, scatterShape); tr < 0 {
		t.Fatal("scatter: the test needs it to trigger without min_cloud_share")
	}
	if tr, _, why := shareRun(on, scatterShape); tr >= 0 || why != "scatter" {
		t.Errorf("scatter with min_cloud_share: triggered at %d (held back by %q)", tr, why)
	}
}
