package main

// Saving clips, snapshots and detections.csv: what changed in v3.12 to keep
// that work off the detection loop gives exactly the same files as v3.11.

import (
	"bufio"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

// ---- references: how v3.11 did it (kept as it was) ----

type refClipRecorder struct {
	w, h    int
	ring    []clipFrame
	free    [][]byte
	pending []clipPending
}

func (c *refClipRecorder) Add(t int64, lum []byte) (save []clipFrame, trigIdx int, name string) {
	keepFrom := t - clipBeforeMs
	if len(c.pending) > 0 {
		keepFrom = min(keepFrom, c.pending[0].trigT-clipBeforeMs)
	}
	drop := 0
	for drop < len(c.ring) && (c.ring[drop].t < keepFrom || len(c.ring)-drop >= clipMaxFr) {
		c.free = append(c.free, c.ring[drop].pix)
		drop++
	}
	c.ring = append(c.ring[:0], c.ring[drop:]...)
	var pix []byte
	if k := len(c.free); k > 0 {
		pix, c.free = c.free[k-1], c.free[:k-1]
	} else {
		pix = make([]byte, c.w*c.h)
	}
	copy(pix, lum)
	c.ring = append(c.ring, clipFrame{t: t, pix: pix})
	if len(c.pending) > 0 && t >= c.pending[0].trigT+clipAfterMs {
		p := c.pending[0]
		c.pending = c.pending[1:]
		trigIdx = -1
		for _, f := range c.ring {
			if f.t < p.trigT-clipBeforeMs {
				continue
			}
			if trigIdx < 0 && f.t >= p.trigT {
				trigIdx = len(save)
			}
			save = append(save, clipFrame{t: f.t, pix: append([]byte(nil), f.pix...)})
		}
		return save, trigIdx, p.name
	}
	return nil, 0, ""
}

func (c *refClipRecorder) Trigger(t int64, name string) {
	if len(c.pending) < 8 {
		c.pending = append(c.pending, clipPending{t, name})
	}
}

func refWriteClip(path string, w, h, trigIdx int, frames []clipFrame) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	bw := bufio.NewWriterSize(f, 1<<20)
	bw.WriteString("SDC2")
	for _, v := range []uint32{uint32(w), uint32(h), uint32(len(frames)), uint32(max(trigIdx, 0))} {
		binary.Write(bw, binary.LittleEndian, v)
	}
	zw, _ := flate.NewWriter(bw, flate.BestSpeed)
	prev := make([]byte, w*h)
	delta := make([]byte, w*h)
	for _, fr := range frames {
		binary.Write(zw, binary.LittleEndian, fr.t)
		for i, v := range fr.pix {
			delta[i] = v - prev[i]
		}
		zw.Write(delta)
		prev = fr.pix
	}
	if err := zw.Close(); err != nil {
		f.Close()
		return err
	}
	if err := bw.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func refMarkFlags(bgra []byte, w, h int, flags []uint8) []byte {
	out := make([]byte, len(bgra))
	copy(out, bgra)
	hw := w / 2
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if flags[(y/2)*hw+x/2] != 0 {
				i := (y*w + x) * 4
				out[i], out[i+1], out[i+2] = 0, 0, 255
			}
		}
	}
	return out
}

// ---- the same results as v3.11 ----

// The recorder gives the same clips as v3.11 (frames, times, trigger index,
// names), for random frame times, triggers close together and the frame cap,
// and a clip's frames are never changed afterwards by later recording.
func TestClipRecorderSameAsV311(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for run := 0; run < 40; run++ {
		w, h := 2+rng.Intn(9), 2+rng.Intn(9)
		a, b := newClipRecorder(w, h), &refClipRecorder{w: w, h: h}
		lum := make([]byte, w*h)
		ms := int64(rng.Intn(1000))
		step := 1 + rng.Intn(20) // 1 ms steps hit the frame cap
		type kept struct {
			got  []clipFrame
			snap [][]byte
		}
		var keep []kept
		nclips := 0
		for f := 0; f < 3000; f++ {
			ms += int64(step + rng.Intn(3))
			rng.Read(lum)
			if rng.Intn(150) == 0 {
				for k := rng.Intn(3); k >= 0; k-- {
					name := string(rune('a' + nclips%26))
					a.Trigger(ms, name)
					b.Trigger(ms, name)
				}
			}
			sa, ta, na := a.Add(ms, lum)
			sb, tb, nb := b.Add(ms, lum)
			if (sa == nil) != (sb == nil) || ta != tb || na != nb || len(sa) != len(sb) {
				t.Fatalf("run %d frame %d: got %d frames trig %d %q, want %d trig %d %q", run, f, len(sa), ta, na, len(sb), tb, nb)
			}
			for i := range sa {
				if sa[i].t != sb[i].t || !bytes.Equal(sa[i].pix, sb[i].pix) {
					t.Fatalf("run %d frame %d: clip frame %d differs", run, f, i)
				}
			}
			if sa != nil {
				nclips++
				k := kept{got: sa}
				for _, fr := range sa {
					k.snap = append(k.snap, append([]byte(nil), fr.pix...))
				}
				keep = append(keep, k)
			}
			if len(keep) > 0 && rng.Intn(60) == 0 { // a clip finished writing: check it, give it back
				i := rng.Intn(len(keep))
				k := keep[i]
				keep = append(keep[:i], keep[i+1:]...)
				for j := range k.got {
					if !bytes.Equal(k.got[j].pix, k.snap[j]) {
						t.Fatalf("run %d frame %d: a clip's frame %d was overwritten before it was given back", run, f, j)
					}
				}
				if rng.Intn(2) == 0 {
					releaseClip(k.got)
				} else {
					done := make(chan bool)
					go func() { releaseClip(k.got); done <- true }()
					<-done
				}
			}
			if a.Busy() != (len(b.pending) > 0) {
				t.Fatalf("run %d frame %d: Busy %v", run, f, a.Busy())
			}
		}
		for i, k := range keep { // what was handed out stayed as it was
			for j := range k.got {
				if !bytes.Equal(k.got[j].pix, k.snap[j]) {
					t.Fatalf("run %d: clip %d frame %d was overwritten after it was handed out", run, i, j)
				}
			}
			releaseClip(k.got)
		}
		// every buffer is either in the ring or free, each exactly once
		seen := map[*clipBuf]bool{}
		for i := 0; i < a.n; i++ {
			bf := a.at(i).buf
			if seen[bf] || bf.refs.Load() != 1 {
				t.Fatalf("run %d: ring buffer listed twice or refs %d", run, bf.refs.Load())
			}
			seen[bf] = true
		}
		for _, bf := range a.pool.free {
			if seen[bf] || bf.refs.Load() != 0 {
				t.Fatalf("run %d: free buffer listed twice or refs %d", run, bf.refs.Load())
			}
			seen[bf] = true
		}
		if run == 0 && nclips == 0 {
			t.Fatal("no clips")
		}
	}
}

// writeClip writes exactly the same bytes as v3.11.
func TestWriteClipSameAsV311(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	dir := t.TempDir()
	for run := 0; run < 20; run++ {
		w, h := 1+rng.Intn(70), 1+rng.Intn(50)
		var frames []clipFrame
		for f := rng.Intn(40); f >= 0; f-- {
			pix := make([]byte, w*h)
			rng.Read(pix)
			if rng.Intn(2) == 0 && len(frames) > 0 { // mostly the same as the last one
				copy(pix, frames[len(frames)-1].pix)
				pix[rng.Intn(len(pix))]++
			}
			frames = append(frames, clipFrame{t: int64(rng.Intn(1 << 40)), pix: pix})
		}
		trig := rng.Intn(len(frames)+2) - 1
		pa, pb := filepath.Join(dir, "a"), filepath.Join(dir, "b")
		if err := writeClip(pa, w, h, trig, frames); err != nil {
			t.Fatal(err)
		}
		refWriteClip(pb, w, h, trig, frames)
		ba, _ := os.ReadFile(pa)
		bb, _ := os.ReadFile(pb)
		if !bytes.Equal(ba, bb) {
			t.Fatalf("run %d (%dx%d, %d frames): files differ", run, w, h, len(frames))
		}
	}
}

// The snapshot painter marks exactly the same pixels as v3.11 (watch areas
// are always an even number of pixels wide and high: ROIPixels).
func TestMarkFlagsSameAsV311(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	for run := 0; run < 50; run++ {
		w, h := 2*(1+rng.Intn(60)), 2*(1+rng.Intn(40))
		img := make([]byte, w*h*4)
		rng.Read(img)
		flags := make([]uint8, (w/2)*(h/2))
		for i := range flags {
			if rng.Intn(5) == 0 {
				flags[i] = uint8(1 + rng.Intn(3))
			}
		}
		want := refMarkFlags(img, w, h, flags)
		cp := append([]byte(nil), img...)
		paintFlags(cp, w, h, flags)
		if !bytes.Equal(cp, want) {
			t.Fatalf("run %d (%dx%d): paintFlags differs", run, w, h)
		}
	}
}

func TestSubBytes(t *testing.T) {
	rng := rand.New(rand.NewSource(9))
	for n := 0; n < 200; n++ {
		a, b, d := make([]byte, n), make([]byte, n), make([]byte, n)
		rng.Read(a)
		rng.Read(b)
		for k := 0; k < n/4; k++ { // the edge cases: 0, 0x7F, 0x80, 0xFF on either side
			v := []byte{0, 0x7F, 0x80, 0xFF, 1}
			a[rng.Intn(n)], b[rng.Intn(n)] = v[rng.Intn(5)], v[rng.Intn(5)]
		}
		subBytes(d, a, b)
		for i := range d {
			if d[i] != a[i]-b[i] {
				t.Fatalf("n=%d i=%d: %d - %d = %d", n, i, a[i], b[i], d[i])
			}
		}
	}
	for x := 0; x < 256; x++ { // every pair of byte values, in every lane
		for y := 0; y < 256; y++ {
			a, b, d := make([]byte, 16), make([]byte, 16), make([]byte, 16)
			for i := range a {
				a[i], b[i] = byte(x+i*37), byte(y+i*91)
			}
			subBytes(d, a, b)
			for i := range d {
				if d[i] != a[i]-b[i] {
					t.Fatalf("%d - %d lane %d", a[i], b[i], i)
				}
			}
		}
	}
}

// A snapshot is a copy of the frame and the flags at that moment, made in
// buffers kept from the last one (no new memory once they're ready).
func TestTakeSnapshot(t *testing.T) {
	img, flags := []byte{1, 2, 3, 4, 5, 6, 7, 8}, []uint8{0, 1}
	readySnapshots(len(img), len(flags))
	s := takeSnapshot(img, flags)
	img[0], flags[1] = 99, 0 // the loop's next frame
	if !bytes.Equal(s.img, []byte{1, 2, 3, 4, 5, 6, 7, 8}) || !bytes.Equal(s.flags, []uint8{0, 1}) {
		t.Fatalf("snapshot %v %v", s.img, s.flags)
	}
	s.done()
	if n := testing.AllocsPerRun(100, func() { takeSnapshot(img, flags).done() }); n != 0 {
		t.Errorf("%v allocations per snapshot", n)
	}
	big := make([]byte, 64) // a bigger watch area: the buffers grow
	if s := takeSnapshot(big, flags); len(s.img) != 64 {
		t.Errorf("len %d", len(s.img))
	}
}
