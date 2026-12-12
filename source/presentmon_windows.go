//go:build windows

package main

// PresentMon (Intel's open-source frame-timing tool, not shipped inside
// the app: put PresentMon*.exe next to SpawnDetector.exe) reads Destiny 2's
// own frame data during the in-game sample: the frames the game renders
// and the ones frame generation adds. It uses Windows event tracing, which
// needs admin rights unless the user is in Performance Log Users, so it's
// run normally first and, if that gives nothing, once with the Windows
// admin prompt.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"
)

var (
	procShellExecuteExW     = modShell.NewProc("ShellExecuteExW")
	procWaitForSingleObject = modK32.NewProc("WaitForSingleObject")
	procGetExitCodeProcess  = modK32.NewProc("GetExitCodeProcess")
)

// shellExecuteInfo is SHELLEXECUTEINFOW.
type shellExecuteInfo struct {
	size      uint32
	mask      uint32
	hwnd      uintptr
	verb      *uint16
	file      *uint16
	params    *uint16
	dir       *uint16
	show      int32
	instApp   uintptr
	idList    uintptr
	class     *uint16
	keyClass  uintptr
	hotKey    uint32
	iconOrMon uintptr
	process   uintptr
}

const (
	seeMaskNoCloseProcess = 0x40
	seeMaskNoAsync        = 0x100
	seeMaskFlagNoUI       = 0x400
	presentMonSeconds     = 5
)

// findPresentMon looks for PresentMon*.exe next to the app (or in a
// PresentMon folder there).
func findPresentMon(dir string) string {
	for _, pat := range []string{"PresentMon*.exe", filepath.Join("PresentMon", "PresentMon*.exe")} {
		if m, _ := filepath.Glob(filepath.Join(dir, pat)); len(m) > 0 {
			return m[0]
		}
	}
	return ""
}

// runPresentMon samples Destiny 2 for a few seconds and parses the result.
func runPresentMon(dir string) (*PresentMonResult, error) {
	exe := findPresentMon(dir)
	if exe == "" {
		return nil, errNoPresentMon
	}
	out := filepath.Join(os.TempDir(), fmt.Sprintf("spawndetector_presentmon_%d.csv", time.Now().UnixNano()))
	defer os.Remove(out)
	args := fmt.Sprintf(`--process_name destiny2.exe --output_file "%s" --timed %d --terminate_after_timed --no_console_stats --track_frame_type --stop_existing_session`, out, presentMonSeconds)
	var lastErr error
	for _, verb := range []string{"open", "runas"} {
		os.Remove(out)
		if err := shellRunWait(verb, exe, args, 30*time.Second); err != nil {
			lastErr = err
			continue
		}
		f, err := os.Open(out)
		if err != nil {
			lastErr = errors.New("PresentMon wrote no data (is Destiny 2 running?)")
			continue
		}
		res, err := parsePresentMon(f)
		f.Close()
		if err == nil && res.Rows > 0 {
			return &res, nil
		}
		lastErr = errors.New("PresentMon saw no frames from Destiny 2")
	}
	return nil, lastErr
}

// shellRunWait runs exe hidden (verb runas: with the admin prompt) and waits.
func shellRunWait(verb, exe, args string, timeout time.Duration) error {
	v, _ := syscall.UTF16PtrFromString(verb)
	f, _ := syscall.UTF16PtrFromString(exe)
	p, _ := syscall.UTF16PtrFromString(args)
	d, _ := syscall.UTF16PtrFromString(filepath.Dir(exe))
	sei := shellExecuteInfo{mask: seeMaskNoCloseProcess | seeMaskNoAsync | seeMaskFlagNoUI, verb: v, file: f, params: p, dir: d, show: 0}
	sei.size = uint32(unsafe.Sizeof(sei))
	if r, _, err := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei))); r == 0 {
		return fmt.Errorf("couldn't start PresentMon: %v", err)
	}
	if sei.process == 0 {
		return errors.New("PresentMon didn't start")
	}
	defer procCloseHandle.Call(sei.process)
	if r, _, _ := procWaitForSingleObject.Call(sei.process, uintptr(timeout.Milliseconds())); r != 0 {
		return errors.New("PresentMon didn't finish in time")
	}
	var code uint32
	procGetExitCodeProcess.Call(sei.process, uintptr(unsafe.Pointer(&code)))
	if code != 0 {
		return fmt.Errorf("PresentMon stopped with code %d", code)
	}
	return nil
}
