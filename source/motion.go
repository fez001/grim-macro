package main

import (
	"sync"
	"sync/atomic"
)

// Camera-motion compensation.
//
// When the view pans, the scene slides across the watch area. The baseline
// ("specks that were already there") is a map in screen coordinates, so
// without help it goes stale: texture that slides in looks new, and a pan into
// detailed stone looks just like a burst of shards.
//
// Each frame we estimate how far the scene slid (dx, dy) and slide the
// baseline the same way. The strip that just scrolled into view has no
// history; it is marked "already there" until the next baseline refresh,
// because scenery entering the view is not a spawn.
//
// The shift is measured on the speck-free image (the closing), so the shards
// themselves don't pull the estimate. It uses 1-D profiles: the sum of every
// column and of every row, differentiated so a brightness change (muzzle
// flash) cancels out, then matched against the previous frame's profiles.
// The FPS camera turning gives a near-pure slide over a window this small.

// maxShift is the largest slide we look for per frame, in half-res pixels
// at 1440p (24 = 48 screen px per frame, ~2900 px/s at 60 fps; scaled with
// the screen). Faster than that is treated as a flick: baseline reset,
// frame can't trigger.
const maxShift = 24

type motionState struct {
	colSum, rowSum []int32
	col, row       []int32 // differentiated profiles, this frame
	pcol, prow     []int32 // previous frame
	have           bool
	lim            int // maxShift for this screen
}

func newMotionState(w, h, lim int) *motionState {
	return &motionState{lim: lim,
		colSum: make([]int32, w), rowSum: make([]int32, h),
		col: make([]int32, w-1), row: make([]int32, h-1),
		pcol: make([]int32, w-1), prow: make([]int32, h-1),
	}
}

func (m *motionState) reset() { m.have = false }

// measure computes this frame's profiles and, if there was a previous frame,
// the slide (dx, dy) and whether it was found within range. It then stores
// this frame's profiles as the previous ones.
func (m *motionState) measure(img []uint8, w, h int) (dx, dy int, ok bool) {
	cs, rs := m.colSum, m.rowSum
	for i := range cs {
		cs[i] = 0
	}
	// Rows in bands on several cores, each with its own column totals,
	// added together after (integers: the same totals).
	var mu sync.Mutex
	par().forEach(h, 32, func(lo, hi int) {
		part := make([]int32, w)
		for y := lo; y < hi; y++ {
			r := img[y*w : y*w+w]
			pc := part[:len(r)]
			var s int32
			for x, v := range r {
				pc[x] += int32(v)
				s += int32(v)
			}
			rs[y] = s
		}
		mu.Lock()
		for x, v := range part {
			cs[x] += v
		}
		mu.Unlock()
	})
	for i := range m.col {
		m.col[i] = cs[i+1] - cs[i]
	}
	for i := range m.row {
		m.row[i] = rs[i+1] - rs[i]
	}
	if m.have {
		var okx, oky bool
		dx, okx = bestShiftIn(m.col, m.pcol, m.lim)
		dy, oky = bestShiftIn(m.row, m.prow, m.lim)
		ok = okx && oky
	}
	m.col, m.pcol = m.pcol, m.col
	m.row, m.prow = m.prow, m.row
	m.have = true
	return
}

// bestShift finds s in [-maxShift, maxShift] minimising mean |cur[i] - prev[i-s]|
// over the overlap. ok is false if the best match is at the edge of the range
// (the real slide is probably larger).
func bestShift(cur, prev []int32) (best int, ok bool) { return bestShiftIn(cur, prev, maxShift) }

// bestShiftIn is bestShift looking no further than lim.
func bestShiftIn(cur, prev []int32, lim int) (best int, ok bool) {
	n := len(cur)
	if lim > n/3 {
		lim = n / 3
	}
	cost := func(s int) int64 { return profCost(cur, prev, s) }
	// Default is "no movement". A slide is only accepted if it fits clearly
	// better than that (by 1/8 and by a minimum amount), so a featureless view
	// (flat snow, blur) where every slide fits equally well stays put instead
	// of being mistaken for a flick.
	zero := cost(0)
	bestCost := zero
	for s := -lim; s <= lim; s++ {
		if s == 0 {
			continue
		}
		c := cost(s)
		if c < bestCost {
			bestCost, best = c, s
		}
	}
	if best != 0 && (zero-bestCost < zero/8 || zero-bestCost < 64*1024/16) {
		best = 0
	}
	ok = best > -lim && best < lim
	return
}

// profCost is the mean |cur[i] - prev[i-s]| over the overlap (x1024).
func profCost(cur, prev []int32, s int) int64 {
	n := len(cur)
	lo, hi := 0, n
	if s > 0 {
		lo = s
	} else {
		hi = n + s
	}
	if hi-lo < n/3 {
		return 1 << 62
	}
	c, p := cur[lo:hi], prev[lo-s:hi-s]
	p = p[:len(c)]
	var sum int64
	for i, v := range c {
		d := v - p[i]
		mk := d >> 31
		sum += int64((d ^ mk) - mk)
	}
	return sum * 1024 / int64(len(c))
}

// refineShift looks for the best slide within guess±r. Used to line an older
// frame up directly with this one, so the small per-frame rounding errors of
// the frame-to-frame estimate (a slow drift reads as 0 every frame) don't add up.
func refineShift(cur, prev []int32, guess, r int) int {
	best, bestCost := guess, profCost(cur, prev, guess)
	for s := guess - r; s <= guess+r; s++ {
		if c := profCost(cur, prev, s); c < bestCost {
			best, bestCost = s, c
		}
	}
	return best
}

// shiftMap writes src slid by (dx, dy) into dst: dst[y][x] = src[y-dy][x-dx].
// Pixels with no source (just scrolled into view) are set to fill.
func shiftMap(src, dst []uint8, w, h, dx, dy int, fill uint8) {
	for y := 0; y < h; y++ {
		o := dst[y*w : y*w+w]
		sy := y - dy
		if sy < 0 || sy >= h {
			for x := range o {
				o[x] = fill
			}
			continue
		}
		s := src[sy*w : sy*w+w]
		// dst x in [x0, x1) comes from src x-dx
		x0, x1 := 0, w
		if dx > 0 {
			x0 = dx
		} else {
			x1 = w + dx
		}
		if x0 > w {
			x0 = w
		}
		if x1 < 0 {
			x1 = 0
		}
		for x := 0; x < x0; x++ {
			o[x] = fill
		}
		if x1 > x0 {
			copy(o[x0:x1], s[x0-dx:x1-dx])
		}
		for x := max(x1, x0); x < w; x++ {
			o[x] = fill
		}
	}
}

// residual returns mean |cur[y][x] - prev[y-dy][x-dx]| x10 over the overlap:
// how much the background changed after allowing for the slide.
func residual(cur, prev []uint8, w, h, dx, dy int) int {
	x0, x1 := max(0, dx), min(w, w+dx)
	y0, y1 := max(0, dy), min(h, h+dy)
	if x1 <= x0 || y1 <= y0 {
		return 1 << 20
	}
	// (rows in bands on several cores; the integer sums add up the same)
	var sum atomic.Int64
	par().forEach(y1-y0, 16, func(lo, hi int) {
		var part int64
		for y := y0 + lo; y < y0+hi; y++ {
			c := cur[y*w+x0 : y*w+x1]
			p := prev[(y-dy)*w+x0-dx : (y-dy)*w+x1-dx]
			p = p[:len(c)]
			var s int32
			for i, v := range c {
				d := int32(v) - int32(p[i])
				mk := d >> 31
				s += (d ^ mk) - mk
			}
			part += int64(s)
		}
		sum.Add(part)
	})
	return int(sum.Load() * 10 / int64((x1-x0)*(y1-y0)))
}
