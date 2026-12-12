package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
)

type Config struct {
	Monitor int // -1 = primary monitor
	// Watch area as fractions of the screen (0..1), so it works at any resolution.
	ROIX, ROIY, ROIW, ROIH float64
	Settings
	RearmMs     int  // after a spawn, ready for the next once nothing has moved there for this long
	oldCooldown bool // the file still has the old cooldown_ms (no longer used)
	Beep        bool
	BeepHz      int
	BeepMs      int
	StartArmed  bool // detection on at startup (else press F5)
	Version     int  // settings_version in the file (0 = written by v1)
	Keys        Hotkeys
	Press       PressSettings
	Options         // saving snapshots/clips, stats box, console, colours
	WindowW     int // main window size at 100% scaling (0 = the smallest); remembered when it's closed
	WindowH     int
	Resolution  int // the game's height in pixels: 0 = auto (the watched monitor's)
	screenH     int // the watched monitor's height (set once capture has started)
	// Swatch custom (swatch.go): detection settings from detector_swatch.ini,
	// used instead of the ones above while Options.Swatch is on.
	SwatchSet Settings
	SwatchRes int    // its resolution setting (0 = auto)
	SwatchErr string // why detector_swatch.ini couldn't be used ("" = it can)
	// Tuned profile (tuned.go): detector_tuned.ini, used before both while
	// Options.Tuned is on and the file is there.
	TunedSet   Settings
	TunedFound bool
	TunedErr   string
}

func DefaultConfig() Config {
	return Config{
		Monitor: -1,
		// Hollow's tuned settings (2560x1440): watch area x 410-1638, y 60-771.
		ROIX: 0.16, ROIY: 0.0417, ROIW: 0.48, ROIH: 0.4938,
		Settings: Settings{
			SpeckSize:     11,
			SpeckContrast: 24,
			BrightMin:     95,
			DriftPx:       3,
			MinPixels:     50,
			MinCells:      14,
			MinSpecks:     16,
			MinClump:      16,
			ClumpPx:       160,
			MinSpread:     72,
			MinCloudShare: 50,
			RefreshMs:     150,
			SpikeRise:     40,
			ConfirmFrames: 2,
			ConfirmMs:     34,
			MaxPixels:     4000,
			BrightShift:   30,
			MaxMotion:     80,
			ParallaxPx:    12,
		},
		RearmMs: 500,
		Beep:    true,
		BeepHz:  1400,
		BeepMs:  120,
		Keys:    DefaultHotkeys(),
		Press:   DefaultPress(),
		Options: DefaultOptions(),
	}
}

const defaultINI = `# Spawn detector settings. Lines starting with # are comments.
# Edit, save, and restart the detector to apply.
settings_version = 2

# Which monitor to watch: -1 = main monitor, or 0, 1, 2... (pick it next to Save)
monitor = -1

# Watch area, as fractions of the screen (0.0 - 1.0) so it works at any resolution.
# x/y = top-left corner, w/h = width/height. Press F8 in-game to save a screenshot
# with this area drawn as a red box, to check it's in the right place.
roi_x = 0.1600
roi_y = 0.0417
roi_w = 0.4800
roi_h = 0.4938

# The game's resolution. The sizes in pixels below (speck_size, drift_px,
# min_pixels, clump_px, min_spread, spike_rise, max_pixels, parallax_px) are
# written for 1440p; on a screen of another height the game draws everything
# bigger or smaller (0.75 times at 1080p), and the detector scales them (and
# its own sizes) to match. auto = the watched monitor's height (right in
# borderless windowed and fullscreen alike); or a fixed height like 1080p.
resolution = auto

# --- Detection tuning (the stats box under ARMED shows live numbers) ---

# Swatch custom: 1 = detect with the settings in detector_swatch.ini (next to
# this file, with its own resolution: 1080p, 1440p or auto) instead of the
# ones below. Tuned for a bright, washed-out picture (high brightness or
# gamma, HDR, frame generation). Also the Swatch custom box in the main window.
swatch_custom = 0

# Tuned profile: 1 = detect with detector_tuned.ini, written by the Tuning tab
# for this PC (fixed frame cadence, brightness match, the reference's watch
# area). Used before Swatch custom. Turned on when tuning finishes.
tuned_profile = 0

# Max size of a shard, in half-resolution pixels (odd number). Bigger dark things are ignored.
speck_size = 11
# How much darker than its surroundings a shard must be (0-255).
# Measured on real spawns: shards are 25-45 darker than the wall/snow behind them.
speck_contrast = 24
# The surroundings must be at least this bright (0-255). Measured backgrounds
# behind spawns: 100-130 on the lilac stone, 150+ on snow.
bright_min = 95
# How far (half-res pixels) existing dark specks may move without counting as new.
drift_px = 3
# Trigger when at least this many new shard pixels...
min_pixels = 50
# ...are spread over at least this many separate 8x8 cells...
min_cells = 14
# ...and form at least this many separate specks. A spawn cloud is 30-70 specks;
# moving texture, characters and enemies give 0-15 (big dark shapes like bodies
# and limbs are not counted as specks at all).
min_specks = 16
# ...and at least this many of those specks must be bunched inside one
# clump_px x clump_px square (screen pixels). A spawn is one tight clump of
# shards; menus, text and scattered flicker are spread out. Measured on your
# real run: spawns 13-32 in the densest 160 px square, menus/console/orbit/
# big shard effects 7-10. 0 = off.
min_clump = 16
clump_px = 160
# ...and the specks in that square must spread at least this far (screen
# pixels) both across AND up and down. A spawn is a cloud; HUD text appearing
# (the boss timer, a message) is a flat row of specks and a pole or the edge
# of a character a thin column. 0 = off.
min_spread = 72
# At least this percentage of all the new specks in the frame must be inside
# one square twice the clump_px size (320 px). A spawn is one cloud, so
# nearly all its specks are; turning past a detailed wall makes specks appear
# all over the view, with only a patch of them bunched up. 0 = off.
min_cloud_share = 50
# A speck is "new" if nothing was there this many ms ago (camera movement is
# followed). Also how long a spawn stays "new".
refresh_ms = 150
# How much the new-shard count (and the total of dark specks) must have jumped
# within the last 150 ms to trigger. A spawn ADDS shards quickly; texture that
# only looks new because the view shifted doesn't add any. The jump may come at
# any point while the shards are above the other thresholds.
# Set to 0 to disable (not recommended).
spike_rise = 40
# How many frames in a row must be above threshold before triggering.
# Spawns persist for 5+ frames; single-frame noise spikes get filtered.
# 1 = trigger immediately (no confirmation), 2 = need 1 extra frame (adds ~16ms).
confirm_frames = 2
# How long (ms) the shards must stay above threshold before triggering, on top
# of confirm_frames. Measured in time, so it means the same at any frame rate.
# Short flickers (camera turns, effects) fall back within ~30 ms; spawns stay.
# 0 = off (only confirm_frames counts).
confirm_ms = 34
# Upper cap on shard pixels. If MORE than this many fire, it's a scene change
# or bright flash, not a spawn. Set to 0 to disable.
max_pixels = 4000
# Brightness guard (0-255). If the watch area's average brightness jumps by
# more than this between frames (muzzle flash, ability effect), or changes by
# more than half of it over the last 200 ms (loading-screen fade-in, walking
# into shadow), it can't trigger until the brightness has settled. A spawn
# itself changes it by about 2. Set to 0 to disable.
bright_shift = 30
# Camera-movement guard. The detector follows pans by sliding its memory of
# what's normally there along with the scene. This is how much the background
# may still change after that (x10) before the frame counts as a flick it
# couldn't follow (faster than ~48 px per frame) and can't trigger.
# Measured: spawns and firing 0-20, slow-to-fast pans up to ~25. 0 = off.
max_motion = 80
# Parallax check (half-res pixels). Walking or turning near walls makes near
# and far things slide by different amounts, so edges look like new specks.
# On frames that look like a spawn, each small patch (48 px) may line up with
# the past on its own by up to this much; edges that just slid stop counting,
# scattered shards don't line up with anything and stay. Measured: on your
# 17:54 clip it ignores the parallax and catches the real spawn; on walking/
# turning tests it cut false alarms from 39 to a handful. 0 = off.
parallax_px = 12

# --- Alert (beeps the moment a spawn is detected) ---
# No fixed cooldown: after a spawn beeps, the next spawn can beep as soon as
# the first has died down - no new shards in the area for this many ms. Each
# spawn beeps once. Measured: one spawn can come in two stages (shard cloud,
# then big shards ~0.7 s later); 500 keeps that to one beep. Lower it to catch
# spawns closer together than that.
rearm_ms = 500
beep = 1
beep_hz = 1400
beep_ms = 120
# Save a picture of the watch area for every detection (in the snapshots folder),
# with the detected shards marked red. Useful for checking false alarms.
# (Also in the main window, like save_clips.)
save_snapshots = 1
# Save 2 seconds of what the detector saw before every detection (in the
# clips folder, a few MB each). These can be replayed exactly to tune the
# settings, so send them along with snapshots of false alarms.
save_clips = 1
# 0 = start disarmed (press F5 in game to arm), 1 = armed as soon as it starts.
start_armed = 0

# --- Hotkeys (easier to change in the main window, which applies them at once) ---
# A key name - F1-F24, A-Z, 0-9, NUM0-NUM9, INSERT, HOME, PAGEUP, ... - or none to turn it off.
key_arm = F5
key_box = F6
key_area = F7
key_screenshot = F8
# Testing mode on / off: the detector stays armed after a detection (to
# watch the fps and the detections). It's off every time the detector starts.
key_testing = F9

# --- Key press after a detection (also in the main window) ---
# Each detection disarms the detector (one detection per arm); press the arm key to arm again.
# 1 = hold a key after each detection, 0 = off.
press_enabled = 1
# The key to hold (a key name, as above).
press_key = E
# Seconds from the spawn's first frame (when its shards first appeared on screen) to pressing the key down.
# NA: 14.470, EU: 14.445.
press_delay = 14.470
# Seconds to hold it down.
press_hold = 2.000

# --- Window and overlay (also in the main window) ---
# 1 = show live numbers in a small box under the ARMED / DISARMED label,
# 0 = hide it.
stats_box = 1
# Which rows the stats box shows: any of fps, proc, latency, shards, spawns
# (separated by commas), or none.
stats_rows = fps, latency, shards, spawns
# Colours of the stats box's row names (the FPS number too), as #RRGGBB.
stats_colors = fps #4DA6FF, proc #FFBE46, latency #B48CFF, shards #5ADC78, spawns #FF7A7A
# Where the stats box (or the ARMED / DISARMED label) goes: top_center,
# top_right or custom.
overlay_position = top_center
# For custom: where its top-left corner goes, in pixels from the top-left of
# the watched monitor ("Custom" in the main window sets these with a
# double-click).
overlay_x = 0
overlay_y = 0
# 1 = also show the console window, with the same messages as the Activity
# list in the main window. 0 = no console.
show_console = 0
# 1 = the main window (and the clip viewer) show on stream
# and in recordings (OBS, Discord, Medal) while they're clear of the watch
# area; 0 = always hidden from screen captures.
show_on_stream = 0
# 1 = the red watch-area box (shown with the box key, and on F8 screenshots)
# can be seen in screenshots, OBS and Discord too; 0 = hidden from them. It's
# drawn just outside the area, so the detector never sees it.
show_area_on_stream = 0
# 1 = NVIDIA clipping: no window of the program is hidden from screen
# captures, so NVIDIA Instant Replay with Desktop capture on isn't blocked
# ("... is preventing desktop capture"). The ARMED label / stats box then
# shows in recordings, and moves to a spot clear of the watch area if it's
# over it, so the detector never sees it. 0 = hidden from captures.
nvidia_clipping = 0
# Colours of the main window, as #RRGGBB (#FFFFFF = white, #000000 = black).
ui_text_color = #E6E7EA
ui_background_color = #111214
# The main window's look (2 = since v4.8). Leave it as it is: a file without
# it that still has the old white on black shows the new colours instead.
ui_style = 2
# Size of the main window (at 100% Windows scaling; 0 = the smallest).
# Drag its edges to change it; it's remembered when the window is closed.
window_width = 0
window_height = 0
`

func LoadConfig(path string) (Config, bool, error) {
	c := DefaultConfig()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		if werr := os.WriteFile(path, []byte(defaultINI), 0644); werr != nil {
			return c, false, werr
		}
		c.Version = 2
		c.LoadSwatch(SwatchPath(path))
		c.LoadTuned(TunedPath(path))
		return c, true, nil
	}
	if err != nil {
		return c, false, err
	}
	if up := upgradeResolution(string(data)); up != string(data) {
		if err := updateINI(path, upgradeResolution); err == nil {
			logMsg(logInfo, "detector.ini: the resolution is automatic now (the watched monitor's), so the old 1440p / 1080p setting was changed to resolution = auto.")
		}
		data = []byte(up)
	}
	seen := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	ln := 0
	for sc.Scan() {
		ln++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return c, false, fmt.Errorf("line %d: expected key = value", ln)
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		seen[k] = true
		if err := c.applyLine(k, v); err != nil {
			return c, false, fmt.Errorf("line %d: %v", ln, err)
		}
	}
	if err := sc.Err(); err != nil {
		return c, false, err
	}
	if c.Version >= 2 && !seen["ui_style"] && c.TextColor == oldTextColor && c.BackColor == oldBackColor {
		// Written before the v4.8 look, with the old default colours (white
		// on black): the new default colours instead. A file with ui_style
		// keeps whatever colours it has, white on black too.
		// The file isn't touched: Save writes the colours with ui_style.
		def := DefaultOptions()
		c.TextColor, c.BackColor = def.TextColor, def.BackColor
	}
	if c.Version >= 2 {
		// Settings added after this file was written: append them (with their
		// explanation) so they can be seen and edited. Nothing else is touched.
		// A new hotkey whose default key is already taken in this file is
		// added turned off, so the file still loads.
		set := map[string]string{}
		for _, h := range hotkeyInfo {
			if seen[h.ini] {
				continue
			}
			keys := c.Keys
			if Validate(keys, c.Press) != "" {
				*h.get(&keys) = 0
				if Validate(keys, c.Press) == "" {
					*h.get(&c.Keys) = 0
					set[h.ini] = "none"
				}
			}
		}
		// Tuning added after the file was written keeps the value it had then
		// (the defaults are Hollow's tuning since v4.5), so a setup that
		// worked before detects the same.
		for k, v := range legacyTuning {
			if !seen[k] {
				c.applyLine(k, v)
				set[k] = v
			}
		}
		add := ""
		for _, k := range addedKeys {
			if !seen[k] {
				add += setKeys(iniBlock(k), set)
			}
		}
		if add != "" {
			if af, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0644); err == nil {
				af.WriteString("\n# --- Added by a newer version ---\n" + add)
				af.Close()
				logMsg(logInfo, "Added new settings to detector.ini (your existing values were not changed).")
			}
		}
	}
	if c.Version < 2 {
		// Written by v1: its detection numbers were tuned for bright snow only
		// and miss spawns on darker stone. Rewrite the file with the new tuning,
		// keeping the user's own watch area, monitor and alert choices.
		old := c
		c = DefaultConfig()
		c.Monitor, c.ROIX, c.ROIY, c.ROIW, c.ROIH = old.Monitor, old.ROIX, old.ROIY, old.ROIW, old.ROIH
		c.Beep, c.BeepHz, c.BeepMs, c.SaveSnapshots = old.Beep, old.BeepHz, old.BeepMs, old.SaveSnapshots
		c.Version = 2
		if err := os.WriteFile(path, []byte(renderINI(c)), 0644); err != nil {
			return c, false, err
		}
		logMsg(logInfo, "Updated detector.ini to the new detection settings (your watch area and alert settings were kept).")
	}
	// Sanity-check values (warn, don't fail, so old .ini files still work)
	warns := []string{}
	if c.SpeckContrast < 1 || c.SpeckContrast > 254 {
		warns = append(warns, fmt.Sprintf("speck_contrast=%d is outside 1-254", c.SpeckContrast))
	}
	if c.BrightMin < 1 || c.BrightMin > 254 {
		warns = append(warns, fmt.Sprintf("bright_min=%d is outside 1-254", c.BrightMin))
	}
	if c.MinPixels < 1 {
		warns = append(warns, fmt.Sprintf("min_pixels=%d should be >= 1", c.MinPixels))
	}
	if c.MinCells < 1 {
		warns = append(warns, fmt.Sprintf("min_cells=%d should be >= 1", c.MinCells))
	}
	if c.SteadyCloudShare < 0 || c.SteadyCloudShare > 100 {
		warns = append(warns, fmt.Sprintf("steady_cloud_share=%d is a percentage: it should be between 0 and 100", c.SteadyCloudShare))
	}
	if c.MinThickness < 0 || c.MinThickness > 100 {
		warns = append(warns, fmt.Sprintf("min_thickness=%d should be between 0 and 100", c.MinThickness))
	}
	if c.MaxTurn < 0 {
		warns = append(warns, fmt.Sprintf("max_turn=%d should be 0 (off) or more", c.MaxTurn))
	}
	if c.MinCloudShare < 0 || c.MinCloudShare > 100 {
		warns = append(warns, fmt.Sprintf("min_cloud_share=%d is a percentage: it should be between 0 and 100 (above 100 nothing can be detected)", c.MinCloudShare))
	}
	if c.ROIW <= 0 || c.ROIH <= 0 || c.ROIW > 1 || c.ROIH > 1 {
		warns = append(warns, fmt.Sprintf("roi_w=%.3f / roi_h=%.3f should be between 0 and 1", c.ROIW, c.ROIH))
	}
	for _, w := range warns {
		logMsg(logWarn, "WARNING: "+w)
	}
	if c.oldCooldown {
		logMsg(logDim, "Note: cooldown_ms in detector.ini is no longer used - there's no fixed cooldown now; it re-arms after each spawn (rearm_ms).")
	}
	if msg := Validate(c.Keys, c.Press); msg != "" {
		return c, false, fmt.Errorf("hotkeys / key press: %s", msg)
	}
	c.LoadSwatch(SwatchPath(path))
	c.LoadTuned(TunedPath(path))
	return c, false, nil
}

// applyLine sets the setting k (lower case) to v, as written in detector.ini.
func (c *Config) applyLine(k, v string) error {
	if done, err := c.setKeyOrPress(k, v); done {
		return err
	}
	fl, ferr := strconv.ParseFloat(v, 64)
	if ferr != nil {
		return fmt.Errorf("%q is not a number", v)
	}
	i := int(fl)
	switch k {
	case "monitor":
		c.Monitor = i
	case "roi_x":
		c.ROIX = fl
	case "roi_y":
		c.ROIY = fl
	case "roi_w":
		c.ROIW = fl
	case "roi_h":
		c.ROIH = fl
	case "speck_size":
		c.SpeckSize = i | 1
	case "speck_contrast":
		c.SpeckContrast = i
	case "bright_min":
		c.BrightMin = i
	case "drift_px":
		c.DriftPx = i
	case "min_pixels":
		c.MinPixels = i
	case "min_cells":
		c.MinCells = i
	case "settings_version":
		c.Version = i
	case "min_clump":
		c.MinClump = i
	case "clump_px":
		c.ClumpPx = i
	case "min_spread":
		c.MinSpread = i
	case "min_cloud_share":
		c.MinCloudShare = i
	case "steady_cloud_share":
		c.SteadyCloudShare = i
	case "min_thickness":
		c.MinThickness = i
	case "max_turn":
		c.MaxTurn = i
	case "min_specks":
		c.MinSpecks = i
	case "refresh_ms":
		c.RefreshMs = i
	case "spike_rise":
		c.SpikeRise = i
	case "confirm_frames":
		c.ConfirmFrames = i
	case "confirm_ms":
		c.ConfirmMs = i
	case "max_pixels":
		c.MaxPixels = i
	case "bright_shift":
		c.BrightShift = i
	case "max_motion":
		c.MaxMotion = i
	case "alert_delay_ms":
		// v3's timed beep, removed in v3.1: ignored
	case "parallax_px":
		c.ParallaxPx = i
	case "cooldown_ms":
		c.oldCooldown = true // replaced by rearm_ms
	case "rearm_ms":
		c.RearmMs = i
	case "beep":
		c.Beep = i != 0
	case "beep_hz":
		c.BeepHz = i
	case "beep_ms":
		c.BeepMs = i
	case "save_clips":
		c.SaveClips = i != 0
	case "start_armed":
		c.StartArmed = i != 0
	case "save_snapshots":
		c.SaveSnapshots = i != 0
	case "overlay_x":
		c.OverlayX = max(i, 0)
	case "overlay_y":
		c.OverlayY = max(i, 0)
	case "ui_style":
		// (only its presence matters: see oldColors)
	case "window_width":
		c.WindowW = max(i, 0)
	case "window_height":
		c.WindowH = max(i, 0)
	case "stats_box":
		c.StatsBox = i != 0
	case "show_console":
		c.Console = i != 0
	case "show_on_stream":
		c.OnStream = i != 0
	case "swatch_custom":
		c.Swatch = i != 0
	case "tuned_profile":
		c.Tuned = i != 0
	case "show_area_on_stream":
		c.AreaOnStream = i != 0
	case "nvidia_clipping":
		c.NvidiaClip = i != 0
	case "setup_done":
		// (the setup guide's, from v4.4; the guide is gone and Save drops the line)
	default:
		return fmt.Errorf("unknown setting %q", k)
	}
	return nil
}

// setKeyOrPress handles the settings whose values aren't plain numbers:
// hotkeys and the key press (key names, seconds) and the window colours.
// done = k was one of them.
func (c *Config) setKeyOrPress(k, v string) (done bool, err error) {
	for _, h := range hotkeyInfo {
		if k == h.ini {
			vk, err := ParseKey(v)
			*h.get(&c.Keys) = vk
			return true, err
		}
	}
	switch k {
	case "key_numbers":
		// v3.3's live-numbers hotkey (F9), replaced by the stats box: ignored
	case "ui_text_color":
		c.TextColor, err = ParseColor(v)
	case "ui_background_color":
		c.BackColor, err = ParseColor(v)
	case "stats_rows":
		c.StatsRows, err = ParseStatsRows(v)
	case "overlay_position":
		c.OverlayPos, err = ParsePosition(v)
	case "stats_colors":
		c.RowColors, err = ParseRowColors(v)
	case "press_key":
		c.Press.Key, err = ParseKey(v)
	case "press_delay":
		c.Press.Delay, err = ParseSeconds(v)
	case "press_hold":
		c.Press.Hold, err = ParseSeconds(v)
	case "press_enabled":
		var i int
		i, err = strconv.Atoi(v)
		c.Press.Enabled = i != 0
	case "resolution":
		c.Resolution, err = ParseResolution(v)
	case "tune_curve": // brightness match (Tuning tab, calib.go)
		var tc tuneCurve
		if tc, err = parseTuneCurve(v); err == nil {
			c.TuneCurve = tc.String()
		}
	case "tune_match":
		var i int
		i, err = strconv.Atoi(v)
		c.TuneOn = i != 0
	default:
		return false, nil
	}
	return true, err
}

func b2i(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// windowINI is the detector.ini text for everything the main window sets.
func windowINI(h Hotkeys, p PressSettings, o Options) map[string]string {
	m := map[string]string{
		"press_enabled":       b2i(p.Enabled),
		"press_key":           KeyName(p.Key),
		"press_delay":         FormatSeconds(p.Delay),
		"press_hold":          FormatSeconds(p.Hold),
		"save_snapshots":      b2i(o.SaveSnapshots),
		"save_clips":          b2i(o.SaveClips),
		"stats_box":           b2i(o.StatsBox),
		"stats_rows":          FormatStatsRows(o.StatsRows),
		"overlay_position":    FormatPosition(o.OverlayPos),
		"overlay_x":           fmt.Sprint(o.OverlayX),
		"overlay_y":           fmt.Sprint(o.OverlayY),
		"stats_colors":        FormatRowColors(o.RowColors),
		"show_console":        b2i(o.Console),
		"show_on_stream":      b2i(o.OnStream),
		"swatch_custom":       b2i(o.Swatch),
		"tuned_profile":       b2i(o.Tuned),
		"show_area_on_stream": b2i(o.AreaOnStream),
		"nvidia_clipping":     b2i(o.NvidiaClip),
		"ui_text_color":       FormatColor(o.TextColor),
		"ui_background_color": FormatColor(o.BackColor),
		"ui_style":            "2",
	}
	for _, k := range hotkeyInfo {
		m[k.ini] = KeyName(*k.get(&h))
	}
	return m
}

// SaveSettings writes what the main window sets into detector.ini,
// replacing just those lines (adding any that are missing) and leaving
// everything else exactly as it was - apart from the line of the removed
// F9 hotkey, which goes, and the comment that pointed at it.
func SaveSettings(path string, h Hotkeys, p PressSettings, o Options) error {
	return updateINI(path, func(text string) string { return settingsINI(text, h, p, o) })
}

// iniMu keeps writes to detector.ini one at a time: the main window, the
// detection loop (a new watch area) and closing the window each read the
// file, change their lines and write it back.
var iniMu sync.Mutex

// updateINI changes detector.ini with edit, writing it to a temporary file
// first, so the file is never left half written.
func updateINI(path string, edit func(string) string) error {
	iniMu.Lock()
	defer iniMu.Unlock()
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(edit(string(data))), 0644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// settingsINI is the text of detector.ini with the main window's settings in it.
func settingsINI(text string, h Hotkeys, p PressSettings, o Options) string {
	set := windowINI(h, p, o)
	text = dropKey(dropKey(setKeys(text, set), "key_numbers"), "setup_done")
	text = strings.Replace(text, "# The setup guide shows at startup while this is 0 (Setup in the main window\n# opens it any time).\n", "", 1)
	text = strings.Replace(text, "# --- Detection tuning (press F9 in-game to see live numbers) ---",
		"# --- Detection tuning (the stats box under ARMED shows live numbers) ---", 1)
	text = strings.Replace(text, "# Where the ARMED / DISARMED label and the stats box go: top_center or top_right.",
		"# Where the stats box (or the ARMED / DISARMED label) goes: top_center,\n# top_right or custom.", 1)
	have := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		if k, _, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(strings.TrimSpace(line), "#") {
			have[strings.ToLower(strings.TrimSpace(k))] = true
		}
	}
	add := ""
	for _, k := range windowKeys {
		if !have[k] {
			add += setKeys(iniBlock(k), set)
		}
	}
	if add != "" {
		if !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		text += "\n# --- Added by a newer version ---\n" + add
	}
	return text
}

var keyPressKeys = []string{"key_arm", "key_box", "key_area", "key_screenshot", "key_testing",
	"press_enabled", "press_key", "press_delay", "press_hold"}

// The settings in the main window's "Saving and window" and "In-game overlay" boxes.
var displayKeys = []string{"save_snapshots", "save_clips", "stats_box", "stats_rows", "stats_colors",
	"overlay_position", "overlay_x", "overlay_y", "show_on_stream", "show_console", "ui_text_color", "ui_background_color", "ui_style", "swatch_custom", "show_area_on_stream", "nvidia_clipping", "tuned_profile"}

// Everything the main window writes.
var windowKeys = append(append([]string{}, keyPressKeys...), displayKeys...)

// legacyTuning: detection settings added to detector.ini after
// settings_version 2, with the value an older file (without the line)
// detected with: off, or the built-in default of the time.
var legacyTuning = map[string]string{"min_clump": "12", "min_spread": "0", "min_cloud_share": "0", "confirm_ms": "0"}

// Keys introduced after settings_version 2 files were first written.
var addedKeys = []string{"min_clump", "clump_px", "save_clips", "start_armed", "parallax_px", "rearm_ms", "confirm_ms",
	"key_arm", "key_box", "key_area", "key_screenshot", "press_enabled", "press_key", "press_delay", "press_hold", // v3.2
	"stats_box", "show_console", "ui_text_color", "ui_background_color", // v3.4
	"stats_rows", "overlay_position", // v3.5
	"window_width", "window_height", // v3.7
	"key_testing",                            // v3.9
	"stats_colors", "overlay_x", "overlay_y", // v3.10
	"min_spread",      // v4.0
	"min_cloud_share", // v4.1
	"resolution",      // v4.3
	"show_on_stream",  // v4.5
	"swatch_custom", "show_area_on_stream",
	"nvidia_clipping",
	"tuned_profile"} // v4.6 (ui_style, v4.8, is written by Save only: see LoadConfig)

// dropKey removes the "key = value" lines for key.
func dropKey(text, key string) string {
	lines := strings.Split(text, "\n")
	out := lines[:0]
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if k, _, ok := strings.Cut(trimmed, "="); ok && !strings.HasPrefix(trimmed, "#") && !strings.HasPrefix(trimmed, ";") &&
			strings.ToLower(strings.TrimSpace(k)) == key {
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// upgradeResolution replaces v4.3's resolution setting (1440p or 1080p,
// picked next to Save) and the note in its 1080p-only copy with the
// automatic one: resolution = auto, with its explanation.
func upgradeResolution(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		t := strings.TrimSpace(l)
		old43 := strings.HasPrefix(t, "# The game's resolution: 1440p (2560 x 1440) or 1080p (1920 x 1080).")
		only1080 := strings.HasPrefix(t, "# THIS COPY IS FOR 1080p (1920 x 1080).")
		if !old43 && !only1080 {
			continue
		}
		j := i + 1 // the rest of its comment and, for v4.3, its resolution line
		for j < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[j]), "#") {
			j++
		}
		if old43 {
			k, _, ok := strings.Cut(strings.TrimSpace(lines[min(j, len(lines)-1)]), "=")
			if j == len(lines) || !ok || strings.ToLower(strings.TrimSpace(k)) != "resolution" {
				continue // (changed by hand: left alone)
			}
			j++
		} else if strings.Contains(text, "\nresolution") {
			continue
		}
		block := strings.Split(strings.TrimSuffix(iniBlock("resolution"), "\n"), "\n")
		return strings.Join(append(append(append([]string{}, lines[:i]...), block...), lines[j:]...), "\n")
	}
	return text
}

// iniBlock returns key's line from the default file with the comment lines
// directly above it.
func iniBlock(key string) string {
	lines := strings.Split(defaultINI, "\n")
	for i, l := range lines {
		k, _, ok := strings.Cut(l, "=")
		if !ok || strings.HasPrefix(strings.TrimSpace(l), "#") || strings.TrimSpace(k) != key {
			continue
		}
		j := i
		for j > 0 && strings.HasPrefix(strings.TrimSpace(lines[j-1]), "#") {
			j--
		}
		return strings.Join(lines[j:i+1], "\n") + "\n"
	}
	return ""
}

// renderINI is the default file with the user-specific values filled in.
func renderINI(c Config) string {
	return setKeys(defaultINI, map[string]string{
		"monitor":        fmt.Sprint(c.Monitor),
		"roi_x":          fmt.Sprintf("%.4f", c.ROIX),
		"roi_y":          fmt.Sprintf("%.4f", c.ROIY),
		"roi_w":          fmt.Sprintf("%.4f", c.ROIW),
		"roi_h":          fmt.Sprintf("%.4f", c.ROIH),
		"beep":           b2i(c.Beep),
		"beep_hz":        fmt.Sprint(c.BeepHz),
		"beep_ms":        fmt.Sprint(c.BeepMs),
		"save_snapshots": b2i(c.SaveSnapshots),
	})
}

// setKeys replaces the value of each "key = value" line named in set.
func setKeys(text string, set map[string]string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
			continue
		}
		k, _, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		if v, found := set[k]; found {
			lines[i] = k + " = " + v
		}
	}
	return strings.Join(lines, "\n")
}

// SaveROI writes the new ROI values back into detector.ini, replacing just the
// roi_x/y/w/h lines and leaving everything else (comments, other settings) intact.
func SaveROI(path string, x, y, w, h float64) error {
	return updateINI(path, func(text string) string {
		return setKeys(text, map[string]string{
			"roi_x": fmt.Sprintf("%.4f", x),
			"roi_y": fmt.Sprintf("%.4f", y),
			"roi_w": fmt.Sprintf("%.4f", w),
			"roi_h": fmt.Sprintf("%.4f", h),
		})
	})
}

// SaveWindowSize writes the main window's size (at 100% scaling) into
// detector.ini, adding the lines if they're missing; nothing else changes.
func SaveWindowSize(path string, w, h int) error {
	return updateINI(path, func(text string) string { return windowSizeINI(text, w, h) })
}

func windowSizeINI(text string, w, h int) string {
	return setOrAddINI(text, []string{"window_width", "window_height"},
		map[string]string{"window_width": fmt.Sprint(w), "window_height": fmt.Sprint(h)})
}

// SaveMonitor writes the monitor to watch (-1 = the main one) into detector.ini.
func SaveMonitor(path string, n int) error {
	return updateINI(path, func(text string) string {
		return setOrAddINI(text, []string{"monitor"}, map[string]string{"monitor": fmt.Sprint(n)})
	})
}

// SaveResolution writes the resolution setting (0 = auto) into detector.ini.
func SaveResolution(path string, h int) error {
	return updateINI(path, func(text string) string {
		return setOrAddINI(text, []string{"resolution"}, map[string]string{"resolution": FormatResolution(h)})
	})
}

// setOrAddINI sets keys to their values in set, adding any the file doesn't
// have yet (with their explanations) at the end; nothing else changes.
func setOrAddINI(text string, keys []string, set map[string]string) string {
	text = setKeys(text, set)
	have := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		if k, _, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(strings.TrimSpace(line), "#") {
			have[strings.ToLower(strings.TrimSpace(k))] = true
		}
	}
	add := ""
	for _, k := range keys {
		if !have[k] {
			add += setKeys(iniBlock(k), set)
		}
	}
	if add != "" {
		if !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		text += "\n# --- Added by a newer version ---\n" + add
	}
	return text
}

// ROIPixels converts the fractional watch area to pixels for a screen size.
// Width/height are made even and everything is clamped to the screen.
func (c Config) ROIPixels(sw, sh int) (x, y, w, h int) {
	x = int(c.ROIX * float64(sw))
	y = int(c.ROIY * float64(sh))
	w = int(c.ROIW * float64(sw))
	h = int(c.ROIH * float64(sh))
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	if x+w > sw {
		w = sw - x
	}
	if y+h > sh {
		h = sh - y
	}
	w &^= 1
	h &^= 1
	if w < 16 {
		w = 16
	}
	if h < 16 {
		h = 16
	}
	return
}

// TriggerSummary is one line for the activity list: what has to be seen for
// a detection, with the settings in use (so it shows which checks are on).
// GameHeight is the height the size settings are scaled to: the
// resolution setting, or with auto the watched monitor's (1440 until known).
func (c Config) GameHeight() int {
	switch {
	case c.Resolution > 0:
		return c.Resolution
	case c.screenH > 0:
		return c.screenH
	}
	return baseHeight
}

// SetScreen tells the config the watched monitor's size (for resolution = auto).
func (c *Config) SetScreen(h int) { c.screenH = h }

// DetSettings is the detection settings for the resolution in use: the
// ones in detector.ini (written for 1440p), scaled to match.
// With Swatch custom on, it's detector_swatch.ini's settings, scaled for its
// own resolution setting.
func (c Config) DetSettings() Settings {
	if c.TunedOn() {
		return c.TunedSet.Scaled(ResScale(c.GameHeight())).withTune()
	}
	if c.SwatchOn() {
		return c.SwatchSet.Scaled(ResScale(c.heightFor(c.SwatchRes))).withTune()
	}
	return c.Settings.Scaled(ResScale(c.GameHeight())).withTune()
}

// withTune sets Tune from the brightness match kept in the ini: nil unless
// it's switched on and the curve differs from the reference.
func (s Settings) withTune() Settings {
	s.Tune = nil
	if s.TuneOn {
		if c, err := parseTuneCurve(s.TuneCurve); err == nil {
			s.Tune = c.LUT()
		}
	}
	return s
}

// SwatchOn: Swatch custom is ticked and detector_swatch.ini could be read.
func (c Config) SwatchOn() bool { return c.Swatch && c.SwatchErr == "" }

// heightFor is GameHeight for a resolution setting res (0 = auto).
func (c Config) heightFor(res int) int {
	switch {
	case res > 0:
		return res
	case c.screenH > 0:
		return c.screenH
	}
	return baseHeight
}

// ResolutionSummary is one line for the activity list: the resolution the
// sizes are scaled to and, if it isn't 1440p, the sizes the detector uses.
func ResolutionSummary(c Config) string {
	h := c.GameHeight()
	from := "the screen's height"
	if c.Resolution > 0 {
		from = "resolution = " + FormatResolution(c.Resolution) + " in detector.ini"
	}
	if h == baseHeight {
		return fmt.Sprintf("Sizes for %dp (%s): the ones in detector.ini, as they are.", h, from)
	}
	s := c.DetSettings()
	return fmt.Sprintf("Sizes for %dp (%s): the ones in detector.ini (for 1440p) scaled x%.4g - speck_size %d, drift_px %d, min_pixels %d, clump_px %d, min_spread %d, spike_rise %d, max_pixels %d, parallax_px %d.",
		h, from, ResScale(h), s.SpeckSize, s.DriftPx, s.MinPixels, s.ClumpPx, s.MinSpread, s.SpikeRise, s.MaxPixels, s.ParallaxPx)
}

// ResolutionWarning is "" if the sizes fit a screen w x h, else a warning
// (a fixed resolution that isn't the screen's) or a note (a height it hasn't
// been tested at).
func ResolutionWarning(c Config, w, h int) string {
	switch {
	case c.Resolution > 0 && c.Resolution != h:
		return fmt.Sprintf("WARNING: resolution = %s in detector.ini, but the screen is %dx%d. Unless the game really runs at %s there, set resolution = auto, or the shards will look the wrong size to the detector.",
			FormatResolution(c.Resolution), w, h, FormatResolution(c.Resolution))
	case c.GameHeight() != 1440 && c.GameHeight() != 1080:
		return fmt.Sprintf("Note: tested at 1440p and 1080p; at %dp the sizes are scaled the same way, but that hasn't been checked on a real spawn yet.", c.GameHeight())
	}
	return ""
}

func TriggerSummary(s Settings) string {
	clump := ""
	if s.MinClump > 0 {
		clump = fmt.Sprintf(", >= %d in one %d px clump", s.MinClump, s.ClumpPx)
		if s.MinSpread > 0 {
			clump += fmt.Sprintf(" spread over >= %d px", s.MinSpread)
		}
	}
	if s.MinCloudShare > 0 {
		clump += fmt.Sprintf(", >= %d%% of them in one %d px square", s.MinCloudShare, 2*max(s.ClumpPx, 32))
	}
	return fmt.Sprintf("Trigger: >= %d separate shards%s (>= %d px over >= %d cells), contrast >= %d on background >= %d, spike >= %d, confirm %d frames / %d ms, parallax check %d.",
		s.MinSpecks, clump, s.MinPixels, s.MinCells, s.SpeckContrast, s.BrightMin, s.SpikeRise, s.ConfirmFrames, s.ConfirmMs, s.ParallaxPx)
}
