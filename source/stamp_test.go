package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func noteKinds(s Stamp) string {
	var k []string
	for _, n := range s.Notes {
		k = append(k, n.Kind+":"+n.Code)
	}
	return strings.Join(k, ",")
}

func TestStampVerdict(t *testing.T) {
	cases := []struct {
		name string
		f    stampFeat
		want string
	}{
		{"growing, still", stampFeat{ClumpAt: 40, GrowMax: 70, SustainPct: 100, SeenBeforeMs: 1500, AfterMs: 700}, "real"},
		{"grows a lot while turning", stampFeat{ClumpAt: 48, GrowMax: 94, MotionStart: 26, SeenBeforeMs: 1500, AfterMs: 700}, "real"},
		{"teammate: small growth, some motion", stampFeat{ClumpAt: 16, GrowMax: 25, MotionStart: 14, SeenBeforeMs: 1800, AfterMs: 700}, "unsure"},
		{"carved edge: shrinks, turning", stampFeat{ClumpAt: 70, GrowMax: 54, MotionStart: 39, SeenBeforeMs: 400, AfterMs: 700}, "unsure"},
		{"no growth, still", stampFeat{ClumpAt: 37, GrowMax: 35, SeenBeforeMs: 1500, AfterMs: 700}, "unsure"},
		{"too little clip after", stampFeat{ClumpAt: 40, GrowMax: 70, SeenBeforeMs: 1500, AfterMs: 60}, "unsure"},
	}
	for _, c := range cases {
		if got := makeStamp(c.f, true, true).Verdict; got != c.want {
			t.Errorf("%s: verdict %q, want %q", c.name, got, c.want)
		}
	}
	if got := makeStamp(stampFeat{}, false, true).Verdict; got != "none" {
		t.Errorf("no fire: verdict %q", got)
	}
}

func TestStampNotes(t *testing.T) {
	base := stampFeat{ClumpAt: 40, GrowMax: 70, SustainPct: 100, SeenBeforeMs: 1500, AfterMs: 700}
	if s := makeStamp(base, true, true); len(s.Notes) != 0 {
		t.Fatalf("clean clip got notes %s", noteKinds(s))
	}
	f := base
	f.SeenBeforeMs = 120
	if k := noteKinds(makeStamp(f, true, true)); k != "you:armed_late" {
		t.Errorf("armed late: %s", k)
	}
	f = base
	f.MotionStart = 25
	if k := noteKinds(makeStamp(f, true, true)); k != "you:turning" {
		t.Errorf("turning: %s", k)
	}
	f = base
	f.EdgePct = 95
	if k := noteKinds(makeStamp(f, true, true)); k != "you:edge" {
		t.Errorf("edge: %s", k)
	}
	f = base
	f.GrowMax, f.ClumpAt = 17, 15
	if k := noteKinds(makeStamp(f, true, true)); k != "you:small" {
		t.Errorf("small: %s", k)
	}
	if k := noteKinds(makeStamp(base, true, false)); k != "recheck:rails" {
		t.Errorf("rails slipped: %s", k)
	}
	if k := noteKinds(makeStamp(stampFeat{}, false, true)); k != "detector:replay" {
		t.Errorf("replay missed: %s", k)
	}
	// every note has a plain fix
	f = base
	f.SeenBeforeMs, f.MotionStart, f.EdgePct = 100, 30, 99
	for _, n := range makeStamp(f, true, false).Notes {
		if n.Text == "" || n.Fix == "" {
			t.Errorf("note %s has no text or fix", n.Code)
		}
	}
}

func TestStampSidecar(t *testing.T) {
	dir := t.TempDir()
	clip := filepath.Join(dir, "spawn_0001_120000.sdclip")
	s := makeStamp(stampFeat{ClumpAt: 40, GrowMax: 70, SeenBeforeMs: 1500, AfterMs: 700}, true, true)
	if err := writeStamp(clip, s); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(stampPath(clip))
	if err != nil {
		t.Fatal(err)
	}
	var back Stamp
	if err := json.Unmarshal(b, &back); err != nil || back.Verdict != "real" {
		t.Fatalf("sidecar %s: %v", b, err)
	}
	got, ok := readStamp(clip)
	if !ok || got.Verdict != "real" {
		t.Fatalf("readStamp: %+v %v", got, ok)
	}
	if _, ok := readStamp(filepath.Join(dir, "missing.sdclip")); ok {
		t.Fatal("missing sidecar read as present")
	}
}

// On the real clips: the stamp never calls a false fire "real", and calls
// most real Swatch detections real.
func TestStampRealClips(t *testing.T) {
	dir := os.Getenv("SPAWN_PACK")
	if dir == "" {
		t.Skip("set SPAWN_PACK")
	}
	p, err := LoadPack(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.LoadSwatch("/nonexistent/detector_swatch.ini")
	s := cfg.SwatchSet
	realN, realOK := 0, 0
	for _, c := range p.Clips {
		w, h, ti, fr, err := readClip(filepath.Join(dir, c.Name))
		if err != nil {
			t.Fatal(err)
		}
		for _, arm := range packArms {
			k, ok := armIndex(fr, ti, arm.Ms)
			if !ok {
				continue
			}
			r := runReplay(c.Name, w, h, ti-k, fr[k:], ReplaySettings{S: s, MinSpecks: s.MinSpecks, RearmMs: cfg.RearmMs})
			if r.fired < 0 {
				continue
			}
			st := stampReplay(r, s, true)
			isReal := c.Kind == "real" && r.frames[r.fired].t >= c.TrueStartMs
			if !isReal && st.Verdict == "real" {
				t.Errorf("%s arm %s: false fire at %d stamped real (%+v)", c.Name, arm.Name, r.frames[r.fired].t, st.Feat)
			}
			if isReal {
				realN++
				if st.Verdict == "real" {
					realOK++
				}
			}
		}
	}
	t.Logf("real detections stamped real: %d of %d", realOK, realN)
	if realN == 0 || realOK*100 < realN*75 {
		t.Errorf("only %d of %d real detections stamped real", realOK, realN)
	}
}

func TestStampShort(t *testing.T) {
	s := cleanStamp()
	if got := stampShort(s); got != "Health: real spawn" {
		t.Fatalf("%q", got)
	}
	f := stampFeat{ClumpAt: 40, GrowMax: 70, MotionStart: 30, SeenBeforeMs: 1500, AfterMs: 700}
	if got := stampShort(makeStamp(f, true, true)); !strings.Contains(got, "on you: hold your view still") {
		t.Fatalf("%q", got)
	}
}

func TestReplayShowsStamp(t *testing.T) {
	dir := t.TempDir()
	clip := filepath.Join(dir, "spawn_0001_120000.sdclip")
	w, h := 8, 6
	fr := make([]clipFrame, 3)
	for i := range fr {
		fr[i] = clipFrame{t: int64(i * 10), pix: make([]byte, w*h)}
	}
	if err := writeClip(clip, w, h, 2, fr); err != nil {
		t.Fatal(err)
	}
	if err := writeStamp(clip, cleanStamp()); err != nil {
		t.Fatal(err)
	}
	r, err := replayClip(clip, ReplaySettings{S: DefaultConfig().Settings})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.summary(), "Health: real spawn") {
		t.Fatalf("summary %q", r.summary())
	}
}
