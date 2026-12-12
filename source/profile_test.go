package main

import (
	"math/rand"
	"testing"
)

func BenchmarkLoadBGRA(b *testing.B) {
	cfg := legacyConfig()
	_, _, rw, rh := cfg.ROIPixels(2560, 1440)
	d := NewDetector(cfg.Settings, rw, rh)
	px := make([]byte, rw*rh*4)
	rand.New(rand.NewSource(1)).Read(px)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d.LoadBGRA(px, rw*4)
	}
}

func BenchmarkClosing(b *testing.B) {
	cfg := legacyConfig()
	_, _, rw, rh := cfg.ROIPixels(2560, 1440)
	d := NewDetector(cfg.Settings, rw, rh)
	px := make([]byte, rw*rh*4)
	rand.New(rand.NewSource(1)).Read(px)
	d.LoadBGRA(px, rw*4)
	w, h := d.w, d.h
	r := d.s.SpeckSize / 2
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		testWS.passH(d.lum, d.tmp, w, h, r, true)
		testWS.passV(d.tmp, d.clo, w, h, r, true)
		testWS.passH(d.clo, d.tmp, w, h, r, false)
		testWS.passV(d.tmp, d.clo, w, h, r, false)
	}
}

func BenchmarkCandidates(b *testing.B) {
	cfg := legacyConfig()
	_, _, rw, rh := cfg.ROIPixels(2560, 1440)
	d := NewDetector(cfg.Settings, rw, rh)
	px := make([]byte, rw*rh*4)
	rand.New(rand.NewSource(1)).Read(px)
	d.LoadBGRA(px, rw*4)
	w, h := d.w, d.h
	r := d.s.SpeckSize / 2
	testWS.passH(d.lum, d.tmp, w, h, r, true)
	testWS.passV(d.tmp, d.clo, w, h, r, true)
	testWS.passH(d.clo, d.tmp, w, h, r, false)
	testWS.passV(d.tmp, d.clo, w, h, r, false)
	bh, br := d.s.SpeckContrast, d.s.BrightMin
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		lum, clo, cand := d.lum, d.clo[:len(d.lum)], d.cand[:len(d.lum)]
		for j, l := range lum {
			c := int32(clo[j])
			neg := (c - int32(br)) | (c - int32(l) - int32(bh))
			cand[j] = uint8(^neg>>31) & 1
		}
	}
}

func BenchmarkCellCount(b *testing.B) {
	cfg := legacyConfig()
	_, _, rw, rh := cfg.ROIPixels(2560, 1440)
	d := NewDetector(cfg.Settings, rw, rh)
	px := make([]byte, rw*rh*4)
	rand.New(rand.NewSource(1)).Read(px)
	d.LoadBGRA(px, rw*4)
	d.Process(0)
	w, h := d.w, d.h
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for j := range d.cellHit {
			d.cellHit[j] = 0
		}
		n := 0
		for y := 0; y < h; y++ {
			row := y * w
			crow := d.cellHit[(y/cellSize)*d.cellsW:]
			cr := d.cand[row : row+w]
			bs := d.base[row : row+w][:len(cr)]
			fr := d.Flag[row : row+w][:len(cr)]
			for x, c := range cr {
				f := c &^ bs[x]
				fr[x] = f
				n += int(f)
				crow[x/cellSize] |= f
			}
		}
		_ = n
	}
}

func BenchmarkMean(b *testing.B) {
	cfg := legacyConfig()
	_, _, rw, rh := cfg.ROIPixels(2560, 1440)
	d := NewDetector(cfg.Settings, rw, rh)
	px := make([]byte, rw*rh*4)
	rand.New(rand.NewSource(1)).Read(px)
	d.LoadBGRA(px, rw*4)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sum := 0
		for _, v := range d.lum {
			sum += int(v)
		}
		_ = sum / len(d.lum)
	}
}

func BenchmarkPassH(b *testing.B) {
	cfg := legacyConfig()
	_, _, rw, rh := cfg.ROIPixels(2560, 1440)
	d := NewDetector(cfg.Settings, rw, rh)
	px := make([]byte, rw*rh*4)
	rand.New(rand.NewSource(1)).Read(px)
	d.LoadBGRA(px, rw*4)
	w, h := d.w, d.h
	r := d.s.SpeckSize / 2
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		testWS.passH(d.lum, d.tmp, w, h, r, true)
	}
}

func BenchmarkPassV(b *testing.B) {
	cfg := legacyConfig()
	_, _, rw, rh := cfg.ROIPixels(2560, 1440)
	d := NewDetector(cfg.Settings, rw, rh)
	px := make([]byte, rw*rh*4)
	rand.New(rand.NewSource(1)).Read(px)
	d.LoadBGRA(px, rw*4)
	w, h := d.w, d.h
	r := d.s.SpeckSize / 2
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		testWS.passV(d.lum, d.tmp, w, h, r, true)
	}
}

func BenchmarkMotion(b *testing.B) {
	cfg := legacyConfig()
	_, _, rw, rh := cfg.ROIPixels(2560, 1440)
	w, h := rw/2, rh/2
	img := make([]uint8, w*h)
	prev := make([]uint8, w*h)
	rand.New(rand.NewSource(3)).Read(img)
	m := newMotionState(w, h, maxShift)
	m.measure(img, w, h)
	base := make([]uint8, w*h)
	tmp := make([]uint8, w*h)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		dx, dy, _ := m.measure(img, w, h)
		residual(img, prev, w, h, dx+3, dy+2)
		shiftMap(base, tmp, w, h, 3, 2, 1)
	}
}
