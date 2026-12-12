//go:build windows

package main

// Spawn detector: watches one area of the screen and beeps the moment a burst
// of dark shards (the add spawn effect) appears there. Everything it reports
// goes to the activity list in the main window (log.go), and to the console
// only if that's turned on.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	procMessageBoxW = modUser.NewProc("MessageBoxW")
	gSaving         atomic.Int32 // clips, snapshots and screenshots being written
	gShutdown       sync.Once
)

// keyEdge turns a polled key into one "pressed" event per press.
type keyEdge struct {
	vk  int // 0 = off
	was bool
}

// pressed reports a new press; while !active the key is tracked but ignored.
func (k *keyEdge) pressed(active bool) bool {
	if k.vk == 0 {
		return false
	}
	down := KeyDown(k.vk)
	p := down && !k.was && active
	k.was = down
	return p
}

func (k *keyEdge) set(vk int) {
	if vk != k.vk {
		k.vk, k.was = vk, vk != 0 && KeyDown(vk) // a key already held doesn't count as a press
	}
}

// inBackground writes a file on its own goroutine; quitting waits for it.
func inBackground(f func()) {
	gSaving.Add(1)
	go func() {
		defer gSaving.Add(-1)
		lowPriority()
		f()
	}()
}

// lowPriority puts the calling goroutine on a thread of its own at below
// normal priority, so saving files (compressing a clip takes a fraction of
// a second of CPU) never takes CPU time from the game or the detection loop.
// The thread ends with the goroutine.
func lowPriority() {
	runtime.LockOSThread()
	h, _, _ := procGetCurThread.Call()
	procSetThreadPriority.Call(h, ^uintptr(0)) // THREAD_PRIORITY_BELOW_NORMAL (-1)
}

// shutdown lets go of a held key and gives files being written up to 3 s
// to finish. Runs once, whichever way the program ends.
func shutdown() {
	gShutdown.Do(func() {
		if p := gExitPresser.Load(); p != nil {
			if vk := p.Held(); vk != 0 {
				sendKey(vk, true)
			}
		}
		for i := 0; i < 300 && gSaving.Load() > 0; i++ {
			time.Sleep(10 * time.Millisecond)
		}
	})
}

// quit ends the program (the main window was closed).
func quit() {
	shutdown()
	os.Exit(0)
}

// showError shows a message box (there's no console to print to).
func showError(text string) {
	t, _ := syscall.UTF16PtrFromString(text)
	c, _ := syscall.UTF16PtrFromString("Spawn Detector")
	const mbIconError, mbSetForeground, mbTopmost = 0x10, 0x10000, 0x40000
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), mbIconError|mbSetForeground|mbTopmost)
}

func main() {
	err := run() // only returns on an error
	shutdown()
	logf(logBad, "ERROR: %v", err)
	showError("ERROR: " + err.Error())
	os.Exit(1)
}

// pressLog shows the key press's messages in the activity list.
func pressLog(s string) {
	k := logInfo
	switch {
	case strings.Contains(s, "FAILED"):
		k = logBad
	case strings.Contains(s, "skipped") || strings.Contains(s, "cancelled"):
		k = logWarn
	case strings.HasPrefix(s, ">>>"):
		k = logEvent
	}
	logMsg(k, s)
}

func run() error {
	MakeDPIAware()
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	logMsg(logInfo, "Spawn Detector "+version)

	cfgPath := filepath.Join(dir, "detector.ini")
	cfg, created, err := LoadConfig(cfgPath)
	if err != nil {
		return fmt.Errorf("detector.ini: %w", err)
	}
	if created {
		logMsg(logInfo, "Created default settings file: "+cfgPath)
	}
	if !cfg.Console {
		detachConsole()
	}

	mons, err := ListMonitors()
	if err != nil {
		return err
	}
	if len(mons) == 0 {
		return errors.New("no monitors found")
	}
	logMsg(logDim, "Monitors:")
	for i, m := range mons {
		tag := ""
		if m.Primary {
			tag = "  (main)"
		}
		logf(logDim, "  %d: %s  %dx%d at (%d,%d)%s", i, m.Name, m.W, m.H, m.X, m.Y, tag)
	}
	if n := cfg.Monitor; n >= len(mons) {
		cfg.Monitor = -1
		logf(logWarn, "WARNING: monitor = %d in detector.ini, but there are only %d monitor(s): watching the main monitor. Pick another next to Save.", n, len(mons))
	}
	pick := watchedMonitor(mons, cfg.Monitor)
	userROI := [4]float64{cfg.ROIX, cfg.ROIY, cfg.ROIW, cfg.ROIH} // (detector.ini's own, kept while tuned)
	if cfg.TunedOn() {
		// Tuned profile: the reference's watch area, locked (tuned.go)
		cfg.ROIX, cfg.ROIY, cfg.ROIW, cfg.ROIH = lockedROI(mons[pick].W, mons[pick].H)
	}

	sc, err := NewCapturer(mons[pick], cfg)
	if err != nil {
		return err
	}
	cfg.SetScreen(sc.ScreenH) // (resolution = auto: the sizes are scaled to this monitor's)
	logf(logInfo, "Watching monitor %d (%dx%d), area x=%d y=%d w=%d h=%d",
		pick, sc.ScreenW, sc.ScreenH, sc.ROIX, sc.ROIY, sc.ROIW, sc.ROIH)
	logf(logInfo, "Screen format: %s  (capture: %s)", sc.FormatName(), sc.method)
	hz := RefreshHz(mons[pick].Name)
	if hz > 0 {
		logf(logInfo, "Monitor refresh rate: %d Hz", hz)
	}
	logMsg(logInfo, ResolutionSummary(cfg))
	if w := ResolutionWarning(cfg, sc.ScreenW, sc.ScreenH); w != "" {
		kind := logDim
		if strings.HasPrefix(w, "WARNING") {
			kind = logWarn
		}
		logMsg(kind, w)
	}
	if cfg.Swatch || cfg.SwatchErr != "" {
		kind := logInfo
		if cfg.Swatch && cfg.SwatchErr != "" {
			kind = logWarn
		}
		logMsg(kind, SwatchSummary(cfg))
	}
	logMsg(logDim, TriggerSummary(cfg.DetSettings()))
	logf(logDim, "No cooldown: ready for the next spawn once the last one has had no new shards for %d ms (rearm_ms).", cfg.RearmMs)
	if s := cfg.DetSettings(); s.MaxPixels > 0 {
		logf(logDim, "Safeguards: max_pixels=%d  bright_shift=%d  max_motion=%d", s.MaxPixels, s.BrightShift, s.MaxMotion)
	}
	// (Arming, disarming and the hotkeys aren't listed: the ARMED / DISARMED
	// label shows the state and the main window shows the keys.)
	keys, press := cfg.Keys, cfg.Press
	logf(logInfo, "%s.", capFirst(PressSummary(press)))
	logMsg(logDim, HowToUse(keys))
	if keys.Arm == 0 {
		logMsg(logWarn, "The arm hotkey is off: turn it on under Hotkeys to be able to arm.")
	}
	armed := cfg.StartArmed

	snapDir := filepath.Join(dir, "snapshots")
	if cfg.SaveSnapshots {
		os.MkdirAll(snapDir, 0755)
	}
	logPath := filepath.Join(dir, "detections.csv")
	const logHeader = "time,shards,clump,shard_pixels,cells,rise,frame_age_ms,processing_us,spawn_started_ms_before,key,key_down_at\n"
	if old, err := os.ReadFile(logPath); err == nil && !strings.HasPrefix(string(old), logHeader) {
		os.Rename(logPath, filepath.Join(dir, "detections_old.csv")) // older column layout
	}
	if _, err := os.Stat(logPath); os.IsNotExist(err) {
		os.WriteFile(logPath, []byte(logHeader), 0644)
	}
	csv := newLineAppender(logPath, &gSaving, lowPriority)

	// The key press first, so closing the window at any point lets go of a held key.
	qclk := newQPCClock()
	pr := NewPresser(qclk, sendKey, pressLog, func() {
		runtime.LockOSThread() // wakes up on time even while the game keeps the CPU busy
		RaiseThreadPriority()
	})
	ReleaseOnExit(pr)

	ov, err := StartOverlay(mons[pick], sc.ROIX, sc.ROIY, sc.ROIW, sc.ROIH, keys.Area, cfg.Layout())
	if err != nil {
		logf(logWarn, "WARNING: on-screen box / watch-area selector unavailable: %v", err)
		ov = nil
	} else if keys.Area != 0 && !ov.HotkeyOK() {
		logf(logWarn, "Note: another program already uses %s; %s may not be able to take the mouse from the game.", KeyName(keys.Area), KeyName(keys.Area))
	}
	if ov != nil {
		ov.SetArmed(armed)
	}

	gQuit = quit
	ui, err := StartSettings(SettingsStart{
		IniPath: cfgPath, Dir: dir, Keys: keys, Press: press, Opts: cfg.Options, WinW: cfg.WindowW, WinH: cfg.WindowH,
		Overlay: ov, Res: [2]int{cfg.Resolution, cfg.SwatchRes}, Area: [4]int{sc.ROIX, sc.ROIY, sc.ROIW, sc.ROIH},
		Screen: ScreenChoice{Mons: mons, Setting: cfg.Monitor, Watching: pick},
		Replay: ReplaySettings{S: cfg.DetSettings(), MinSpecks: cfg.DetSettings().MinSpecks, RearmMs: cfg.RearmMs},
		Tune:   [2]TuneSet{{cfg.Settings.TuneOn, cfg.Settings.TuneCurve}, {cfg.SwatchSet.TuneOn, cfg.SwatchSet.TuneCurve}},
	})
	if err != nil {
		ui = nil
		consoleFallback() // as before v3.4: everything in a console
		logf(logWarn, "WARNING: main window unavailable: %v - hotkeys, the key press and the other settings can still be set in detector.ini.", err)
	}

	runtime.LockOSThread()
	RaiseThreadPriority()

	det := NewDetector(cfg.DetSettings(), sc.ROIW, sc.ROIH)
	if cfg.SaveSnapshots {
		readySnapshots(len(sc.roiBuf), len(det.Flag))
	}
	clipDir := filepath.Join(dir, "clips")
	var rec *clipRecorder
	if cfg.SaveClips {
		os.MkdirAll(clipDir, 0755)
		rec = newClipRecorder(det.w, det.h)
	}
	var (
		ra          = newRearm(cfg.RearmMs, cfg.DetSettings().MinSpecks)
		count       int
		kArm        = keyEdge{vk: keys.Arm}
		kBox        = keyEdge{vk: keys.Box}
		kArea       = keyEdge{vk: keys.Area}
		kShot       = keyEdge{vk: keys.Shot}
		kTest       = keyEdge{vk: keys.Test}
		testing     bool // testing mode: stays armed after a detection (off at every start)
		wantFull    bool
		editing     bool
		covered     bool // a window of the program's is over the watch area (stream_windows.go)
		prevROI     []byte
		lastNow     int64
		blackSince  int64 = -1
		blackWarned bool
		stats       = liveStats{hz: hz}
		pressUntil  time.Time              // the coming key press is done by then (zero: none)
		gate        cadenceGate            // the rails (rails.go): fps 0 = every frame
		railsMon    railsMonitor           // whether they hold on this PC
		accRun      int                    // screen frames since the last checked frame
		kTune       keyEdge                // the Tuning tab's sample key (only while it waits for it)
		smp         liveSample             // the in-game sample (sampleloop_windows.go)
		liveInfo    = map[string]liveDet{} // tuned profile: each clip's live start, for its stamp
		railsAt     int64                  // when the rails were last checked
		railsWas    = true
	)
	gate.reset(cfg.DetSettings().CadenceFps, 0)
	railsMon.reset(cfg.DetSettings().CadenceFps)
	// The stats box and the main window's status line: new numbers four
	// times a second while armed, nothing while disarmed (stats.go).
	showStats := func(v StatsView) {
		if ov != nil {
			ov.SetStats(v)
		}
		if ui != nil {
			ui.SetStats(v)
		}
	}

	lastRes := [2]int{cfg.Resolution, cfg.SwatchRes} // as the main window started with
	lastTune := [2]TuneSet{{cfg.Settings.TuneOn, cfg.Settings.TuneCurve}, {cfg.SwatchSet.TuneOn, cfg.SwatchSet.TuneCurve}}
	for {
		// new settings from the main window
		if ui != nil {
			select {
			case u := <-ui.Updates:
				keys, press = u.Keys, u.Press
				kArm.set(keys.Arm)
				kBox.set(keys.Box)
				kArea.set(keys.Area)
				kShot.set(keys.Shot)
				kTest.set(keys.Test)
				if u.Opts.SaveSnapshots && !cfg.SaveSnapshots {
					os.MkdirAll(snapDir, 0755)
					readySnapshots(len(sc.roiBuf), len(det.Flag))
				}
				switch {
				case u.Opts.SaveClips && rec == nil:
					os.MkdirAll(clipDir, 0755)
					rec = newClipRecorder(det.w, det.h)
				case !u.Opts.SaveClips && rec != nil:
					rec = nil // (a clip still waiting for its last frames isn't saved)
				}
				// (only what changed; the hotkeys aren't listed)
				if u.Press != cfg.Press {
					logf(logInfo, "[Settings] %s.", capFirst(PressSummary(press)))
				}
				if u.Opts != cfg.Options {
					logf(logInfo, "[Settings] %s", OptionsSummary(u.Opts))
				}
				swatchChanged := u.Opts.Swatch != cfg.Swatch || u.Opts.Tuned != cfg.Tuned || u.Retuned
				resChanged := u.Res != lastRes // (a resolution picked in the main window)
				lastRes = u.Res
				tuneChanged := u.Tune != lastTune // (a brightness match saved on the Tuning tab)
				lastTune = u.Tune
				cfg.Options, cfg.Press = u.Opts, u.Press
				if swatchChanged || resChanged || tuneChanged {
					// Swatch custom ticked or unticked, or a resolution picked
					// in the main window (already saved): detect with the new
					// settings from the next frame on (detector_swatch.ini is
					// read again, so edits to it count too).
					cfg.Resolution = u.Res[0]
					cfg.Settings.TuneOn, cfg.Settings.TuneCurve = u.Tune[0].On, u.Tune[0].Curve
					cfg.LoadSwatch(SwatchPath(cfgPath))
					cfg.LoadTuned(TunedPath(cfgPath))
					// the watch area: locked to the reference's while tuned
					x, y, w, h := userROI[0], userROI[1], userROI[2], userROI[3]
					if cfg.TunedOn() {
						x, y, w, h = lockedROI(sc.ScreenW, sc.ScreenH)
					}
					if x != cfg.ROIX || y != cfg.ROIY || w != cfg.ROIW || h != cfg.ROIH {
						cfg.ROIX, cfg.ROIY, cfg.ROIW, cfg.ROIH = x, y, w, h
						sc.UpdateROI(cfg)
						if ov != nil {
							ov.SetROI(sc.ROIX, sc.ROIY, sc.ROIW, sc.ROIH)
						}
						if ui != nil {
							ui.AreaChanged(sc.ROIX, sc.ROIY, sc.ROIW, sc.ROIH)
						}
						prevROI = nil
					}
					wasArmed := armed
					det = NewDetector(cfg.DetSettings(), sc.ROIW, sc.ROIH)
					if wasArmed {
						det.Arm()
					}
					gate.reset(cfg.DetSettings().CadenceFps, 0)
					railsMon.reset(cfg.DetSettings().CadenceFps)
					ra = newRearm(cfg.RearmMs, cfg.DetSettings().MinSpecks)
					if rec != nil {
						rec = newClipRecorder(det.w, det.h)
					}
					if cfg.SaveSnapshots {
						readySnapshots(len(sc.roiBuf), len(det.Flag))
					}
					rs := ReplaySettings{S: cfg.DetSettings(), MinSpecks: cfg.DetSettings().MinSpecks, RearmMs: cfg.RearmMs}
					gReplaySet.Store(&rs)
					kind := logInfo
					if cfg.Swatch && cfg.SwatchErr != "" {
						kind = logWarn
					}
					logMsg(kind, "[Settings] "+SwatchSummary(cfg))
					if resChanged {
						if cfg.SwatchOn() {
							logf(logInfo, "[Settings] detector_swatch.ini's resolution: %s.", FormatResolution(cfg.SwatchRes))
						} else {
							logMsg(logInfo, "[Settings] "+ResolutionSummary(cfg))
						}
					}
					if tuneChanged {
						t := u.Tune[0]
						if cfg.SwatchOn() {
							t = u.Tune[1]
						}
						logMsg(logInfo, "[Settings] Brightness match: "+tuneStatus(t.On, t.Curve)+".")
					}
					logMsg(logDim, TriggerSummary(cfg.DetSettings()))
				}
			default:
			}
		}
		// hotkeys (edge-triggered; paused while the main window has focus)
		active := ui == nil || !ui.Active()
		if kArm.pressed(active) {
			if pr != nil && time.Now().Before(pressUntil) {
				// A key press is still coming (or its key is held): the arm
				// key calls it off and arms again, so a false detection
				// costs nothing.
				pr.Cancel()
				pressUntil = time.Time{}
				armed = true
				if ov != nil {
					ov.SetCountdown(press.Key, time.Time{}, time.Time{}) // (back to ARMED)
				}
				logMsg(logWarn, "["+KeyName(keys.Arm)+"] Key press called off; armed again.")
			} else {
				armed = !armed
			}
			if ov != nil {
				ov.SetArmed(armed)
			}
			if armed {
				det.Arm() // ready from the second frame on (detector.go)
				ra.Reset()
			}
		}
		if ov != nil {
			// The set-area key normally comes straight from Windows to the
			// overlay; poll it only if another program had already claimed it.
			if kArea.pressed(active) && !ov.HotkeyOK() {
				ov.StartEdit()
			}
			if kBox.pressed(active) {
				ov.ToggleBox()
			}
			select {
			case r := <-ov.Results:
				if cfg.TunedOn() {
					logMsg(logWarn, "["+KeyName(keys.Area)+"] The Tuned profile watches the reference's area, so it can't be moved. Untick Use the tuned profile on the Tuning tab to set your own.")
					ov.SetROI(sc.ROIX, sc.ROIY, sc.ROIW, sc.ROIH) // (the box back where it watches)
					break
				}
				x, y, bw, bh := r[0], r[1], r[2], r[3]
				cfg.ROIX = float64(x) / float64(sc.ScreenW)
				cfg.ROIY = float64(y) / float64(sc.ScreenH)
				cfg.ROIW = float64(bw) / float64(sc.ScreenW)
				cfg.ROIH = float64(bh) / float64(sc.ScreenH)
				sc.UpdateROI(cfg)
				det = NewDetector(cfg.DetSettings(), sc.ROIW, sc.ROIH)
				ra = newRearm(cfg.RearmMs, cfg.DetSettings().MinSpecks)
				if rec != nil {
					rec = newClipRecorder(det.w, det.h)
				}
				if cfg.SaveSnapshots {
					readySnapshots(len(sc.roiBuf), len(det.Flag))
				}
				ov.SetROI(sc.ROIX, sc.ROIY, sc.ROIW, sc.ROIH)
				if ui != nil {
					ui.AreaChanged(sc.ROIX, sc.ROIY, sc.ROIW, sc.ROIH) // (a window shown on stream may be over it)
				}
				tag := "[" + KeyName(keys.Area) + "]"
				logf(logGood, "%s Watch area set: x=%d y=%d w=%d h=%d  (roi_x=%.4f roi_y=%.4f roi_w=%.4f roi_h=%.4f)",
					tag, sc.ROIX, sc.ROIY, sc.ROIW, sc.ROIH, cfg.ROIX, cfg.ROIY, cfg.ROIW, cfg.ROIH)
				userROI = [4]float64{cfg.ROIX, cfg.ROIY, cfg.ROIW, cfg.ROIH}
				if err := SaveROI(cfgPath, cfg.ROIX, cfg.ROIY, cfg.ROIW, cfg.ROIH); err != nil {
					logf(logWarn, "%s WARNING: could not save to detector.ini: %v", tag, err)
				} else {
					logMsg(logInfo, tag+" Saved to detector.ini. Click back into the game to keep playing.")
				}
			default:
			}
			if ov.Editing() {
				editing = true
			} else if editing {
				editing = false
				det.Rebaseline() // the view was covered/unfocused for a moment
			}
		}
		// "Show on stream": while one of the program's windows is in front of
		// the game over the watch area, the detector sees that window there,
		// not the game: nothing there counts, and it starts afresh after.
		if c := ui != nil && ui.Covered(); c != covered {
			covered = c
			if !c {
				det.Rebaseline()
				ra.Reset()
			}
		}
		if kTest.pressed(active) {
			testing = !testing
			stats.testing = testing // (the stats box shows TESTING while armed)
			tag := "[" + KeyName(keys.Test) + "]"
			if testing {
				logMsg(logWarn, tag+" Testing mode on: the detector stays armed after a detection. Turn it off before a real run.")
			} else {
				logMsg(logInfo, tag+" Testing mode off: each detection disarms the detector again.")
			}
		}
		if kShot.pressed(active) {
			wantFull = true
		}

		// The Tuning tab's in-game sample (sampleloop_windows.go): the key
		// starts it once the tab asks for it.
		switch gSampleReq.Load() {
		case sampleWait:
			kTune.set(int(gSampleKey.Load()))
			if kTune.pressed(active) {
				smp.begin(lastNow, det.w, det.h, dir)
				gSampleReq.Store(sampleRun)
				logMsg(logInfo, "[Tuning] Sampling: stay in game looking at the spawn area until both bars on the overlay are full (about 10 s).")
			}
		case sampleIdle:
			smp.cancel(ov)
			kTune.set(0)
		}
		if smp.on {
			if out, done := smp.tick(ov, sc); done {
				select {
				case <-gSampleOut:
				default:
				}
				gSampleOut <- out
				gSampleReq.Store(sampleIdle)
				postTuneRun()
				logMsg(logInfo, "[Tuning] Sample done: you can leave the game. See the Tuning tab.")
			}
		}

		// Disarmed (outside the clip recorder's last 0.7 s after a detection)
		// or picking a new area: nothing would be looked at, so the capture
		// is stopped and costs nothing (frameclock.go). Hotkeys are still
		// checked every 10 ms. Arming starts it again; if that fails, Next
		// reports it as lost and it is retried below.
		capturing := captureNeeded(armed || smp.on, editing, rec != nil && rec.Busy(), wantFull)
		tnow := time.Now()
		if v, changed := stats.tick(tnow, armed, armed && capturing, cfg.MinSpecks, count); changed {
			showStats(v)
		}
		if line, kind, ok := stats.report(tnow); ok {
			logMsg(kind, line)
		}
		if !capturing {
			if !sc.Paused() {
				sc.Pause()
			}
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if sc.Paused() {
			if err := sc.Recover(); errors.Is(err, ErrResChanged) {
				return err
			}
		}

		age, full, pitch, err := sc.Next(100, wantFull)
		if errors.Is(err, ErrNoNewFrame) {
			continue
		}
		if errors.Is(err, ErrAccessLost) {
			if v, changed := stats.tick(time.Now(), armed, false, cfg.MinSpecks, count); changed {
				showStats(v)
			}
			logMsg(logWarn, "Screen capture interrupted (mode change / fullscreen switch). Reconnecting...")
			lastMsg := ""
			for {
				time.Sleep(500 * time.Millisecond)
				rerr := sc.Recover()
				if rerr == nil {
					break
				}
				if errors.Is(rerr, ErrResChanged) {
					return rerr
				}
				if rerr.Error() != lastMsg {
					lastMsg = rerr.Error()
					logf(logDim, "  still waiting: %v", rerr)
				}
			}
			det.Rebaseline()
			logMsg(logGood, "Reconnected.")
			continue
		}
		if err != nil {
			return err
		}
		stats.received(sc.Accumulated())
		accRun += max(sc.Accumulated(), 1) // (screen frames since the last checked one)
		// (Disarmed right after a detection, frames still go to the clip
		// recorder for its last 0.7 s; they can't trigger anything.)

		// Same picture as last time (game or video running slower than the
		// screen refresh): nothing new to look at.
		if full == nil && bytes.Equal(sc.roiBuf, prevROI) {
			continue
		}

		// Each frame is timed by when it was shown on screen, not by when it
		// got processed (frameclock.go), and the clock never runs backwards.
		now := max(sc.FrameMs(), lastNow)
		// The rails (Tuned profile): only frames on the fixed cadence are
		// looked at, the same ones a replay of the clip pack looks at
		// (rails.go). Off for the other profiles: every frame.
		if full == nil && !smp.on && !gate.take(now) {
			continue
		}
		lastNow = now
		t0 := time.Now()
		det.LoadBGRA(sc.roiBuf, sc.ROIW*4)
		res := det.Process(now)
		proc := time.Since(t0)
		railsMon.frameN(now, proc.Microseconds(), accRun)
		if smp.on {
			smp.frameN(now, proc.Microseconds(), accRun, det.Captured(), sc.Black())
		}
		accRun = 0
		if gate.fps != 0 && now-railsAt >= 1000 { // tuned: say when this PC can't keep the cadence
			railsAt = now
			if h := railsMon.held(); h != railsWas {
				railsWas = h
				if h {
					logMsg(logGood, "[Tuning] Back on the tuned frame rate.")
				} else {
					logf(logWarn, "[Tuning] This PC isn't keeping the tuned frame rate (%s): detections now may differ from the tuning. Close heavy programs, or run Quick re-check on the Tuning tab.", railsMon.String())
				}
			}
		}
		stats.frame(proc, age, res.Blobs)
		if rec != nil {
			if frames, ti, name := rec.Add(now, det.Captured()); frames != nil {
				w, h := det.w, det.h
				info, stampIt := liveInfo[name]
				delete(liveInfo, name)
				inBackground(func() {
					err := writeClip(name, w, h, ti, frames)
					if err != nil {
						logf(logBad, "Clip save failed: %v", err)
					}
					releaseClip(frames) // (the recorder reuses their memory)
					if err == nil && stampIt {
						stampClip(name, info)
					}
				})
			}
		}

		if sc.Black() {
			if blackSince < 0 {
				blackSince = now
			} else if !blackWarned && now-blackSince > 3000 {
				blackWarned = true
				logMsg(logWarn, "WARNING: the watch area has been completely black for 3 seconds.")
				logMsg(logWarn, "  The capture is not seeing the game. Please send these details:")
				logMsg(logDim, "  "+sc.Diag())
			}
		} else {
			blackSince, blackWarned = -1, false
		}

		if full != nil {
			wantFull = false
			logf(logDim, "Capture details: %s", sc.Diag())
			drawBox(full, pitch, sc.ScreenW, sc.ScreenH, sc.ROIX, sc.ROIY, sc.ROIW, sc.ROIH)
			name := filepath.Join(dir, "screenshot_"+time.Now().Format("150405")+".bmp")
			w, h := sc.ScreenW, sc.ScreenH
			inBackground(func() {
				if err := writeBMP(name, full, w, h, pitch); err != nil {
					logf(logBad, "Screenshot failed: %v", err)
				} else {
					logMsg(logGood, "Saved "+name)
				}
			})
		}

		// No fixed cooldown: one beep per spawn, and ready again once that
		// spawn has died down (rearm.go).
		if fire := ra.step(now, res); fire && armed && !editing && !covered {
			count++
			ts := time.Now().Format("15:04:05.000")
			// When the spawn started: the frame its shards first jumped up
			// (onset.go), not this later frame where the trigger was confirmed.
			startedMs := max(now-res.OnsetMs, 0)
			if res.OnsetMs <= 0 || startedMs > 500 {
				startedMs = 0
			}
			// Tuned profile: the live-only start correction (tunestate.go).
			tunedNow := cfg.TunedOn()
			if tunedNow {
				startedMs = correctedStart(startedMs, liveOffset(cfg.DetSettings().StartOffsetMs))
			}
			var at time.Time
			if press.Enabled {
				// The delay counts from when the spawn's first frame appeared
				// on screen: this frame's on-screen time, minus how much
				// earlier that first frame came.
				anchor := sc.FrameQPC()
				if q := qclk.Now(); anchor <= 0 || anchor > q || q-anchor > qclk.Freq()/4 {
					anchor = q // no usable frame time: count from now
				}
				anchor -= startedMs * qclk.Freq() / 1000
				at = pr.Schedule(count, anchor, press)
				pressUntil = at.Add(press.Hold)
				if ov != nil {
					ov.SetCountdown(press.Key, at, at.Add(press.Hold)) // E IN 14.4 on the overlay
				}
			}
			// One detection per arm (testing mode: stays armed).
			if !testing {
				armed = false
				if ov != nil {
					ov.SetArmed(false)
				}
			}
			if cfg.Beep {
				go Beep(cfg.BeepHz, cfg.BeepMs)
			}
			logf(logEvent, ">>> SPAWN #%d detected %s   shards=%d clump=%d px=%d cells=%d rise=%d streak=%d",
				count, ts, res.Blobs, res.Clump, res.Pixels, res.Cells, res.Rise, res.Streak)
			logf(logDim, "    frame was on screen %.1f ms ago, processed in %d us", age, proc.Microseconds())
			logf(logInfo, "    spawn started %d ms before this frame (first frame of its shards)", startedMs)
			if after, late := lateSight(det.SeeingSince(), res.OnsetMs); late {
				logf(logWarn, "    it could only see from %d ms before that (just armed, or the view jumped): if shards were already appearing by then, the real start was earlier and the key press will be late. Arming half a second before the spawn is plenty.", after)
			}
			if testing {
				logMsg(logWarn, "    testing mode: still armed")
			}
			if press.Enabled {
				logf(logInfo, "    %s goes down at %s (%s s after the spawn started), held %s s.",
					KeyName(press.Key), at.Format("15:04:05.000"), FormatSeconds(press.Delay), FormatSeconds(press.Hold))
			}
			keyCol, downCol := "-", "-"
			if press.Enabled {
				keyCol, downCol = KeyName(press.Key), at.Format("15:04:05.000")
			}
			csv.add(fmt.Sprintf("%s,%d,%d,%d,%d,%d,%.2f,%d,%d,%s,%s\n", ts, res.Blobs, res.Clump, res.Pixels, res.Cells, res.Rise, age, proc.Microseconds(), startedMs, keyCol, downCol))
			if rec != nil {
				clipName := filepath.Join(clipDir, fmt.Sprintf("spawn_%04d_%s.sdclip", count, time.Now().Format("150405")))
				rec.Trigger(now, clipName)
				if tunedNow { // (the health stamp, once the clip is saved)
					if len(liveInfo) > 16 {
						clear(liveInfo)
					}
					liveInfo[clipName] = liveDet{StartedMs: startedMs, RailsHeld: railsMon.held(), S: cfg.DetSettings(), RearmMs: cfg.RearmMs}
				}
			}
			if cfg.SaveSnapshots {
				// Only the copy happens here (the next frame overwrites both
				// buffers); marking the shards and saving happen on another thread.
				snap := takeSnapshot(sc.roiBuf, det.Flag)
				name := filepath.Join(snapDir, fmt.Sprintf("spawn_%04d_%s.bmp", count, time.Now().Format("150405")))
				w, h := sc.ROIW, sc.ROIH
				inBackground(func() {
					paintFlags(snap.img, w, h, snap.flags)
					if err := writeBMP(name, snap.img, w, h, w*4); err != nil {
						logf(logBad, "Snapshot save failed: %v", err)
					}
					snap.done()
				})
			}
		}

		// Keep this frame for the same-picture check above by swapping
		// buffers instead of copying it; the next frame is written into the
		// older one. (Nothing reads roiBuf later: snapshots copy it.)
		if len(prevROI) != len(sc.roiBuf) {
			prevROI = make([]byte, len(sc.roiBuf))
		}
		sc.roiBuf, prevROI = prevROI, sc.roiBuf
	}
}
