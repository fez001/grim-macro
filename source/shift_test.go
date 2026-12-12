package main

import (
	"path/filepath"
	"testing"
)

// The slide estimate must match known pans of the real screenshot.
func TestImagesShiftEstimate(t *testing.T) {
	d0 := dir(t)
	px, W, H := loadBGRA(t, filepath.Join(d0, imgRef))
	cfg := legacyConfig()
	x0, y0, rw, rh := cfg.ROIPixels(W, H)
	worst, n := 0, 0
	for _, v := range [][2]int{{2, 0}, {-4, 2}, {8, -6}, {16, 4}, {-30, 0}, {0, 20}, {40, 10}, {-46, -12}} {
		d := NewDetector(cfg.Settings, rw, rh)
		var r Result
		for i := 0; i < 8; i++ {
			c, _, _ := crop(px, W, x0+200+i*v[0], y0+150+i*v[1], rw, rh)
			d.LoadBGRA(c, rw*4)
			r = d.Process(int64(i) * 16)
			if i > 0 {
				ex, ey := r.ShiftX-v[0]/2, r.ShiftY-v[1]/2
				// view moves right => scene slides left
				ex, ey = r.ShiftX+v[0]/2, r.ShiftY+v[1]/2
				e := max(ex, -ex, ey, -ey)
				worst = max(worst, e)
				n++
			}
		}
		t.Logf("view moves %3d,%3d px/frame -> estimated scene slide %3d,%3d half-px (expect %3d,%3d), residual motion %d",
			v[0], v[1], r.ShiftX, r.ShiftY, -v[0]/2, -v[1]/2, r.Motion)
	}
	t.Logf("worst error over %d frames: %d half-res px", n, worst)
	if worst > 1 {
		t.Errorf("slide estimate off by %d", worst)
	}
}
