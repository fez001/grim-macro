package main

// tuning_state.json: what the tuned profile has learned since tuning, kept
// apart from the detection values in detector_tuned.ini. It holds the
// live-only start correction, the Verified counters, the drift watch and
// the "at most 2 tries per fix" counters.

import (
	"encoding/json"
	"math"
	"os"
	"sort"
)

type TuneState struct {
	Version     int    `json:"version"`
	AppVersion  string `json:"app_version"`
	PackVersion string `json:"pack_version"`
	Cadence     int    `json:"cadence_fps"`           // -1: every frame the game draws
	GapUs       int64  `json:"game_gap_us,omitempty"` // the game's median frame gap at tuning (us)
	LowFps      bool   `json:"low_fps,omitempty"`
	Curve       string `json:"curve,omitempty"`  // the brightness curve tuned with ("" = matches Hollow's)
	Result      string `json:"result,omitempty"` // "ready", or what still fails

	// Start correction (live only): ms added to live starts.
	OffsetMs  int     `json:"offset_ms"`
	StartErrs []int64 `json:"start_errs,omitempty"` // clean clips since the last shift: replay start - live start, ms
	LastDir   int     `json:"last_dir,omitempty"`
	Reversals int     `json:"reversals,omitempty"`
	Frozen    bool    `json:"frozen,omitempty"`

	// Verified in game.
	Clean    int    `json:"clean"`
	Total    int    `json:"total"`
	Verified string `json:"verified,omitempty"` // "", verified, verified_notes

	// Drift watch.
	LastRetune string `json:"last_retune,omitempty"` // the settings the last re-tune gave
	SameRetune int    `json:"same_retune,omitempty"`
	DriftMuted bool   `json:"drift_muted,omitempty"`

	DriftHits int `json:"drift_hits,omitempty"` // clips in a row whose brightness drifted

	TunedINI string `json:"tuned_ini,omitempty"` // detector_tuned.ini as tuned (Reset to tuned)

	Tries map[string]int `json:"tries,omitempty"`
}

const (
	startAgree      = 3  // clean clips that must agree
	startMaxFrames  = 2  // largest shift
	startReversals  = 2  // direction changes before freezing
	verifyClean     = 3  // clean detections for Verified
	verifyNotes     = 10 // detections for "Verified with detector notes"
	maxTries        = 2  // per fix asked of the user
	driftGreys      = 10 // brightness shift (greys at any measured level) that counts as drift
	retuneSameLimit = 2  // the same re-tune result this many more times: stop asking
)

func newTuneState(cadence int) *TuneState {
	return &TuneState{Version: 1, Cadence: cadence, Tries: map[string]int{}}
}

func (s *TuneState) frameMs() float64 {
	if s.Cadence == cadenceEvery && s.GapUs > 0 { // (at most a 120 fps frame: the game may run faster later)
		return math.Min(float64(s.GapUs)/1000, 1000.0/120)
	}
	if s.Cadence <= 0 {
		return 1000.0 / 240
	}
	return 1000.0 / float64(s.Cadence)
}

// cleanClip: real, the rails held, and nothing the player did.
func cleanClip(st Stamp) bool {
	if st.Verdict != "real" || !st.RailsHeld {
		return false
	}
	for _, n := range st.Notes {
		if n.Kind == "you" || n.Kind == "recheck" {
			return false
		}
	}
	return true
}

// AddClip takes a live detection's stamp and how late its live start was
// against the whole-clip replay (ms, + = live started too late).
func (s *TuneState) AddClip(st Stamp, errMs int64) {
	if s.count(st) {
		s.learnStart(errMs)
	}
}

// AddClipNoStart counts a detection whose start couldn't be compared.
func (s *TuneState) AddClipNoStart(st Stamp) { s.count(st) }

func (s *TuneState) count(st Stamp) (clean bool) {
	s.Total++
	if clean = cleanClip(st); clean {
		s.Clean++
	}
	defer s.verify()
	return clean
}

func (s *TuneState) verify() {
	switch {
	case s.Clean >= verifyClean:
		s.Verified = "verified"
	case s.Total >= verifyNotes && s.Verified == "":
		s.Verified = "verified_notes"
	}
}

func (s *TuneState) learnStart(errMs int64) {
	if s.Frozen {
		return
	}
	s.StartErrs = append(s.StartErrs, errMs)
	if len(s.StartErrs) > startAgree {
		s.StartErrs = s.StartErrs[len(s.StartErrs)-startAgree:]
	}
	if len(s.StartErrs) < startAgree {
		return
	}
	fr := s.frameMs()
	e := append([]int64(nil), s.StartErrs...)
	sort.Slice(e, func(i, j int) bool { return e[i] < e[j] })
	med := float64(e[len(e)/2])
	for _, x := range e { // all must agree with the median within half a frame
		if math.Abs(float64(x)-med) > fr/2 {
			return
		}
	}
	if math.Abs(med) <= fr/2 {
		return // deadband
	}
	maxMs := int(math.Round(startMaxFrames * fr))
	next := clampI(s.OffsetMs+int(math.Round(med)), -maxMs, maxMs)
	if next == s.OffsetMs {
		return
	}
	dir := 1
	if next < s.OffsetMs {
		dir = -1
	}
	if s.LastDir != 0 && dir != s.LastDir {
		s.Reversals++
	}
	s.LastDir, s.OffsetMs, s.StartErrs = dir, next, nil
	if s.Reversals >= startReversals {
		s.Frozen = true
	}
}

// Try counts one go at a fix asked of the user; false once it has had its
// 2 tries (the app then carries on and labels what remains).
func (s *TuneState) Try(code string) bool {
	if s.Tries == nil {
		s.Tries = map[string]int{}
	}
	if s.Tries[code] >= maxTries {
		return false
	}
	s.Tries[code]++
	return true
}

// Drifted: a brightness measured on matched reference views now (nil =
// matches Hollow's) is more than driftGreys off the one tuned with.
func (s *TuneState) Drifted(now tuneCurve) bool {
	if s.DriftMuted {
		return false
	}
	was, _ := parseTuneCurve(s.Curve)
	at := func(c tuneCurve, L int) int {
		if lut := c.LUT(); lut != nil {
			return int(lut[L])
		}
		return L
	}
	levels := map[int]bool{}
	for _, p := range now {
		levels[p[0]] = true
	}
	for _, p := range was {
		levels[p[0]] = true
	}
	for L := range levels {
		if abs(at(now, L)-at(was, L)) > driftGreys {
			return true
		}
	}
	return false
}

// ClipBrightness takes the brightness measured on a clip's matched views:
// true (ask for a quick re-check) once two clips in a row have drifted.
func (s *TuneState) ClipBrightness(c tuneCurve) bool {
	if !s.Drifted(c) {
		s.DriftHits = 0
		return false
	}
	s.DriftHits++
	if s.DriftHits < 2 {
		return false
	}
	s.DriftHits = 0
	if !s.Try("drift") { // asked twice already: stop asking (no dead ends)
		s.DriftMuted = true
		return false
	}
	if s.Tries["drift"] >= maxTries {
		s.DriftMuted = true // (this is the last time)
	}
	return true
}

// RetuneDone records a re-tune's result (its settings, as text). The same
// result twice in a row: stop asking.
func (s *TuneState) RetuneDone(result string) {
	if result == s.LastRetune {
		s.SameRetune++
	} else {
		s.LastRetune, s.SameRetune = result, 0
	}
	s.DriftMuted = s.SameRetune >= retuneSameLimit-1
}

// NeedsRecheck: the app or the pack changed since tuning.
func (s *TuneState) NeedsRecheck(app, pack string) bool {
	return s.AppVersion != app || s.PackVersion != pack
}

func LoadTuneState(path string) (*TuneState, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	s := &TuneState{}
	if err := json.Unmarshal(b, s); err != nil {
		return nil, err
	}
	if s.Tries == nil {
		s.Tries = map[string]int{}
	}
	return s, nil
}

func (s *TuneState) Save(path string) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", b, 0o644); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}
