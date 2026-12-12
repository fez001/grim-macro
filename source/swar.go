package main

// Byte-wise max/min of two buffers, 8 bytes at a time in a 64-bit word
// (same result as a byte loop, several times faster: the shape filters
// spend most of the detector's time doing exactly this).

import "encoding/binary"

const (
	swH = 0x8080808080808080
	swL = 0x7f7f7f7f7f7f7f7f
)

// swLess returns 0xFF in every byte where x < y (unsigned), else 0x00.
func swLess(x, y uint64) uint64 {
	d := (x | swH) - (y & swL)               // per byte: bit 7 set if x&0x7f >= y&0x7f
	lt := ((^x & y) | (^(x ^ y) & ^d)) & swH // top bits decide, or equal top bits and low part smaller
	return (lt >> 7) * 0xff
}

func maxBytes(o, a, b []uint8) {
	n := len(a)
	b, o = b[:n], o[:n]
	le := binary.LittleEndian
	i := 0
	for ; i+8 <= n; i += 8 {
		x, y := le.Uint64(a[i:]), le.Uint64(b[i:])
		le.PutUint64(o[i:], x^((x^y)&swLess(x, y)))
	}
	for ; i < n; i++ {
		o[i] = bmax(a[i], b[i])
	}
}

func minBytes(o, a, b []uint8) {
	n := len(a)
	b, o = b[:n], o[:n]
	le := binary.LittleEndian
	i := 0
	for ; i+8 <= n; i += 8 {
		x, y := le.Uint64(a[i:]), le.Uint64(b[i:])
		le.PutUint64(o[i:], y^((x^y)&swLess(x, y)))
	}
	for ; i < n; i++ {
		o[i] = bmin(a[i], b[i])
	}
}

// The "what was there" maps (buildBase) hold 0, 1 or mapUnknown per pixel.
// These do its per-pixel steps 8 pixels at a time; a word with no unknown
// pixel in it (nearly all of them: unknown is only the strip that slid into
// view) takes one test. Same results as the byte loops they replace
// (swar_test.go checks them against those).
const (
	mapUnknown = 2
	swUnknown  = 0x0202020202020202
)

// mapHasUnknown reports whether any pixel of m is unknown.
func mapHasUnknown(m []uint8) bool {
	le := binary.LittleEndian
	i := 0
	for ; i+8 <= len(m); i += 8 {
		if le.Uint64(m[i:])&swUnknown != 0 {
			return true
		}
	}
	for ; i < len(m); i++ {
		if m[i] == mapUnknown {
			return true
		}
	}
	return false
}

// mapMerge adds v to base: where base is unknown it takes v, where v is
// unknown base stays, and where both are known it's base | v.
func mapMerge(base, v []uint8) {
	n := len(base)
	v = v[:n]
	le := binary.LittleEndian
	one := func(j int) {
		switch b, x := base[j], v[j]; {
		case b == mapUnknown:
			base[j] = x
		case x != mapUnknown:
			base[j] = b | x
		}
	}
	i := 0
	for ; i+8 <= n; i += 8 {
		x, y := le.Uint64(base[i:]), le.Uint64(v[i:])
		if (x|y)&swUnknown == 0 {
			le.PutUint64(base[i:], x|y)
			continue
		}
		for j := i; j < i+8; j++ {
			one(j)
		}
	}
	for ; i < n; i++ {
		one(i)
	}
}

// mapFill takes v wherever base is unknown.
func mapFill(base, v []uint8) {
	n := len(base)
	v = v[:n]
	le := binary.LittleEndian
	i := 0
	for ; i+8 <= n; i += 8 {
		if le.Uint64(base[i:])&swUnknown == 0 {
			continue
		}
		for j := i; j < i+8; j++ {
			if base[j] == mapUnknown {
				base[j] = v[j]
			}
		}
	}
	for ; i < n; i++ {
		if base[i] == mapUnknown {
			base[i] = v[i]
		}
	}
}

// mapUnknownToOne turns every unknown pixel into 1 ("was there").
func mapUnknownToOne(base []uint8) {
	le := binary.LittleEndian
	i := 0
	for ; i+8 <= len(base); i += 8 {
		if le.Uint64(base[i:])&swUnknown == 0 {
			continue
		}
		for j := i; j < i+8; j++ {
			if base[j] == mapUnknown {
				base[j] = 1
			}
		}
	}
	for ; i < len(base); i++ {
		if base[i] == mapUnknown {
			base[i] = 1
		}
	}
}

// orBytes is every byte of p OR'ed together.
func orBytes(p []uint8) uint8 {
	var acc uint64
	i := 0
	for ; i+8 <= len(p); i += 8 {
		acc |= binary.LittleEndian.Uint64(p[i:])
	}
	acc |= acc >> 32
	acc |= acc >> 16
	acc |= acc >> 8
	v := uint8(acc)
	for ; i < len(p); i++ {
		v |= p[i]
	}
	return v
}
