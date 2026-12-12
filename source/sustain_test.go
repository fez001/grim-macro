package main

import (
	"math/rand"
	"testing"
)

// Must stick around the spawn (sustain.go): only at 1440p, and a wall whose
// dark texture swings by hundreds of pixels a frame no longer resets a spawn
// that keeps growing.
func TestSustainLocalOnlyAt1440p(t *testing.T) {
	s := legacyConfig().Settings
	if !sustainLocalOn(s) || !sustainLocalOn(s.Scaled(1)) || sustainLocalOn(s.Scaled(0.75)) || sustainLocalOn(s.Scaled(1.5)) {
		t.Error("must-stick around the spawn should be on at 1440p only")
	}
}

func TestSustainLocalBusyWall(t *testing.T) {
	// a dark-textured strip far from the spawn, half of whose specks cross
	// the contrast cutoff in some frames and not others
	wall := func(now int64, img []byte, rng *rand.Rand) {
		v := uint8(186) // just under the cutoff (200-24)
		if (now/8)%2 == 0 {
			v = 182 // ...and just past it
		}
		for y := 300; y < 396; y += 4 {
			for x := 4; x < 396; x += 4 {
				img[y*400+x], img[y*400+x+1] = v, v
			}
		}
	}
	run := func(on bool) ([]bool, int64) {
		sustainLocalEnabled = on
		defer func() { sustainLocalEnabled = true }()
		tr, at, _ := faintRun(t, legacyConfig().Settings, 8, 400, nil, wall)
		return tr, at
	}
	_, before := run(false)
	_, now := run(true)
	t.Logf("trigger %d before, %d now", before, now)
	if now < 0 || (before >= 0 && now > before) {
		t.Errorf("trigger %d, was %d: must never come later", now, before)
	}
}
