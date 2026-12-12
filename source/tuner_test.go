package main

import "testing"

// fakeEval scores settings by how far a few of them are from a hidden best.
func fakeEval(best map[string]int) func(Settings) PackEval {
	return func(s Settings) PackEval {
		var e PackEval
		if s.MaxTurn != best["max_turn"] {
			e.FalseFires = abs(s.MaxTurn-best["max_turn"]) / 4
		}
		if s.ConfirmMs != best["confirm_ms"] {
			e.Misses = 1
		}
		return e
	}
}

func TestTunerFindsBest(t *testing.T) {
	base := DefaultConfig()
	base.LoadSwatch("/nonexistent/detector_swatch.ini")
	s := base.SwatchSet // max_turn 28, confirm_ms 25
	ev := fakeEval(map[string]int{"max_turn": 24, "confirm_ms": 34})
	var steps int
	res := tuneSearch(s, ev, func(TuneProgress) { steps++ })
	if res.Best.MaxTurn != 24 || res.Best.ConfirmMs != 34 || !res.Eval.Done() {
		t.Fatalf("best %d/%d eval %+v", res.Best.MaxTurn, res.Best.ConfirmMs, res.Eval)
	}
	if steps == 0 || res.Evals > tuneMaxEvals {
		t.Fatalf("steps %d evals %d", steps, res.Evals)
	}
}

func TestTunerStopsWhenBaseIsDone(t *testing.T) {
	base := DefaultConfig()
	base.LoadSwatch("/nonexistent/detector_swatch.ini")
	n := 0
	res := tuneSearch(base.SwatchSet, func(Settings) PackEval { n++; return PackEval{} }, nil)
	if n != 1 || res.Evals != 1 || res.Best.MaxTurn != base.SwatchSet.MaxTurn {
		t.Fatalf("a passing base needs one evaluation, got %d", n)
	}
}

func TestTunerKeepsBaseWhenNothingHelps(t *testing.T) {
	base := DefaultConfig()
	base.LoadSwatch("/nonexistent/detector_swatch.ini")
	res := tuneSearch(base.SwatchSet, func(Settings) PackEval { return PackEval{BadStarts: 3} }, nil)
	if res.Best != base.SwatchSet {
		t.Fatal("no candidate better than the base: keep the base")
	}
	if res.Evals > tuneMaxEvals {
		t.Fatalf("%d evaluations", res.Evals)
	}
}

func TestTunerOnlyTestedValues(t *testing.T) {
	for _, p := range tuneParams {
		for _, v := range p.values {
			if v <= 0 {
				t.Fatalf("%s: %d", p.key, v)
			}
		}
	}
}
