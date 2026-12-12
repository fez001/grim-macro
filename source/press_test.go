package main

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// Real clock in nanosecond ticks (QPC on Windows works the same way).
type testClock struct{ start time.Time }

func (c testClock) Now() int64  { return int64(time.Since(c.start)) }
func (c testClock) Freq() int64 { return int64(time.Second) }

type keyEvent struct {
	vk int
	up bool
	at int64
}

type recorder struct {
	mu     sync.Mutex
	clock  testClock
	events []keyEvent
	lines  []string
	fail   bool
	done   chan struct{}
}

func newRecorder() (*recorder, *Presser) {
	r := &recorder{clock: testClock{time.Now()}, done: make(chan struct{}, 10)}
	p := NewPresser(r.clock, r.send, r.out, nil)
	return r, p
}

func (r *recorder) send(vk int, up bool) error {
	t := r.clock.Now() // as close to the "key event" as possible
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fail {
		return errors.New("blocked")
	}
	r.events = append(r.events, keyEvent{vk, up, t})
	return nil
}

func (r *recorder) out(s string) {
	r.mu.Lock()
	r.lines = append(r.lines, s)
	r.mu.Unlock()
	if strings.Contains(s, " UP ") || strings.Contains(s, "skipped") || strings.Contains(s, "FAILED") {
		r.done <- struct{}{}
	}
}

func (r *recorder) wait(t *testing.T, n int) {
	for i := 0; i < n; i++ {
		select {
		case <-r.done:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out")
		}
	}
}

func ms(d time.Duration) float64 { return float64(d) / 1e6 }

// The key goes down exactly Delay after the frame, stays down exactly Hold,
// and the console says when.
func TestPressTiming(t *testing.T) {
	r, p := newRecorder()
	s := PressSettings{Enabled: true, Key: 0x45, Delay: 150 * time.Millisecond, Hold: 80 * time.Millisecond}
	anchor := r.clock.Now() - int64(7*time.Millisecond) // frame appeared 7 ms ago
	at := p.Schedule(1, anchor, s)
	r.wait(t, 1)
	if len(r.events) != 2 || r.events[0].up || !r.events[1].up || r.events[0].vk != 0x45 {
		t.Fatalf("events %+v", r.events)
	}
	downErr := time.Duration(r.events[0].at - anchor - int64(s.Delay))
	holdErr := time.Duration(r.events[1].at-r.events[0].at) - s.Hold
	t.Logf("down %+.3f ms from target, hold %+.3f ms from target", ms(downErr), ms(holdErr))
	if downErr < 0 || downErr > time.Millisecond || holdErr < 0 || holdErr > time.Millisecond {
		t.Errorf("timing off: down %v, hold %v", downErr, holdErr)
	}
	if d := time.Until(at); d < -300*time.Millisecond || d > 0 {
		t.Errorf("reported down time %v is not in the recent past", at)
	}
	if !strings.Contains(r.lines[0], ">>> E DOWN ") || !strings.Contains(r.lines[0], "0.150 s after spawn #1 started") ||
		!strings.Contains(r.lines[1], "E UP ") || !strings.Contains(r.lines[1], "held 0.080 s") {
		t.Errorf("console:\n%s", strings.Join(r.lines, "\n"))
	}
	t.Logf("console:\n%s", strings.Join(r.lines, "\n"))
}

// A new detection before the key went down replaces the waiting press.
func TestPressReplaced(t *testing.T) {
	r, p := newRecorder()
	s := PressSettings{Enabled: true, Key: 0x45, Delay: 300 * time.Millisecond, Hold: 20 * time.Millisecond}
	p.Schedule(1, r.clock.Now(), s)
	time.Sleep(100 * time.Millisecond)
	a2 := r.clock.Now()
	p.Schedule(2, a2, s)
	r.wait(t, 1)
	time.Sleep(400 * time.Millisecond) // the first press must not come later either
	if len(r.events) != 2 {
		t.Fatalf("want exactly one press, got %+v", r.events)
	}
	if e := time.Duration(r.events[0].at - a2 - int64(s.Delay)); e < 0 || e > time.Millisecond {
		t.Errorf("replacement pressed %v off", e)
	}
	if !strings.Contains(strings.Join(r.lines, "\n"), "detection #1 cancelled: detection #2 replaces it") {
		t.Errorf("console:\n%s", strings.Join(r.lines, "\n"))
	}
}

// A detection while the key is still held waits; if its moment passed
// meanwhile it is skipped rather than sent late. One whose moment is still
// ahead goes down on time after the release.
func TestPressWhileHeld(t *testing.T) {
	r, p := newRecorder()
	long := PressSettings{Enabled: true, Key: 0x45, Delay: 10 * time.Millisecond, Hold: 300 * time.Millisecond}
	p.Schedule(1, r.clock.Now(), long)
	time.Sleep(50 * time.Millisecond) // key now held
	p.Schedule(2, r.clock.Now(), PressSettings{Enabled: true, Key: 0x46, Delay: 20 * time.Millisecond})
	r.wait(t, 2)
	if len(r.events) != 2 || !strings.Contains(strings.Join(r.lines, "\n"), "detection #2 skipped") {
		t.Errorf("events %+v\n%s", r.events, strings.Join(r.lines, "\n"))
	}

	r2, p2 := newRecorder()
	p2.Schedule(1, r2.clock.Now(), long)
	time.Sleep(50 * time.Millisecond)
	a := r2.clock.Now()
	p2.Schedule(2, a, PressSettings{Enabled: true, Key: 0x46, Delay: 400 * time.Millisecond, Hold: 10 * time.Millisecond})
	r2.wait(t, 2)
	if len(r2.events) != 4 || r2.events[2].vk != 0x46 {
		t.Fatalf("events %+v", r2.events)
	}
	if e := time.Duration(r2.events[2].at - a - int64(400*time.Millisecond)); e < 0 || e > time.Millisecond {
		t.Errorf("second press %v off", e)
	}
}

// Delay 0 (frame already a few ms old) presses at once; hold 0 taps.
func TestPressImmediateTap(t *testing.T) {
	r, p := newRecorder()
	p.Schedule(1, r.clock.Now()-int64(12*time.Millisecond), PressSettings{Enabled: true, Key: 0x45})
	r.wait(t, 1)
	if len(r.events) != 2 || r.events[1].at-r.events[0].at > int64(time.Millisecond) {
		t.Errorf("events %+v", r.events)
	}
}

// If Windows refuses the key, it says so and doesn't try to release it.
func TestPressBlocked(t *testing.T) {
	r, p := newRecorder()
	r.fail = true
	p.Schedule(1, r.clock.Now(), PressSettings{Enabled: true, Key: 0x45, Hold: time.Second})
	r.wait(t, 1)
	if len(r.lines) != 1 || !strings.Contains(r.lines[0], "key press FAILED: blocked") {
		t.Errorf("console: %q", r.lines)
	}
}

// What the detection loop pays to schedule a press (once per detection).
func BenchmarkSchedule(b *testing.B) {
	c := testClock{time.Now()}
	p := &Presser{jobs: make(chan pressJob, 1), clock: c}
	s := DefaultPress()
	for i := 0; i < b.N; i++ {
		p.Schedule(i, c.Now(), s)
	}
}

// Held reports the key only while it is down (used to release it on exit).
func TestPressHeld(t *testing.T) {
	r, p := newRecorder()
	p.Schedule(1, r.clock.Now(), PressSettings{Enabled: true, Key: 0x45, Delay: 20 * time.Millisecond, Hold: 150 * time.Millisecond})
	if p.Held() != 0 {
		t.Error("held before the press")
	}
	time.Sleep(90 * time.Millisecond)
	if p.Held() != 0x45 {
		t.Error("not reported while held")
	}
	r.wait(t, 1)
	if p.Held() != 0 {
		t.Error("still reported after release")
	}
}

// The arm key pressed again after a (false) detection calls the press off:
// before the key goes down nothing is sent; while it's held it's let go at
// once. A Cancel with nothing coming changes nothing for the next press.
func TestPressCancel(t *testing.T) {
	s := PressSettings{Enabled: true, Key: 0x45, Delay: 150 * time.Millisecond, Hold: 400 * time.Millisecond}

	r, p := newRecorder()
	p.Schedule(1, r.clock.Now(), s)
	time.Sleep(50 * time.Millisecond)
	p.Cancel()
	time.Sleep(250 * time.Millisecond)
	r.mu.Lock()
	if len(r.events) != 0 {
		t.Errorf("cancelled before going down: events %+v", r.events)
	}
	r.mu.Unlock()

	r, p = newRecorder()
	start := r.clock.Now()
	p.Schedule(1, start, s)
	time.Sleep(250 * time.Millisecond) // down at 150, would be up at 550
	p.Cancel()
	r.wait(t, 1)
	if len(r.events) != 2 || !r.events[1].up {
		t.Fatalf("events %+v", r.events)
	}
	if held := ms(time.Duration(r.events[1].at - r.events[0].at)); held > 200 {
		t.Errorf("held %.0f ms after cancelling at ~100 ms into the hold", held)
	}

	r, p = newRecorder()
	p.Cancel() // nothing coming
	time.Sleep(20 * time.Millisecond)
	s.Hold = 50 * time.Millisecond
	p.Schedule(2, r.clock.Now(), s)
	r.wait(t, 1)
	if len(r.events) != 2 {
		t.Errorf("press after an idle Cancel: events %+v", r.events)
	}
}
