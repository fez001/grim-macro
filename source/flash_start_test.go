package main

import (
	"os"
	"testing"
)

// 0005_224901 (true start -131): after the flash at -200, at 100 fps (phase
// 2) the base was a single softer frame and the start came out -148, two
// frames early. With the sharpest early steady frame as the base it is the
// first frame drawn after the true start (-122).
func TestSwatchStartAfterFlash(t *testing.T) {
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
		if c.Name != "spawn_0005_224901.sdclip" {
			continue
		}
		runs := evalClip(c, dir, SimCond{CadenceFps: cadenceEvery, GameFps: 100}, cfg.SwatchSet, cfg.RearmMs)
		n := 0
		for _, r := range runs {
			if r.Phase == 2 && r.Arm == "a400" {
				n++
				if r.Score.BadStart || r.Score.Miss || r.Score.FalseFire || r.Score.StartErr != 0 {
					t.Fatalf("phase 2 a400: %+v", r)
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
