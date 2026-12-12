//go:build windows && amd64

package main

// Compile-time checks that the structs handed to Windows have exactly the
// sizes Windows expects on 64-bit (the build fails otherwise). No code.

import "unsafe"

const (
	_ = uint(unsafe.Sizeof(keyInput{})) - 40      // INPUT
	_ = 40 - uint(unsafe.Sizeof(keyInput{}))      //
	_ = uint(unsafe.Sizeof(actCtxW{})) - 56       // ACTCTXW
	_ = 56 - uint(unsafe.Sizeof(actCtxW{}))       //
	_ = uint(unsafe.Sizeof(wndClassEx{})) - 80    // WNDCLASSEXW
	_ = 80 - uint(unsafe.Sizeof(wndClassEx{}))    //
	_ = uint(unsafe.Sizeof(winMsg{})) - 48        // MSG
	_ = 48 - uint(unsafe.Sizeof(winMsg{}))        //
	_ = uint(unsafe.Sizeof(drawItem{})) - 64      // DRAWITEMSTRUCT
	_ = 64 - uint(unsafe.Sizeof(drawItem{}))      //
	_ = uint(unsafe.Sizeof(paintStruct{})) - 72   // PAINTSTRUCT
	_ = 72 - uint(unsafe.Sizeof(paintStruct{}))   //
	_ = uint(unsafe.Sizeof(rect{})) - 16          // RECT
	_ = 16 - uint(unsafe.Sizeof(rect{}))          //
	_ = uint(unsafe.Sizeof(measureItem{})) - 32   // MEASUREITEMSTRUCT
	_ = 32 - uint(unsafe.Sizeof(measureItem{}))   //
	_ = uint(unsafe.Sizeof(chooseColor{})) - 72   // CHOOSECOLORW
	_ = 72 - uint(unsafe.Sizeof(chooseColor{}))   //
	_ = uint(unsafe.Sizeof(minMaxInfo{})) - 40    // MINMAXINFO
	_ = 40 - uint(unsafe.Sizeof(minMaxInfo{}))    //
	_ = uint(unsafe.Sizeof(openFileName{})) - 152 // OPENFILENAMEW
	_ = 152 - uint(unsafe.Sizeof(openFileName{})) //
	_ = uint(unsafe.Sizeof(bitmapInfo{})) - 44    // BITMAPINFO (one colour)
	_ = 44 - uint(unsafe.Sizeof(bitmapInfo{}))    //
	_ = uint(unsafe.Sizeof(windowPos{})) - 40     // WINDOWPOS
	_ = 40 - uint(unsafe.Sizeof(windowPos{}))     //
)
