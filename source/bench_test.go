package main

import (
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkFrame(b *testing.B) {
	cfg := legacyConfig()
	_, _, rw, rh := cfg.ROIPixels(2560, 1440)
	d := NewDetector(cfg.Settings, rw, rh)
	px := make([]byte, rw*rh*4)
	rand.New(rand.NewSource(1)).Read(px)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d.LoadBGRA(px, rw*4)
		d.Process(int64(i))
	}
}

// brute-force reference for the window filters
func TestPassesMatchBruteForce(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	for _, r := range []int{1, 2, 3, 4, 5, 7} {
		w, h := 37, 23
		src := make([]uint8, w*h)
		rng.Read(src)
		for _, dil := range []bool{true, false} {
			got := make([]uint8, w*h)
			testWS.passH(src, got, w, h, r, dil)
			got2 := make([]uint8, w*h)
			testWS.passV(src, got2, w, h, r, dil)
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					bh, bv := src[y*w+x], src[y*w+x]
					for k := -r; k <= r; k++ {
						xx, yy := min(max(x+k, 0), w-1), min(max(y+k, 0), h-1)
						a, c := src[y*w+xx], src[yy*w+x]
						if dil {
							bh, bv = max(bh, a), max(bv, c)
						} else {
							bh, bv = min(bh, a), min(bv, c)
						}
					}
					if got[y*w+x] != bh || got2[y*w+x] != bv {
						t.Fatalf("mismatch r=%d dil=%v at %d,%d", r, dil, x, y)
					}
				}
			}
		}
	}
}

// Real scene at the user's watch-area size, camera panning, spawn appearing.
func BenchmarkFrameReal(b *testing.B) {
	d0, g0 := os.Getenv("SPAWN_IMG_DIR"), os.Getenv("SPAWN_GEN_DIR")
	if d0 == "" || g0 == "" {
		b.Skip("set SPAWN_IMG_DIR and SPAWN_GEN_DIR")
	}
	t := &testing.T{}
	after, W, _ := loadBGRA(t, filepath.Join(d0, "941c169c-image.png"))
	before, _, _ := loadBGRA(t, filepath.Join(g0, "941c169c-before.png"))
	rw, rh := userROIW, userROIH
	var frames [][]byte
	for i := 0; i < 32; i++ {
		src := before
		if i >= 24 {
			src = after
		}
		c, _, _ := crop(src, W, 900+i*3, 60+i/3, rw, rh)
		frames = append(frames, c)
	}
	d := NewDetector(legacyConfig().Settings, rw, rh)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d.LoadBGRA(frames[i%32], rw*4)
		d.Process(int64(i) * 16)
	}
}

var testWS winScratch // (passH / passV in tests)
