package main

// The activity list's text, kept in step with the control that shows it (a
// rich edit in the main window, settings_windows.go): the newest lines, one
// per paragraph - the time, a tab, then the text. The control is only ever
// changed at the end (new lines) and at the start (old lines going), so
// whatever is selected elsewhere in it stays selected. No Windows calls
// here, so it's tested on any OS.

import (
	"strings"
	"unicode/utf16"
)

// logEditor is the control: select a range (in characters), then replace
// the selection with text in a colour (bold or not).
type logEditor interface {
	SetSel(a, b int)
	Replace(s string, col uint32, bold bool)
}

type logView struct {
	sep   string    // between two lines: "\r" (a rich edit counts it as one character) or "\r\n"
	lines []logLine // what it shows, oldest first
	lens  []int     // ... each one's length, without the line break before it
	chars int       // characters in the control
}

func utf16Len(s string) int { return len(utf16.Encode([]rune(s))) }

// logLineText is a line as the list shows it: line breaks in the text
// become spaces, so each line stays one paragraph.
var logLineFix = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ")

func (v *logView) put(e logEditor, s string, col uint32, bold bool) {
	n := utf16Len(s)
	if n == 0 {
		return
	}
	e.SetSel(v.chars, v.chars)
	e.Replace(s, col, bold)
	v.chars += n
}

// appendLine adds l at the end: the time in dim, the text in col (bold for
// detections).
func (v *logView) appendLine(e logEditor, l logLine, col, dim uint32) {
	if len(v.lens) > 0 {
		v.put(e, v.sep, dim, false)
	}
	n0 := v.chars
	v.put(e, l.T.Format("15:04:05")+"\t", dim, false)
	v.put(e, logLineFix.Replace(l.Text), col, l.Kind == logEvent)
	v.lines = append(v.lines, l)
	v.lens = append(v.lens, v.chars-n0)
}

// add appends lines and then takes the oldest off the start so at most
// keep are left. It returns how many characters went from the start (what
// was selected moves up by that much).
func (v *logView) add(e logEditor, lines []logLine, keep int, color func(logKind) uint32, dim uint32) (cut int) {
	for _, l := range lines {
		v.appendLine(e, l, color(l.Kind), dim)
	}
	extra := len(v.lines) - keep
	if extra <= 0 {
		return 0
	}
	sep := utf16Len(v.sep)
	for _, n := range v.lens[:extra] { // those lines, each with the line break after it
		cut += n + sep
	}
	e.SetSel(0, cut)
	e.Replace("", dim, false)
	v.chars -= cut
	v.lines = append(v.lines[:0], v.lines[extra:]...)
	v.lens = append(v.lens[:0], v.lens[extra:]...)
	return cut
}

// reset empties the control and puts every line in again (new colours).
// It returns how many characters there were.
func (v *logView) reset(e logEditor, color func(logKind) uint32, dim uint32) (cut int) {
	cut = v.chars
	e.SetSel(0, -1)
	e.Replace("", dim, false)
	lines := append([]logLine(nil), v.lines...)
	v.lines, v.lens, v.chars = v.lines[:0], v.lens[:0], 0
	for _, l := range lines {
		v.appendLine(e, l, color(l.Kind), dim)
	}
	return cut
}

// text is everything in the list as it should be in the control.
func (v *logView) text() string {
	parts := make([]string, len(v.lines))
	for i, l := range v.lines {
		parts[i] = l.T.Format("15:04:05") + "\t" + logLineFix.Replace(l.Text)
	}
	return strings.Join(parts, v.sep)
}
