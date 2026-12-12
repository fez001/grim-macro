package main

import (
	"testing"
	"time"
)

func TestCountdownText(t *testing.T) {
	t0 := time.Date(2026, 11, 12, 20, 0, 0, 0, time.UTC)
	down := t0.Add(14440 * time.Millisecond)
	up := down.Add(2 * time.Second)
	for _, c := range []struct {
		at    time.Duration
		text  string
		phase int
	}{
		{0, "E IN 14.5", cdWait}, // 14.44 rounded up
		{340 * time.Millisecond, "E IN 14.1", cdWait},
		{14340 * time.Millisecond, "E IN 0.1", cdWait},
		{14439 * time.Millisecond, "E IN 0.1", cdWait},
		{14440 * time.Millisecond, "E DOWN", cdHeld},
		{16439 * time.Millisecond, "E DOWN", cdHeld},
		{16440 * time.Millisecond, "", cdOff},
		{20 * time.Second, "", cdOff},
	} {
		if text, phase := countdownText(t0.Add(c.at), down, up, 0x45); text != c.text || phase != c.phase {
			t.Errorf("at %v: %q %d, want %q %d", c.at, text, phase, c.text, c.phase)
		}
	}
	if text, _ := countdownText(t0, t0.Add(1500*time.Millisecond), t0.Add(2*time.Second), 0xA0); text != "KEY IN 1.5" {
		t.Errorf("long key name: %q", text)
	}
	if text, phase := countdownText(t0, time.Time{}, time.Time{}, 0x45); text != "" || phase != cdOff {
		t.Error("none")
	}
	if text, _ := countdownText(t0, t0.Add(65*time.Second), t0.Add(66*time.Second), 0x46); text != "F IN 65.0" {
		t.Errorf("long delay: %q", text)
	}
}
