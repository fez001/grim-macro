package main

// Building the clip pack's pack.json on the reference setup (the harness,
// not the app):
//
//	SPAWN_CLIPS=<clips> PACK_OUT=<dir> go test -run TestBuildPack -timeout 0
//
// Every clip is replayed natively (as recorded) with the shipping Swatch
// custom settings at each arming point; the right answers come from the
// frame-by-frame checks in packLabels (else the reference's own start).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// packLabels: clips checked frame by frame (ms from the saved frame).
// "false" = no spawn in the clip (any detection is false).
var packLabels = map[string]any{
	"0001_222335": -60, "0002_223959": -117, "0005_224901": -131, "0007_213538": -127, "up_38b1a92b": -127,
	"0006_232548": -54, "0008_232818": -139, "0009_234418": -80, "0001_215506": -41, "0002_215755": -61,
	"0003_222257": -98, "0009_015051": -84, "0011_015422": -59, "0001_021158": -95, "0002_021449": -41,
	"up_6c7ba95d": -154, "up_367af015": -92, "up_d76135f4": -85,
	"up_adc0ef58": 486, // 0009_031621: a teammate jumps through at the saved frame; the real spawn comes later
	"up_213fabcc": -40, // 0008_031501 (the reference starts 3 frames early: edge-line specks)
	"0003_224736": "false", "0010_234648": "false", "0004_222427": "false",
}

func TestBuildPack(t *testing.T) {
	dir, out := os.Getenv("SPAWN_CLIPS"), os.Getenv("PACK_OUT")
	if dir == "" || out == "" {
		t.Skip("set SPAWN_CLIPS and PACK_OUT")
	}
	cfg := DefaultConfig()
	cfg.LoadSwatch("/nonexistent/detector_swatch.ini")
	s := cfg.SwatchSet
	names, _ := filepath.Glob(filepath.Join(dir, "*.sdclip"))
	sort.Strings(names)
	p := Pack{Version: "1"}
	for _, path := range names {
		base := filepath.Base(path)
		key := strings.TrimSuffix(strings.TrimPrefix(base, "spawn_"), ".sdclip")
		_, _, ti, fr, err := readClip(path)
		if err != nil {
			t.Fatal(err)
		}
		c := PackClip{Name: base, Kind: "real", Expect: map[string]bool{}, AllowFalse: map[string]bool{}, FPS: medianFPS(fr)}
		lab, has := packLabels[key]
		if lab == "false" {
			c.Kind = "false"
		}
		// the reference's own runs
		type ref struct {
			arm  string
			o    RunOutcome
			look []int64
		}
		var refs []ref
		for _, a := range packArms {
			k, ok := armIndex(fr, ti, a.Ms)
			if !ok {
				continue
			}
			w, h, _, fr2, _ := readClip(path)
			r := runReplay(base, w, h, ti-k, fr2[k:], ReplaySettings{S: s, MinSpecks: s.MinSpecks, RearmMs: cfg.RearmMs})
			var o RunOutcome
			if r.fired >= 0 {
				o = RunOutcome{Fired: true, DetMs: r.frames[r.fired].t, StartMs: r.frames[r.start].t}
			}
			refs = append(refs, ref{a.Name, o, lookedTimes(fr[k:], 0, 0, fr[ti].t)})
		}
		if c.Kind == "real" {
			if v, ok := lab.(int); has && ok {
				c.TrueStartMs, c.StartKnown = int64(v), true
			} else {
				for _, r := range refs { // the reference's start when armed long before
					if r.o.Fired {
						c.TrueStartMs = r.o.StartMs
						break
					}
				}
			}
			for _, r := range refs {
				if !r.o.Fired {
					continue
				}
				if r.o.DetMs < c.TrueStartMs {
					c.AllowFalse[r.arm] = true
					continue
				}
				c.Expect[r.arm] = true
				if d := c.TrueStartMs - r.o.StartMs; d > c.AllowEarlyMs {
					c.AllowEarlyMs = d
				}
				if sc := scoreRun(c, r.look, r.o, true); sc.StartErr > 1 {
					if d := r.o.StartMs - c.TrueStartMs; d > c.AllowLateMs {
						c.AllowLateMs = d
					}
				}
			}
		} else {
			for _, r := range refs {
				if r.o.Fired {
					c.AllowFalse[r.arm] = true
				}
			}
		}
		t.Logf("%-22s %-5s start %5d known %-5v early %3d late %3d expect %v allowFalse %v fps %.0f", key, c.Kind, c.TrueStartMs, c.StartKnown, c.AllowEarlyMs, c.AllowLateMs, c.Expect, c.AllowFalse, c.FPS)
		p.Clips = append(p.Clips, c)
	}
	b, _ := json.MarshalIndent(p, "", " ")
	os.MkdirAll(out, 0755)
	if err := os.WriteFile(filepath.Join(out, "pack.json"), b, 0644); err != nil {
		t.Fatal(err)
	}
}
