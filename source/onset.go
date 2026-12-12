package main

// Spawn onset: when did the shards that triggered actually start?
//
// The trigger has to wait until the shards are clearly a spawn (thresholds,
// then confirm_ms), which is a few frames after the first faint specks. For
// timing something off the spawn, that wait is noise: it depends on how faint
// the first specks were, the frame rate, and rounding to the next frame. So
// every frame's new specks are remembered for a short while, and on a
// trigger we look back: around the clump that triggered, which was the first
// frame of the unbroken run of frames with specks there? That frame's time is
// the onset.
//
// Costs a copy of a few dozen speck centres per frame.

const (
	onsetKeepMs  = 400 // how far back to remember (and to look)
	onsetMinPts  = 8   // specks near the clump for a frame to count as "spawn already there"
	onsetMaxGaps = 0   // the run must be unbroken
	// onsetEmpty (Swatch custom, 1440p): a frame with this many specks or
	// fewer near the clump ends the run even inside onsetGapMs. Shards don't
	// vanish; a dip that deep means the spawn wasn't there yet, and bridging
	// it walked on into specks from turning (start found 50 ms early, 240 fps).
	onsetEmpty = 2
	// onsetGap2Ms (Swatch custom, 1440p): two frames or more in a row
	// without the spawn's specks end the run, unless they span no more than
	// this (very high frame rates). Shards don't go missing for two frames;
	// after a quick turn, specks from the turn came and went before the
	// spawn and the start was found up to 9 frames early at 90-100 fps.
	onsetGap2Ms  = 8
	onsetQuietMs = 150 // frames at least this old give the background level
	onsetOverBg  = 2   // ...and a spawn frame needs at least this many times it
	onsetMaxBack = 100 // never more than this before the first frame above all thresholds (ms)
)

var onsetDebug func(t int64, near, need int) // tests only (nil in the program)

type onsetRec struct {
	t          int64
	cumX, cumY int        // scene slide at the time (to line old frames up with now)
	pts        [][2]int32 // centres of that frame's new specks (half-res)
}

// recordSpecks remembers this frame's new speck centres.
func (d *Detector) recordSpecks(nowMs int64) {
	keep := d.onset[:0]
	var spare [][2]int32
	for _, e := range d.onset {
		if nowMs-e.t <= onsetKeepMs {
			keep = append(keep, e)
		} else if spare == nil {
			spare = e.pts[:0]
		}
	}
	d.onset = keep
	d.onset = append(d.onset, onsetRec{t: nowMs, cumX: d.cumX, cumY: d.cumY, pts: append(spare, d.centers...)})
}

// densestAt is densest() plus where: the top-left corner (half-res px) of a
// side x side square holding the most speck centres this frame.
func (d *Detector) densestAt(side int) (n, x0, y0 int) {
	for _, c := range d.centers {
		cnt := 0
		for _, o := range d.centers {
			if o[0] >= c[0]-int32(side)/2 && o[0] < c[0]+int32(side)/2 && o[1] >= c[1]-int32(side)/2 && o[1] < c[1]+int32(side)/2 {
				cnt++
			}
		}
		if cnt > n {
			n, x0, y0 = cnt, int(c[0])-side/2, int(c[1])-side/2
		}
	}
	return
}

// findOnset returns the time of the first frame of the unbroken run of frames
// that had specks around this frame's main clump clearly above the usual
// background there (nowMs if nothing earlier).
//
// Background: scenery always produces a few stray "new" specks (dust, texture,
// compression). It's measured from the same spot in the older frames (at
// least onsetQuietMs before the trigger, before any spawn could have built
// up), and a frame counts as "spawn there" only when it clearly beats it.
func (d *Detector) findOnset(nowMs int64) int64 {
	side := max(d.s.ClumpPx/2, 16)
	n, x0, y0 := d.densestAt(side)
	if n == 0 {
		return nowMs
	}
	m := side / 2 // early specks can sit a little outside where the clump ends up
	bx0, by0, bx1, by1 := x0-m, y0-m, x0+side+m, y0+side+m
	near := d.onsetCnt[:0]
	var quiet []int
	for i := len(d.onset) - 1; i >= 0; i-- {
		e := d.onset[i]
		dx, dy := int32(d.cumX-e.cumX), int32(d.cumY-e.cumY)
		cnt := 0
		for _, p := range e.pts {
			x, y := int(p[0]+dx), int(p[1]+dy)
			if x >= bx0 && x < bx1 && y >= by0 && y < by1 {
				cnt++
			}
		}
		near = append(near, cnt)
		if nowMs-e.t >= onsetQuietMs {
			quiet = append(quiet, cnt)
		}
	}
	d.onsetCnt = near
	bg := 0
	if len(quiet) >= 3 {
		bg = median(quiet)
	}
	need := max(onsetMinPts, bg*onsetOverBg)
	if onsetDebug != nil {
		for i, c := range near {
			onsetDebug(d.onset[len(d.onset)-1-i].t, c, need)
		}
	}
	// (at very high frame rates a dip of a frame or two, with frames at most
	// onsetGapMs apart on either side, doesn't break the run: see onsetGapMs)
	gapOn := onsetGapOn(d.s)
	onset, gaps, last := nowMs, 0, nowMs
	ended := false // the run at the clump came to a clear end (not the oldest frame kept)
	for i, c := range near {
		t := d.onset[len(d.onset)-1-i].t
		if c >= need {
			if gaps > 0 && gapOn && last-t > onsetGapMs {
				ended = true
				break
			}
			onset, gaps, last = t, 0, t
		} else if swatchStartOn(d.s) && c <= onsetEmpty && onset < nowMs {
			ended = true
			break // (Swatch custom: see onsetEmpty)
		} else if gaps++; gaps > onsetMaxGaps && !(gapOn && last-t <= onsetGapMs) {
			ended = true
			break
		} else if swatchStartOn(d.s) && gaps >= 2 && last-t > onsetGap2Ms {
			ended = true
			break // (Swatch custom: see onsetGap2Ms)
		}
	}
	// never later than the first frame above all thresholds, never far before it
	from := d.streakStart
	if runGapOn(d.s) {
		from = min(d.runStart, d.streakStart) // (see runGapMs)
	}
	// Swatch custom: when the look-back above found a clear end of the run at
	// the clump (an empty frame or a gap) after the streak began, the streak's
	// earlier frames had their specks elsewhere (strafing past carved walls:
	// at 60-144 fps the start came out at -144..-170 on a spawn that starts
	// at -41). The start then stays where the clump's own run began (only
	// when that run found a frame: a gap before any frame met the need
	// leaves the start as before).
	if !(swatchStartOn(d.s) && ended && onset < nowMs && onset > d.streakStart) {
		onset = min(max(onset, from-onsetMaxBack), d.streakStart)
	}
	if faintOnsetOn(d.s) {
		onset = d.faintOnset(onset, bx0, by0, bx1, by1)
	}
	return onset
}

// --- Faint first frames (1440p only) ---
//
// The look-back above only sees specks that pass speck_contrast, the cutoff
// detection uses. A spawn's first frame or few are fainter than that: the
// shards fade in. How much fainter depends on the player's setup -
// brightness, gamma, HDR, upscaling and frame generation all wash them out
// (measured on a washed-out 480 Hz frame-gen capture: shards 19 darker than
// the wall vs 36 on a normal one). There the look-back started up to 4
// frames (25 ms) late, and press_delay, counted from the start, came out
// late by the same.
//
// So once the start is found as above, this looks further back with a lower
// cutoff, in the stored frames themselves (the detector keeps the last
// refresh_ms + 70 ms of them for comparing). Around the same clump, a pixel
// counts as a faint shard if it is at least c darker than both the dark-speck
// filter's background around it and that spot's usual brightness before the
// spawn (its median over the frames before), and the start frame found above
// has a shard pixel there too (shards stay where they appear and darken;
// something passing through doesn't).
//
// c adapts to the picture: half of speck_contrast, raised in steps while the
// frames before the spawn still show more than a few such pixels (grain,
// noise, busy texture), up to speck_contrast itself.
//
// Walking back from the start found above, a spawn fading in gets fainter
// frame by frame until there's nothing: the counts must keep falling and
// reach a frame with (next to) nothing. If they rise again, or never reach
// nothing in faintMaxExtraMs, it isn't a clean fade-in (something else is
// there too) and the start stays as found above.
//
// Only ever moves the start earlier, by at most faintMaxExtraMs, and only
// at 1440p. It runs once per detection (never on ordinary frames) and doesn't
// change what is detected or when.

const (
	faintMinC        = 8  // lowest contrast counted, whatever speck_contrast is
	faintCStep       = 2  // how c is raised on a noisy picture
	faintMaxBg       = 2  // most faint pixels (median) the frames before may show at c
	faintMinPx       = 5  // faint pixels for a frame to count as "spawn there"
	faintOverBg      = 2  // ...and at least this many times the level before the spawn
	faintRiseTol     = 2  // walking back, a count may be this much above the newer frame's (noise)
	faintMaxExtraMs  = 67 // at most this much earlier than the start found above (4 frames at 60 Hz)
	faintMinRefFrame = 3  // frames before the spawn needed to know the background
	faintRefFrames   = 7  // ...and the most used (the latest ones)
)

var faintDebug func(t int64, n, need int) // tests only (nil in the program)

var faintOnsetEnabled = true // tests switch it off to compare with the plain look-back

// faintOnsetOn: only at 1440p (the setups this was measured and tuned on);
// other resolutions keep the start exactly as before.
func faintOnsetOn(s Settings) bool { return faintOnsetEnabled && (s.Scale == 0 || s.Scale == 1) }

// faintFrame is one stored frame's crop around the clump, lined up with now,
// and its dark-speck background (the closing).
type faintFrame struct{ px, clo []uint8 }

func (d *Detector) faintOnset(onset int64, bx0, by0, bx1, by1 int) int64 {
	bx0, by0, bx1, by1 = max(bx0, 0), max(by0, 0), min(bx1, d.w), min(by1, d.h)
	bw, bh := bx1-bx0, by1-by0
	if bw <= 0 || bh <= 0 || len(d.hist) == 0 {
		return onset
	}
	limit := onset - faintMaxExtraMs
	// frames to search: from the start found above back to the limit, newest
	// first; the latest frames before the limit give the background
	var search, refIdx []int
	for i := len(d.hist) - 1; i >= 0; i-- {
		switch t := d.hist[i].t; {
		case t > onset:
		case t >= limit:
			search = append(search, i)
		case len(refIdx) < faintRefFrames:
			refIdx = append(refIdx, i)
		}
	}
	if len(refIdx) < faintMinRefFrame || len(search) < 2 {
		return onset // not enough frames kept to tell (just armed, after a flick)
	}
	n := bw * bh
	f := &d.faint
	tmp := ensure(&f.tmp, n)
	all := ensure(&f.buf, 2*n*(len(refIdx)+2)) // (+1: the frame walked, +1: the one faintYoungMs before it)
	load := func(e histEntry, k int) faintFrame {
		ff := faintFrame{all[2*k*n : (2*k+1)*n], all[(2*k+1)*n : (2*k+2)*n]}
		dx, dy := d.cumX-e.cumX, d.cumY-e.cumY // lined up with now (clamped at the edges)
		if swatchStartOn(d.s) {
			// (Swatch custom: matched directly against now, like the base.
			// The running slide drifts by a few px over the frames kept on
			// a carved wall, and the frames lined up that far off read as
			// hundreds of faint shards: the start came out anywhere from
			// -45 to -102 ms on one spawn, depending on when it was armed.)
			dx = refineShift(d.mot.pcol, e.col, dx, d.g.refineR)
			dy = refineShift(d.mot.prow, e.row, dy, d.g.refineR)
		}
		for y := 0; y < bh; y++ {
			sy := min(max(by0+y-dy, 0), d.h-1)
			row := e.lum[sy*d.w : sy*d.w+d.w]
			o := ff.px[y*bw : y*bw+bw]
			for x := range o {
				o[x] = row[min(max(bx0+x-dx, 0), d.w-1)]
			}
		}
		r := d.s.SpeckSize / 2
		d.ws.passH(ff.px, tmp, bw, bh, r, true)
		d.ws.passV(tmp, ff.clo, bw, bh, r, true)
		d.ws.passH(ff.clo, tmp, bw, bh, r, false)
		d.ws.passV(tmp, ff.clo, bw, bh, r, false)
		return ff
	}
	refs := make([]faintFrame, len(refIdx))
	for j, i := range refIdx {
		refs[j] = load(d.hist[i], j)
	}
	frame := func(j int) faintFrame { return load(d.hist[search[j]], len(refIdx)) } // one at a time, as needed
	// each spot's usual brightness: its median over the frames before
	ref := ensure(&f.ref, n)
	var v [faintRefFrames]uint8
	k := len(refs)
	for p := range ref {
		for j := 0; j < k; j++ {
			x := refs[j].px[p]
			m := j
			for ; m > 0 && v[m-1] > x; m-- { // insertion: a handful of values
				v[m] = v[m-1]
			}
			v[m] = x
		}
		ref[p] = v[k/2]
	}
	br := int32(d.s.BrightMin)
	count := func(ff faintFrame, c int32, mark, keep []uint8) int {
		cnt := 0
		for i, l := range ff.px {
			bg, l := int32(ff.clo[i]), int32(l)
			hit := bg >= br && bg-l >= c && int32(ref[i])-l >= c && (keep == nil || keep[i] != 0)
			if hit {
				cnt++
			}
			if mark != nil {
				mark[i] = 0
				if hit {
					mark[i] = 1
				}
			}
		}
		return cnt
	}
	// the cutoff: as low as the picture's noise allows
	lv := make([]int, k)
	var c int32
	bgLv := 0
	// Swatch custom: only while the camera holds still (see
	// faintSteadyMotion); turning, the start stays as found above. There the
	// noise is measured only near the spawn's own specks (see
	// faintNearSpecks): measured over the whole box, busy carving and a
	// slight drift in it set the bar at 210 faint pixels on a real clip,
	// where the first frame's shards had 7 and their spot 0 before, and the
	// start came out a frame late.
	var zone []uint8
	if swatchStartOn(d.s) {
		for _, i := range search {
			if d.hist[i].motion > faintSteadyMotion {
				return onset
			}
		}
		zone = make([]uint8, n)
		for i := range zone {
			zone[i] = 1
		}
		d.faintNearSpecks(zone, onset, bx0, by0, bw, bh)
		d.ws.passH(zone, tmp, bw, bh, d.s.DriftPx, true)
		d.ws.passV(tmp, zone, bw, bh, d.s.DriftPx, true)
	}
	for cc := max(d.s.SpeckContrast/2, faintMinC); ; cc += faintCStep {
		cc = min(cc, max(d.s.SpeckContrast, faintMinC))
		for j := range refs {
			lv[j] = count(refs[j], int32(cc), nil, zone)
		}
		c, bgLv = int32(cc), median(lv)
		if bgLv <= faintMaxBg || cc >= d.s.SpeckContrast {
			break
		}
	}
	need := max(faintMinPx, bgLv*faintOverBg)
	// moving scenery: spots that already looked like faint shards in the
	// faintPreMs before the frames searched (see faintPreMs)
	var mov []uint8
	if faintMovingOn {
		mov = ensure(&f.mov, n)
		clear(mov)
		any := false
		for i := range d.hist {
			if e := d.hist[i]; e.t < limit && e.t >= limit-faintPreMs {
				ff := load(e, len(refIdx))
				for p, l := range ff.px {
					bg, l := int32(ff.clo[p]), int32(l)
					if bg >= br && bg-l >= c && int32(ref[p])-l >= c {
						mov[p], any = 1, true
					}
				}
			}
		}
		if any {
			d.ws.passH(mov, tmp, bw, bh, d.s.DriftPx, true)
			d.ws.passV(tmp, mov, bw, bh, d.s.DriftPx, true)
		} else {
			mov = nil // nothing moving: exactly as before
		}
	}
	// where the start frame found above has shard pixels (widened by drift_px)
	keep := ensure(&f.keep, n)
	f0 := frame(0)
	count(f0, c, keep, nil)
	if swatchStartOn(d.s) {
		d.faintNearSpecks(keep, onset, bx0, by0, bw, bh)
	}
	d.ws.passH(keep, tmp, bw, bh, d.s.DriftPx, true)
	d.ws.passV(tmp, keep, bw, bh, d.s.DriftPx, true)
	if zone != nil { // (Swatch custom: the level before the spawn where it is counted)
		for j := range refs {
			lv[j] = count(refs[j], c, nil, keep)
		}
		bgLv = median(lv)
		need = max(faintMinPx, bgLv*faintOverBg)
	}
	// walk back from the start found above (compared with the more of the
	// two newer frames: with frame generation every other frame is made up
	// between two real ones, and frames a couple of ms apart can come in
	// either order of development)
	walk := func(keep []uint8) (int64, faintEnd) {
		prev, prev2 := count(frame(0), c, nil, keep), 0 // (frame reuses one buffer: load it again)
		first := onset
		for j := 1; j < len(search); j++ {
			cnt := count(frame(j), c, nil, keep)
			if faintDebug != nil {
				faintDebug(d.hist[search[j]].t, cnt, need)
			}
			if cnt < need {
				if swatchStartOn(d.s) && bgLv == 0 && cnt >= faintCleanPx && j+1 < len(search) &&
					count(frame(j+1), c, nil, keep) == 0 {
					return d.hist[search[j]].t, faintFaded // a few shards out of nothing (see faintCleanPx)
				}
				return first, faintFaded // first is the spawn's first frame
			}
			if swatchStartOn(d.s) && d.faintYoung(j, search, refIdx, keep, c, br, ref, load, frame) < need {
				return first, faintFaded // only old, slowly darkening spots left (see faintYoungMs)
			}
			if cnt > max(prev, prev2)+faintRiseTol {
				return onset, faintRose // something else appearing: not a clean fade-in
			}
			first, prev, prev2 = d.hist[search[j]].t, cnt, prev
		}
		return onset, faintNeverFaded // not a clean fade-in either
	}
	start, end := walk(keep)
	if mov == nil || end == faintRose {
		return start
	}
	// the same again without the moving scenery, unless something else
	// appeared (that the scenery left out can't account for)
	for p, m := range mov {
		if m != 0 {
			keep[p] = 0
		}
	}
	if start, end = walk(keep); end != faintFaded {
		return onset
	}
	return start
}

// faintYoung counts frame j's faint pixels (in keep) that weren't faint
// already in the frame faintYoungMs before it (the newest one at least that
// old among those searched); with none that old it counts them all.
func (d *Detector) faintYoung(j int, search, refIdx []int, keep []uint8, c, br int32, ref []uint8,
	load func(histEntry, int) faintFrame, frame func(int) faintFrame) int {
	tj := d.hist[search[j]].t
	old := -1
	for k := j + 1; k < len(search); k++ {
		if d.hist[search[k]].t <= tj-faintYoungMs {
			old = search[k]
			break
		}
	}
	fj := frame(j)
	var fo faintFrame
	if old >= 0 {
		fo = load(d.hist[old], len(refIdx)+1)
	}
	faint := func(ff faintFrame, i int) bool {
		bg, l := int32(ff.clo[i]), int32(ff.px[i])
		return bg >= br && bg-l >= c && int32(ref[i])-l >= c
	}
	n := 0
	for i := range fj.px {
		if keep[i] != 0 && faint(fj, i) && (old < 0 || !faint(fo, i)) {
			n++
		}
	}
	return n
}

type faintEnd int

const (
	faintFaded faintEnd = iota
	faintRose
	faintNeverFaded
)

// --- Moving scenery behind the spawn (1440p only, with the above) ---
//
// The back wall's 3-segment disc slides shut just before a spawn, and the
// seams between its segments, moving across the wall, pass the faint
// cutoff. Where a spawn appears right over the disc, walking back never
// reached a frame with nothing (the seams kept ~18 "shard" pixels showing),
// so the start stayed late (27 ms in a real clip), and at high frame rates
// it went too early instead (the start swung by up to 65 ms with the fps).
//
// Shards appear on a still wall, but the seams were already there and
// moving before the spawn began. So every spot that already counted as a
// faint shard in any stored frame of the faintPreMs before the frames
// searched (widened by drift_px) is left out, and the walk back is done
// again without them. Its result is used when it fades out cleanly, unless
// the walk with everything saw something else appearing (then the start
// stays as found above, as before). Where nothing was there before the
// spawn, nothing is left out and the start is exactly as before.

const faintPreMs = 60

// faintSteadyMotion: with Swatch custom the faint look-back runs only while
// the camera holds still (Result.Motion at most this on every frame
// searched). Turning, scenery edges slide through the spawn's spot (an arch
// seam on a real clip) and read as shards fading in: the start swung from
// 8 ms late to 22 ms early with when the detector was armed.
const faintSteadyMotion = 12

// --- Slowly darkening wall, and a faint first frame (Swatch custom, 1440p) ---
//
// The background ("ref") is each spot's median over frames from before the
// search window. On a real clip (0001_021158) the light on the wall changed
// slowly over the 150 ms before the spawn, and a handful of spots near the
// spawn darkened past the faint cutoff one by one, and stayed: walking back,
// the count held at exactly need (5) for four frames, and the start came out
// 18 ms (3 frames) early. Shards fade in: walking back they disappear. So a
// frame also needs need faint pixels that weren't faint faintYoungMs before
// it; spots that were already dark that long are the wall, not shards.
//
// And a spawn's very first frame can show fewer than faintMinPx faint
// pixels (3 on 0002_021449 and 4 on 0003_222257, both a frame late). Where
// the frames before were clean (level 0) and the frame before this one has
// none at all, faintCleanPx out of nothing is the first frame.

const (
	faintYoungMs = 25
	faintCleanPx = 3
)

// --- Only the spawn's own shards (Swatch custom, 1440p) ---
//
// The box searched is the clump's square and a margin, and whatever else is
// in it counts too. On a real clip a dark ornament at the edge of the watch
// area crept a pixel or two over the 60 ms before the spawn: walking back,
// its edge looked like shards fading in, and the start came out 39 ms early.
// So with Swatch custom only spots near specks the detector itself saw, from
// the start found above on, are counted: where the spawn's shards are.

// faintNearSpecks clears keep outside speck_size/2 + drift_px of every speck
// centre recorded since onset.
func (d *Detector) faintNearSpecks(keep []uint8, onset int64, bx0, by0, bw, bh int) {
	near := ensure(&d.faint.near, bw*bh)
	clear(near)
	r := d.s.SpeckSize/2 + d.s.DriftPx
	for _, e := range d.onset {
		if e.t < onset {
			continue
		}
		dx, dy := d.cumX-e.cumX, d.cumY-e.cumY
		for _, p := range e.pts {
			x, y := int(p[0])+dx-bx0, int(p[1])+dy-by0
			for yy := max(y-r, 0); yy <= min(y+r, bh-1); yy++ {
				row := near[yy*bw : yy*bw+bw]
				for xx := max(x-r, 0); xx <= min(x+r, bw-1); xx++ {
					row[xx] = 1
				}
			}
		}
	}
	for p := range keep {
		keep[p] &= near[p]
	}
}

var faintMovingOn = true

func median(v []int) int {
	s := append([]int(nil), v...)
	for i := 1; i < len(s); i++ { // insertion sort: a few dozen values
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	return s[len(s)/2]
}
