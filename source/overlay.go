package main

// Where the stats box (or the ARMED / DISARMED label) goes on the watched
// monitor, and where one of the program's windows overlaps the watch area.
// No Windows calls here, so it's tested on any OS.

import "math/bits"

const (
	statusW, statusH = 170, 40 // the label (the stats box is as wide)
	topCenter        = 64      // from the top of the screen, at the top centre
	topRight         = 8       // ... at the top right

	// The stats box: up to five rows, then ARMED / DISARMED in small letters.
	statsPad  = 7                                               // inside, top and bottom
	statsRowH = 17                                              //
	statsFoot = 18                                              // the ARMED / DISARMED line, with a thin rule above it
	statsH    = 2*statsPad + numStatsRows*statsRowH + statsFoot // with every row

	streamGap = 4 // pixels kept clear around the watch area
)

// statsHeight is the box's height with these rows.
func statsHeight(rows uint8) int {
	return 2*statsPad + bits.OnesCount8(rows&allStatsRows)*statsRowH + statsFoot
}

// overlayPos is the top-left corner of the label or the stats box, in
// pixels from the top-left of a monitor monW x monH (a custom spot is kept
// on the screen).
func overlayPos(l OverlayLayout, monW, monH int) (x, y int) {
	switch l.Pos {
	case posTopRight:
		return monW - statusW - 16, topRight
	case posCustom:
		return min(max(l.X, 0), max(monW-statusW, 0)), min(max(l.Y, 0), max(monH-statsH, 0))
	}
	return (monW - statusW) / 2, topCenter
}

// areaOverlap is the part of rectangle r (x, y, w, h) within streamGap
// pixels of the watch area roi (the same coordinates); false if none.
func areaOverlap(r, roi [4]int) ([4]int, bool) {
	x0, y0 := max(r[0], roi[0]-streamGap), max(r[1], roi[1]-streamGap)
	x1, y1 := min(r[0]+r[2], roi[0]+roi[2]+streamGap), min(r[1]+r[3], roi[1]+roi[3]+streamGap)
	if x0 >= x1 || y0 >= y1 {
		return [4]int{}, false
	}
	return [4]int{x0, y0, x1 - x0, y1 - y0}, true
}

// samplePoints is an n x n grid of points spread over r (x, y, w, h), its
// edges included: where to look for what's on top there.
func samplePoints(r [4]int, n int) [][2]int {
	var pts [][2]int
	for j := 0; j < n; j++ {
		for i := 0; i < n; i++ {
			pts = append(pts, [2]int{r[0] + i*(r[2]-1)/max(n-1, 1), r[1] + j*(r[3]-1)/max(n-1, 1)})
		}
	}
	return pts
}

// overlaySpot is where the label or stats box (h pixels tall) goes on a
// monitor monW x monH. With NVIDIA clipping on it isn't hidden from screen
// captures, so the detector would see it: if its spot is over the watch area
// roi (monitor pixels, w = 0: not known), it goes to the first of top right,
// top left, bottom left and bottom right that's clear of it, and if none is
// (ok false) it isn't shown at all. Otherwise it's just overlayPos.
func overlaySpot(l OverlayLayout, monW, monH, h int, roi [4]int) (x, y int, ok bool) {
	x, y = overlayPos(l, monW, monH)
	if !l.NvidiaClip || roi[2] <= 0 || roi[3] <= 0 {
		return x, y, true
	}
	spots := [][2]int{{x, y}, {monW - statusW - 16, topRight}, {16, topRight},
		{16, monH - h - 16}, {monW - statusW - 16, monH - h - 16}}
	for _, s := range spots {
		if _, over := areaOverlap([4]int{s[0], s[1], statusW, h}, roi); !over && s[0] >= 0 && s[1] >= 0 {
			return s[0], s[1], true
		}
	}
	return x, y, false
}
