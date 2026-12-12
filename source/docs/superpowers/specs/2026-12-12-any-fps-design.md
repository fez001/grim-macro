# Detect the same at any game fps (design)

## Why
Goal (Hollow): every user detects like Hollow's 1440p setup: no false fires, no
misses, start on the true first frame or at most 1 frame late (never early).
Today the tuner replays the clip pack at its recorded rate (~166 fps) when the
rails take every frame, but a user's game may run anywhere up to 240 fps, and
far lower on weaker PCs (D2 is CPU-bound). Thinned to 144 / 120 fps the pack
already fails (3 false / 4 miss / 12 bad starts; 4 / 9 / 11), so tuning can say
"pass" while that user fails live.

## Goals
1. Honest test: the tuner replays the pack at the user's own measured game fps.
2. Engine fix: the whole pack passes at every rate in the test grid, so tuning
   has nothing left to rescue.

## Non-goals (Hollow, Dec 11)
- 1080p: untouched, byte-identical (its start features stay off).
- Frame generation: not covered by the pack; not worked on now.
- Clips 0004_224737 / 0008_232818: still set aside.

## Anti-goals
- Any change to default (detector.ini) or 1080p results.
- Any spawn start moved earlier than its true frame, or a native result made worse.

## Constraints
- Swatch 1440p native results: every pack verdict stays a pass and no start
  moves away from its true frame (golden file shows what changed; each change
  must be an improvement or neutral, listed in the ledger).
- Every test runs on ALL past clips (36 clips + the pack).
- Engine changes gated like the existing start features (Swatch/tuned, 1440p).

## Approaches
- A. Honest test only: true answers, engine unfixed, many PCs "not done".
- **B. Honest test + engine passes at every fps (Hollow's pick).**
- C. Per-fps settings search: tried in v4.6 at 144/120, couldn't reach zero
  (engine limits).

## Design
1. Test grid ("fps sweep"): the pack thinned to 60, 80, 100, 120, 144 fps and
   native, 3 slot phases each, plus a seeded uneven-pacing variant (frames
   dropped at random to the same average fps) because real games don't present
   evenly. Scoring as today (start within the thinned stream's frames).
   Rates above a clip's own fps use its native frames. 166-240 = native
   (no clip is recorded faster).
2. Tuner: SimCond gets the game's measured frame gap; replay = pack thinned to
   min(game fps, cadence). A Quick re-check re-measures it.
3. Engine fix loop, failure by failure, starting from the known ones
   (early-arming false fires on 0005, 0007/38b1a92b, 0001_215506; low-fps
   misses; starts early/late). Logic that counts frames is turned into ms or
   made rate-aware. Each fix: a failing clip test first, then the fps sweep and
   golden/full sweep.
4. Done = fps sweep all-pass (0 false, 0 miss, 0 bad start) at every grid
   rate; default + 1080p byte-identical; Swatch native no worse.

## Left to the builder (my calls, Hollow can correct)
- Floor 60 fps (Hollow: weaker PCs go well below 100).
- Grid steps and the uneven-pacing model.
- If a clip physically can't pass at 60 (e.g. the spawn's first frames fall
  between two looked-at frames), "1 frame late" is judged in the thinned
  stream's frames, as today.
