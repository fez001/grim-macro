package main

// Replay test: runs the detector over a recorded clip converted to raw grey
// frames, e.g.
//   ffmpeg -i clip.mov -vf format=gray -f rawvideo clip.raw
//   SPAWN_RAW=clip.raw SPAWN_W=2560 SPAWN_H=1440 go test -run Replay -v
// Not needed to use the detector; it's how the settings were tuned.

import (
	"os"
	"strconv"
	"testing"
	"time"
)

func envInt(k string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(k)); err == nil {
		return v
	}
	return def
}

func TestReplay(t *testing.T) {
	path := os.Getenv("SPAWN_RAW")
	if path == "" {
		t.Skip("set SPAWN_RAW to a raw grey clip")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	W, H := envInt("SPAWN_W", 2560), envInt("SPAWN_H", 1440)
	if len(data)%(W*H) != 0 {
		t.Fatalf("file size %d is not a whole number of %dx%d frames - wrong SPAWN_W/SPAWN_H?", len(data), W, H)
	}
	cfg := legacyConfig()
	x0, y0, rw, rh := cfg.ROIPixels(W, H)
	frames := len(data) / (W * H)
	d := NewDetector(cfg.Settings, rw, rh)
	roi := make([]byte, rw*rh)
	var total time.Duration
	first := -1
	for f := 0; f < frames; f++ {
		fr := data[f*W*H : (f+1)*W*H]
		for y := 0; y < rh; y++ {
			src := fr[(y0+y)*W+x0 : (y0+y)*W+x0+rw]
			for x, v := range src {
				// video "limited range" grey (16-235) -> full range like the screen
				fv := (int(v) - 16) * 255 / 219
				if fv < 0 {
					fv = 0
				} else if fv > 255 {
					fv = 255
				}
				roi[y*rw+x] = uint8(fv)
			}
		}
		start := time.Now()
		d.LoadGray(roi, rw)
		r := d.Process(int64(f) * 1000 / 60)
		total += time.Since(start)
		mark := ""
		if r.Triggered {
			mark = "  <-- TRIGGER"
			if first < 0 {
				first = f
			}
		}
		t.Logf("frame %2d %4dms  specks=%4d cells=%3d rise=%5d total=%5d motion=%4d%s", f, f*1000/60, r.Pixels, r.Cells, r.Rise, r.TotalRise, r.Motion, mark)
	}
	t.Logf("first trigger frame: %d   avg processing: %v/frame", first, total/time.Duration(frames))
}
