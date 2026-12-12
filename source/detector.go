package main

// Platform-independent detection logic.
//
// Idea: the spawn shows up as many small dark specks (shards) on a bright
// background. For every frame we:
//   1. Convert the watch area to brightness and shrink it 2x (keeping the
//      darkest pixel of each 2x2 block so tiny specks survive).
//   2. Run a "closing" filter, which paints over dark details smaller than
//      speck_size. closing - original = how much darker a pixel is than its
//      immediate surroundings. Big dark things (pillars, shadows, the edge of
//      the arch) are not small, so they barely register. This is what makes
//      the detector ignore camera sway.
//   3. A pixel is a "speck" if it is at least speck_contrast darker than its
//      surroundings and the surroundings are bright (>= bright_min).
//   4. Specks that were already there a moment ago (static texture, cracks)
//      are ignored, with a few pixels of slack (drift_px) for small movement.
//      When the camera pans, that memory slides along with the scene
//      (motion.go), so scenery coming into view never counts as new.
//   5. Trigger when there are enough new speck pixels spread over enough
//      separate 8x8 cells, they appeared as a sudden jump, and they are
//      still there on the confirming frame.

import (
	"math"
	"sync"
	"sync/atomic"
)

type Settings struct {
	SpeckSize     int // closing window, in half-res pixels (odd)
	SpeckContrast int // how much darker than surroundings (0-255)
	BrightMin     int // surroundings must be at least this bright (0-255)
	DriftPx       int // tolerance for existing specks moving, half-res px
	MinPixels     int // new speck pixels needed to trigger (half-res)
	MinCells      int // distinct 8x8 cells containing new specks
	MinSpecks     int // separate new specks (shards) needed
	MinClump      int // ...of which at least this many inside one ClumpPx x ClumpPx square (0=off)
	ClumpPx       int // size of that square in screen pixels
	MinSpread     int // the specks in that square must spread at least this far across AND up-down (screen px, 0=off)
	MinCloudShare int // at least this percentage of the frame's new specks must be in one square twice that size (0=off)
	RefreshMs     int // a speck is "new" if it wasn't there this long ago (ms)
	SpikeRise     int // frame-to-frame increase needed to trigger (anti-drift)
	ConfirmFrames int // consecutive frames above threshold before triggering
	ConfirmMs     int // ...and for at least this long (ms; 0 = off). Unlike a frame count it means the same at any frame rate
	MaxPixels     int // upper cap: more than this = scene change, suppress (0=off)
	BrightShift   int // max mean-brightness change per frame to allow trigger (0=off)
	MaxMotion     int // max background change per frame (x10) before it counts as camera movement (0=off)
	ParallaxPx    int // how far (half-res px) each small patch may slide on its own (parallax check, 0=off)

	// Swatch custom only (detector_swatch.ini), at 1440p: 0 everywhere else,
	// so detector.ini's detection and 1080p are exactly as without them.
	SteadyCloudShare int // min_cloud_share for a streak that began on a view already steady for steadyMs (0 = min_cloud_share always)
	MinThickness     int // the clump's specks must not lie along a line: minor/major spread x100 at least this (0=off)
	MaxTurn          int // how fast the view may turn while the shards build up: change per ms above the still-picture level, x10 (0=off)

	// Scale is the screen's size relative to 1440p (1 = 1440p, 0.75 =
	// 1080p). It is set by Scaled, never read from detector.ini: the size
	// settings above are written for 1440p, and the detector's own sizes
	// (cells, patches, the biggest shard, ...) are scaled by it too. 0 = 1.
	Scale float64

	// SwatchStart is set by LoadSwatch on detector_swatch.ini's settings (never
	// read from an ini). With it, at 1440p, the spawn start is found the
	// Swatch way (swatchStartOn): see onset.go and the flick look-back below.
	SwatchStart bool

	// Tune is the brightness match (Tuning tab, calib.go): every frame's
	// brightness goes through it before detection. nil = the picture as
	// captured (also when the measured curve is within noise of the
	// reference), so a setup at the reference detects exactly as before.
	Tune *[256]uint8

	// The brightness match as kept in the ini (tune_curve, tune_match):
	// DetSettings turns them into Tune.
	TuneCurve string
	TuneOn    bool

	// The rails (Tuned profile only, rails.go; never in detector.ini or
	// detector_swatch.ini): look at frames on a fixed cadence of this many
	// per second (0 = every frame).
	CadenceFps int
	// ... and move each spawn start found live by this many ms (Tuned
	// profile's start correction, tunestate.go; never used by replays).
	StartOffsetMs int
}

// Scaled is s for a screen k times the size of 1440p (0.75 = 1080p). The
// game draws everything k times as big, so every setting measured in pixels
// is too: lengths times k, pixel counts (areas) times k*k, rounded. Counts of
// specks and cells, times, brightness and percentages stay the same.
// Scaled(1) changes nothing.
func (s Settings) Scaled(k float64) Settings {
	if k <= 0 {
		k = 1
	}
	s.Scale = k
	if k == 1 {
		return s
	}
	s.SpeckSize = 2*scaleLen(s.SpeckSize/2, k) + 1 // (the closing reaches SpeckSize/2 each way)
	s.DriftPx = scaleLen(s.DriftPx, k)
	s.MinPixels = scaleArea(s.MinPixels, k)
	s.ClumpPx = scaleLen(s.ClumpPx, k)
	s.MinSpread = scaleLen(s.MinSpread, k)
	s.SpikeRise = scaleArea(s.SpikeRise, k)
	s.MaxPixels = scaleArea(s.MaxPixels, k)
	s.ParallaxPx = scaleLen(s.ParallaxPx, k)
	return s
}

// scaleLen and scaleArea scale a length or an area in pixels by k (0 and
// below stay as they are: they mean "off").
func scaleLen(v int, k float64) int {
	if v <= 0 || k == 1 {
		return v
	}
	return max(int(math.Round(float64(v)*k)), 1)
}

func scaleArea(v int, k float64) int {
	if v <= 0 || k == 1 {
		return v
	}
	return max(int(math.Round(float64(v)*k*k)), 1)
}

// geom is the detector's own sizes in half-res pixels, set for 1440p by the
// constants below and scaled with the screen (Settings.Scale).
type geom struct {
	k        float64
	cell     int // the 8x8 cells min_cells counts
	maxBlob  int // biggest shard (maxBlobArea)
	parBlock int // the parallax check's patches
	maxShift int // fastest camera slide followed per frame
	refineR  int // how far a direct match may correct the running slide
}

func geomFor(k float64) geom {
	if k <= 0 {
		k = 1
	}
	return geom{k: k, cell: scaleLen(cellSize, k), maxBlob: scaleArea(maxBlobArea, k), parBlock: scaleLen(parBlock, k),
		maxShift: scaleLen(maxShift, k), refineR: scaleLen(refineR, k)}
}

type Result struct {
	Pixels     int
	Cells      int
	Blobs      int // separate small new specks (connected groups of new pixels)
	Clump      int // most specks inside one clump_px square
	Rise       int // frame-to-frame increase in new-speck count
	TotalRise  int // frame-to-frame increase in total candidates (before baseline sub)
	Motion     int // background change after allowing for the camera slide (x10)
	ShiftX     int // estimated camera slide this frame, half-res px
	ShiftY     int
	Mean       int // mean ROI brightness (0-255)
	Parallax   int // specks explained away by the per-patch check (before -> after)
	Streak     int // consecutive frames above threshold
	Triggered  bool
	OnsetMs    int64  // on a trigger: time of the frame the triggering shards first appeared (onset.go)
	Suppressed string // non-empty = why this frame was suppressed (for F9 diagnostics)
}

type Detector struct {
	s           Settings
	w, h        int // half-res size
	lum         []uint8
	raw         []uint8 // with a brightness match: the frame before it (Captured)
	tmp         []uint8
	clo         []uint8
	bdA, bdB    []uint8
	cand        []uint8 // 1 = speck candidate this frame
	base        []uint8 // 1 = speck existed nearby recently
	btmp        []uint8
	cellHit     []uint8
	cellsW      int
	hist        []histEntry // recent frames' specks, oldest first
	cumX        int         // total scene slide so far, half-res px
	cumY        int
	prevPx      int        // new-speck count from previous frame (for spike detection)
	flickHist   [][3]int64 // (time, motion above noise, ms since the frame before): see flickByRate
	prevT       int64      // time of the frame before (-1: none)
	prevTotal   int        // total candidate count from previous frame (before baseline sub)
	streak      int        // consecutive frames above min_pixels + min_cells
	streakStart int64      // time of the first frame of the current streak (ms)
	streakMot   int        // ...the sum of its frames' Result.Motion (see turnTooFast)
	streakN     int        // ...and how many frames it has
	streakThick []int      // ...its thickness (x100) on each frame above the thresholds (Swatch custom, 1440p)
	runStart    int64      // ...or of the streak before it, if only a dip of runGapMs broke it (for the start search only)
	lastAbove   int64      // time of the last frame above min_pixels + min_cells (-1: none since arming)
	sawSpike    bool       // saw a spike during current streak
	floor       int        // total candidates must stay >= this to confirm (set at the spike)
	locX, locY  int        // 1440p: the square around the spawn the must-stick check counts in (top-left, half-res, lined up as at the spike)
	locCX       int        // ...d.cumX, d.cumY then
	locCY       int
	locFloor    int     // ...and the dark candidates it must keep
	prevMean    int     // mean brightness of previous frame (-1 = none)
	prevClo     []uint8 // speck-free image of previous frame (for camera-motion check)
	havePrev    bool
	mot         *motionState
	Flag        []uint8 // 1 = new speck (for snapshots)
	ws          winScratch
	seen        []uint8
	stack       []int32
	centers     [][2]int32  // centre of each speck this frame (half-res)
	cgrid       []int32     // scratch for densest()
	spreadXY    [2][]int32  // scratch for spread()
	free        []histEntry // recycled history entries
	riseHist    []riseRec   // new/total speck counts over the last spikeWinMs
	meanHist    []meanRec   // area brightness over the frames compared against
	prevLum     []uint8
	havePrevLum bool
	lastRes     Result
	curMean     int     // this frame's mean brightness
	baseMean    int     // mean brightness of the frame the baseline came from
	pts         []int32 // scratch: candidate pixels in one patch (x<<16|y)
	bEntry      int     // hist index of the frame the baseline came from (-1 none)
	bdx, bdy    int     // ...and how far it was slid to line up with now
	shifts      [][2]int
	onset       []onsetRec // recent frames' new specks, for finding a spawn's first frame
	onsetCnt    []int
	faint       struct{ ref, tmp, keep, buf, mov, near []uint8 } // scratch for the faint look-back (onset.go)
	flickT      int64                                            // Swatch, 1440p: time of the first steady frame after a flick (-1: none; see flickBase)
	curMotion   int                                              // this frame's background change after the slide (Result.Motion)
	flickWait   bool                                             // ...waiting for the view to steady
	warm        bool                                             // just armed: until a frame is refresh_ms old, compare against the first one
	seeSince    int64                                            // first frame of the current unbroken run of frames with something to compare against (-1: none)
	g           geom                                             // sizes for this screen (1440p's, scaled)
}

// onsetGapMs: a spawn's counts flicker around the thresholds from one
// frame to the next, and the more frames there are the likelier one of
// them dips below. The start search (onset.go) looks for an unbroken run of
// frames with shards; there a dip of a frame or two with frames at most
// this far apart on either side doesn't break the run. Measured: a 480 fps
// replay of a washed-out frame-gen clip found the start 76 ms late with no
// tolerance, and a replayed video (same spawn three times) up to 160 ms
// late at 60-240 fps with 8 ms. 40 ms covers one dipped frame at 50 fps and
// up; at lower frame rates a dip still breaks the run, as before. 1440p
// only.
// Detection itself (the trigger's streak) is not changed.
const onsetGapMs = runGapMs // (one dipped frame at 50 fps and up)

var onsetGapEnabled = true // tests switch it off to compare

func onsetGapOn(s Settings) bool { return onsetGapEnabled && (s.Scale == 0 || s.Scale == 1) }

// runGapMs: a spawn's counts can dip below the thresholds for a frame (a
// frame where the patches line up as parallax, say) after the streak had
// already begun. That restarts the streak, so the trigger comes a few
// frames later, and the start search, limited to onsetMaxBack before the
// streak's first frame, could then no longer reach the real start (a
// replayed video: same spawn three times, the start 66 ms late once, by
// chance where a dip fell). So for the start search only, a streak that
// begins at most runGapMs after the last frame above the thresholds
// continues the one before (one dropped frame at 30 fps or more). The
// trigger and its streak are not changed. 1440p only.
const runGapMs = 40

var runGapEnabled = true // tests switch it off to compare

func runGapOn(s Settings) bool { return runGapEnabled && (s.Scale == 0 || s.Scale == 1) }

// cellSize: the cells min_cells counts, half-res px at 1440p.
const cellSize = 8

func NewDetector(s Settings, roiW, roiH int) *Detector {
	w, h := roiW/2, roiH/2
	n := w * h
	g := geomFor(s.Scale)
	cw, ch := (w+g.cell-1)/g.cell, (h+g.cell-1)/g.cell
	return &Detector{s: s, w: w, h: h, g: g, lastAbove: -1,
		lum: make([]uint8, n), tmp: make([]uint8, n), clo: make([]uint8, n),
		cand: make([]uint8, n), prevClo: make([]uint8, n), base: make([]uint8, n), btmp: make([]uint8, n),
		Flag: make([]uint8, n), seen: make([]uint8, n), cellHit: make([]uint8, cw*ch), cellsW: cw,
		prevMean: -1, seeSince: -1, flickT: -1, prevT: -1, mot: newMotionState(w, h, g.maxShift)}
}

// Rebaseline forgets what was "already there" (used after a trigger/cooldown).
func (d *Detector) Rebaseline() {
	d.free = append(d.free, d.hist...) // reuse their buffers instead of making new ones
	d.hist = d.hist[:0]
	d.riseHist = d.riseHist[:0]
	d.meanHist = d.meanHist[:0]
	d.prevPx = 0
	d.prevTotal = 0
	d.streak = 0
	d.sawSpike = false
	d.lastAbove = -1
	d.prevMean = -1 // avoid false bright_shift suppression on the first frame back
	d.havePrev = false
	d.prevT = -1
	d.flickHist = d.flickHist[:0]
	d.mot.reset()
	d.onset = d.onset[:0]
	d.warm = false
	d.seeSince = -1
	d.flickT, d.flickWait = -1, false
}

// Arm is Rebaseline for arming: the detector is ready from the second frame
// on instead of refresh_ms later. Normally a speck is new if nothing was
// there refresh_ms ago, which leaves nothing to compare with for the first
// refresh_ms; a spawn starting in that time was found late or not at all.
// After Arm, frames are compared against the first frame since arming until
// that frame is refresh_ms old, which is exactly the frame the normal rule
// then starts with.
//
// Only while the view is steady. Armed in the middle of a fast turn, the
// first frame is smeared, and everything that turns sharp afterwards would
// look new for the whole refresh_ms (seen once in the recordings, with the
// view changing by 43 between frames). So if any frame in that time changes
// by more than warmCalm after sliding (Result.Motion), it goes back to
// waiting refresh_ms, exactly as Rebaseline does.
func (d *Detector) Arm() {
	d.Rebaseline()
	d.warm = true
}

// SeeingSince is the time of the first frame of the current unbroken run of
// frames that had earlier frames to compare with (-1: this frame had none).
// It starts again after arming and after a flick too fast to follow. Shards
// that were already there at that time can't be told from scenery, so a
// spawn start found right at it may really be earlier.
func (d *Detector) SeeingSince() int64 { return d.seeSince }

// warmCalm: measured on real captures, spawns with firing change the view by
// up to 20 and the frames around your real spawns by 1-11.
const warmCalm = 25

// warmFrames (Swatch custom, 1440p): just after arming, frames are compared
// with the first frames since arming taken together (up to warmFrames of
// them, within warmFramesMs of the first), not with the first one alone.
// Fine carved texture flickers a little from frame to frame; against one
// frame alone that flicker read as new specks, and a carved beam set off a
// trigger 67 ms after arming (a recorded clip, no spawn). Real spawns armed
// 25 ms or more before they start: found as before or closer to frame 1.
const (
	warmFrames   = 3
	warmFramesMs = 40
)

// --- Look-back after a flick (Swatch custom, 1440p) ---
//
// After a flick too fast to follow, nothing can be compared for refresh_ms
// (150 ms). A spawn starting in that time is already there when the
// detector can see again, so its start was found when the detector could
// see, not when it began: 89 ms late on a real clip (flick 60 ms before the
// spawn). So once the view is steady again, each frame is compared with that
// first steady frame, only to remember where specks appeared for the start
// search (onset.go): the counts, the trigger and everything that decides it
// are exactly as before, with nothing to compare with.

// maxMotionRefMs (Swatch custom, 1440p): max_motion is how much the view
// may change between two frames, and the longer a frame lasts the more a
// normal turn changes it. Tuned at ~150 fps (7 ms frames); at 60-100 fps an
// ordinary turn went over it, every stored frame was thrown away as after
// a flick, and a spawn right then was found 90-120 ms late or not at all
// (a real clip replayed with frames dropped to 60 fps: missed). So with
// longer frames it scales with the frame's length: max_motion per 7 ms.
// Not over maxMotionMaxDtMs (a capture stall, not a frame): as before.
const (
	maxMotionRefMs   = 7
	maxMotionMaxDtMs = 25
)

// flickByRate (Swatch custom, 1440p): a flick spread over many frames.
// max_motion catches a flick by how far the view moved between two frames,
// so the faster the capture, the less each frame moves: at 480-540 fps a
// flick that moves 300+ per frame at 150 fps moves ~65 per frame and was
// never seen as one. The old frames then stayed in use without being lined
// up, and the flick's leftovers looked like specks around the spawn (start
// found 60-70 ms early). So here the motion is measured per ms over the
// last flickWinMs: above flickRate (x10 per ms, over the noise level) it's
// a flick, whatever the frame rate. Measured: flicks 33-36 per ms at 150,
// 240 and 540 fps; fast turns at most ~14; spawns during turns under 3.
const (
	flickWinMs     = 10
	flickRate      = 200 // = 20 per ms
	flickMinSpanMs = 4
)

func (d *Detector) flickByRate(nowMs int64, motion int) bool {
	defer func() { d.prevT = nowMs }()
	if !swatchStartOn(d.s) || d.prevT < 0 || nowMs <= d.prevT {
		return false
	}
	k := d.flickHist[:0]
	sum, span := 0, int64(0)
	for _, e := range d.flickHist {
		if nowMs-e[0] < flickWinMs {
			k = append(k, e)
			sum += int(e[1])
			span += e[2]
		}
	}
	m, dt := max(motion-turnNoise, 0), nowMs-d.prevT
	d.flickHist = append(k, [3]int64{nowMs, int64(m), dt})
	// (over at least flickMinSpanMs: one frame that came early after a
	// short gap isn't a flick by itself)
	return int64(sum+m)*10 > flickRate*max(span+dt, flickMinSpanMs)
}

// swatchStartOn: the Swatch way of finding the start (this and the faint
// look-back's spawn-only area in onset.go), Swatch custom at 1440p only.
func swatchStartOn(s Settings) bool { return s.SwatchStart && (s.Scale == 0 || s.Scale == 1) }

// flickBase makes the base from the first steady frame after the flick,
// lined up with now, leaving the running position alone.
func (d *Detector) flickBase() bool {
	found := false
	want := d.flickT
	if flickSharpMs > 0 {
		var best int64 = -1
		for i := range d.hist {
			e := &d.hist[i]
			if e.t < d.flickT || e.t > d.flickT+int64(flickSharpMs) {
				continue
			}
			if e.sharp < 0 {
				e.sharp = lumSharp(e.lum, d.w, d.h)
			}
			if e.sharp > best {
				best, want = e.sharp, e.t
			}
		}
	}
	for i, e := range d.hist {
		if e.t != want {
			continue
		}
		dx := refineShift(d.mot.pcol, e.col, d.cumX-e.cumX, d.g.refineR)
		dy := refineShift(d.mot.prow, e.row, d.cumY-e.cumY, d.g.refineR)
		shiftMap(e.m, d.base, d.w, d.h, dx, dy, mapUnknown)
		d.bEntry, d.bdx, d.bdy = i, dx, dy
		found = true
		mapUnknownToOne(d.base)
		break
	}
	return found
}

// flickSharpMs: after a flick the base is the sharpest steady frame of the
// first flickSharpMs (Swatch custom, 1440p only). One frame alone may be a
// softer one, and then sharp texture after it looks new: on 0005_224901 at
// 80-144 fps the start came out 1-2 frames early. 30 ms reached frames with
// the spawn's own first shards in them (6 runs a frame or two late).
const flickSharpMs = 15

// lumSharp: sum of absolute neighbour differences (texture sharpness).
func lumSharp(l []uint8, w, h int) int64 {
	var s int64
	for y := 0; y+1 < h; y++ {
		r, n := l[y*w:y*w+w], l[(y+1)*w:(y+1)*w+w]
		for x := 0; x+1 < w; x++ {
			a := int(r[x])
			dx, dy := a-int(r[x+1]), a-int(n[x])
			if dx < 0 {
				dx = -dx
			}
			if dy < 0 {
				dy = -dy
			}
			s += int64(dx + dy)
		}
	}
	return s
}

// LoadBGRA fills the half-res brightness buffer from a BGRA image (pitch in bytes).
func (d *Detector) LoadBGRA(px []byte, pitch int) {
	w, h := d.w, d.h
	for y := 0; y < h; y++ {
		r0 := px[(2*y)*pitch : (2*y)*pitch+8*w]
		r1 := px[(2*y+1)*pitch : (2*y+1)*pitch+8*w]
		r1 = r1[:len(r0)]
		out := d.lum[y*w : y*w+w]
		for x := range out {
			i := x * 8
			p0, p1 := r0[i:i+8:i+8], r1[i:i+8:i+8]
			a := (uint32(p0[2])*77 + uint32(p0[1])*150 + uint32(p0[0])*29) >> 8
			b := (uint32(p0[6])*77 + uint32(p0[5])*150 + uint32(p0[4])*29) >> 8
			c := (uint32(p1[2])*77 + uint32(p1[1])*150 + uint32(p1[0])*29) >> 8
			e := (uint32(p1[6])*77 + uint32(p1[5])*150 + uint32(p1[4])*29) >> 8
			out[x] = min4(uint8(a), uint8(b), uint8(c), uint8(e))
		}
	}
}

// Captured is the last processed frame as captured: before the brightness
// match, if there is one (clips keep the picture as it was, so it can be
// measured and replayed with any match).
func (d *Detector) Captured() []uint8 {
	if d.s.Tune != nil && len(d.raw) == len(d.lum) {
		return d.raw
	}
	return d.lum
}

// LoadGray fills the buffer from an 8-bit grey image (used by the replay test).
func (d *Detector) LoadGray(g []byte, stride int) {
	w, h := d.w, d.h
	for y := 0; y < h; y++ {
		r0 := g[(2*y)*stride:]
		r1 := g[(2*y+1)*stride:]
		out := d.lum[y*w : y*w+w]
		for x := 0; x < w; x++ {
			out[x] = min4(r0[2*x], r0[2*x+1], r1[2*x], r1[2*x+1])
		}
	}
}

func min4(a, b, c, d uint8) uint8 { return bmin(bmin(a, b), bmin(c, d)) }

// Branch-free max/min of two bytes (no mispredicted jumps on noisy images).
func bmax(a, b uint8) uint8 {
	d := int32(a) - int32(b)
	return uint8(int32(a) - (d & (d >> 31)))
}

func bmin(a, b uint8) uint8 {
	d := int32(a) - int32(b)
	return uint8(int32(b) + (d & (d >> 31)))
}

// Process runs detection on the currently loaded frame. nowMs is a clock in ms.
func (d *Detector) Process(nowMs int64) Result {
	w, h := d.w, d.h
	if d.s.Tune != nil { // brightness match (calib.go): keep the frame as captured for clips
		d.raw = ensure(&d.raw, len(d.lum))
		copy(d.raw, d.lum)
		applyLUT(d.lum, d.s.Tune)
	}
	r := d.s.SpeckSize / 2
	// closing = erode(dilate(lum))
	par().winChain(d.lum, d.clo[:len(d.lum)], w, h, []winStep{{r, true}, {r, false}})

	bh, br := d.s.SpeckContrast, d.s.BrightMin
	lum, clo, cand := d.lum, d.clo[:len(d.lum)], d.cand[:len(d.lum)]
	par().forEach(len(lum), parMinChunk, func(lo, hi int) {
		for i := lo; i < hi; i++ {
			c := int32(clo[i])
			// 1 if (c >= br) and (c - l >= bh), computed without branches
			neg := (c - int32(br)) | (c - int32(lum[i]) - int32(bh))
			cand[i] = uint8(^neg>>31) & 1
		}
	})

	// --- Camera motion: estimate the slide, measure what's left over ---
	sx, sy, inRange := d.mot.measure(clo, w, h)
	motion := 0
	if d.havePrev {
		if inRange {
			motion = residual(clo, d.prevClo, w, h, sx, sy)
		} else {
			motion = 1 << 20
		}
	}
	copy(d.prevClo, clo)
	d.havePrev = true
	d.curMotion = motion
	// A flick too fast to follow, or a change that isn't a slide (scene cut,
	// big effect): the baseline can't be carried over.
	moved := d.s.MaxMotion > 0 && motion > d.s.MaxMotion
	if moved && swatchStartOn(d.s) && inRange && d.prevT >= 0 && nowMs > d.prevT {
		// (Swatch custom: max_motion per maxMotionRefMs of frame, see there)
		if dt := nowMs - d.prevT; dt <= maxMotionMaxDtMs {
			moved = int64(motion)*maxMotionRefMs > int64(d.s.MaxMotion)*max(dt, maxMotionRefMs)
		}
	}
	if d.flickByRate(nowMs, motion) {
		moved = true
	}
	if d.warm && motion > warmCalm {
		d.warm = false // not a steady view: wait refresh_ms, as before (see Arm)
	}

	if moved {
		// Can't line the old frames up with this one. Their buffers go back
		// for reuse (nothing reads them again), instead of making new ones.
		d.free = append(d.free, d.hist...)
		d.hist = d.hist[:0]
		d.flickT, d.flickWait = -1, swatchStartOn(d.s)
	} else {
		d.cumX += sx
		d.cumY += sy
	}
	// --- Mean brightness of the ROI (cheap: one pass over lum) ---
	var sumA atomic.Int64
	par().forEach(len(d.lum), parMinChunk, func(lo, hi int) {
		s := 0
		for _, v := range d.lum[lo:hi] {
			s += int(v)
		}
		sumA.Add(int64(s))
	})
	sum := int(sumA.Load())
	mean := sum / len(d.lum)
	d.curMean = mean

	if d.flickWait && !moved && motion <= warmCalm {
		d.flickT, d.flickWait = nowMs, false // steady again after the flick
	}
	haveBase := d.buildBase(nowMs)
	flickLook := false // (see flickBase)
	if haveBase {
		d.flickT = -1
	} else if d.flickT >= 0 {
		flickLook = d.flickBase()
	}
	if !haveBase {
		d.seeSince = -1
	} else if d.seeSince < 0 {
		d.seeSince = nowMs
	}

	nTotal := 0
	noBase := uint8(0)
	if haveBase || flickLook {
		noBase = 1
	}
	nRaw := 0
	var nTotalA, nRawA atomic.Int64
	par().forEach(len(cand), parMinChunk, func(lo, hi int) {
		t, rw := 0, 0
		for i := lo; i < hi; i++ {
			c := cand[i]
			t += int(c)
			f := c &^ d.base[i] & noBase
			d.Flag[i] = f
			rw += int(f)
		}
		nTotalA.Add(int64(t))
		nRawA.Add(int64(rw))
	})
	nTotal, nRaw = int(nTotalA.Load()), int(nRawA.Load())
	// Was it already dark there? A shard appears where the background was
	// bright; things that only moved, shrank (walking away) or slid sideways
	// relative to the rest (parallax) were just as dark a few pixels away.
	if haveBase && !flickLook && darkCheckOn && nRaw > 0 && nRaw <= 20000 {
		r := darkR
		if r <= 0 {
			r = d.s.DriftPx + darkExtra
		}
		d.darkCheck(r, max(d.s.SpeckContrast/darkDiv, 1))
	}
	blobs, n, cells := d.countNew()
	// Parallax: walking or turning near walls makes near and far things slide
	// by different amounts, so edges look new to the one whole-view slide
	// above. Only on frames that otherwise look like a spawn (rare, so it
	// costs nothing the rest of the time): let each small patch line up with
	// the past on its own and count again. Shards on clear background stay new
	// whichever way their patch is lined up.
	parBefore := blobs
	if (haveBase || flickLook) && d.s.ParallaxPx > 0 && ((n >= d.s.MinPixels && cells >= d.s.MinCells && blobs >= d.s.MinSpecks) || (swatchStartOn(d.s) && n > 0)) {
		// (Swatch custom, 1440p: on every frame with new specks, so edges
		// sliding at their own speed while turning aren't counted at all)
		if d.localAlign(d.s.ParallaxPx) {
			blobs, n, cells = d.countNew()
		}
	}

	d.pushHist(nowMs)
	d.recordSpecks(nowMs)
	if flickLook {
		// remembered for the start search only: from here on this frame is
		// exactly what it was without it (nothing to compare with)
		clear(d.Flag)
		blobs, n, cells = 0, 0, 0
	}

	// --- Spike gate: the new specks must have shot up recently ---
	// Measured against the lowest count in the last spikeWinMs, not just the
	// previous frame: at high capture rates (and with repeated frames from a
	// game or video running slower than the screen) a spawn's growth is spread
	// over many frames, and a frame-to-frame check misses it. The total of all
	// dark specks must rise too: a spawn ADDS specks, whereas texture that only
	// looks new because it shifted (camera flick, parallax at edges) leaves the
	// total about the same.
	minN, minTot := n, nTotal
	keep := d.riseHist[:0]
	for _, r := range d.riseHist {
		if nowMs-r.t <= spikeWinMs {
			minN, minTot = min(minN, r.n), min(minTot, r.tot)
			keep = append(keep, r)
		}
	}
	d.riseHist = append(keep, riseRec{nowMs, n, nTotal})
	rise := n - minN
	totalRise := nTotal - minTot
	d.prevPx = n
	d.prevTotal = nTotal
	spiked := d.s.SpikeRise <= 0 || (rise >= d.s.SpikeRise && totalRise >= d.s.SpikeRise)

	// --- Safeguard checks ---
	clump := 0
	if blobs >= d.s.MinSpecks || d.s.MinSpecks <= 0 {
		clump = d.densest(d.s.ClumpPx / 2)
	}
	res := Result{Pixels: n, Cells: cells, Blobs: blobs, Clump: clump, Rise: rise, TotalRise: totalRise, Motion: motion, ShiftX: sx, ShiftY: sy, Mean: mean, Parallax: parBefore - blobs}

	aboveMin := n >= d.s.MinPixels && cells >= d.s.MinCells && blobs >= d.s.MinSpecks &&
		(d.s.MinClump <= 0 || clump >= d.s.MinClump)

	// 0. Camera movement that couldn't be followed (flick faster than ~48 px a
	//    frame, or a change that isn't a slide). Ordinary pans are handled by
	//    sliding the baseline above and don't come here.
	if aboveMin && moved {
		aboveMin = false
		res.Suppressed = "motion"
	}

	// 1. Max-pixel cap: too many specks = scene change / flash, not spawns.
	if aboveMin && d.s.MaxPixels > 0 && n > d.s.MaxPixels {
		aboveMin = false
		res.Suppressed = "max_px"
	}

	// 2. Brightness-shift guard: large sudden brightness change = muzzle flash,
	//    ability effect, or entering/leaving shadow. Suppress this frame.
	if aboveMin && d.s.BrightShift > 0 && d.prevMean >= 0 {
		delta := mean - d.prevMean
		if delta < 0 {
			delta = -delta
		}
		if delta > d.s.BrightShift {
			aboveMin = false
			res.Suppressed = "bright"
		}
	}
	d.prevMean = mean

	// 2b. Fade guard: the frames this one is compared against were much
	//     darker/brighter (loading-screen fade, walking into shadow). Every
	//     dark detail would look new, so the comparison means nothing yet.
	//     Measured over every frame back to the oldest one compared against,
	//     against half of bright_shift: a slow fade (loading screen) changes
	//     the brightness only a little per frame but a lot over 200 ms. A
	//     spawn itself changes the area's brightness by ~2.
	if fadeWindow {
		keepMs := int64(d.s.RefreshMs + histSpanMs)
		k := d.meanHist[:0]
		lo, hi := mean, mean
		for _, m := range d.meanHist {
			if nowMs-m.t <= keepMs {
				k = append(k, m)
				lo, hi = min(lo, m.m), max(hi, m.m)
			}
		}
		d.meanHist = append(k, meanRec{nowMs, mean})
		if aboveMin && d.s.BrightShift > 0 && (hi-mean > d.s.BrightShift/2 || mean-lo > d.s.BrightShift/2) {
			aboveMin = false
			res.Suppressed = "fade"
		}
	} else if aboveMin && d.s.BrightShift > 0 && haveBase {
		if delta := mean - d.baseMean; delta > d.s.BrightShift || -delta > d.s.BrightShift {
			aboveMin = false
			res.Suppressed = "fade"
		}
	}
	if !aboveMin && res.Suppressed == "" && blobs < d.s.MinSpecks && parBefore >= d.s.MinSpecks {
		res.Suppressed = "parallax" // looked like a spawn until patches were lined up
	}

	// 3. Confirm-frames: require N consecutive frames above threshold.
	//    The jump may come at any point while the specks are above threshold
	//    (a spawn often builds up over several frames before it jumps).
	if aboveMin {
		if d.streak == 0 {
			d.streakStart = nowMs
			d.streakMot, d.streakN = 0, 0
			d.streakThick = d.streakThick[:0]
			// (a streak broken only by a dip: the start search may look
			// back from where the one before began)
			if !runGapOn(d.s) || d.lastAbove < 0 || nowMs-d.lastAbove > runGapMs {
				d.runStart = nowMs
			}
		}
		d.streak++
		d.streakMot += d.curMotion
		d.streakN++
		if spiked && !d.sawSpike {
			d.sawSpike = true
			d.floor = minTot + d.s.SpikeRise
			if sustainLocalOn(d.s) {
				d.sustainAt()
			}
		}
		// 4. Must stick: the added specks have to still be there on the
		//    following frames. Spawn shards stay and grow for hundreds of ms;
		//    texture flickering across a threshold pops up and falls back.
		//    (At 1440p, staying up around the spawn is enough: sustain.go.)
		stuck := nTotal >= d.floor
		if !stuck && sustainLocalOn(d.s) && d.sawSpike {
			stuck = d.sustainCount() >= d.locFloor
		}
		if d.sawSpike && d.s.SpikeRise > 0 && !stuck {
			d.streak = 0
			d.sawSpike = false
			aboveMin = false
			res.Suppressed = "sustain"
		}
	} else {
		d.streak = 0
		d.sawSpike = false
	}
	res.Streak = d.streak
	if aboveMin {
		d.lastAbove = nowMs
	}

	confirmed := (d.s.ConfirmFrames <= 1 || d.streak >= d.s.ConfirmFrames) &&
		(d.s.ConfirmMs <= 0 || nowMs-d.streakStart >= int64(d.s.ConfirmMs))
	if aboveMin && d.sawSpike && !confirmed {
		res.Suppressed = "confirm"
	} else if aboveMin && d.sawSpike && d.turnTooFast(nowMs) {
		confirmed = false
		res.Suppressed = "turning"
	}

	// 5. Shape: a spawn is a cloud, spread both across and up and down. HUD
	//    text appearing (a timer, a message) is a flat row of specks, and a
	//    pole or the edge of a character a thin column. Checked only on the
	//    frame that would trigger: if it fails, the streak goes on, and a later
	//    frame can still trigger (the spawn's start is found the same way).
	if aboveMin && d.sawSpike && confirmed && d.s.MinSpread > 0 {
		if w, h := d.spread(); min(w, h) < d.s.MinSpread {
			confirmed = false
			res.Suppressed = "shape"
		}
	}

	// 6. One cloud: a spawn's new specks are mostly in one place. Turning past
	//    a detailed wall makes new specks appear all over the view, with only
	//    a patch of them bunched up. Counted in a square twice the clump's
	//    size (clump_px half-res px = 2 x clump_px screen px), which holds a
	//    whole spawn cloud at 1080p and 1440p. Checked like the shape, only on
	//    the frame that would trigger.
	if share := d.cloudShareNeeded(); aboveMin && d.sawSpike && confirmed && share > 0 {
		if in, _, _ := d.densestAt(max(d.s.ClumpPx, 32)); in*100 < share*blobs {
			confirmed = false
			res.Suppressed = "scatter"
		}
	}

	// 7. Not a line (Swatch custom, 1440p): turning past carved arches, the
	//    rim of one slides against what's behind it and leaves a thin chain
	//    of specks along it, bunched enough to pass the checks above. A
	//    spawn's shards fill a patch. See thickness.
	//    Not only on this frame but on most of the streak's: turning slowly
	//    past a carved ceiling (native speed, the detector armed during the
	//    turn), its specks lay along the carving's rims on most frames
	//    (median 16) and a frame that happened to be rounder (23) was let
	//    through. Real spawns' streaks: median 25 or more on 26 clips.
	if aboveMin && d.sawSpike && swatchStartOn(d.s) && d.s.MinThickness > 0 {
		th := int(d.thickness() * 100)
		d.streakThick = append(d.streakThick, th)
		if confirmed && (th < d.s.MinThickness || median(d.streakThick) < d.s.MinThickness) {
			confirmed = false
			res.Suppressed = "line"
		}
	}

	res.Triggered = aboveMin && d.sawSpike && confirmed
	if res.Triggered {
		res.OnsetMs = d.findOnset(nowMs)
	}
	return res
}

// spread is how far the specks in this frame's densest clump square spread
// across and up and down, in screen pixels: from the 10th to the 90th
// percentile, so a stray speck or two at the edge doesn't count.
func (d *Detector) spread() (w, h int) {
	side := max(d.s.ClumpPx/2, 16)
	_, x0, y0 := d.densestAt(side)
	xs, ys := d.spreadXY[0][:0], d.spreadXY[1][:0]
	for _, c := range d.centers {
		if int(c[0]) >= x0 && int(c[0]) < x0+side && int(c[1]) >= y0 && int(c[1]) < y0+side {
			xs, ys = append(xs, c[0]), append(ys, c[1])
		}
	}
	d.spreadXY[0], d.spreadXY[1] = xs, ys
	if len(xs) == 0 {
		return 0, 0
	}
	width := func(v []int32) int {
		for i := 1; i < len(v); i++ { // insertion sort: a few dozen values
			for j := i; j > 0 && v[j] < v[j-1]; j-- {
				v[j], v[j-1] = v[j-1], v[j]
			}
		}
		n := len(v) - 1
		return 2 * int(v[n*9/10]-v[n/10])
	}
	return width(xs), width(ys)
}

// steadyMs: with Swatch custom, a streak that began at least this long after
// the detector could see again (after arming or a flick) gets
// steady_cloud_share instead of min_cloud_share.
//
// min_cloud_share 55 stops scenery that pops into view all at once as a
// flick ends (a translucent carved arch fading in, real clip 0010: 54% in one
// cloud, and the "spawn" already full strength on the first frame seen). But
// on a steady view, turning slowly past pillars, their edges add stray
// specks all over the box: a close spawn at the edge of the box (real clip
// 0009) had only 45-55% in one cloud for 60 ms and was caught that late.
// Shards appearing on a view the detector has been watching are what a
// spawn looks like; there the share can be lower.
const steadyMs = 50

// turnNoise: Result.Motion of a still view (grain, compression, the HUD):
// what is left when the camera doesn't move at all.
const turnNoise = 5

// turnTooFast (Swatch custom, 1440p): the view turned faster, on average
// over the streak, than max_turn allows. Turning past carved pillars,
// ceilings and rims, their edges slide against what is behind them and
// read as fresh shards; seen in a strafe past a near pillar (native speed,
// the detector armed just before) and in turns past carved pillars and
// arches (several frame rates).
//
// Result.Motion is measured from one frame to the next, so the same turn
// gives more of it the longer a frame lasts. Spread over the streak's
// frames and taken above a still view's level, it becomes a rate that
// doesn't depend on the frame rate: (average motion - turnNoise) per ms of
// frame, x10. Measured on 26 clips at 60-540 fps: every real spawn fired
// at 25 or less, every false trigger it stops at 32 or more.
func (d *Detector) turnTooFast(nowMs int64) bool {
	if !swatchStartOn(d.s) || d.s.MaxTurn <= 0 || d.streakN < 2 || nowMs <= d.streakStart {
		return false
	}
	frame := float64(nowMs-d.streakStart) / float64(d.streakN-1) // ms per frame
	avg := float64(d.streakMot) / float64(d.streakN)
	return (avg-turnNoise)/frame*10 > float64(d.s.MaxTurn)
}

func (d *Detector) cloudShareNeeded() int {
	if swatchStartOn(d.s) && d.s.SteadyCloudShare > 0 && d.seeSince >= 0 &&
		min(d.runStart, d.streakStart)-d.seeSince >= steadyMs {
		return d.s.SteadyCloudShare
	}
	if swatchStartOn(d.s) && d.s.MinCloudShare > 0 {
		return d.s.MinCloudShare + swatchCloudExtra
	}
	return d.s.MinCloudShare
}

// swatchCloudExtra (Swatch custom, 1440p only): min_cloud_share is raised by
// this much for shards that don't appear on a steadily watched view. Replays
// with real frames dropped to 75 and 100 fps set off two false triggers,
// the carved pillars while turning and the carved arch as a pan stops,
// with 56% in one cloud (min_cloud_share 55). Real spawns: 85% or more
// there. Added in code rather than in detector_swatch.ini so that 1080p,
// which reads the same file, stays exactly as it was.
const swatchCloudExtra = 3

// thickness is how far the specks in this frame's densest clump square
// (the one spread uses) spread across their narrowest direction, relative to
// their widest: sqrt of the smaller over the larger eigenvalue of their
// covariance. A line of specks is near 0, a round cloud 1. Measured on real
// clips: false triggers along an arch rim 0.02-0.13, every real spawn's
// frames 0.28 or more.
func (d *Detector) thickness() float64 {
	side := max(d.s.ClumpPx/2, 16)
	_, x0, y0 := d.densestAt(side)
	var n, sx, sy, sxx, syy, sxy float64
	for _, c := range d.centers {
		x, y := float64(c[0]), float64(c[1])
		if int(c[0]) >= x0 && int(c[0]) < x0+side && int(c[1]) >= y0 && int(c[1]) < y0+side {
			n++
			sx += x
			sy += y
			sxx += x * x
			syy += y * y
			sxy += x * y
		}
	}
	if n < 3 {
		return 1
	}
	mx, my := sx/n, sy/n
	vxx, vyy, vxy := sxx/n-mx*mx, syy/n-my*my, sxy/n-mx*my
	tr, det := vxx+vyy, vxx*vyy-vxy*vxy
	disc := math.Sqrt(math.Max(tr*tr/4-det, 0))
	l1, l2 := tr/2+disc, tr/2-disc
	if l1 <= 0 {
		return 1
	}
	return math.Sqrt(math.Max(l2, 0) / l1)
}

// maxBlobArea: a shard is at most this many half-res pixels (at 1440p);
// bigger connected groups of new pixels are bodies, limbs, edges - not
// counted as specks.
const maxBlobArea = 40

// Tuning switches for the checks above (tests vary them).
var (
	fadeWindow  = true  // fade guard over the whole comparison window
	darkCheckOn = false // the "was it already dark there?" check (off: cost more spawns than it saved)
	darkR       = 0     // its look-around, half-res px (0 = drift_px + darkExtra)
	darkExtra   = 3
	darkDiv     = 3 // must be darker by speck_contrast / darkDiv
)

// darkCheck un-flags new pixels that are not clearly darker (by margin) than
// the darkest point within r px of the same spot in the baseline frame.
func (d *Detector) darkCheck(r, margin int) {
	if d.bEntry < 0 || d.bEntry >= len(d.hist) {
		return
	}
	w, h := d.w, d.h
	old := d.hist[d.bEntry].lum
	for i, f := range d.Flag {
		if f == 0 {
			continue
		}
		x, y := i%w-d.bdx, i/w-d.bdy
		y0, y1, x0, x1 := max(y-r, 0), min(y+r, h-1), max(x-r, 0), min(x+r, w-1)
		if y0 > y1 || x0 > x1 {
			continue // came in from outside the area: nothing to compare with
		}
		mn := uint8(255)
		for yy := y0; yy <= y1; yy++ {
			for _, v := range old[yy*w+x0 : yy*w+x1+1] {
				mn = bmin(mn, v)
			}
		}
		if int(d.lum[i])+margin > int(mn) {
			d.Flag[i] = 0
		}
	}
}

// countNew keeps only small separate new specks (a connected patch of new
// dark pixels bigger than a shard is a body, a limb, an edge - not a spawn)
// and counts them, their pixels, and the 8x8 cells they touch.
func (d *Detector) countNew() (blobs, n, cells int) {
	// Ignore a thin strip along the edges of the area: when the view zooms
	// (walking toward/away from things) or turns, scenery slides in there
	// that wasn't in the area before.
	if m := scaleLen(edgeMargin, d.g.k); m > 0 {
		w, h := d.w, d.h
		for y := 0; y < h; y++ {
			row := d.Flag[y*w : y*w+w]
			if y < m || y >= h-m {
				clear(row)
				continue
			}
			clear(row[:min(m, w)])
			clear(row[max(w-m, 0):])
		}
	}
	d.bigDarkMask()
	blobs, n = d.filterBlobs(d.g.maxBlob)
	for i := range d.cellHit {
		d.cellHit[i] = 0
	}
	w, cs := d.w, d.g.cell
	// (rows of cells in bands on several cores: each cell row is one band's)
	par().forEach((d.h+cs-1)/cs, 2, func(lo, hi int) {
		for y := lo * cs; y < min(hi*cs, d.h); y++ {
			crow := d.cellHit[(y/cs)*d.cellsW:]
			row := d.Flag[y*w : y*w+w]
			for x0, cx := 0, 0; x0 < w; x0, cx = x0+cs, cx+1 {
				crow[cx] |= orBytes(row[x0:min(x0+cs, w)])
			}
		}
	})
	for _, c := range d.cellHit {
		cells += int(c)
	}
	return
}

// parBlock: patch size for the parallax check, half-res px (48 screen px) at 1440p.
const parBlock = 24

// edgeMargin: half-res px (at 1440p) along the area's edges where new specks are ignored.
var edgeMargin = 6

// localAlign re-decides which dark pixels are new, patch by patch: each patch
// that has new pixels may slide its baseline by up to r more pixels in any
// direction, and keeps the slide that leaves the fewest new pixels (smallest
// slide on ties). Reports whether anything changed.
func (d *Detector) localAlign(r int) bool {
	w, h := d.w, d.h
	if len(d.shifts) == 0 || d.shifts[len(d.shifts)-1][0] > r || len(d.shifts) != (2*r+1)*(2*r+1) {
		d.shifts = d.shifts[:0]
		for rad := 0; rad <= r; rad++ { // nearest first
			for dy := -rad; dy <= rad; dy++ {
				for dx := -rad; dx <= rad; dx++ {
					if max(abs(dx), abs(dy)) == rad {
						d.shifts = append(d.shifts, [2]int{dx, dy})
					}
				}
			}
		}
	}
	base, cand, flag := d.base, d.cand, d.Flag
	covered := func(x, y int) bool { // outside the area counts as "was there"
		return x < 0 || y < 0 || x >= w || y >= h || base[y*w+x] != 0
	}
	pb := d.g.parBlock
	// Each patch only reads base and cand and only clears flag pixels inside
	// itself, so rows of patches are worked on several cores at once (par.go).
	nby := (h + pb - 1) / pb
	var changedAny atomic.Bool
	par().forEach(nby, 1, func(lo, hi int) {
		pp := ptsPool.Get().(*[]int32)
		defer ptsPool.Put(pp)
		if d.alignRows(lo*pb, min(hi*pb, h), pb, r, *pp, covered, base, cand, flag, pp) {
			changedAny.Store(true)
		}
	})
	return changedAny.Load()
}

var ptsPool = sync.Pool{New: func() any { s := make([]int32, 0, 1024); return &s }}

// alignRows is localAlign on the patches whose top row is in [y0, y1).
func (d *Detector) alignRows(y0, y1, pb, r int, ptsBuf []int32, covered func(x, y int) bool, base, cand, flag []uint8, keep *[]int32) bool {
	w, h := d.w, d.h
	_ = base
	changed := false
	for by := y0; by < y1; by += pb {
		y1 := min(by+pb, h)
		for bx := 0; bx < w; bx += pb {
			x1 := min(bx+pb, w)
			pts := ptsBuf[:0]
			hasNew := false
			for y := by; y < y1; y++ {
				row := y * w
				for x := bx; x < x1; x++ {
					if cand[row+x] != 0 {
						pts = append(pts, int32(x<<16|y))
						if flag[row+x] != 0 {
							hasNew = true
						}
					}
				}
			}
			ptsBuf = pts
			*keep = pts
			if !hasNew {
				continue
			}
			// new pixels left if the patch slides by (dx, dy); stops counting
			// once it's no better than best
			cost := func(dx, dy, best int) int {
				c := 0
				for _, p := range pts {
					if !covered(int(p>>16)+dx, int(p&0xffff)+dy) {
						c++
						if c >= best {
							break
						}
					}
				}
				return c
			}
			// Every second slide, nearest first, then the 8 around the best.
			// (The comparison already allows drift_px of wobble, so the best
			// slide can't hide between two tried ones.)
			best := cost(0, 0, len(pts)+1)
			bdx, bdy := 0, 0
			for _, sh := range d.shifts[1:] {
				if sh[0]&1 != 0 || sh[1]&1 != 0 {
					continue
				}
				if c := cost(sh[0], sh[1], best); c < best {
					best, bdx, bdy = c, sh[0], sh[1]
				}
			}
			cx, cy := bdx, bdy
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					x, y := cx+dx, cy+dy
					if (dx == 0 && dy == 0) || abs(x) > r || abs(y) > r {
						continue
					}
					if c := cost(x, y, best); c < best {
						best, bdx, bdy = c, x, y
					}
				}
			}
			if bdx == 0 && bdy == 0 {
				continue
			}
			sh := [2]int{bdx, bdy}
			for _, p := range pts {
				x, y := int(p>>16), int(p&0xffff)
				if covered(x+sh[0], y+sh[1]) {
					if flag[y*w+x] != 0 {
						flag[y*w+x] = 0
						changed = true
					}
				}
			}
		}
	}
	return changed
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// filterBlobs finds 8-connected groups of new speck pixels, clears the flags
// of groups bigger than maxArea, and returns how many small groups there are
// and how many pixels they cover. Only flagged pixels are visited.
func (d *Detector) filterBlobs(maxArea int) (count, px int) {
	w, h := d.w, d.h
	flag, seen := d.Flag, d.seen
	for i := range seen {
		seen[i] = 0
	}
	d.centers = d.centers[:0]
	for start, f := range flag {
		if f == 0 || seen[start] != 0 {
			continue
		}
		seen[start] = 1
		comp := append(d.stack[:0], int32(start))
		for k := 0; k < len(comp); k++ {
			i := int(comp[k])
			x, y := i%w, i/w
			for dy := -1; dy <= 1; dy++ {
				yy := y + dy
				if yy < 0 || yy >= h {
					continue
				}
				for dx := -1; dx <= 1; dx++ {
					xx := x + dx
					if xx < 0 || xx >= w {
						continue
					}
					j := yy*w + xx
					if flag[j] != 0 && seen[j] == 0 {
						seen[j] = 1
						comp = append(comp, int32(j))
					}
				}
			}
		}
		d.stack = comp
		if len(comp) <= maxArea {
			count++
			px += len(comp)
			var sx, sy int
			for _, i := range comp {
				sx += int(i) % w
				sy += int(i) / w
			}
			d.centers = append(d.centers, [2]int32{int32(sx / len(comp)), int32(sy / len(comp))})
		} else {
			for _, i := range comp {
				flag[i] = 0
			}
		}
	}
	return
}

// densest returns the largest number of speck centres inside any side x side
// square (half-res px). A spawn is a tight clump of shards; texture flicker
// and edge noise are spread thinly over the whole area.
func (d *Detector) densest(side int) int {
	w, h := d.w, d.h
	if side <= 0 || len(d.centers) == 0 {
		return len(d.centers)
	}
	side = min(side, w, h)
	// summed-area table over a coarse 4x4 grid of speck counts (cheap)
	const g = 4
	gw, gh := (w+g-1)/g, (h+g-1)/g
	n := (gw + 1) * (gh + 1)
	if cap(d.cgrid) < n {
		d.cgrid = make([]int32, n)
	}
	sat := d.cgrid[:n]
	for i := range sat {
		sat[i] = 0
	}
	for _, c := range d.centers {
		sat[(int(c[1])/g+1)*(gw+1)+int(c[0])/g+1]++
	}
	for y := 1; y <= gh; y++ {
		for x := 1; x <= gw; x++ {
			i := y*(gw+1) + x
			sat[i] += sat[i-1] + sat[i-gw-1] - sat[i-gw-2]
		}
	}
	k := max(side/g, 1)
	best := int32(0)
	for y := k; y <= gh; y++ {
		for x := k; x <= gw; x++ {
			v := sat[y*(gw+1)+x] - sat[(y-k)*(gw+1)+x] - sat[y*(gw+1)+x-k] + sat[(y-k)*(gw+1)+x-k]
			if v > best {
				best = v
			}
		}
	}
	if k >= gw || k >= gh { // square as big as the area: everything counts
		best = max(best, int32(len(d.centers)))
	}
	return int(best)
}

// --- "What was there a moment ago" ---
//
// Every frame's specks (widened by drift_px) are kept for a short while,
// together with where the scene was at the time. A speck counts as new only if
// nothing was near it refresh_ms ago, after sliding that old frame along with
// the camera. Comparing against a fixed delay (instead of a memory that is
// only refreshed when things look quiet) means texture can never pile up as
// "new" during a long pan: the old frame is always recent, so it lines up.
// A spawn stays "new" for refresh_ms, long enough to confirm it.

// spikeWinMs: how far back the spike gate looks for the jump.
const spikeWinMs = 150

type meanRec struct {
	t int64
	m int
}

type riseRec struct {
	t      int64
	n, tot int
}

type histEntry struct {
	m          []uint8
	t          int64
	mean       int
	lum        []uint8 // that frame's brightness (half-res)
	cumX, cumY int
	col, row   []int32 // that frame's motion profiles
	motion     int     // that frame's Result.Motion (faint look-back, Swatch custom)
	sharp      int64   // texture sharpness, -1 until measured (flickBase)
}

const histSpanMs = 50

// refineR: how far (half-res px) the direct match may correct the running
// estimate per refresh_ms (8 = ~110 px/s of slow, untracked drift).
const refineR = 8 // OR together the frames from refresh_ms to refresh_ms+this ago

func (d *Detector) pushHist(nowMs int64) {
	keep := int64(d.s.RefreshMs + histSpanMs + 20)
	// drop entries too old to be used again (always keep the newest old one)
	drop := 0
	for drop+1 < len(d.hist) && nowMs-d.hist[drop+1].t >= keep {
		drop++
	}
	var spare []histEntry
	spare = append(spare, d.hist[:drop]...)
	d.hist = append(d.hist[:0], d.hist[drop:]...)
	if len(d.hist) >= 256 { // absurd frame rate: thin out
		spare = append(spare, d.hist[0])
		d.hist = d.hist[1:]
	}
	var e histEntry
	if len(spare) > 0 {
		e = spare[0]
		d.free = append(d.free, spare[1:]...)
	} else if k := len(d.free); k > 0 {
		e, d.free = d.free[k-1], d.free[:k-1]
	} else {
		e = histEntry{m: make([]uint8, d.w*d.h), lum: make([]uint8, d.w*d.h),
			col: make([]int32, len(d.mot.pcol)), row: make([]int32, len(d.mot.prow))}
	}
	par().winChain(d.cand[:d.w*d.h], e.m, d.w, d.h, []winStep{{d.s.DriftPx, true}})
	copy(e.col, d.mot.pcol) // measure() leaves this frame's profiles there
	copy(e.row, d.mot.prow)
	e.t, e.cumX, e.cumY, e.mean, e.motion, e.sharp = nowMs, d.cumX, d.cumY, d.curMean, d.curMotion, -1
	copy(e.lum, d.lum)
	d.hist = append(d.hist, e)
}

// buildBase fills d.base from the stored frames that are refresh_ms to
// refresh_ms+histSpanMs old (or the newest one older than refresh_ms).
// Where the camera has turned since then, those frames don't cover the view;
// there the oldest newer frame that does is used, so a fast pan doesn't blind
// the side the view is turning towards. Scenery that has only just scrolled in
// (no frame has it yet) counts as "already there".
// Returns false if there is no frame that old yet (just started / after a flick).
func (d *Detector) buildBase(nowMs int64) bool {
	const unknown = mapUnknown
	lag := int64(d.s.RefreshMs)
	base, tmp := d.base, d.btmp[:len(d.base)]
	align := func(e histEntry) (int, int) {
		dx := refineShift(d.mot.pcol, e.col, d.cumX-e.cumX, d.g.refineR)
		dy := refineShift(d.mot.prow, e.row, d.cumY-e.cumY, d.g.refineR)
		shiftMap(e.m, tmp, d.w, d.h, dx, dy, unknown)
		return dx, dy
	}
	used, newest := 0, len(d.hist)
	d.bEntry = -1
	for i := len(d.hist) - 1; i >= 0; i-- {
		e := d.hist[i]
		age := nowMs - e.t
		if age < lag {
			newest = i
			continue
		}
		if used > 0 && age > lag+histSpanMs {
			break
		}
		dx, dy := align(e)
		if used == 0 {
			copy(base, tmp)
			d.baseMean = e.mean
			d.bEntry, d.bdx, d.bdy = i, dx, dy
			// The direct match against this older frame is more accurate than
			// the sum of frame-to-frame estimates (which read a slow drift of
			// under a pixel per frame as no movement at all). Correct the
			// running position so that error can't build up.
			d.cumX, d.cumY = e.cumX+dx, e.cumY+dy
		} else {
			mapMerge(base, tmp)
		}
		used++
	}
	if used > 0 {
		d.warm = false
	} else if d.warm && len(d.hist) > 0 {
		// Just armed: nothing is refresh_ms old yet. Compare against the first
		// frame since arming (see Arm).
		e := d.hist[0]
		dx, dy := align(e)
		copy(base, tmp)
		d.baseMean = e.mean
		d.bEntry, d.bdx, d.bdy = 0, dx, dy
		d.cumX, d.cumY = e.cumX+dx, e.cumY+dy
		used, newest = 1, 1
		if swatchStartOn(d.s) {
			// (Swatch custom: the first frames since arming, see warmFrames)
			for i := 1; i < len(d.hist) && i < warmFrames && d.hist[i].t-e.t <= warmFramesMs; i++ {
				align(d.hist[i])
				mapMerge(base, tmp)
				newest = i + 1
			}
		}
	}
	if used == 0 {
		return false
	}
	// fill what the old frames don't cover from the newer ones, oldest first
	for i := newest; i < len(d.hist) && mapHasUnknown(base); i++ {
		align(d.hist[i])
		mapFill(base, tmp)
	}
	mapUnknownToOne(base)
	return true
}

// Window max/min over [i-r, i+r] (edges clamped), in O(log r) per pixel:
// first build max/min over blocks of 1,2,4,... then combine two overlapping blocks.
// passH works along rows, passV along columns (whole rows at a time).

// winScratch is the working memory of passH and passV. Each detector has
// its own, so two can run at once (the live one and a clip being replayed).
type winScratch struct{ a, b, c, d, e, f []uint8 }

func ensure(buf *[]uint8, n int) []uint8 {
	if cap(*buf) < n {
		*buf = make([]uint8, n)
	}
	return (*buf)[:n]
}

func (ws *winScratch) passH(src, dst []uint8, w, h, r int, dilate bool) {
	if r <= 0 {
		copy(dst, src)
		return
	}
	L := 2*r + 1
	k := 1
	for k*2 <= L {
		k *= 2
	}
	// Build padded image: each row is pw = w + 2*r wide, with edge-clamped padding.
	// Cross-row contamination during the doubling steps provably stays in the
	// padding area (last k-1 cols of each padded row) and never reaches the
	// w output pixels extracted in the final merge.
	pw := w + 2*r
	total := pw * h
	a := ensure(&ws.a, total)
	b := ensure(&ws.b, total)
	for y := 0; y < h; y++ {
		s := src[y*w : y*w+w]
		row := a[y*pw : y*pw+pw]
		for i := 0; i < r; i++ {
			row[i] = s[0]
			row[r+w+i] = s[w-1]
		}
		copy(row[r:r+w], s)
	}
	// Doubling block steps — process the entire flat buffer in bulk.
	for blk := 1; blk < k; blk *= 2 {
		n := total - blk
		s1, s2, o := a[:n], a[blk:blk+n], b[:n]
		s2 = s2[:len(s1)]
		o = o[:len(s1)]
		if dilate {
			maxBytes(o, s1, s2)
		} else {
			minBytes(o, s1, s2)
		}
		a, b = b, a
	}
	// Final merge: extract w output pixels per row.
	off := L - k
	for y := 0; y < h; y++ {
		row := a[y*pw:]
		o := dst[y*w : y*w+w]
		if dilate {
			maxBytes(o, row[:w], row[off:off+w])
		} else {
			minBytes(o, row[:w], row[off:off+w])
		}
	}
}

// passV: same block trick as passH, but each step combines whole rows.
func (ws *winScratch) passV(src, dst []uint8, w, h, r int, dilate bool) {
	if r <= 0 {
		copy(dst, src)
		return
	}
	L := 2*r + 1
	k := 1
	for k*2 <= L {
		k *= 2
	}
	ph := h + 2*r
	a := ensure(&ws.c, ph*w)
	b := ensure(&ws.d, ph*w)
	for i := 0; i < r; i++ {
		copy(a[i*w:(i+1)*w], src[:w])
		copy(a[(r+h+i)*w:(r+h+i+1)*w], src[(h-1)*w:h*w])
	}
	copy(a[r*w:(r+h)*w], src)
	for blk := 1; blk < k; blk *= 2 {
		n := (ph - blk) * w
		s1, s2, o := a[:n], a[blk*w:blk*w+n], b[:n]
		s2 = s2[:len(s1)]
		o = o[:len(s1)]
		if dilate {
			maxBytes(o, s1, s2)
		} else {
			minBytes(o, s1, s2)
		}
		a, b = b, a
	}
	off := (L - k) * w
	n := h * w
	s1, s2, o := a[:n], a[off:off+n], dst[:n]
	s2 = s2[:len(s1)]
	o = o[:len(s1)]
	if dilate {
		maxBytes(o, s1, s2)
	} else {
		minBytes(o, s1, s2)
	}
}
