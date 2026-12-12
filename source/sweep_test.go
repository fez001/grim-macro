package main

// Tuning harness: scores one set of Settings against every recorded scenario.
//   SPAWN_IMG_DIR=<attachments> SPAWN_GEN_DIR=<inpainted befores> SPAWN_RAW=<clip>
//   go test -run Sweep -v

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Second spawn scene (the dim lilac arch, shards at contrast ~30 on a ~120
// background). Each frame has a matching "-before.png" with the shards
// inpainted away, made by inpaint.py.
var cloudFrames = []string{"941c169c", "7bc5a983", "e5182fea", "38cf75b9", "b567d3e7"}

// Watch area the user set with F7 (2560x1440), found by matching their snapshot.
const userROIX, userROIY, userROIW, userROIH = 718, 281, 884, 462

type score struct {
	cloudTrig, cloudN int    // cloud frames that triggered (of 5) at a cloud-centred area
	userTrig          int    // ... at the user's own area
	cloudDetail       string // per-frame counts
	oldTrig           int    // old crops triggered (of 2)
	replayFirst       int    // first trigger frame in the replay clip (-1 none)
	replayNegMax      string // biggest counts in replay frames before the spawn
	panFalse, panRuns int
	panDetail         string
}

func genDir(t *testing.T) string {
	d := os.Getenv("SPAWN_GEN_DIR")
	if d == "" {
		t.Skip("set SPAWN_GEN_DIR")
	}
	return d
}

// runSpawn: quiet "before" frames, then the spawn frame 3 times. Returns the
// spawn frame index that triggered (1-based, -1 none) and the max counts.
func runSpawn(s Settings, before, after []byte, W, x0, y0, rw, rh int) (trig, maxN, maxC, maxB int) {
	d := NewDetector(s, rw, rh)
	ms := int64(0)
	b, _, _ := crop(before, W, x0, y0, rw, rh)
	a, _, _ := crop(after, W, x0, y0, rw, rh)
	for i := 0; i < 12; i++ {
		d.LoadBGRA(b, rw*4)
		d.Process(ms)
		ms += 16
	}
	trig = -1
	for i := 1; i <= 3; i++ {
		d.LoadBGRA(a, rw*4)
		r := d.Process(ms)
		ms += 16
		maxN, maxC, maxB = max(maxN, r.Pixels), max(maxC, r.Cells), max(maxB, r.Blobs)
		if r.Triggered && trig < 0 {
			trig = i
		}
	}
	return
}

func scoreSettings(t *testing.T, s Settings) score {
	var sc score
	d0, g0 := dir(t), genDir(t)
	// --- new cloud scene ---
	for _, k := range cloudFrames {
		after, W, H := loadBGRA(t, filepath.Join(d0, k+"-image.png"))
		before, _, _ := loadBGRA(t, filepath.Join(g0, k+"-before.png"))
		_ = H
		// cloud-centred area, same size as the user's
		tr, n, c, b := runSpawn(s, before, after, W, 900, 60, userROIW, userROIH)
		if tr >= 1 && tr <= 2 {
			sc.cloudTrig++
		}
		tu, nu, cu, bu := runSpawn(s, before, after, W, userROIX, userROIY, userROIW, userROIH)
		if tu >= 1 && tu <= 2 {
			sc.userTrig++
		}
		sc.cloudDetail += fmt.Sprintf(" %s[c:%d n%d c%d b%d | u:%d n%d c%d b%d]", k[:4], tr, n, c, b, tu, nu, cu, bu)
	}
	// --- old crops ---
	for _, name := range []string{imgFar, imgClose} {
		px, w, h := loadBGRA(t, filepath.Join(d0, name))
		d := NewDetector(s, w, h)
		d.LoadBGRA(px, w*4)
		d.Process(0)
		// speck-free version at full res: upsample the closing
		clo := d.clo
		bef := make([]byte, len(px))
		hw := w / 2
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				v := clo[min(y/2, h/2-1)*hw+min(x/2, hw-1)]
				i := (y*w + x) * 4
				bef[i], bef[i+1], bef[i+2], bef[i+3] = v, v, v, 255
			}
		}
		if tr, _, _, _ := runSpawn(s, bef, px, w, 0, 0, w&^1, h&^1); tr >= 1 && tr <= 2 {
			sc.oldTrig++
		}
	}
	// --- replay clip (old scene, real 60 fps video, spawn at ~frame 36) ---
	sc.replayFirst = -2
	if path := os.Getenv("SPAWN_RAW"); path != "" {
		data, err := os.ReadFile(path)
		if err == nil {
			W, H := 2560, 1440
			cfg := legacyConfig()
			x0, y0, rw, rh := cfg.ROIPixels(W, H)
			d := NewDetector(s, rw, rh)
			roi := make([]byte, rw*rh)
			sc.replayFirst = -1
			mn, mc, mb := 0, 0, 0
			for f := 0; f < len(data)/(W*H); f++ {
				fr := data[f*W*H:]
				for y := 0; y < rh; y++ {
					src := fr[(y0+y)*W+x0 : (y0+y)*W+x0+rw]
					for x, v := range src {
						fv := (int(v) - 16) * 255 / 219
						roi[y*rw+x] = uint8(min(max(fv, 0), 255))
					}
				}
				d.LoadGray(roi, rw)
				r := d.Process(int64(f) * 1000 / 60)
				if r.Triggered && sc.replayFirst < 0 {
					sc.replayFirst = f
				}
				if f < 34 {
					mn, mc, mb = max(mn, r.Pixels), max(mc, r.Cells), max(mb, r.Blobs)
				}
			}
			sc.replayNegMax = fmt.Sprintf("n%d c%d b%d", mn, mc, mb)
		}
	}
	// --- pans over the speck-free new scene and the old reference ---
	type scene struct {
		px     []byte
		W      int
		x0, y0 int
	}
	var scenes []scene
	for _, k := range cloudFrames {
		px, W, _ := loadBGRA(t, filepath.Join(g0, k+"-before.png"))
		scenes = append(scenes, scene{px, W, 900, 60}, scene{px, W, userROIX, userROIY})
	}
	ref, W, H := loadBGRA(t, filepath.Join(d0, imgRef))
	cx0, cy0, _, _ := legacyConfig().ROIPixels(W, H)
	scenes = append(scenes, scene{ref, W, cx0, cy0})
	for si, scn := range scenes {
		rw, rh := userROIW, userROIH
		pn, pc, pb, pf := 0, 0, 0, 0
		for _, sp := range []int{1, 3, 6, 10, 15, 20} {
			for _, dir := range []int{1, -1} {
				d := NewDetector(s, rw, rh)
				ms := int64(0)
				pos := 0
				step := func() Result {
					x := scn.x0 + 150 + dir*pos
					y := scn.y0 + 40 + (dir*pos)/6
					c, _, _ := crop(scn.px, scn.W, x, y, rw, rh)
					d.LoadBGRA(c, rw*4)
					r := d.Process(ms)
					ms += 16
					return r
				}
				for i := 0; i < 12; i++ {
					step()
				}
				fa := false
				for i := 0; i < 40 && pos+sp <= 140; i++ {
					pos += sp
					r := step()
					pn, pc, pb = max(pn, r.Pixels), max(pc, r.Cells), max(pb, r.Blobs)
					if r.Triggered {
						fa = true
					}
				}
				sc.panRuns++
				if fa {
					sc.panFalse++
					pf++
				}
			}
		}
		sc.panDetail += fmt.Sprintf(" s%d[n%d c%d b%d f%d]", si, pn, pc, pb, pf)
	}
	return sc
}

// The second spawn scene must trigger, the replay must trigger on the spawn
// only, and pans over both scenes must stay quiet. SWEEP_ALL=1 also scores
// some alternative settings (slow; for tuning).
func TestSweep(t *testing.T) {
	genDir(t)
	base := legacyConfig().Settings
	type variant struct {
		name string
		mod  func(s *Settings)
	}
	vs := []variant{{"default", func(s *Settings) {}}}
	if os.Getenv("SWEEP_ALL") != "" {
		for _, con := range []int{20, 24, 28} {
			for _, mb := range []int{14, 18, 22} {
				con, mb := con, mb
				vs = append(vs, variant{fmt.Sprintf("con%d sp%d", con, mb), func(s *Settings) {
					s.SpeckContrast, s.MinSpecks = con, mb
				}})
			}
		}
	}
	for i, v := range vs {
		s := base
		v.mod(&s)
		sc := scoreSettings(t, s)
		t.Logf("%-14s cloud %d/5 user-area %d/5 old %d/2 replay first=%d neg(%s) pans false %d/%d\n   %s\n   pans:%s",
			v.name, sc.cloudTrig, sc.userTrig, sc.oldTrig, sc.replayFirst, sc.replayNegMax, sc.panFalse, sc.panRuns, sc.cloudDetail, sc.panDetail)
		if i == 0 {
			if sc.cloudTrig != 5 || sc.oldTrig != 2 || sc.panFalse != 0 {
				t.Errorf("default settings: cloud %d/5, old %d/2, pan false alarms %d", sc.cloudTrig, sc.oldTrig, sc.panFalse)
			}
			// Detection must come soon after the shards start (frame 34).
			if sc.replayFirst != -2 && (sc.replayFirst < 35 || sc.replayFirst > 40) {
				t.Errorf("replay first trigger at frame %d, spawn starts at ~34", sc.replayFirst)
			}
		}
	}
}
