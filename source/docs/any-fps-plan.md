# Any-fps plan
Spec: docs/superpowers/specs/2026-12-12-any-fps-design.md
Global: default + 1080p byte-identical (golden default rows, full sweep 1080);
Swatch native: pack still passes, no start moves away from its true frame.
Clips 0004_224737 and 0008_232818 are set aside (Hollow) and not part of the bar.

## Task 1 - fps sweep
SimCond.GameFps (0 native) + SimCond.Uneven (seeded pacing): the clip is first
thinned to the game's fps (phase as the cadence phase), then the rails cadence
applies. TestPackFpsSweep (env SPAWN_PACK): grid 60,80,100,120,144 even+uneven,
prints per-rate false/miss/bad and fails if any (outside set-aside clips).
Test: TestGameThin* unit tests; sweep baseline recorded in ledger.

## Task 2 - honest tuning
Sample verdict: SimCond.GameFps from the measured game gap (1e6/GapUs, rounded),
0 when >= the clip's fps. Tuned state keeps it; quick re-check re-measures.
Test: TestSampleVerdictGameFps.

## Task 3 - engine fixes (Swatch/tuned 1440p only)
Failure by failure from the sweep. Each: failing clip test at the rate, fix,
sweep + golden. Stop when the sweep passes.

## Task 4 - verify and ship (v4.7)
Golden (default rows identical, Swatch diffs listed), full sweep 1080 identical,
pack native passes, sweep passes, Windows build, README, zip.
