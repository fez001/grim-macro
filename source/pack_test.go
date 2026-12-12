package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"path/filepath"
	"testing"
)

func TestInverseLUTRoundTrip(t *testing.T) {
	c, _ := parseTuneCurve("32:50,64:84,128:140,192:196")
	l := c.LUT()
	if l == nil {
		t.Fatal("curve should give a LUT")
	}
	inv := inverseLUT(l)
	for y := 0; y < 256; y++ {
		back := int(l[inv[y]])
		if abs(back-y) > 2 && y >= int(l[0]) && y <= int(l[255]) {
			t.Fatalf("grey %d -> user %d -> %d", y, inv[y], back)
		}
	}
}

func TestScoreRun(t *testing.T) {
	real := PackClip{Name: "r", Kind: "real", TrueStartMs: -100, AllowEarlyMs: 0, AllowLateMs: 0}
	fals := PackClip{Name: "f", Kind: "false"}
	frames := []int64{-130, -120, -110, -100, -90, -80, -70, 0, 10}
	// exact start
	s := scoreRun(real, frames, RunOutcome{Fired: true, DetMs: 0, StartMs: -100}, true)
	if s.FalseFire || s.Miss || s.BadStart || s.StartErr != 0 {
		t.Fatalf("exact: %+v", s)
	}
	// one frame late is fine
	s = scoreRun(real, frames, RunOutcome{Fired: true, DetMs: 0, StartMs: -90}, true)
	if s.BadStart || s.StartErr != 1 {
		t.Fatalf("1 late: %+v", s)
	}
	// two late is bad
	s = scoreRun(real, frames, RunOutcome{Fired: true, DetMs: 0, StartMs: -80}, true)
	if !s.BadStart {
		t.Fatalf("2 late: %+v", s)
	}
	// early is bad
	s = scoreRun(real, frames, RunOutcome{Fired: true, DetMs: 0, StartMs: -110}, true)
	if !s.BadStart || s.StartErr != -1 {
		t.Fatalf("early: %+v", s)
	}
	// fired before the spawn began: false fire
	s = scoreRun(real, frames, RunOutcome{Fired: true, DetMs: -120, StartMs: -130}, true)
	if !s.FalseFire {
		t.Fatalf("fire before the spawn: %+v", s)
	}
	// no fire where the reference fired: miss
	s = scoreRun(real, frames, RunOutcome{}, true)
	if !s.Miss {
		t.Fatalf("miss: %+v", s)
	}
	// no fire where the reference didn't either (armed too late): fine
	s = scoreRun(real, frames, RunOutcome{}, false)
	if s.Miss {
		t.Fatalf("not expected to fire: %+v", s)
	}
	// any fire on a false clip
	s = scoreRun(fals, frames, RunOutcome{Fired: true, DetMs: 10}, false)
	if !s.FalseFire {
		t.Fatalf("false clip: %+v", s)
	}
}

func TestScoreAllowance(t *testing.T) {
	// the reference itself starts 2 frames early on this clip: allowed, no worse
	c := PackClip{Name: "r", Kind: "real", TrueStartMs: -100, AllowEarlyMs: 20}
	frames := []int64{-130, -120, -110, -100, -90, 0}
	if s := scoreRun(c, frames, RunOutcome{Fired: true, StartMs: -120}, true); s.BadStart {
		t.Fatalf("within the reference's own error: %+v", s)
	}
	if s := scoreRun(c, frames, RunOutcome{Fired: true, StartMs: -130}, true); !s.BadStart {
		t.Fatalf("worse than the reference: %+v", s)
	}
}

func TestPackJSONRoundTrip(t *testing.T) {
	p := Pack{Version: "test", Clips: []PackClip{{Name: "a.sdclip", Kind: "real", TrueStartMs: -60, Expect: map[string]bool{"a0": true}}}}
	dir := t.TempDir()
	b, _ := json.Marshal(p)
	os.WriteFile(filepath.Join(dir, "pack.json"), b, 0644)
	q, err := LoadPack(dir)
	if err != nil || q.Version != "test" || len(q.Clips) != 1 || !q.Clips[0].Expect["a0"] {
		t.Fatalf("%v %+v", err, q)
	}
}

// The pack replayed exactly as the reference ran (no cadence, no curve,
// the shipping Swatch settings) passes every clip (SPAWN_CLIPS with a
// pack.json built by TestBuildPack).
func TestPackReferencePasses(t *testing.T) {
	dir := os.Getenv("SPAWN_PACK")
	if dir == "" {
		t.Skip("set SPAWN_PACK")
	}
	p, err := LoadPack(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.LoadSwatch("/nonexistent/detector_swatch.ini")
	ev := evalPack(p, dir, SimCond{}, cfg.SwatchSet, cfg.RearmMs, nil)
	if ev.FalseFires+ev.Misses+ev.BadStarts != 0 {
		for _, r := range ev.Runs {
			if r.Score.FalseFire || r.Score.Miss || r.Score.BadStart {
				t.Errorf("%s %s ph%d: %+v %+v", r.Clip, r.Arm, r.Phase, r.Out, r.Score)
			}
		}
	}
}

// Rails on, every frame: the pack replays exactly as at native rate.
func TestPackEveryFrameIsNative(t *testing.T) {
	dir := os.Getenv("SPAWN_PACK")
	if dir == "" {
		t.Skip("set SPAWN_PACK")
	}
	p, err := LoadPack(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.LoadSwatch("/nonexistent/detector_swatch.ini")
	a := evalPack(p, dir, SimCond{}, cfg.SwatchSet, cfg.RearmMs, nil)
	b := evalPack(p, dir, SimCond{CadenceFps: cadenceEvery}, cfg.SwatchSet, cfg.RearmMs, nil)
	if fmt.Sprint(a.Runs) != fmt.Sprint(b.Runs) || len(a.Runs) == 0 {
		t.Fatalf("every frame differs from native: %d vs %d runs, false %d/%d miss %d/%d bad %d/%d",
			len(a.Runs), len(b.Runs), a.FalseFires, b.FalseFires, a.Misses, b.Misses, a.BadStarts, b.BadStarts)
	}
}

// packSetAside: clips Hollow set aside (Dec 11); not part of the any-fps bar.
var packSetAside = map[string]bool{"spawn_0004_224737.sdclip": true, "spawn_0008_232818.sdclip": true}

// The bar (any-fps design): the pack passes at every game fps, evenly and
// unevenly paced, rails taking every frame.
func TestPackFpsSweep(t *testing.T) {
	dir := os.Getenv("SPAWN_PACK")
	if dir == "" {
		t.Skip("set SPAWN_PACK")
	}
	p, err := LoadPack(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.LoadSwatch("/nonexistent/detector_swatch.ini")
	rates := []int{60, 80, 100, 120, 144}
	if r := os.Getenv("SWEEP_FPS"); r != "" {
		rates = nil
		for _, f := range strings.Split(r, ",") {
			var v int
			fmt.Sscan(f, &v)
			rates = append(rates, v)
		}
	}
	bad := 0
	for _, fps := range rates {
		for _, un := range []bool{false, true} {
			ev := evalPack(p, dir, SimCond{CadenceFps: cadenceEvery, GameFps: fps, Uneven: un}, cfg.SwatchSet, cfg.RearmMs, nil)
			var f, m, b int
			for _, r := range ev.Runs {
				if packSetAside[r.Clip] {
					continue
				}
				if r.Score.FalseFire || r.Score.Miss || r.Score.BadStart {
					t.Logf("  %d uneven=%v %s %s ph%d %+v %+v", fps, un, r.Clip, r.Arm, r.Phase, r.Out, r.Score)
				}
				if r.Score.FalseFire {
					f++
				}
				if r.Score.Miss {
					m++
				}
				if r.Score.BadStart {
					b++
				}
			}
			t.Logf("fps %d uneven=%v: false %d miss %d badstart %d (runs %d)", fps, un, f, m, b, len(ev.Runs))
			bad += f + m + b
		}
	}
	if bad > 0 {
		t.Errorf("%d failing runs", bad)
	}
}
