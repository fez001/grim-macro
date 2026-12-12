package main

import "testing"

func evenClip(n int, gapMs int64) []clipFrame {
	fr := make([]clipFrame, n)
	for i := range fr {
		fr[i] = clipFrame{t: int64(i) * gapMs}
	}
	return fr
}

func TestGameThinEven(t *testing.T) {
	fr := evenClip(600, 6) // 166 fps, 3.6 s
	for _, fps := range []int{60, 100, 144} {
		out := gameThin(fr, fps, 0, false)
		got := float64(len(out)-1) * 1000 / float64(out[len(out)-1].t-out[0].t)
		if got > float64(fps)*1.02 || got < float64(fps)*0.85 {
			t.Errorf("%d fps: thinned to %.1f fps", fps, got)
		}
	}
	if out := gameThin(fr, 0, 0, false); len(out) != len(fr) {
		t.Fatal("0 = native")
	}
	if out := gameThin(fr, 240, 0, false); len(out) != len(fr) {
		t.Fatal("above the clip's rate = native")
	}
}

func TestGameThinUneven(t *testing.T) {
	fr := evenClip(600, 6)
	a := gameThin(fr, 100, 1, true)
	b := gameThin(fr, 100, 1, true)
	c := gameThin(fr, 100, 0, false)
	if len(a) != len(b) || a[5].t != b[5].t {
		t.Fatal("uneven pacing must be the same every run (seeded)")
	}
	got := float64(len(a)-1) * 1000 / float64(a[len(a)-1].t-a[0].t)
	if got > 110 || got < 80 {
		t.Fatalf("uneven 100 fps averages %.1f", got)
	}
	gaps := map[int64]bool{}
	for i := 1; i < len(a); i++ {
		gaps[a[i].t-a[i-1].t] = true
	}
	if len(gaps) < 3 {
		t.Fatalf("uneven pacing has only gaps %v", gaps)
	}
	_ = c
}

// The replay's times stay relative to the clip's saved frame even when the
// saved frame itself isn't one the game drew.
func TestGameThinKeepsTimeline(t *testing.T) {
	fr := evenClip(100, 6)
	ti := 50 // t = 300
	out, nti := gameThinAt(fr, ti, 60, 1, false)
	if out[nti].t > fr[ti].t || (nti+1 < len(out) && out[nti+1].t <= fr[ti].t) {
		t.Fatalf("new saved index %d (t %d) is not the last drawn frame at or before %d", nti, out[nti].t, fr[ti].t)
	}
}
