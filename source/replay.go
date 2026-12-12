package main

// Replaying a saved clip (.sdclip) in the main window's clip viewer: the
// clip's frames go through a detector with the current settings, armed at
// its first frame, exactly as the detection loop would see them (frames that
// show the same picture as the one before are skipped there too). Each frame
// keeps its numbers and where the new shards were, to step through. No
// Windows calls here, so it's tested on any OS.

import (
	"fmt"
	"path/filepath"
)

// ReplaySettings is what a replay detects with: the detection settings in
// use (scaled to the watched monitor), and the re-arming ones.
type ReplaySettings struct {
	S         Settings
	MinSpecks int
	RearmMs   int
	Phase     int // the rails' slot phase (0 for clips; the pack is replayed at each)
}

type replayFrame struct {
	t     int64    // ms from the frame the clip was saved for (its detection)
	same  bool     // the same picture as the frame before: skipped, like live
	cad   bool     // between two frames of the rails' cadence: skipped, like live
	res   Result   // the detector's numbers (for a skipped frame: the last ones)
	fired bool     // a detection on this frame
	flags []uint32 // where the new shards were: pixel indices (w*y + x)
}

type replay struct {
	name   string
	w, h   int // the frames' size (half the watch area's)
	trig   int // the frame the clip was saved for (its detection when recorded)
	pix    [][]byte
	frames []replayFrame
	fired  int // the first frame the replay detected on (-1 = none)
	start  int // ... and the frame that spawn started on (-1 = none)
	scale  float64
	stamp  string // the health stamp saved with the clip, one line ("": none)
}

// replayClip reads the clip at path and runs it through the detector.
func replayClip(path string, rs ReplaySettings) (*replay, error) {
	w, h, trig, frames, err := readClip(path)
	if err != nil {
		return nil, err
	}
	if len(frames) == 0 || w <= 0 || h <= 0 {
		return nil, fmt.Errorf("the clip has no frames")
	}
	r := runReplay(filepath.Base(path), w, h, min(trig, len(frames)-1), frames, rs)
	if st, ok := readStamp(path); ok {
		r.stamp = stampShort(st)
	}
	return r, nil
}

func runReplay(name string, w, h, trig int, frames []clipFrame, rs ReplaySettings) *replay {
	r := &replay{name: name, w: w, h: h, trig: trig, fired: -1, start: -1, scale: rs.S.Scale}
	if r.scale == 0 {
		r.scale = 1
	}
	d := NewDetector(rs.S, w*2, h*2)
	d.Arm()
	ra := newRearm(rs.RearmMs, rs.MinSpecks)
	t0 := frames[trig].t
	var prev []byte
	var last Result
	var onset int64 = -1
	var gate cadenceGate
	gate.reset(rs.S.CadenceFps, rs.Phase)
	for _, f := range frames {
		rf := replayFrame{t: f.t - t0}
		// As live: a frame showing the same picture as the last one looked
		// at is skipped first (it takes no slot), then the rails' cadence.
		same := prev != nil && string(f.pix) == string(prev)
		if !same && !gate.take(f.t) {
			rf.same, rf.cad, rf.res = true, true, last
			r.pix = append(r.pix, f.pix)
			r.frames = append(r.frames, rf)
			continue
		}
		if same {
			rf.same, rf.res = true, last
		} else {
			copy(d.lum, f.pix)
			rf.res = d.Process(f.t)
			last = rf.res
			for i, v := range d.Flag {
				if v != 0 {
					rf.flags = append(rf.flags, uint32(i))
				}
			}
			rf.fired = ra.step(f.t, rf.res)
			if rf.fired && r.fired < 0 {
				r.fired, onset = len(r.frames), rf.res.OnsetMs
			}
		}
		shown := f.pix
		if rs.S.Tune != nil { // (brightness match: show the picture as the detector saw it)
			shown = make([]byte, len(f.pix))
			copy(shown, f.pix)
			applyLUT(shown, rs.S.Tune)
		}
		prev = f.pix
		r.pix = append(r.pix, shown)
		r.frames = append(r.frames, rf)
	}
	if r.fired >= 0 {
		r.start = r.fired
		if onset > 0 {
			for i := r.fired; i >= 0 && frames[i].t >= onset; i-- {
				r.start = i // (the first frame at or after the onset time)
			}
		}
	}
	return r
}

// summary is one line about the whole clip.
func (r *replay) summary() string {
	s := r.summaryOnly()
	if r.stamp != "" {
		s += " " + r.stamp + "."
	}
	return s
}

func (r *replay) summaryOnly() string {
	s := fmt.Sprintf("%d frames, %d x %d", len(r.frames), r.w*2, r.h*2)
	if r.scale != 1 {
		s += fmt.Sprintf(", sizes x%.4g", r.scale)
	}
	if r.fired < 0 {
		return s + ". Replayed with the current settings: no detection."
	}
	f, st := r.frames[r.fired], r.frames[r.start]
	return s + fmt.Sprintf(". Replayed with the current settings: detected at %+d ms, spawn started at %+d ms (%d ms before).",
		f.t, st.t, f.t-st.t)
}

// frameText is two lines about frame i: where it is, then its numbers.
func (r *replay) frameText(i int) (string, string) {
	f := r.frames[i]
	head := fmt.Sprintf("Frame %d of %d   %+d ms", i+1, len(r.frames), f.t)
	var tags []string
	if i == r.trig {
		tags = append(tags, "saved for this detection")
	}
	if i == r.start {
		tags = append(tags, "SPAWN STARTS")
	}
	if f.fired {
		tags = append(tags, "DETECTED")
	}
	for _, t := range tags {
		head += "   " + t
	}
	if f.cad {
		return head, "Between two frames of the rails' cadence: skipped, as live."
	}
	if f.same {
		return head, "Same picture as the frame before: skipped, as live."
	}
	v := f.res
	nums := fmt.Sprintf("shards %d   clump %d   pixels %d   cells %d   rise %d   streak %d", v.Blobs, v.Clump, v.Pixels, v.Cells, v.Rise, v.Streak)
	if v.Suppressed != "" {
		nums += "   (" + v.Suppressed + ")"
	}
	return head, nums
}

// viewZoom is how many times its size the viewer shows a w x h clip in an
// aw x ah space: as big as fits, rounded down to a whole number from 2x up
// (the pixels stay sharp), but between 1x and 2x as big as fits rather than
// 1x, so a wide clip (a big watch area) isn't shown at half the size a small
// one is. Never more than 1x smaller than fits; below 1x it shrinks to fit.
func viewZoom(aw, ah, w, h int) float64 {
	if w <= 0 || h <= 0 || aw <= 0 || ah <= 0 {
		return 1
	}
	z := min(float64(aw)/float64(w), float64(ah)/float64(h))
	if z >= 2 {
		z = float64(int(z))
	}
	return z
}
