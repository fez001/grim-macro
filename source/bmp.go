package main

import (
	"encoding/binary"
	"os"
)

// writeBMP saves a BGRA image (pitch = bytes per row) as a 24-bit .bmp file.
func writeBMP(path string, bgra []byte, w, h, pitch int) error {
	rowSize := (w*3 + 3) &^ 3
	dataSize := rowSize * h
	buf := make([]byte, 54+dataSize)
	buf[0], buf[1] = 'B', 'M'
	le := binary.LittleEndian
	le.PutUint32(buf[2:], uint32(len(buf)))
	le.PutUint32(buf[10:], 54)
	le.PutUint32(buf[14:], 40)
	le.PutUint32(buf[18:], uint32(w))
	le.PutUint32(buf[22:], uint32(h)) // positive = bottom-up rows
	le.PutUint16(buf[26:], 1)
	le.PutUint16(buf[28:], 24)
	le.PutUint32(buf[34:], uint32(dataSize))
	for y := 0; y < h; y++ {
		src := bgra[y*pitch:]
		dst := buf[54+(h-1-y)*rowSize:]
		for x := 0; x < w; x++ {
			dst[x*3], dst[x*3+1], dst[x*3+2] = src[x*4], src[x*4+1], src[x*4+2]
		}
	}
	return os.WriteFile(path, buf, 0644)
}

// snapBuf is one snapshot: a copy of the watch area and of its shard flags,
// taken at a detection (the detection loop reuses its own buffers for the
// next frame), then painted and saved on another thread.
type snapBuf struct {
	img   []byte
	flags []uint8
}

// snapBufs keeps snapshot buffers between detections, so the copy at a
// detection goes into memory that's already in use instead of fresh memory
// (which Windows hands out page by page as it's first written: most of the
// copy's time).
var snapBufs = make(chan *snapBuf, 2)

// takeSnapshot copies a frame and its flags.
func takeSnapshot(bgra []byte, flags []uint8) *snapBuf {
	var s *snapBuf
	select {
	case s = <-snapBufs:
	default:
		s = &snapBuf{}
	}
	s.img = append(s.img[:0], bgra...)
	s.flags = append(s.flags[:0], flags...)
	return s
}

// done gives a snapshot's buffers back once it's saved.
func (s *snapBuf) done() {
	select {
	case snapBufs <- s:
	default:
	}
}

// readySnapshots sets up buffers for snapshots of a watch area of n bytes
// with m flags, already written once (so they're in memory).
func readySnapshots(n, m int) {
	for len(snapBufs) > 0 {
		<-snapBufs
	}
	s := &snapBuf{img: make([]byte, n), flags: make([]uint8, m)}
	for i := range s.img {
		s.img[i] = 1
	}
	for i := range s.flags {
		s.flags[i] = 1
	}
	s.done()
}

// paintFlags paints detected shard pixels red, in place. flags is half
// resolution: one per 2x2 block of pixels (the watch area is always an even
// number of pixels wide and high: ROIPixels).
func paintFlags(bgra []byte, w, h int, flags []uint8) {
	hw, hh := w/2, h/2
	for fy := 0; fy < hh; fy++ {
		row := flags[fy*hw : (fy+1)*hw]
		for fx, f := range row {
			if f == 0 {
				continue
			}
			for dy := 0; dy < 2; dy++ {
				i := ((2*fy+dy)*w + 2*fx) * 4
				px := bgra[i : i+8 : i+8]
				px[0], px[1], px[2] = 0, 0, 255
				px[4], px[5], px[6] = 0, 0, 255
			}
		}
	}
}

// drawBox draws a red rectangle outline (3 px thick) on a BGRA image.
func drawBox(bgra []byte, pitch, sw, sh, x0, y0, w, h int) {
	set := func(x, y int) {
		if x >= 0 && y >= 0 && x < sw && y < sh {
			i := y*pitch + x*4
			bgra[i], bgra[i+1], bgra[i+2] = 0, 0, 255
		}
	}
	for t := 0; t < 3; t++ {
		for x := x0 - t; x < x0+w+t; x++ {
			set(x, y0-1-t)
			set(x, y0+h+t)
		}
		for y := y0 - t; y < y0+h+t; y++ {
			set(x0-1-t, y)
			set(x0+w+t, y)
		}
	}
}
