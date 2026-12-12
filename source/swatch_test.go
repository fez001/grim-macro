package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Swatch custom (swatch.go): detector_swatch.ini is written next to
// detector.ini, read into its own settings, and used only while ticked.
func TestSwatchCustom(t *testing.T) {
	dir := t.TempDir()
	ini := filepath.Join(dir, "detector.ini")
	c, _, err := LoadConfig(ini)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(SwatchPath(ini)); err != nil {
		t.Fatalf("detector_swatch.ini not written: %v", err)
	}
	if c.SwatchErr != "" {
		t.Fatalf("swatch: %s", c.SwatchErr)
	}
	if c.Swatch {
		t.Error("Swatch custom on by default")
	}
	if got := c.DetSettings(); got.ConfirmMs != c.ConfirmMs || got.SpeckSize != c.SpeckSize {
		t.Errorf("off: settings %+v, want detector.ini's", got)
	}
	c.Swatch = true
	if got := c.DetSettings(); got.ConfirmMs != 25 || got.SpeckSize != 11 || got.MinClump != 16 {
		t.Errorf("on: confirm_ms %d speck_size %d min_clump %d, want 25 11 16", got.ConfirmMs, got.SpeckSize, got.MinClump)
	}

	// its own resolution scales all its sizes; detector.ini's stays as it is
	os.WriteFile(SwatchPath(ini), []byte(strings.Replace(swatchINI, "resolution = auto", "resolution = 1080p", 1)), 0644)
	c.LoadSwatch(SwatchPath(ini))
	if got := c.DetSettings(); got.Scale != 0.75 || got.ClumpPx != 120 || got.MinPixels != scaleArea(50, 0.75) {
		t.Errorf("1080p: scale %g clump_px %d min_pixels %d", got.Scale, got.ClumpPx, got.MinPixels)
	}
	c.Swatch = false
	if got := c.DetSettings(); got.Scale != 1 && got.Scale != 0 {
		t.Errorf("off: scale %g, want detector.ini's (1440p)", got.Scale)
	}
	os.WriteFile(SwatchPath(ini), []byte(strings.Replace(swatchINI, "resolution = auto", "resolution = 1440p", 1)), 0644)
	c.LoadSwatch(SwatchPath(ini))
	c.Swatch = true
	c.SetScreen(1080)
	if got := c.DetSettings(); got.Scale != 1 {
		t.Errorf("1440p fixed on a 1080 screen: scale %g, want 1", got.Scale)
	}

	// only tuning belongs there; a bad file falls back to detector.ini's
	os.WriteFile(SwatchPath(ini), []byte("press_key = E\n"), 0644)
	c.LoadSwatch(SwatchPath(ini))
	if c.SwatchErr == "" || c.SwatchOn() {
		t.Error("a non-tuning key was accepted")
	}
	if got := c.DetSettings(); got.ConfirmMs != c.ConfirmMs {
		t.Error("bad file: not detector.ini's settings")
	}
	if !strings.Contains(SwatchSummary(c), "WARNING") {
		t.Error("no warning for a bad file")
	}

	// the tick is saved in detector.ini
	o := c.Options
	o.Swatch, o.AreaOnStream = true, true
	if err := SaveSettings(ini, c.Keys, c.Press, o); err != nil {
		t.Fatal(err)
	}
	c2, _, err := LoadConfig(ini)
	if err != nil {
		t.Fatal(err)
	}
	if !c2.Swatch || !c2.AreaOnStream {
		t.Errorf("saved: swatch %v area on stream %v", c2.Swatch, c2.AreaOnStream)
	}
}
