package main

import (
	"math/rand"
	"strings"
	"testing"
)

// Arm (detector.go): ready from the second frame after arming, instead of
// refresh_ms later.

// armRun feeds frames every 8 ms from armAt on (a cloud starts appearing at
// 300 ms, see cloudShape) to a detector reset with Arm or with Rebaseline.
// Returns the trigger time and the spawn start found (-1: no detection).
func armRun(s Settings, armAt int64, arm bool) (trig, onset int64) {
	const W, H = 400, 400
	rng := rand.New(rand.NewSource(2))
	d := NewDetector(s, W, H)
	if arm {
		d.Arm()
	} else {
		d.Rebaseline()
	}
	var pts [][2]int
	for now := int64(0); now <= 900; now += 8 {
		var frame [][2]int
		for i := 0; i < 3; i++ { // stray specks anywhere, new each frame
			frame = append(frame, [2]int{10 + rng.Intn(180), 10 + rng.Intn(180)})
		}
		if now >= 300 && len(pts) < 120 {
			pts = cloudShape(rng, len(pts)+10)
		}
		if now < armAt {
			continue
		}
		frame = append(frame, pts...)
		d.LoadGray(greyImage(W, H, 200, frame, 40), W)
		if r := d.Process(now); r.Triggered {
			return now, r.OnsetMs
		}
	}
	return -1, -1
}

func TestArmReadyAtOnce(t *testing.T) {
	s := legacyConfig().Settings
	_, want := armRun(s, 0, false) // armed 300 ms before the cloud, the old way
	if want < 300 || want > 340 {
		t.Fatalf("reference start %d, the cloud starts at 300", want)
	}
	// armed long before: exactly the same either way
	for _, at := range []int64{0, 48, 96} {
		if _, got := armRun(s, at, true); got != want {
			t.Errorf("Arm at %d ms (%d ms before the cloud): start %d, want %d", at, 300-at, got, want)
		}
	}
	// armed shortly before: Arm finds the same start; the old way was late or blind
	for _, at := range []int64{200, 248, 272} {
		_, got := armRun(s, at, true)
		if got != want {
			t.Errorf("Arm at %d ms (%d ms before the cloud): start %d, want %d", at, 300-at, got, want)
		}
		// (without the faint look-back, which reads the stored frames
		// themselves and so can see before the old way could)
		faintOnsetEnabled = false
		_, old := armRun(s, at, false)
		faintOnsetEnabled = true
		if old == want {
			t.Errorf("Rebaseline at %d ms: found the same start; the test should show the difference", at)
		}
	}
}

// After Arm's first refresh_ms, the results are those of a detector that
// was never reset that way: same frames, same numbers.
func TestArmSettlesToNormal(t *testing.T) {
	const W, H = 400, 400
	s := legacyConfig().Settings
	a, b := NewDetector(s, W, H), NewDetector(s, W, H)
	b.Arm()
	rng := rand.New(rand.NewSource(4))
	var pts [][2]int
	for now := int64(0); now <= 1500; now += 8 {
		var frame [][2]int
		for i := 0; i < 5; i++ {
			frame = append(frame, [2]int{10 + rng.Intn(180), 10 + rng.Intn(180)})
		}
		if now >= 700 && len(pts) < 120 {
			pts = cloudShape(rng, len(pts)+10)
		}
		frame = append(frame, pts...)
		img := greyImage(W, H, 200, frame, 40)
		a.LoadGray(img, W)
		ra := a.Process(now)
		b.LoadGray(img, W)
		rb := b.Process(now)
		if now >= 2*int64(s.RefreshMs)+histSpanMs && ra != rb {
			t.Fatalf("at %d ms: plain %+v, after Arm %+v", now, ra, rb)
		}
	}
	if b.warm {
		t.Error("still in its first refresh_ms after 1.5 s")
	}
}

// A flick during Arm's first refresh_ms: back to waiting, as after any flick.
func TestArmFlickWaits(t *testing.T) {
	const W, H = 400, 400
	s := legacyConfig().Settings
	d := NewDetector(s, W, H)
	d.Arm()
	// a view of big bright and dark blocks, and a quite different one
	view := func(k int) []byte {
		img := make([]byte, W*H)
		for y := 0; y < H; y++ {
			for x := 0; x < W; x++ {
				img[y*W+x] = uint8(120 + 80*(((x+37*k)/(50+20*k)+(y+53*k)/(40+30*k))%2))
			}
		}
		return img
	}
	for now := int64(0); now < 40; now += 8 {
		d.LoadGray(view(0), W)
		d.Process(now)
	}
	if !d.warm {
		t.Fatal("not in Arm's first refresh_ms")
	}
	d.LoadGray(view(1), W)
	if r := d.Process(40); r.Motion <= s.MaxMotion {
		t.Fatalf("the test needs a change the detector can't follow (motion %d, max_motion %d)", r.Motion, s.MaxMotion)
	}
	if d.warm {
		t.Error("still comparing against the first frame after a flick")
	}
}

func TestLateSight(t *testing.T) {
	for _, c := range []struct {
		since, onset, after int64
		late                bool
	}{
		{1000, 1040, 40, true}, {1000, 1099, 99, true}, {1000, 1100, 100, false}, {1000, 5000, 4000, false},
		{1000, 990, 0, true}, // (can't be before it could see; never negative)
		{-1, 1040, 0, false}, // unknown
		{1000, 0, 0, false},  // no start found
	} {
		if after, late := lateSight(c.since, c.onset); after != c.after || late != c.late {
			t.Errorf("seeing since %d, start %d: got %d %v, want %d %v", c.since, c.onset, after, late, c.after, c.late)
		}
	}
}

// SeeingSince: -1 until there's a frame to compare with, then the first such
// frame, and again from scratch after a flick or a reset.
func TestSeeingSince(t *testing.T) {
	const W, H = 400, 400
	s := legacyConfig().Settings
	img := greyImage(W, H, 200, nil, 40)
	step := func(d *Detector, now int64) int64 {
		d.LoadGray(img, W)
		d.Process(now)
		return d.SeeingSince()
	}
	d := NewDetector(s, W, H)
	if got := d.SeeingSince(); got != -1 {
		t.Errorf("new detector: %d", got)
	}
	// the normal way: nothing to compare with until a frame is refresh_ms old
	for now := int64(0); now < int64(s.RefreshMs); now += 10 {
		if got := step(d, now); got != -1 {
			t.Fatalf("at %d ms: seeing since %d", now, got)
		}
	}
	for now := int64(s.RefreshMs); now < 400; now += 10 {
		if got := step(d, now); got != int64(s.RefreshMs) {
			t.Fatalf("at %d ms: seeing since %d, want %d", now, got, s.RefreshMs)
		}
	}
	// after Arm: from the second frame on
	d.Arm()
	if got := d.SeeingSince(); got != -1 {
		t.Errorf("right after Arm: %d", got)
	}
	if got := step(d, 1000); got != -1 {
		t.Errorf("first frame after Arm: %d", got)
	}
	for now := int64(1010); now < 1400; now += 10 {
		if got := step(d, now); got != 1010 {
			t.Fatalf("at %d ms after Arm: seeing since %d, want 1010", now, got)
		}
	}
	d.Rebaseline()
	if got := d.SeeingSince(); got != -1 {
		t.Errorf("after Rebaseline: %d", got)
	}
}

func TestTriggerSummary(t *testing.T) {
	s := legacyConfig().Settings
	s.MinSpecks, s.MinClump, s.ClumpPx, s.MinSpread, s.MinCloudShare = 16, 16, 160, 72, 50
	got := TriggerSummary(s)
	for _, want := range []string{">= 16 separate shards", ">= 16 in one 160 px clump spread over >= 72 px", ">= 50% of them in one 320 px square"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing %q", got, want)
		}
	}
	s.MinSpread, s.MinCloudShare = 0, 0
	if got := TriggerSummary(s); strings.Contains(got, "spread") || strings.Contains(got, "square") {
		t.Errorf("checks that are off are listed: %q", got)
	}
}
