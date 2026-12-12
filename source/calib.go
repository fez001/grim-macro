package main

// Brightness matching ("Tuning" tab).
//
// The detector sees the picture the game hands to Windows, before the
// monitor: a monitor's own black/white levels never reach it. What does
// change it from one setup to the next is the game's brightness slider, HDR /
// Windows auto colour, and GPU-side colour filters. Those move dark and mid
// greys more than whites, which changes how dark a shard looks against the
// wall and how much the wall texture flickers, so one tuning can't fit all.
//
// Calibrate measures a setup's brightness curve against the reference (frames
// from Hollow's 1440p clips, the setup every setting was tuned on): each of
// the user's frames is lined up with the reference frame that shows the same
// view, and the brightness of the matching flat areas gives "this grey of
// yours is that grey of the reference". The result is a 256-entry lookup
// (tuneLUT) applied to every captured frame before detection. An identity
// lookup is never applied, so a setup at the reference is exactly as before.

import (
	"bytes"
	"compress/flate"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// calibRefData: the reference frames (see tools/mkcalibref), quarter of the
// watch area at 2560x1440 with Hollow's area (307 x 177), DEFLATE-packed:
// "SDCR", w, h, n (uint32), then n frames of w*h bytes.
//
//go:embed calibref.bin
var calibRefData []byte

const (
	calibSearchK  = 4    // search on frames shrunk 4x more
	calibMinNCC   = 0.55 // a weaker match isn't the same view
	calibTopRefs  = 3    // reference frames used per frame of the user's
	calibFlatTol  = 3    // a pixel is "flat" if its 4 neighbours are within this
	calibMinPairs = 3000 // flat pixels needed from one match
	calibAgree    = 6    // matches within +-this many greys agree
)

var (
	calibMaxFrames = 24 // frames of the user's looked at
)

// The levels the curve is stored at (tune_curve in the ini).
var calibLevels = []int{16, 32, 48, 64, 80, 96, 112, 128, 144, 160, 176, 192, 208, 224, 240}

type calibImg struct {
	w, h int
	p    []byte
}

var (
	calibRefsOnce sync.Once
	calibRefs     []calibImg
	calibRefsErr  error
)

func loadCalibRefs() ([]calibImg, error) {
	calibRefsOnce.Do(func() { calibRefs, calibRefsErr = decodeCalibRefs(calibRefData) })
	return calibRefs, calibRefsErr
}

func decodeCalibRefs(b []byte) ([]calibImg, error) {
	if len(b) < 16 || string(b[:4]) != "SDCR" {
		return nil, errors.New("no reference frames in this build")
	}
	w := int(binary.LittleEndian.Uint32(b[4:]))
	h := int(binary.LittleEndian.Uint32(b[8:]))
	n := int(binary.LittleEndian.Uint32(b[12:]))
	if w <= 0 || h <= 0 || n <= 0 || w*h > 1<<22 || n > 4096 {
		return nil, errors.New("bad reference frames")
	}
	r := flate.NewReader(bytes.NewReader(b[16:]))
	out := make([]calibImg, n)
	for i := range out {
		out[i] = calibImg{w, h, make([]byte, w*h)}
		if _, err := io.ReadFull(r, out[i].p); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func encodeCalibRefs(w, h int, frames [][]byte) []byte {
	var buf bytes.Buffer
	buf.WriteString("SDCR")
	binary.Write(&buf, binary.LittleEndian, [3]uint32{uint32(w), uint32(h), uint32(len(frames))})
	fw, _ := flate.NewWriter(&buf, flate.BestCompression)
	for _, f := range frames {
		fw.Write(f)
	}
	fw.Close()
	return buf.Bytes()
}

// shrink averages k x k blocks.
func shrink(p []byte, w, h, k int) calibImg {
	W, H := w/k, h/k
	out := calibImg{W, H, make([]byte, W*H)}
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			s := 0
			for j := 0; j < k; j++ {
				row := p[(y*k+j)*w+x*k:]
				for i := 0; i < k; i++ {
					s += int(row[i])
				}
			}
			out.p[y*W+x] = byte((s + k*k/2) / (k * k))
		}
	}
	return out
}

// resize scales (bilinear) to w x h: for a watch area of another size.
func resize(src calibImg, w, h int) calibImg {
	if src.w == w && src.h == h {
		return src
	}
	out := calibImg{w, h, make([]byte, w*h)}
	for y := 0; y < h; y++ {
		fy := (float64(y)+0.5)*float64(src.h)/float64(h) - 0.5
		y0 := int(math.Floor(fy))
		ay := fy - float64(y0)
		y0c, y1c := clampI(y0, 0, src.h-1), clampI(y0+1, 0, src.h-1)
		for x := 0; x < w; x++ {
			fx := (float64(x)+0.5)*float64(src.w)/float64(w) - 0.5
			x0 := int(math.Floor(fx))
			ax := fx - float64(x0)
			x0c, x1c := clampI(x0, 0, src.w-1), clampI(x0+1, 0, src.w-1)
			v := (1-ay)*((1-ax)*float64(src.p[y0c*src.w+x0c])+ax*float64(src.p[y0c*src.w+x1c])) +
				ay*((1-ax)*float64(src.p[y1c*src.w+x0c])+ax*float64(src.p[y1c*src.w+x1c]))
			out.p[y*w+x] = byte(v + 0.5)
		}
	}
	return out
}

func clampI(v, lo, hi int) int { return max(lo, min(hi, v)) }

// nccAt: normalised correlation of a with b shifted by (dx, dy), a(x,y) vs
// b(x+dx, y+dy), over the overlap; -1 if it covers under a third of a.
func nccAt(a, b calibImg, dx, dy int) float64 {
	x0, x1 := max(0, -dx), min(a.w, b.w-dx)
	y0, y1 := max(0, -dy), min(a.h, b.h-dy)
	if x1 <= x0 || y1 <= y0 || (x1-x0)*(y1-y0)*3 < a.w*a.h {
		return -1
	}
	var sa, sb, saa, sbb, sab int64
	for y := y0; y < y1; y++ {
		ar := a.p[y*a.w+x0 : y*a.w+x1]
		br := b.p[(y+dy)*b.w+x0+dx : (y+dy)*b.w+x1+dx]
		for i, u := range ar {
			v := br[i]
			sa += int64(u)
			sb += int64(v)
			saa += int64(u) * int64(u)
			sbb += int64(v) * int64(v)
			sab += int64(u) * int64(v)
		}
	}
	n := float64((x1 - x0) * (y1 - y0))
	ma, mb := float64(sa)/n, float64(sb)/n
	va := float64(saa)/n - ma*ma
	vb := float64(sbb)/n - mb*mb
	if va < 1 || vb < 1 {
		return -1
	}
	return (float64(sab)/n - ma*mb) / math.Sqrt(va*vb)
}

type calibMatch struct {
	ref    int
	ncc    float64
	dx, dy int // at calibration size
}

// calibShift finds where b shows a's view: a coarse search on the shrunk
// frames, then a fine one around it.
func calibShift(a, b, as, bs calibImg) calibMatch {
	m := calibMatch{ncc: -2}
	rx, ry := as.w/3, as.h/3
	for dy := -ry; dy <= ry; dy++ {
		for dx := -rx; dx <= rx; dx++ {
			if c := nccAt(as, bs, dx, dy); c > m.ncc {
				m = calibMatch{ncc: c, dx: dx, dy: dy}
			}
		}
	}
	cx, cy := m.dx*calibSearchK, m.dy*calibSearchK
	m.ncc = -2
	for dy := cy - calibSearchK; dy <= cy+calibSearchK; dy++ {
		for dx := cx - calibSearchK; dx <= cx+calibSearchK; dx++ {
			if c := nccAt(a, b, dx, dy); c > m.ncc {
				m.ncc, m.dx, m.dy = c, dx, dy
			}
		}
	}
	return m
}

func flatAt(p calibImg, x, y int) bool {
	c := int(p.p[y*p.w+x])
	return abs(int(p.p[y*p.w+x-1])-c) <= calibFlatTol && abs(int(p.p[y*p.w+x+1])-c) <= calibFlatTol &&
		abs(int(p.p[(y-1)*p.w+x])-c) <= calibFlatTol && abs(int(p.p[(y+1)*p.w+x])-c) <= calibFlatTol
}

// matchCurve: for the flat areas the two frames share, the reference's grey
// at each of calibLevels (quantile matching: the grey that has the same
// share of the area below it). NaN where the user's frame has too little of
// that grey.
func matchCurve(a, b calibImg, dx, dy int) ([]float64, int) {
	var hu, hr [256]int
	n := 0
	for y := max(1, 1-dy); y < min(a.h-1, b.h-1-dy); y++ {
		for x := max(1, 1-dx); x < min(a.w-1, b.w-1-dx); x++ {
			if flatAt(a, x, y) && flatAt(b, x+dx, y+dy) {
				hu[a.p[y*a.w+x]]++
				hr[b.p[(y+dy)*b.w+x+dx]]++
				n++
			}
		}
	}
	out := make([]float64, len(calibLevels))
	for i := range out {
		out[i] = math.NaN()
	}
	if n < calibMinPairs {
		return out, n
	}
	// cumulative counts
	var cu, cr [257]int
	for v := 0; v < 256; v++ {
		cu[v+1] = cu[v] + hu[v]
		cr[v+1] = cr[v] + hr[v]
	}
	need := n / 200 // at least 0.5% of the area within +-8 of the level
	for i, L := range calibLevels {
		if cu[min(L+8, 256)]-cu[max(L-8, 0)] < max(need, 30) {
			continue
		}
		q := float64(cu[L]) + float64(hu[L])/2 // the middle of that grey's share
		// the reference grey with the same share below it
		v := 0
		for v < 255 && float64(cr[v+1]) < q {
			v++
		}
		lo := float64(cr[v])
		frac := 0.5
		if hr[v] > 0 {
			frac = (q - lo) / float64(hr[v])
		}
		out[i] = float64(v) + frac - 0.5
	}
	return out, n
}

// CalibResult is one measurement.
type CalibResult struct {
	Frames  int       // frames of the user's that matched a reference view
	Matches int       // frame-to-reference matches used
	Quality float64   // median match (0-1)
	Curve   []float64 // reference grey at each of calibLevels (NaN: not seen)
	Spread  []float64 // how much the matches disagreed there (+-, greys)
	Err     string
}

// Calibrate measures frames (each w x h, the half-res brightness the clips
// keep) against the reference. Frames are spread through the list; use one
// that shows the spawn wall, standing where you stand for spawns.
func Calibrate(frames [][]byte, w, h int) CalibResult {
	refs, err := loadCalibRefs()
	if err != nil {
		return CalibResult{Err: err.Error()}
	}
	if len(frames) == 0 {
		return CalibResult{Err: "no frames to measure"}
	}
	rw, rh := refs[0].w, refs[0].h
	rs := make([]calibImg, len(refs))
	for i, r := range refs {
		rs[i] = shrink(r.p, r.w, r.h, calibSearchK)
	}
	maxFrames := calibMaxFrames
	step := max(1, len(frames)/maxFrames)
	var per [][]float64
	var qual []float64
	used := 0
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for fi := 0; fi < len(frames); fi += step {
		f := frames[fi]
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			u := resize(shrink(f, w, h, 2), rw, rh) // to the reference's size
			us := shrink(u.p, u.w, u.h, calibSearchK)
			var ms []calibMatch
			for ri := range refs {
				m := calibShift(u, refs[ri], us, rs[ri])
				m.ref = ri
				ms = append(ms, m)
			}
			sort.Slice(ms, func(i, j int) bool { return ms[i].ncc > ms[j].ncc })
			var curves [][]float64
			var qs []float64
			for _, m := range ms[:min(calibTopRefs, len(ms))] {
				if m.ncc < calibMinNCC {
					break
				}
				c, _ := matchCurve(u, refs[m.ref], m.dx, m.dy)
				curves = append(curves, c)
				qs = append(qs, m.ncc)
			}
			mu.Lock()
			if len(curves) > 0 {
				used++
			}
			per = append(per, curves...)
			qual = append(qual, qs...)
			mu.Unlock()
		}()
	}
	wg.Wait()
	res := CalibResult{Frames: used, Matches: len(per)}
	if len(per) == 0 {
		res.Err = "none of the frames matched the reference views: measure on a clip that shows the spawn wall, with the same watch area as the default"
		return res
	}
	sort.Float64s(qual)
	res.Quality = qual[len(qual)/2]
	res.Curve = make([]float64, len(calibLevels))
	res.Spread = make([]float64, len(calibLevels))
	for i := range calibLevels {
		var vs []float64
		for _, c := range per {
			if !math.IsNaN(c[i]) {
				vs = append(vs, c[i])
			}
		}
		if len(vs) < max(2, len(per)/4) {
			res.Curve[i], res.Spread[i] = math.NaN(), math.NaN()
			continue
		}
		c, share := densest(vs, calibAgree)
		if share < 0.5 { // the matches don't agree on this grey
			res.Curve[i], res.Spread[i] = math.NaN(), math.NaN()
			continue
		}
		res.Curve[i], res.Spread[i] = c, 1-share
	}
	return res
}

// densest: the middle of the most crowded stretch of +-tol in vs, and the
// share of vs in it. Unlike a median, matches of two different kinds (the
// spawn wall, and a frame full of effects that merely looks alike) don't
// get averaged into a value neither of them has.
func densest(vs []float64, tol float64) (float64, float64) {
	sort.Float64s(vs)
	bi, bj := 0, 0
	j := 0
	for i := range vs {
		for j < len(vs) && vs[j] <= vs[i]+2*tol {
			j++
		}
		if j-i > bj-bi {
			bi, bj = i, j
		}
	}
	in := vs[bi:bj]
	return in[len(in)/2], float64(len(in)) / float64(len(vs))
}

// tuneCurve is a measured curve as kept in the ini: the reference grey at
// some of the user's greys, in order.
type tuneCurve [][2]int

func (c tuneCurve) String() string {
	var parts []string
	for _, p := range c {
		parts = append(parts, fmt.Sprintf("%d:%d", p[0], p[1]))
	}
	return strings.Join(parts, ",")
}

func parseTuneCurve(s string) (tuneCurve, error) {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "off") {
		return nil, nil
	}
	var c tuneCurve
	for _, part := range strings.Split(s, ",") {
		a, b, ok := strings.Cut(strings.TrimSpace(part), ":")
		x, e1 := strconv.Atoi(strings.TrimSpace(a))
		y, e2 := strconv.Atoi(strings.TrimSpace(b))
		if !ok || e1 != nil || e2 != nil || x < 0 || x > 255 || y < 0 || y > 255 {
			return nil, fmt.Errorf("bad point %q (want grey:grey, 0-255)", part)
		}
		if len(c) > 0 && x <= c[len(c)-1][0] {
			return nil, errors.New("points must go up")
		}
		c = append(c, [2]int{x, y})
	}
	return c, nil
}

// curveFrom turns a measurement into a curve: unmeasured levels dropped,
// made non-decreasing, and only kept if it differs from the reference by
// more than the measuring noise (otherwise nil: leave the picture alone).
func curveFrom(r CalibResult) tuneCurve {
	var c tuneCurve
	for i, L := range calibLevels {
		if i >= len(r.Curve) || math.IsNaN(r.Curve[i]) {
			continue
		}
		v := clampI(int(math.Round(r.Curve[i])), 0, 255)
		if len(c) > 0 && v < c[len(c)-1][1] {
			v = c[len(c)-1][1]
		}
		c = append(c, [2]int{L, v})
	}
	if len(c) < 3 {
		return nil
	}
	return c
}

// tuneDeadband: a measured difference this small is noise (the reference's
// own clips measure within it of each other): such points count as equal.
const tuneDeadband = 4

// LUT builds the lookup: straight lines between the points, from 0:0 and to
// 255:255 past the ends... but within tuneDeadband of the identity the
// point is taken as the identity. nil = identity (nothing to apply).
func (c tuneCurve) LUT() *[256]uint8 {
	if len(c) == 0 {
		return nil
	}
	pts := [][2]float64{{0, 0}}
	any := false
	for _, p := range c {
		y := float64(p[1])
		if abs(p[1]-p[0]) <= tuneDeadband {
			y = float64(p[0])
		} else {
			any = true
		}
		pts = append(pts, [2]float64{float64(p[0]), y})
	}
	if !any {
		return nil
	}
	pts = append(pts, [2]float64{255, 255})
	var lut [256]uint8
	j := 0
	prev := 0
	for v := 0; v < 256; v++ {
		for j < len(pts)-2 && float64(v) > pts[j+1][0] {
			j++
		}
		a, b := pts[j], pts[j+1]
		t := (float64(v) - a[0]) / (b[0] - a[0])
		o := clampI(int(math.Round(a[1]+t*(b[1]-a[1]))), 0, 255)
		if o < prev {
			o = prev
		}
		lut[v], prev = uint8(o), o
	}
	return &lut
}

// applyLUT remaps a frame in place.
func applyLUT(p []byte, lut *[256]uint8) {
	if lut == nil {
		return
	}
	for i, v := range p {
		p[i] = lut[v]
	}
}

// curveSummary: the differences at dark, mid and bright greys, for people.
func curveSummary(c tuneCurve) string {
	if len(c) == 0 {
		return "same as the reference (nothing applied)"
	}
	at := func(v int) string {
		lut := c.LUT()
		if lut == nil {
			return "0"
		}
		return fmt.Sprintf("%+d", int(lut[v])-v)
	}
	return fmt.Sprintf("darks %s, mids %s, brights %s (greys added to match the reference)", at(48), at(128), at(208))
}
