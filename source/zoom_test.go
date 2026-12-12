package main

// Parallax stand-in: moving forward/back or turning near walls makes near
// and far things slide by different amounts, which a single "the view moved
// by N px" can't follow. A zoom of a real scene reproduces that (every edge
// moves a different distance). These runs must stay quiet.
//
//	SPAWN_IMG_DIR=<attachments> SPAWN_GEN_DIR=<inpainted befores> go test -run Zoom -v

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// zoomCrop renders the watch area of a grey scene (W x H) zoomed by scale
// about (cx, cy), bilinear, into out (rw x rh).
func zoomCrop(src []byte, W, H int, cx, cy, scale float64, x0, y0, rw, rh int, out []byte) {
	xs := make([]int32, rw)
	fxs := make([]int32, rw)
	for x := 0; x < rw; x++ {
		sx := cx + (float64(x0+x)-cx)/scale
		ix := int(sx)
		xs[x] = int32(min(max(ix, 0), W-2))
		fxs[x] = int32((sx - float64(ix)) * 256)
	}
	for y := 0; y < rh; y++ {
		sy := cy + (float64(y0+y)-cy)/scale
		iy := int(sy)
		fy := int32((sy - float64(iy)) * 256)
		iy = min(max(iy, 0), H-2)
		r0, r1 := src[iy*W:], src[(iy+1)*W:]
		o := out[y*rw:]
		for x := 0; x < rw; x++ {
			ix, fx := xs[x], fxs[x]
			a := int32(r0[ix])*(256-fx) + int32(r0[ix+1])*fx
			b := int32(r1[ix])*(256-fx) + int32(r1[ix+1])*fx
			o[x] = uint8((a*(256-fy) + b*fy + 32768) >> 16)
		}
	}
}

func toGrey(px []byte, W, H int) []byte {
	g := make([]byte, W*H)
	for i := range g {
		p := px[i*4:]
		g[i] = uint8((uint32(p[2])*77 + uint32(p[1])*150 + uint32(p[0])*29) >> 8)
	}
	return g
}

type zoomScene struct {
	name string
	px   []byte
	W, H int
}

func zoomScenes(t *testing.T) []zoomScene {
	d0, g0 := dir(t), genDir(t)
	var sc []zoomScene
	for _, k := range cloudFrames {
		px, W, H := loadBGRA(t, filepath.Join(g0, k+"-before.png"))
		sc = append(sc, zoomScene{k[:4], toGrey(px, W, H), W, H})
	}
	px, W, H := loadBGRA(t, filepath.Join(d0, imgRef))
	sc = append(sc, zoomScene{"ref", toGrey(px, W, H), W, H})
	return sc
}

// zoomRuns returns false alarms / runs and the biggest shard count seen.
func zoomRuns(s Settings, scenes []zoomScene, roi [4]int) (fa, runs, maxSp int, detail string) {
	x0, y0, rw, rh := roi[0], roi[1], roi[2], roi[3]
	buf := make([]byte, rw*rh)
	for _, scn := range scenes {
		cx, cy := float64(scn.W)/2, float64(scn.H)/2
		sfa := 0
		// rate = zoom per second (0.1 = things 10% bigger each second: walking
		// toward a wall a few metres away), with and without a sideways turn,
		// at 144 fps, plus one 70 ms frame hitch.
		for _, rate := range []float64{0.1, 0.25, -0.2} {
			for _, turn := range []float64{0, 300} { // px per second
				d := NewDetector(s, rw, rh)
				ms := int64(0)
				hit := false
				for f := 0; f < 90; f++ {
					tt := float64(ms) / 1000
					sc := 1.0
					if f >= 15 {
						sc = 1 + rate*(tt-15*0.007)
					}
					zoomCrop(scn.px, scn.W, scn.H, cx+turn*tt, cy, sc, x0, y0, rw, rh, buf)
					d.LoadGray(buf, rw)
					r := d.Process(ms)
					maxSp = max(maxSp, r.Blobs)
					if r.Triggered && f >= 15 {
						hit = true
					}
					ms += 7
					if f == 60 {
						ms += 63 // hitch
					}
				}
				runs++
				if hit {
					fa++
					sfa++
				}
			}
		}
		detail += fmt.Sprintf(" %s:%d", scn.name, sfa)
	}
	return
}

func TestZoom(t *testing.T) {
	scenes := zoomScenes(t)
	if p := os.Getenv("SPAWN_INI"); p != "" {
		cfg, _, _ := LoadConfig(tempCopy(t, p))
		fa, runs, mx, det := zoomRuns(cfg.Settings, scenes, [4]int{839, 91, 1198, 426})
		t.Logf("your ini: false alarms %d/%d (max shards %d) %s", fa, runs, mx, det)
	}
	for _, roi := range [][4]int{{839, 91, 1198, 426}} {
		fa, runs, mx, det := zoomRuns(legacyConfig().Settings, scenes, roi)
		t.Logf("area %v: false alarms %d/%d (max shards %d) %s", roi, fa, runs, mx, det)
		// Known: 2 runs, both backing away fast (-20%/s) with the box edge far
		// from the screen centre (things there slide ~7 half-res px in
		// 150 ms). Anything more is a regression.
		if fa > 2 {
			t.Errorf("zoom false alarms with default settings: %d (known 2)", fa)
		}
	}
}

// ZOOM_SWEEP=1: same runs for a few parallax_px / drift_px values.
func TestZoomSweep(t *testing.T) {
	if os.Getenv("ZOOM_SWEEP") == "" {
		t.Skip()
	}
	scenes := zoomScenes(t)
	for _, v := range [][4]int{{0, 3, 0, 0}, {0, 3, 0, 1}, {3, 3, 0, 1}, {3, 3, 6, 1}, {0, 3, 6, 1}} {
		edgeMargin = v[2]
		darkCheckOn = v[3] != 0
		s := legacyConfig().Settings
		s.ParallaxPx, s.DriftPx = v[0], v[1]
		fa, runs, mx, det := zoomRuns(s, scenes, [4]int{839, 91, 1198, 426})
		t.Logf("parallax_px=%d drift_px=%d margin=%d dark=%d: false alarms %d/%d (max shards %d) %s", v[0], v[1], v[2], v[3], fa, runs, mx, det)
	}
}
