package main

import (
	"math/rand"
	"testing"
)

func greyImage(w, h int, bg uint8, specks [][2]int, speckVal uint8) []byte {
	img := make([]byte, w*h)
	for i := range img {
		img[i] = bg
	}
	for _, s := range specks {
		// Each speck is a 2x2 block in full-res terms, so set both pixels at
		// the full-res positions: (2*sx, 2*sy) through (2*sx+1, 2*sy+1).
		sx, sy := s[0], s[1]
		for dy := 0; dy < 2; dy++ {
			for dx := 0; dx < 2; dx++ {
				x, y := 2*sx+dx, 2*sy+dy
				if x < w && y < h {
					img[y*w+x] = speckVal
				}
			}
		}
	}
	return img
}

func TestCameraFlickGuard(t *testing.T) {
	// Scenario: 70 static specks exist. Camera flick moves them all beyond
	// drift_px. Without the totalRise guard, this would false-trigger.
	s := legacyConfig().Settings
	s.MinPixels = 60
	s.MinCells = 14
	s.SpikeRise = 40
	s.ConfirmFrames = 2

	fullW, fullH := 400, 400
	halfW, halfH := fullW/2, fullH/2

	d := NewDetector(s, fullW, fullH)

	// Create 80 specks spread across the image.
	specks := make([][2]int, 80)
	for i := range specks {
		specks[i] = [2]int{(i * 3) % halfW, (i * 7) % halfH}
	}

	// Frame 0: establish baseline with specks at original positions.
	img0 := greyImage(fullW, fullH, 200, specks, 40)
	d.LoadGray(img0, fullW)
	r := d.Process(0)
	t.Logf("frame 0: specks=%d cells=%d rise=%d totalRise=%d triggered=%v", r.Pixels, r.Cells, r.Rise, r.TotalRise, r.Triggered)

	// Let baseline establish over a few frames.
	for i := 1; i <= 10; i++ {
		d.LoadGray(img0, fullW)
		r = d.Process(int64(i) * 20)
	}
	t.Logf("after 10 frames: specks=%d cells=%d rise=%d totalRise=%d", r.Pixels, r.Cells, r.Rise, r.TotalRise)

	// Camera flick: shift all specks by 10 pixels (well beyond drift_px=3).
	shifted := make([][2]int, len(specks))
	for i, s := range specks {
		shifted[i] = [2]int{(s[0] + 10) % halfW, (s[1] + 5) % halfH}
	}
	imgFlick := greyImage(fullW, fullH, 200, shifted, 40)

	// Frame 11: flick frame. All specks appear "new" (shifted past drift).
	d.LoadGray(imgFlick, fullW)
	r = d.Process(220)
	t.Logf("flick frame 11: specks=%d cells=%d rise=%d totalRise=%d triggered=%v supp=%s",
		r.Pixels, r.Cells, r.Rise, r.TotalRise, r.Triggered, r.Suppressed)

	// Frame 12: same shifted positions, confirm frame.
	d.LoadGray(imgFlick, fullW)
	r = d.Process(236)
	t.Logf("flick frame 12: specks=%d cells=%d rise=%d totalRise=%d triggered=%v supp=%s",
		r.Pixels, r.Cells, r.Rise, r.TotalRise, r.Triggered, r.Suppressed)

	if r.Triggered {
		t.Error("camera flick should NOT trigger (totalRise guard should block it)")
	}
}

func TestRealSpawnStillTriggers(t *testing.T) {
	// Scenario: 20 static specks exist, then 100 NEW specks appear (spawn).
	// Must still trigger.
	s := legacyConfig().Settings
	s.MinPixels = 60
	s.MinCells = 14
	s.SpikeRise = 40
	s.ConfirmFrames = 2

	fullW, fullH := 400, 400
	halfW, halfH := fullW/2, fullH/2

	d := NewDetector(s, fullW, fullH)

	// 20 static specks.
	staticSpecks := make([][2]int, 20)
	for i := range staticSpecks {
		staticSpecks[i] = [2]int{(i * 5) % halfW, (i * 11) % halfH}
	}
	img0 := greyImage(fullW, fullH, 200, staticSpecks, 40)

	// Establish baseline over 10 frames.
	for i := 0; i <= 10; i++ {
		d.LoadGray(img0, fullW)
		d.Process(int64(i) * 20)
	}

	// Spawn: add 120 new specks (keep old ones too).
	spawnSpecks := make([][2]int, 120)
	for i := range spawnSpecks {
		spawnSpecks[i] = [2]int{50 + (i*3)%100, 50 + (i*7)%100}
	}
	allSpecks := append(staticSpecks, spawnSpecks...)
	imgSpawn := greyImage(fullW, fullH, 200, allSpecks, 40)

	// Frame 11: spawn appears.
	d.LoadGray(imgSpawn, fullW)
	r := d.Process(220)
	t.Logf("spawn frame 11: specks=%d cells=%d rise=%d totalRise=%d triggered=%v supp=%s",
		r.Pixels, r.Cells, r.Rise, r.TotalRise, r.Triggered, r.Suppressed)

	// Frame 12: spawn persists (confirm frame).
	d.LoadGray(imgSpawn, fullW)
	r = d.Process(236)
	t.Logf("spawn frame 12: specks=%d cells=%d rise=%d totalRise=%d triggered=%v",
		r.Pixels, r.Cells, r.Rise, r.TotalRise, r.Triggered)

	if !r.Triggered {
		t.Error("real spawn should trigger")
	}
}

// Near-featureless background (flat snow) with fresh noise every frame, like
// a compressed stream. The camera tracker must not invent movement, and a
// spawn must still trigger.
func TestFlatNoisySpawn(t *testing.T) {
	s := legacyConfig().Settings
	fullW, fullH := 400, 400
	rng := rand.New(rand.NewSource(5))
	frame := func(specks [][2]int) []byte {
		img := greyImage(fullW, fullH, 200, specks, 40)
		for i := range img {
			if img[i] == 200 {
				img[i] = uint8(196 + rng.Intn(9))
			}
		}
		return img
	}
	d := NewDetector(s, fullW, fullH)
	maxShiftSeen := 0
	for i := 0; i < 30; i++ {
		d.LoadGray(frame(nil), fullW)
		r := d.Process(int64(i) * 16)
		maxShiftSeen = max(maxShiftSeen, r.ShiftX, -r.ShiftX, r.ShiftY, -r.ShiftY)
		if r.Triggered {
			t.Fatalf("quiet frame %d triggered", i)
		}
	}
	sp := make([][2]int, 120)
	for i := range sp {
		sp[i] = [2]int{20 + (i*13)%160, 20 + (i*29)%160}
	}
	trig := false
	for i := 0; i < 3; i++ {
		d.LoadGray(frame(sp), fullW)
		r := d.Process(int64(30+i) * 16)
		maxShiftSeen = max(maxShiftSeen, r.ShiftX, -r.ShiftX, r.ShiftY, -r.ShiftY)
		t.Logf("spawn f%d: shards=%d cells=%d rise=%d shift=%d,%d motion=%d trig=%v supp=%q",
			i, r.Pixels, r.Cells, r.Rise, r.ShiftX, r.ShiftY, r.Motion, r.Triggered, r.Suppressed)
		trig = trig || r.Triggered
	}
	if maxShiftSeen > 1 {
		t.Errorf("tracker invented movement on a flat view: %d", maxShiftSeen)
	}
	if !trig {
		t.Error("spawn on flat noisy background did not trigger")
	}
}
