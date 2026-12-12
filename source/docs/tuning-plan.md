# Tuning tab build plan (v4.6)

Spec: "Tuning tab: same detection on every setup" (Claude Doc, approved by Hollow Dec 11 2026).
Base: SpawnDetector_v4.5_tuning.zip. Clip set: /home/user/clips/every (36 clips).
Global constraints:
- detector.ini (1440p default) and 1080p detection byte-identical (full sweep vs base).
- Swatch custom (detector_swatch.ini) byte-identical (full sweep vs base).
- Everything new is behind the Tuned profile (detector_tuned.ini, `tuned = 1`).
- Pure logic in OS-neutral files with tests; Windows glue thin.

## Task 1 - Rails cadence gate (rails.go)
Settings.CadenceFps (0 = off). cadenceGate.take(tMs, phase): process a frame only when it
falls in a new slot floor((t*fps+phase)/1000). Used by the live loop (skipped frames are
not loaded, processed or recorded) and by runReplay, so live and replay pick the same frames.
Tests: gate picks one frame per slot, deterministic; CadenceFps=0 picks every frame;
replay of a clip at cadence equals replay of the pre-thinned clip.

## Task 2 - Tuned profile (tuned.go)
detector_tuned.ini: Swatch detection values + cadence_fps, start_offset_ms, tune curve,
state (version, pack, verified, drift refs, correction state). `tuned = 1` in detector.ini;
DetSettings precedence tuned > swatch > default. Watch area locked to the default fractions
(centred 16:9 part on other aspect ratios). Tests: load/save round trip, precedence,
locked ROI maths for 16:9 / 21:9 / 16:10.

## Task 3 - Clip pack (pack.go + harness tool)
pack/ folder: the clips + pack.json (per clip: real/false, true start ms when known, baseline
results per arming from the shipping Swatch engine natively). simulate(clip, cadence, phase,
arming, curve) = cadence-thinned real frames (never blended), user brightness applied
by the inverse curve, then matched by the curve's LUT. Score per run: false fire, miss,
start error in frames (early bad; late > 1 frame bad), each compared to baseline.

## Task 4 - Tuner (tuner.go)
Evaluate current settings on the whole pack under the user's conditions. Symptoms of failing
runs pick parameters (max_turn, min_thickness/speck_contrast, confirm_ms, min_cloud_share);
score whole combinations of tested values (lexicographic: false fires, misses, start errors),
keep the best; max 2 rounds; progress callback (runs done/total, ETA). Deterministic.

## Task 5 - In-game sample (sample.go + windows glue)
Pure: from timestamps + frames -> real fps, cadence choice (240/144/120 with headroom from
processing time), frame-gen hint from timing, view match (Calibrate) progress, right screen
(not black, changing). PresentMon CSV parser (FrameType, MsBetweenPresents). Windows:
hotkey key_tune (F10), overlay bars, PresentMon run (runas), HDR from DXGI colour space.

## Task 6 - Health stamp (stamp.go)
Sidecar <clip>.json written after each tuned-profile clip: rails held (cadence, fps,
frame gen, HDR, curve), real/likely false (shards after the trigger), player-caused checks
(armed late, turning at start, clump at edge, small spawn), plain-language lines with a
kind: on you / quick re-check / on the detector.

## Task 7 - Tuned state machine (tunestate.go)
Start correction (median of last clean clips, half-frame deadband, max 2 frames, >=3 agree,
freeze after 2 reversals, live-only offset), Verified (3 clean, or 10 with notes), drift
watch (matched-view brightness, fps; persistent across sessions; stop after same result
twice), quick re-check vs full re-tune, update re-check (app + pack version). Every user fix
max 2 tries.

## Task 8 - Windows UI
Tuning tab: Start tuning (45 min note, progress bar), Quick re-check, Reset to tuned, status
lines; detection settings locked while tuned; clip viewer shows the stamp.

## Task 9 - Verification and ship
Full sweep vs base (default, Swatch, 1080p identical); tuned profile sweep; go test; Windows
cross-compile; zip with README section; pack zip.
