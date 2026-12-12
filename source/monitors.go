package main

// The monitors, as the monitor picker (next to Save) shows them. No Windows
// calls here, so it's tested on any OS.

import "strconv"

// Monitor is one screen: where it is on the desktop, in pixels, and its size.
type Monitor struct {
	Name    string
	X, Y    int
	W, H    int
	Primary bool
	adapter uintptr // (for the screen capture)
	output  uintptr
}

// watchedMonitor is the index in mons of the monitor setting n means: n
// itself, or for -1 (and anything not in the list) the main monitor (the
// first one if none is marked main).
func watchedMonitor(mons []Monitor, n int) int {
	if n >= 0 && n < len(mons) {
		return n
	}
	for i, m := range mons {
		if m.Primary {
			return i
		}
	}
	return 0
}

// monitorLabel is monitor i in the picker's list: "1: 1920 x 1080  (main)".
func monitorLabel(mons []Monitor, i int) string {
	m := mons[i]
	s := strconv.Itoa(i) + ": " + strconv.Itoa(m.W) + " x " + strconv.Itoa(m.H)
	if m.Primary {
		s += "  (main)"
	}
	return s
}

// monitorShort is setting n on the picker's button: "main" or "1".
func monitorShort(n int) string {
	if n < 0 {
		return "main"
	}
	return strconv.Itoa(n)
}
