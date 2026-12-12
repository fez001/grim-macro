package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The Swatch-only checks: on in Swatch custom (also for a detector_swatch.ini
// written before they existed), 0 in detector.ini, and never at 1080p.
func TestSwatchChecksOnlySwatch1440(t *testing.T) {
	ini := filepath.Join(t.TempDir(), "detector.ini")
	os.WriteFile(SwatchPath(ini), []byte("resolution = auto\nmin_cloud_share = 55\n"), 0644) // an older file
	c, _, err := LoadConfig(ini)
	if err != nil || c.SwatchErr != "" {
		t.Fatal(err, c.SwatchErr)
	}
	if c.Settings.SteadyCloudShare != 0 || c.Settings.MinThickness != 0 {
		t.Errorf("detector.ini: %d %d", c.Settings.SteadyCloudShare, c.Settings.MinThickness)
	}
	if c.SwatchSet.SteadyCloudShare != 45 || c.SwatchSet.MinThickness != 20 {
		t.Errorf("older swatch ini: %d %d", c.SwatchSet.SteadyCloudShare, c.SwatchSet.MinThickness)
	}
	os.WriteFile(SwatchPath(ini), []byte("steady_cloud_share = 0\nmin_thickness = 0\n"), 0644)
	c2, _, _ := LoadConfig(ini)
	if c2.SwatchErr != "" || c2.SwatchSet.SteadyCloudShare != 0 || c2.SwatchSet.MinThickness != 0 {
		t.Errorf("0 turns them off: %q %+v", c2.SwatchErr, c2.SwatchSet)
	}
	// at 1080p the checks are off: the share is min_cloud_share, no line check
	d := NewDetector(c.SwatchSet.Scaled(0.75), 64, 64)
	d.seeSince, d.runStart, d.streakStart = 0, 1000, 1000
	if got := d.cloudShareNeeded(); got != c.SwatchSet.MinCloudShare {
		t.Errorf("1080p share %d", got)
	}
	d = NewDetector(c.SwatchSet, 64, 64)
	d.seeSince, d.runStart, d.streakStart = 0, 1000, 1000
	if got := d.cloudShareNeeded(); got != 45 {
		t.Errorf("1440p steady share %d", got)
	}
	d.seeSince = 980 // streak began right as the view could be seen again
	if got := d.cloudShareNeeded(); got != 55+swatchCloudExtra {
		t.Errorf("1440p after a flick %d", got)
	}
}

// thickness: a line of specks is thin, a cloud isn't.
func TestThickness(t *testing.T) {
	c, _, _ := LoadConfig(filepath.Join(t.TempDir(), "detector.ini"))
	d := NewDetector(c.SwatchSet, 400, 400)
	d.centers = d.centers[:0]
	for i := 0; i < 20; i++ {
		d.centers = append(d.centers, [2]int32{int32(10 + 3*i), int32(10 + 2*i + i%2)})
	}
	if th := d.thickness(); th > 0.1 {
		t.Errorf("line: %.2f", th)
	}
	d.centers = d.centers[:0]
	for i := 0; i < 25; i++ {
		d.centers = append(d.centers, [2]int32{int32(10 + (i%5)*8), int32(10 + (i/5)*8)})
	}
	if th := d.thickness(); th < 0.8 {
		t.Errorf("cloud: %.2f", th)
	}
}

// max_turn: on in Swatch custom (also for an older detector_swatch.ini), 0 in
// detector.ini, off at 1080p, and the same turn gives the same rate at any
// frame rate.
func TestMaxTurn(t *testing.T) {
	ini := filepath.Join(t.TempDir(), "detector.ini")
	os.WriteFile(SwatchPath(ini), []byte("resolution = auto\nmin_cloud_share = 55\n"), 0644) // an older file
	c, _, err := LoadConfig(ini)
	if err != nil || c.SwatchErr != "" {
		t.Fatal(err, c.SwatchErr)
	}
	if c.Settings.MaxTurn != 0 || c.SwatchSet.MaxTurn != 28 {
		t.Fatalf("detector.ini %d, older swatch ini %d", c.Settings.MaxTurn, c.SwatchSet.MaxTurn)
	}
	streak := func(s Settings, frameMs float64, n, motion int) bool {
		d := NewDetector(s, 64, 64)
		d.streakStart, d.streakN, d.streakMot = 1000, n, n*motion
		return d.turnTooFast(1000 + int64(frameMs*float64(n-1)+0.5))
	}
	// a real spawn's streak (0008, native ~6.5 ms frames, motion ~21): fires
	if streak(c.SwatchSet, 6.5, 7, 21) {
		t.Error("real spawn's turn blocked")
	}
	// strafing past a near pillar (0002, ~8.5 ms frames, motion ~32): blocked
	if !streak(c.SwatchSet, 8.5, 5, 32) {
		t.Error("fast strafe not blocked")
	}
	// the same turn rate at 120 and 480 fps: the same answer
	for _, fps := range []float64{120, 480} {
		ms := 1000 / fps
		if streak(c.SwatchSet, ms, 10, 5+int(3.5*ms+0.5)) != true || streak(c.SwatchSet, ms, 10, 5+int(2*ms+0.5)) != false {
			t.Errorf("%v fps: rate not frame-rate independent", fps)
		}
	}
	// off in detector.ini, at 1080p, and with max_turn = 0
	if streak(c.Settings, 8.5, 5, 60) || streak(c.SwatchSet.Scaled(0.75), 8.5, 5, 60) {
		t.Error("on outside Swatch custom at 1440p")
	}
	os.WriteFile(SwatchPath(ini), []byte("max_turn = 0\n"), 0644)
	c2, _, _ := LoadConfig(ini)
	if c2.SwatchErr != "" || streak(c2.SwatchSet, 8.5, 5, 60) {
		t.Errorf("max_turn = 0 didn't turn it off: %q", c2.SwatchErr)
	}
}
