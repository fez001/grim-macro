package main

import "testing"

func TestMonitors(t *testing.T) {
	mons := []Monitor{{W: 1920, H: 1080}, {W: 2560, H: 1440, Primary: true}, {W: 1080, H: 1920}}
	for n, want := range map[int]int{-1: 1, 0: 0, 1: 1, 2: 2, 3: 1, 99: 1} {
		if got := watchedMonitor(mons, n); got != want {
			t.Errorf("setting %d: %d, want %d", n, got, want)
		}
	}
	if watchedMonitor(mons[:1], -1) != 0 || watchedMonitor(nil, -1) != 0 {
		t.Error("no main monitor: the first")
	}
	if l := monitorLabel(mons, 1); l != "1: 2560 x 1440  (main)" {
		t.Errorf("label %q", l)
	}
	if l := monitorLabel(mons, 0); l != "0: 1920 x 1080" {
		t.Errorf("label %q", l)
	}
	if monitorShort(-1) != "main" || monitorShort(2) != "2" {
		t.Error("short")
	}
}
