package main

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

// Processing time per frame on a real clip at the user's box size, split
// into ordinary frames and frames where the extra checks run.
//
//	SCR=<scratch> go test -run TestPerfClip -v
func TestPerfClip(t *testing.T) {
	S := os.Getenv("SCR")
	if S == "" {
		t.Skip()
	}
	w, h, _, frames, err := readClip(filepath.Join(S, "new15/spawn_0004_175457.sdclip"))
	if err != nil {
		t.Fatal(err)
	}
	d := NewDetector(legacyConfig().Settings, w*2, h*2)
	var all, heavy []time.Duration
	for rep := 0; rep < 3; rep++ {
		d.Rebaseline()
		for _, fr := range frames {
			copy(d.lum, fr.pix)
			t0 := time.Now()
			r := d.Process(fr.t + int64(rep)*100000)
			el := time.Since(t0)
			all = append(all, el)
			if r.Blobs >= 10 || r.Parallax > 0 {
				heavy = append(heavy, el)
			}
		}
	}
	q := func(v []time.Duration, p float64) time.Duration {
		if len(v) == 0 {
			return 0
		}
		sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
		return v[min(int(p*float64(len(v))), len(v)-1)]
	}
	t.Logf("area %dx%d: all frames median %v  95%% %v  max %v", w*2, h*2, q(all, .5), q(all, .95), q(all, 1))
	t.Logf("frames with spawn-like specks (%d): median %v  max %v", len(heavy), q(heavy, .5), q(heavy, 1))
}
