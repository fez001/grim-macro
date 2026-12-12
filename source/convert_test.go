package main

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

// floatToHalf rounds a float32 to the nearest float16 (normal range only,
// enough for screen values 0..1).
func floatToHalf(f float32) uint16 {
	b := math.Float32bits(f)
	sign := uint16(b>>16) & 0x8000
	exp := int(b>>23&0xff) - 127 + 15
	mant := b & 0x7fffff
	if exp <= 0 {
		return sign // flush tiny values to zero
	}
	if exp >= 31 {
		return sign | 0x7c00
	}
	h := uint32(exp)<<10 | mant>>13
	if mant&0x1000 != 0 { // round half up
		h++
	}
	return sign | uint16(h)
}

func srgbToLinear(v uint8) float32 {
	c := float64(v) / 255
	if c <= 0.04045 {
		return float32(c / 12.92)
	}
	return float32(math.Pow((c+0.055)/1.055, 2.4))
}

// toScRGB turns BGRA8 into the R16G16B16A16_FLOAT bytes Windows would hand us.
func toScRGB(bgra []byte) []byte {
	n := len(bgra) / 4
	out := make([]byte, n*8)
	put := func(o int, v uint16) { out[o], out[o+1] = byte(v), byte(v>>8) }
	for i := 0; i < n; i++ {
		b, g, r := bgra[i*4], bgra[i*4+1], bgra[i*4+2]
		put(i*8, floatToHalf(srgbToLinear(r)))
		put(i*8+2, floatToHalf(srgbToLinear(g)))
		put(i*8+4, floatToHalf(srgbToLinear(b)))
		put(i*8+6, floatToHalf(1))
	}
	return out
}

func TestHalfRoundTripAllLevels(t *testing.T) {
	worst := 0
	for v := 0; v < 256; v++ {
		got := int(halfLUT[floatToHalf(srgbToLinear(uint8(v)))])
		if d := got - v; d > worst || -d > worst {
			worst = max(d, -d)
		}
	}
	t.Logf("worst 8-bit error after linear float16 round trip: %d", worst)
	if worst > 1 {
		t.Fatalf("round trip error %d > 1", worst)
	}
}

// The real screenshots, as Windows would deliver them in format 10, must come
// back (almost) identical and the spawns must still trigger.
func TestImagesFloat16Format(t *testing.T) {
	d0 := dir(t)
	for _, name := range []string{imgRef, imgFar, imgClose} {
		px, w, h := loadBGRA(t, filepath.Join(d0, name))
		back := make([]byte, len(px))
		convertToBGRA8(fmtR16G16B16A16Float, toScRGB(px), back, w*h)
		worst, sum := 0, 0
		for i := range px {
			if i%4 == 3 {
				continue
			}
			d := int(back[i]) - int(px[i])
			d = max(d, -d)
			worst = max(worst, d)
			sum += d
		}
		t.Logf("%s: worst channel error %d, mean %.3f", name, worst, float64(sum)/float64(w*h*3))
		if worst > 1 {
			t.Errorf("%s: conversion error %d", name, worst)
		}
	}
	// The spawn test, fed from the converted pixels.
	for _, name := range []string{imgFar, imgClose} {
		px, w, h := loadBGRA(t, filepath.Join(d0, name))
		px, w, h = crop(px, w, 0, 0, w, h)
		conv := make([]byte, len(px))
		convertToBGRA8(fmtR16G16B16A16Float, toScRGB(px), conv, w*h)
		s := legacyConfig().Settings
		d := NewDetector(s, w, h)
		d.LoadBGRA(conv, w*4)
		d.Process(0)
		before := append([]uint8(nil), d.clo...)
		d = NewDetector(s, w, h)
		ms := int64(0)
		for i := 0; i < 12; i++ {
			copy(d.lum, before)
			d.Process(ms)
			ms += 16
		}
		trig := false
		var r Result
		for i := 0; i < 2; i++ {
			d.LoadBGRA(conv, w*4)
			r = d.Process(ms)
			ms += 16
			trig = trig || r.Triggered
		}
		t.Logf("%s via float16: shards=%d cells=%d triggered=%v", name, r.Pixels, r.Cells, trig)
		if !trig {
			t.Errorf("%s: spawn did not trigger through float16 path", name)
		}
	}
}

func BenchmarkConvertFloat16(b *testing.B) {
	const w, h = 640, 400 // a typical watch area
	raw := make([]byte, w*h*8)
	for i := range raw {
		raw[i] = byte(i * 7)
	}
	dst := make([]byte, w*h*4)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		convertToBGRA8(fmtR16G16B16A16Float, raw, dst, w*h)
	}
}

func BenchmarkConvertFloat16Real(b *testing.B) {
	d0 := os.Getenv("SPAWN_IMG_DIR")
	if d0 == "" {
		b.Skip("set SPAWN_IMG_DIR")
	}
	t := &testing.T{}
	px, W, H := loadBGRA(t, filepath.Join(d0, imgRef))
	x0, y0, rw, rh := legacyConfig().ROIPixels(W, H)
	c, rw, rh := crop(px, W, x0, y0, rw, rh)
	raw := toScRGB(c)
	dst := make([]byte, rw*rh*4)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		convertToBGRA8(fmtR16G16B16A16Float, raw, dst, rw*rh)
	}
}

func TestClassifyFormat(t *testing.T) {
	cases := []struct {
		f, st, conv uint32
		bpp         int
	}{
		{87, 87, 87, 4}, {90, 87, 87, 4}, {91, 91, 87, 4},
		{10, 10, 10, 8}, {9, 10, 10, 8},
		{24, 24, 24, 4}, {23, 24, 24, 4},
		{28, 28, 28, 4}, {29, 29, 28, 4}, {27, 28, 28, 4},
	}
	for _, c := range cases {
		st, conv, bpp, ok := classifyFormat(c.f)
		if !ok || st != c.st || conv != c.conv || bpp != c.bpp {
			t.Errorf("format %d: got %d %d %d %v", c.f, st, conv, bpp, ok)
		}
	}
	if _, _, _, ok := classifyFormat(2); ok {
		t.Error("format 2 should be unsupported")
	}
	// R8G8B8A8 -> BGRA swap
	dst := make([]byte, 4)
	convertToBGRA8(fmtR8G8B8A8Unorm, []byte{10, 20, 30, 40}, dst, 1)
	if dst[0] != 30 || dst[1] != 20 || dst[2] != 10 || dst[3] != 255 {
		t.Errorf("RGBA swap wrong: %v", dst)
	}
}
