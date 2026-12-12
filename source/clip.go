package main

// Clip recording: keeps the last 2 seconds of what the detector saw (its
// half-resolution brightness image, exactly what detection runs on) and saves
// it around every detection, so false alarms can be replayed and tuned
// exactly. File: "SDC2", w, h, frames, trigger index (uint32 each), then a
// DEFLATE stream holding, per frame, an int64 time in ms followed by the w*h
// pixels stored as the difference from the previous frame (lossless; still
// scenery becomes zeros, which compress to almost nothing).

import (
	"bufio"
	"compress/flate"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"sync"
	"sync/atomic"
)

const (
	clipBeforeMs = 2000
	clipAfterMs  = 700
	clipMaxFr    = 1500 // 2.7 s at 555 fps (buffers are only made as frames arrive)
)

type clipFrame struct {
	t   int64
	pix []byte
	buf *clipBuf // the recorder's buffer pix is in (nil for frames read from a file)
}

// clipBuf is one frame's buffer in the recorder. It's reused once nothing
// uses it any more: not the recorder (the frame is too old) and not the
// writing of any clip it was handed out in.
type clipBuf struct {
	pix  []byte
	refs atomic.Int32
	pool *clipPool
}

type clipPool struct {
	mu   sync.Mutex
	free []*clipBuf
}

func (b *clipBuf) unref() {
	if b.refs.Add(-1) == 0 {
		b.pool.mu.Lock()
		b.pool.free = append(b.pool.free, b)
		b.pool.mu.Unlock()
	}
}

// releaseClip gives a clip's frames back to the recorder once the clip has
// been written (from any goroutine).
func releaseClip(frames []clipFrame) {
	for _, f := range frames {
		if f.buf != nil {
			f.buf.unref()
		}
	}
}

type clipRecorder struct {
	w, h    int
	ring    [clipMaxFr]ringFrame // the last frames, oldest at head
	head, n int
	pool    clipPool
	pending []clipPending // detections whose clip isn't finished yet, oldest first
}

type ringFrame struct {
	t   int64
	buf *clipBuf
}

type clipPending struct {
	trigT int64
	name  string
}

func newClipRecorder(w, h int) *clipRecorder { return &clipRecorder{w: w, h: h} }

// at is the i-th frame in the ring, oldest first.
func (c *clipRecorder) at(i int) *ringFrame { return &c.ring[(c.head+i)%clipMaxFr] }

// Add stores a frame and drops frames too old to be needed. If the oldest
// pending clip is complete, it returns its frames to save (detections close
// together each get their own clip; they may overlap). The frames are handed
// out as they are, not copied (a frame is only written when it's added);
// releaseClip gives them back after saving.
func (c *clipRecorder) Add(t int64, lum []byte) (save []clipFrame, trigIdx int, name string) {
	keepFrom := t - clipBeforeMs
	if len(c.pending) > 0 {
		keepFrom = min(keepFrom, c.pending[0].trigT-clipBeforeMs)
	}
	for c.n > 0 && (c.at(0).t < keepFrom || c.n >= clipMaxFr) {
		c.at(0).buf.unref()
		*c.at(0) = ringFrame{}
		c.head, c.n = (c.head+1)%clipMaxFr, c.n-1
	}
	var b *clipBuf
	c.pool.mu.Lock()
	if k := len(c.pool.free); k > 0 {
		b, c.pool.free = c.pool.free[k-1], c.pool.free[:k-1]
	}
	c.pool.mu.Unlock()
	if b == nil {
		b = &clipBuf{pix: make([]byte, c.w*c.h), pool: &c.pool}
	}
	b.refs.Store(1) // the ring's
	copy(b.pix, lum)
	*c.at(c.n) = ringFrame{t, b}
	c.n++

	if len(c.pending) > 0 && t >= c.pending[0].trigT+clipAfterMs {
		p := c.pending[0]
		c.pending = c.pending[1:]
		trigIdx = -1
		for i := 0; i < c.n; i++ {
			f := c.at(i)
			if f.t < p.trigT-clipBeforeMs {
				continue
			}
			if trigIdx < 0 && f.t >= p.trigT {
				trigIdx = len(save)
			}
			f.buf.refs.Add(1) // the clip's
			save = append(save, clipFrame{f.t, f.buf.pix, f.buf})
		}
		return save, trigIdx, p.name
	}
	return nil, 0, ""
}

// Busy reports a clip still waiting for frames after its detection.
func (c *clipRecorder) Busy() bool { return len(c.pending) > 0 }

// Trigger marks a detection; its clip is saved clipAfterMs later.
func (c *clipRecorder) Trigger(t int64, name string) {
	if len(c.pending) < 8 {
		c.pending = append(c.pending, clipPending{t, name})
	}
}

func writeClip(path string, w, h, trigIdx int, frames []clipFrame) error {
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
	var t [8]byte
	for _, fr := range frames {
		binary.LittleEndian.PutUint64(t[:], uint64(fr.t))
		zw.Write(t[:])
		subBytes(delta, fr.pix, prev)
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

// subBytes sets dst[i] = a[i] - b[i] (wrapping), 8 bytes at a time.
func subBytes(dst, a, b []byte) {
	const hi = 0x8080808080808080
	le := binary.LittleEndian
	n := len(dst) &^ 7
	for i := 0; i < n; i += 8 {
		x, y := le.Uint64(a[i:]), le.Uint64(b[i:])
		le.PutUint64(dst[i:], ((x|hi)-(y&^hi))^((x^^y)&hi)) // no borrow between bytes
	}
	for i := n; i < len(dst); i++ {
		dst[i] = a[i] - b[i]
	}
}

func readClip(path string) (w, h, trigIdx int, frames []clipFrame, err error) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	r := bufio.NewReader(f)
	magic := make([]byte, 4)
	if _, err = io.ReadFull(r, magic); err != nil || (string(magic) != "SDC1" && string(magic) != "SDC2") {
		return 0, 0, 0, nil, errors.New("not a spawn detector clip")
	}
	var hdr [4]uint32
	if err = binary.Read(r, binary.LittleEndian, &hdr); err != nil {
		return
	}
	w, h, n, trigIdx := int(hdr[0]), int(hdr[1]), int(hdr[2]), int(hdr[3])
	if w <= 0 || h <= 0 || w > 4096 || h > 4096 || n > 100000 {
		return 0, 0, 0, nil, errors.New("not a spawn detector clip (bad size)")
	}
	var src io.Reader = r
	packed := string(magic) == "SDC2"
	if packed {
		src = flate.NewReader(r)
	}
	r2 := bufio.NewReader(src)
	prev := make([]byte, w*h)
	for i := 0; i < n; i++ {
		var t int64
		if err = binary.Read(r2, binary.LittleEndian, &t); err != nil {
			return
		}
		pix := make([]byte, w*h)
		if _, err = io.ReadFull(r2, pix); err != nil {
			return
		}
		if packed {
			for k := range pix {
				pix[k] += prev[k]
			}
			prev = pix
		}
		frames = append(frames, clipFrame{t: t, pix: pix})
	}
	return w, h, trigIdx, frames, nil
}
