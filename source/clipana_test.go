package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// Full per-frame dump of each clip, plus a PNG of every frame (with flagged
// specks in red) for looking at the onset.
func TestClipDump(t *testing.T) {
	dirp, out := os.Getenv("SPAWN_CLIPS"), os.Getenv("DUMP_OUT")
	if dirp == "" {
		t.Skip()
	}
	s := legacyConfig().Settings
	if p := os.Getenv("SPAWN_INI"); p != "" {
		cfg, _, _ := LoadConfig(tempCopy(t, p))
		s = cfg.Settings
	}
	files, _ := filepath.Glob(filepath.Join(dirp, "*.sdclip"))
	for _, f := range files {
		w, h, ti, frames, err := readClip(f)
		if err != nil {
			t.Fatal(err)
		}
		d := NewDetector(s, w*2, h*2)
		base := filepath.Base(f)
		t.Logf("=== %s %dx%d frames=%d trig=%d span %d..%d ms", base, w, h, len(frames), ti, frames[0].t-frames[ti].t, frames[len(frames)-1].t-frames[ti].t)
		var prev []uint8
		for i, fr := range frames {
			if prev != nil && string(prev) == string(fr.pix) {
				continue // duplicate picture (live build skips these too)
			}
			prev = fr.pix
			copy(d.lum, fr.pix)
			r := d.Process(fr.t)
			mean := 0
			for _, v := range fr.pix {
				mean += int(v)
			}
			t.Logf("%s %3d t=%+5d sp=%3d cl=%3d px=%4d cells=%3d rise=%4d tot=%5d mot=%4d sh=%3d,%3d mean=%3d par=%d st=%d trig=%v supp=%s",
				base[:10], i, fr.t-frames[ti].t, r.Blobs, r.Clump, r.Pixels, r.Cells, r.Rise, r.TotalRise, r.Motion, r.ShiftX, r.ShiftY, mean/len(fr.pix), r.Parallax, r.Streak, r.Triggered, r.Suppressed)
			if out != "" {
				im := image.NewRGBA(image.Rect(0, 0, w, h))
				for j, v := range fr.pix {
					c := color.RGBA{v, v, v, 255}
					if d.Flag[j] != 0 {
						c = color.RGBA{255, 0, 0, 255}
					}
					im.Set(j%w, j/w, c)
				}
				os.MkdirAll(filepath.Join(out, base), 0755)
				fp, _ := os.Create(filepath.Join(out, base, fmtInt(1000+i)+".png"))
				png.Encode(fp, im)
				fp.Close()
			}
		}
	}
}
