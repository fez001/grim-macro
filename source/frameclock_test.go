package main

import "testing"

func TestCaptureNeededMatchesOldSkipRule(t *testing.T) {
	// v3.3 captured every frame, then threw it away when
	// (editing || (!armed && !recBusy)) && no screenshot. Capturing is now
	// skipped in exactly those cases, so every frame that was used before is
	// still captured, and only frames that were thrown away are not.
	for i := 0; i < 16; i++ {
		armed, editing, busy, shot := i&1 != 0, i&2 != 0, i&4 != 0, i&8 != 0
		oldThrownAway := (editing || (!armed && !busy)) && !shot
		if captureNeeded(armed, editing, busy, shot) == oldThrownAway {
			t.Errorf("armed=%v editing=%v recBusy=%v shot=%v: captureNeeded=%v but old code threw the frame away=%v",
				armed, editing, busy, shot, !oldThrownAway, oldThrownAway)
		}
	}
}

func TestPresentMs(t *testing.T) {
	const f = 10_000_000 // 10 MHz, the usual QPC rate
	now := int64(5_000_000_000)
	nowMs := now * 1000 / f
	cases := []struct {
		name    string
		present int64
		want    int64
	}{
		{"shown 8 ms ago", now - 80_000, (now - 80_000) * 1000 / f},
		{"shown just now", now, nowMs},
		{"shown 249 ms ago", now - 2_490_000, (now - 2_490_000) * 1000 / f},
		{"shown 251 ms ago: not believable", now - 2_510_000, nowMs},
		{"in the future: not believable", now + 10, nowMs},
		{"missing", 0, nowMs},
		{"negative", -5, nowMs},
	}
	for _, c := range cases {
		if got := presentMs(c.present, now, f, nowMs); got != c.want {
			t.Errorf("%s: got %d want %d", c.name, got, c.want)
		}
	}
	if got := presentMs(now-80_000, now, 0, nowMs); got != nowMs {
		t.Errorf("zero frequency: got %d want %d", got, nowMs)
	}
	// Same clock as NowMs: a frame shown "now" lands on nowMs exactly.
	if presentMs(now, now, f, now*1000/f) != now*1000/f {
		t.Error("clock mismatch")
	}
}
