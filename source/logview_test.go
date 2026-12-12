package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

// fakeEdit behaves like the edit control: positions in UTF-16 characters,
// a selection past the end is cut to the end, -1 means the end.
type fakeEdit struct {
	buf  []uint16
	a, b int
	fmts []string // colour/bold of each character
	ops  int
}

func (f *fakeEdit) SetSel(a, b int) {
	n := len(f.buf)
	if a < 0 || a > n {
		a = n
	}
	if b < 0 || b > n {
		b = n
	}
	f.a, f.b = min(a, b), max(a, b)
}

func (f *fakeEdit) Replace(s string, col uint32, bold bool) {
	u := utf16.Encode([]rune(s))
	tag := fmt.Sprintf("%06x/%v", col, bold)
	f.buf = append(append(append([]uint16{}, f.buf[:f.a]...), u...), f.buf[f.b:]...)
	ins := make([]string, len(u))
	for i := range ins {
		ins[i] = tag
	}
	f.fmts = append(append(append([]string{}, f.fmts[:f.a]...), ins...), f.fmts[f.b:]...)
	f.a += len(u)
	f.b = f.a
	f.ops++
}

func (f *fakeEdit) text() string { return string(utf16.Decode(f.buf)) }

func TestLogView(t *testing.T) {
	color := func(k logKind) uint32 { return uint32(k) + 0x100 }
	const dim = 0x55
	t0 := time.Date(2026, 11, 12, 4, 0, 0, 0, time.UTC)
	mk := func(i int) logLine {
		k := logKind(i % 6)
		text := fmt.Sprintf("line %d", i)
		switch i % 7 {
		case 3:
			text += " with\r\na break"
		case 5:
			text += " Свидетель отмечает 🎯" // not just ASCII (and a pair of UTF-16 units)
		case 6:
			text = ""
		}
		return logLine{t0.Add(time.Duration(i) * time.Second), k, text}
	}
	for _, sep := range []string{"\r", "\r\n"} {
		f := &fakeEdit{}
		v := logView{sep: sep}
		next := 0
		for round := 0; round < 40; round++ {
			var batch []logLine
			for j := 0; j < round%5+1; j++ {
				batch = append(batch, mk(next))
				next++
			}
			before := f.text()
			cut := v.add(f, batch, 12, color, dim)
			if got, want := f.text(), v.text(); got != want {
				t.Fatalf("sep %q round %d:\n got %q\nwant %q", sep, round, got, want)
			}
			if v.chars != len(f.buf) || len(v.lines) > 12 || len(v.lines) != len(v.lens) {
				t.Fatalf("sep %q round %d: chars %d, control %d, lines %d", sep, round, v.chars, len(f.buf), len(v.lines))
			}
			// what was there and stayed moved up by exactly cut
			if bu := utf16.Encode([]rune(before)); cut > len(bu) || string(utf16.Decode(bu[cut:])) != string(utf16.Decode(f.buf[:len(bu)-cut])) {
				t.Fatalf("sep %q round %d: cut %d doesn't match", sep, round, cut)
			}
			// the oldest line left starts the text, the newest ends it
			if !strings.HasSuffix(f.text(), logLineFix.Replace(batch[len(batch)-1].Text)) || !strings.HasPrefix(f.text(), v.lines[0].T.Format("15:04:05")+"\t") {
				t.Fatalf("sep %q round %d: ends wrong: %q", sep, round, f.text())
			}
		}
		// colours: times dim, text in its colour, events bold
		for i, l := range v.lines {
			start := 0
			for j := 0; j < i; j++ {
				start += v.lens[j] + utf16Len(sep)
			}
			tw := utf16Len("00:00:00\t")
			if f.fmts[start] != fmt.Sprintf("%06x/false", dim) {
				t.Errorf("line %d time: %s", i, f.fmts[start])
			}
			if v.lens[i] > tw {
				if want := fmt.Sprintf("%06x/%v", color(l.Kind), l.Kind == logEvent); f.fmts[start+tw] != want {
					t.Errorf("line %d text: %s, want %s", i, f.fmts[start+tw], want)
				}
			}
		}
		cut := v.reset(f, color, dim)
		if f.text() != v.text() || cut == 0 || v.chars != len(f.buf) {
			t.Errorf("sep %q reset: %q", sep, f.text())
		}
	}
}
