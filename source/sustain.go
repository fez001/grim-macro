package main

// Must stick, around the spawn (1440p only).
//
// After the spike, the new specks have to stay: the dark candidates must
// keep at least spike_rise more than before. That was counted over the whole
// watch area. On a patterned wall the area holds ~10,000 dark candidate
// pixels that swing by hundreds from one frame to the next as the texture
// crosses the contrast cutoff, more than a spawn adds (a few hundred) - so a
// growing spawn failed the check: measured on a real clip, a spawn already
// above every threshold 100 ms before the trigger was reset twice by it, and
// detected 55-70 ms later than at higher frame rates.
//
// So at 1440p it is also counted in a square around the spawn, the cloud
// square (twice clump_px, the one min_cloud_share uses), fixed where the
// spawn is at the spike and moved with the camera: the dark candidates there
// must stay at least spike_rise above what was there before the new specks
// came (all of them, less the new ones, at the spike). Passing either count
// is enough, so nothing the whole-area count let through is stopped now.
// Texture flickering up and back down falls back below both; noise
// elsewhere on the wall no longer resets a spawn that is still growing.

var sustainLocalEnabled = true // tests switch it off to compare

func sustainLocalOn(s Settings) bool {
	return sustainLocalEnabled && (s.Scale == 0 || s.Scale == 1) && s.SpikeRise > 0
}

// sustainSide is the square's side, half-res px.
func (d *Detector) sustainSide() int { return max(d.s.ClumpPx, 16) }

// sustainAt fixes the square around this frame's spawn and its floor.
func (d *Detector) sustainAt() {
	side := d.sustainSide()
	_, x0, y0 := d.densestAt(side / 2)
	d.locX, d.locY = x0-side/4, y0-side/4
	d.locCX, d.locCY = d.cumX, d.cumY
	all, nw := d.sustainCounts()
	d.locFloor = all - nw + d.s.SpikeRise
}

// sustainCount is the dark candidates in the square now.
func (d *Detector) sustainCount() int {
	all, _ := d.sustainCounts()
	return all
}

func (d *Detector) sustainCounts() (all, nw int) {
	side := d.sustainSide()
	x0, y0 := d.locX+d.cumX-d.locCX, d.locY+d.cumY-d.locCY
	x1, y1 := min(x0+side, d.w), min(y0+side, d.h)
	x0, y0 = max(x0, 0), max(y0, 0)
	for y := y0; y < y1; y++ {
		c, f := d.cand[y*d.w+x0:y*d.w+x1], d.Flag[y*d.w+x0:y*d.w+x1]
		for i := range c {
			all += int(c[i])
			nw += int(f[i])
		}
	}
	return
}
