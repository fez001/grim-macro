//go:build windows

package main

// Screen capture with the Windows Desktop Duplication API (DXGI 1.2), called
// directly through COM vtables so no C compiler or extra libraries are needed.
// Only the watch area is copied off the graphics card each frame.
//
// All COM out-parameters and structs live in package-level variables: Go never
// moves globals, so passing their addresses to Windows is safe.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

var (
	modDXGI  = syscall.NewLazyDLL("dxgi.dll")
	modD3D11 = syscall.NewLazyDLL("d3d11.dll")
	modK32   = syscall.NewLazyDLL("kernel32.dll")
	modUser  = syscall.NewLazyDLL("user32.dll")

	procCreateDXGIFactory1 = modDXGI.NewProc("CreateDXGIFactory1")
	procD3D11CreateDevice  = modD3D11.NewProc("D3D11CreateDevice")
	procQPC                = modK32.NewProc("QueryPerformanceCounter")
	procQPF                = modK32.NewProc("QueryPerformanceFrequency")
	procBeep               = modK32.NewProc("Beep")
	procGetCurThread       = modK32.NewProc("GetCurrentThread")
	procSetThreadPriority  = modK32.NewProc("SetThreadPriority")
	procGetAsyncKeyState   = modUser.NewProc("GetAsyncKeyState")
	procSetProcessDPIAware = modUser.NewProc("SetProcessDPIAware")
	procSetDpiAwarenessCtx = modUser.NewProc("SetProcessDpiAwarenessContext")
)

type guid struct {
	d1     uint32
	d2, d3 uint16
	d4     [8]byte
}

var (
	iidIDXGIFactory1   = guid{0x770aae78, 0xf26f, 0x4dba, [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	iidIDXGIOutput1    = guid{0x00cddea8, 0x939b, 0x4b83, [8]byte{0xa3, 0x40, 0xa6, 0x85, 0x22, 0x66, 0x66, 0xcc}}
	iidIDXGIOutput5    = guid{0x80a07424, 0xab52, 0x42eb, [8]byte{0x83, 0x3c, 0x0c, 0x42, 0xfd, 0x28, 0x2d, 0x98}}
	iidID3D11Texture2D = guid{0x6f15aaf2, 0xd208, 0x4e89, [8]byte{0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c}}
)

const (
	dxgiErrNotFound      = 0x887A0002
	dxgiErrUnsupported   = 0x887A0004
	dxgiErrNotAvailable  = 0x887A0022
	dxgiErrAccessLost    = 0x887A0026
	dxgiErrWaitTimeout   = 0x887A0027
	eAccessDenied        = 0x80070005
	d3d11UsageStaging    = 3
	d3d11CPUAccessRead   = 0x20000
	d3d11MapRead         = 1
	d3d11SDKVersion      = 7
	d3dDriverTypeUnknown = 0
)

// vtable indices
const (
	vtQueryInterface = 0
	vtRelease        = 2
	// IDXGIFactory1
	vtEnumAdapters1 = 12
	// IDXGIAdapter
	vtEnumOutputs = 7
	// IDXGIOutput
	vtOutputGetDesc = 7
	// IDXGIOutput1
	vtDuplicateOutput = 22
	// IDXGIOutput5
	vtDuplicateOutput1 = 26
	// ID3D11Texture2D
	vtTexGetDesc = 10
	// IDXGIOutputDuplication
	vtDuplGetDesc  = 7
	vtAcquireNext  = 8
	vtReleaseFrame = 14
	// ID3D11Device
	vtCreateTexture2D = 5
	// ID3D11DeviceContext
	vtMap                   = 14
	vtUnmap                 = 15
	vtCopySubresourceRegion = 46
	vtCopyResource          = 47
)

func comCall(obj uintptr, idx int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(obj))
	fn := *(*uintptr)(unsafe.Pointer(vtbl + uintptr(idx)*unsafe.Sizeof(uintptr(0))))
	all := make([]uintptr, 0, 9)
	all = append(all, obj)
	all = append(all, args...)
	r, _, _ := syscall.SyscallN(fn, all...)
	return r
}

// comFn returns a method pointer, so hot-path calls can use SyscallN directly.
func comFn(obj uintptr, idx int) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(obj))
	return *(*uintptr)(unsafe.Pointer(vtbl + uintptr(idx)*unsafe.Sizeof(uintptr(0))))
}

func release(obj *uintptr) {
	if *obj != 0 {
		comCall(*obj, vtRelease)
		*obj = 0
	}
}

func failed(hr uintptr) bool { return int32(uint32(hr)) < 0 }

func hrErr(what string, hr uintptr) error {
	return fmt.Errorf("%s failed (HRESULT 0x%08X)", what, uint32(hr))
}

type rect struct{ left, top, right, bottom int32 }

type outputDesc struct {
	deviceName [32]uint16
	coords     rect
	attached   int32
	rotation   uint32
	monitor    uintptr
}

type duplDesc struct {
	width, height  uint32
	refreshNum     uint32
	refreshDen     uint32
	format         uint32
	scanline       uint32
	scaling        uint32
	rotation       uint32
	inSystemMemory int32
}

type frameInfo struct {
	lastPresentTime     int64
	lastMouseUpdateTime int64
	accumulatedFrames   uint32
	rectsCoalesced      int32
	protectedMasked     int32
	ptrX, ptrY          int32
	ptrVisible          int32
	totalMetadataSize   uint32
	pointerShapeSize    uint32
	_                   [8]byte
}

type tex2DDesc struct {
	width, height, mipLevels, arraySize, format uint32
	sampleCount, sampleQuality                  uint32
	usage, bindFlags, cpuAccess, miscFlags      uint32
}

type d3dBox struct{ left, top, front, right, bottom, back uint32 }

type mappedSub struct {
	data       unsafe.Pointer
	rowPitch   uint32
	depthPitch uint32
}

// globals used as COM out-params (never moved by Go)
var (
	gFactory, gAdapter, gOutput, gDevice, gContext uintptr
	gOutput1, gDupl, gResource, gTexture           uintptr
	gOutput5                                       uintptr
	gWantFormats                                   = [1]uint32{fmtB8G8R8A8}
	gSrcDesc                                       tex2DDesc
	gStaging, gFullStaging                         uintptr
	gFeatureLevel                                  uint32
	gOutDesc                                       outputDesc
	gDuplDesc                                      duplDesc
	gFrameInfo                                     frameInfo
	gTexDesc                                       tex2DDesc
	gBox                                           d3dBox
	gMapped                                        mappedSub
	gQPC                                           int64
	gQPF                                           int64
)

func ListMonitors() ([]Monitor, error) {
	if err := procCreateDXGIFactory1.Find(); err != nil {
		return nil, errors.New("this needs Windows 8 or newer (dxgi.dll CreateDXGIFactory1 not found)")
	}
	release(&gFactory)
	hr, _, _ := procCreateDXGIFactory1.Call(uintptr(unsafe.Pointer(&iidIDXGIFactory1)), uintptr(unsafe.Pointer(&gFactory)))
	if failed(hr) {
		return nil, hrErr("CreateDXGIFactory1", hr)
	}
	var mons []Monitor
	for ai := uintptr(0); ; ai++ {
		gAdapter = 0
		hr = comCall(gFactory, vtEnumAdapters1, ai, uintptr(unsafe.Pointer(&gAdapter)))
		if uint32(hr) == dxgiErrNotFound {
			break
		}
		if failed(hr) {
			return nil, hrErr("EnumAdapters1", hr)
		}
		adapter := gAdapter
		for oi := uintptr(0); ; oi++ {
			gOutput = 0
			hr = comCall(adapter, vtEnumOutputs, oi, uintptr(unsafe.Pointer(&gOutput)))
			if uint32(hr) == dxgiErrNotFound {
				break
			}
			if failed(hr) {
				break
			}
			comCall(gOutput, vtOutputGetDesc, uintptr(unsafe.Pointer(&gOutDesc)))
			c := gOutDesc.coords
			comCall(adapter, 1) // AddRef: each monitor keeps its adapter alive
			mons = append(mons, Monitor{
				Name: syscall.UTF16ToString(gOutDesc.deviceName[:]),
				X:    int(c.left), Y: int(c.top),
				W: int(c.right - c.left), H: int(c.bottom - c.top),
				Primary: c.left == 0 && c.top == 0,
				adapter: adapter, output: gOutput,
			})
		}
		release(&adapter)
	}
	return mons, nil
}

type Capturer struct {
	mon        Monitor
	ScreenW    int
	ScreenH    int
	ROIX, ROIY int
	ROIW, ROIH int
	roiBuf     []byte // ROI as tightly packed BGRA8 (after conversion)
	srcFmt     uint32 // pixel layout we convert from
	stagFmt    uint32 // DXGI format of the staging textures
	srcBpp     int    // bytes per source pixel (4 for 8/10-bit, 8 for float16)
	duplFmt    uint32 // format the duplication reported
	texFmt     uint32 // format of the last frame texture actually received
	method     string // which capture call worked
	rawSample  [8]byte
	qpcToMs    float64
}

// setFormat records how to read textures of DXGI format f.
func (c *Capturer) setFormat(f uint32) error {
	st, conv, bpp, ok := classifyFormat(f)
	if !ok {
		return fmt.Errorf("unsupported screen format %d", f)
	}
	c.stagFmt, c.srcFmt, c.srcBpp = st, conv, bpp
	return nil
}

func NewCapturer(m Monitor, cfg Config) (*Capturer, error) {
	c := &Capturer{mon: m}
	procQPF.Call(uintptr(unsafe.Pointer(&gQPF)))
	c.qpcToMs = 1000.0 / float64(gQPF)

	hr, _, _ := procD3D11CreateDevice.Call(m.adapter, d3dDriverTypeUnknown, 0, 0, 0, 0, d3d11SDKVersion,
		uintptr(unsafe.Pointer(&gDevice)), uintptr(unsafe.Pointer(&gFeatureLevel)), uintptr(unsafe.Pointer(&gContext)))
	if failed(hr) {
		return nil, hrErr("D3D11CreateDevice", hr)
	}
	if err := c.startDuplication(); err != nil {
		return nil, err
	}
	c.ScreenW, c.ScreenH = int(gDuplDesc.width), int(gDuplDesc.height)
	if gDuplDesc.rotation > 1 {
		return nil, errors.New("rotated (portrait) monitors aren't supported")
	}
	c.ROIX, c.ROIY, c.ROIW, c.ROIH = cfg.ROIPixels(c.ScreenW, c.ScreenH)
	c.roiBuf = make([]byte, c.ROIW*c.ROIH*4)

	if err := c.createStaging(); err != nil {
		return nil, err
	}
	gBox = d3dBox{left: uint32(c.ROIX), top: uint32(c.ROIY), front: 0,
		right: uint32(c.ROIX + c.ROIW), bottom: uint32(c.ROIY + c.ROIH), back: 1}
	return c, nil
}

// createStaging (re)creates the CPU-readable copy of the watch area in the
// screen's current format. The full-screen one is recreated on demand.
func (c *Capturer) createStaging() error {
	release(&gStaging)
	release(&gFullStaging)
	gTexDesc = tex2DDesc{width: uint32(c.ROIW), height: uint32(c.ROIH), mipLevels: 1, arraySize: 1,
		format: c.stagFmt, sampleCount: 1, usage: d3d11UsageStaging, cpuAccess: d3d11CPUAccessRead}
	hr := comCall(gDevice, vtCreateTexture2D, uintptr(unsafe.Pointer(&gTexDesc)), 0, uintptr(unsafe.Pointer(&gStaging)))
	if failed(hr) {
		return hrErr("CreateTexture2D (watch area)", hr)
	}
	return nil
}

func (c *Capturer) startDuplication() error {
	release(&gDupl)
	if gOutput1 == 0 {
		hr := comCall(c.mon.output, vtQueryInterface, uintptr(unsafe.Pointer(&iidIDXGIOutput1)), uintptr(unsafe.Pointer(&gOutput1)))
		if failed(hr) {
			return hrErr("IDXGIOutput1 (needs Windows 8+)", hr)
		}
	}
	// Preferred: DuplicateOutput1 asking for plain 8-bit BGRA, so Windows itself
	// converts a 16-bit / HDR / auto-color-managed desktop (like OBS does).
	// Needs Windows 10 1703+ and per-monitor DPI awareness; else fall back.
	var hr uintptr
	c.method = ""
	if gOutput5 == 0 {
		comCall(c.mon.output, vtQueryInterface, uintptr(unsafe.Pointer(&iidIDXGIOutput5)), uintptr(unsafe.Pointer(&gOutput5)))
	}
	if gOutput5 != 0 {
		hr = comCall(gOutput5, vtDuplicateOutput1, gDevice, 0, 1,
			uintptr(unsafe.Pointer(&gWantFormats[0])), uintptr(unsafe.Pointer(&gDupl)))
		if !failed(hr) {
			c.method = "DuplicateOutput1"
		} else {
			c.method = fmt.Sprintf("DuplicateOutput (DuplicateOutput1 failed 0x%08X)", uint32(hr))
			gDupl = 0
		}
	}
	if gDupl == 0 {
		hr = comCall(gOutput1, vtDuplicateOutput, gDevice, uintptr(unsafe.Pointer(&gDupl)))
		if c.method == "" {
			c.method = "DuplicateOutput"
		}
	}
	switch uint32(hr) {
	case 0:
	case dxgiErrUnsupported:
		return errors.New("screen capture isn't supported on this graphics adapter for this monitor (on laptops, try running the game and this program on the same GPU)")
	case dxgiErrNotAvailable:
		return errors.New("too many programs are capturing the screen right now; close one and retry")
	case eAccessDenied:
		return errors.New("access denied (the screen is locked or a UAC prompt is showing)")
	default:
		return hrErr("DuplicateOutput", hr)
	}
	comCall(gDupl, vtDuplGetDesc, uintptr(unsafe.Pointer(&gDuplDesc)))
	c.duplFmt = gDuplDesc.format
	return c.setFormat(gDuplDesc.format)
}

var ErrNoNewFrame = errors.New("no new frame")
var ErrAccessLost = errors.New("access lost")
var ErrResChanged = errors.New("screen resolution changed")

// Next waits for the next new frame (up to timeoutMs) and copies the watch area
// into c.roiBuf. Returns how long ago (ms) the frame was shown on screen.
// If wantFull is set, also returns a full-screen BGRA copy (for F8 screenshots).
func (c *Capturer) Next(timeoutMs uint32, wantFull bool) (ageMs float64, full []byte, pitch int, err error) {
	if gDupl == 0 { // paused (or a restart failed): get it going again first
		return 0, nil, 0, ErrAccessLost
	}
	gResource = 0
	hr, _, _ := syscall.SyscallN(comFn(gDupl, vtAcquireNext), gDupl, uintptr(timeoutMs),
		uintptr(unsafe.Pointer(&gFrameInfo)), uintptr(unsafe.Pointer(&gResource)))
	switch uint32(hr) {
	case 0:
	case dxgiErrWaitTimeout:
		return 0, nil, 0, ErrNoNewFrame
	case dxgiErrAccessLost:
		return 0, nil, 0, ErrAccessLost
	default:
		return 0, nil, 0, hrErr("AcquireNextFrame", hr)
	}
	defer syscall.SyscallN(comFn(gDupl, vtReleaseFrame), gDupl)
	defer release(&gResource)

	if gFrameInfo.lastPresentTime == 0 {
		// only the mouse moved; the image is unchanged
		return 0, nil, 0, ErrNoNewFrame
	}
	gTexture = 0
	hr, _, _ = syscall.SyscallN(comFn(gResource, vtQueryInterface), gResource,
		uintptr(unsafe.Pointer(&iidID3D11Texture2D)), uintptr(unsafe.Pointer(&gTexture)))
	if failed(hr) {
		return 0, nil, 0, hrErr("QueryInterface(ID3D11Texture2D)", hr)
	}
	defer release(&gTexture)

	// Use the format of the texture we actually got, not just what the
	// duplication claimed; a mismatch makes the copy silently do nothing.
	syscall.SyscallN(comFn(gTexture, vtTexGetDesc), gTexture, uintptr(unsafe.Pointer(&gSrcDesc)))
	c.texFmt = gSrcDesc.format
	if st, _, _, ok := classifyFormat(gSrcDesc.format); !ok {
		return 0, nil, 0, fmt.Errorf("unsupported screen texture format %d", gSrcDesc.format)
	} else if st != c.stagFmt {
		c.setFormat(gSrcDesc.format)
		if err := c.createStaging(); err != nil {
			return 0, nil, 0, err
		}
	}

	syscall.SyscallN(comFn(gContext, vtCopySubresourceRegion), gContext, gStaging, 0, 0, 0, 0,
		gTexture, 0, uintptr(unsafe.Pointer(&gBox)))
	if err := c.readStaging(gStaging, c.ROIH, c.ROIW, c.roiBuf); err != nil {
		return 0, nil, 0, err
	}

	if wantFull {
		if gFullStaging == 0 {
			gTexDesc = tex2DDesc{width: uint32(c.ScreenW), height: uint32(c.ScreenH), mipLevels: 1, arraySize: 1,
				format: c.stagFmt, sampleCount: 1, usage: d3d11UsageStaging, cpuAccess: d3d11CPUAccessRead}
			hr = comCall(gDevice, vtCreateTexture2D, uintptr(unsafe.Pointer(&gTexDesc)), 0, uintptr(unsafe.Pointer(&gFullStaging)))
			if failed(hr) {
				return 0, nil, 0, hrErr("CreateTexture2D (screenshot)", hr)
			}
		}
		syscall.SyscallN(comFn(gContext, vtCopyResource), gContext, gFullStaging, gTexture)
		full = make([]byte, c.ScreenW*c.ScreenH*4)
		if err := c.readStaging(gFullStaging, c.ScreenH, c.ScreenW, full); err != nil {
			return 0, nil, 0, err
		}
		pitch = c.ScreenW * 4
	}

	procQPC.Call(uintptr(unsafe.Pointer(&gQPC)))
	ageMs = float64(gQPC-gFrameInfo.lastPresentTime) * c.qpcToMs
	return ageMs, full, pitch, nil
}

// readStaging maps a staging texture and writes rows x w pixels into dst as
// tightly packed BGRA8, converting straight out of the mapped memory if the
// screen uses another format.
func (c *Capturer) readStaging(tex uintptr, rows, w int, dst []byte) error {
	hr, _, _ := syscall.SyscallN(comFn(gContext, vtMap), gContext, tex, 0, d3d11MapRead, 0, uintptr(unsafe.Pointer(&gMapped)))
	if failed(hr) {
		return hrErr("Map", hr)
	}
	srcRow := w * c.srcBpp
	rp := int(gMapped.rowPitch)
	src := unsafe.Slice((*byte)(gMapped.data), rp*(rows-1)+srcRow)
	if tex == gStaging {
		mid := (rows/2)*rp + (w/2)*c.srcBpp
		copy(c.rawSample[:], src[mid:mid+c.srcBpp])
	}
	for y := 0; y < rows; y++ {
		s, d := src[y*rp:y*rp+srcRow], dst[y*w*4:(y+1)*w*4]
		if c.srcFmt == fmtB8G8R8A8 {
			copy(d, s)
		} else {
			convertToBGRA8(c.srcFmt, s, d, w)
		}
	}
	syscall.SyscallN(comFn(gContext, vtUnmap), gContext, tex, 0)
	return nil
}

// Pause stops the screen capture (nothing is copied off the graphics card
// and Windows stops preparing frames for it) until Recover starts it again.
func (c *Capturer) Pause() { release(&gDupl) }

// Accumulated is how many screen frames the last captured frame covers:
// 1, or more if some went by before it was captured.
func (c *Capturer) Accumulated() int { return int(gFrameInfo.accumulatedFrames) }

var procEnumDisplaySettingsW = modUser.NewProc("EnumDisplaySettingsW")

// RefreshHz is the refresh rate Windows runs a monitor at (device name like
// \\.\DISPLAY1), or 0 if it can't be told.
func RefreshHz(device string) int {
	var dm [220]byte                                        // DEVMODEW
	binary.LittleEndian.PutUint16(dm[68:], uint16(len(dm))) // dmSize
	name, err := syscall.UTF16PtrFromString(device)
	if err != nil {
		return 0
	}
	const enumCurrentSettings = 0xFFFFFFFF
	if r, _, _ := procEnumDisplaySettingsW.Call(uintptr(unsafe.Pointer(name)), enumCurrentSettings, uintptr(unsafe.Pointer(&dm[0]))); r == 0 {
		return 0
	}
	if hz := int(binary.LittleEndian.Uint32(dm[184:])); hz > 1 { // dmDisplayFrequency (0 or 1 = "the default")
		return hz
	}
	return 0
}

// Paused reports whether the capture is stopped.
func (c *Capturer) Paused() bool { return gDupl == 0 }

// FrameMs is when the last captured frame was put on screen, on the NowMs
// clock (NowMs itself if Windows gave no usable time; see presentMs).
func (c *Capturer) FrameMs() int64 {
	var q int64
	procQPC.Call(uintptr(unsafe.Pointer(&q)))
	return presentMs(gFrameInfo.lastPresentTime, q, gQPF, q*1000/gQPF)
}

// Recover re-creates the duplication after "access lost" (resolution change,
// fullscreen switch, UAC prompt...) or a Pause. Retries until it works.
func (c *Capturer) Recover() error {
	oldFmt, oldDupl := c.srcFmt, c.duplFmt
	err := c.startDuplication()
	if err == nil && (int(gDuplDesc.width) != c.ScreenW || int(gDuplDesc.height) != c.ScreenH) {
		return fmt.Errorf("%w to %dx%d; restart the detector", ErrResChanged, gDuplDesc.width, gDuplDesc.height)
	}
	if err == nil && c.srcFmt != oldFmt {
		// HDR / color mode switched: the staging textures must match the new format.
		err = c.createStaging()
		// Only a real switch is worth a line. With a 16-bit desktop, Windows
		// reports 16-bit but hands over the 8-bit frames asked for (Next then
		// reads those), so every restart (each arming) looked like a switch.
		if err == nil && c.duplFmt != oldDupl {
			logMsg(logWarn, "Screen format changed to "+c.FormatName())
		}
	}
	return err
}

func NowMs() int64 {
	var c int64 // local: safe to call from the alert timer too
	procQPC.Call(uintptr(unsafe.Pointer(&c)))
	return c * 1000 / gQPF
}

func Beep(hz, ms int) { procBeep.Call(uintptr(hz), uintptr(ms)) }

// KeyDown reports whether a key is currently held down.
func KeyDown(vk int) bool {
	r, _, _ := procGetAsyncKeyState.Call(uintptr(vk))
	return r&0x8000 != 0
}

func RaiseThreadPriority() {
	h, _, _ := procGetCurThread.Call()
	procSetThreadPriority.Call(h, 2) // THREAD_PRIORITY_HIGHEST
}

// MakeDPIAware asks for per-monitor DPI awareness (needed for
// DuplicateOutput1), falling back to the older system-wide call.
func MakeDPIAware() {
	if procSetDpiAwarenessCtx.Find() == nil {
		r, _, _ := procSetDpiAwarenessCtx.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2 = -4
		if r != 0 {
			return
		}
	}
	procSetProcessDPIAware.Call()
}

// Diag describes how capture is set up, for troubleshooting.
func (c *Capturer) Diag() string {
	mid := ((c.ROIH/2)*c.ROIW + c.ROIW/2) * 4
	return fmt.Sprintf("method %s | reported format %d | frame format %d | reading as %s | raw center pixel % x | converted BGR %v",
		c.method, c.duplFmt, c.texFmt, c.FormatName(), c.rawSample[:c.srcBpp], c.roiBuf[mid:mid+3])
}

// Black reports whether the watch area is completely black (checks a grid).
func (c *Capturer) Black() bool {
	b := c.roiBuf
	for i := 0; i+2 < len(b); i += 4 * 97 {
		if b[i]|b[i+1]|b[i+2] > 4 {
			return false
		}
	}
	return true
}

// UpdateROI recalculates the watch area from a changed config and rebuilds
// the staging texture and copy region. Call this after changing cfg.ROI*.
func (c *Capturer) UpdateROI(cfg Config) {
	c.ROIX, c.ROIY, c.ROIW, c.ROIH = cfg.ROIPixels(c.ScreenW, c.ScreenH)
	c.roiBuf = make([]byte, c.ROIW*c.ROIH*4)
	release(&gStaging)
	release(&gFullStaging)
	gTexDesc = tex2DDesc{width: uint32(c.ROIW), height: uint32(c.ROIH), mipLevels: 1, arraySize: 1,
		format: c.stagFmt, sampleCount: 1, usage: d3d11UsageStaging, cpuAccess: d3d11CPUAccessRead}
	comCall(gDevice, vtCreateTexture2D, uintptr(unsafe.Pointer(&gTexDesc)), 0, uintptr(unsafe.Pointer(&gStaging)))
	gBox = d3dBox{left: uint32(c.ROIX), top: uint32(c.ROIY), front: 0,
		right: uint32(c.ROIX + c.ROIW), bottom: uint32(c.ROIY + c.ROIH), back: 1}
}

// FormatName returns a human-readable name for the captured screen format.
func (c *Capturer) FormatName() string {
	switch c.srcFmt {
	case fmtB8G8R8A8:
		return "B8G8R8A8"
	case fmtR16G16B16A16Float:
		return "R16G16B16A16_FLOAT (converting to 8-bit)"
	case fmtR10G10B10A2Unorm:
		return "R10G10B10A2 (converting to 8-bit)"
	case fmtR8G8B8A8Unorm:
		return "R8G8B8A8 (swapping channels)"
	default:
		return fmt.Sprintf("format %d", c.srcFmt)
	}
}

// HDR: Windows' own colour space for the watched monitor (IDXGIOutput6,
// Windows 10 1803+), not a guess from the pixels.
var (
	iidIDXGIOutput6 = guid{0x068346e8, 0xaaec, 0x4b84, [8]byte{0xad, 0xd7, 0x13, 0x7f, 0x51, 0x3f, 0x77, 0xa1}}
	gOutput6        uintptr
	gOutDesc1       [256]byte // DXGI_OUTPUT_DESC1 (ColorSpace at byte 100 on 64-bit)
)

const (
	vtOutputGetDesc1    = 27
	dxgiColorSpaceHDR10 = 12 // DXGI_COLOR_SPACE_RGB_FULL_G2084_NONE_P2020
)

// HDR reports whether the watched monitor is in HDR (ok false: Windows
// couldn't say). Call on the capture's thread.
func (c *Capturer) HDR() (on, ok bool) {
	if c == nil || c.mon.output == 0 {
		return false, false
	}
	gOutput6 = 0
	if hr := comCall(c.mon.output, vtQueryInterface, uintptr(unsafe.Pointer(&iidIDXGIOutput6)), uintptr(unsafe.Pointer(&gOutput6))); failed(hr) || gOutput6 == 0 {
		return false, false
	}
	defer release(&gOutput6)
	if hr := comCall(gOutput6, vtOutputGetDesc1, uintptr(unsafe.Pointer(&gOutDesc1[0]))); failed(hr) {
		return false, false
	}
	cs := *(*uint32)(unsafe.Pointer(&gOutDesc1[100]))
	return cs == dxgiColorSpaceHDR10, true
}
