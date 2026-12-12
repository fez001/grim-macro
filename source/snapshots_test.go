package main

// Runs the clump measure on the user's real detection snapshots (the red
// pixels are exactly the specks the detector flagged on that frame).
//   SPAWN_SNAP_DIR=<snapshots folder> go test -run Snapshots -v

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// readBMP24 reads the 24-bit bottom-up BMPs written by writeBMP.
func readBMP24(t *testing.T, path string) (bgr []byte, w, h int) {
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	off := int(binary.LittleEndian.Uint32(b[10:]))
	w, h = int(int32(binary.LittleEndian.Uint32(b[18:]))), int(int32(binary.LittleEndian.Uint32(b[22:])))
	row := (w*3 + 3) &^ 3
	bgr = make([]byte, w*h*3)
	for y := 0; y < h; y++ {
		copy(bgr[y*w*3:(y+1)*w*3], b[off+(h-1-y)*row:])
	}
	return
}

// What each snapshot of the first real run shows (sorted file order).
var snapLabels = []string{"cloud", "console", "cloud", "menu", "cloud", "cloud", "menu", "bigshards",
	"cloud", "orbit", "cloud+text", "menu", "cloud", "menu", "menu", "walls", "player", "walls",
	"console", "console", "cloud", "cloud", "bigshards"}

func TestSnapshotsClump(t *testing.T) {
	d0 := os.Getenv("SPAWN_SNAP_DIR")
	if d0 == "" {
		t.Skip("set SPAWN_SNAP_DIR")
	}
	files, _ := filepath.Glob(filepath.Join(d0, "*.bmp"))
	sort.Strings(files)
	if len(files) != len(snapLabels) {
		t.Skipf("expected %d snapshots, found %d", len(snapLabels), len(files))
	}
	s := legacyConfig().Settings
	if v := envInt("CLUMP_PX", 0); v > 0 {
		s.ClumpPx = v
	}
	if v := envInt("MIN_CLUMP", 0); v > 0 {
		s.MinClump = v
	}
	blocked, falses := 0, 0
	for k, f := range files {
		bgr, w, h := readBMP24(t, f)
		d := NewDetector(s, w&^1, h&^1)
		for y := 0; y < d.h; y++ {
			for x := 0; x < d.w; x++ {
				i := ((2*y)*w + 2*x) * 3
				if bgr[i] == 0 && bgr[i+1] == 0 && bgr[i+2] == 255 {
					d.Flag[y*d.w+x] = 1
				}
			}
		}
		specks, _ := d.filterBlobs(maxBlobArea)
		clump := d.densest(s.ClumpPx / 2)
		pass := clump >= s.MinClump
		t.Logf("%2d %-10s specks %3d clump %3d pass=%v", k, snapLabels[k], specks, clump, pass)
		isCloud := snapLabels[k] == "cloud" || snapLabels[k] == "cloud+text"
		if isCloud && !pass {
			t.Errorf("%s: real spawn blocked by the clump rule (clump %d)", filepath.Base(f), clump)
		}
		if !isCloud {
			falses++
			if !pass {
				blocked++
			}
		}
	}
	t.Logf("clump rule blocks %d of %d false alarms", blocked, falses)
}
