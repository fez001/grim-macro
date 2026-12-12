package main

// Runs the real detector on the user's screenshots.
//   SPAWN_IMG_DIR=<dir with the png files> go test -run Images -v

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

const (
	imgRef   = "4881bce4-image.png" // full 2560x1440, no spawn
	imgFar   = "c60f86a4-image.png" // crop, distant spawn
	imgClose = "0ae148bf-image.png" // crop, close spawn
)

func loadBGRA(t *testing.T, path string) (px []byte, w, h int) {
	f, err := os.Open(path)
	if err != nil {
		t.Skip(err)
	}
	defer f.Close()
	im, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	b := im.Bounds()
	w, h = b.Dx(), b.Dy()
	px = make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, bb, _ := im.At(b.Min.X+x, b.Min.Y+y).RGBA()
			i := (y*w + x) * 4
			px[i], px[i+1], px[i+2], px[i+3] = byte(bb>>8), byte(g>>8), byte(r>>8), 255
		}
	}
	return
}

// crop returns a BGRA sub-image (w, h made even).
func crop(px []byte, pw, x0, y0, w, h int) ([]byte, int, int) {
	w &^= 1
	h &^= 1
	out := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		copy(out[y*w*4:(y+1)*w*4], px[((y0+y)*pw+x0)*4:((y0+y)*pw+x0+w)*4])
	}
	return out, w, h
}

var _ = image.Rect

func dir(t *testing.T) string {
	d := os.Getenv("SPAWN_IMG_DIR")
	if d == "" {
		t.Skip("set SPAWN_IMG_DIR")
	}
	return d
}

// Spawn crops: "before" frame = the crop with its specks painted over by the
// closing filter; then the real crop for two frames. Must trigger.
func TestImagesSpawnTriggers(t *testing.T) {
	d0 := dir(t)
	for _, name := range []string{imgFar, imgClose} {
		px, w, h := loadBGRA(t, filepath.Join(d0, name))
		px, w, h = crop(px, w, 0, 0, w, h)
		s := legacyConfig().Settings
		d := NewDetector(s, w, h)

		// Build a speck-free half-res "before" image from the closing.
		d.LoadBGRA(px, w*4)
		d.Process(0)
		before := append([]uint8(nil), d.clo...)

		d = NewDetector(s, w, h)
		var r Result
		ms := int64(0)
		for i := 0; i < 12; i++ { // quiet frames, baseline settles
			copy(d.lum, before)
			r = d.Process(ms)
			ms += 16
		}
		t.Logf("%s quiet:   shards=%d total=%d", name, r.Pixels, r.TotalRise)
		trig := -1
		for i := 1; i <= 3; i++ {
			d.LoadBGRA(px, w*4)
			r = d.Process(ms)
			ms += 16
			t.Logf("%s spawn f%d: shards=%d cells=%d rise=%d total=%d streak=%d trig=%v supp=%q",
				name, i, r.Pixels, r.Cells, r.Rise, r.TotalRise, r.Streak, r.Triggered, r.Suppressed)
			if r.Triggered && trig < 0 {
				trig = i
			}
		}
		if trig != 2 {
			t.Errorf("%s: expected trigger on spawn frame 2, got %d", name, trig)
		}
	}
}

// Reference (no spawn) at the configured watch area: still frames, small
// sway, and big camera flicks. Must never trigger.
func TestImagesReferenceNoTrigger(t *testing.T) {
	d0 := dir(t)
	px, W, H := loadBGRA(t, filepath.Join(d0, imgRef))
	cfg := legacyConfig()
	x0, y0, rw, rh := cfg.ROIPixels(W, H)
	d := NewDetector(cfg.Settings, rw, rh)
	ms := int64(0)
	step := func(dx, dy int) Result {
		c, _, _ := crop(px, W, x0+dx, y0+dy, rw, rh)
		d.LoadBGRA(c, rw*4)
		r := d.Process(ms)
		ms += 16
		return r
	}
	var r Result
	for i := 0; i < 20; i++ {
		r = step(0, 0)
	}
	// raw speck count of the scene, ignoring the baseline
	tot := 0
	for _, v := range d.cand {
		tot += int(v)
	}
	t.Logf("still: shards=%d (all candidates in scene=%d)", r.Pixels, tot)

	// slow sway: 1 px per frame back and forth
	maxPx, maxMot := 0, 0
	for i := 0; i < 60; i++ {
		dx := []int{0, 1, 2, 3, 2, 1}[i%6]
		r = step(dx, dx/2)
		maxPx = max(maxPx, r.Pixels)
		maxMot = max(maxMot, r.Motion)
		if r.Triggered {
			t.Errorf("sway triggered at %d: %+v", i, r)
		}
	}
	t.Logf("sway: max shards=%d max motion=%d", maxPx, maxMot)

	// steady pans: every speed 1-20 px/frame, both directions, several
	// start offsets (changes how texture lines up with the 2x2 grid), 1 s each
	pans, bad := 0, 0
	worstMot := 0
	for sp := 1; sp <= 20; sp++ {
		for _, dir := range []int{1, -1} {
			for off := 0; off < 4; off++ {
				for i := 0; i < 15; i++ {
					step(0, 0)
				}
				for i := 0; i < 60; i++ {
					dx := dir * (off + i*sp)
					if dx > 300 || dx < -300 {
						break
					}
					r = step(dx, (off+i*sp)/7)
					worstMot = max(worstMot, r.Motion)
					if r.Triggered {
						bad++
						t.Errorf("pan %d px/frame dir %d off %d triggered at frame %d: %+v", sp, dir, off, i, r)
						break
					}
				}
				pans++
			}
		}
	}
	t.Logf("pans: %d runs, %d false alarms, max motion %d", pans, bad, worstMot)

	// flicks: jump far and stay, in several directions
	for _, f := range [][2]int{{40, 0}, {-60, 20}, {0, -50}, {120, 60}, {-150, -40}} {
		for i := 0; i < 20; i++ {
			r = step(0, 0)
		}
		maxPx, maxRise, maxTot := 0, 0, 0
		for i := 0; i < 50; i++ { // 800 ms parked at the new view
			r = step(f[0], f[1])
			maxPx, maxRise, maxTot = max(maxPx, r.Pixels), max(maxRise, r.Rise), max(maxTot, r.TotalRise)
			if i < 3 {
				t.Logf("  flick %v f%d: shards=%d rise=%d total=%d motion=%d", f, i, r.Pixels, r.Rise, r.TotalRise, r.Motion)
			}
			if r.Triggered {
				t.Errorf("flick %v triggered at frame %d: %+v", f, i, r)
			}
		}
		t.Logf("flick %v: max shards=%d rise=%d total=%d, after 800ms shards=%d",
			f, maxPx, maxRise, maxTot, r.Pixels)
	}
}
