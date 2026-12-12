package main

import (
	"os"
	"testing"
)

// Spawn signal over the replay clip: defaults vs the user's ini, and the user's
// ini with single settings put back, to see which setting does what.
func TestCmpSignal(t *testing.T) {
	path, ini := os.Getenv("SPAWN_RAW"), os.Getenv("SPAWN_INI")
	if path == "" || ini == "" {
		t.Skip()
	}
	data, _ := os.ReadFile(path)
	uc, _, _ := LoadConfig(tempCopy(t, ini))
	W, H := 2560, 1440
	type v struct {
		name string
		s    Settings
	}
	u := uc.Settings
	r150 := u
	r150.RefreshMs = 150
	d3 := u
	d3.DriftPx = 3
	both := u
	both.RefreshMs, both.DriftPx = 150, 3
	for _, c := range []v{{"defaults", legacyConfig().Settings}, {"your ini", u}, {"yours+refresh150", r150}, {"yours+drift3", d3}, {"yours+both", both}} {
		cfg := legacyConfig()
		x0, y0, rw, rh := cfg.ROIPixels(W, H)
		d := NewDetector(c.s, rw, rh)
		roi := make([]byte, rw*rh)
		line, negMax, first := "", 0, -1
		for f := 0; f < len(data)/(W*H); f++ {
			fr := data[f*W*H:]
			for y := 0; y < rh; y++ {
				for x, vv := range fr[(y0+y)*W+x0 : (y0+y)*W+x0+rw] {
					roi[y*rw+x] = uint8(min(max((int(vv)-16)*255/219, 0), 255))
				}
			}
			d.LoadGray(roi, rw)
			r := d.Process(int64(f) * 1000 / 60)
			if f < 34 {
				negMax = max(negMax, r.Blobs)
			}
			if f >= 35 && f%2 == 1 {
				line += " " + fmtInt(r.Blobs)
			}
			if r.Triggered && first < 0 {
				first = f
			}
		}
		t.Logf("%-17s first=%2d  before-spawn max specks %2d | spawn specks f35..f49 (every 2nd): %s", c.name, first, negMax, line)
	}
}

func fmtInt(i int) string {
	if i == 0 {
		return "0"
	}
	b := []byte{}
	n := i < 0
	if n {
		i = -i
	}
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	if n {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}
