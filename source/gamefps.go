package main

import "math/rand"

// A user's game draws its own frame rate (D2 is CPU-bound: anywhere up to
// the 240 cap, far lower on weaker PCs). The pack's clips were recorded at
// about 166 fps, so to see what such a PC sees, a clip is first thinned to
// the game's fps; the rails' cadence then applies on top, as live.

// gameThin is the frames a game at fps would have drawn (fps 0, or at least
// the clip's own rate: every frame). phase shifts the frame slots, as the
// cadence phases do; uneven: real pacing, each gap 0.5-1.5x the mean
// (seeded by phase, so every run is the same).
func gameThin(fr []clipFrame, fps, phase int, uneven bool) []clipFrame {
	out, _ := gameThinAt(fr, 0, fps, phase, uneven)
	return out
}

// gameThinAt also gives the index of the saved frame ti in the thinned
// frames: the last frame drawn at or before it.
func gameThinAt(fr []clipFrame, ti, fps, phase int, uneven bool) ([]clipFrame, int) {
	if fps <= 0 || len(fr) < 2 || clipFps(fr) <= float64(fps)*1.05 {
		return fr, ti
	}
	out := make([]clipFrame, 0, len(fr))
	nti := 0
	if !uneven {
		var g cadenceGate
		g.reset(fps, phase)
		for i, f := range fr {
			if g.take(f.t) {
				out = append(out, f)
			}
			if i == ti {
				nti = max(len(out)-1, 0)
			}
		}
		return out, nti
	}
	rnd := rand.New(rand.NewSource(int64(phase)*7919 + int64(fps)))
	mean := 1000.0 / float64(fps)
	next := float64(fr[0].t) + mean*rnd.Float64()
	for i, f := range fr {
		if float64(f.t) >= next {
			out = append(out, f)
			next = max(next+mean*(0.5+rnd.Float64()), float64(f.t)+0.5) // (one game frame per screen frame at most)
		}
		if i == ti {
			nti = max(len(out)-1, 0)
		}
	}
	if len(out) == 0 {
		out = append(out, fr[0])
	}
	return out, nti
}

// clipFps is a clip's own frame rate (median gap).
func clipFps(fr []clipFrame) float64 {
	dts := make([]int64, 0, len(fr))
	for i := 1; i < len(fr); i++ {
		if d := fr[i].t - fr[i-1].t; d > 0 {
			dts = append(dts, d)
		}
	}
	g := medianGapUs(dts)
	if g == 0 {
		return 0
	}
	return 1e6 / float64(g)
}
