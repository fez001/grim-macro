//go:build windows

package main

// The in-game sample on the detection loop's side: started by the tuning
// key once the Tuning tab asks for it, fed every new frame (the rails are
// off while it runs, to measure the PC's real pace), the view match and
// PresentMon run on other threads, and the bars shown on the overlay. When
// it's done, the result goes to the Tuning tab (gSampleOut, wmUITuneRun).

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// gSampleReq: what the Tuning tab wants from the detection loop.
const (
	sampleIdle = iota
	sampleWait // waiting for the tuning key
	sampleRun  // sampling
)

var (
	gSampleReq atomic.Int32
	gSampleKey atomic.Int32
	gSampleOut = make(chan sampleOutcome, 1)
)

// sampleOutcome is a finished sample.
type sampleOutcome struct {
	St     SampleStatus
	PM     *PresentMonResult
	PMErr  error
	HDR    bool
	HDROK  bool
	Frames int
}

type pmOut struct {
	r   *PresentMonResult
	err error
}

type liveSample struct {
	mu        sync.Mutex
	s         sampleSession
	gen       int64
	calibBusy atomic.Bool
	on        bool
	t0        time.Time
	lastMs    int64     // the last frame's time (frame clock)
	lastWall  time.Time // ... and when it came
	lastNote  time.Time
	pm        chan pmOut
	pmRes     *pmOut
	pmAt      time.Time
	dir       string
	final     *SampleStatus // both bars full: frozen while PresentMon runs
	frames    int
}

// begin starts a sample at frame time nowMs, frames w x h.
func (l *liveSample) begin(nowMs int64, w, h int, dir string) {
	l.mu.Lock()
	l.gen++
	l.s.start(nowMs)
	l.s.setSize(w, h)
	l.mu.Unlock()
	l.on, l.t0, l.lastMs, l.lastWall, l.frames, l.pmRes = true, time.Now(), nowMs, time.Now(), 0, nil
	l.pm, l.final, l.dir = nil, nil, dir
}

// frame adds a new processed frame.
func (l *liveSample) frameN(nowMs, procUs int64, acc int, pix []byte, black bool) {
	l.mu.Lock()
	l.s.frameN(nowMs, procUs, acc, pix, black)
	gen := l.gen
	views, w, h, ok := l.s.viewsToMeasure()
	l.mu.Unlock()
	l.lastMs, l.lastWall = nowMs, time.Now()
	l.frames++
	if ok && l.calibBusy.CompareAndSwap(false, true) {
		go func() {
			defer l.calibBusy.Store(false)
			lowPriority()
			r := Calibrate(views, w, h)
			l.mu.Lock()
			if l.gen == gen {
				l.s.setCalib(r, len(views))
			}
			l.mu.Unlock()
		}()
	}
}

// tick shows the bars and finishes the sample when it's done; call it once
// per loop turn while l.on. Returns the outcome when finished. PresentMon
// (and the Windows admin prompt it may bring) only runs once both bars are
// full, so the prompt can't interrupt the capture mid-sample.
func (l *liveSample) tick(ov *Overlay, sc *Capturer) (sampleOutcome, bool) {
	if l.final == nil {
		var st SampleStatus
		if l.frames == 0 {
			if time.Since(l.t0) < sampleTimeoutMs*time.Millisecond {
				if ov != nil && time.Since(l.lastNote) >= 250*time.Millisecond {
					l.lastNote = time.Now()
					ov.SetNote("FPS 0%  VIEW 0%")
				}
				return sampleOutcome{}, false
			}
			st = SampleStatus{Screen: screenStill, TimedOut: true, Cadence: 240}
			return l.finish(ov, sc, st, false), true
		}
		now := l.lastMs + time.Since(l.lastWall).Milliseconds()
		l.mu.Lock()
		st = l.s.status(now)
		l.mu.Unlock()
		if ov != nil && time.Since(l.lastNote) >= 250*time.Millisecond {
			l.lastNote = time.Now()
			ov.SetNote(fmt.Sprintf("FPS %d%%  VIEW %d%%", st.FpsPct, st.ViewPct))
		}
		switch {
		case st.FpsDone && st.ViewDone:
			l.final = &st
			l.pm, l.pmAt = make(chan pmOut, 1), time.Now()
			go func(ch chan pmOut, dir string) {
				r, err := runPresentMon(dir)
				ch <- pmOut{r, err}
			}(l.pm, l.dir)
			if ov != nil {
				ov.SetNote("CHECKING FRAME GEN")
			}
			return sampleOutcome{}, false
		case st.TimedOut || (st.Screen != screenOK && time.Since(l.t0) > 3*time.Second):
			return l.finish(ov, sc, st, false), true
		}
		return sampleOutcome{}, false
	}
	// PresentMon: it runs 5 s, plus the admin prompt; up to 40 s
	if l.pmRes == nil {
		select {
		case r := <-l.pm:
			l.pmRes = &r
		default:
			if time.Since(l.pmAt) < 40*time.Second {
				return sampleOutcome{}, false
			}
		}
	}
	return l.finish(ov, sc, *l.final, true), true
}

// finish ends the sample with st (withPM: PresentMon ran or was waited for).
func (l *liveSample) finish(ov *Overlay, sc *Capturer, st SampleStatus, withPM bool) sampleOutcome {
	out := sampleOutcome{St: st, Frames: l.frames}
	if withPM {
		if l.pmRes != nil {
			out.PM, out.PMErr = l.pmRes.r, l.pmRes.err
		} else {
			out.PMErr = fmt.Errorf("PresentMon didn't answer in time")
		}
	}
	out.HDR, out.HDROK = sc.HDR()
	l.on = false
	l.mu.Lock()
	l.gen++
	l.mu.Unlock()
	if ov != nil {
		ov.SetNote("")
	}
	return out
}

// cancel stops a sample without a result.
func (l *liveSample) cancel(ov *Overlay) {
	if !l.on {
		return
	}
	l.on = false
	l.mu.Lock()
	l.gen++
	l.mu.Unlock()
	if ov != nil {
		ov.SetNote("")
	}
}
