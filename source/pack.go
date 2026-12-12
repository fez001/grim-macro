package main

// The clip pack: Hollow's and Swatch's saved clips (whole, before and after
// each spawn) with what the right answer is for each - a real spawn and the
// frame it really started on, or no spawn at all - and where the reference
// setup itself fires. Tuning replays the whole pack as if the clips had been
// recorded on this PC (the rails' cadence, this setup's brightness) and
// scores the detection settings on it: no false fires, no misses, every
// start exact or at worst one frame late (never early), each judged against
// what the reference setup gets on that clip (pack.json, built by the
// harness on the reference setup).

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
)

// PackClip is one clip of the pack and its right answer.
type PackClip struct {
	Name string `json:"name"` // file name in the pack folder
	Kind string `json:"kind"` // "real" (a spawn) or "false" (no spawn: any detection is a false one)
	// TrueStartMs: the spawn's first frame, ms from the clip's saved frame
	// (checked frame by frame where known, else the reference's own start).
	TrueStartMs int64 `json:"true_start_ms"`
	StartKnown  bool  `json:"start_known"`
	// How far the reference itself is off on this clip (engine limits that
	// aren't tuning's to fix): a run may be this far off too, no further.
	AllowEarlyMs int64 `json:"allow_early_ms"`
	AllowLateMs  int64 `json:"allow_late_ms"`
	// Expect: per arming point, whether the reference fired on the spawn
	// (armed too late for the spawn = not expected; not a miss).
	Expect map[string]bool `json:"expect"`
	// AllowFalse: per arming point, the reference itself fires before the
	// spawn there (an engine limit): not counted against tuning.
	AllowFalse map[string]bool `json:"allow_false,omitempty"`
	FPS        float64         `json:"fps"` // captured frames per second (median)
}

// Pack is pack.json.
type Pack struct {
	Version string     `json:"version"`
	Clips   []PackClip `json:"clips"`
}

// LoadPack reads pack.json in dir.
func LoadPack(dir string) (Pack, error) {
	var p Pack
	b, err := os.ReadFile(filepath.Join(dir, "pack.json"))
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return p, fmt.Errorf("pack.json: %w", err)
	}
	if len(p.Clips) == 0 {
		return p, fmt.Errorf("pack.json lists no clips")
	}
	return p, nil
}

// packArm is an arming point: how long before the clip's saved frame the
// detector was armed (0 = at the clip's first frame).
type packArm struct {
	Name string
	Ms   int64
}

// packArms: armed at the clip's start (long before), 900 ms and 400 ms
// before the saved frame (a normal and a late arm).
var packArms = []packArm{{"a0", 0}, {"a900", 900}, {"a400", 400}}

// armIndex is the first frame of a replay armed ms before the saved frame
// at ti (ms 0: the clip's first frame), and whether the clip goes back far
// enough for that arming point.
func armIndex(fr []clipFrame, ti int, ms int64) (int, bool) {
	if ms == 0 {
		return 0, true
	}
	tt := fr[ti].t
	k := 0
	for k < ti && tt-fr[k].t > ms {
		k++
	}
	return k, tt-fr[k].t >= ms-60 || ms == 400
}

// SimCond is the setup the pack is replayed as.
type SimCond struct {
	CadenceFps int         // the rails' cadence (0: every frame, as recorded)
	GameFps    int         // the game's own frame rate (0: as recorded); the clip is thinned to it first
	Uneven     bool        // the game's frames come unevenly paced (seeded)
	Curve      *[256]uint8 // this setup's brightness match (nil: same as the reference)
}

// RunOutcome is what one replay did.
type RunOutcome struct {
	Fired          bool
	DetMs, StartMs int64 // ms from the saved frame
}

// RunScore is how one replay did against the right answer.
type RunScore struct {
	FalseFire bool // fired on a clip without a spawn, or before the spawn began
	Miss      bool // didn't fire where the reference did
	BadStart  bool // start early, or more than one frame late (beyond the reference's own error)
	StartErr  int  // start minus the true start, in frames looked at (+ = late)
}

// scoreRun scores a replay that looked at frames (ms from the saved frame).
func scoreRun(c PackClip, frames []int64, o RunOutcome, expect bool) RunScore {
	var s RunScore
	if c.Kind == "false" {
		s.FalseFire = o.Fired
		return s
	}
	if !o.Fired {
		s.Miss = expect
		return s
	}
	if o.DetMs < c.TrueStartMs {
		s.FalseFire = true
		return s
	}
	ti, si := len(frames), -1
	for i, t := range frames {
		if t >= c.TrueStartMs && ti == len(frames) {
			ti = i
		}
		if t == o.StartMs {
			si = i
		}
	}
	if si < 0 {
		si = sort.Search(len(frames), func(i int) bool { return frames[i] >= o.StartMs })
	}
	s.StartErr = si - ti
	early := o.StartMs < c.TrueStartMs-c.AllowEarlyMs
	late := s.StartErr > 1 && o.StartMs > c.TrueStartMs+c.AllowLateMs
	s.BadStart = early || late
	return s
}

// PackRun is one replay of the pack.
type PackRun struct {
	Clip  string
	Arm   string
	Phase int
	Out   RunOutcome
	Score RunScore
}

// PackEval is the whole pack's score.
type PackEval struct {
	Runs                          []PackRun
	FalseFires, Misses, BadStarts int
	StartErrSum                   int // sum of |start error| in frames (tie-break)
}

// better reports whether e beats f: fewer false fires first, then fewer
// misses, then fewer bad starts, then closer starts.
func (e PackEval) better(f PackEval) bool {
	if e.FalseFires != f.FalseFires {
		return e.FalseFires < f.FalseFires
	}
	if e.Misses != f.Misses {
		return e.Misses < f.Misses
	}
	if e.BadStarts != f.BadStarts {
		return e.BadStarts < f.BadStarts
	}
	return e.StartErrSum < f.StartErrSum
}

// Done: nothing left that tuning should fix.
func (e PackEval) Done() bool { return e.FalseFires+e.Misses+e.BadStarts == 0 }

// packRunsFor is how many replays evalPack does on one clip (progress).
func packRunsFor(cond SimCond) int {
	if cond.CadenceFps > 0 || cond.GameFps > 0 {
		return len(packArms) * cadencePhases
	}
	return len(packArms)
}

// evalPack replays every clip of p (in dir) as setup cond with settings s,
// on several CPU cores (one is left free). progress, if set, is called after
// each clip with the replays done so far and the total.
func evalPack(p Pack, dir string, cond SimCond, s Settings, rearmMs int, progress func(done, total int)) PackEval {
	s.CadenceFps = cond.CadenceFps
	s.Tune = cond.Curve
	total := len(p.Clips) * packRunsFor(cond)
	runs := make([][]PackRun, len(p.Clips))
	var mu sync.Mutex
	done := 0
	workers := min(max(runtime.NumCPU()-1, 1), 3) // (each clip's frames are big: a few at a time)
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				runs[i] = evalClip(p.Clips[i], dir, cond, s, rearmMs)
				mu.Lock()
				done += packRunsFor(cond)
				if progress != nil {
					progress(done, total)
				}
				mu.Unlock()
			}
		}()
	}
	for i := range p.Clips {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	var ev PackEval
	for _, rs := range runs {
		for _, r := range rs {
			ev.Runs = append(ev.Runs, r)
			if r.Score.FalseFire {
				ev.FalseFires++
			}
			if r.Score.Miss {
				ev.Misses++
			}
			if r.Score.BadStart {
				ev.BadStarts++
			}
			ev.StartErrSum += abs(r.Score.StartErr)
		}
	}
	return ev
}

// evalClip replays one clip at every arming point and cadence phase.
func evalClip(c PackClip, dir string, cond SimCond, s Settings, rearmMs int) []PackRun {
	w, h, ti, frames, err := readClip(filepath.Join(dir, c.Name))
	if err != nil || len(frames) == 0 {
		// a clip that can't be read counts as a miss everywhere it was expected
		var out []PackRun
		for _, a := range packArms {
			out = append(out, PackRun{Clip: c.Name, Arm: a.Name, Score: RunScore{Miss: c.Kind == "real" && c.Expect[a.Name], FalseFire: false}})
		}
		return out
	}
	ti = min(ti, len(frames)-1)
	if cond.Curve != nil {
		// as this setup would have seen it: the reference's greys taken back
		// through this setup's brightness (the detector then matches them)
		inv := inverseLUT(cond.Curve)
		for i := range frames {
			applyLUT(frames[i].pix, inv)
		}
	}
	tt := frames[ti].t
	phases := 1
	if cond.CadenceFps > 0 || cond.GameFps > 0 {
		phases = cadencePhases
	}
	// the frames the game drew, per phase (and the saved frame's index there)
	drawn := make([][]clipFrame, phases)
	dti := make([]int, phases)
	for ph := range drawn {
		drawn[ph], dti[ph] = gameThinAt(frames, ti, cond.GameFps, ph, cond.Uneven)
	}
	var out []PackRun
	for _, a := range packArms {
		if _, ok := armIndex(frames, ti, a.Ms); !ok {
			continue
		}
		var seen [][]int64
		var seenOut []RunOutcome
		for ph := 0; ph < phases; ph++ {
			gfr, gti := drawn[ph], dti[ph]
			k := 0
			if a.Ms > 0 {
				k, _ = armIndex(gfr, gti, a.Ms+(tt-gfr[gti].t))
			}
			fr := gfr[k:]
			looked := lookedTimes(fr, cond.CadenceFps, ph, tt)
			// (a phase that looks at the same frames as an earlier one
			// gives the same result: not replayed again)
			var o RunOutcome
			dup := -1
			for j, sl := range seen {
				if equalInt64(sl, looked) {
					dup = j
				}
			}
			if dup >= 0 {
				o = seenOut[dup]
			} else {
				rs := ReplaySettings{S: s, MinSpecks: s.MinSpecks, RearmMs: rearmMs, Phase: ph}
				r := runReplay(c.Name, w, h, gti-k, fr, rs)
				if r.fired >= 0 { // (times from the clip's saved frame)
					off := gfr[gti].t - tt
					o = RunOutcome{Fired: true, DetMs: r.frames[r.fired].t + off, StartMs: r.frames[r.start].t + off}
				}
				seen, seenOut = append(seen, looked), append(seenOut, o)
			}
			sc := scoreRun(c, looked, o, c.Expect[a.Name])
			if sc.FalseFire && c.AllowFalse[a.Name] {
				sc = RunScore{} // (the reference fires early here too)
			}
			out = append(out, PackRun{Clip: c.Name, Arm: a.Name, Phase: ph, Out: o, Score: sc})
		}
	}
	return out
}

// lookedTimes is the times (ms from the saved frame at tt) of the frames a
// replay at fps/phase looks at (the cadence's; same-picture frames too:
// they're on the timeline the start is counted on).
func lookedTimes(fr []clipFrame, fps, phase int, tt int64) []int64 {
	var g cadenceGate
	g.reset(fps, phase)
	out := make([]int64, 0, len(fr))
	for _, f := range fr {
		if g.take(f.t) {
			out = append(out, f.t-tt)
		}
	}
	return out
}

func equalInt64(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// inverseLUT maps a reference grey back to the grey this setup shows for
// it: for each y, the x whose lut[x] is nearest y (lut is rising).
func inverseLUT(lut *[256]uint8) *[256]uint8 {
	var inv [256]uint8
	x := 0
	for y := 0; y < 256; y++ {
		for x < 255 && int(lut[x+1]) <= y {
			x++
		}
		best := x
		if x < 255 && abs(int(lut[x+1])-y) < abs(int(lut[x])-y) {
			best = x + 1
		}
		inv[y] = uint8(best)
	}
	return &inv
}

// medianFPS is a clip's captured frames per second: 1000 over the median
// time between frames that show a new picture.
func medianFPS(fr []clipFrame) float64 {
	var dts []int64
	for i := 1; i < len(fr); i++ {
		if dt := fr[i].t - fr[i-1].t; dt > 0 && string(fr[i].pix) != string(fr[i-1].pix) {
			dts = append(dts, dt)
		}
	}
	if len(dts) == 0 {
		return 0
	}
	sort.Slice(dts, func(i, j int) bool { return dts[i] < dts[j] })
	return 1000 / float64(dts[len(dts)/2])
}

// gatherPack makes sure every clip pack.json lists is in dir (the "pack"
// folder next to the program). The pack ships in two zips; extracted with
// Windows' "Extract All", the second one usually lands in a folder of its
// own (Downloads\SpawnDetector_v4.8_part2\SpawnDetector v4.8\pack), so pack
// folders near this one - up to two levels above the program's folder, and
// two below those - are looked through, and the pack's files found there
// are moved in. Only files pack.json names (and pack.json itself) are
// moved; anything else stays where it is. It returns the clips still
// missing (none: the pack is complete).
func gatherPack(dir string) (missing []string, err error) {
	near := packCandidates(dir)
	move := func(name string) bool {
		for _, d := range near {
			src := filepath.Join(d, name)
			if fi, err := os.Stat(src); err == nil && fi.Mode().IsRegular() {
				if os.MkdirAll(dir, 0755) != nil {
					return false
				}
				if os.Rename(src, filepath.Join(dir, name)) == nil {
					return true
				}
			}
		}
		return false
	}
	have := func(name string) bool {
		fi, err := os.Stat(filepath.Join(dir, name))
		return err == nil && fi.Mode().IsRegular()
	}
	if !have("pack.json") && !move("pack.json") {
		return nil, fmt.Errorf("no pack.json")
	}
	p, err := LoadPack(dir)
	if err != nil {
		return nil, err
	}
	for _, c := range p.Clips {
		if name := filepath.Base(c.Name); !have(name) && !move(name) {
			missing = append(missing, name)
		}
	}
	return missing, nil
}

// packCandidates: "pack" folders near dir (not dir itself), nearest first.
func packCandidates(dir string) []string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil
	}
	home := filepath.Dir(abs) // the program's folder
	seen := map[string]bool{abs: true}
	var out []string
	for _, root := range []string{home, filepath.Dir(home), filepath.Dir(filepath.Dir(home))} {
		for _, pat := range []string{"pack", "*/pack", "*/*/pack"} {
			m, _ := filepath.Glob(filepath.Join(root, pat))
			sort.Strings(m)
			for _, d := range m {
				if fi, err := os.Stat(d); err == nil && fi.IsDir() && !seen[d] {
					seen[d] = true
					out = append(out, d)
				}
			}
		}
	}
	return out
}
