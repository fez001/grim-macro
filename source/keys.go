package main

// Hotkeys and the timed key press: key names (for detector.ini and the
// activity list), the settings themselves and their checks. No Windows calls here,
// so all of it is tested on any OS.

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Hotkeys are Windows virtual-key codes; 0 = turned off.
type Hotkeys struct {
	Arm, Box, Area, Shot, Test int
}

// PressSettings: after a detection, hold Key down Delay after the detected
// frame appeared on screen, for Hold.
type PressSettings struct {
	Enabled bool
	Key     int
	Delay   time.Duration
	Hold    time.Duration
}

func DefaultHotkeys() Hotkeys {
	return Hotkeys{Arm: 0x74, Box: 0x75, Area: 0x76, Shot: 0x77, Test: 0x78} // F5-F9
}

func DefaultPress() PressSettings {
	// E, 14.470 s after the spawn started (the NA timing; EU is 14.445, as
	// the main window notes next to the key), held 2 s
	return PressSettings{Enabled: true, Key: 0x45, Delay: 14470 * time.Millisecond, Hold: 2 * time.Second}
}

const (
	maxPressDelay = 600 * time.Second
	maxPressHold  = 60 * time.Second
)

// hotkeyInfo lists the hotkeys in display order (ini key, label, field).
var hotkeyInfo = []struct {
	ini, label string
	get        func(*Hotkeys) *int
}{
	{"key_arm", "Arm / disarm", func(h *Hotkeys) *int { return &h.Arm }},
	{"key_box", "Show / hide watch box", func(h *Hotkeys) *int { return &h.Box }},
	{"key_area", "Set watch area", func(h *Hotkeys) *int { return &h.Area }},
	{"key_screenshot", "Screenshot", func(h *Hotkeys) *int { return &h.Shot }},
	{"key_testing", "Testing mode", func(h *Hotkeys) *int { return &h.Test }},
}

// Validate returns a plain-English problem, or "" if the settings are usable.
func Validate(h Hotkeys, p PressSettings) string {
	used := map[int]string{}
	for _, k := range hotkeyInfo {
		vk := *k.get(&h)
		if vk == 0 {
			continue
		}
		if keyNames[vk] == "" {
			return fmt.Sprintf("%s: that key can't be used.", k.label)
		}
		if other, dup := used[vk]; dup {
			return fmt.Sprintf("%s and %s are both set to %s.", other, k.label, KeyName(vk))
		}
		used[vk] = k.label
	}
	if p.Delay < 0 || p.Delay > maxPressDelay {
		return "Delay must be between 0 and 600 seconds."
	}
	if p.Hold < 0 || p.Hold > maxPressHold {
		return "Hold must be between 0 and 60 seconds."
	}
	if p.Enabled {
		if p.Key == 0 || keyNames[p.Key] == "" {
			return "Pick the key to hold (or untick the key press)."
		}
		if other, dup := used[p.Key]; dup {
			// the press would trigger that hotkey itself
			return fmt.Sprintf("The key to hold (%s) is also the %s hotkey.", KeyName(p.Key), other)
		}
	}
	return ""
}

// ParseSeconds reads "15.7", "15,7" or " 15.700 " as a duration, to the millisecond.
func ParseSeconds(s string) (time.Duration, error) {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", ".")
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, fmt.Errorf("%q is not a number of seconds", s)
	}
	return time.Duration(math.Round(f*1000)) * time.Millisecond, nil
}

// FormatSeconds is the inverse of ParseSeconds: 15.7 s -> "15.700".
func FormatSeconds(d time.Duration) string {
	return strconv.FormatFloat(d.Seconds(), 'f', 3, 64)
}

// keyNames: every key that can be used, by virtual-key code.
var keyNames = func() map[int]string {
	m := map[int]string{
		0x08: "BACKSPACE", 0x09: "TAB", 0x0D: "ENTER", 0x13: "PAUSE", 0x14: "CAPSLOCK",
		0x1B: "ESC", 0x20: "SPACE", 0x21: "PAGEUP", 0x22: "PAGEDOWN", 0x23: "END",
		0x24: "HOME", 0x25: "LEFT", 0x26: "UP", 0x27: "RIGHT", 0x28: "DOWN",
		0x2C: "PRINTSCREEN", 0x2D: "INSERT", 0x2E: "DELETE",
		0x6A: "NUM*", 0x6B: "NUM+", 0x6D: "NUM-", 0x6E: "NUM.", 0x6F: "NUM/",
		0x90: "NUMLOCK", 0x91: "SCROLLLOCK",
		0xA0: "LSHIFT", 0xA1: "RSHIFT", 0xA2: "LCTRL", 0xA3: "RCTRL", 0xA4: "LALT", 0xA5: "RALT",
		0xBA: ";", 0xBB: "=", 0xBC: ",", 0xBD: "-", 0xBE: ".", 0xBF: "/", 0xC0: "`",
		0xDB: "[", 0xDC: "\\", 0xDD: "]", 0xDE: "'",
	}
	for i := 0; i < 24; i++ {
		m[0x70+i] = "F" + strconv.Itoa(i+1)
	}
	for c := 'A'; c <= 'Z'; c++ {
		m[int(c)] = string(c)
	}
	for d := 0; d <= 9; d++ {
		m[0x30+d] = strconv.Itoa(d)
		m[0x60+d] = "NUM" + strconv.Itoa(d)
	}
	return m
}()

var keyCodes = func() map[string]int {
	m := make(map[string]int, len(keyNames)+8)
	for vk, n := range keyNames {
		m[n] = vk
	}
	// other spellings people type
	for n, vk := range map[string]int{"ESCAPE": 0x1B, "RETURN": 0x0D, "INS": 0x2D, "DEL": 0x2E,
		"PGUP": 0x21, "PGDN": 0x22, "CONTROL": 0xA2, "CTRL": 0xA2, "SHIFT": 0xA0, "ALT": 0xA4} {
		m[n] = vk
	}
	return m
}()

// KeyName is the name used in detector.ini and the activity list ("F5", "E", "none").
func KeyName(vk int) string {
	if vk == 0 {
		return "none"
	}
	if n, ok := keyNames[vk]; ok {
		return n
	}
	return fmt.Sprintf("0x%02X", vk)
}

// ParseKey reads a key name (any case), "none"/"off", or a 0xNN code.
// ("0" and "-" are the zero and minus keys, not "off".)
func ParseKey(s string) (int, error) {
	u := strings.ToUpper(strings.TrimSpace(s))
	switch u {
	case "", "NONE", "OFF":
		return 0, nil
	}
	if vk, ok := keyCodes[u]; ok {
		return vk, nil
	}
	if strings.HasPrefix(u, "0X") {
		if v, err := strconv.ParseUint(u[2:], 16, 8); err == nil && keyNames[int(v)] != "" {
			return int(v), nil
		}
	}
	return 0, fmt.Errorf("%q is not a key name (use e.g. F5, E, 4, NUM1, INSERT, or none)", s)
}

// extendedKey reports keys that need KEYEVENTF_EXTENDEDKEY / HOTKEYF_EXT.
func extendedKey(vk int) bool {
	switch vk {
	case 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x2C, 0x2D, 0x2E, 0x6F, 0x90, 0xA3, 0xA5:
		return true
	}
	return false
}

// HotkeySummary is one line for the activity list, e.g. "arm F5 | box F6 | area off ...".
func HotkeySummary(h Hotkeys) string {
	short := []string{"arm", "box", "area", "screenshot", "testing"}
	parts := make([]string, len(hotkeyInfo))
	for i, k := range hotkeyInfo {
		n := KeyName(*k.get(&h))
		if n == "none" {
			n = "off"
		}
		parts[i] = short[i] + " " + n
	}
	return strings.Join(parts, " | ")
}

// PressSummary is one line for the activity list.
func PressSummary(p PressSettings) string {
	if !p.Enabled {
		return "key press after detection: off"
	}
	return fmt.Sprintf("after a detection: hold %s, %s s after the spawn started, for %s s",
		KeyName(p.Key), FormatSeconds(p.Delay), FormatSeconds(p.Hold))
}

// PickKey is the settings after one key was picked in the main window: slot
// is a hotkey (its index in hotkeyInfo) or -1 for the key to hold. what names
// it; problem is "" if the result can be used (see Validate).
func PickKey(h Hotkeys, p PressSettings, slot, vk int) (h2 Hotkeys, p2 PressSettings, what, problem string) {
	if slot >= 0 && slot < len(hotkeyInfo) {
		*hotkeyInfo[slot].get(&h) = vk
		what = hotkeyInfo[slot].label
	} else {
		p.Key, what = vk, "Key to hold"
	}
	return h, p, what, Validate(h, p)
}

// keyOrOff is a hotkey's name, or "(off)".
func keyOrOff(vk int) string {
	if vk == 0 {
		return "(off)"
	}
	return KeyName(vk)
}

// HowToUse is the activity list's first-start help (what the setup guide's
// last page said, before the guide was folded into the main window).
func HowToUse(keys Hotkeys) string {
	s := "How to use: arm with " + keyOrOff(keys.Arm) + " before the spawn (the overlay says ARMED). A detection disarms it and " +
		"counts down to the key press; " + keyOrOff(keys.Arm) + " during the countdown or hold calls the key press off and arms again."
	if keys.Test != 0 {
		s += " " + KeyName(keys.Test) + " turns testing mode on: it stays armed after a detection, for practice (turn it off for a real run)."
	}
	s += " Watch area: " + keyOrOff(keys.Box) + " (or Show box) shows it, " + keyOrOff(keys.Area) +
		" drags a new one; stand where you'd be at the spawn and check it covers where the shards appear." +
		" Each detection is saved as a clip: Replay clip shows it frame by frame."
	return s
}
