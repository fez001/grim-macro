package main

import (
	"math/rand"
	"testing"
)

// The 8-at-a-time max/min must match the byte loop exactly.
func TestSWAR(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for n := 0; n < 70; n++ {
		a, b := make([]uint8, n), make([]uint8, n)
		for rep := 0; rep < 200; rep++ {
			for i := range a {
				a[i], b[i] = uint8(rng.Intn(256)), uint8(rng.Intn(256))
				if rng.Intn(4) == 0 {
					b[i] = a[i]
				}
			}
			mx, mn := make([]uint8, n), make([]uint8, n)
			maxBytes(mx, a, b)
			minBytes(mn, a, b)
			for i := range a {
				if mx[i] != bmax(a[i], b[i]) || mn[i] != bmin(a[i], b[i]) {
					t.Fatalf("n=%d i=%d a=%d b=%d: max %d min %d", n, i, a[i], b[i], mx[i], mn[i])
				}
			}
		}
	}
	// every pair of byte values
	a, b := make([]uint8, 65536), make([]uint8, 65536)
	for i := range a {
		a[i], b[i] = uint8(i), uint8(i>>8)
	}
	mx, mn := make([]uint8, 65536), make([]uint8, 65536)
	maxBytes(mx, a, b)
	minBytes(mn, a, b)
	for i := range a {
		if mx[i] != bmax(a[i], b[i]) || mn[i] != bmin(a[i], b[i]) {
			t.Fatalf("a=%d b=%d", a[i], b[i])
		}
	}
}

// The 8-at-a-time map steps (buildBase) must match the byte loops they
// replaced, for every mix of 0, 1 and unknown.
func TestMapSteps(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	for n := 0; n < 70; n++ {
		for rep := 0; rep < 300; rep++ {
			// how common unknown is: never, rare (the usual case), or common
			unk := []int{0, 40, 3}[rep%3]
			val := func() uint8 {
				if unk > 0 && rng.Intn(unk) == 0 {
					return mapUnknown
				}
				return uint8(rng.Intn(2))
			}
			base, v := make([]uint8, n), make([]uint8, n)
			for i := range base {
				base[i], v[i] = val(), val()
			}
			// the loops as they were
			wantHas := false
			for _, b := range base {
				if b == mapUnknown {
					wantHas = true
					break
				}
			}
			merge, fill, ones := append([]uint8(nil), base...), append([]uint8(nil), base...), append([]uint8(nil), base...)
			for j, x := range v {
				switch b := merge[j]; {
				case b == mapUnknown:
					merge[j] = x
				case x != mapUnknown:
					merge[j] = b | x
				}
			}
			for j, b := range fill {
				if b == mapUnknown {
					fill[j] = v[j]
				}
			}
			for j, b := range ones {
				if b == mapUnknown {
					ones[j] = 1
				}
			}
			if got := mapHasUnknown(base); got != wantHas {
				t.Fatalf("n=%d %v: mapHasUnknown %v", n, base, got)
			}
			g := append([]uint8(nil), base...)
			mapMerge(g, v)
			if string(g) != string(merge) {
				t.Fatalf("n=%d mapMerge(%v, %v) = %v, want %v", n, base, v, g, merge)
			}
			g = append(g[:0], base...)
			mapFill(g, v)
			if string(g) != string(fill) {
				t.Fatalf("n=%d mapFill(%v, %v) = %v, want %v", n, base, v, g, fill)
			}
			g = append(g[:0], base...)
			mapUnknownToOne(g)
			if string(g) != string(ones) {
				t.Fatalf("n=%d mapUnknownToOne(%v) = %v, want %v", n, base, g, ones)
			}
		}
	}
}
