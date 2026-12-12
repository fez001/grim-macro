package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTuneCurveParse(t *testing.T) {
	c, err := parseTuneCurve("48:66, 128:138,224:222")
	if err != nil || len(c) != 3 || c.String() != "48:66,128:138,224:222" {
		t.Fatalf("%v %v", c, err)
	}
	for _, bad := range []string{"48:66,40:50", "a:b", "48", "300:2"} {
		if _, err := parseTuneCurve(bad); err == nil {
			t.Errorf("%q should not parse", bad)
		}
	}
	if c, err := parseTuneCurve("off"); err != nil || c != nil {
		t.Error("off")
	}
}

func TestTuneLUTIdentityWithinNoise(t *testing.T) {
	c, _ := parseTuneCurve("48:50,128:125,208:211")
	if c.LUT() != nil {
		t.Fatal("differences within the deadband must leave the picture alone")
	}
	c, _ = parseTuneCurve("48:66,128:138,224:222")
	lut := c.LUT()
	if lut == nil || lut[0] != 0 || lut[255] != 255 || lut[48] != 66 || lut[128] != 138 {
		t.Fatalf("lut %v", lut)
	}
	for v := 1; v < 256; v++ {
		if lut[v] < lut[v-1] {
			t.Fatal("not monotone")
		}
	}
}

func TestWithTuneOnlyWhenOn(t *testing.T) {
	s := DefaultConfig().Settings
	s.TuneCurve = "48:66,128:138,224:222"
	if s.withTune().Tune != nil {
		t.Fatal("off must not apply")
	}
	s.TuneOn = true
	if s.withTune().Tune == nil {
		t.Fatal("on must apply")
	}
	s.TuneCurve = "48:48,128:129"
	if s.withTune().Tune != nil {
		t.Fatal("identity must not apply")
	}
}

func TestTuneINI(t *testing.T) {
	text := "speck_contrast = 24\n"
	out := tuneINI(text, true, "48:66,128:138")
	if !strings.Contains(out, "tune_match = 1\n") || !strings.Contains(out, "tune_curve = 48:66,128:138\n") {
		t.Fatal(out)
	}
	out2 := tuneINI(out, false, "off")
	if !strings.Contains(out2, "tune_match = 0") || !strings.Contains(out2, "tune_curve = off") || strings.Count(out2, "\ntune_match =") != 1 {
		t.Fatal(out2)
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "detector.ini")
	os.WriteFile(p, []byte(defaultINI), 0644)
	if err := SaveTune(p, false, true, "48:66,128:138,224:222"); err != nil {
		t.Fatal(err)
	}
	c, _, err := LoadConfig(p)
	if err != nil || !c.TuneOn || c.TuneCurve != "48:66,128:138,224:222" || c.DetSettings().Tune == nil {
		t.Fatalf("%v %+v", err, c.Settings)
	}
	// detector_swatch.ini keeps its own
	sp := SwatchPath(p)
	if c.SwatchSet.TuneOn || c.SwatchSet.TuneCurve != "" {
		t.Fatal("swatch must not inherit detector.ini's match")
	}
	if err := SaveTune(sp, true, true, "48:30,128:120,224:200"); err != nil {
		t.Fatal(err)
	}
	c, _, _ = LoadConfig(p)
	if c.SwatchErr != "" || !c.SwatchSet.TuneOn || c.SwatchSet.TuneCurve != "48:30,128:120,224:200" {
		t.Fatalf("%q %+v", c.SwatchErr, c.SwatchSet)
	}
}

// No brightness match: Process leaves the frame as it was (bit for bit the
// same detection as before), and Captured is that frame.
func TestTuneOffIsIdentity(t *testing.T) {
	s := DefaultConfig().Settings
	d := NewDetector(s, 64, 64)
	for i := range d.lum {
		d.lum[i] = uint8(i)
	}
	d.Process(0)
	for i := range d.lum {
		if d.lum[i] != uint8(i) || d.Captured()[i] != uint8(i) {
			t.Fatal("frame changed")
		}
	}
	c, _ := parseTuneCurve("48:66,128:138,224:222")
	s.Tune = c.LUT()
	d = NewDetector(s, 64, 64)
	for i := range d.lum {
		d.lum[i] = 48
	}
	d.Process(0)
	if d.lum[0] != 66 || d.Captured()[0] != 48 {
		t.Fatalf("tuned %d captured %d", d.lum[0], d.Captured()[0])
	}
}

func TestCalibRefsEmbedded(t *testing.T) {
	refs, err := loadCalibRefs()
	if err != nil || len(refs) < 20 || refs[0].w != 307 || refs[0].h != 177 {
		t.Fatalf("%v %d", err, len(refs))
	}
}

// On real clips (not shipped): the reference's own clips measure as the
// reference (nothing applied); Swatch's Dec 10 clips measure darker.
//
//	SPAWN_CLIPS=dir go test -run TuneRealClips -v
func TestTuneRealClips(t *testing.T) {
	dir := os.Getenv("SPAWN_CLIPS")
	if dir == "" {
		t.Skip("set SPAWN_CLIPS")
	}
	hol, _ := filepath.Glob(filepath.Join(dir, "spawn_up_[46a]*.sdclip"))
	r := MeasureClips(hol)
	t.Log(strings.Join(r.Lines, "\n"))
	if !r.Usable || r.Curve != nil {
		t.Errorf("reference clips: want same as reference, got %v", r.Curve)
	}
	sw, _ := filepath.Glob(filepath.Join(dir, "spawn_000[5689]_2[23]*.sdclip"))
	r = MeasureClips(sw)
	t.Log(strings.Join(r.Lines, "\n"))
	if !r.Usable || r.Curve == nil || r.Curve.LUT()[64] < 64+10 {
		t.Errorf("Swatch Dec 10: want darks well below the reference, got %v", r.Curve)
	}
}
