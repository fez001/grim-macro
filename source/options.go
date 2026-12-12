package main

// The main window's "Saving and window" and "In-game overlay" settings, and
// its colours: all of them are worked out from the text and background
// colours picked there. No Windows calls here, so it's tested on any OS.

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Options are the main window's saving, window and overlay settings.
type Options struct {
	SaveSnapshots bool                 // a picture of the watch area for every detection (snapshots folder)
	SaveClips     bool                 // what the detector saw around every detection (clips folder)
	StatsBox      bool                 // live numbers under the ARMED / DISARMED label
	StatsRows     uint8                // which of them: bit i = statsRowNames[i]
	OverlayPos    uint8                // where the stats box (or label) goes: posTopCenter, posTopRight, posCustom
	OverlayX      int                  // posCustom: its top-left corner, in pixels from the watched monitor's top-left
	OverlayY      int                  //
	RowColors     [numStatsRows]uint32 // the stats box's row names, 0xRRGGBB (the FPS number too)
	OnStream      bool                 // the main window (and the clip viewer) can be seen in screen captures while clear of the watch area
	Console       bool                 // also show the console window
	TextColor     uint32               // main window text, 0xRRGGBB
	BackColor     uint32               // main window background, 0xRRGGBB
	Swatch        bool                 // detect with the Swatch custom settings (detector_swatch.ini) instead of detector.ini's
	AreaOnStream  bool                 // the watch-area box (and its label) can be seen in screenshots and screen captures
	Tuned         bool                 // detect with the Tuned profile (detector_tuned.ini, Tuning tab)
	NvidiaClip    bool                 // hide no window from screen captures, so NVIDIA Instant Replay (Desktop capture) isn't blocked
}

// The game's resolution sets how big it draws everything: the sizes in
// pixels in detector.ini are written for 1440p, and at any other height the
// detector scales them (Settings.Scaled) by height/1440, so they work the same
// (0.75 at 1080p). The height normally comes from the watched monitor
// ("auto"); detector.ini can fix it instead.
const baseHeight = 1440

// ResScale is how big the game draws things on a screen h pixels tall,
// relative to 1440p (h <= 0: 1).
func ResScale(h int) float64 {
	if h <= 0 {
		return 1
	}
	return float64(h) / baseHeight
}

// ParseResolution reads resolution: auto (0), or a height like 1080p, 1080
// or 1920x1080 (1080).
func ParseResolution(s string) (int, error) {
	v := strings.NewReplacer(" ", "", "*", "x", "\u00d7", "x").Replace(strings.ToLower(strings.TrimSpace(s)))
	if v == "auto" || v == "" {
		return 0, nil
	}
	if _, after, ok := strings.Cut(v, "x"); ok {
		v = after
	}
	h, err := strconv.Atoi(strings.TrimSuffix(v, "p"))
	if err != nil || h < 480 || h > 4320 {
		return 0, fmt.Errorf("%q is not a resolution (use auto, or a height like 1080p or 1440p)", s)
	}
	return h, nil
}

// FormatResolution is how detector.ini writes a resolution setting.
func FormatResolution(h int) string {
	if h <= 0 {
		return "auto"
	}
	return strconv.Itoa(h) + "p"
}

// ScalePos moves a position in pixels (the custom overlay position) from a
// screen fromH pixels tall to one toH tall, so it stays at the same spot.
func ScalePos(v, fromH, toH int) int {
	if fromH <= 0 || toH <= 0 || fromH == toH {
		return v
	}
	return max(int(math.Round(float64(v)*float64(toH)/float64(fromH))), 0)
}

// The stats box's rows, top to bottom.
const numStatsRows = 5

var statsRowNames = [numStatsRows]string{"FPS", "PROC", "LATENCY", "SHARDS", "SPAWNS"}

// Where the stats box (or the ARMED / DISARMED label) goes.
const (
	posTopCenter = iota
	posTopRight
	posCustom
	numPositions
)

var positionNames = [numPositions]string{"top_center", "top_right", "custom"}

// The row names' colours as they came (blue, amber, violet, green, coral).
var defaultRowColors = [numStatsRows]uint32{0x4DA6FF, 0xFFBE46, 0xB48CFF, 0x5ADC78, 0xFF7A7A}

const (
	allStatsRows = 1<<numStatsRows - 1
	rowFPS       = 1 << 0
	rowProc      = 1 << 1
	rowLatency   = 1 << 2
	rowShards    = 1 << 3
	rowSpawns    = 1 << 4
)

func DefaultOptions() Options {
	return Options{SaveSnapshots: true, SaveClips: true, StatsBox: true,
		StatsRows: rowFPS | rowLatency | rowShards | rowSpawns, OverlayPos: posTopCenter, RowColors: defaultRowColors,
		TextColor: 0xE6E7EA, BackColor: 0x111214}
}

// ShownStatsRows is the rows the stats box shows (0 = no box).
func (o Options) ShownStatsRows() uint8 {
	if !o.StatsBox {
		return 0
	}
	return o.StatsRows & allStatsRows
}

// Problem is "" if the options can be used, else what's wrong with them.
func (o Options) Problem() string {
	if o.StatsBox && o.StatsRows&allStatsRows == 0 {
		return "Stats box: tick at least one of " + strings.Join(statsRowNames[:], ", ") + ", or untick Stats box."
	}
	for i, c := range o.RowColors {
		if p := RowColorProblem(i, c); p != "" {
			return p
		}
	}
	return ColorProblem(o.TextColor, o.BackColor)
}

// RowColorProblem is "" if stats box row i's name can be read in colour c
// on the box's black.
func RowColorProblem(i int, c uint32) string {
	if contrast(c, 0) < minContrast {
		return statsRowNames[i] + "'s colour is too dark to read on the black stats box. Pick a lighter one."
	}
	return ""
}

// OptionsSummary is one line for the activity list.
func OptionsSummary(o Options) string {
	on := func(b bool) string {
		if b {
			return "on"
		}
		return "off"
	}
	box := "off"
	if o.ShownStatsRows() != 0 {
		box = FormatStatsRows(o.StatsRows)
	}
	return fmt.Sprintf("snapshots %s | clips %s | stats box %s | %s | on stream %s | area on stream %s | console %s | colours %s on %s | Swatch custom %s | NVIDIA clipping %s",
		on(o.SaveSnapshots), on(o.SaveClips), box, positionText(o), on(o.OnStream), on(o.AreaOnStream),
		on(o.Console), FormatColor(o.TextColor), FormatColor(o.BackColor), on(o.Swatch), on(o.NvidiaClip))
}

// ParseStatsRows reads "fps, latency, shards" (any order and case, commas
// or spaces between) or "none".
func ParseStatsRows(s string) (uint8, error) {
	var rows uint8
	for _, w := range strings.FieldsFunc(strings.ToUpper(s), func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
		if w == "NONE" {
			continue
		}
		i := 0
		for i < len(statsRowNames) && statsRowNames[i] != w {
			i++
		}
		if i == len(statsRowNames) {
			return 0, fmt.Errorf("%q is not a stats box row (use fps, proc, latency, shards, spawns, or none)", strings.ToLower(w))
		}
		rows |= 1 << i
	}
	return rows, nil
}

// FormatStatsRows is the inverse of ParseStatsRows: "fps, latency, shards, spawns".
func FormatStatsRows(rows uint8) string {
	var l []string
	for i, n := range statsRowNames {
		if rows&(1<<i) != 0 {
			l = append(l, strings.ToLower(n))
		}
	}
	if len(l) == 0 {
		return "none"
	}
	return strings.Join(l, ", ")
}

// ParsePosition reads overlay_position: top_center (or centre), top_right
// or custom.
func ParsePosition(s string) (uint8, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "top_center", "top_centre", "center", "centre":
		return posTopCenter, nil
	case "top_right", "right":
		return posTopRight, nil
	case "custom":
		return posCustom, nil
	}
	return 0, fmt.Errorf("%q is not a position (use top_center, top_right or custom)", s)
}

func FormatPosition(pos uint8) string {
	if pos < numPositions {
		return positionNames[pos]
	}
	return positionNames[posTopCenter]
}

func positionText(o Options) string {
	if o.OverlayPos == posCustom {
		return fmt.Sprintf("overlay at %d, %d", o.OverlayX, o.OverlayY)
	}
	return "overlay " + strings.ReplaceAll(FormatPosition(o.OverlayPos), "_", " ")
}

// ParseRowColors reads stats_colors: "fps #4DA6FF, latency #B48CFF, ..."
// (any of the rows, any order; the others keep their default colour).
func ParseRowColors(s string) ([numStatsRows]uint32, error) {
	cols := defaultRowColors
	for _, part := range strings.Split(s, ",") {
		f := strings.Fields(part)
		if len(f) == 0 {
			continue
		}
		i := 0
		for i < numStatsRows && !strings.EqualFold(statsRowNames[i], f[0]) {
			i++
		}
		if len(f) != 2 || i == numStatsRows {
			return cols, fmt.Errorf("%q: use a row name and a colour, like fps #4DA6FF", strings.TrimSpace(part))
		}
		c, err := ParseColor(f[1])
		if err != nil {
			return cols, err
		}
		cols[i] = c
	}
	return cols, nil
}

// FormatRowColors is the inverse of ParseRowColors, every row in order.
func FormatRowColors(cols [numStatsRows]uint32) string {
	parts := make([]string, numStatsRows)
	for i, n := range statsRowNames {
		parts[i] = strings.ToLower(n) + " " + FormatColor(cols[i])
	}
	return strings.Join(parts, ", ")
}

// OverlayLayout is what the in-game overlay needs to know from the options.
type OverlayLayout struct {
	Rows         uint8 // stats box rows shown (0 = no box: the label instead)
	Pos          uint8
	X, Y         int
	Colors       [numStatsRows]uint32
	AreaOnStream bool // the watch-area box shows in screen captures
	NvidiaClip   bool // no window is hidden from captures; the label / stats box keeps clear of the watch area
}

func (o Options) Layout() OverlayLayout {
	return OverlayLayout{o.ShownStatsRows(), o.OverlayPos, o.OverlayX, o.OverlayY, o.RowColors, o.AreaOnStream, o.NvidiaClip}
}

// ParseColor reads "#RRGGBB" (or "RRGGBB") as 0xRRGGBB.
func ParseColor(s string) (uint32, error) {
	t := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(t) == 6 {
		if v, err := strconv.ParseUint(t, 16, 32); err == nil {
			return uint32(v), nil
		}
	}
	return 0, fmt.Errorf("%q is not a colour (use #RRGGBB, like #FFFFFF for white)", s)
}

// FormatColor is the inverse of ParseColor: 0xFFFFFF -> "#FFFFFF".
func FormatColor(c uint32) string { return fmt.Sprintf("#%06X", c&0xFFFFFF) }

// luminance is the WCAG relative luminance of 0xRRGGBB (0 = black, 1 = white).
func luminance(c uint32) float64 {
	ch := func(v uint32) float64 {
		x := float64(v&0xFF) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c>>16) + 0.7152*ch(c>>8) + 0.0722*ch(c)
}

// contrast is the WCAG contrast ratio of two colours: 1 (same) to 21 (black/white).
func contrast(a, b uint32) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

const minContrast = 3.0 // the WCAG minimum for large text

// ColorProblem is "" if text of colour fg can be read on bg.
func ColorProblem(fg, bg uint32) string {
	if contrast(fg, bg) < minContrast {
		return "Those text and background colours are too close to read. Pick colours further apart."
	}
	return ""
}

// The main window's colours before v4.8 (white on black): an older
// detector.ini with exactly these gets the new defaults (LoadConfig).
const oldTextColor, oldBackColor = 0xFFFFFF, 0x000000

// palette is every colour of the main window, 0xRRGGBB. All of the greys are
// steps between the background and the text, so a picked pair of colours
// gives a whole ramp: the window's background, the cards on it, the boxes
// and buttons on the cards, hairlines, and the muted text.
type palette struct {
	Bg, Text, TextOff, Box, BoxOff, Border, Frame, Button, ButtonDn uint32
	Surface, Hover, Well                                            uint32 // cards; a button under the mouse; the activity list
	Accent, AccentInk                                               uint32 // ticks, choices, the chosen page, focus; and what's drawn on it
	Good, Event, Warn, Bad                                          uint32
	Light                                                           bool // light background: darker highlight colours, light scroll bar
}

// mixRGB goes n/255 of the way from colour a to colour b, per channel.
func mixRGB(a, b, n uint32) uint32 {
	var out uint32
	for sh := 0; sh <= 16; sh += 8 {
		x, y := int(a>>sh&0xFF), int(b>>sh&0xFF)
		out |= uint32(x+(y-x)*int(n)/255) << sh
	}
	return out
}

// makePalette works out the window's colours from its text and background.
func makePalette(text, bg uint32) palette {
	m := func(n uint32) uint32 { return mixRGB(bg, text, n) }
	p := palette{Bg: bg, Text: text,
		Surface: m(12), Frame: m(22), Well: m(5),
		BoxOff: m(16), Box: m(26), Button: m(30), Hover: m(42), ButtonDn: m(58),
		Border: m(70), TextOff: m(140), Light: luminance(bg) > 0.4}
	if p.Light {
		p.Accent = 0x005FB8
		p.Good, p.Event, p.Warn, p.Bad = 0x1E7B34, 0x005A9E, 0x8A5300, 0xC42B1C
	} else {
		p.Accent = 0x4CC2FF
		p.Good, p.Event, p.Warn, p.Bad = 0x5ADC78, 0x4CC2FF, 0xFFB547, 0xFF6B6B
	}
	p.AccentInk = 0xFFFFFF // a tick or dot on the accent: white or near-black, whichever reads
	if contrast(p.Accent, 0xFFFFFF) < contrast(p.Accent, 0x0D0E10) {
		p.AccentInk = 0x0D0E10
	}
	return p
}
