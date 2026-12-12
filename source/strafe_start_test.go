package main

import (
	"os"
	"testing"
)

// The strafing clip (0001_215506, true start -41, confirmed by Hollow): at
// 100 fps the clump's own run of specks ends at an empty frame after the
// streak began, so the start must not be dragged back to the streak's first
// frame (-157 before this rule; -34 is the first frame the game draws).
func TestSwatchStartPastStrafe(t *testing.T) {
	dir := os.Getenv("SPAWN_PACK")
	if dir == "" {
		t.Skip("set SPAWN_PACK")
	}
	p, err := LoadPack(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.LoadSwatch("/nonexistent/detector_swatch.ini")
	for _, c := range p.Clips {
		if c.Name != "spawn_0001_215506.sdclip" {
			continue
		}
		runs := evalClip(c, dir, SimCond{CadenceFps: cadenceEvery, GameFps: 100}, cfg.SwatchSet, cfg.RearmMs)
		n := 0
		for _, r := range runs {
			if r.Phase == 1 && r.Arm == "a0" {
				n++
				if r.Score.BadStart || r.Score.Miss || r.Score.FalseFire || r.Score.StartErr != 0 {
					t.Fatalf("phase 1 a0: %+v", r)
				}
			}
		}
		if n != 1 {
			t.Fatalf("runs found: %d", n)
		}
		return
	}
	t.Fatal("clip not in pack")
}
