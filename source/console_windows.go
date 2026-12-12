//go:build windows

package main

// The optional console window ("Show console window" in the main window),
// with the same lines as the activity list. The program is built as a window
// program, so it has no console of its own: one is opened when this is
// turned on and let go when it's turned off. The main window writes to it
// from its own thread, never from the detection loop or the key press.

import (
	"errors"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	procAllocConsole     = modK32.NewProc("AllocConsole")
	procFreeConsole      = modK32.NewProc("FreeConsole")
	procGetConsoleWindow = modK32.NewProc("GetConsoleWindow")
	procSetConsoleTitleW = modK32.NewProc("SetConsoleTitleW")
	procGetConsoleMode   = modK32.NewProc("GetConsoleMode")
	procSetConsoleMode   = modK32.NewProc("SetConsoleMode")
	procWriteConsoleW    = modK32.NewProc("WriteConsoleW")
	procCreateFileW      = modK32.NewProc("CreateFileW")
	procCloseHandle      = modK32.NewProc("CloseHandle")
	procGetSystemMenu    = modUser.NewProc("GetSystemMenu")
	procDeleteMenu       = modUser.NewProc("DeleteMenu")
)

const (
	genericRead        = 0x80000000
	genericWrite       = 0x40000000
	fileShareRead      = 0x1
	fileShareWrite     = 0x2
	openExisting       = 3
	enableQuickEdit    = 0x0040
	enableExtendedFlag = 0x0080
	scClose            = 0xF060
	mfByCommand        = 0x0
)

var (
	conMu  sync.Mutex
	conOut uintptr // CONOUT$ while the console is open, else 0
)

func openConsoleFile(name string) uintptr {
	n, _ := syscall.UTF16PtrFromString(name)
	h, _, _ := procCreateFileW.Call(uintptr(unsafe.Pointer(n)), genericRead|genericWrite,
		fileShareRead|fileShareWrite, 0, openExisting, 0, 0)
	if h == ^uintptr(0) { // INVALID_HANDLE_VALUE
		return 0
	}
	return h
}

// consoleOpen reports whether the console window is shown.
func consoleOpen() bool {
	conMu.Lock()
	defer conMu.Unlock()
	return conOut != 0
}

// detachConsole lets go of a console the program started with (only a build
// made without -H windowsgui has one), so there's none unless it's wanted.
func detachConsole() {
	if w, _, _ := procGetConsoleWindow.Call(); w != 0 {
		procFreeConsole.Call()
	}
}

// showConsole opens the console window and writes lines (what has been
// logged so far) to it. Closing a console ends the program attached to it,
// so unless closable its X is taken away: it's closed from the main window.
func showConsole(lines []logLine, closable bool) error {
	conMu.Lock()
	defer conMu.Unlock()
	if conOut != 0 {
		return nil
	}
	if r, _, err := procAllocConsole.Call(); r == 0 {
		if w, _, _ := procGetConsoleWindow.Call(); w == 0 { // (else: already has one)
			return errors.New("could not open a console window: " + err.Error())
		}
	}
	if conOut = openConsoleFile("CONOUT$"); conOut == 0 {
		procFreeConsole.Call()
		return errors.New("could not write to the console window")
	}
	title, _ := syscall.UTF16PtrFromString("Spawn Detector - console")
	procSetConsoleTitleW.Call(uintptr(unsafe.Pointer(title)))
	// Selecting text in a console normally holds up everything written to it
	// until the selection ends: turn that off.
	if in := openConsoleFile("CONIN$"); in != 0 {
		var mode uint32
		if r, _, _ := procGetConsoleMode.Call(in, uintptr(unsafe.Pointer(&mode))); r != 0 {
			procSetConsoleMode.Call(in, uintptr(mode&^enableQuickEdit|enableExtendedFlag))
		}
		procCloseHandle.Call(in)
	}
	if !closable {
		if w, _, _ := procGetConsoleWindow.Call(); w != 0 {
			if m, _, _ := procGetSystemMenu.Call(w, 0); m != 0 {
				procDeleteMenu.Call(m, scClose, mfByCommand)
			}
		}
	}
	writeConsoleLocked(lines)
	return nil
}

// hideConsole closes the console window.
func hideConsole() {
	conMu.Lock()
	defer conMu.Unlock()
	if conOut == 0 {
		return
	}
	procCloseHandle.Call(conOut)
	conOut = 0
	procFreeConsole.Call()
}

// consoleWrite writes lines to the console window if it's shown.
func consoleWrite(lines []logLine) {
	conMu.Lock()
	writeConsoleLocked(lines)
	conMu.Unlock()
}

func writeConsoleLocked(lines []logLine) {
	if conOut == 0 || len(lines) == 0 {
		return
	}
	u := utf16.Encode([]rune(joinLines(lines)))
	for len(u) > 0 {
		var done uint32
		n := min(len(u), 16384) // WriteConsole has a limit per call
		r, _, _ := procWriteConsoleW.Call(conOut, uintptr(unsafe.Pointer(&u[0])), uintptr(n), uintptr(unsafe.Pointer(&done)), 0)
		if r == 0 || done == 0 {
			return
		}
		u = u[done:]
	}
}

// consoleFallback shows everything in a console when the main window can't
// be opened (as before v3.4): what has been logged so far, then each new
// line as it comes. Closing it quits, as it did then.
func consoleFallback() {
	lines, n := gLog.since(0, nil)
	if showConsole(lines, true) != nil {
		return
	}
	var mu sync.Mutex
	gLog.setNotify(func() {
		mu.Lock()
		var l []logLine
		l, n = gLog.since(n, nil)
		consoleWrite(l)
		mu.Unlock()
	})
}
