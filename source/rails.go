package main

import "fmt"

var fmtf = fmt.Sprintf

// The rails (Tuned profile only): the detector looks at frames on a fixed
// cadence - at most one frame per 1/fps of a second, in fixed time slots -
// instead of whichever frames the PC happens to get round to. The live loop
// and every replay of a clip use the same gate on the same frame times, so
// they look at the same frames, and a replay on the clip pack shows how the
// detector behaves live on this PC. Off (fps 0) for detector.ini, Swatch
// custom and 1080p: they look at every frame, exactly as before.

// cadenceEvery is the rails' cadence that takes every frame the game draws
// (the PC keeps up with the game's own frame rate): stored as cadence_fps =
// -1. The gate then takes every frame, as a replay at native rate does, and
// the monitor checks the processing against the game's frame gap.
const cadenceEvery = -1

// cadenceCapGapUs: every frame only for a game drawing at most 240 fps.
const cadenceCapGapUs = 1000000 / 240

// medianGapUs is the median of frame gaps given in ms, in us.
func medianGapUs(dtsMs []int64) int64 {
	if len(dtsMs) == 0 {
		return 0
	}
	p := append([]int64(nil), dtsMs...)
	sortInt64(p)
	return p[len(p)/2] * 1000
}

// cadencePhases is how many slot phases the pack is replayed at: a third of
// a slot apart, like the different moments a real run's clock can start.
const cadencePhases = 3

// cadenceGate picks the frames on the cadence.
type cadenceGate struct {
	fps, phase int
	last       int64 // slot of the last frame taken
	started    bool
}

// reset sets the cadence (fps 0 = off: every frame) and the phase (0 up to
// cadencePhases-1), and forgets the last frame.
func (g *cadenceGate) reset(fps, phase int) {
	*g = cadenceGate{fps: fps, phase: phase}
}

// slot is the time slot of a frame at tMs.
func (g *cadenceGate) slot(tMs int64) int64 {
	n := tMs*int64(g.fps)*cadencePhases + int64(g.phase)*1000
	d := int64(1000 * cadencePhases)
	if n < 0 {
		return -((-n + d - 1) / d)
	}
	return n / d
}

// take reports whether the frame at tMs is looked at: the first frame of each
// new slot. Frames are taken in time order.
func (g *cadenceGate) take(tMs int64) bool {
	if g.fps <= 0 {
		return true
	}
	s := g.slot(tMs)
	if g.started && s <= g.last {
		return false
	}
	g.started, g.last = true, s
	return true
}

// thinFrames is the frames a cadence gate at fps (and phase) takes.
func thinFrames(fr []clipFrame, fps, phase int) []clipFrame {
	if fps <= 0 {
		return fr
	}
	var g cadenceGate
	g.reset(fps, phase)
	out := make([]clipFrame, 0, len(fr))
	var prev []byte
	for _, f := range fr {
		// (as live: same-picture frames are dropped before the cadence)
		if prev != nil && string(f.pix) == string(prev) {
			continue
		}
		if g.take(f.t) {
			out = append(out, f)
			prev = f.pix
		}
	}
	return out
}

// railsMonitor tells whether the rails hold live: frames arrive at the
// cadence (real fps at least about the cadence) and each is processed well
// within one slot, over the last 2 seconds.
type railsMonitor struct {
	fps   int
	times []int64 // ms of frames taken
	proc  []int64 // their processing time, us
	acc   []int64 // screen frames each covers (1, more if some were missed)
}

const railsWindowMs = 2000

func (m *railsMonitor) reset(fps int) { *m = railsMonitor{fps: fps} }

// frame records a frame the gate took at tMs, processed in procUs.
func (m *railsMonitor) frame(tMs, procUs int64) { m.frameN(tMs, procUs, 1) }

// frameN: as frame, for a frame that covers acc screen frames (the ones
// that went by unchecked since the last checked frame, plus itself).
func (m *railsMonitor) frameN(tMs, procUs int64, acc int) {
	m.times = append(m.times, tMs)
	m.proc = append(m.proc, procUs)
	m.acc = append(m.acc, int64(max(acc, 1)))
	k := 0
	for k < len(m.times) && tMs-m.times[k] > railsWindowMs {
		k++
	}
	m.times, m.proc, m.acc = m.times[k:], m.proc[k:], m.acc[k:]
}

// gameGapUs is the game's own frame gap over the window (us): the time
// span over the game frames in it, counting the ones that went by unchecked.
func gameGapUs(times, acc []int64) int64 {
	n := len(times)
	if n < 2 {
		return 0
	}
	var frames int64
	for _, a := range acc[1:] {
		frames += a
	}
	return (times[n-1] - times[0]) * 1000 / max(frames, 1)
}

// stats: frames per second taken over the window, and the 90th percentile
// processing time (us).
func (m *railsMonitor) stats() (fps float64, p90 int64) {
	n := len(m.times)
	if n < 2 {
		return 0, 0
	}
	span := m.times[n-1] - m.times[0]
	if span > 0 {
		fps = float64(n-1) * 1000 / float64(span)
	}
	p := append([]int64(nil), m.proc...)
	sortInt64(p)
	return fps, p[(len(p)*9)/10]
}

// held: 90% of frames processed within 85% of a slot (headroom for the
// game's own load), so no frame the cadence picks is lost to a busy PC. A
// game drawing fewer frames than the cadence isn't a slip: every frame is
// taken, the way a pack replay takes every frame of a slower clip.
func (m *railsMonitor) held() bool {
	if m.fps == 0 {
		return true
	}
	_, p90 := m.stats()
	if m.fps == cadenceEvery { // the slot is the game's own frame gap
		g := gameGapUs(m.times, m.acc)
		if g == 0 {
			return true
		}
		return g >= cadenceCapGapUs*97/100 && p90 <= g*85/100 // (above the 240 cap: re-check)
	}
	slotUs := int64(1000000 / m.fps)
	return p90 <= slotUs*85/100
}

func (m *railsMonitor) String() string {
	fps, p90 := m.stats()
	return fmtf("%.0f fps, p90 %d us (cadence %s)", fps, p90, cadenceLabel(m.fps))
}

// cadenceLabel is the cadence in words.
func cadenceLabel(fps int) string {
	switch {
	case fps == cadenceEvery:
		return "every frame"
	case fps <= 0:
		return "off"
	}
	return fmtf("%d fps", fps)
}

// cadenceWords is how often the tuned profile checks, for the Tuning tab.
func cadenceWords(fps int) string {
	if fps == cadenceEvery {
		return "every frame the game draws"
	}
	return fmtf("%d frames a second", fps)
}

func sortInt64(a []int64) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}
