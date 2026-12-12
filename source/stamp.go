package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The health stamp: after a clip is saved on the Tuned profile, a second
// look at it, with the frames after the detection that the live detector
// never had. It says whether the rails held, whether it looks like a real
// spawn (shards keep forming after the trigger, unlike a teammate or a
// carved edge), and whether the player caused a problem (armed too late,
// turning as it spawned, the spawn at the edge of the watch area, the spawn
// too small to see well). Each finding comes with a plain fix and who it's
// on. These are estimates; Hollow's own frame-by-frame check is the truth.

// stampFeat is what the second look measures.
type stampFeat struct {
	ClumpAt      int   // specks in the densest square at the detection
	GrowMax      int   // most specks in it in the 150 ms after
	SustainPct   int   // % of frames in those 150 ms still showing a spawn's worth of specks
	MotionStart  int   // background change (x10) from the start to the detection, average
	EdgePct      int   // how close the shards' centre is to the watch area's edge (% of the way from the centre, 100 = on it)
	Pixels       int   // shard pixels at the detection
	SeenBeforeMs int64 // how long the detector could see before the start (armed / view settled)
	AfterMs      int64 // how much clip there is after the detection
}

const stampAfterMs = 150

// stampFeatures measures replay r (a clip replayed with settings s).
func stampFeatures(r *replay, s Settings) stampFeat {
	var f stampFeat
	if r.fired < 0 {
		return f
	}
	fire := r.frames[r.fired]
	f.ClumpAt, f.Pixels = fire.res.Clump, fire.res.Pixels
	f.AfterMs = r.frames[len(r.frames)-1].t - fire.t
	n, keep := 0, 0
	for _, x := range r.frames[r.fired+1:] {
		if x.t-fire.t > stampAfterMs {
			break
		}
		if x.same {
			continue
		}
		n++
		f.GrowMax = max(f.GrowMax, x.res.Clump)
		if x.res.Clump >= max(s.MinClump/2, 4) {
			keep++
		}
	}
	if n > 0 {
		f.SustainPct = keep * 100 / n
	}
	m, mn := 0, 0
	for i := r.start; i <= r.fired; i++ {
		if !r.frames[i].same {
			m += r.frames[i].res.Motion
			mn++
		}
	}
	if mn > 0 {
		f.MotionStart = m / mn
	}
	// the shards' centre at the detection
	if len(fire.flags) > 0 && r.w > 0 && r.h > 0 {
		var sx, sy int
		for _, p := range fire.flags {
			sx += int(p) % r.w
			sy += int(p) / r.w
		}
		cx, cy := float64(sx)/float64(len(fire.flags)), float64(sy)/float64(len(fire.flags))
		dx := abs(int(cx)-r.w/2) * 100 / max(r.w/2, 1)
		dy := abs(int(cy)-r.h/2) * 100 / max(r.h/2, 1)
		f.EdgePct = max(dx, dy)
	}
	f.SeenBeforeMs = r.frames[r.start].t - r.frames[0].t
	return f
}

// A finding on the stamp, with who it's on and the fix:
//
//	you      - something the player did; the fix is theirs
//	recheck  - the PC didn't keep up; a quick re-check sorts it
//	detector - the detector itself; Hollow needs the clip
type StampNote struct {
	Kind string `json:"kind"`
	Code string `json:"code"`
	Text string `json:"text"`
	Fix  string `json:"fix"`
}

// Stamp is saved next to the clip (<clip>.json) and shown in the viewer.
type Stamp struct {
	Version   int         `json:"version"`
	Verdict   string      `json:"verdict"` // real, unsure, none (the replay didn't detect)
	RailsHeld bool        `json:"rails_held"`
	Notes     []StampNote `json:"notes,omitempty"`
	Feat      stampFeat   `json:"features"`
}

// The thresholds, from every detection on Hollow's labelled clips (Dec 11):
// a false fire never grew 20+ specks after the detection, and never had
// both less than 11 background motion and 3+ growth. Real detections had
// 625+ ms of view before the start, sat 80% or less of the way to the edge,
// and grew to 17+ specks.
const (
	stampRealGrow    = 20  // growth that means real on its own
	stampStillMotion = 10  // ... or this still, with
	stampStillGrow   = 3   // ... this much growth
	stampMinAfterMs  = 100 // less clip after the detection than this: unsure
	stampLateArmMs   = 300 // armed (or view settled) less than this before the start
	stampTurnMotion  = 15
	stampEdgePct     = 90
	stampSmallSpecks = 20
)

// makeStamp turns the measurements into the verdict and notes.
func makeStamp(f stampFeat, fired, railsHeld bool) Stamp {
	s := Stamp{Version: 1, RailsHeld: railsHeld, Feat: f}
	note := func(kind, code, text, fix string) {
		s.Notes = append(s.Notes, StampNote{kind, code, text, fix})
	}
	if !railsHeld {
		note("recheck", "rails", "Your PC didn't keep the detector's frame rate around this detection, so it may differ from the tuned result.",
			"Close anything heavy in the background, then run Quick re-check on the Tuning tab.")
	}
	if !fired {
		s.Verdict = "none"
		note("detector", "replay", "Replaying this clip didn't detect the spawn the live detector did.",
			"Send this clip to Hollow.")
		return s
	}
	grow := f.GrowMax - f.ClumpAt
	switch {
	case f.AfterMs < stampMinAfterMs:
		s.Verdict = "unsure"
	case grow >= stampRealGrow, f.MotionStart <= stampStillMotion && grow >= stampStillGrow:
		s.Verdict = "real"
	default:
		s.Verdict = "unsure"
	}
	if f.SeenBeforeMs < stampLateArmMs {
		note("you", "armed_late", "You armed (or the view settled) just before the shards showed, so the detector couldn't see the start.",
			"Arm at least half a second before the adds spawn.")
	}
	if f.MotionStart >= stampTurnMotion {
		note("you", "turning", "You were turning while the spawn started, which blurs the shards.",
			"Hold your view still for the spawn.")
	}
	if f.EdgePct >= stampEdgePct {
		note("you", "edge", "The spawn was at the edge of the watch area, so part of it was cut off.",
			"Stand so the spawn is nearer the middle of the box.")
	}
	if f.GrowMax < stampSmallSpecks && f.ClumpAt < stampSmallSpecks {
		note("you", "small", "The spawn looked small (far away or partly hidden).",
			"Stand in the usual spot, with nothing in front of the spawn.")
	}
	return s
}

// stampReplay stamps a replay of a clip.
func stampReplay(r *replay, s Settings, railsHeld bool) Stamp {
	return makeStamp(stampFeatures(r, s), r.fired >= 0, railsHeld)
}

func stampPath(clip string) string {
	return strings.TrimSuffix(clip, filepath.Ext(clip)) + ".json"
}

func writeStamp(clip string, s Stamp) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := stampPath(clip) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, stampPath(clip))
}

func readStamp(clip string) (Stamp, bool) {
	var s Stamp
	b, err := os.ReadFile(stampPath(clip))
	if err != nil || json.Unmarshal(b, &s) != nil {
		return s, false
	}
	return s, true
}

// stampText is the stamp in a few lines, for the clip viewer.
func stampText(s Stamp) string {
	var b strings.Builder
	switch s.Verdict {
	case "real":
		b.WriteString("Health: looks like a real spawn.")
	case "unsure":
		b.WriteString("Health: not sure this is a spawn - worth a look.")
	default:
		b.WriteString("Health: the replay didn't detect.")
	}
	for _, n := range s.Notes {
		who := map[string]string{"you": "On you", "recheck": "Quick re-check", "detector": "On the detector"}[n.Kind]
		fmt.Fprintf(&b, "\n%s: %s %s", who, n.Text, n.Fix)
	}
	return b.String()
}

// stampShort is the stamp on one line (the clip viewer's summary).
func stampShort(s Stamp) string {
	out := map[string]string{"real": "Health: real spawn", "unsure": "Health: not sure it's a spawn", "none": "Health: replay didn't detect"}[s.Verdict]
	for _, n := range s.Notes {
		who := map[string]string{"you": "on you", "recheck": "quick re-check", "detector": "on the detector"}[n.Kind]
		out += " - " + who + ": " + strings.ToLower(strings.TrimSuffix(n.Fix, "."))
	}
	return out
}
