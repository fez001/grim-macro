package main

// Players in front of the view (Swatch custom, 1440p).
//
// A teammate jumping or falling through the watch area is a big, nearly black
// shape. Its ragged edges (cape tatters, boot tips, the sword) move a few
// pixels every frame, and each of those small dark tips counts as a "new
// speck" against the frames before: on clip spawn_0009_031621 that was enough
// for a full trigger with nobody spawning (the real spawn came 490 ms later).
// Shards are small dark bits on a bright background; they never sit right
// next to a dark area too big to be a speck. So a new speck within bigDarkR
// half-res px of such an area (the dark-speck filter's background there is
// still below bigDarkLum, i.e. the area is wider than speck_size) is dropped.
const (
	bigDarkR   = 3  // half-res px (6 screen px at 1440p)
	bigDarkLum = 50 // background darker than this = a big dark shape, not scenery
)

func (d *Detector) bigDarkMask() {
	if !swatchStartOn(d.s) {
		return
	}
	any := false
	for _, f := range d.Flag {
		if f != 0 {
			any = true
			break
		}
	}
	if !any {
		return
	}
	n := len(d.lum)
	m := ensure(&d.bdA, n)
	par().winChain(d.clo[:n], m, d.w, d.h, []winStep{{bigDarkR, false}})
	for i, f := range d.Flag {
		if f != 0 && m[i] < bigDarkLum {
			d.Flag[i] = 0
		}
	}
}
