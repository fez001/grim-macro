# Plan: engine keeps up with the game's own fps (approach A)

Spec: Hollow (Dec 11/12): group 1 (frame-rate problems) is the main problem; games run
~100-170 fps (CPU bound, 240 is only a cap). Pack passes when every frame is checked.
Goal: check every frame the game draws, without changing any result ("without losing
spawn start frames"): every frame's Result, flags and start byte-identical on all profiles.

## Task 1 - Golden frames test
golden_test.go TestGoldenFrames (SPAWN_CLIPS, SPAWN_GOLDEN; SPAWN_GOLDEN_WRITE=1 writes):
per clip x profile (default = Hollow's ini values, Swatch built-in), replay from clip start,
sha256 over every frame's Result fields + flags + fired/start. Write from HEAD before changes.

## Task 2 - Parallel pixel work
par.go: a small persistent worker pool (parWorkers = min(NumCPU-1, 3), 1 = serial), parFor(n, fn).
Use it in the elementwise SWAR helpers (minBytes/maxBytes etc.) for big slices, then in
the per-patch / per-row loops that profile as hot, only where writes are disjoint and
reductions are combined in a fixed order. Golden test must stay identical. Benchmark ms/frame.

## Task 3 - Rails: every frame when the PC keeps up
chooseCadence gets the game's real fps: if p90 processing fits 85% of the game's frame time,
cadence = every frame (cadence_fps = 0 meaning "rails on, every frame" via a new value -1?
-> ruling in ledger); pack replays then take every frame (native). railsMonitor checks
p90 against the measured frame gap in that mode.

## Task 4 - Verify and ship
Full sweep identical to base; golden identical; speed before/after; Windows build; zip v4.6.1.
