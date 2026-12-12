package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// How many beeps each recording gives with different quiet periods (no fixed
// cooldown), and when.
//
//	SCR=<scratch> SPAWN_IMG_DIR=.. SPAWN_GEN_DIR=.. REARM=1 go test -run TestRearmSweep -v
func TestRearmSweep(t *testing.T) {
	S := os.Getenv("SCR")
	if S == "" || os.Getenv("REARM") == "" {
		t.Skip()
	}
	s := legacyConfig().Settings
	clips := []string{"new15/spawn_0004_175457.sdclip", "clips2/spawn_0001_145026.sdclip", "clips2/spawn_0002_145033.sdclip", "clips2/spawn_0003_145043.sdclip", "clips2/spawn_0005_145141.sdclip"}
	for _, q := range []int{0, 100, 150, 200, 300, 500} {
		line := fmt.Sprintf("quiet %3d:", q)
		for _, c := range clips {
			w, h, ti, frames, err := readClip(filepath.Join(S, c))
			if err != nil {
				t.Fatal(err)
			}
			d := NewDetector(s, w*2, h*2)
			ra := newRearm(q, s.MinSpecks)
			var prev []uint8
			beeps := ""
			for _, fr := range frames {
				if prev != nil && string(prev) == string(fr.pix) {
					continue
				}
				prev = fr.pix
				copy(d.lum, fr.pix)
				if ra.step(fr.t, d.Process(fr.t)) {
					beeps += fmt.Sprintf("%+d,", fr.t-frames[ti].t)
				}
			}
			line += fmt.Sprintf("  %s[%s]", c[len(c)-13:len(c)-7], beeps)
		}
		// synthetic spawns: beeps per spawn (should be 1)
		d0, g0 := os.Getenv("SPAWN_IMG_DIR"), os.Getenv("SPAWN_GEN_DIR")
		multi, one, none := 0, 0, 0
		for _, k := range cloudFrames {
			after, W, _ := loadBGRA(t, filepath.Join(d0, k+"-image.png"))
			before, _, _ := loadBGRA(t, filepath.Join(g0, k+"-before.png"))
			for _, pan := range []float64{0, 120} {
				n := countSynthBeeps(t, s, before, after, W, 144, 60, 1.0, pan, q)
				switch {
				case n == 0:
					none++
				case n == 1:
					one++
				default:
					multi++
				}
			}
		}
		line += fmt.Sprintf("  synth: one beep %d, more %d, none %d", one, multi, none)
		t.Log(line)
	}
}

// countSynthBeeps: a synthetic spawn fades in and stays for 1.5 s.
func countSynthBeeps(t *testing.T, s Settings, before, after []byte, W, fps, rampMs int, strength, pan float64, quiet int) int {
	x0, y0, rw, rh := 900, 60, userROIW, userROIH
	d := NewDetector(s, rw, rh)
	ra := newRearm(quiet, s.MinSpecks)
	frame := make([]byte, rw*rh*4)
	dt := 1000.0 / float64(fps)
	n := 0
	for f := 0; float64(f)*dt < 2200; f++ {
		tm := float64(f) * dt
		alpha := 0.0
		if tm >= 700 {
			alpha = min((tm-700+dt)/float64(rampMs), 1) * strength
		}
		p := int(pan * tm / 1000)
		for y := 0; y < rh; y++ {
			for x := 0; x < rw; x++ {
				i := ((y0+y)*W + x0 + x + p) * 4
				o := (y*rw + x) * 4
				for ch := 0; ch < 3; ch++ {
					frame[o+ch] = uint8(float64(before[i+ch]) + (float64(after[i+ch])-float64(before[i+ch]))*alpha + 0.5)
				}
				frame[o+3] = 255
			}
		}
		d.LoadBGRA(frame, rw*4)
		if ra.step(int64(tm), d.Process(int64(tm))) {
			n++
		}
	}
	return n
}

// Two separate spawns 0.7 s and 1 s apart must both beep (the old 3 s
// cooldown missed the second); one spawn must beep once.
func TestRearmTwoSpawns(t *testing.T) {
	d0, g0 := os.Getenv("SPAWN_IMG_DIR"), os.Getenv("SPAWN_GEN_DIR")
	if g0 == "" {
		t.Skip("set SPAWN_IMG_DIR and SPAWN_GEN_DIR")
	}
	s := legacyConfig().Settings
	cfg := legacyConfig()
	for _, k := range []string{"941c169c", "7bc5a983"} {
		after, W, _ := loadBGRA(t, filepath.Join(d0, k+"-image.png"))
		before, _, _ := loadBGRA(t, filepath.Join(g0, k+"-before.png"))
		for _, gap := range []float64{0, 700, 1000} { // 0 = only one spawn
			x0, y0, rw, rh := 900, 60, userROIW, userROIH
			d := NewDetector(s, rw, rh)
			ra := newRearm(cfg.RearmMs, s.MinSpecks)
			frame := make([]byte, rw*rh*4)
			var beeps []int
			for f := 0; float64(f)*1000/165 < 2600; f++ {
				tm := float64(f) * 1000 / 165
				alpha := 0.0
				switch {
				case tm >= 600 && tm < 1100: // first spawn, then it's gone
					alpha = min((tm-600)/45, 1)
				case gap > 0 && tm >= 600+gap: // second spawn
					alpha = min((tm-600-gap)/45, 1)
				}
				for y := 0; y < rh; y++ {
					for x := 0; x < rw; x++ {
						i := ((y0+y)*W + x0 + x) * 4
						o := (y*rw + x) * 4
						for ch := 0; ch < 3; ch++ {
							frame[o+ch] = uint8(float64(before[i+ch]) + (float64(after[i+ch])-float64(before[i+ch]))*alpha + 0.5)
						}
						frame[o+3] = 255
					}
				}
				d.LoadBGRA(frame, rw*4)
				if ra.step(int64(tm), d.Process(int64(tm))) {
					beeps = append(beeps, int(tm))
				}
			}
			want := 2
			if gap == 0 {
				want = 1
			}
			t.Logf("%s gap %4.0f ms: beeps at %v", k[:4], gap, beeps)
			if len(beeps) != want {
				t.Errorf("%s gap %.0f: %d beeps, want %d", k[:4], gap, len(beeps), want)
			}
		}
	}
}
