package main

// Conversion of non-8-bit screen formats to the BGRA8 the detector expects.
//
// Format 10 (R16G16B16A16_FLOAT, "scRGB") is what Windows uses when the
// desktop runs in advanced-color mode (HDR, or Windows 11 auto color
// management), even with HDR switched off. Its values are LINEAR light with
// SDR white = 1.0, so they must be gamma-encoded to sRGB; copying them
// straight to 8-bit makes a normal game scene come out nearly black.

import (
	"encoding/binary"
	"math"
)

const (
	fmtR16G16B16A16Typeless = 9
	fmtR16G16B16A16Float    = 10
	fmtR10G10B10A2Typeless  = 23
	fmtR10G10B10A2Unorm     = 24
	fmtR8G8B8A8Typeless     = 27
	fmtR8G8B8A8Unorm        = 28
	fmtR8G8B8A8UnormSRGB    = 29
	fmtB8G8R8A8             = 87
	fmtB8G8R8A8Typeless     = 90
	fmtB8G8R8A8UnormSRGB    = 91
)

// classifyFormat says how to read a screen texture of DXGI format f:
// the format to create the CPU-readable copy in (same family; a typeless
// format can't be used for that), the layout to convert from, and bytes
// per pixel.
func classifyFormat(f uint32) (staging, conv uint32, bpp int, ok bool) {
	switch f {
	case fmtB8G8R8A8, fmtB8G8R8A8UnormSRGB:
		return f, fmtB8G8R8A8, 4, true
	case fmtB8G8R8A8Typeless:
		return fmtB8G8R8A8, fmtB8G8R8A8, 4, true
	case fmtR8G8B8A8Unorm, fmtR8G8B8A8UnormSRGB:
		return f, fmtR8G8B8A8Unorm, 4, true
	case fmtR8G8B8A8Typeless:
		return fmtR8G8B8A8Unorm, fmtR8G8B8A8Unorm, 4, true
	case fmtR16G16B16A16Float:
		return f, fmtR16G16B16A16Float, 8, true
	case fmtR16G16B16A16Typeless:
		return fmtR16G16B16A16Float, fmtR16G16B16A16Float, 8, true
	case fmtR10G10B10A2Unorm:
		return f, fmtR10G10B10A2Unorm, 4, true
	case fmtR10G10B10A2Typeless:
		return fmtR10G10B10A2Unorm, fmtR10G10B10A2Unorm, 4, true
	}
	return 0, 0, 0, false
}

// halfLUT maps every float16 bit pattern to its sRGB-encoded 8-bit value.
var halfLUT = func() *[65536]uint8 {
	var t [65536]uint8
	for i := range t {
		v := halfToFloat(uint16(i))
		if !(v > 0) { // negative, zero, NaN
			continue
		}
		if v >= 1 {
			t[i] = 255
			continue
		}
		var s float64
		if v <= 0.0031308 {
			s = 12.92 * v
		} else {
			s = 1.055*math.Pow(v, 1/2.4) - 0.055
		}
		t[i] = uint8(s*255 + 0.5)
	}
	return &t
}()

func halfToFloat(h uint16) float64 {
	sign := 1.0
	if h&0x8000 != 0 {
		sign = -1
	}
	exp := int(h>>10) & 0x1f
	mant := float64(h & 0x3ff)
	switch exp {
	case 0:
		return sign * mant / 1024 * math.Pow(2, -14)
	case 31:
		if mant != 0 {
			return math.NaN()
		}
		return sign * math.Inf(1)
	}
	return sign * (1 + mant/1024) * math.Pow(2, float64(exp-15))
}

// convertToBGRA8 converts npx tightly packed pixels from srcFmt to BGRA8.
func convertToBGRA8(srcFmt uint32, raw, dst []byte, npx int) {
	switch srcFmt {
	case fmtR16G16B16A16Float:
		lut := halfLUT
		raw = raw[:npx*8]
		dst = dst[:npx*4]
		for i := 0; i < npx; i++ {
			p := binary.LittleEndian.Uint64(raw[i*8:])
			binary.LittleEndian.PutUint32(dst[i*4:],
				uint32(lut[uint16(p>>32)])|uint32(lut[uint16(p>>16)])<<8|
					uint32(lut[uint16(p)])<<16|0xff000000)
		}
	case fmtR10G10B10A2Unorm:
		for i := 0; i < npx; i++ {
			off := i * 4
			v := uint32(raw[off]) | uint32(raw[off+1])<<8 | uint32(raw[off+2])<<16 | uint32(raw[off+3])<<24
			dst[off] = uint8(((v >> 20) & 0x3ff) >> 2)
			dst[off+1] = uint8(((v >> 10) & 0x3ff) >> 2)
			dst[off+2] = uint8((v & 0x3ff) >> 2)
			dst[off+3] = 255
		}
	case fmtR8G8B8A8Unorm:
		for i := 0; i < npx; i++ {
			o := i * 4
			dst[o], dst[o+1], dst[o+2], dst[o+3] = raw[o+2], raw[o+1], raw[o], 255
		}
	}
}
