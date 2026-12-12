//go:build windows

package main

// Windows side of the timed key press: the QueryPerformanceCounter clock and
// SendInput (the same virtual-key + scan-code press the game accepted before).

import (
	"fmt"
	"sync/atomic"
	"syscall"
	"unsafe"
)

var (
	procSendInput             = modUser.NewProc("SendInput")
	procMapVirtualKeyW        = modUser.NewProc("MapVirtualKeyW")
	procSetConsoleCtrlHandler = modK32.NewProc("SetConsoleCtrlHandler")
	gExitPresser              atomic.Pointer[Presser]
)

// ReleaseOnExit lets go of a held key (and lets files being written finish)
// if the console window is closed, or Ctrl+C pressed in it, in the middle of
// a hold, so the key can't stay stuck down in the game. Closing the main
// window does the same (shutdown in main_windows.go).
func ReleaseOnExit(p *Presser) {
	gExitPresser.Store(p)
	procSetConsoleCtrlHandler.Call(syscall.NewCallback(func(event uintptr) uintptr {
		shutdown()
		return 0 // carry on closing as usual
	}), 1)
}

type keybdInput struct {
	vk    uint16
	scan  uint16
	flags uint32
	time  uint32
	extra uintptr
}

type keyInput struct {
	typ uint32
	ki  keybdInput
	_   [8]byte // INPUT is the size of its largest member (MOUSEINPUT)
}

const (
	inputKeyboard  = 1
	keyEventExtKey = 0x0001
	keyEventKeyUp  = 0x0002
)

type qpcClock struct{ freq int64 }

func newQPCClock() qpcClock {
	var f int64
	procQPF.Call(uintptr(unsafe.Pointer(&f)))
	return qpcClock{f}
}

func (c qpcClock) Now() int64 {
	var t int64
	procQPC.Call(uintptr(unsafe.Pointer(&t)))
	return t
}

func (c qpcClock) Freq() int64 { return c.freq }

func sendKey(vk int, up bool) error {
	scan, _, _ := procMapVirtualKeyW.Call(uintptr(vk), 0) // MAPVK_VK_TO_VSC
	in := keyInput{typ: inputKeyboard, ki: keybdInput{vk: uint16(vk), scan: uint16(scan)}}
	if up {
		in.ki.flags |= keyEventKeyUp
	}
	if extendedKey(vk) {
		in.ki.flags |= keyEventExtKey
	}
	n, _, err := procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	if n != 1 {
		return fmt.Errorf("Windows blocked it (%v) - if the game runs as administrator, run the detector as administrator too", err)
	}
	return nil
}

// FrameQPC is when the last captured frame appeared on screen (QPC ticks).
func (c *Capturer) FrameQPC() int64 { return gFrameInfo.lastPresentTime }
