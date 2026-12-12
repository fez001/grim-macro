package main

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func TestCadenceGateOnePerSlot(t *testing.T) {
	var g cadenceGate
	g.reset(240, 0)
	// frames every 2 ms: 240 fps slots are 4.17 ms long
	var took []int64
	for ms := int64(0); ms < 50; ms += 2 {
		if g.take(ms) {
			took = append(took, ms)
		}
	}
	// slot k = floor(t*240/1000): 0,0,0(4.?),1,... -> one frame per slot, first frame of each
	want := []int64{0, 6, 10, 14, 18, 22, 26, 30, 34, 38, 42, 46}
	if len(took) != len(want) {
		t.Fatalf("took %v, want %v", took, want)
	}
	for i := range want {
		if took[i] != want[i] {
			t.Fatalf("took %v, want %v", took, want)
		}
	}
}

func TestCadenceGateOffTakesAll(t *testing.T) {
	var g cadenceGate
	g.reset(0, 0)
	for ms := int64(0); ms < 20; ms++ {
		if !g.take(ms) {
			t.Fatalf("cadence off skipped %d", ms)
		}
	}
}

func TestCadenceGateSameTimestamp(t *testing.T) {
	var g cadenceGate
	g.reset(120, 0)
	if !g.take(100) || g.take(100) {
		t.Fatal("a second frame in the same slot must be skipped")
	}
}

func TestCadenceGatePhaseShiftsSlots(t *testing.T) {
	var a, b cadenceGate
	a.reset(120, 0)
	b.reset(120, 1) // a third of a slot later
	diff := false
	for ms := int64(0); ms < 200; ms += 3 {
		if a.take(ms) != b.take(ms) {
			diff = true
		}
	}
	if !diff {
		t.Fatal("phase should move the slot boundaries")
	}
}

// Replaying a clip at a cadence picks the same frames as the live loop would
// have recorded: replaying the thinned frames again changes nothing.
func TestCadenceThinIdempotent(t *testing.T) {
	var fr []clipFrame
	for ms := int64(0); ms < 400; ms += 3 {
		fr = append(fr, clipFrame{t: ms})
	}
	once := thinFrames(fr, 144, 0)
	twice := thinFrames(once, 144, 0)
	if len(once) == len(fr) || len(once) != len(twice) {
		t.Fatalf("thin %d -> %d -> %d", len(fr), len(once), len(twice))
	}
}

// A replay with the rails on looks at exactly the frames thinFrames keeps:
// same detection, same start, as replaying the thinned clip (real clips,
// SPAWN_CLIPS).
func TestRailsReplayMatchesThinned(t *testing.T) {
	names := realClips(t)
	cfg := DefaultConfig()
	cfg.LoadSwatch("/nonexistent/detector_swatch.ini")
	for _, path := range names[:min(6, len(names))] {
		w, h, ti, frames, err := readClip(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, fps := range []int{120, 144, 240} {
			for ph := 0; ph < cadencePhases; ph++ {
				s := cfg.SwatchSet
				s.CadenceFps = fps
				a := runReplay("a", w, h, ti, frames, ReplaySettings{S: s, MinSpecks: s.MinSpecks, RearmMs: cfg.RearmMs, Phase: ph})
				th := thinFrames(frames, fps, ph)
				tti := 0
				for i, f := range th {
					if f.t <= frames[ti].t {
						tti = i
					}
				}
				s.CadenceFps = 0
				b := runReplay("b", w, h, tti, th, ReplaySettings{S: s, MinSpecks: s.MinSpecks, RearmMs: cfg.RearmMs})
				at, bt := int64(-1), int64(-1)
				as, bs := int64(-1), int64(-1)
				if a.fired >= 0 {
					at, as = a.frames[a.fired].t+frames[ti].t, a.frames[a.start].t+frames[ti].t
				}
				if b.fired >= 0 {
					bt, bs = b.frames[b.fired].t+th[tti].t, b.frames[b.start].t+th[tti].t
				}
				if at != bt || as != bs {
					t.Errorf("%s fps %d phase %d: rails det %d start %d, thinned det %d start %d", path, fps, ph, at, as, bt, bs)
				}
			}
		}
	}
}

// realClips is the .sdclip files in SPAWN_CLIPS (skips without it).
func realClips(t *testing.T) []string {
	dir := os.Getenv("SPAWN_CLIPS")
	if dir == "" {
		t.Skip("set SPAWN_CLIPS")
	}
	names, _ := filepath.Glob(filepath.Join(dir, "*.sdclip"))
	sort.Strings(names)
	if len(names) == 0 {
		t.Skip("no clips")
	}
	return names
}

func TestRailsMonitor(t *testing.T) {
	var m railsMonitor
	m.reset(240)
	for i := int64(0); i < 600; i++ { // 2.5 s at 240 fps, 2 ms processing
		m.frame(i*1000/240, 2000)
	}
	if !m.held() {
		t.Fatalf("240 fps with 2 ms processing should hold: %s", m.String())
	}
	m.reset(240)
	for i := int64(0); i < 300; i++ { // the game only draws 120 fps: every frame is
		m.frame(i*1000/120, 2000) // taken, as a pack replay takes every frame of a 120 fps clip
	}
	if !m.held() {
		t.Fatal("a game drawing fewer frames than the cadence isn't a slip")
	}
	m.reset(240)
	for i := int64(0); i < 600; i++ { // processing 4.5 ms > 4.17 ms slot
		m.frame(i*1000/240, 4500)
	}
	if m.held() {
		t.Fatal("4.5 ms processing can't hold a 240 cadence")
	}
	// every frame: held while checks fit 85% of the game's own frame gap
	m.reset(cadenceEvery)
	for i := int64(0); i < 400; i++ { // 160 fps game (6.25 ms), 4 ms checks
		m.frame(i*1000/160, 4000)
	}
	if !m.held() {
		t.Fatalf("4 ms checks keep up with a 160 fps game: %s", m.String())
	}
	m.reset(cadenceEvery)
	for i := int64(0); i < 400; i++ { // 6 ms checks on a 6.25 ms game: no headroom
		m.frame(i*1000/160, 6000)
	}
	if m.held() {
		t.Fatalf("6 ms checks can't keep up with a 160 fps game: %s", m.String())
	}
	var g cadenceGate
	g.reset(cadenceEvery, 0)
	for i := int64(0); i < 50; i++ {
		if !g.take(i) { // even frames 1 ms apart
			t.Fatal("every frame: the gate takes them all")
		}
	}
}

// As live: a frame showing the same picture as the last one looked at
// takes no slot, so the new picture later in that slot is still looked at.
func TestReplaySameFrameTakesNoSlot(t *testing.T) {
	w, h := 8, 6
	a, b := make([]byte, w*h), make([]byte, w*h)
	b[0] = 200
	// 240 fps slots are ~4.17 ms: frame 1 (same as 0) and frame 2 (new) share slot 1
	fr := []clipFrame{{t: 0, pix: a}, {t: 5, pix: a}, {t: 7, pix: b}}
	s := DefaultConfig().Settings
	s.CadenceFps = 240
	r := runReplay("x", w, h, 0, fr, ReplaySettings{S: s, MinSpecks: s.MinSpecks})
	if r.frames[2].cad {
		t.Fatal("the new picture was skipped for the cadence after a same-picture frame")
	}
	if !r.frames[1].same || r.frames[1].cad {
		t.Fatalf("same-picture frame: %+v", r.frames[1])
	}
	if th := thinFrames(fr, 240, 0); len(th) != 2 || th[1].t != 7 {
		t.Fatalf("thinned: %d frames", len(th))
	}
}

// A PC too slow for the game misses frames: Windows hands over the newest
// picture with the count of screen frames that went by (acc). The gaps
// between checked frames then look long, but the game's own gap is short.
func TestEveryFrameCountsMissedFrames(t *testing.T) {
	var s sampleSession // 200 fps game (5 ms), 6 ms checks: every other frame missed
	s.start(0)
	for i := int64(0); i < 600; i++ {
		s.frameN(i*10, 6000, 2, nil, false)
	}
	if st := s.status(6000); st.Cadence == cadenceEvery || st.GapUs > 5100 {
		t.Fatalf("missed frames hidden: %+v", st)
	}
	var m railsMonitor
	m.reset(cadenceEvery)
	for i := int64(0); i < 300; i++ {
		m.frameN(i*10, 6000, 2)
	}
	if m.held() {
		t.Fatalf("every frame held while half the frames are missed: %s", m.String())
	}
	m.reset(cadenceEvery) // the game went above the 240 cap after tuning (300 fps, 2 ms checks)
	for i := int64(0); i < 900; i++ {
		m.frameN(i*10/3, 2000, 1)
	}
	if m.held() {
		t.Fatalf("every frame held above the 240 fps cap: %s", m.String())
	}
	var g sampleSession // 237 fps (4.2 ms gaps, ms clock): still every frame
	g.start(0)
	for i := int64(0); i < 1200; i++ {
		g.frameN(i*1000/237, 2000, 1, nil, false)
	}
	if st := g.status(6000); st.Cadence != cadenceEvery {
		t.Fatalf("237 fps game, 2 ms checks: %+v", st)
	}
}
