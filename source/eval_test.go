package main

// One-line score of a settings variant on everything recorded:
//   spawns:  the real 60 fps recording (first trigger frame, spawn starts at
//            frame ~34), the 5 cloud frames at 2 positions (shards counted on
//            a still view), the 2 old crops, the 3 real clips (does it fire),
//   quiet:   synthetic parallax (zoom) runs, the loading-fade / parallax clip.
//
//	SCR=<scratch> SPAWN_IMG_DIR=.. SPAWN_GEN_DIR=.. EVAL=1 go test -run TestEval -v

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

type evalVariant struct {
	name string
	mod  func(s *Settings)
	pre  func() // package switches
}

func evalSpawn(t *testing.T, s Settings) string {
	S := os.Getenv("SCR")
	out := ""
	// real recording
	data, err := os.ReadFile(filepath.Join(S, "clip/full.raw"))
	if err == nil {
		W, H := 2560, 1440
		x0, y0, rw, rh := legacyConfig().ROIPixels(W, H)
		d := NewDetector(s, rw, rh)
		roi := make([]byte, rw*rh)
		first, maxB := -1, 0
		for f := 0; f < len(data)/(W*H); f++ {
			fr := data[f*W*H:]
			for y := 0; y < rh; y++ {
				for x, v := range fr[(y0+y)*W+x0 : (y0+y)*W+x0+rw] {
					roi[y*rw+x] = uint8(min(max((int(v)-16)*255/219, 0), 255))
				}
			}
			d.LoadGray(roi, rw)
			r := d.Process(int64(f) * 1000 / 60)
			if r.Triggered && first < 0 {
				first = f
			}
			if f < 34 {
				maxB = max(maxB, r.Blobs)
			}
		}
		out += fmt.Sprintf("mov first=%d (pre max %d) ", first, maxB)
	}
	// cloud frames: shards counted at the 1st spawn frame
	d0, g0 := os.Getenv("SPAWN_IMG_DIR"), os.Getenv("SPAWN_GEN_DIR")
	cl := ""
	ok := 0
	for _, k := range cloudFrames {
		after, W, _ := loadBGRA(t, filepath.Join(d0, k+"-image.png"))
		before, _, _ := loadBGRA(t, filepath.Join(g0, k+"-before.png"))
		for _, xy := range [][2]int{{900, 60}, {userROIX, userROIY}} {
			tr, _, _, b := runSpawn(s, before, after, W, xy[0], xy[1], userROIW, userROIH)
			cl += fmt.Sprintf("%d,", b)
			if tr >= 1 && tr <= 2 {
				ok++
			}
		}
	}
	out += fmt.Sprintf("cloud %d/10 [%s] ", ok, cl)
	// old crops
	oc := 0
	for _, name := range []string{imgFar, imgClose} {
		px, w, h := loadBGRA(t, filepath.Join(d0, name))
		d := NewDetector(s, w, h)
		d.LoadBGRA(px, w*4)
		d.Process(0)
		bef := make([]byte, len(px))
		hw := w / 2
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				v := d.clo[min(y/2, h/2-1)*hw+min(x/2, hw-1)]
				i := (y*w + x) * 4
				bef[i], bef[i+1], bef[i+2], bef[i+3] = v, v, v, 255
			}
		}
		if tr, _, _, _ := runSpawn(s, bef, px, w, 0, 0, w&^1, h&^1); tr >= 1 && tr <= 2 {
			oc++
		}
	}
	out += fmt.Sprintf("old %d/2 ", oc)
	// clips
	for _, f := range []string{"clips2/spawn_0002_145033.sdclip", "clips2/spawn_0003_145043.sdclip", "clips2/spawn_0001_145026.sdclip", "new15/spawn_0004_175457.sdclip"} {
		trigs, firstT := clipTriggers(t, s, filepath.Join(S, f))
		out += fmt.Sprintf("%s:%d@%d ", f[len(f)-13:len(f)-7], trigs, firstT)
	}
	return out
}

// clipTriggers replays a clip like the live loop (dupes skipped, 3 s
// cooldown with rebaseline) and returns the number of alerts and the time of
// the first, relative to the clip's original trigger.
func clipTriggers(t *testing.T, s Settings, path string) (n int, first int64) {
	w, h, ti, frames, err := readClip(path)
	if err != nil {
		t.Fatal(err)
	}
	d := NewDetector(s, w*2, h*2)
	var prev []uint8
	first = -99999
	last := int64(-1 << 40)
	for _, fr := range frames {
		if prev != nil && string(prev) == string(fr.pix) {
			continue
		}
		prev = fr.pix
		copy(d.lum, fr.pix)
		r := d.Process(fr.t)
		if r.Triggered && fr.t-last >= 3000 {
			last = fr.t
			n++
			if first == -99999 {
				first = fr.t - frames[ti].t
			}
		}
	}
	return
}

func TestEval(t *testing.T) {
	if os.Getenv("EVAL") == "" {
		t.Skip()
	}
	vs := []evalVariant{
		{"defaults", func(s *Settings) {}, func() {}},
		{"parallax off", func(s *Settings) { s.ParallaxPx = 0 }, func() {}},
		{"dark check off", func(s *Settings) {}, func() { darkCheckOn = false }},
		{"both off", func(s *Settings) { s.ParallaxPx = 0 }, func() { darkCheckOn = false }},
	}
	if p := os.Getenv("SPAWN_INI"); p != "" {
		cfg, _, _ := LoadConfig(tempCopy(t, p))
		vs = append(vs, evalVariant{"your ini", func(s *Settings) { *s = cfg.Settings }, func() {}})
	}
	scenes := zoomScenes(t)
	for _, v := range vs {
		s := legacyConfig().Settings
		v.mod(&s)
		darkCheckOn, darkR, darkDiv = true, 0, 3
		v.pre()
		sp := evalSpawn(t, s)
		zf, zr, zm, _ := zoomRuns(s, scenes, [4]int{839, 91, 1198, 426})
		t.Logf("%-22s %s| zoom FA %d/%d max %d", v.name, sp, zf, zr, zm)
	}
	darkCheckOn, darkR, darkDiv = true, 0, 3
}
