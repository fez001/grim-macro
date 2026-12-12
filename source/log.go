package main

// The activity log: every message the detector used to print in the console.
// Lines are shown in the main window (and in the console, if it's turned on).
// Adding a line holds a lock for a moment and never waits for the window or
// the console, so the detection loop and the key press never wait on them.

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type logKind uint8

const (
	logInfo  logKind = iota // ordinary message
	logDim                  // details
	logGood                 // armed, saved, reconnected
	logEvent                // a detection or a key press
	logWarn                 // something to look at
	logBad                  // something failed
)

type logLine struct {
	T    time.Time
	Kind logKind
	Text string
}

// String is the line as the console and the clipboard show it.
func (l logLine) String() string { return l.T.Format("15:04:05") + "  " + l.Text }

const logKeep = 1000 // lines kept (the main window shows the newest logShow)

type eventLog struct {
	mu     sync.Mutex
	ring   [logKeep]logLine
	n      uint64 // lines ever added; line i is ring[i%logKeep]
	notify func() // called after each line is added (must not block)
}

var gLog eventLog

// logf adds a line, formatted like fmt.Sprintf.
func logf(k logKind, format string, a ...any) { gLog.add(k, fmt.Sprintf(format, a...)) }

// logMsg adds a line as it is.
func logMsg(k logKind, s string) { gLog.add(k, s) }

func (l *eventLog) add(k logKind, s string) {
	l.mu.Lock()
	l.ring[l.n%logKeep] = logLine{time.Now(), k, s}
	l.n++
	f := l.notify
	l.mu.Unlock()
	if f != nil {
		f()
	}
}

// since appends to dst the lines added after the first `from` (as many of
// them as are still kept) and returns it with the number of lines so far.
func (l *eventLog) since(from uint64, dst []logLine) ([]logLine, uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.n > logKeep && from < l.n-logKeep {
		from = l.n - logKeep
	}
	for i := from; i < l.n; i++ {
		dst = append(dst, l.ring[i%logKeep])
	}
	return dst, l.n
}

func (l *eventLog) setNotify(f func()) {
	l.mu.Lock()
	l.notify = f
	l.mu.Unlock()
}

// joinLines is the lines as text, one per line (for the clipboard).
func joinLines(lines []logLine) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.String())
		b.WriteString("\r\n")
	}
	return b.String()
}

// capFirst makes the first letter upper case ("after a ..." -> "After a ...").
func capFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// lineAppender adds lines to the end of a file (detections.csv) on a
// goroutine of its own, in order, so the detection loop never waits for the
// disk. busy counts lines not written yet (quitting waits for them).
type lineAppender struct {
	lines chan string
	busy  *atomic.Int32
}

// newLineAppender starts the goroutine; setup (may be nil) runs first on it.
func newLineAppender(path string, busy *atomic.Int32, setup func()) *lineAppender {
	a := &lineAppender{lines: make(chan string, 64), busy: busy}
	go func() {
		if setup != nil {
			setup()
		}
		for line := range a.lines {
			if f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0644); err == nil {
				f.WriteString(line)
				f.Close()
			}
			a.busy.Add(-1)
		}
	}()
	return a
}

func (a *lineAppender) add(line string) {
	a.busy.Add(1)
	a.lines <- line
}
