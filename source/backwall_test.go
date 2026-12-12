package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Every real clip, in both profiles (detector.ini and Swatch custom), at the
// frame rate it was captured at and replayed at 60-540 fps (frames blended
// between the captured ones), at 1440p and scaled down to 1080p. Writes one
// line per run (detection and start, ms from the recorded detection) to
// SPAWN_OUT, so two builds can be compared line by line. Not shipped clips:
//
//	SPAWN_CLIPS=dir SPAWN_INI=detector.ini SPAWN_SWATCH=detector_swatch.ini \
//	SPAWN_OUT=out.txt go test -run AllClipsAllRates -v -timeout 60m
func TestAllClipsAllRates(t *testing.T) {
	dir, ini, sw, out := os.Getenv("SPAWN_CLIPS"), os.Getenv("SPAWN_INI"), os.Getenv("SPAWN_SWATCH"), os.Getenv("SPAWN_OUT")
	if dir == "" || ini == "" || sw == "" || out == "" {
		t.Skip("set SPAWN_CLIPS, SPAWN_INI, SPAWN_SWATCH and SPAWN_OUT")
	}
	if os.Getenv("SPAWN_NOMOVING") != "" { // the build before the moving-scenery fix
		faintMovingOn = false
		defer func() { faintMovingOn = true }()
	}
	if os.Getenv("SPAWN_NOLOCAL") != "" {
		sustainLocalEnabled = false
		defer func() { sustainLocalEnabled = true }()
	}
	fpsList := []int{0, 60, 120, 144, 240, 360, 480, 540}
	if v := os.Getenv("SPAWN_FPS"); v != "" {
		fpsList = nil
		for _, x := range strings.Split(v, ",") {
			var n int
			fmt.Sscan(x, &n)
			fpsList = append(fpsList, n)
		}
	}
	scales := []float64{1, 0.75}
	if os.Getenv("SPAWN_1440") != "" {
		scales = []float64{1}
	}
	td := t.TempDir()
	b, _ := os.ReadFile(ini)
	os.WriteFile(filepath.Join(td, "detector.ini"), b, 0644)
	b, _ = os.ReadFile(sw)
	os.WriteFile(filepath.Join(td, "detector_swatch.ini"), b, 0644)
	cfg, _, err := LoadConfig(filepath.Join(td, "detector.ini"))
	if err != nil || cfg.SwatchErr != "" {
		t.Fatal(err, cfg.SwatchErr)
	}
	names, _ := filepath.Glob(filepath.Join(dir, "*"+os.Getenv("SPAWN_ONLY")+"*.sdclip"))
	sort.Strings(names)
	var lines []string
	for _, path := range names {
		w, h, ti, frames, err := readClip(path)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(path)
		for _, k := range scales {
			cw, ch, cf := w, h, frames
			if k != 1 {
				cw, ch, cf = scaleFrames(w, h, frames, k)
			}
			for _, fps := range fpsList {
				rf, rti := cf, ti
				if fps > 0 {
					rf, rti = resampleFrames(cf, ti, fps)
				}
				for _, p := range []struct {
					n string
					s Settings
				}{{"default", cfg.Settings}, {"swatch", cfg.SwatchSet}} {
					s := p.s.Scaled(k)
					rs := ReplaySettings{S: s, MinSpecks: s.MinSpecks, RearmMs: cfg.RearmMs}
					r := runReplay(name, cw, ch, rti, rf, rs)
					det, st := "none", "none"
					if r.fired >= 0 {
						det = fmt.Sprint(r.frames[r.fired].t)
						st = fmt.Sprint(r.frames[r.start].t)
					}
					var fires []string
					for _, f := range r.frames {
						if f.fired {
							fires = append(fires, fmt.Sprint(f.t))
						}
					}
					lines = append(lines, fmt.Sprintf("%s\t%gp\t%s\tfps=%d\tdet=%s\tstart=%s\tfires=%s", name, 1440*k, p.n, fps, det, st, strings.Join(fires, ",")))
				}
			}
		}
		t.Log(name, "done")
	}
	os.WriteFile(out, []byte(strings.Join(lines, "\n")+"\n"), 0644)
}

// resampleFrames: frames every 1000/fps ms over the clip's span, each a blend
// of the two distinct captured pictures around it; the recorded detection
// frame becomes the first resampled frame at or after it.
func resampleFrames(fr []clipFrame, ti, fps int) ([]clipFrame, int) {
	var uniq []clipFrame
	for i, f := range fr {
		if i == 0 || string(f.pix) != string(fr[i-1].pix) {
			uniq = append(uniq, f)
		}
	}
	step := 1000.0 / float64(fps)
	t0, t1, tt := float64(uniq[0].t), float64(uniq[len(uniq)-1].t), float64(fr[ti].t)
	// from 700 ms before the recorded detection: blending frames while the
	// camera turns fast makes see-through double pictures, which no game
	// shows and which can set off a detection long before the spawn
	t0 = max(t0, tt-700)
	var out []clipFrame
	nti, j := -1, 0
	for x := t0; x <= t1; x += step {
		for j+1 < len(uniq)-1 && float64(uniq[j+1].t) <= x {
			j++
		}
		a, b := uniq[j], uniq[min(j+1, len(uniq)-1)]
		f := 0.0
		if b.t > a.t {
			f = (x - float64(a.t)) / float64(b.t-a.t)
		}
		f = min(max(f, 0), 1)
		pix := make([]byte, len(a.pix))
		for i := range pix {
			pix[i] = uint8(float64(a.pix[i])*(1-f) + float64(b.pix[i])*f + 0.5)
		}
		if nti < 0 && x >= tt {
			nti = len(out)
		}
		out = append(out, clipFrame{t: int64(x + 0.5), pix: pix})
	}
	if nti < 0 {
		nti = len(out) - 1
	}
	return out, nti
}

// scaleFrames shrinks every frame k times (area average), as the game would
// draw the same view at a k times smaller resolution.
func scaleFrames(w, h int, fr []clipFrame, k float64) (int, int, []clipFrame) {
	nw, nh := int(float64(w)*k+0.5), int(float64(h)*k+0.5)
	out := make([]clipFrame, len(fr))
	for i, f := range fr {
		if i > 0 && string(f.pix) == string(fr[i-1].pix) {
			out[i] = clipFrame{t: f.t, pix: out[i-1].pix}
			continue
		}
		pix := make([]byte, nw*nh)
		for y := 0; y < nh; y++ {
			sy0, sy1 := float64(y)/k, float64(y+1)/k
			for x := 0; x < nw; x++ {
				sx0, sx1 := float64(x)/k, float64(x+1)/k
				var sum, wt float64
				for yy := int(sy0); yy < h && float64(yy) < sy1; yy++ {
					fy := min(sy1, float64(yy+1)) - max(sy0, float64(yy))
					for xx := int(sx0); xx < w && float64(xx) < sx1; xx++ {
						fx := min(sx1, float64(xx+1)) - max(sx0, float64(xx))
						sum += fx * fy * float64(f.pix[yy*w+xx])
						wt += fx * fy
					}
				}
				pix[y*nw+x] = uint8(sum/wt + 0.5)
			}
		}
		out[i] = clipFrame{t: f.t, pix: pix}
	}
	return nw, nh, out
}
