package main

// Cross-version check: the same scenarios, run unchanged on any build of the
// detector (only uses NewDetector / LoadGray / Process / Result.Triggered,
// Result.Blobs and the shared test helpers). Most scenarios here were NOT
// used for tuning (different speeds, frame rate, box position, fades).
//
//	XC_DIR=<scratch> SPAWN_IMG_DIR=.. SPAWN_GEN_DIR=.. [XC_INI=ini] go test -run TestXCheck -v

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func xcGrey(px []byte, W, H int) []byte {
	g := make([]byte, W*H)
	for i := range g {
		p := px[i*4:]
		g[i] = uint8((uint32(p[2])*77 + uint32(p[1])*150 + uint32(p[0])*29) >> 8)
	}
	return g
}

// xcRender: grey frame of the box (x0,y0,rw,rh) from scene a blended toward
// scene b by alpha, zoomed by scale about (cx,cy), times brightness gain.
func xcRender(a, b []byte, W, H int, alpha, scale, cx, cy, gain float64, x0, y0, rw, rh int, out []byte) {
	for y := 0; y < rh; y++ {
		sy := cy + (float64(y0+y)-cy)/scale
		iy := min(max(int(sy), 0), H-2)
		fy := sy - float64(int(sy))
		for x := 0; x < rw; x++ {
			sx := cx + (float64(x0+x)-cx)/scale
			ix := min(max(int(sx), 0), W-2)
			fx := sx - float64(int(sx))
			p := iy*W + ix
			bl := func(img []byte) float64 {
				t := float64(img[p])*(1-fx) + float64(img[p+1])*fx
				u := float64(img[p+W])*(1-fx) + float64(img[p+W+1])*fx
				return t*(1-fy) + u*fy
			}
			v := bl(a)
			if alpha > 0 {
				v += (bl(b) - v) * alpha
			}
			out[y*rw+x] = uint8(min(max(v*gain+0.5, 0), 255))
		}
	}
}

type xcScene struct {
	name          string
	before, after []byte // after = nil for scenes with no spawn image
	W, H          int
}

func xcScenes(t *testing.T) []xcScene {
	d0, g0 := os.Getenv("SPAWN_IMG_DIR"), os.Getenv("SPAWN_GEN_DIR")
	var sc []xcScene
	for _, k := range []string{"941c169c", "7bc5a983", "e5182fea", "38cf75b9", "b567d3e7"} {
		a, W, H := loadBGRA(t, filepath.Join(d0, k+"-image.png"))
		b, _, _ := loadBGRA(t, filepath.Join(g0, k+"-before.png"))
		sc = append(sc, xcScene{k[:4], xcGrey(b, W, H), xcGrey(a, W, H), W, H})
	}
	r, W, H := loadBGRA(t, filepath.Join(d0, "4881bce4-image.png"))
	sc = append(sc, xcScene{"ref", xcGrey(r, W, H), nil, W, H})
	return sc
}

// xcRun plays one scenario. motion(tms) gives scale, cx shift, gain; spawnAt
// < 0 means no spawn. Returns first trigger time (-1 none) relative to the
// spawn start (or to 0), and whether any trigger came before the spawn.
func xcRun(s Settings, sc xcScene, box [4]int, fps float64, durMs float64, hitchAt float64,
	motion func(tms float64) (scale, dx, gain float64), spawnAt, rampMs, strength float64) (first float64, early bool) {
	x0, y0, rw, rh := box[0], box[1], box[2], box[3]
	d := NewDetector(s, rw, rh)
	buf := make([]byte, rw*rh)
	first = -1
	tm := 0.0
	cx, cy := float64(sc.W)/2, float64(sc.H)/2
	for tm <= durMs {
		scale, dx, gain := motion(tm)
		alpha := 0.0
		if spawnAt >= 0 && tm >= spawnAt && sc.after != nil {
			alpha = min((tm-spawnAt+1000/fps)/rampMs, 1) * strength
		}
		xcRender(sc.before, sc.after, sc.W, sc.H, alpha, scale, cx-dx, cy, gain, x0, y0, rw, rh, buf)
		d.LoadGray(buf, rw)
		r := d.Process(int64(tm))
		if r.Triggered {
			if spawnAt >= 0 && tm < spawnAt {
				early = true
			} else if first < 0 {
				first = tm - max(spawnAt, 0)
			}
		}
		tm += 1000 / fps
		if hitchAt > 0 && tm > hitchAt && tm-1000/fps <= hitchAt {
			tm += 65
		}
	}
	return
}

func TestXCheck(t *testing.T) {
	X := os.Getenv("XC_DIR")
	if X == "" {
		t.Skip()
	}
	s := legacyConfig().Settings
	label := "defaults"
	if p := os.Getenv("XC_INI"); p != "" {
		cfg, _, err := LoadConfig(tempCopy(t, p))
		if err != nil {
			t.Fatal(err)
		}
		s, label = cfg.Settings, "ini "+filepath.Base(p)
	}
	t.Logf("settings (%s): %+v", label, s)
	scenes := xcScenes(t)
	still := func(float64) (float64, float64, float64) { return 1, 0, 1 }
	userBox := [4]int{839, 91, 1198, 426} // the box the user has now
	oldBox := [4]int{718, 281, 884, 462}  // an earlier box (held out)
	spawnBoxes := [][4]int{{860, 40, 884, 462}, {700, 50, 1198, 426}}

	// --- 1. synthetic spawns, held out: 165 fps, 45/90 ms fade-in, three
	// strengths, still / slow pan / walking forward, two box positions.
	var lags []float64
	hit, n := 0, 0
	byCond := map[string][2]int{}
	for _, scn := range scenes[:5] {
		for _, box := range spawnBoxes {
			for _, ramp := range []float64{45, 90} {
				for _, st := range []float64{0.6, 0.8, 1.0} {
					for mi, mv := range []func(float64) (float64, float64, float64){
						still,
						func(tm float64) (float64, float64, float64) { return 1, -90 * tm / 1000, 1 },
						func(tm float64) (float64, float64, float64) { return 1 + 0.12*tm/1000, 0, 1 },
					} {
						f, early := xcRun(s, scn, box, 165, 1300, -1, mv, 600, ramp, st)
						n++
						key := fmt.Sprintf("str%.1f/%s", st, []string{"still", "pan", "walk"}[mi])
						c := byCond[key]
						c[1]++
						if f >= 0 && !early && f <= 400 {
							hit++
							c[0]++
							lags = append(lags, f)
						}
						byCond[key] = c
					}
				}
			}
		}
	}
	sort.Float64s(lags)
	q := func(p float64) float64 {
		if len(lags) == 0 {
			return -1
		}
		return lags[min(int(p*float64(len(lags))), len(lags)-1)]
	}
	keys := make([]string, 0, len(byCond))
	for k := range byCond {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	det := ""
	for _, k := range keys {
		det += fmt.Sprintf(" %s %d/%d", k, byCond[k][0], byCond[k][1])
	}
	t.Logf("SPAWNS held-out: detected %d/%d  (after start: median %.0f ms, 90%% %.0f, max %.0f)\n   %s", hit, n, q(.5), q(.9), q(1), det)

	// --- 2. false alarms, held out: walking/turning (zoom rates and centres
	// not tuned on), 165 fps, a 65 ms hitch, on the user's box and an old box.
	fa, runs := 0, 0
	faDet := ""
	for _, box := range [][4]int{userBox, oldBox} {
		for _, scn := range scenes {
			sfa := 0
			for _, rate := range []float64{0.15, 0.3, -0.15, -0.3} {
				for _, turn := range []float64{0, -200, 150} {
					for _, off := range []float64{0, 250} {
						mv := func(tm float64) (float64, float64, float64) {
							return 1 + rate*tm/1000, turn*tm/1000 + off, 1
						}
						f, _ := xcRun(s, scn, box, 165, 700, 380, mv, -1, 0, 0)
						runs++
						if f >= 100 { // ignore the first 100 ms (no memory yet)
							fa++
							sfa++
						}
					}
				}
			}
			faDet += fmt.Sprintf(" %s:%d", scn.name, sfa)
		}
		faDet += " |"
	}
	t.Logf("FALSE ALARMS walking/turning held-out: %d/%d  [%s]", fa, runs, faDet)

	// --- 3. loading-screen fade-in and shadows (not tuned on).
	fa2, runs2 := 0, 0
	for _, box := range [][4]int{userBox, oldBox} {
		for _, scn := range scenes {
			for _, fadeMs := range []float64{250, 500, 900} {
				mv := func(tm float64) (float64, float64, float64) {
					return 1, 0, min(max((tm-200)/fadeMs, 0), 1)
				}
				f, _ := xcRun(s, scn, box, 165, 1600, -1, mv, -1, 0, 0)
				runs2++
				if f >= 100 {
					fa2++
				}
			}
			for _, depth := range []float64{0.6, 0.8} {
				mv := func(tm float64) (float64, float64, float64) {
					g := 1.0
					if tm > 300 && tm < 900 {
						g = depth
					}
					return 1, 30 * tm / 1000, g
				}
				f, _ := xcRun(s, scn, box, 165, 1300, -1, mv, -1, 0, 0)
				runs2++
				if f >= 100 {
					fa2++
				}
			}
		}
	}
	t.Logf("FALSE ALARMS fades/shadows held-out: %d/%d", fa2, runs2)

	// --- 4. stuttering fast pans (hitches), not tuned on.
	fa3, runs3 := 0, 0
	for _, box := range [][4]int{userBox, oldBox} {
		for _, scn := range scenes {
			for _, sp := range []float64{400, -700, 1200} {
				mv := func(tm float64) (float64, float64, float64) { return 1, sp * tm / 1000, 1 }
				f, _ := xcRun(s, scn, box, 165, 900, 450, mv, -1, 0, 0)
				runs3++
				if f >= 100 {
					fa3++
				}
			}
		}
	}
	t.Logf("FALSE ALARMS stuttering pans held-out: %d/%d", fa3, runs3)

	// --- 5. real footage.
	out := ""
	if data, err := os.ReadFile(filepath.Join(X, "clip/full.raw")); err == nil {
		W, H := 2560, 1440
		x0, y0, rw, rh := 840, 150, 400, 450 // the area tuned on the first clip
		d := NewDetector(s, rw, rh)
		roi := make([]byte, rw*rh)
		first := -1
		for f := 0; f < len(data)/(W*H); f++ {
			fr := data[f*W*H:]
			for y := 0; y < rh; y++ {
				for x, v := range fr[(y0+y)*W+x0 : (y0+y)*W+x0+rw] {
					roi[y*rw+x] = uint8(min(max((int(v)-16)*255/219, 0), 255))
				}
			}
			d.LoadGray(roi, rw)
			if r := d.Process(int64(f) * 1000 / 60); r.Triggered && first < 0 {
				first = f
			}
		}
		out += fmt.Sprintf("60fps recording: first trigger frame %d (shards start frame 34)", first)
	}
	for _, c := range []string{"new15/spawn_0004_175457.sdclip", "clips2/spawn_0001_145026.sdclip", "clips2/spawn_0002_145033.sdclip", "clips2/spawn_0003_145043.sdclip", "clips2/spawn_0005_145141.sdclip"} {
		w, h, ti, frames, err := readClip(filepath.Join(X, c))
		if err != nil {
			t.Fatal(err)
		}
		d := NewDetector(s, w*2, h*2)
		var prev []uint8
		var trig []int64
		for _, fr := range frames {
			if prev != nil && string(prev) == string(fr.pix) {
				continue
			}
			prev = fr.pix
			copy(d.lum, fr.pix)
			if r := d.Process(fr.t); r.Triggered {
				trig = append(trig, fr.t-frames[ti].t)
			}
		}
		firstT := "none"
		if len(trig) > 0 {
			firstT = fmt.Sprintf("%+d", trig[0])
		}
		out += fmt.Sprintf(" | %s first %s", c[len(c)-13:len(c)-7], firstT)
	}
	t.Logf("REAL: %s", out)
}
