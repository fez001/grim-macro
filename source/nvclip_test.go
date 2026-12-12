package main

import "testing"

func TestOverlaySpotNvidia(t *testing.T) {
	roi := [4]int{410, 60, 1229, 711} // Hollow's watch area at 2560x1440
	l := OverlayLayout{Rows: 0x1f, Pos: posTopCenter}
	h := statsHeight(l.Rows)
	// off: always where it's set, even over the area (hidden from captures)
	if x, y, ok := overlaySpot(l, 2560, 1440, h, roi); !ok || x != (2560-statusW)/2 || y != topCenter {
		t.Fatalf("off: %d,%d,%v", x, y, ok)
	}
	l.NvidiaClip = true
	x, y, ok := overlaySpot(l, 2560, 1440, h, roi)
	if !ok || x != 2560-statusW-16 || y != topRight {
		t.Fatalf("on, over the area: want top right, got %d,%d,%v", x, y, ok)
	}
	if _, over := areaOverlap([4]int{x, y, statusW, h}, roi); over {
		t.Fatal("still over the area")
	}
	// already clear: stays put
	l.Pos = posTopRight
	if x, y, ok := overlaySpot(l, 2560, 1440, h, roi); !ok || x != 2560-statusW-16 || y != topRight {
		t.Fatalf("clear: %d,%d,%v", x, y, ok)
	}
	// area over the whole screen: not shown
	if _, _, ok := overlaySpot(l, 2560, 1440, h, [4]int{0, 0, 2560, 1440}); ok {
		t.Fatal("whole-screen area: should not be shown")
	}
	// area not known: as set
	if _, _, ok := overlaySpot(l, 2560, 1440, h, [4]int{}); !ok {
		t.Fatal("unknown area")
	}
}
