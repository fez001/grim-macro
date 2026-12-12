package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Recording and replaying a clip must reproduce the detector exactly.
// Two detections 500 ms apart (no cooldown any more) each get a clip.
func TestClipTwoClose(t *testing.T) {
	rec := newClipRecorder(8, 8)
	lum := make([]byte, 64)
	var got []int64
	for f := 0; f < 600; f++ {
		ms := int64(f * 7)
		lum[0] = uint8(f)
		if f == 300 || f == 371 {
			rec.Trigger(ms, "x")
		}
		if sv, ti, _ := rec.Add(ms, lum); sv != nil {
			got = append(got, sv[ti].t)
			if sv[0].t > sv[ti].t-clipBeforeMs+7 || sv[len(sv)-1].t < sv[ti].t+clipAfterMs {
				t.Errorf("clip for %d spans %d..%d", sv[ti].t, sv[0].t, sv[len(sv)-1].t)
			}
		}
	}
	if len(got) != 2 || got[0] != 300*7 || got[1] != 371*7 {
		t.Errorf("clips at %v, want [2100 2597]", got)
	}
}

func TestClipRoundTrip(t *testing.T) {
	s := legacyConfig().Settings
	w, h := 64, 48
	rec := newClipRecorder(w, h)
	d := NewDetector(s, w*2, h*2)
	var saved []clipFrame
	trig := 0
	for f := 0; f < 250; f++ {
		for i := range d.lum {
			d.lum[i] = uint8(150 + (i*7+f*13)%40)
		}
		ms := int64(f * 16)
		if f == 160 {
			rec.Trigger(ms, "x")
		}
		if sv, ti, _ := rec.Add(ms, d.lum); sv != nil {
			saved, trig = sv, ti
		}
	}
	if saved == nil {
		t.Fatal("clip not produced")
	}
	if saved[trig].t != 160*16 || saved[0].t > 160*16-clipBeforeMs+16 || saved[len(saved)-1].t < 160*16+clipAfterMs {
		t.Errorf("clip spans %d..%d ms, trigger %d", saved[0].t, saved[len(saved)-1].t, saved[trig].t)
	}
	p := filepath.Join(t.TempDir(), "c.sdclip")
	if err := writeClip(p, w, h, trig, saved); err != nil {
		t.Fatal(err)
	}
	w2, h2, t2, fr, err := readClip(p)
	if err != nil || w2 != w || h2 != h || t2 != trig || len(fr) != len(saved) {
		t.Fatalf("read back: %v %d %d %d %d", err, w2, h2, t2, len(fr))
	}
	for i := range fr {
		if fr[i].t != saved[i].t || string(fr[i].pix) != string(saved[i].pix) {
			t.Fatalf("frame %d differs", i)
		}
	}
}

// Replays clips saved by the detector.
//
//	SPAWN_CLIPS=<clips folder> [SPAWN_INI=detector.ini] go test -run ClipReplay -v
func TestClipReplay(t *testing.T) {
	dirp := os.Getenv("SPAWN_CLIPS")
	if dirp == "" {
		t.Skip("set SPAWN_CLIPS")
	}
	s := legacyConfig().Settings
	if p := os.Getenv("SPAWN_INI"); p != "" {
		cfg, _, err := LoadConfig(tempCopy(t, p))
		if err != nil {
			t.Fatal(err)
		}
		s = cfg.Settings
	}
	files, _ := filepath.Glob(filepath.Join(dirp, "*.sdclip"))
	for _, f := range files {
		w, h, ti, frames, err := readClip(f)
		if err != nil {
			t.Fatal(f, err)
		}
		d := NewDetector(s, w*2, h*2)
		first := -1
		var prev []byte
		for i, fr := range frames {
			if string(fr.pix) == string(prev) {
				continue // the live loop skips repeated pictures
			}
			prev = fr.pix
			copy(d.lum, fr.pix)
			r := d.Process(fr.t)
			if os.Getenv("CLIP_VERBOSE") != "" && i >= ti-5 && i <= ti+3 {
				t.Logf("  %s f%d: specks=%d clump=%d px=%d cells=%d rise=%d motion=%d trig=%v supp=%q",
					filepath.Base(f), i, r.Blobs, r.Clump, r.Pixels, r.Cells, r.Rise, r.Motion, r.Triggered, r.Suppressed)
			}
			if r.Triggered && first < 0 {
				first = i
			}
		}
		firstT := "none"
		if first >= 0 {
			firstT = fmtInt(int(frames[first].t-frames[ti].t)) + " ms"
		}
		t.Logf("%s: %d frames, replay first triggers at %s relative to the original beep (frame %d)", filepath.Base(f), len(frames), firstT, first)
	}
}

// Size of a compressed clip made from real game video, at the user's box size.
func TestClipSizeReal(t *testing.T) {
	path := os.Getenv("SPAWN_RAW")
	if path == "" {
		t.Skip("set SPAWN_RAW")
	}
	data, _ := os.ReadFile(path)
	W, H := 2560, 1440
	cfg := legacyConfig()
	cfg.ROIX, cfg.ROIY, cfg.ROIW, cfg.ROIH = 0.3277, 0.0632, 0.4684, 0.2965
	x0, y0, rw, rh := cfg.ROIPixels(W, H)
	d := NewDetector(cfg.Settings, rw, rh)
	roi := make([]byte, rw*rh)
	var frames []clipFrame
	for f := 0; f < len(data)/(W*H); f++ {
		fr := data[f*W*H:]
		for y := 0; y < rh; y++ {
			for x, v := range fr[(y0+y)*W+x0 : (y0+y)*W+x0+rw] {
				roi[y*rw+x] = uint8(min(max((int(v)-16)*255/219, 0), 255))
			}
		}
		d.LoadGray(roi, rw)
		frames = append(frames, clipFrame{t: int64(f * 16), pix: append([]byte(nil), d.lum...)})
	}
	p := filepath.Join(t.TempDir(), "c.sdclip")
	if err := writeClip(p, d.w, d.h, 10, frames); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	raw := len(frames) * d.w * d.h
	t.Logf("%d frames of %dx%d: raw %.1f MB -> %.2f MB (%.1fx smaller), %.0f KB/frame",
		len(frames), d.w, d.h, float64(raw)/1e6, float64(st.Size())/1e6, float64(raw)/float64(st.Size()), float64(st.Size())/1e3/float64(len(frames)))
	_, _, _, back, err := readClip(p)
	if err != nil || len(back) != len(frames) {
		t.Fatal(err)
	}
	for i := range back {
		if string(back[i].pix) != string(frames[i].pix) || back[i].t != frames[i].t {
			t.Fatalf("frame %d not identical after compression", i)
		}
	}
}
