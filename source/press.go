package main

// Timed key press after a detection, on its own goroutine so the detection
// loop never waits for it.
//
// Timing: the delay counts from the moment the spawn's first frame appeared
// on screen (the caller works that out from the time Windows reports for each
// captured frame), so it doesn't shift with how long capture or detection took. The goroutine sleeps until
// 20 ms before the moment, then watches the clock for the last 20 ms, so
// the key goes down within microseconds of the target whatever the Windows
// timer resolution is. That costs one CPU core for 20 ms per key event,
// twice per detection; nothing at all while waiting.

import (
	"fmt"
	"sync/atomic"
	"time"
)

// tickClock is QueryPerformanceCounter on Windows (any steady clock in tests).
type tickClock interface {
	Now() int64  // ticks
	Freq() int64 // ticks per second
}

type pressJob struct {
	n        int   // detection number
	anchor   int64 // tick when the spawn's first frame appeared on screen
	wallTick int64 // tick at which wallRef was read
	wallRef  time.Time
	s        PressSettings
}

type Presser struct {
	jobs   chan pressJob
	cancel chan struct{}
	clock  tickClock
	send   func(vk int, up bool) error
	out    func(string)
	spin   int64        // ticks before a deadline to stop sleeping and watch the clock
	held   atomic.Int64 // key currently held down (0 = none), to release it on exit
}

// Held is the key the presser is holding down right now (0 = none).
func (p *Presser) Held() int { return int(p.held.Load()) }

const (
	pressSpin   = 20 * time.Millisecond
	pressTooOld = 100 * time.Millisecond // a press this late is skipped, not sent
)

// NewPresser starts the press goroutine; setup (may be nil) runs first on it.
func NewPresser(clock tickClock, send func(vk int, up bool) error, out func(string), setup func()) *Presser {
	p := &Presser{jobs: make(chan pressJob, 1), cancel: make(chan struct{}, 1), clock: clock, send: send, out: out}
	p.spin = p.ticks(pressSpin)
	go func() {
		if setup != nil {
			setup()
		}
		p.run()
	}()
	return p
}

func (p *Presser) ticks(d time.Duration) int64 {
	return int64(float64(d) * float64(p.clock.Freq()) / float64(time.Second))
}

func (p *Presser) dur(t int64) time.Duration {
	return time.Duration(float64(t) * float64(time.Second) / float64(p.clock.Freq()))
}

func (j *pressJob) wallAt(p *Presser, t int64) time.Time {
	return j.wallRef.Add(p.dur(t - j.wallTick))
}

// Schedule queues the key press for detection n, whose frame appeared on
// screen at tick anchor. A press that hasn't gone down yet is replaced.
// Returns the clock time the key will go down.
func (p *Presser) Schedule(n int, anchor int64, s PressSettings) time.Time {
	j := pressJob{n: n, anchor: anchor, wallTick: p.clock.Now(), wallRef: time.Now(), s: s}
	select { // only the detection loop sends, so drop-then-send can't block
	case <-p.jobs:
	default:
	}
	p.jobs <- j
	return j.wallAt(p, anchor+p.ticks(s.Delay))
}

// Cancel calls off the coming key press, or lets go of the key at once if
// it's being held (the arm key pressed again after a false detection).
// Nothing happens if no press is coming.
func (p *Presser) Cancel() {
	select { // (only the detection loop sends, so this can't block)
	case <-p.jobs:
	default:
	}
	select {
	case p.cancel <- struct{}{}:
	default:
	}
}

const (
	waitDone      = iota // the deadline came
	waitReplaced         // a newly scheduled job ended the wait (returned)
	waitCancelled        // Cancel ended the wait
)

// waitUntil returns at deadline, or early on Cancel; if jobsToo, a newly
// scheduled job also ends the wait early and is returned.
func (p *Presser) waitUntil(deadline int64, jobsToo bool) (pressJob, int) {
	jobs := p.jobs
	if !jobsToo {
		jobs = nil // (a nil channel never receives)
	}
	for {
		rem := deadline - p.clock.Now()
		if rem <= p.spin {
			break
		}
		t := time.NewTimer(p.dur(rem - p.spin))
		select {
		case j := <-jobs:
			t.Stop()
			return j, waitReplaced
		case <-p.cancel:
			t.Stop()
			return pressJob{}, waitCancelled
		case <-t.C:
		}
	}
	for p.clock.Now() < deadline {
		select {
		case <-p.cancel:
			return pressJob{}, waitCancelled
		default:
		}
	}
	return pressJob{}, waitDone
}

func (p *Presser) run() {
	var j pressJob
	have := false
	for {
		if !have {
			select {
			case j = <-p.jobs:
				have = true
			case <-p.cancel: // nothing coming: nothing to cancel
				continue
			}
		}
		name := KeyName(j.s.Key)
		target := j.anchor + p.ticks(j.s.Delay)
		nj, ev := p.waitUntil(target, true)
		if ev == waitReplaced {
			p.out(fmt.Sprintf("    [%s] press for detection #%d cancelled: detection #%d replaces it.", name, j.n, nj.n))
			j = nj
			continue
		}
		have = false
		if ev == waitCancelled {
			p.out(fmt.Sprintf("    [%s] press for detection #%d cancelled (arm key).", name, j.n))
			continue
		}
		if late := p.clock.Now() - target; late > p.ticks(pressTooOld) {
			p.out(fmt.Sprintf("    [%s] press for detection #%d skipped: its time passed %.0f ms ago (another press was still being held).",
				name, j.n, p.dur(late).Seconds()*1000))
			continue
		}
		err := p.send(j.s.Key, false)
		down := p.clock.Now()
		if err != nil {
			p.out(fmt.Sprintf("    [%s] key press FAILED: %v", name, err))
			continue
		}
		p.held.Store(int64(j.s.Key))
		p.out(fmt.Sprintf(">>> %s DOWN %s   %s s after spawn #%d started (timer error %+.3f ms)",
			name, j.wallAt(p, down).Format("15:04:05.000"), FormatSeconds(p.dur(down-j.anchor)), j.n,
			p.dur(down-target).Seconds()*1000))

		_, ev = p.waitUntil(down+p.ticks(j.s.Hold), false)
		err = p.send(j.s.Key, true)
		up := p.clock.Now()
		p.held.Store(0)
		if err != nil {
			p.out(fmt.Sprintf("    [%s] key release FAILED: %v", name, err))
			continue
		}
		early := ""
		if ev == waitCancelled {
			early = " (let go early: arm key)"
		}
		p.out(fmt.Sprintf("    %s UP   %s   held %s s%s", name, j.wallAt(p, up).Format("15:04:05.000"),
			FormatSeconds(p.dur(up-down)), early))
	}
}
