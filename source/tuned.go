package main

// The Tuned profile: detection settings the Tuning tab worked out for this
// PC and setup (tuner.go), in detector_tuned.ini next to detector.ini. It
// starts from Swatch custom's logic and settings, and adds the rails (a
// fixed frame cadence, rails.go), the brightness match and a live-only start
// offset (tunestate.go). The file only exists once tuning has finished;
// tuned_profile = 1 in detector.ini uses it. While it's on, the watch area is
// locked to the reference's (lockedROI) and the detection settings can't be
// edited in the main window. detector.ini and detector_swatch.ini are never
// changed by it.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// TunedPath is detector_tuned.ini next to the detector.ini at iniPath.
func TunedPath(iniPath string) string {
	return filepath.Join(filepath.Dir(iniPath), "detector_tuned.ini")
}

// tunedExtraKeys: what detector_tuned.ini has on top of detector_swatch.ini's keys.
var tunedExtraKeys = map[string]bool{"cadence_fps": true, "start_offset_ms": true}

// LoadTuned reads detector_tuned.ini at path into c.TunedSet, starting from
// detector.ini's settings plus the Swatch-only checks' built-in values (the
// file always has every value). A missing file means not tuned yet: the
// profile stays off and nothing is written.
func (c *Config) LoadTuned(path string) {
	c.TunedSet, c.TunedErr, c.TunedFound = Settings{}, "", false
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		c.TunedErr = err.Error()
		return
	}
	tmp := *c
	tmp.Settings.SteadyCloudShare, tmp.Settings.MinThickness = swatchSteadyCloudShare, swatchMinThickness
	tmp.Settings.MaxTurn = swatchMaxTurn
	tmp.Settings.TuneCurve, tmp.Settings.TuneOn = "", false
	for n, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch {
		case !ok:
			c.TunedErr = fmt.Sprintf("line %d: expected key = value", n+1)
		case k == "resolution":
			// (the tuned profile always follows the watched monitor)
		case tunedExtraKeys[k]:
			var i int
			if _, err := fmt.Sscan(v, &i); err != nil {
				c.TunedErr = fmt.Sprintf("line %d: %q is not a number", n+1, v)
			} else if k == "cadence_fps" {
				tmp.Settings.CadenceFps = i
			} else {
				tmp.Settings.StartOffsetMs = i
			}
		case !swatchKeys[k]:
			c.TunedErr = fmt.Sprintf("line %d: %q doesn't belong in detector_tuned.ini (only detection settings)", n+1, k)
		default:
			if err := tmp.applyLine(k, v); err != nil {
				c.TunedErr = fmt.Sprintf("line %d: %v", n+1, err)
			}
		}
		if c.TunedErr != "" {
			return
		}
	}
	tmp.Settings.SwatchStart = true
	c.TunedSet, c.TunedFound = tmp.Settings, true
}

// TunedOn: the Tuned profile is ticked and detector_tuned.ini could be read.
func (c Config) TunedOn() bool { return c.Tuned && c.TunedFound && c.TunedErr == "" }

// tunedINIHead is the comment at the top of detector_tuned.ini.
const tunedINIHead = `# Tuned profile: written by the Tuning tab for this PC and setup. Used
# instead of the other detection settings while tuned_profile = 1 in
# detector.ini. Don't edit by hand: run Quick re-check or Start tuning on the
# Tuning tab instead (Reset to tuned writes it back as it was tuned).
`

// SaveTunedSettings writes s as detector_tuned.ini at path (the whole file).
func SaveTunedSettings(path string, s Settings) error {
	var b strings.Builder
	b.WriteString(tunedINIHead)
	for _, kv := range settingsKV(s) {
		fmt.Fprintf(&b, "%s = %s\n", kv[0], kv[1])
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// settingsKV is s's detection settings as ini lines, in file order.
func settingsKV(s Settings) [][2]string {
	n := func(v int) string { return fmt.Sprint(v) }
	curve := s.TuneCurve
	if curve == "" {
		curve = "off"
	}
	return [][2]string{
		{"speck_size", n(s.SpeckSize)}, {"speck_contrast", n(s.SpeckContrast)}, {"bright_min", n(s.BrightMin)},
		{"drift_px", n(s.DriftPx)}, {"min_pixels", n(s.MinPixels)}, {"min_cells", n(s.MinCells)},
		{"min_specks", n(s.MinSpecks)}, {"min_clump", n(s.MinClump)}, {"clump_px", n(s.ClumpPx)},
		{"min_spread", n(s.MinSpread)}, {"min_cloud_share", n(s.MinCloudShare)},
		{"steady_cloud_share", n(s.SteadyCloudShare)}, {"min_thickness", n(s.MinThickness)},
		{"max_turn", n(s.MaxTurn)}, {"refresh_ms", n(s.RefreshMs)}, {"spike_rise", n(s.SpikeRise)},
		{"confirm_frames", n(s.ConfirmFrames)}, {"confirm_ms", n(s.ConfirmMs)}, {"max_pixels", n(s.MaxPixels)},
		{"bright_shift", n(s.BrightShift)}, {"max_motion", n(s.MaxMotion)}, {"parallax_px", n(s.ParallaxPx)},
		{"cadence_fps", n(s.CadenceFps)}, {"start_offset_ms", n(s.StartOffsetMs)},
		{"tune_match", b2i(s.TuneOn)}, {"tune_curve", curve},
	}
}

// lockedROI is the watch area of the Tuned profile on a w x h screen, as
// fractions: the reference's (detector.ini's built-in) fractions of the
// centred 16:9 part of the screen, so on 16:9 it's exactly the reference's
// area, and on a wider (21:9) or taller (16:10) screen the game's 16:9
// middle is watched the same way.
func lockedROI(w, h int) (x, y, rw, rh float64) {
	d := DefaultConfig()
	if w <= 0 || h <= 0 {
		return d.ROIX, d.ROIY, d.ROIW, d.ROIH
	}
	bw, bh := float64(w), float64(h)
	if bw*9 > bh*16 {
		bw = bh * 16 / 9
	} else {
		bh = bw * 9 / 16
	}
	ox, oy := (float64(w)-bw)/2, (float64(h)-bh)/2
	return (ox + d.ROIX*bw) / float64(w), (oy + d.ROIY*bh) / float64(h), d.ROIW * bw / float64(w), d.ROIH * bh / float64(h)
}
