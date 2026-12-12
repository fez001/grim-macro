package main

// Swatch custom: a second set of detection settings, in detector_swatch.ini
// next to detector.ini, for a setup whose picture is much brighter and more
// washed out than the one detector.ini was tuned on (high in-game
// brightness or gamma, HDR, frame generation at 240-540 Hz). There the
// shards are only about half as dark against the wall, so with the normal
// settings fewer of them count and the spawn passes the thresholds with
// little to spare. Ticking Swatch custom in the main window (swatch_custom
// in detector.ini) detects with these instead; unticking goes back.
//
// The file holds only detection tuning, plus its own resolution setting
// (1080p, 1440p or auto), which scales all of its sizes the same way
// detector.ini's resolution does. Anything it leaves out is taken from
// detector.ini. It's written with the tuned values if it isn't there.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Built-in values of the Swatch-only checks (see detector.go).
const (
	swatchSteadyCloudShare = 45
	swatchMinThickness     = 20
	swatchMaxTurn          = 28
)

// SwatchPath is detector_swatch.ini next to the detector.ini at iniPath.
func SwatchPath(iniPath string) string {
	return filepath.Join(filepath.Dir(iniPath), "detector_swatch.ini")
}

// swatchKeys: what detector_swatch.ini may set.
var swatchKeys = map[string]bool{"resolution": true, "speck_size": true, "speck_contrast": true, "bright_min": true,
	"drift_px": true, "min_pixels": true, "min_cells": true, "min_specks": true, "min_clump": true, "clump_px": true,
	"min_spread": true, "min_cloud_share": true, "refresh_ms": true, "spike_rise": true, "confirm_frames": true,
	"confirm_ms": true, "max_pixels": true, "bright_shift": true, "max_motion": true, "parallax_px": true,
	"steady_cloud_share": true, "min_thickness": true, "max_turn": true, "tune_curve": true, "tune_match": true}

// LoadSwatch reads detector_swatch.ini at path (writing it first if it isn't
// there) into c.SwatchSet and c.SwatchRes, starting from detector.ini's
// settings. If it can't be used, c.SwatchErr says why (and the normal
// settings are used even with Swatch custom ticked).
func (c *Config) LoadSwatch(path string) {
	c.SwatchSet, c.SwatchRes, c.SwatchErr = c.Settings, c.Resolution, ""
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		data = []byte(swatchINI)
		err = os.WriteFile(path, data, 0644)
		if err != nil {
			err = nil // (still usable: the tuned values are known)
		}
	}
	if err != nil {
		c.SwatchErr = err.Error()
		return
	}
	tmp := *c
	tmp.Resolution = c.Resolution
	// Swatch-only checks: on by default, also for a detector_swatch.ini
	// written before they existed (detector.ini never has them: 0 = off)
	tmp.Settings.SteadyCloudShare, tmp.Settings.MinThickness = swatchSteadyCloudShare, swatchMinThickness
	tmp.Settings.MaxTurn = swatchMaxTurn
	tmp.Settings.TuneCurve, tmp.Settings.TuneOn = "", false // (its own brightness match, if any)
	for n, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch {
		case !ok:
			c.SwatchErr = fmt.Sprintf("line %d: expected key = value", n+1)
		case !swatchKeys[k]:
			c.SwatchErr = fmt.Sprintf("line %d: %q doesn't belong in detector_swatch.ini (only detection tuning and resolution)", n+1, k)
		default:
			if err := tmp.applyLine(k, v); err != nil {
				c.SwatchErr = fmt.Sprintf("line %d: %v", n+1, err)
			}
		}
		if c.SwatchErr != "" {
			return
		}
	}
	tmp.Settings.SwatchStart = true
	c.SwatchSet, c.SwatchRes = tmp.Settings, tmp.Resolution
}

// SwatchSummary is one line for the activity list about which settings are
// in use.
func SwatchSummary(c Config) string {
	switch {
	case c.Swatch && c.SwatchErr != "":
		return "WARNING: Swatch custom is on, but detector_swatch.ini can't be used (" + c.SwatchErr + "): detecting with detector.ini's settings."
	case c.Swatch:
		return fmt.Sprintf("Swatch custom: detecting with detector_swatch.ini (resolution %s).", FormatResolution(c.SwatchRes))
	}
	return "Detecting with detector.ini's settings (Swatch custom off)."
}

// SaveSwatchResolution writes detector_swatch.ini's resolution setting
// (0 = auto), adding the line at the top if the file doesn't have one.
func SaveSwatchResolution(path string, h int) error {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		if err := os.WriteFile(path, []byte(swatchINI), 0644); err != nil {
			return err
		}
	}
	return updateINI(path, func(text string) string {
		v := FormatResolution(h)
		if out := setKeys(text, map[string]string{"resolution": v}); out != text || strings.Contains(text, "\nresolution = "+v) || strings.HasPrefix(text, "resolution = "+v) {
			return out
		}
		return "resolution = " + v + "\n" + text
	})
}

// SaveTune writes a brightness match (Tuning tab) into the ini at path:
// detector.ini, or detector_swatch.ini (swatch: written first if it isn't
// there). An empty curve removes the measurement.
func SaveTune(path string, swatch bool, on bool, curve string) error {
	if swatch {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			if err := os.WriteFile(path, []byte(swatchINI), 0644); err != nil {
				return err
			}
		}
	}
	if curve == "" {
		curve = "off"
	}
	return updateINI(path, func(text string) string { return tuneINI(text, on, curve) })
}

// tuneINI sets tune_match and tune_curve in an ini's text, adding them at
// the end (with a note on what they are) if it doesn't have them.
func tuneINI(text string, on bool, curve string) string {
	set := map[string]string{"tune_match": b2i(on), "tune_curve": curve}
	text = setKeys(text, set)
	have := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		if k, _, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(strings.TrimSpace(line), "#") {
			have[strings.ToLower(strings.TrimSpace(k))] = true
		}
	}
	if have["tune_match"] && have["tune_curve"] {
		return text
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	text += "\n# Brightness match (Tuning tab): tune_curve is this setup's measured\n" +
		"# brightness against the reference (your grey:reference grey), and with\n" +
		"# tune_match = 1 every frame is matched to it before detection.\n"
	for _, k := range []string{"tune_match", "tune_curve"} {
		if !have[k] {
			text += k + " = " + set[k] + "\n"
		}
	}
	return text
}
