package main

import (
	"path/filepath"
	"testing"
)

// shardMask runs the detector on a spawn crop and returns, at full res, the
// crop's own pixels wherever a shard was found (alpha 0 elsewhere).
func shardMask(t *testing.T, path string) (px []byte, w, h int, n int) {
	px, w, h = loadBGRA(t, path)
	px, w, h = crop(px, w, 0, 0, w, h)
	d := NewDetector(legacyConfig().Settings, w, h)
	d.LoadBGRA(px, w*4) // first frame: no baseline yet, so use cand directly
	d.Process(0)
	hw := w / 2
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := (y*w + x) * 4
			if d.cand[(y/2)*hw+x/2] == 0 {
				px[i+3] = 0
			} else {
				n++
			}
		}
	}
	return
}

// A spawn appearing in the world while the camera pans across it.
func TestImagesSpawnDuringPan(t *testing.T) {
	d0 := dir(t)
	ref, W, H := loadBGRA(t, filepath.Join(d0, imgRef))
	cfg := legacyConfig()
	x0, y0, rw, rh := cfg.ROIPixels(W, H)
	for _, name := range []string{imgFar, imgClose} {
		sh, sw, shh, npx := shardMask(t, filepath.Join(d0, name))
		// world copy with the shards painted in, centred in the watch area,
		// clipped to 70% of it (the close crop is bigger than the area)
		world := append([]byte(nil), ref...)
		cw, ch := min(sw, rw*7/10), min(shh, rh*7/10)
		ox, oy := x0+(rw-cw)/2, y0+(rh-ch)/2
		for y := 0; y < ch; y++ {
			for x := 0; x < cw; x++ {
				s := (y*sw + x) * 4
				if sh[s+3] != 0 {
					copy(world[((oy+y)*W+ox+x)*4:], sh[s:s+3])
				}
			}
		}
		for _, sp := range []int{0, 2, 5, 9, 14, 20} {
			for _, dir := range []int{1, -1} {
				d := NewDetector(cfg.Settings, rw, rh)
				ms := int64(0)
				pos := -dir * sp * 12 // start offset so we pass through the middle
				step := func(img []byte) Result {
					c, _, _ := crop(img, W, x0+pos, y0+pos/4, rw, rh)
					d.LoadBGRA(c, rw*4)
					r := d.Process(ms)
					ms += 16
					pos += dir * sp
					return r
				}
				for i := 0; i < 12; i++ { // panning, nothing there yet
					if r := step(ref); r.Triggered {
						t.Errorf("%s pan %d: false alarm before spawn", name, sp)
					}
				}
				trig, maxPx := -1, 0
				for i := 0; i < 4; i++ { // shards appear, pan continues
					r := step(world)
					maxPx = max(maxPx, r.Pixels)
					if r.Triggered && trig < 0 {
						trig = i
					}
				}
				if trig != 1 {
					t.Errorf("%s pan %d px/frame dir %d: trigger at spawn frame %d (want 1), max shards %d",
						name, sp, dir, trig, maxPx)
				}
				if dir == 1 {
					t.Logf("%s (%d shard px) pan %2d px/frame: triggered on spawn frame %d, shards up to %d",
						name, npx, sp, trig, maxPx)
				}
			}
		}
	}
}
