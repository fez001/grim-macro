package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A detector.ini written by v1 (old tuning, user's own F7 box) must be
// upgraded to the new detection numbers while keeping the box and alerts.
func TestConfigUpgradeKeepsBox(t *testing.T) {
	p := filepath.Join(t.TempDir(), "detector.ini")
	old := strings.Replace(defaultINI, "settings_version = 2\n", "", 1)
	old = setKeys(old, map[string]string{"speck_contrast": "50", "bright_min": "133",
		"roi_x": "0.2805", "roi_y": "0.1951", "roi_w": "0.3453", "roi_h": "0.3208", "beep_hz": "900"})
	old = strings.Replace(old, "min_specks = 15\n", "", 1)
	os.WriteFile(p, []byte(old), 0644)

	c, _, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.SpeckContrast != 24 || c.BrightMin != 95 || c.MinSpecks != DefaultConfig().MinSpecks {
		t.Errorf("tuning not upgraded: %+v", c.Settings)
	}
	if c.ROIX != 0.2805 || c.ROIY != 0.1951 || c.ROIW != 0.3453 || c.ROIH != 0.3208 || c.BeepHz != 900 {
		t.Errorf("user values lost: %+v", c)
	}
	c2, _, err := LoadConfig(p) // reload: no second upgrade, same values
	if err != nil || c2 != c {
		t.Errorf("reload differs: %v\n%+v\n%+v", err, c, c2)
	}
	if err := SaveROI(p, 0.1, 0.2, 0.3, 0.4); err != nil {
		t.Fatal(err)
	}
	c3, _, _ := LoadConfig(p)
	if c3.ROIX != 0.1 || c3.ROIH != 0.4 || c3.SpeckContrast != 24 {
		t.Errorf("SaveROI: %+v", c3)
	}
}

// The user's own v2 file (their tuning + F7 box) gains the new settings once,
// with every existing line left exactly as it was.
func TestConfigAppendsNewKeys(t *testing.T) {
	src := os.Getenv("SPAWN_INI")
	if src == "" {
		t.Skip("set SPAWN_INI")
	}
	orig, _ := os.ReadFile(src)
	p := filepath.Join(t.TempDir(), "detector.ini")
	os.WriteFile(p, orig, 0644)
	c, _, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(p)
	if !strings.HasPrefix(string(after), string(orig)) {
		t.Fatal("existing lines were changed")
	}
	for _, k := range addedKeys {
		if !strings.Contains(string(after[len(orig):]), "\n"+k+" = ") {
			t.Errorf("%s not appended", k)
		}
	}
	c2, _, _ := LoadConfig(p)
	again, _ := os.ReadFile(p)
	if len(again) != len(after) || c2 != c {
		t.Error("appended twice or values changed on reload")
	}
	if c.ROIX != 0.3277 || c.SpeckSize != 5 || c.RefreshMs != 40 || c.MinClump != 12 || !c.SaveClips {
		t.Errorf("values: %+v", c)
	}
	t.Logf("appended:\n%s", after[len(orig):])
}

// An ini from before v3.1 still has cooldown_ms: it must load (the key is
// ignored with a note) and get rearm_ms appended.
func TestConfigOldCooldownKey(t *testing.T) {
	p := filepath.Join(t.TempDir(), "detector.ini")
	old := strings.Replace(defaultINI, "rearm_ms = 500\n", "cooldown_ms = 3000\n", 1)
	os.WriteFile(p, []byte(old), 0644)
	c, _, err := LoadConfig(p)
	if err != nil || !c.oldCooldown || c.RearmMs != 500 {
		t.Fatalf("err=%v %+v", err, c)
	}
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "\nrearm_ms = 500") {
		t.Errorf("rearm_ms not appended")
	}
}

// The default detector.ini text must say exactly what DefaultConfig says.
func TestDefaultINIMatchesDefaults(t *testing.T) {
	p := filepath.Join(t.TempDir(), "detector.ini")
	os.WriteFile(p, []byte(defaultINI), 0644)
	c, _, err := LoadConfig(p)
	want := DefaultConfig()
	want.Version = 2
	c.SwatchSet, c.SwatchRes, c.SwatchErr = Settings{}, 0, "" // (detector_swatch.ini: swatch_test.go)
	if err != nil || c != want {
		t.Errorf("err=%v\n ini:      %+v\n defaults: %+v", err, c, want)
	}
}
