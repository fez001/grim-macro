package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestKeyNamesRoundTrip(t *testing.T) {
	for vk, name := range keyNames {
		got, err := ParseKey(name)
		if err != nil || got != vk {
			t.Errorf("ParseKey(%q) = %#x, %v; want %#x", name, got, err, vk)
		}
		if KeyName(vk) != name {
			t.Errorf("KeyName(%#x) = %q, want %q", vk, KeyName(vk), name)
		}
		if lower, _ := ParseKey(strings.ToLower(name)); lower != vk {
			t.Errorf("lower-case %q not accepted", name)
		}
	}
	for in, want := range map[string]int{"f5": 0x74, " E ": 0x45, "none": 0, "OFF": 0, "0": 0x30, "-": 0xBD,
		"0x45": 0x45, "Del": 0x2E, "escape": 0x1B, "num5": 0x65, "F24": 0x87, "4": 0x34} {
		if got, err := ParseKey(in); err != nil || got != want {
			t.Errorf("ParseKey(%q) = %#x, %v; want %#x", in, got, err, want)
		}
	}
	for _, bad := range []string{"F25", "mouse4", "EE", "0x07", "0x1FF", "ctrl+e"} {
		if _, err := ParseKey(bad); err == nil {
			t.Errorf("ParseKey(%q) should fail", bad)
		}
	}
}

func TestSeconds(t *testing.T) {
	for in, want := range map[string]time.Duration{"15.7": 15700 * time.Millisecond, "15,7": 15700 * time.Millisecond,
		" 15.700 ": 15700 * time.Millisecond, "0": 0, "2": 2 * time.Second, "15.5674": 15567 * time.Millisecond,
		"15.5676": 15568 * time.Millisecond, ".5": 500 * time.Millisecond} {
		if got, err := ParseSeconds(in); err != nil || got != want {
			t.Errorf("ParseSeconds(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "abc", "1.2.3", "NaN", "inf", "15s"} {
		if _, err := ParseSeconds(bad); err == nil {
			t.Errorf("ParseSeconds(%q) should fail", bad)
		}
	}
	if s := FormatSeconds(15700 * time.Millisecond); s != "15.700" {
		t.Errorf("FormatSeconds = %q", s)
	}
	for _, ms := range []int{0, 1, 999, 15567, 15700, 600000} { // every ms value survives a save/load
		d := time.Duration(ms) * time.Millisecond
		if got, _ := ParseSeconds(FormatSeconds(d)); got != d {
			t.Errorf("%v -> %q -> %v", d, FormatSeconds(d), got)
		}
	}
}

func TestValidate(t *testing.T) {
	h, p := DefaultHotkeys(), DefaultPress()
	if msg := Validate(h, p); msg != "" {
		t.Fatalf("defaults rejected: %s", msg)
	}
	cases := []struct {
		name string
		edit func(*Hotkeys, *PressSettings)
		ok   bool
	}{
		{"two hotkeys on one key", func(h *Hotkeys, p *PressSettings) { h.Box = h.Arm }, false},
		{"hold key is a hotkey", func(h *Hotkeys, p *PressSettings) { p.Key = h.Shot }, false},
		{"hold key is a hotkey, press off", func(h *Hotkeys, p *PressSettings) { p.Key, p.Enabled = h.Shot, false }, true},
		{"hotkeys off may share 0", func(h *Hotkeys, p *PressSettings) { h.Box, h.Area, h.Shot = 0, 0, 0 }, true},
		{"hotkey off frees its key", func(h *Hotkeys, p *PressSettings) { h.Arm, p.Key = 0, 0x74 }, true},
		{"no hold key", func(h *Hotkeys, p *PressSettings) { p.Key = 0 }, false},
		{"no hold key, press off", func(h *Hotkeys, p *PressSettings) { p.Key, p.Enabled = 0, false }, true},
		{"negative delay", func(h *Hotkeys, p *PressSettings) { p.Delay = -time.Millisecond }, false},
		{"delay 0", func(h *Hotkeys, p *PressSettings) { p.Delay = 0 }, true},
		{"delay 600 s", func(h *Hotkeys, p *PressSettings) { p.Delay = maxPressDelay }, true},
		{"delay too long", func(h *Hotkeys, p *PressSettings) { p.Delay = maxPressDelay + time.Millisecond }, false},
		{"hold 0 (tap)", func(h *Hotkeys, p *PressSettings) { p.Hold = 0 }, true},
		{"hold too long", func(h *Hotkeys, p *PressSettings) { p.Hold = maxPressHold + time.Millisecond }, false},
		{"unknown key code", func(h *Hotkeys, p *PressSettings) { h.Arm = 0x07 }, false},
	}
	for _, c := range cases {
		h, p := DefaultHotkeys(), DefaultPress()
		c.edit(&h, &p)
		if msg := Validate(h, p); (msg == "") != c.ok {
			t.Errorf("%s: ok=%v, got %q", c.name, c.ok, msg)
		}
	}
}

// The user's own detector.ini as it was in v3.1 (no key settings yet) loads,
// gains the new settings once with the old values untouched, and the defaults
// are E, 14.470 s, 2 s, F5-F8, snapshots/clips/stats box on, no console,
// white on black.
func TestUserINIGainsKeySettings(t *testing.T) {
	orig, err := os.ReadFile("testdata/detector_v31.ini")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "detector.ini")
	os.WriteFile(p, orig, 0644)
	c, _, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(p)
	if !strings.HasPrefix(string(after), string(orig)) {
		t.Fatal("existing lines changed")
	}
	for _, k := range windowKeys {
		if k == "ui_style" {
			continue // (written by Save only)
		}
		if strings.Count(string(after), "\n"+k+" = ") != 1 {
			t.Errorf("%s not there exactly once", k)
		}
	}
	if strings.Contains(string(after), "key_numbers") {
		t.Error("the removed F9 hotkey was added")
	}
	if c.Keys != DefaultHotkeys() || c.Press != DefaultPress() || c.Options != DefaultOptions() {
		t.Errorf("keys %+v press %+v options %+v", c.Keys, c.Press, c.Options)
	}
	if c.Press.Key != 0x45 || c.Press.Delay != 14470*time.Millisecond || c.Press.Hold != 2*time.Second {
		t.Errorf("press defaults changed: %+v", c.Press)
	}
	if c.Keys != (Hotkeys{Arm: 0x74, Box: 0x75, Area: 0x76, Shot: 0x77, Test: 0x78}) {
		t.Errorf("hotkey defaults changed: %+v", c.Keys)
	}
	if o := c.Options; !o.SaveSnapshots || !o.SaveClips || !o.StatsBox || o.Console || o.TextColor != 0xE6E7EA || o.BackColor != 0x111214 ||
		o.StatsRows != rowFPS|rowLatency|rowShards|rowSpawns || o.OverlayPos != posTopCenter || o.RowColors != defaultRowColors {
		t.Errorf("option defaults changed: %+v", o)
	}
	if c.ROIX != 0.3277 || c.ROIW != 0.4684 {
		t.Errorf("watch area lost: %+v", c)
	}
	c2, _, _ := LoadConfig(p)
	again, _ := os.ReadFile(p)
	if string(again) != string(after) || c2 != c {
		t.Error("second load changed the file or the values")
	}
}

// Saving from the main window rewrites only those lines, and loading
// gives back exactly what was saved.
func TestSaveSettingsRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "detector.ini")
	os.WriteFile(p, []byte(defaultINI), 0644)
	before, _ := os.ReadFile(p)

	h := Hotkeys{Arm: 0x2D, Box: 0, Area: 0x76, Shot: 0x60} // INSERT, off, F7, NUM0
	ps := PressSettings{Enabled: false, Key: 0x46, Delay: 15567 * time.Millisecond, Hold: 1500 * time.Millisecond}
	o := Options{SaveSnapshots: false, SaveClips: true, StatsBox: false, StatsRows: rowProc | rowSpawns, OverlayPos: posCustom, OverlayX: 1234, OverlayY: 56,
		RowColors: [numStatsRows]uint32{0x112233, 0xFFFFFF, 0x445566, 0x778899, 0xAABBCC},
		Console:   true, TextColor: 0x1A2B3C, BackColor: 0xF0E0D0}
	if err := SaveSettings(p, h, ps, o); err != nil {
		t.Fatal(err)
	}
	c, _, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Keys != h || c.Press != ps || c.Options != o {
		t.Errorf("got %+v %+v %+v", c.Keys, c.Press, c.Options)
	}
	after, _ := os.ReadFile(p)
	bl, al := strings.Split(string(before), "\n"), strings.Split(string(after), "\n")
	if len(bl) != len(al) {
		t.Fatalf("line count %d -> %d", len(bl), len(al))
	}
	changed := 0
	for i := range bl {
		if bl[i] != al[i] {
			changed++
			k, _, _ := strings.Cut(bl[i], " =")
			if !contains(windowKeys, k) {
				t.Errorf("unrelated line changed: %q -> %q", bl[i], al[i])
			}
		}
	}
	if changed == 0 {
		t.Error("nothing changed")
	}
	if !strings.Contains(string(after), "\nkey_box = none\n") || !strings.Contains(string(after), "\npress_delay = 15.567\n") ||
		!strings.Contains(string(after), "\nui_text_color = #1A2B3C\n") || !strings.Contains(string(after), "\nshow_console = 1\n") ||
		!strings.Contains(string(after), "\nstats_rows = proc, spawns\n") || !strings.Contains(string(after), "\noverlay_position = custom\n") ||
		!strings.Contains(string(after), "\noverlay_x = 1234\n") ||
		!strings.Contains(string(after), "\nstats_colors = fps #112233, proc #FFFFFF, latency #445566, shards #778899, spawns #AABBCC\n") {
		t.Errorf("unexpected text:\n%s", after)
	}
	if _, err := os.Stat(p + ".tmp"); !os.IsNotExist(err) {
		t.Error("temp file left behind")
	}
}

// A file that lacks the new lines (and LoadConfig hasn't added them) still
// gets them, with their explanations, when saved.
func TestSaveSettingsAppendsMissing(t *testing.T) {
	p := filepath.Join(t.TempDir(), "detector.ini")
	os.WriteFile(p, []byte("settings_version = 2\nroi_x = 0.3"), 0644) // no newline at the end
	h, ps := DefaultHotkeys(), DefaultPress()
	ps.Delay = 15570 * time.Millisecond
	if err := SaveSettings(p, h, ps, DefaultOptions()); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	s := string(b)
	if !strings.HasPrefix(s, "settings_version = 2\nroi_x = 0.3\n") || !strings.Contains(s, "\npress_delay = 15.570\n") ||
		!strings.Contains(s, "# Seconds from the spawn's first frame") || !strings.Contains(s, "# --- Window and overlay") ||
		!strings.Contains(s, "\nui_background_color = #111214\n") || !strings.Contains(s, "\nui_style = 2\n") {
		t.Errorf("got:\n%s", s)
	}
	c, _, err := LoadConfig(p)
	if err != nil || c.Press.Delay != 15570*time.Millisecond || c.ROIX != 0.3 || c.Options != DefaultOptions() {
		t.Errorf("err=%v %+v", err, c)
	}
}

// A v3.3 file with the F9 hotkey still loads (the line is ignored), and the
// first save takes that line out, fixes the comment that pointed at F9 and
// leaves everything else as it was.
func TestF9LineDroppedOnSave(t *testing.T) {
	orig, err := os.ReadFile("testdata/detector_v33.ini")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "detector.ini")
	os.WriteFile(p, orig, 0644)
	c, _, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	loaded, _ := os.ReadFile(p)
	if !strings.HasPrefix(string(loaded), string(orig)) || !strings.Contains(string(loaded), "\nkey_numbers = F9\n") {
		t.Fatal("loading changed existing lines")
	}
	if c.Press.Delay != 14635*time.Millisecond || c.ROIW != 0.3334 || c.ConfirmMs != 34 || c.Options != DefaultOptions() {
		t.Errorf("values lost: %+v", c)
	}
	if err := SaveSettings(p, c.Keys, c.Press, c.Options); err != nil {
		t.Fatal(err)
	}
	saved, _ := os.ReadFile(p)
	s := string(saved)
	if strings.Contains(s, "key_numbers") || strings.Contains(s, "press F9") {
		t.Errorf("the old F9 hotkey is still in the file:\n%s", s)
	}
	want := strings.Replace(strings.Replace(string(loaded), "key_numbers = F9\n", "", 1),
		"(press F9 in-game to see live numbers)", "(the stats box under ARMED shows live numbers)", 1)
	// (and the v4.8 colours, which replaced the old white on black, with ui_style)
	want = strings.Replace(strings.Replace(want, "ui_text_color = #FFFFFF", "ui_text_color = #E6E7EA", 1),
		"ui_background_color = #000000", "ui_background_color = #111214", 1)
	want += "\n# --- Added by a newer version ---\n" + iniBlock("ui_style")
	if s != want {
		t.Errorf("save changed more than the F9 lines:\n%s", s)
	}
	c2, _, err := LoadConfig(p)
	if err != nil || c2 != c {
		t.Errorf("reload: %v\n%+v\n%+v", err, c2, c)
	}
}

func TestBadKeyINI(t *testing.T) {
	for _, bad := range []string{"key_arm = F99", "press_delay = soon", "key_box = F5"} {
		p := filepath.Join(t.TempDir(), "detector.ini")
		os.WriteFile(p, []byte(setKeysLine(defaultINI, bad)), 0644)
		if _, _, err := LoadConfig(p); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func setKeysLine(text, line string) string {
	k, v, _ := strings.Cut(line, "=")
	return setKeys(text, map[string]string{strings.TrimSpace(k): strings.TrimSpace(v)})
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Main window layout: inside the window, nothing overlapping, every control
// inside one group box (apart from Save, Defaults and the status line), one
// key box + checkbox per hotkey - at its smallest size, and made bigger
// (wider, taller, both), when the right-hand column grows with it.
func TestSettingsLayout(t *testing.T) {
	for _, d := range [][2]int{{0, 0}, {500, 0}, {0, 400}, {900, 600}} {
		checkLayout(t, d[0], d[1])
	}
	// what grows: the activity list both ways, and nothing in the left column
	for _, c := range settingsLayout() {
		x, y, w, h := growRect(c.grow, c.x, c.y, c.w, c.h, 100, 50)
		switch {
		case c.id == idLog && (w != c.w+100 || h != c.h+50 || x != c.x || y != c.y):
			t.Error("the activity list doesn't grow both ways")
		case c.page != pageTune && c.x+c.w <= 320+tabW && (w != c.w || h != c.h || y != c.y):
			t.Errorf("%q in the left column moves", c.text)
		}
	}
}

func checkLayout(t *testing.T, dx, dy int) {
	t.Helper()
	l := settingsLayout()
	for i := range l {
		c := &l[i]
		c.x, c.y, c.w, c.h = growRect(c.grow, c.x, c.y, c.w, c.h, dx, dy)
	}
	W, H := settingsW+dx, settingsH+dy
	ids := map[int]bool{}
	var groups []ctlSpec
	for _, c := range l {
		if ids[c.id] {
			t.Errorf("duplicate id %d", c.id)
		}
		ids[c.id] = true
		if c.x < 0 || c.y < 0 || c.x+c.w > W || c.y+c.h > H || c.w <= 0 || c.h <= 0 {
			t.Errorf("%q (%d) outside the window: %+v", c.text, c.id, c)
		}
		if c.kind == kGroup {
			groups = append(groups, c)
		}
	}
	for i := range hotkeyInfo {
		if !ids[idHKKey+i] || !ids[idHKCheck+i] {
			t.Errorf("hotkey %d has no controls", i)
		}
	}
	if ids[idHKKey+len(hotkeyInfo)] || ids[idHKCheck+len(hotkeyInfo)] {
		t.Error("controls for a hotkey that doesn't exist")
	}
	for _, id := range append([]int{idSave, idDefaults, idStatus, idPressOn, idPressKey, idDelay, idHold,
		idTextCol, idBackCol, idStrip, idLog, idOpenDir, idPosCtr, idPosRight, idPosPick, idMon, idReplay, idShowBox, idResAuto, idRes1080, idRes1440, idSwatch}, optionChecks...) {
		if !ids[id] {
			t.Errorf("missing control %d", id)
		}
	}
	for i := range statsRowNames {
		if !ids[idRow+i] || !ids[idRowCol+i] {
			t.Errorf("stats row %d has no checkbox or colour", i)
		}
		// its colour right under it, no wider
		var box, col ctlSpec
		for _, c := range l {
			if c.id == idRow+i {
				box = c
			} else if c.id == idRowCol+i {
				col = c
			}
		}
		if col.kind != kSwatch || col.w != col.h || col.w > 14 || col.x < box.x || col.x+col.w > box.x+box.w || col.y < box.y+box.h || col.y > box.y+box.h+4 {
			t.Errorf("stats row %d's colour %+v isn't under its checkbox %+v", i, col, box)
		}
	}
	if ids[idRow+len(statsRowNames)] || ids[idRowCol+len(statsRowNames)] {
		t.Error("controls for a stats row that doesn't exist")
	}
	if idRow+numStatsRows > idRowCol || idRowCol+numStatsRows > idLabel {
		t.Error("stats row ids run into others")
	}
	// (controls on different pages never show together)
	samePage := func(a, b ctlSpec) bool { return a.page == pageAll || b.page == pageAll || a.page == b.page }
	overlap := func(a, b ctlSpec) bool {
		return samePage(a, b) && a.x < b.x+b.w && b.x < a.x+a.w && a.y < b.y+b.h && b.y < a.y+a.h
	}
	in := func(a, b ctlSpec) bool {
		return samePage(a, b) && a.x >= b.x && a.y >= b.y && a.x+a.w <= b.x+b.w && a.y+a.h <= b.y+b.h
	}
	free := map[int]bool{idSave: true, idDefaults: true, idStatus: true, idMon: true, idTabMain: true, idTabTune: true}
	for i, a := range l {
		if a.kind == kGroup {
			for _, b := range l[i+1:] {
				if b.kind == kGroup && overlap(a, b) {
					t.Errorf("group boxes %q and %q overlap", a.text, b.text)
				}
			}
			continue
		}
		for _, b := range l[i+1:] {
			if b.kind != kGroup && overlap(a, b) {
				t.Errorf("overlap: %q %+v and %q %+v", a.text, a, b.text, b)
			}
		}
		inside := 0
		for _, g := range groups {
			if in(a, g) {
				inside++
				// clear of the card's edge, and of its title (things on the
				// title row sit right of it)
				if a.x < g.x+8 || a.x+a.w > g.x+g.w-8 || a.y < g.y+8 || a.y+a.h > g.y+g.h-4 ||
					(a.y < g.y+cardTop-4 && a.x < g.x+100) {
					t.Errorf("%q is on the %q frame", a.text, g.text)
				}
			} else if overlap(a, g) { // partly inside = drawn across its frame
				t.Errorf("%q crosses the %q frame", a.text, g.text)
			}
		}
		if !free[a.id] && inside != 1 {
			t.Errorf("%q not inside a group", a.text)
		}
	}
}

// Every key that can be picked survives Save -> detector.ini -> load.
func TestEveryKeySurvivesSave(t *testing.T) {
	p := filepath.Join(t.TempDir(), "detector.ini")
	os.WriteFile(p, []byte(defaultINI), 0644)
	for vk := range keyNames {
		h := Hotkeys{Arm: vk}
		ps := DefaultPress()
		ps.Enabled = vk != ps.Key
		if err := SaveSettings(p, h, ps, DefaultOptions()); err != nil {
			t.Fatal(err)
		}
		c, _, err := LoadConfig(p)
		if err != nil || c.Keys.Arm != vk {
			t.Errorf("%s (%#x): got %#x, %v", KeyName(vk), vk, c.Keys.Arm, err)
		}
	}
}

// The detector.ini shipped next to the program (tuned for the Ogre doorway)
// loads cleanly with the intended watch area and settings.
func TestShippedINI(t *testing.T) {
	orig, err := os.ReadFile("../detector.ini")
	if err != nil {
		t.Skip("no ../detector.ini")
	}
	p := filepath.Join(t.TempDir(), "detector.ini")
	os.WriteFile(p, orig, 0644)
	c, _, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(p)
	if string(after) != string(orig) {
		t.Error("shipped file is missing settings (loading had to add some)")
	}
	x, y, w, h := c.ROIPixels(1920, 1080)
	t.Logf("box %d,%d %dx%d confirm_ms %d press %s", x, y, w, h, c.ConfirmMs, PressSummary(c.Press))
}

// A v3.4 detector.ini gains just the v3.5 lines (the stats box rows and the
// overlay position) and the v3.7 ones (window size), with their
// explanations, and keeps everything else.
func TestV34INIGainsOverlayLines(t *testing.T) {
	orig, err := os.ReadFile("testdata/detector_v34.ini")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "detector.ini")
	os.WriteFile(p, orig, 0644)
	c, _, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(p)
	if !strings.HasPrefix(string(after), string(orig)) {
		t.Fatal("existing lines changed")
	}
	added := string(after[len(orig):])
	want := "\n# --- Added by a newer version ---\n" + iniBlock("stats_rows") + iniBlock("overlay_position") +
		iniBlock("window_width") + iniBlock("window_height") + iniBlock("key_testing") +
		iniBlock("stats_colors") + iniBlock("overlay_x") + iniBlock("overlay_y") + setKeysLine(iniBlock("min_spread"), "min_spread = 0") + setKeysLine(iniBlock("min_cloud_share"), "min_cloud_share = 0") + iniBlock("resolution") +
		iniBlock("show_on_stream") +
		iniBlock("swatch_custom") + iniBlock("show_area_on_stream") + iniBlock("nvidia_clipping") + iniBlock("tuned_profile")
	if added != want {
		t.Errorf("appended:\n%q\nwant:\n%q", added, want)
	}
	if c.StatsRows != rowFPS|rowLatency|rowShards|rowSpawns || c.OverlayPos != posTopCenter || c.Press.Delay != 14480*time.Millisecond || c.ROIW != 0.3334 {
		t.Errorf("values: %+v", c)
	}
	if c.ShownStatsRows() != rowFPS|rowLatency|rowShards|rowSpawns {
		t.Errorf("shown rows %b", c.ShownStatsRows())
	}
}

// The window size is saved into detector.ini without touching anything else,
// and added (with its explanation) to a file that doesn't have it yet.
func TestSaveWindowSize(t *testing.T) {
	p := filepath.Join(t.TempDir(), "detector.ini")
	os.WriteFile(p, []byte(defaultINI), 0644)
	if err := SaveWindowSize(p, 1100, 640); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	want := strings.Replace(strings.Replace(defaultINI, "window_width = 0", "window_width = 1100", 1), "window_height = 0", "window_height = 640", 1)
	if string(b) != want {
		t.Errorf("changed more than the size:\n%s", b)
	}
	c, _, err := LoadConfig(p)
	if err != nil || c.WindowW != 1100 || c.WindowH != 640 {
		t.Errorf("load: %v %d %d", err, c.WindowW, c.WindowH)
	}
	// a file from before v3.7 (not loaded first, so the lines are missing)
	orig, _ := os.ReadFile("testdata/detector_v34.ini")
	os.WriteFile(p, orig, 0644)
	if err := SaveWindowSize(p, 900, 600); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(p)
	if !strings.HasPrefix(string(b), string(orig)) || !strings.HasSuffix(string(b), "\nwindow_width = 900\nwindow_height = 600\n") ||
		!strings.Contains(string(b), "# Drag its edges to change it") {
		t.Errorf("appended:\n%s", b[len(orig):])
	}
	c, _, err = LoadConfig(p)
	if err != nil || c.WindowW != 900 || c.WindowH != 600 {
		t.Errorf("load: %v %d %d", err, c.WindowW, c.WindowH)
	}
}

// A v3.5 / v3.6 detector.ini gains just the window size lines.
func TestV36INIGainsWindowSize(t *testing.T) {
	orig, err := os.ReadFile("testdata/detector_v36.ini")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "detector.ini")
	os.WriteFile(p, orig, 0644)
	c, _, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(p)
	want := string(orig) + "\n# --- Added by a newer version ---\n" + iniBlock("window_width") + iniBlock("window_height") + iniBlock("key_testing") +
		iniBlock("stats_colors") + iniBlock("overlay_x") + iniBlock("overlay_y") + setKeysLine(iniBlock("min_spread"), "min_spread = 0") + setKeysLine(iniBlock("min_cloud_share"), "min_cloud_share = 0") + iniBlock("resolution") +
		iniBlock("show_on_stream") +
		iniBlock("swatch_custom") + iniBlock("show_area_on_stream") + iniBlock("nvidia_clipping") + iniBlock("tuned_profile")
	if string(after) != want {
		t.Errorf("got:\n%s", after[len(orig):])
	}
	if c.WindowW != 0 || c.WindowH != 0 || c.Press.Delay != 14480*time.Millisecond || c.OverlayPos != posTopCenter {
		t.Errorf("values: %+v", c)
	}
}

// A key picked in the main window changes just that key, and is refused if
// it clashes.
func TestPickKey(t *testing.T) {
	h, p := DefaultHotkeys(), DefaultPress()
	h2, p2, what, prob := PickKey(h, p, 1, 0x47) // box -> G
	if prob != "" || h2.Box != 0x47 || h2.Arm != h.Arm || p2 != p || what != "Show / hide watch box" {
		t.Errorf("box: %+v %+v %q %q", h2, p2, what, prob)
	}
	if _, _, _, prob := PickKey(h, p, 0, h.Shot); prob == "" {
		t.Error("two hotkeys on one key accepted")
	}
	if _, _, _, prob := PickKey(h, p, -1, h.Arm); prob == "" {
		t.Error("key to hold = a hotkey accepted")
	}
	p.Enabled = false
	if _, p2, what, prob := PickKey(h, p, -1, h.Arm); prob != "" || p2.Key != h.Arm || what != "Key to hold" {
		t.Errorf("key press off: %q %+v", prob, p2)
	}
	h.Box = 0 // turned off: picking a key turns it on
	if h2, _, _, prob := PickKey(h, DefaultPress(), 1, 0x75); prob != "" || h2.Box != 0x75 {
		t.Errorf("off hotkey: %q %+v", prob, h2)
	}
	if h2, _, what, prob := PickKey(DefaultHotkeys(), DefaultPress(), 4, 0x79); prob != "" || h2.Test != 0x79 || what != "Testing mode" {
		t.Errorf("testing key: %q %q %+v", prob, what, h2)
	}
}

// An ini that already uses F9 (the new testing key's default) for something
// else still loads: the testing key is added turned off.
func TestTestingKeyAddedOffIfF9Taken(t *testing.T) {
	orig, err := os.ReadFile("testdata/detector_v36.ini")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"key_screenshot = F9", "key_arm = F9"} {
		p := filepath.Join(t.TempDir(), "detector.ini")
		os.WriteFile(p, []byte(setKeysLine(string(orig), line)), 0644)
		c, _, err := LoadConfig(p)
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		if c.Keys.Test != 0 {
			t.Errorf("%s: testing key %s", line, KeyName(c.Keys.Test))
		}
		b, _ := os.ReadFile(p)
		if !strings.Contains(string(b), "\nkey_testing = none\n") {
			t.Errorf("%s: not added as none", line)
		}
		if c2, _, err := LoadConfig(p); err != nil || c2 != c {
			t.Errorf("%s: reload %v", line, err)
		}
	}
	// press key F9 with the key press on
	p := filepath.Join(t.TempDir(), "detector.ini")
	os.WriteFile(p, []byte(setKeysLine(string(orig), "press_key = F9")), 0644)
	if c, _, err := LoadConfig(p); err != nil || c.Keys.Test != 0 || c.Press.Key != 0x78 {
		t.Errorf("press key F9: %v %+v", err, c.Keys)
	}
	// F9 free: added as F9
	os.WriteFile(p, orig, 0644)
	if c, _, err := LoadConfig(p); err != nil || c.Keys.Test != 0x78 {
		t.Errorf("F9 free: %v %+v", err, c.Keys)
	}
}

// Saving a v3.5-v3.9 file brings the overlay_position comment up to date
// (it now mentions custom) and keeps every value.
func TestOverlayCommentUpdatedOnSave(t *testing.T) {
	orig, err := os.ReadFile("testdata/detector_v36.ini")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "detector.ini")
	os.WriteFile(p, orig, 0644)
	c, _, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	c.OverlayPos, c.OverlayX, c.OverlayY = posCustom, 2000, 15
	if err := SaveSettings(p, c.Keys, c.Press, c.Options); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	s := string(b)
	if strings.Contains(s, "top_center or top_right.") || !strings.Contains(s, "# top_right or custom.\noverlay_position = custom\n") {
		t.Errorf("comment not updated:\n%s", s)
	}
	c2, _, err := LoadConfig(p)
	if err != nil || c2 != c {
		t.Errorf("reload: %v\n%+v\n%+v", err, c2, c)
	}
}

// The main window, the detection loop (a new watch area) and closing the
// window may write detector.ini at the same moment: none of them loses the
// others' change, and the file is always complete.
func TestINIWritesDontCollide(t *testing.T) {
	for run := 0; run < 20; run++ {
		p := filepath.Join(t.TempDir(), "detector.ini")
		os.WriteFile(p, []byte(defaultINI), 0644)
		o := DefaultOptions()
		o.OverlayPos, o.OverlayX, o.OverlayY = posCustom, 300+run, 40
		var wg sync.WaitGroup
		errs := make(chan error, 3)
		for _, f := range []func() error{
			func() error { return SaveSettings(p, DefaultHotkeys(), DefaultPress(), o) },
			func() error { return SaveROI(p, 0.1, 0.2, 0.3, 0.4) },
			func() error { return SaveWindowSize(p, 900, 700) },
		} {
			wg.Add(1)
			go func() { defer wg.Done(); errs <- f() }()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
		c, _, err := LoadConfig(p)
		if err != nil {
			t.Fatal(err)
		}
		if c.OverlayPos != posCustom || c.OverlayX != 300+run || c.ROIX != 0.1 || c.ROIH != 0.4 || c.WindowW != 900 || c.WindowH != 700 {
			t.Fatalf("run %d: a change was lost: %+v", run, c)
		}
	}
}

// An older detector.ini with the old white on black shows the v4.8 colours
// (the file isn't changed until Save, which writes them with ui_style); one
// saved with ui_style keeps white on black if that was picked.
func TestOldColorsGetNewLook(t *testing.T) {
	p := filepath.Join(t.TempDir(), "detector.ini")
	old := "settings_version = 2\nui_text_color = #FFFFFF\nui_background_color = #000000\n"
	os.WriteFile(p, []byte(old), 0644)
	c, _, err := LoadConfig(p)
	if err != nil || c.TextColor != DefaultOptions().TextColor || c.BackColor != DefaultOptions().BackColor {
		t.Fatalf("err=%v colours %06X on %06X", err, c.TextColor, c.BackColor)
	}
	if b, _ := os.ReadFile(p); !strings.Contains(string(b), "ui_background_color = #000000\n") {
		t.Error("loading changed the colours in the file")
	}
	o := c.Options
	o.TextColor, o.BackColor = 0xFFFFFF, 0
	if err := SaveSettings(p, c.Keys, c.Press, o); err != nil {
		t.Fatal(err)
	}
	if c, _, err = LoadConfig(p); err != nil || c.TextColor != 0xFFFFFF || c.BackColor != 0 {
		t.Errorf("picked white on black not kept: err=%v %06X on %06X", err, c.TextColor, c.BackColor)
	}
}
