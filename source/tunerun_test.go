package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestBarFor(t *testing.T) {
	b := barFor(0, 16, 0, 100, 0)
	if b.Frac != 0 || b.Left != 0 || b.Eval != 1 {
		t.Fatalf("start: %+v", b)
	}
	b = barFor(1, 16, 50, 100, 150*time.Second) // 150 of 1600 units in 150 s
	if b.Frac < 0.09 || b.Frac > 0.1 {
		t.Fatalf("frac %v", b.Frac)
	}
	if b.Left < 1440*time.Second || b.Left > 1460*time.Second {
		t.Fatalf("left %v, want ~1450 s", b.Left)
	}
	if !strings.Contains(b.String(), "min left") {
		t.Fatalf("text %q", b.String())
	}
	if barFor(16, 16, 100, 100, time.Minute).Frac != 1 {
		t.Fatal("not full at the end")
	}
}

func TestTuneOutcome(t *testing.T) {
	if tuneOutcome(PackEval{}) != "ready" {
		t.Fatal("clean pack not ready")
	}
	if s := tuneOutcome(PackEval{FalseFires: 1, Misses: 3}); !strings.Contains(s, "1 false fire ") {
		t.Fatalf("%q", s)
	}
	if s := tuneOutcome(PackEval{BadStarts: 2}); !strings.Contains(s, "2 spawn starts") {
		t.Fatalf("%q", s)
	}
}

func TestRunTuningNoPack(t *testing.T) {
	if _, err := runTuning(TuneJob{PackDir: t.TempDir()}, nil); err == nil {
		t.Fatal("no error without a pack")
	}
	if _, err := quickRecheck(TuneJob{PackDir: t.TempDir()}, Settings{}, nil); err == nil {
		t.Fatal("no error without a pack")
	}
}

// The quick re-check of the shipping Swatch values at native clip rate
// passes the pack, and the bar reaches the end.
func TestQuickRecheckPack(t *testing.T) {
	dir := os.Getenv("SPAWN_PACK")
	if dir == "" {
		t.Skip("set SPAWN_PACK")
	}
	cfg := DefaultConfig()
	cfg.LoadSwatch("/nonexistent/detector_swatch.ini")
	var last TuneBar
	e, err := quickRecheck(TuneJob{PackDir: dir, RearmMs: cfg.RearmMs}, cfg.SwatchSet, func(b TuneBar) { last = b })
	if err != nil {
		t.Fatal(err)
	}
	if !e.Done() {
		t.Fatalf("reference values fail the pack: %s", evalSummary(e))
	}
	if last.Frac < 0.999 {
		t.Fatalf("bar ended at %v", last.Frac)
	}
}
