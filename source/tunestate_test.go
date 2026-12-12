package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func cleanStamp() Stamp {
	return makeStamp(stampFeat{ClumpAt: 40, GrowMax: 70, SustainPct: 100, SeenBeforeMs: 1500, AfterMs: 700}, true, true)
}

func TestStartCorrectionNeedsThreeAgreeing(t *testing.T) {
	s := newTuneState(240) // frame 4.17 ms
	for i := 0; i < 2; i++ {
		s.AddClip(cleanStamp(), 8)
	}
	if s.OffsetMs != 0 {
		t.Fatalf("offset after 2 clips: %d", s.OffsetMs)
	}
	s.AddClip(cleanStamp(), 9)
	if s.OffsetMs != 8 {
		t.Fatalf("offset after 3 agreeing clips: %d, want 8", s.OffsetMs)
	}
	// errors measured after the shift start again from zero
	if len(s.StartErrs) != 0 {
		t.Fatalf("errors kept after a shift: %v", s.StartErrs)
	}
}

func TestStartCorrectionDeadbandAndDisagree(t *testing.T) {
	s := newTuneState(240)
	for _, e := range []int64{1, 2, -1, 2} { // within half a frame: nothing
		s.AddClip(cleanStamp(), e)
	}
	if s.OffsetMs != 0 {
		t.Fatalf("deadband: offset %d", s.OffsetMs)
	}
	s = newTuneState(240)
	for _, e := range []int64{8, -8, 8} { // disagree: nothing
		s.AddClip(cleanStamp(), e)
	}
	if s.OffsetMs != 0 {
		t.Fatalf("disagreeing clips moved the offset to %d", s.OffsetMs)
	}
}

func TestStartCorrectionCapAndFreeze(t *testing.T) {
	s := newTuneState(240)
	for i := 0; i < 3; i++ {
		s.AddClip(cleanStamp(), 40) // 10 frames: capped to 2
	}
	if s.OffsetMs != 8 { // 2 frames of 4.17 ms, rounded
		t.Fatalf("cap: offset %d, want 8", s.OffsetMs)
	}
	for i := 0; i < 3; i++ {
		s.AddClip(cleanStamp(), -8) // back
	}
	for i := 0; i < 3; i++ {
		s.AddClip(cleanStamp(), 8) // and forth: 2 reversals
	}
	if !s.Frozen {
		t.Fatalf("not frozen after 2 reversals (offset %d, reversals %d)", s.OffsetMs, s.Reversals)
	}
	was := s.OffsetMs
	for i := 0; i < 3; i++ {
		s.AddClip(cleanStamp(), -8)
	}
	if s.OffsetMs != was {
		t.Fatal("frozen offset moved")
	}
}

func TestPlayerCausedClipsDontCount(t *testing.T) {
	s := newTuneState(240)
	turning := makeStamp(stampFeat{ClumpAt: 40, GrowMax: 70, MotionStart: 30, SeenBeforeMs: 1500, AfterMs: 700}, true, true)
	unsure := makeStamp(stampFeat{ClumpAt: 40, GrowMax: 40, SeenBeforeMs: 1500, AfterMs: 700}, true, true)
	slipped := makeStamp(stampFeat{ClumpAt: 40, GrowMax: 70, SeenBeforeMs: 1500, AfterMs: 700}, true, false)
	for i := 0; i < 3; i++ {
		s.AddClip(turning, 8)
		s.AddClip(unsure, 8)
		s.AddClip(slipped, 8)
	}
	if s.OffsetMs != 0 || s.Clean != 0 {
		t.Fatalf("player/detector clips counted: offset %d clean %d", s.OffsetMs, s.Clean)
	}
	if s.Total != 9 {
		t.Fatalf("total %d", s.Total)
	}
}

func TestVerified(t *testing.T) {
	s := newTuneState(240)
	for i := 0; i < 2; i++ {
		s.AddClip(cleanStamp(), 0)
	}
	if s.Verified != "" {
		t.Fatal("verified after 2")
	}
	s.AddClip(cleanStamp(), 0)
	if s.Verified != "verified" {
		t.Fatalf("after 3 clean: %q", s.Verified)
	}
	s = newTuneState(240)
	turning := makeStamp(stampFeat{ClumpAt: 40, GrowMax: 70, MotionStart: 30, SeenBeforeMs: 1500, AfterMs: 700}, true, true)
	for i := 0; i < 9; i++ {
		s.AddClip(turning, 0)
	}
	if s.Verified != "" {
		t.Fatal("verified with notes before 10")
	}
	s.AddClip(turning, 0)
	if s.Verified != "verified_notes" {
		t.Fatalf("after 10: %q", s.Verified)
	}
}

func TestTriesEndAfterTwo(t *testing.T) {
	s := newTuneState(240)
	if !s.Try("hdr") || !s.Try("hdr") {
		t.Fatal("first two tries refused")
	}
	if s.Try("hdr") {
		t.Fatal("third try allowed")
	}
	if !s.Try("fg") {
		t.Fatal("other fix counted together")
	}
}

func TestDrift(t *testing.T) {
	s := newTuneState(240)
	tuned := tuneCurve{{60, 80}, {120, 130}, {180, 180}}
	s.Curve = tuned.String()
	if s.Drifted(tuneCurve{{60, 84}, {120, 128}, {180, 181}}) {
		t.Fatal("noise called drift")
	}
	if !s.Drifted(tuneCurve{{60, 100}, {120, 140}, {180, 180}}) {
		t.Fatal("20 greys not called drift")
	}
	// nil = matches the reference (identity)
	s.Curve = ""
	if !s.Drifted(tuneCurve{{60, 80}, {120, 130}, {180, 180}}) {
		t.Fatal("drift from identity missed")
	}
	if s.Drifted(nil) {
		t.Fatal("identity vs identity drift")
	}
}

func TestRetuneSameTwiceMutes(t *testing.T) {
	s := newTuneState(240)
	s.RetuneDone("a")
	if s.DriftMuted {
		t.Fatal("muted after one result")
	}
	s.RetuneDone("a")
	if !s.DriftMuted {
		t.Fatal("not muted after the same re-tune result twice")
	}
	s.RetuneDone("b")
	if s.DriftMuted {
		t.Fatal("still muted after a new result")
	}
}

func TestNeedsRecheckAfterUpdate(t *testing.T) {
	s := newTuneState(240)
	s.AppVersion, s.PackVersion = "4.6", "1"
	if s.NeedsRecheck("4.6", "1") {
		t.Fatal("same versions")
	}
	if !s.NeedsRecheck("4.7", "1") || !s.NeedsRecheck("4.6", "2") {
		t.Fatal("update not noticed")
	}
}

func TestTuneStateSaveLoad(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tuning_state.json")
	s := newTuneState(144)
	s.AddClip(cleanStamp(), 7)
	s.Try("hdr")
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	b, err := LoadTuneState(p)
	if err != nil || b.Cadence != 144 || len(b.StartErrs) != 1 || b.Tries["hdr"] != 1 {
		t.Fatalf("round trip: %+v %v", b, err)
	}
	if _, err := LoadTuneState(filepath.Join(t.TempDir(), "none.json")); err == nil {
		t.Fatal("missing file loaded")
	}
}

func TestAddClipNoStart(t *testing.T) {
	s := newTuneState(240)
	for i := 0; i < 3; i++ {
		s.AddClipNoStart(cleanStamp())
	}
	if s.OffsetMs != 0 || len(s.StartErrs) != 0 || s.Verified != "verified" {
		t.Fatalf("%+v", s)
	}
}

func TestDriftHitsNeedTwoInARow(t *testing.T) {
	s := newTuneState(240)
	s.Curve = tuneCurve{{60, 80}, {120, 130}, {180, 180}}.String()
	far := tuneCurve{{60, 110}, {120, 150}, {180, 190}}
	near := tuneCurve{{60, 80}, {120, 130}, {180, 180}}
	if s.ClipBrightness(far) {
		t.Fatal("asked after one clip")
	}
	if s.ClipBrightness(near) || s.DriftHits != 0 {
		t.Fatal("a matching clip didn't reset")
	}
	s.ClipBrightness(far)
	if !s.ClipBrightness(far) {
		t.Fatal("two drifted clips in a row didn't ask")
	}
}

func TestTuneStatusLines(t *testing.T) {
	if l := tuneStatusLines(nil, false, false, "F10"); !strings.Contains(strings.Join(l, " "), "Not tuned") {
		t.Fatalf("%v", l)
	}
	s := newTuneState(144)
	s.Result, s.Clean, s.Total = "ready", 1, 2
	l := strings.Join(tuneStatusLines(s, true, true, "F10"), " ")
	for _, want := range []string{"Tuned", "144", "1 of 3"} {
		if !strings.Contains(l, want) {
			t.Fatalf("%q missing %q", l, want)
		}
	}
	s.Verified, s.OffsetMs = "verified", 4
	l = strings.Join(tuneStatusLines(s, true, true, "F10"), " ")
	if !strings.Contains(l, "Verified in game") || !strings.Contains(l, "4 ms earlier") {
		t.Fatalf("%q", l)
	}
	e := newTuneState(cadenceEvery)
	e.Result = "ready"
	if l := strings.Join(tuneStatusLines(e, true, true, "F10"), " "); !strings.Contains(l, "every frame") {
		t.Fatalf("every frame: %q", l)
	}
	e.GapUs = 6000
	if f := e.frameMs(); f != 6 {
		t.Fatalf("every frame on a 6 ms game: frame %v ms", f)
	}
	s.LowFps = true
	if l = strings.Join(tuneStatusLines(s, true, true, "F10"), " "); !strings.Contains(l, "low fps") {
		t.Fatalf("%q", l)
	}
	if l = strings.Join(tuneStatusLines(s, false, true, "F10"), " "); !strings.Contains(l, "not in use") {
		t.Fatalf("%q", l)
	}
}

// The drift watch asks for a quick re-check at most twice; then it stops.
func TestDriftAsksTwiceThenStops(t *testing.T) {
	s := newTuneState(240)
	s.Curve = tuneCurve{{60, 80}, {120, 130}, {180, 180}}.String()
	far := tuneCurve{{60, 110}, {120, 150}, {180, 190}}
	asks := 0
	for i := 0; i < 20; i++ {
		if s.ClipBrightness(far) {
			asks++
		}
	}
	if asks != 2 || !s.DriftMuted {
		t.Fatalf("asked %d times, muted %v", asks, s.DriftMuted)
	}
}
