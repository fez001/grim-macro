package main

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestParForCoversEveryIndexOnce(t *testing.T) {
	for _, workers := range []int{1, 2, 4} {
		p := newParPool(workers)
		for _, n := range []int{0, 1, 7, 1000, 65537} {
			seen := make([]int32, n)
			p.forEach(n, 16, func(lo, hi int) {
				for i := lo; i < hi; i++ {
					atomic.AddInt32(&seen[i], 1)
				}
			})
			for i, v := range seen {
				if v != 1 {
					t.Fatalf("workers %d n %d: index %d seen %d times", workers, n, i, v)
				}
			}
		}
		p.close()
	}
}

func TestParMinMaxSameAsSerial(t *testing.T) {
	n := 300001
	a, b := make([]uint8, n), make([]uint8, n)
	for i := range a {
		a[i], b[i] = uint8(i*7), uint8(i*13+5)
	}
	o1, o2 := make([]uint8, n), make([]uint8, n)
	minBytes(o1, a, b)
	parMinBytes(o2, a, b)
	if string(o1) != string(o2) {
		t.Fatal("min differs")
	}
	maxBytes(o1, a, b)
	parMaxBytes(o2, a, b)
	if string(o1) != string(o2) {
		t.Fatal("max differs")
	}
}

func TestParWinChainSameAsSerial(t *testing.T) {
	for _, sz := range [][2]int{{614, 355}, {37, 5}, {100, 300}} {
		w, h := sz[0], sz[1]
		src := make([]uint8, w*h)
		for i := range src {
			src[i] = uint8((i*2654435761)>>13) ^ uint8(i/w)
		}
		for _, steps := range [][]winStep{{{2, true}, {2, false}}, {{3, false}}, {{6, true}}} {
			var ws winScratch
			want := make([]uint8, w*h)
			tmp := make([]uint8, w*h)
			cur := append([]uint8(nil), src...)
			for _, s := range steps {
				ws.passH(cur, tmp, w, h, s.r, s.dilate)
				ws.passV(tmp, want, w, h, s.r, s.dilate)
				copy(cur, want)
			}
			got := make([]uint8, w*h)
			newParPool(3).winChain(src, got, w, h, steps)
			if string(got) != string(want) {
				t.Fatalf("%dx%d %v: differs", w, h, steps)
			}
		}
	}
}

func TestOrBytes(t *testing.T) {
	for n := 0; n < 40; n++ {
		p := make([]uint8, n)
		for i := range p {
			p[i] = uint8(1 << (i % 8))
			if i%5 == 0 {
				p[i] = 0
			}
		}
		var want uint8
		for _, v := range p {
			want |= v
		}
		if got := orBytes(p); got != want {
			t.Fatalf("n %d: %x want %x", n, got, want)
		}
	}
}

func TestParForManyWorkersSmallN(t *testing.T) {
	for _, w := range []int{16, 64} {
		p := newParPool(w)
		for _, n := range []int{1, 5, 17, 1000, 1037} {
			for _, mc := range []int{1, 16} {
				hits := make([]int32, n)
				var mu sync.Mutex
				p.forEach(n, mc, func(lo, hi int) {
					if lo < 0 || hi > n || lo > hi {
						t.Errorf("w %d n %d mc %d: piece [%d,%d)", w, n, mc, lo, hi)
						return
					}
					mu.Lock()
					for i := lo; i < hi; i++ {
						hits[i]++
					}
					mu.Unlock()
				})
				for i, h := range hits {
					if h != 1 {
						t.Fatalf("w %d n %d mc %d: index %d covered %d times", w, n, mc, i, h)
					}
				}
			}
		}
		p.close()
	}
}
