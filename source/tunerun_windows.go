//go:build windows

package main

// The Tuning tab's "Tune this PC" part: Start tuning (in-game sample, then
// up to about 45 minutes of replaying Hollow's clip pack on this PC),
// Quick re-check (sample + one replay of the pack), Reset to tuned, and
// "Use the tuned profile". Also what the live detections on the tuned
// profile teach it afterwards: each clip's health stamp, the start
// correction, Verified in game, and the drift watch. The decisions are in
// tuneflow.go / tunestate.go; this is the Windows side.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// liveOffset is the start correction to use now (ms).
func liveOffset(fromFile int) int {
	if gLiveOffsetOn.Load() {
		return int(gLiveOffset.Load())
	}
	return fromFile
}

func setLiveOffset(ms int) {
	gLiveOffset.Store(int32(ms))
	gLiveOffsetOn.Store(true)
}

const wmUITuneRun = wmApp + 26 // the sample, a tuning or a clip's stamp has news

// liveDet is what the detection loop knew about a tuned detection when it
// fired, kept until its clip is saved.
type liveDet struct {
	StartedMs int64
	RailsHeld bool
	S         Settings
	RearmMs   int
}

// clipOutcome is a saved tuned clip's second look.
type clipOutcome struct {
	Name     string
	Stamp    Stamp
	ErrMs    int64
	ErrOK    bool
	Bright   tuneCurve
	BrightOK bool
}

const (
	flowIdle = iota
	flowSample
	flowTuning
)

var (
	gClipOut = make(chan clipOutcome, 16)
	gFlowMu  sync.Mutex
	gFlowBar *TuneBar // newest progress (worker -> window)
	gFlowRes *flowResult
	gFlow    = struct {
		phase int
		quick bool // the sample is for a quick re-check
		lines []string
		cond  SimCond
		v     SampleVerdict
		curve tuneCurve
		low   bool
		gapUs int64 // the game's median frame gap in the sample
		start time.Time
	}{}
	gTS *TuneState
	// The live start correction, as last written to detector_tuned.ini:
	// read by the detection loop at each detection, so a new correction
	// needs no settings reload (that would rebuild the detector).
	gLiveOffset   atomic.Int32
	gLiveOffsetOn atomic.Bool
	gLastPost     time.Time
	gPostMu       sync.Mutex
)

type flowResult struct {
	quick bool
	res   TuneResult
	eval  PackEval
	pack  string
	err   error
}

func postTuneRun() {
	if gSetHwnd != 0 {
		procPostMessageW.Call(gSetHwnd, wmUITuneRun, 0, 0)
	}
}

func tuneStatePath() string { return filepath.Join(filepath.Dir(gSetIni), "tuning_state.json") }
func packDir() string       { return filepath.Join(gSetDir, "pack") }

// tuneState is the saved state (a fresh one before the first tuning).
func tuneState() *TuneState {
	if gTS == nil {
		if s, err := LoadTuneState(tuneStatePath()); err == nil {
			gTS = s
		} else {
			gTS = newTuneState(0)
		}
	}
	return gTS
}

func saveTuneState() {
	if err := tuneState().Save(tuneStatePath()); err != nil {
		logf(logBad, "[Tuning] Could not save tuning_state.json: %v", err)
	}
}

// tunedFile reads detector_tuned.ini (ok false: not there or unreadable).
func tunedFile() (Settings, bool) {
	c := DefaultConfig()
	c.LoadTuned(TunedPath(gSetIni))
	return c.TunedSet, c.TunedFound && c.TunedErr == ""
}

// stampClip gives a saved tuned clip its second look (runs off the
// detection thread): replay with the frames after the detection, the
// stamp, the start check against the live start, and the brightness on
// matched views for the drift watch.
func stampClip(path string, info liveDet) {
	defer func() {
		if p := recover(); p != nil {
			logf(logBad, "[Tuning] Couldn't check %s: %v", filepath.Base(path), p)
		}
	}()
	w, h, ti, frames, err := readClip(path)
	if err != nil || len(frames) == 0 {
		return
	}
	s := info.S
	s.CadenceFps = 0 // (the clip only has the frames the rails took)
	r := runReplay(filepath.Base(path), w, h, min(ti, len(frames)-1), frames, ReplaySettings{S: s, MinSpecks: s.MinSpecks, RearmMs: info.RearmMs})
	st := stampReplay(r, s, info.RailsHeld)
	if err := writeStamp(path, st); err != nil {
		logf(logBad, "[Tuning] Could not save the health stamp: %v", err)
	}
	out := clipOutcome{Name: filepath.Base(path), Stamp: st}
	out.ErrMs, out.ErrOK = liveStartErr(info.StartedMs, r, info.S.CadenceFps)
	// brightness on the views that match the reference (drift watch)
	var views [][]byte
	step := max(1, len(frames)/30)
	for i := 0; i < len(frames) && len(views) < 30; i += step {
		views = append(views, frames[i].pix)
	}
	if c := Calibrate(views, w, h); c.Err == "" && c.Frames >= 10 {
		out.Bright, out.BrightOK = curveFrom(c), true
	}
	select {
	case gClipOut <- out:
		postTuneRun()
	default:
	}
}

// tuneKeyName is the key that starts the sample.
func tuneKeyName() string { return KeyName(pickTuneKey(gKeysNow, gPressNow)) }

// startSample asks the detection loop for an in-game sample.
func startSample(quick bool) {
	if gFlow.phase == flowTuning {
		setStatus("Tuning is running: wait for it to finish.", false)
		return
	}
	if gFlow.phase == flowSample { // pressed again: call it off
		gSampleReq.Store(sampleIdle)
		gFlow.phase = flowIdle
		gFlow.lines = []string{"Sample called off."}
		showTuneRun()
		return
	}
	// (the second zip's clips, extracted elsewhere, are found and moved in)
	if missing, err := gatherPack(packDir()); err != nil {
		gFlow.lines = []string{"The clip pack isn't there: extract both zips (part 1 and part 2) into the same folder, so there's one \"pack\" folder next to SpawnDetector.exe, then try again."}
		showTuneRun()
		setStatus("Clip pack not found.", false)
		return
	} else if len(missing) > 0 {
		gFlow.lines = []string{fmt.Sprintf("%d clips of the pack are missing (%s, ...): extract part 2 of the zip into the same folder as part 1, then try again.", len(missing), missing[0])}
		showTuneRun()
		setStatus("Clip pack incomplete.", false)
		return
	}
	if quick {
		if _, ok := tunedFile(); !ok {
			setStatus("Not tuned yet: press Start tuning first.", false)
			return
		}
	}
	tuneState().Tries = map[string]int{} // (each fix gets 2 tries per tuning or re-check)
	key := pickTuneKey(gKeysNow, gPressNow)
	gSampleKey.Store(int32(key))
	gSampleReq.Store(sampleWait)
	gFlow.phase, gFlow.quick = flowSample, quick
	what := "Start tuning"
	if quick {
		what = "Quick re-check"
	}
	gFlow.lines = []string{
		what + ": go in game, stand where you stand for spawns, look at the spawn area and press " + KeyName(key) + ".",
		"Two bars fill on the overlay (about 10 s). A Windows admin prompt may appear once for PresentMon (frame generation check).",
		"Press " + what + " again to call it off.",
	}
	showTuneRun()
	setStatus(what+": press "+KeyName(key)+" in game.", true)
}

// sampleDone takes the finished sample.
func sampleDone(out sampleOutcome) {
	if gFlow.phase != flowSample {
		return
	}
	ts := tuneState()
	v := sampleVerdict(out.St, out.PM, out.PMErr, out.HDR && out.HDROK, ts)
	saveTuneState() // (the tries)
	gFlow.v = v
	lines := append([]string{}, v.Lines...)
	if v.Retry {
		gSampleReq.Store(sampleWait)
		lines = append(lines, "Then press "+tuneKeyName()+" in game again.")
		gFlow.lines = lines
		showTuneRun()
		setStatus("Sample: something to fix first (Tuning tab).", false)
		return
	}
	gFlow.cond, gFlow.curve, gFlow.low, gFlow.gapUs = v.Cond, out.St.Curve, v.LowFps, out.St.GapUs
	if v.Cond.Curve == nil {
		gFlow.curve = nil
	}
	pmLine := "frame generation off"
	if out.PM != nil {
		pmLine = fmt.Sprintf("game at %.0f fps, frame generation off", out.PM.AppFps)
	}
	lines = append(lines, fmt.Sprintf("Sample: %s; this PC checks a frame in %.1f ms (90%%), so it checks %s; brightness: %s.",
		pmLine, float64(out.St.P90Us)/1000, cadenceWords(v.Cond.CadenceFps), curveSummaryOrSame(gFlow.curve)))
	if v.Cond.GameFps > 0 {
		lines = append(lines, fmt.Sprintf("The clip pack is replayed as your game draws it: %d frames a second.", v.Cond.GameFps))
	}
	if v.Note != "" {
		lines = append(lines, v.Note)
	}
	gFlow.phase, gFlow.start = flowTuning, time.Now()
	gFlow.lines = lines
	runFlowJob()
	showTuneRun()
}

func curveSummaryOrSame(c tuneCurve) string {
	if c.LUT() == nil {
		return "the same as the reference"
	}
	return curveSummary(c)
}

// runFlowJob starts the pack replays on other threads.
func runFlowJob() {
	quick := gFlow.quick
	job := TuneJob{PackDir: packDir(), Cond: gFlow.cond, RearmMs: DefaultConfig().RearmMs}
	base := DefaultConfig()
	base.LoadSwatch(filepath.Join(os.TempDir(), "spawndetector-none", "detector_swatch.ini")) // the built-in Swatch custom values
	job.Base = base.SwatchSet
	tuned, _ := tunedFile()
	bar := func(b TuneBar) {
		gFlowMu.Lock()
		gFlowBar = &b
		gFlowMu.Unlock()
		gPostMu.Lock()
		if time.Since(gLastPost) > 500*time.Millisecond {
			gLastPost = time.Now()
			postTuneRun()
		}
		gPostMu.Unlock()
	}
	go func() {
		lowPriority()
		var r flowResult
		r.quick = quick
		defer func() {
			if p := recover(); p != nil {
				r.err = fmt.Errorf("%v", p)
			}
			gFlowMu.Lock()
			gFlowRes = &r
			gFlowMu.Unlock()
			postTuneRun()
		}()
		if p, err := LoadPack(job.PackDir); err == nil {
			r.pack = p.Version
		}
		if quick {
			r.eval, r.err = quickRecheck(job, tuned, bar)
		} else {
			r.res, r.err = runTuning(job, bar)
			r.eval = r.res.Eval
		}
	}()
}

// flowDone takes a finished tuning or quick re-check.
func flowDone(r flowResult) {
	gFlow.phase = flowIdle
	ts := tuneState()
	took := time.Since(gFlow.start).Round(time.Minute)
	if r.err != nil {
		gFlow.lines = append(gFlow.lines, "Stopped: "+r.err.Error())
		showTuneRun()
		setStatus("Tuning stopped (Tuning tab).", false)
		return
	}
	var s Settings
	if r.quick {
		s, _ = tunedFile()
		if !r.eval.Done() {
			gFlow.lines = append(gFlow.lines, "Quick re-check: "+tuneOutcome(r.eval)+". Press Start tuning to tune again (about 45 minutes).")
			showTuneRun()
			setStatus("Quick re-check failed: run Start tuning (Tuning tab).", false)
			return
		}
	} else {
		s = r.res.Best
	}
	s.CadenceFps = gFlow.cond.CadenceFps
	s.TuneOn, s.TuneCurve = gFlow.curve.LUT() != nil, ""
	if s.TuneOn {
		s.TuneCurve = gFlow.curve.String()
	}
	if r.quick {
		s.StartOffsetMs = ts.OffsetMs
	} else {
		s.StartOffsetMs = 0
	}
	if err := SaveTunedSettings(TunedPath(gSetIni), s); err != nil {
		gFlow.lines = append(gFlow.lines, "Could not write detector_tuned.ini: "+err.Error())
		showTuneRun()
		return
	}
	setLiveOffset(s.StartOffsetMs)
	text, _ := os.ReadFile(TunedPath(gSetIni))
	if !r.quick {
		tried := settingsLine(s)
		fresh := newTuneState(0)
		fresh.Tries = ts.Tries
		fresh.LastRetune, fresh.SameRetune = ts.LastRetune, ts.SameRetune
		fresh.RetuneDone(tried)
		gTS, ts = fresh, fresh
	}
	ts.AppVersion, ts.PackVersion = engineVersion, r.pack
	ts.Cadence, ts.LowFps, ts.Curve, ts.GapUs = gFlow.cond.CadenceFps, gFlow.low, s.TuneCurve, gFlow.gapUs
	ts.Result, ts.TunedINI, ts.DriftHits = tuneOutcome(r.eval), string(text), 0
	ts.Tries = map[string]int{} // (a finished tuning starts the fixes' tries again)
	saveTuneState()
	opts := gOptsNow
	opts.Tuned = true
	gRetuned.Store(true)
	err := applySettings(gKeysNow, gPressNow, opts)
	what := "Tuning"
	if r.quick {
		what = "Quick re-check"
	}
	line := fmt.Sprintf("%s done in %s: %s.", what, took, ts.Result)
	if ts.Result != "ready" {
		line += " The tuned profile is in use with the best settings found; what still fails is on the detector, not your setup."
	}
	gFlow.lines = append(gFlow.lines, line)
	if err != nil {
		gFlow.lines = append(gFlow.lines, "Could not write detector.ini: "+err.Error())
	}
	logMsg(logGood, "[Tuning] "+line)
	showTuneRun()
	lockDetection()
	setStatus(what+" done: "+ts.Result+".", ts.Result == "ready")
}

func settingsLine(s Settings) string {
	var p []string
	for _, kv := range settingsKV(s) {
		if kv[0] == "start_offset_ms" || kv[0] == "tune_curve" || kv[0] == "tune_match" || kv[0] == "cadence_fps" {
			continue
		}
		p = append(p, kv[0]+"="+kv[1])
	}
	return strings.Join(p, ",")
}

// clipDone takes a tuned clip's stamp.
func clipDone(c clipOutcome) {
	ts := tuneState()
	if c.ErrOK {
		ts.AddClip(c.Stamp, c.ErrMs)
	} else {
		ts.AddClipNoStart(c.Stamp)
	}
	logMsg(logInfo, "[Tuning] "+c.Name+": "+strings.ReplaceAll(stampText(c.Stamp), "\n", " | "))
	if c.BrightOK && ts.ClipBrightness(c.Bright) {
		logMsg(logWarn, "[Tuning] The brightness has changed since tuning (two clips in a row): run Quick re-check on the Tuning tab.")
		setStatus("Brightness changed since tuning: run Quick re-check (Tuning tab).", false)
	}
	// a new start correction goes into detector_tuned.ini
	if s, ok := tunedFile(); ok && s.StartOffsetMs != ts.OffsetMs {
		s.StartOffsetMs = ts.OffsetMs
		if err := SaveTunedSettings(TunedPath(gSetIni), s); err == nil {
			setLiveOffset(ts.OffsetMs) // (no reload: the detector keeps its history)
			dir := "earlier"
			if ts.OffsetMs < 0 {
				dir = "later"
			}
			logf(logInfo, "[Tuning] Start correction: live starts now counted %d ms %s.", abs(ts.OffsetMs), dir)
		}
	}
	saveTuneState()
	if gPage == pageTune {
		showTuneRun()
	}
}

// tuneRunNews handles wmUITuneRun.
func tuneRunNews() {
	select {
	case out := <-gSampleOut:
		sampleDone(out)
	default:
	}
	for done := false; !done; {
		select {
		case c := <-gClipOut:
			clipDone(c)
		default:
			done = true
		}
	}
	gFlowMu.Lock()
	r, b := gFlowRes, gFlowBar
	gFlowRes, gFlowBar = nil, nil
	gFlowMu.Unlock()
	if r != nil {
		flowDone(*r)
		return
	}
	if b != nil && gFlow.phase == flowTuning {
		showTuneRun(b.String())
	}
}

// showTuneRun fills in the "Tune this PC" part.
func showTuneRun(bar ...string) {
	s, fileOK := tunedFile()
	_ = s
	lines := tuneStatusLines(tuneState(), gOptsNow.Tuned && fileOK, fileOK, tuneKeyName())
	if fileOK && tuneState().NeedsRecheck(engineVersion, packVersionNow()) && gFlow.phase == flowIdle {
		lines = append(lines, "The app or the clip pack changed since tuning: run Quick re-check.")
	}
	if len(gFlow.lines) > 0 {
		lines = append(lines, "")
		lines = append(lines, gFlow.lines...)
	}
	if len(bar) > 0 {
		lines = append(lines, "Tuning (up to about 45 min, detection keeps working): "+bar[0])
	}
	setText(idTuneRun, reportText(lines))
	setCheck(idTunedOn, gOptsNow.Tuned && fileOK)
	enable(idTunedOn, fileOK)
	enable(idTuneReset, fileOK && tuneState().TunedINI != "")
	enable(idTuneQuick, fileOK)
}

func packVersionNow() string {
	if p, err := LoadPack(packDir()); err == nil {
		return p.Version
	}
	return tuneState().PackVersion
}

// lockDetection: while the tuned profile is in use, the detection settings
// on the Main tab can't be changed (Reset to tuned / tuning change them).
func lockDetection() {
	_, ok := tunedFile()
	locked := ok && gOptsNow.Tuned
	for _, id := range []int{idSwatch, idResAuto, idRes1080, idRes1440} {
		enable(id, !locked)
	}
}

func tuneRunCommand(id int) {
	switch id {
	case idTuneStart:
		startSample(false)
	case idTuneQuick:
		startSample(true)
	case idTuneReset:
		ts := tuneState()
		if ts.TunedINI == "" {
			return
		}
		if err := os.WriteFile(TunedPath(gSetIni), []byte(ts.TunedINI), 0644); err != nil {
			setStatus("Could not write detector_tuned.ini: "+err.Error(), false)
			return
		}
		ts.OffsetMs, ts.StartErrs, ts.Reversals, ts.Frozen, ts.LastDir = 0, nil, 0, false, 0
		saveTuneState()
		if s, ok := tunedFile(); ok {
			setLiveOffset(s.StartOffsetMs)
		}
		gRetuned.Store(true)
		applySettings(gKeysNow, gPressNow, gOptsNow)
		showTuneRun()
		setStatus("Tuned profile reset to what tuning found.", true)
	case idTunedOn:
		if _, ok := tunedFile(); !ok {
			setStatus("Not tuned yet: press Start tuning first.", false)
			return
		}
		opts := gOptsNow
		opts.Tuned = !opts.Tuned
		err := applySettings(gKeysNow, gPressNow, opts)
		showTuneRun()
		lockDetection()
		switch {
		case err != nil:
			setStatus("Applied, but could not write detector.ini: "+err.Error(), false)
		case opts.Tuned:
			setStatus("Tuned profile on: detecting with detector_tuned.ini, watch area locked.", true)
		default:
			setStatus("Tuned profile off: back to your own detection settings and watch area.", true)
		}
	}
}
