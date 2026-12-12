package main

// The "nothing changed" check for speed work: every frame's numbers, new
// shards, detection and start, on every clip, with the default settings
// (Hollow's) and Swatch custom's, hashed per clip and profile. Write the
// golden file once from a known build (SPAWN_GOLDEN_WRITE=1), then every
// later build must give the same hashes.
//   SPAWN_CLIPS=dir SPAWN_GOLDEN=file go test -run TestGoldenFrames

import (
	"bufio"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func goldenHash(r *replay) string {
	h := sha256.New()
	var b [8]byte
	put := func(v int64) {
		binary.LittleEndian.PutUint64(b[:], uint64(v))
		h.Write(b[:])
	}
	put(int64(r.fired))
	put(int64(r.start))
	for _, f := range r.frames {
		x := f.res
		for _, v := range []int{x.Pixels, x.Cells, x.Blobs, x.Clump, x.Rise, x.TotalRise, x.Motion, x.ShiftX, x.ShiftY, x.Mean, x.Parallax, x.Streak} {
			put(int64(v))
		}
		put(x.OnsetMs)
		if x.Triggered {
			put(1)
		}
		if f.fired {
			put(2)
		}
		if f.same {
			put(3)
		}
		h.Write([]byte(x.Suppressed))
		put(int64(len(f.flags)))
		for _, p := range f.flags {
			put(int64(p))
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)[:12])
}

func goldenProfiles() map[string]Settings {
	c := DefaultConfig()
	c.LoadSwatch(filepath.Join(os.TempDir(), "spawndetector-none", "detector_swatch.ini"))
	return map[string]Settings{"default": c.Settings, "swatch": c.SwatchSet}
}

func goldenLines(t *testing.T, dir string) []string {
	names, _ := filepath.Glob(filepath.Join(dir, "*.sdclip"))
	sort.Strings(names)
	var out []string
	cfg := DefaultConfig()
	for _, n := range names {
		w, h, ti, fr, err := readClip(n)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{"default", "swatch"} {
			s := goldenProfiles()[p]
			r := runReplay(filepath.Base(n), w, h, min(ti, len(fr)-1), fr, ReplaySettings{S: s, MinSpecks: s.MinSpecks, RearmMs: cfg.RearmMs})
			out = append(out, fmt.Sprintf("%s %s %s", filepath.Base(n), p, goldenHash(r)))
		}
	}
	return out
}

func TestGoldenFrames(t *testing.T) {
	dir, gold := os.Getenv("SPAWN_CLIPS"), os.Getenv("SPAWN_GOLDEN")
	if dir == "" || gold == "" {
		t.Skip("set SPAWN_CLIPS and SPAWN_GOLDEN")
	}
	lines := goldenLines(t, dir)
	if os.Getenv("SPAWN_GOLDEN_WRITE") == "1" {
		if err := os.WriteFile(gold, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %d lines", len(lines))
		return
	}
	f, err := os.Open(gold)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	want := map[string]bool{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		want[sc.Text()] = true
	}
	bad := 0
	for _, l := range lines {
		if !want[l] {
			bad++
			t.Errorf("differs: %s", l)
		}
	}
	if len(want) != len(lines) {
		t.Errorf("%d lines, golden has %d", len(lines), len(want))
	}
	t.Logf("%d clip x profile results checked, %d differ", len(lines), bad)
}

// The hash sees a single shard pixel moving.
func TestGoldenHashSensitive(t *testing.T) {
	r := &replay{fired: 1, start: 0, frames: []replayFrame{{t: 0}, {t: 5, flags: []uint32{10}}}}
	a := goldenHash(r)
	r.frames[1].flags[0] = 11
	if goldenHash(r) == a {
		t.Fatal("hash missed a moved shard pixel")
	}
}
