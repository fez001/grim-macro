//go:build windows

package main

// Smooth shapes for the main window: rounded cards, buttons and boxes,
// round choice buttons and the tick, drawn anti-aliased with GDI+ (in every
// Windows since XP). If GDI+ can't start, plain GDI draws the same shapes
// with rough edges, so the window still works.
//
// Each call wraps the DC in a GDI+ graphics object and lets go of it before
// returning, so GDI text drawn afterwards on the same DC is never out of
// order. Coordinates are pixels; colours are 0xRRGGBB.

import (
	"math"
	"syscall"
	"unsafe"
)

var (
	modGdiplus                 = syscall.NewLazyDLL("gdiplus.dll")
	procGdiplusStartup         = modGdiplus.NewProc("GdiplusStartup")
	procGdipCreateFromHDC      = modGdiplus.NewProc("GdipCreateFromHDC")
	procGdipDeleteGraphics     = modGdiplus.NewProc("GdipDeleteGraphics")
	procGdipSetSmoothingMode   = modGdiplus.NewProc("GdipSetSmoothingMode")
	procGdipSetPixelOffsetMode = modGdiplus.NewProc("GdipSetPixelOffsetMode")
	procGdipCreatePath         = modGdiplus.NewProc("GdipCreatePath")
	procGdipDeletePath         = modGdiplus.NewProc("GdipDeletePath")
	procGdipAddPathArc         = modGdiplus.NewProc("GdipAddPathArc")
	procGdipClosePathFigure    = modGdiplus.NewProc("GdipClosePathFigure")
	procGdipFillPath           = modGdiplus.NewProc("GdipFillPath")
	procGdipDrawPath           = modGdiplus.NewProc("GdipDrawPath")
	procGdipFillEllipse        = modGdiplus.NewProc("GdipFillEllipse")
	procGdipDrawEllipse        = modGdiplus.NewProc("GdipDrawEllipse")
	procGdipDrawLines          = modGdiplus.NewProc("GdipDrawLines")
	procGdipCreateSolidFill    = modGdiplus.NewProc("GdipCreateSolidFill")
	procGdipDeleteBrush        = modGdiplus.NewProc("GdipDeleteBrush")
	procGdipCreatePen1         = modGdiplus.NewProc("GdipCreatePen1")
	procGdipDeletePen          = modGdiplus.NewProc("GdipDeletePen")
	procGdipSetPenLineJoin     = modGdiplus.NewProc("GdipSetPenLineJoin")
	procGdipSetPenStartCap     = modGdiplus.NewProc("GdipSetPenStartCap")
	procGdipSetPenEndCap       = modGdiplus.NewProc("GdipSetPenEndCap")
	procDeleteDC               = modGDI.NewProc("DeleteDC")
	procRoundRect              = modGDI.NewProc("RoundRect")
	procGetStockObject         = modGDI.NewProc("GetStockObject")
	gdipOK                     bool // GDI+ started
	gdipTried                  bool
)

const (
	smoothAntiAlias = 4 // SmoothingModeAntiAlias
	pixelOffsetHalf = 4 // PixelOffsetModeHalf: whole-pixel shapes land on whole pixels
	unitPixel       = 2
	lineJoinRound   = 2
	lineCapRound    = 2
	nullPen         = 8 // GetStockObject(NULL_PEN)
	nullBrush       = 5 // GetStockObject(NULL_BRUSH)
)

// f32 passes a float to GDI+: Go's Windows calls put each argument in both
// the integer and the floating-point register, so the bits are all it needs.
func f32(v float32) uintptr { return uintptr(math.Float32bits(v)) }

func argb(c uint32) uintptr { return uintptr(0xFF000000 | c&0xFFFFFF) }

// gdipStart starts GDI+ once (on the window's thread, before any drawing).
func gdipStart() bool {
	if gdipTried {
		return gdipOK
	}
	gdipTried = true
	if modGdiplus.Load() != nil {
		return false
	}
	input := struct { // GdiplusStartupInput
		version            uint32
		callback           uintptr
		noThread, noCodecs int32
	}{version: 1}
	var token uintptr
	r, _, _ := procGdiplusStartup.Call(uintptr(unsafe.Pointer(&token)), uintptr(unsafe.Pointer(&input)), 0)
	gdipOK = r == 0
	return gdipOK
}

// gdipDraw runs draw with a GDI+ graphics object on hdc, anti-aliased.
// It returns false (and draws nothing) without GDI+.
func gdipDraw(hdc uintptr, draw func(g uintptr)) bool {
	if !gdipStart() {
		return false
	}
	var g uintptr
	if r, _, _ := procGdipCreateFromHDC.Call(hdc, uintptr(unsafe.Pointer(&g))); r != 0 || g == 0 {
		return false
	}
	procGdipSetSmoothingMode.Call(g, smoothAntiAlias)
	procGdipSetPixelOffsetMode.Call(g, pixelOffsetHalf)
	draw(g)
	procGdipDeleteGraphics.Call(g)
	return true
}

// roundPath is a rounded rectangle path; the caller deletes it.
func roundPath(x, y, w, h, rad float32) uintptr {
	var p uintptr
	procGdipCreatePath.Call(0, uintptr(unsafe.Pointer(&p)))
	if p == 0 {
		return 0
	}
	rad = min(rad, w/2, h/2)
	d := 2 * rad
	if d <= 0 {
		d = 0.01
	}
	arc := func(ax, ay, start float32) {
		procGdipAddPathArc.Call(p, f32(ax), f32(ay), f32(d), f32(d), f32(start), f32(90))
	}
	arc(x, y, 180)
	arc(x+w-d, y, 270)
	arc(x+w-d, y+h-d, 0)
	arc(x, y+h-d, 90)
	procGdipClosePathFigure.Call(p)
	return p
}

// roundRect fills r with corners of radius rad in fill, and outlines it in
// line (noColor: no outline). The outline sits inside r.
func roundRect(hdc uintptr, r rect, rad int, fill, line uint32) {
	x, y := float32(r.left), float32(r.top)
	w, h := float32(r.right-r.left), float32(r.bottom-r.top)
	if w <= 0 || h <= 0 {
		return
	}
	ok := gdipDraw(hdc, func(g uintptr) {
		if fill != noColor {
			if p := roundPath(x, y, w, h, float32(rad)); p != 0 {
				var b uintptr
				procGdipCreateSolidFill.Call(argb(fill), uintptr(unsafe.Pointer(&b)))
				procGdipFillPath.Call(g, b, p)
				procGdipDeleteBrush.Call(b)
				procGdipDeletePath.Call(p)
			}
		}
		if line != noColor {
			if p := roundPath(x+0.5, y+0.5, w-1, h-1, float32(rad)-0.5); p != 0 {
				var pen uintptr
				procGdipCreatePen1.Call(argb(line), f32(1), unitPixel, uintptr(unsafe.Pointer(&pen)))
				procGdipDrawPath.Call(g, pen, p)
				procGdipDeletePen.Call(pen)
				procGdipDeletePath.Call(p)
			}
		}
	})
	if ok {
		return
	}
	// plain GDI: the same shape, rough edges
	var pen, br uintptr
	if line != noColor {
		pen, _, _ = procCreatePen.Call(0, 1, uintptr(cref(line)))
	} else {
		pen, _, _ = procGetStockObject.Call(nullPen)
	}
	if fill != noColor {
		br = brush(cref(fill))
	} else {
		br, _, _ = procGetStockObject.Call(nullBrush)
	}
	oldPen, _, _ := procSelectObject.Call(hdc, pen)
	oldBr, _, _ := procSelectObject.Call(hdc, br)
	d := uintptr(2 * rad)
	procRoundRect.Call(hdc, uintptr(r.left), uintptr(r.top), uintptr(r.right+1), uintptr(r.bottom+1), d, d)
	procSelectObject.Call(hdc, oldBr)
	procSelectObject.Call(hdc, oldPen)
	if line != noColor {
		procDeleteObject.Call(pen)
	}
	if fill != noColor {
		procDeleteObject.Call(br)
	}
}

// circle fills the circle in r (and outlines it, unless line is noColor).
func circle(hdc uintptr, r rect, fill, line uint32) {
	w := r.right - r.left
	roundRect(hdc, r, int(w/2+1), fill, line)
}

// polyline draws a smooth line through pts, width wpx, with round ends.
func polyline(hdc uintptr, pts [][2]float32, wpx float32, col uint32) {
	ok := gdipDraw(hdc, func(g uintptr) {
		var pen uintptr
		procGdipCreatePen1.Call(argb(col), f32(wpx), unitPixel, uintptr(unsafe.Pointer(&pen)))
		procGdipSetPenLineJoin.Call(pen, lineJoinRound)
		procGdipSetPenStartCap.Call(pen, lineCapRound)
		procGdipSetPenEndCap.Call(pen, lineCapRound)
		pf := make([]float32, 0, 2*len(pts))
		for _, p := range pts {
			pf = append(pf, p[0], p[1])
		}
		procGdipDrawLines.Call(g, pen, uintptr(unsafe.Pointer(&pf[0])), uintptr(len(pts)))
		procGdipDeletePen.Call(pen)
	})
	if ok {
		return
	}
	pen, _, _ := procCreatePen.Call(0, uintptr(max(1, int(wpx+0.5))), uintptr(cref(col)))
	old, _, _ := procSelectObject.Call(hdc, pen)
	for i, p := range pts {
		if i == 0 {
			procMoveToEx.Call(hdc, uintptr(int32(p[0])), uintptr(int32(p[1])), 0)
		} else {
			procLineTo.Call(hdc, uintptr(int32(p[0])), uintptr(int32(p[1])))
		}
	}
	procSelectObject.Call(hdc, old)
	procDeleteObject.Call(pen)
}

// noColor: no fill or no outline.
const noColor = 0xFFFFFFFF

// buffered draws into an off-screen copy of r and copies it to hdc in one
// go, so a control repainted under the mouse never flickers. draw gets the
// off-screen DC and r moved to its origin.
func buffered(hdc uintptr, r rect, draw func(mdc uintptr, r rect)) {
	w, h := r.right-r.left, r.bottom-r.top
	mdc, _, _ := procCreateCompatibleDC.Call(hdc)
	bmp, _, _ := procCreateCompatibleBitmap.Call(hdc, uintptr(max(w, 1)), uintptr(max(h, 1)))
	if mdc == 0 || bmp == 0 {
		if bmp != 0 {
			procDeleteObject.Call(bmp)
		}
		if mdc != 0 {
			procDeleteDC.Call(mdc)
		}
		draw(hdc, r) // (straight on screen)
		return
	}
	old, _, _ := procSelectObject.Call(mdc, bmp)
	draw(mdc, rect{0, 0, w, h})
	procBitBlt.Call(hdc, uintptr(r.left), uintptr(r.top), uintptr(w), uintptr(h), mdc, 0, 0, srcCopy)
	procSelectObject.Call(mdc, old)
	procDeleteObject.Call(bmp)
	procDeleteDC.Call(mdc)
}
