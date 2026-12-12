package main

// The tuning run itself, as the Tuning tab starts it: the whole pack
// replayed as the user's setup (cadence + brightness curve), settings
// searched by symptom (tuner.go), and a progress bar with time left. The
// quick re-check is one replay of the pack with the settings in use.

import (
	"fmt"
	"time"
)

// TuneJob is one tuning or re-check.
type TuneJob struct {
	PackDir string
	Cond    SimCond
	Base    Settings // where the search starts (the built-in Swatch custom values)
	RearmMs int
}

// TuneBar is the progress bar's state.
type TuneBar struct {
	Frac     float64       // 0-1
	Left     time.Duration // estimated time left (0 = not known yet)
	Round    string        // what's being tried
	Eval     int
	MaxEvals int
}

func (b TuneBar) String() string {
	left := "working out the time left"
	if b.Left > 0 {
		left = fmt.Sprintf("about %d min left", int(b.Left.Minutes()+0.999))
	}
	return fmt.Sprintf("%d%% - replay %d of at most %d - %s - %s", int(b.Frac*100), b.Eval, b.MaxEvals, b.Round, left)
}

// barFor: progress through at most maxEvals whole-pack replays, each of
// total runs; time left from the pace so far (the search may stop early
// once a replay is done, so this is an upper estimate).
func barFor(eval, maxEvals, done, total int, elapsed time.Duration) TuneBar {
	b := TuneBar{Eval: eval + 1, MaxEvals: maxEvals}
	if maxEvals <= 0 || total <= 0 {
		return b
	}
	units := float64(eval*total + done)
	b.Frac = min(units/float64(maxEvals*total), 1)
	if units >= float64(total)/4 && elapsed > 0 {
		perUnit := elapsed.Seconds() / units
		b.Left = time.Duration(perUnit*(float64(maxEvals*total)-units)) * time.Second
	}
	return b
}

// runTuning searches the settings on the pack. bar is called from the
// worker goroutines' side: keep it cheap.
func runTuning(job TuneJob, bar func(TuneBar)) (TuneResult, error) {
	p, err := LoadPack(job.PackDir)
	if err != nil {
		return TuneResult{}, fmt.Errorf("can't read the clip pack: %w", err)
	}
	t0 := time.Now()
	eval, trying := 0, "starting settings"
	res := tuneSearch(job.Base, func(s Settings) PackEval {
		e := evalPack(p, job.PackDir, job.Cond, s, job.RearmMs, func(done, total int) {
			if bar != nil {
				b := barFor(eval, tuneMaxEvals, done, total, time.Since(t0))
				b.Round = trying
				bar(b)
			}
		})
		eval++
		return e
	}, func(pr TuneProgress) { trying = pr.Trying })
	return res, nil
}

// quickRecheck replays the pack once with s (about 2 minutes).
func quickRecheck(job TuneJob, s Settings, bar func(TuneBar)) (PackEval, error) {
	p, err := LoadPack(job.PackDir)
	if err != nil {
		return PackEval{}, fmt.Errorf("can't read the clip pack: %w", err)
	}
	t0 := time.Now()
	return evalPack(p, job.PackDir, job.Cond, s, job.RearmMs, func(done, total int) {
		if bar != nil {
			b := barFor(0, 1, done, total, time.Since(t0))
			b.Round = "quick re-check"
			bar(b)
		}
	}), nil
}

// tuneOutcome is the tab's last line after a tuning or re-check.
func tuneOutcome(e PackEval) string {
	if e.Done() {
		return "ready"
	}
	switch {
	case e.FalseFires > 0:
		return fmt.Sprintf("still failing: %d false fire%s on the clip pack", e.FalseFires, plural(e.FalseFires))
	case e.Misses > 0:
		return fmt.Sprintf("still failing: %d missed spawn%s on the clip pack", e.Misses, plural(e.Misses))
	default:
		return fmt.Sprintf("still failing: %d spawn start%s more than a frame off", e.BadStarts, plural(e.BadStarts))
	}
}
