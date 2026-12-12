package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// hollowINI: the detection lines of Hollow's own detector.ini (1440p), the
// one the defaults are made from.
const hollowINI = `roi_x = 0.1600
roi_y = 0.0417
roi_w = 0.4800
roi_h = 0.4938
resolution = auto
speck_size = 11
speck_contrast = 24
bright_min = 95
drift_px = 3
min_pixels = 50
min_cells = 14
min_specks = 16
min_clump = 16
clump_px = 160
min_spread = 72
min_cloud_share = 50
refresh_ms = 150
spike_rise = 40
confirm_frames = 2
confirm_ms = 34
max_pixels = 4000
bright_shift = 30
max_motion = 80
parallax_px = 12
rearm_ms = 500
`

// The built-in defaults, the file written for a new install and its
// values once loaded are all Hollow's watch area and tuning, with the
// key press at 14.470; detector_swatch.ini differs only in confirm_ms.
func TestDefaultsAreHollows(t *testing.T) {
	p := filepath.Join(t.TempDir(), "detector.ini")
	os.WriteFile(p, []byte(hollowINI), 0644) // (no settings_version: read as is)
	hollow := DefaultConfig()
	for _, l := range strings.Split(strings.TrimSpace(hollowINI), "\n") {
		k, v, _ := strings.Cut(l, "=")
		if err := hollow.applyLine(strings.TrimSpace(k), strings.TrimSpace(v)); err != nil {
			t.Fatal(err)
		}
	}
	def := DefaultConfig()
	if def.Settings != hollow.Settings || def.ROIX != hollow.ROIX || def.ROIY != hollow.ROIY || def.ROIW != hollow.ROIW ||
		def.ROIH != hollow.ROIH || def.RearmMs != hollow.RearmMs || def.Resolution != 0 {
		t.Errorf("built-in defaults:\n%+v\nwant\n%+v", def.Settings, hollow.Settings)
	}
	for _, l := range strings.Split(strings.TrimSpace(hollowINI), "\n") {
		if !strings.Contains(defaultINI, "\n"+l+"\n") {
			t.Errorf("default detector.ini hasn't %q", l)
		}
	}
	if DefaultPress().Delay.Milliseconds() != 14470 || !strings.Contains(defaultINI, "\npress_delay = 14.470\n") {
		t.Error("delay isn't 14.470")
	}
	// a new install: detector.ini written, loaded
	np := filepath.Join(t.TempDir(), "detector.ini")
	c, _, err := LoadConfig(np)
	if err != nil {
		t.Fatal(err)
	}
	if c.Settings != hollow.Settings || c.ROIW != 0.48 || c.ROIH != 0.4938 || c.Press.Delay.Milliseconds() != 14470 {
		t.Errorf("new install: %+v roi %v %v", c.Settings, c.ROIW, c.ROIH)
	}
	// Swatch custom: the same but confirm_ms 25 and min_cloud_share 55, the
	// Swatch-only checks, and the Swatch way of finding the start
	sw := hollow.Settings
	sw.ConfirmMs, sw.MinCloudShare, sw.SwatchStart = 25, 55, true
	sw.SteadyCloudShare, sw.MinThickness, sw.MaxTurn = 45, 20, 28
	if hollow.Settings.SteadyCloudShare != 0 || hollow.Settings.MinThickness != 0 || hollow.Settings.MaxTurn != 0 {
		t.Error("detector.ini has the Swatch-only checks on")
	}
	if c.SwatchSet != sw || c.SwatchErr != "" {
		t.Errorf("swatch: %+v %q", c.SwatchSet, c.SwatchErr)
	}
	// at 1080p everything scales from these, as before
	c.SetScreen(1080)
	if s := c.DetSettings(); s.ClumpPx != 120 || s.MinSpread != 54 {
		t.Errorf("1080p: %+v", s)
	}
}

// A detector.ini from before a tuning line existed keeps detecting as it
// did: the missing lines are added with the value it had then, not the new
// defaults.
func TestOldFilesKeepOldTuning(t *testing.T) {
	p := filepath.Join(t.TempDir(), "detector.ini")
	os.WriteFile(p, []byte("settings_version = 2\nspeck_size = 7\nmin_pixels = 60\nmin_specks = 15\n"), 0644)
	c, _, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.MinClump != 12 || c.MinSpread != 0 || c.MinCloudShare != 0 || c.ConfirmMs != 0 || c.SpeckSize != 7 {
		t.Errorf("old file: %+v", c.Settings)
	}
	b, _ := os.ReadFile(p)
	for _, l := range []string{"\nmin_clump = 12\n", "\nmin_spread = 0\n", "\nmin_cloud_share = 0\n", "\nconfirm_ms = 0\n"} {
		if !strings.Contains(string(b), l) {
			t.Errorf("not added: %q", l)
		}
	}
	if c2, _, _ := LoadConfig(p); c2.Settings != c.Settings {
		t.Error("loads differently the second time")
	}
}
