package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The size settings scale with the screen: lengths x0.75 and pixel counts
// (areas) x0.5625 at 1080p, everything else unchanged; nothing at 1440p.
func TestScaledSettings(t *testing.T) {
	s := Settings{SpeckSize: 11, SpeckContrast: 24, BrightMin: 95, DriftPx: 3, MinPixels: 50, MinCells: 14, MinSpecks: 16,
		MinClump: 16, ClumpPx: 160, MinSpread: 72, MinCloudShare: 50, RefreshMs: 150, SpikeRise: 40, ConfirmFrames: 2,
		ConfirmMs: 34, MaxPixels: 4000, BrightShift: 30, MaxMotion: 80, ParallaxPx: 12}
	same := s.Scaled(1)
	same.Scale = 0
	if same != s {
		t.Errorf("1440p changed the settings: %+v", same)
	}
	got := s.Scaled(0.75)
	want := s
	want.SpeckSize, want.DriftPx, want.MinPixels, want.ClumpPx, want.MinSpread = 9, 2, 28, 120, 54
	want.SpikeRise, want.MaxPixels, want.ParallaxPx, want.Scale = 23, 2250, 9, 0.75
	if got != want {
		t.Errorf("1080p:\n got %+v\nwant %+v", got, want)
	}
	// "off" stays off, and nothing goes to 0 that wasn't
	off := Settings{SpeckSize: 1, DriftPx: 0, MinPixels: 1, ClumpPx: 0, MinSpread: 0, SpikeRise: 0, MaxPixels: 0, ParallaxPx: 1}.Scaled(0.75)
	if off.SpeckSize != 1 || off.DriftPx != 0 || off.MinPixels != 1 || off.ClumpPx != 0 || off.MinSpread != 0 ||
		off.SpikeRise != 0 || off.MaxPixels != 0 || off.ParallaxPx != 1 {
		t.Errorf("off / small values: %+v", off)
	}
	if g := geomFor(1); g != (geom{k: 1, cell: 8, maxBlob: 40, parBlock: 24, maxShift: 24, refineR: 8}) {
		t.Errorf("1440p sizes: %+v", g)
	}
	if g := geomFor(0); g != geomFor(1) {
		t.Errorf("0 isn't 1440p: %+v", g)
	}
	if g := geomFor(0.75); g != (geom{k: 0.75, cell: 6, maxBlob: 23, parBlock: 18, maxShift: 18, refineR: 6}) || scaleLen(edgeMargin, 0.75) != 5 {
		t.Errorf("1080p sizes: %+v, edge %d", g, scaleLen(edgeMargin, 0.75))
	}
	d := NewDetector(s.Scaled(0.75), 920, 532)
	if d.w != 460 || d.h != 266 || d.cellsW != 77 || len(d.cellHit) != 77*45 || d.mot.lim != 18 {
		t.Errorf("1080p detector: %dx%d cells %d (%d) shift %d", d.w, d.h, d.cellsW, len(d.cellHit), d.mot.lim)
	}
	d = NewDetector(s, 1228, 710)
	if d.cellsW != 77 || len(d.cellHit) != 77*45 || d.mot.lim != maxShift {
		t.Errorf("1440p detector: cells %d (%d) shift %d", d.cellsW, len(d.cellHit), d.mot.lim)
	}
}

func TestResolutionParse(t *testing.T) {
	for in, want := range map[string]int{"auto": 0, " AUTO ": 0, "": 0, "1440p": 1440, "1440": 1440, "2560x1440": 1440,
		" 2560 x 1440 ": 1440, "1080p": 1080, "1080P": 1080, "1920x1080": 1080, "1920\u00d71080": 1080, "2160p": 2160, "1200": 1200} {
		if h, err := ParseResolution(in); err != nil || h != want {
			t.Errorf("%q: %d %v", in, h, err)
		}
	}
	for _, in := range []string{"300", "4k", "1080i", "huge", "99999p", "x"} {
		if _, err := ParseResolution(in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
	for _, h := range []int{0, 1080, 1440, 2160} {
		if got, _ := ParseResolution(FormatResolution(h)); got != h {
			t.Errorf("round trip %d: %d", h, got)
		}
	}
	if ResScale(1440) != 1 || ResScale(1080) != 0.75 || ResScale(0) != 1 || ResScale(2160) != 1.5 {
		t.Error("ResScale")
	}
	if x, y := ScalePos(2339, 1440, 1080), ScalePos(578, 1440, 1080); x != 1754 || y != 434 {
		t.Errorf("ScalePos to 1080p: %d, %d", x, y)
	}
	if x := ScalePos(1754, 1080, 1440); abs(x-2339) > 1 {
		t.Errorf("ScalePos back: %d", x)
	}
	if ScalePos(500, 0, 1080) != 500 || ScalePos(500, 1440, 1440) != 500 {
		t.Error("ScalePos unknown / same")
	}
}

// auto takes the watched monitor's height; a fixed resolution wins over it.
func TestGameHeight(t *testing.T) {
	c := DefaultConfig()
	if c.GameHeight() != 1440 || c.DetSettings() != c.Settings.Scaled(1) {
		t.Error("before the screen is known: 1440p")
	}
	for _, sc := range []struct {
		screen int
		k      float64
	}{{1440, 1}, {1080, 0.75}, {2160, 1.5}, {1200, 1200.0 / 1440}} {
		c.SetScreen(sc.screen)
		if c.GameHeight() != sc.screen || c.DetSettings() != c.Settings.Scaled(sc.k) {
			t.Errorf("auto on %dp: %d", sc.screen, c.GameHeight())
		}
	}
	c.SetScreen(1440)
	if c.DetSettings() != c.Settings || c.DetSettings().Scale != 1 {
		// (Scaled(1) only sets Scale = 1: 1440p is the settings exactly as they are)
		s := c.Settings
		s.Scale = 1
		if c.DetSettings() != s {
			t.Error("1440p changed the settings")
		}
	}
	c.Resolution = 1080
	if c.GameHeight() != 1080 || c.DetSettings() != c.Settings.Scaled(0.75) {
		t.Error("fixed 1080p on a 1440p screen")
	}
}

func TestResolutionWarning(t *testing.T) {
	c := DefaultConfig()
	for _, sc := range [][2]int{{2560, 1440}, {1920, 1080}, {3440, 1440}, {2560, 1080}} {
		c.SetScreen(sc[1])
		if w := ResolutionWarning(c, sc[0], sc[1]); w != "" {
			t.Errorf("auto %v: %q", sc, w)
		}
	}
	c.SetScreen(2160)
	if w := ResolutionWarning(c, 3840, 2160); !strings.HasPrefix(w, "Note") || !strings.Contains(w, "2160p") {
		t.Errorf("4K: %q", w)
	}
	c.Resolution = 1080
	if w := ResolutionWarning(c, 2560, 1440); !strings.HasPrefix(w, "WARNING") || !strings.Contains(w, "resolution = auto") {
		t.Errorf("fixed, wrong: %q", w)
	}
	c.SetScreen(1080)
	if w := ResolutionWarning(c, 1920, 1080); w != "" {
		t.Errorf("fixed, right: %q", w)
	}
}

// resolution in detector.ini: auto by default, a fixed height read, left
// alone by the main window, added to older files.
func TestResolutionINI(t *testing.T) {
	p := filepath.Join(t.TempDir(), "detector.ini")
	os.WriteFile(p, []byte(defaultINI), 0644)
	c, _, err := LoadConfig(p)
	if err != nil || c.Resolution != 0 {
		t.Fatalf("default: %v %d", err, c.Resolution)
	}
	c.SetScreen(1440)
	if s := ResolutionSummary(c); !strings.Contains(s, "1440p (the screen's height)") || !strings.Contains(s, "as they are") {
		t.Errorf("summary: %s", s)
	}
	c.SetScreen(1080)
	if s := ResolutionSummary(c); !strings.Contains(s, "1080p") || !strings.Contains(s, "x0.75") || !strings.Contains(s, "clump_px 120") {
		t.Errorf("summary: %s", s)
	}
	if err := SaveSettings(p, c.Keys, c.Press, c.Options); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); strings.Count(string(b), "\nresolution = auto\n") != 1 {
		t.Errorf("saved file:\n%s", b)
	}
	os.WriteFile(p, []byte(strings.Replace(defaultINI, "resolution = auto", "resolution = 1080p", 1)), 0644)
	if c, _, err := LoadConfig(p); err != nil || c.Resolution != 1080 {
		t.Errorf("fixed: %v %d", err, c.Resolution)
	}
	os.WriteFile(p, []byte(strings.Replace(defaultINI, "resolution = auto", "resolution = 300p", 1)), 0644)
	if _, _, err := LoadConfig(p); err == nil || !strings.Contains(err.Error(), "300p") {
		t.Errorf("bad value: %v", err)
	}
}

// v4.3's resolution block (and its 1080p-only copy's note) become auto; a
// file without either gets the block added; nothing else changes.
func TestResolutionUpgrade(t *testing.T) {
	old43 := `roi_h = 0.4938

# The game's resolution: 1440p (2560 x 1440) or 1080p (1920 x 1080). The
# sizes in pixels below (speck_size, drift_px, min_pixels, clump_px,
# min_spread, spike_rise, max_pixels, parallax_px) are for 1440p. At 1080p the
# game draws everything 0.75 times as big, and the detector scales them (and
# its own sizes) to match, so the same numbers work the same at both. Also in
# the main window, next to Save.
resolution = 1080p

# --- Detection tuning`
	want := "roi_h = 0.4938\n\n" + iniBlock("resolution") + "\n# --- Detection tuning"
	if got := upgradeResolution(old43); got != want {
		t.Errorf("v4.3:\n%s\nwant\n%s", got, want)
	}
	note := `roi_h = 0.3125

# THIS COPY IS FOR 1080p (1920 x 1080). The sizes in pixels below
# (speck_size, drift_px, min_pixels, clump_px, min_spread, spike_rise,
# max_pixels, parallax_px) are written for 1440p, like in the 1440p copy, and
# scaled to 1080p when it runs: the game draws everything 0.75 times as big
# there. Activity lists the numbers in use at startup.

# --- Detection tuning`
	if got := upgradeResolution(note); got != "roi_h = 0.3125\n\n"+iniBlock("resolution")+"\n# --- Detection tuning" {
		t.Errorf("1080p copy:\n%s", got)
	}
	for _, same := range []string{defaultINI, "# The game's resolution: 1440p (2560 x 1440) or 1080p (1920 x 1080).\n# edited\nspeck_size = 7\n"} {
		if upgradeResolution(same) != same {
			t.Errorf("changed:\n%s", same)
		}
	}
	// whole files: the v4.3 file loads as auto and keeps everything else
	p := filepath.Join(t.TempDir(), "detector.ini")
	v43 := strings.Replace(defaultINI, iniBlock("resolution"), strings.TrimPrefix(old43[strings.Index(old43, "# The"):strings.Index(old43, "\n\n# ---")], "")+"\n", 1)
	if !strings.Contains(v43, "resolution = 1080p") || strings.Contains(v43, "setup_done") {
		t.Fatalf("test file:\n%s", v43)
	}
	os.WriteFile(p, []byte(v43), 0644)
	c, _, err := LoadConfig(p)
	if err != nil || c.Resolution != 0 {
		t.Fatalf("v4.3 file: %v %d", err, c.Resolution)
	}
	b, _ := os.ReadFile(p)
	got := string(b)
	if strings.Count(got, "resolution = ") != 1 || !strings.Contains(got, "\nresolution = auto\n") || strings.Contains(got, "setup_done") {
		t.Errorf("upgraded file:\n%s", got)
	}
	if c2, _, err := LoadConfig(p); err != nil || c2 != c {
		t.Errorf("loads again differently: %v", err)
	}
}
