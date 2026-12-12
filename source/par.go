package main

// Splitting a frame's pixel work across CPU cores. Every use splits the
// work into pieces whose writes don't overlap, and anything summed is
// combined afterwards in a fixed order, so the result is exactly the same
// as doing it on one core (golden_test.go checks every frame of every clip).

import (
	"os"
	"runtime"
	"strconv"
	"sync"
)

type parJob struct {
	fn     func(lo, hi int)
	lo, hi int
	wg     *sync.WaitGroup
}

type parPool struct {
	workers int // including the calling goroutine
	jobs    chan parJob
}

// parThreadInit runs once on each worker's own thread (Windows: priority).
var parThreadInit func()

func newParPool(workers int) *parPool {
	p := &parPool{workers: max(workers, 1)}
	if p.workers > 1 {
		p.jobs = make(chan parJob, p.workers*2)
		for i := 0; i < p.workers-1; i++ {
			go func() {
				// runtime.LockOSThread()
				if parThreadInit != nil {
					parThreadInit()
				}
				for j := range p.jobs {
					j.fn(j.lo, j.hi)
					j.wg.Done()
				}
			}()
		}
	}
	return p
}

func (p *parPool) close() {
	if p.jobs != nil {
		close(p.jobs)
	}
}

// forEach runs fn over [0,n) in up to p.workers pieces of at least minChunk,
// the last piece on the calling goroutine, and returns when all are done.
func (p *parPool) forEach(n, minChunk int, fn func(lo, hi int)) {
	parts := min(p.workers, n/max(minChunk, 1))
	if parts <= 1 {
		if n > 0 {
			fn(0, n)
		}
		return
	}
	var wg sync.WaitGroup
	step := (n + parts - 1) / parts
	parts = (n + step - 1) / step // (rounding up can leave fewer pieces)
	wg.Add(parts - 1)
	lo := 0
	for i := 0; i < parts-1; i++ {
		p.jobs <- parJob{fn, lo, lo + step, &wg}
		lo += step
	}
	fn(lo, n)
	wg.Wait()
}

// parWorkers: cores used for one frame (the game needs the rest).
func parWorkers() int {
	if v, err := strconv.Atoi(os.Getenv("SPAWN_PAR")); err == nil && v > 0 {
		return v // (tests and measuring)
	}
	return min(max(runtime.NumCPU()-1, 1), 4)
}

var (
	gParOnce sync.Once
	gPar     *parPool
)

// par is the shared pool (one detection loop at a time uses it; replays on
// other threads go through it too, which is safe: jobs carry their own wait).
func par() *parPool {
	gParOnce.Do(func() { gPar = newParPool(parWorkers()) })
	return gPar
}

// parMinChunk: below this many bytes a piece isn't worth another core.
const parMinChunk = 16384

func parMinBytes(o, a, b []uint8) {
	n := len(a)
	b, o = b[:n], o[:n]
	par().forEach(n, parMinChunk, func(lo, hi int) {
		lo, hi = lo&^7, hiAligned(hi, n)
		minBytes(o[lo:hi], a[lo:hi], b[lo:hi])
	})
}

func parMaxBytes(o, a, b []uint8) {
	n := len(a)
	b, o = b[:n], o[:n]
	par().forEach(n, parMinChunk, func(lo, hi int) {
		lo, hi = lo&^7, hiAligned(hi, n)
		maxBytes(o[lo:hi], a[lo:hi], b[lo:hi])
	})
}

// hiAligned rounds a piece's end down to a word (the last piece keeps n),
// so pieces stay on 8-byte boundaries and never share a word.
func hiAligned(hi, n int) int {
	if hi >= n {
		return n
	}
	return hi &^ 7
}

// winStep is one passH + passV (radius r, dilate or erode).
type winStep struct {
	r      int
	dilate bool
}

var winScratchPool = sync.Pool{New: func() any { return new(winScratch) }}

// winChain applies steps to src (w x h) into dst, in bands of rows on
// several cores. A band is worked with as many extra rows above and below
// as the steps reach (the sum of their radii), so its own rows come out
// exactly as from the whole picture; at the picture's top and bottom the
// band starts at the edge, which clamps the same way.
func (p *parPool) winChain(src, dst []uint8, w, h int, steps []winStep) {
	reach := 0
	for _, s := range steps {
		reach += max(s.r, 0)
	}
	p.forEach(h, max(32, reach), func(lo, hi int) {
		elo, ehi := max(lo-reach, 0), min(hi+reach, h)
		bh, n := ehi-elo, (ehi-elo)*w
		ws := winScratchPool.Get().(*winScratch)
		defer winScratchPool.Put(ws)
		a := ensure(&ws.e, n)
		b := ensure(&ws.f, n)
		copy(a, src[elo*w:ehi*w])
		for _, s := range steps {
			ws.passH(a, b, w, bh, s.r, s.dilate)
			ws.passV(b, a, w, bh, s.r, s.dilate)
		}
		copy(dst[lo*w:hi*w], a[(lo-elo)*w:(hi-elo)*w])
	})
}
