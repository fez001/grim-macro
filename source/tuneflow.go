package main

// The Tuning tab's decisions, kept free of Windows calls so they can be
// tested: which key starts the sample, what the sample's result means
// (go on, ask the user to fix something and sample again, or carry on with
// a note once a fix has had its 2 tries), and the live start correction.

import (
	"errors"
	"fmt"
)

var errNoPresentMon = errors.New("PresentMon not found")

// pickTuneKey is the key that starts the in-game sample: F10, or F11 / F12
// when the user's hotkeys or key press already use it.
func pickTuneKey(k Hotkeys, p PressSettings) int {
	used := map[int]bool{p.Key: true}
	for _, h := range hotkeyInfo {
		used[*h.get(&k)] = true
	}
	for _, vk := range []int{0x79, 0x7A, 0x7B} {
		if !used[vk] {
			return vk
		}
	}
	return 0x7B
}

// correctedStart applies the live start correction (tuned profile) to a
// live spawn start (ms before the detection frame), kept within 0-500.
func correctedStart(startedMs int64, offsetMs int) int64 {
	if startedMs <= 0 {
		return startedMs
	}
	return max(0, min(500, startedMs+int64(offsetMs)))
}

// SampleVerdict is what to do after an in-game sample.
type SampleVerdict struct {
	Proceed bool     // run the tuning with Cond
	Retry   bool     // ask the user to fix Lines and press the key again
	Cond    SimCond  // the user's setup for the pack replays
	LowFps  bool     // tuned at 120 though this PC can't hold it
	Lines   []string // what to tell the user
	Note    string   // carried on after a fix ran out of tries: shown with the result
}

func sampleVerdict(st SampleStatus, pm *PresentMonResult, pmErr error, hdr bool, ts *TuneState) SampleVerdict {
	v := SampleVerdict{Cond: SimCond{CadenceFps: st.Cadence, Curve: st.Curve.LUT()}, LowFps: st.LowFps}
	if st.GapUs > 0 { // (the pack is replayed at this game's own frame rate)
		v.Cond.GameFps = int((1000000 + st.GapUs/2) / st.GapUs)
	}
	var notes []string
	// ask: the fix, unless it has had its 2 tries (then carry on with a note)
	ask := func(code, line, note string) bool {
		if ts.Try(code) {
			v.Lines = append(v.Lines, line)
			return true
		}
		notes = append(notes, note)
		return false
	}
	asked := false
	switch st.Screen {
	case screenBlack:
		asked = ask("screen", "The capture saw a black screen: run the game in borderless (not exclusive fullscreen) on the monitor picked at the bottom of the Main tab, then press the key again.", "the capture kept seeing a black screen") || asked
	case screenStill:
		asked = ask("screen", "No new frames came in: run the game in borderless on the monitor picked at the bottom of the Main tab, then press the key again.", "the capture kept stalling") || asked
	}
	if hdr {
		asked = ask("hdr", "HDR is on for this monitor: turn it off (Windows display settings, and HDR in Destiny 2's video settings), then press the key again.", "HDR stayed on") || asked
	}
	if pm != nil && pm.FrameGen {
		asked = ask("fg", fmt.Sprintf("Frame generation is on (the game draws %.0f fps, shows %.0f): turn it off in Destiny 2's video settings and the graphics driver, then press the key again.", pm.AppFps, pm.ShownFps), "frame generation stayed on") || asked
	}
	if !st.ViewDone && st.TimedOut {
		if ask("view", "Couldn't match your view to the reference: stand where you stand for spawns, facing the spawn wall, then press the key again.", "brightness not matched (the view never matched)") {
			asked = true
		} else {
			v.Cond.Curve = nil
		}
	}
	if !st.FpsDone && !asked {
		asked = ask("fps", "The sample stopped before the frame rate was measured: press the key again and stay in game for 10 seconds.", "the frame rate was measured for less than 5 s")
	}
	if pmErr != nil {
		v.Lines = append(v.Lines, "PresentMon wasn't run ("+pmErr.Error()+"), so frame generation couldn't be checked: make sure it's off.")
	}
	if asked {
		v.Retry = true
		return v
	}
	v.Proceed = true
	if len(notes) > 0 {
		v.Note = "Carried on although " + joinAnd(notes) + "."
	}
	if v.LowFps {
		v.Lines = append(v.Lines, "This PC can't check 120 frames a second while the game runs: tuned at 120 anyway (Tuned, low fps).")
	}
	return v
}

func joinAnd(s []string) string {
	switch len(s) {
	case 0:
		return ""
	case 1:
		return s[0]
	}
	out := s[0]
	for _, x := range s[1 : len(s)-1] {
		out += ", " + x
	}
	return out + " and " + s[len(s)-1]
}

// liveStartErr compares a live detection's start (startedMs before the
// detection frame) with the replay of its clip: + = the live start was
// that many ms late. Only when the replay detected on the same frame
// (within one frame of the cadence).
func liveStartErr(startedMs int64, r *replay, cadence int) (int64, bool) {
	if startedMs <= 0 || r == nil || r.fired < 0 || r.start < 0 {
		return 0, false
	}
	var frame int64
	if cadence > 0 {
		frame = int64(1000 / cadence)
	} else { // every frame: the clip's own (median) frame gap
		dts := make([]int64, 0, len(r.frames))
		for i := 1; i < len(r.frames); i++ {
			if d := r.frames[i].t - r.frames[i-1].t; d > 0 {
				dts = append(dts, d)
			}
		}
		frame = max(1000/240, medianGapUs(dts)/1000)
	}
	f := r.frames[r.fired].t
	if f < -frame || f > frame {
		return 0, false
	}
	return (f - r.frames[r.start].t) - startedMs, true
}

// tuneStatusLines is the Tuning tab's state in a few lines.
func tuneStatusLines(ts *TuneState, tunedOn, fileOK bool, key string) []string {
	if ts == nil || !fileOK {
		return []string{"Not tuned yet. Press Start tuning, then " + key + " in game near the spawn area."}
	}
	state := "Tuned"
	switch ts.Verified {
	case "verified":
		state = "Verified in game"
	case "verified_notes":
		state = "Verified in game, with detector notes"
	}
	if ts.LowFps {
		state += " (low fps)"
	}
	var l []string
	if tunedOn {
		l = append(l, fmt.Sprintf("%s: checks %s, watch area locked to the reference's.", state, cadenceWords(ts.Cadence)))
	} else {
		l = append(l, state+", but not in use (tick Use the tuned profile).")
	}
	if ts.Result != "" && ts.Result != "ready" {
		l = append(l, "Clip pack: "+ts.Result+".")
	}
	if ts.Verified == "" {
		l = append(l, fmt.Sprintf("Clean live detections: %d of %d needed to verify (turning, arming late and the like don't count).", ts.Clean, verifyClean))
	}
	if ts.OffsetMs != 0 {
		dir := "earlier"
		if ts.OffsetMs < 0 {
			dir = "later"
		}
		frozen := ""
		if ts.Frozen {
			frozen = " (settled)"
		}
		l = append(l, fmt.Sprintf("Start corrected: live starts counted %d ms %s%s.", abs(ts.OffsetMs), dir, frozen))
	}
	return l
}
