package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTunedMissingFileIsOff(t *testing.T) {
	dir := t.TempDir()
	c := DefaultConfig()
	c.Tuned = true
	c.LoadTuned(TunedPath(filepath.Join(dir, "detector.ini")))
	if c.TunedOn() {
		t.Fatal("no detector_tuned.ini: the tuned profile can't be on")
	}
	if _, err := os.Stat(TunedPath(filepath.Join(dir, "detector.ini"))); !os.IsNotExist(err) {
		t.Fatal("LoadTuned must not write the file (only tuning does)")
	}
}

func TestTunedSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	ini := filepath.Join(dir, "detector.ini")
	c := DefaultConfig()
	c.LoadSwatch(SwatchPath(ini))
	s := c.SwatchSet
	s.MaxTurn, s.ConfirmMs, s.CadenceFps, s.StartOffsetMs = 32, 34, 144, -8
	s.TuneOn, s.TuneCurve = true, "64:80,128:136"
	if err := SaveTunedSettings(TunedPath(ini), s); err != nil {
		t.Fatal(err)
	}
	d := DefaultConfig()
	d.Tuned = true
	d.LoadTuned(TunedPath(ini))
	if !d.TunedOn() {
		t.Fatalf("tuned profile should be on: %q", d.TunedErr)
	}
	g := d.TunedSet
	if g.MaxTurn != 32 || g.ConfirmMs != 34 || g.CadenceFps != 144 || g.StartOffsetMs != -8 || !g.SwatchStart || !g.TuneOn || g.TuneCurve != "64:80,128:136" {
		t.Fatalf("round trip lost values: %+v", g)
	}
	if g.MinThickness != s.MinThickness || g.SpeckContrast != s.SpeckContrast {
		t.Fatalf("detection values differ")
	}
}

func TestTunedPrecedence(t *testing.T) {
	dir := t.TempDir()
	ini := filepath.Join(dir, "detector.ini")
	c := DefaultConfig()
	c.LoadSwatch(SwatchPath(ini))
	s := c.SwatchSet
	s.CadenceFps = 240
	SaveTunedSettings(TunedPath(ini), s)
	c.Swatch, c.Tuned = true, true
	c.LoadTuned(TunedPath(ini))
	if c.DetSettings().CadenceFps != 240 {
		t.Fatal("tuned beats Swatch custom")
	}
	c.Tuned = false
	if c.DetSettings().CadenceFps != 0 {
		t.Fatal("Swatch custom never has the rails")
	}
	c.Swatch = false
	if c.DetSettings().CadenceFps != 0 || c.DetSettings().SwatchStart {
		t.Fatal("detector.ini never has the rails or Swatch logic")
	}
}

func TestTunedFileRejectsOtherKeys(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "detector_tuned.ini")
	os.WriteFile(p, []byte("press_delay = 3\n"), 0644)
	c := DefaultConfig()
	c.Tuned = true
	c.LoadTuned(p)
	if c.TunedOn() || !strings.Contains(c.TunedErr, "press_delay") {
		t.Fatalf("other keys must be refused: %q", c.TunedErr)
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-4 }

func TestLockedROI(t *testing.T) {
	d := DefaultConfig()
	// 16:9: exactly the default fractions
	x, y, w, h := lockedROI(2560, 1440)
	if !near(x, d.ROIX) || !near(y, d.ROIY) || !near(w, d.ROIW) || !near(h, d.ROIH) {
		t.Fatalf("16:9 %v %v %v %v", x, y, w, h)
	}
	// 21:9 3440x1440: the centred 2560 px are the 16:9 part
	x, y, w, h = lockedROI(3440, 1440)
	if !near(x*3440, 440+0.16*2560) || !near(w*3440, 0.48*2560) || !near(y, d.ROIY) || !near(h, d.ROIH) {
		t.Fatalf("21:9 %v %v %v %v", x*3440, y, w*3440, h)
	}
	// 16:10 1920x1200: the centred 1080 rows are the 16:9 part
	x, y, w, h = lockedROI(1920, 1200)
	if !near(x, d.ROIX) || !near(w, d.ROIW) || !near(y*1200, 60+0.0417*1080) || !near(h*1200, 0.4938*1080) {
		t.Fatalf("16:10 %v %v %v %v", x, y*1200, w, h*1200)
	}
}
