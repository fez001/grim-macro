package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// Balance check for the new-build-only switches: sensitivity (incl. while
// walking), speed, held-out false alarms, and the two real recordings.
//
//	TUNE2=1 XC_DIR=.. SPAWN_IMG_DIR=.. SPAWN_GEN_DIR=.. go test -run TestTune2 -v
func TestTune2(t *testing.T) {
	X := os.Getenv("XC_DIR")
	if X == "" || os.Getenv("TUNE2") == "" {
		t.Skip()
	}
	scenes := xcScenes(t)
	type variant struct {
		name          string
		par, dR, dDiv int
		dark          bool
		fw            bool // fade guard over the whole window
		minSp         int  // 0 = default
	}
	vs := []variant{
		{"now r6 m/3 a9", 9, 6, 3, true, false, 0},
		{"dark off a9", 9, 0, 3, false, false, 0},
		{"r4 m/3 a9", 9, 4, 3, true, false, 0},
		{"r6 m/6 a9", 9, 6, 6, true, false, 0},
		{"r6 m/3 a6", 6, 6, 3, true, false, 0},
		{"r4 m/6 a9", 9, 4, 6, true, false, 0},
	}
	if os.Getenv("TUNE2_SET") == "2" {
		vs = []variant{
			{"fw dark off a9", 9, 0, 3, false, true, 0},
			{"fw dark off a12", 12, 0, 3, false, true, 0},
			{"fw dark off a9 sp18", 9, 0, 3, false, true, 18},
			{"fw r6 m/3 a9", 9, 6, 3, true, true, 0},
		}
	}
	if v := os.Getenv("TUNE2_ONLY"); v != "" {
		var keep []variant
		for _, x := range vs {
			if x.name == v {
				keep = append(keep, x)
			}
		}
		vs = keep
	}
	userBox := [4]int{839, 91, 1198, 426}
	for _, v := range vs {
		s := legacyConfig().Settings
		s.ParallaxPx = v.par
		if v.minSp > 0 {
			s.MinSpecks = v.minSp
		}
		darkCheckOn, darkR, darkDiv, fadeWindow = v.dark, v.dR, v.dDiv, v.fw
		// spawns
		var lags []float64
		hit, n, walkHit, walkN := 0, 0, 0, 0
		for _, scn := range scenes[:5] {
			for _, box := range [][4]int{{860, 40, 884, 462}, {700, 50, 1198, 426}} {
				for _, ramp := range []float64{45, 90} {
					for _, st := range []float64{0.8, 1.0} {
						for mi, mv := range []func(float64) (float64, float64, float64){
							func(float64) (float64, float64, float64) { return 1, 0, 1 },
							func(tm float64) (float64, float64, float64) { return 1 + 0.12*tm/1000, 0, 1 },
						} {
							f, early := xcRun(s, scn, box, 165, 1100, -1, mv, 600, ramp, st)
							n++
							if mi == 1 {
								walkN++
							}
							if f >= 0 && !early && f <= 400 {
								hit++
								lags = append(lags, f)
								if mi == 1 {
									walkHit++
								}
							}
						}
					}
				}
			}
		}
		sort.Float64s(lags)
		q := func(p float64) float64 { return lags[min(int(p*float64(len(lags))), len(lags)-1)] }
		// false alarms: walking/turning and fades on the user's box
		fa, runs := 0, 0
		for _, scn := range scenes {
			for _, rate := range []float64{0.15, 0.3, -0.15, -0.3} {
				for _, turn := range []float64{0, -200, 150} {
					for _, off := range []float64{0, 250} {
						mv := func(tm float64) (float64, float64, float64) { return 1 + rate*tm/1000, turn*tm/1000 + off, 1 }
						if f, _ := xcRun(s, scn, userBox, 165, 700, 380, mv, -1, 0, 0); f >= 100 {
							fa++
						}
						runs++
					}
				}
			}
		}
		fa2, runs2 := 0, 0
		for _, scn := range scenes {
			for _, fadeMs := range []float64{250, 500, 900} {
				mv := func(tm float64) (float64, float64, float64) { return 1, 0, min(max((tm-200)/fadeMs, 0), 1) }
				if f, _ := xcRun(s, scn, userBox, 165, 1600, -1, mv, -1, 0, 0); f >= 100 {
					fa2++
				}
				runs2++
			}
			for _, depth := range []float64{0.6, 0.8} {
				mv := func(tm float64) (float64, float64, float64) {
					g := 1.0
					if tm > 300 && tm < 900 {
						g = depth
					}
					return 1, 30 * tm / 1000, g
				}
				if f, _ := xcRun(s, scn, userBox, 165, 1300, -1, mv, -1, 0, 0); f >= 100 {
					fa2++
				}
				runs2++
			}
		}
		// real: user's 17:54 clip (real spawn starts +184) and the recording
		w, h, ti, frames, _ := readClip(filepath.Join(X, "new15/spawn_0004_175457.sdclip"))
		d := NewDetector(s, w*2, h*2)
		var prev []uint8
		clipFirst := "none"
		for _, fr := range frames {
			if prev != nil && string(prev) == string(fr.pix) {
				continue
			}
			prev = fr.pix
			copy(d.lum, fr.pix)
			if r := d.Process(fr.t); r.Triggered && clipFirst == "none" {
				clipFirst = fmt.Sprintf("%+d", fr.t-frames[ti].t)
			}
		}
		t.Logf("%-14s spawns %d/%d (walking %d/%d) after start median %.0f 90%% %.0f max %.0f | FA walk/turn %d/%d fades %d/%d | 17:54 clip first %s (spawn +184)",
			v.name, hit, n, walkHit, walkN, q(.5), q(.9), q(1), fa, runs, fa2, runs2, clipFirst)
	}
	darkCheckOn, darkR, darkDiv, fadeWindow = true, 0, 3, true
}
