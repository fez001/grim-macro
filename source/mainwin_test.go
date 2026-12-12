package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The first-start help names the keys in use.
func TestHowToUse(t *testing.T) {
	keys := DefaultHotkeys()
	s := HowToUse(keys)
	for _, w := range []string{"arm with F5", "F5 during the countdown", "F9 turns testing mode on", "F6 (or Show box)", "F7 drags a new one"} {
		if !strings.Contains(s, w) {
			t.Errorf("missing %q: %s", w, s)
		}
	}
	keys.Test = 0
	if s := HowToUse(keys); strings.Contains(s, "testing") {
		t.Errorf("testing off: %s", s)
	}
}

// The monitor and the resolution are saved on their own, without touching
// anything else, and added if the file doesn't have them.
func TestSaveMonitorAndResolution(t *testing.T) {
	p := filepath.Join(t.TempDir(), "detector.ini")
	os.WriteFile(p, []byte(defaultINI), 0644)
	if err := SaveMonitor(p, 1); err != nil {
		t.Fatal(err)
	}
	if err := SaveResolution(p, 1080); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	want := strings.Replace(strings.Replace(defaultINI, "monitor = -1", "monitor = 1", 1), "resolution = auto", "resolution = 1080p", 1)
	if string(b) != want {
		t.Errorf("changed more:\n%s", b)
	}
	c, _, err := LoadConfig(p)
	if err != nil || c.Monitor != 1 || c.Resolution != 1080 {
		t.Errorf("load: %v %d %d", err, c.Monitor, c.Resolution)
	}
	bare := "settings_version = 2\nspeck_size = 7\n"
	os.WriteFile(p, []byte(bare), 0644)
	SaveMonitor(p, -1)
	SaveResolution(p, 0)
	b, _ = os.ReadFile(p)
	if !strings.HasPrefix(string(b), bare) || !strings.Contains(string(b), "\nmonitor = -1\n") || !strings.HasSuffix(string(b), "\nresolution = auto\n") {
		t.Errorf("added:\n%s", b)
	}
}

// detector_swatch.ini's resolution: set in place, added at the top if
// missing, and the file is written first if it isn't there.
func TestSaveSwatchResolution(t *testing.T) {
	dir := t.TempDir()
	ini := filepath.Join(dir, "detector.ini")
	p := SwatchPath(ini)
	if err := SaveSwatchResolution(p, 1440); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != strings.Replace(swatchINI, "resolution = auto", "resolution = 1440p", 1) {
		t.Errorf("new file:\n%s", b)
	}
	os.WriteFile(p, []byte("confirm_ms = 25\n"), 0644)
	SaveSwatchResolution(p, 1080)
	b, _ = os.ReadFile(p)
	if string(b) != "resolution = 1080p\nconfirm_ms = 25\n" {
		t.Errorf("added:\n%s", b)
	}
	SaveSwatchResolution(p, 1080) // (no change, no second line)
	SaveSwatchResolution(p, 0)
	b, _ = os.ReadFile(p)
	if string(b) != "resolution = auto\nconfirm_ms = 25\n" {
		t.Errorf("again:\n%s", b)
	}
	os.WriteFile(ini, []byte(defaultINI), 0644)
	c, _, err := LoadConfig(ini)
	if err != nil || c.SwatchRes != 0 || c.SwatchErr != "" {
		t.Errorf("load: %v %d %q", err, c.SwatchRes, c.SwatchErr)
	}
}

// The setup guide is gone: an old file's setup_done line still loads, and
// Save drops it with its comment.
func TestSetupDoneDropped(t *testing.T) {
	if strings.Contains(defaultINI, "setup_done") {
		t.Error("still in the default file")
	}
	p := filepath.Join(t.TempDir(), "detector.ini")
	old := "# The setup guide shows at startup while this is 0 (Setup in the main window\n# opens it any time).\nsetup_done = 1\n\n" + defaultINI
	os.WriteFile(p, []byte(old), 0644)
	c, _, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveSettings(p, c.Keys, c.Press, c.Options); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if strings.Contains(string(b), "setup") || !strings.Contains(string(b), "\nmonitor = -1\n") {
		t.Errorf("left:\n%s", string(b)[:200])
	}
}
