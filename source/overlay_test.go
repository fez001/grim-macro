package main

import "testing"

func TestOverlayPlace(t *testing.T) {
	l := OverlayLayout{Rows: rowFPS | rowLatency | rowShards | rowSpawns, Pos: posTopCenter}
	if x, y := overlayPos(l, 2560, 1440); x != 1195 || y != 64 {
		t.Errorf("top centre %d,%d", x, y)
	}
	l.Pos = posTopRight
	if x, y := overlayPos(l, 2560, 1440); x != 2374 || y != 8 {
		t.Errorf("top right %d,%d", x, y)
	}
	l.Pos, l.X, l.Y = posCustom, 2500, 1400 // kept on the screen
	if x, y := overlayPos(l, 2560, 1440); x != 2390 || y != 1440-statsH {
		t.Errorf("custom %d,%d", x, y)
	}
}

func TestAreaOverlap(t *testing.T) {
	roi := [4]int{409, 60, 1228, 710} // your watch area at 1440p
	for _, c := range []struct {
		r, want [4]int
		ok      bool
	}{
		{[4]int{1700, 100, 700, 538}, [4]int{}, false},                                    // to the right
		{[4]int{-1920, 0, 1920, 1080}, [4]int{}, false},                                   // another monitor
		{[4]int{409 + 1228 + streamGap, 0, 500, 500}, [4]int{}, false},                    // just clear
		{[4]int{409 + 1228 + streamGap - 1, 0, 500, 500}, [4]int{1640, 56, 1, 444}, true}, // in the gap
		{[4]int{1000, 300, 200, 200}, [4]int{1000, 300, 200, 200}, true},                  // inside
		{[4]int{0, 0, 2560, 1440}, [4]int{405, 56, 1236, 718}, true},                      // maximised over it
	} {
		if got, ok := areaOverlap(c.r, roi); ok != c.ok || got != c.want {
			t.Errorf("%v: %v %v", c.r, got, ok)
		}
	}
	pts := samplePoints([4]int{10, 20, 101, 51}, 3)
	if len(pts) != 9 || pts[0] != [2]int{10, 20} || pts[4] != [2]int{60, 45} || pts[8] != [2]int{110, 70} {
		t.Errorf("points %v", pts)
	}
	if p := samplePoints([4]int{5, 5, 1, 1}, 4); p[0] != [2]int{5, 5} || p[15] != [2]int{5, 5} {
		t.Errorf("tiny %v", p)
	}
}
