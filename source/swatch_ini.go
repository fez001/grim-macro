package main

// swatchINI is detector_swatch.ini as first written (swatch.go).
const swatchINI = `# Swatch custom detection settings. Used instead of detector.ini's detection
# tuning while Swatch custom is ticked in the main window (swatch_custom = 1
# in detector.ini). Anything left out here comes from detector.ini. Edit,
# save, then untick and tick Swatch custom (or restart) to apply.
#
# Tuned on a washed-out 1440p capture (high brightness/gamma, 480 Hz frame
# generation), replayed at 60-540 fps: its shards are only about half as dark
# as on a normal picture, and with detector.ini's confirm_ms 34 the spawn was
# missed at 300 fps and up (one frame dipping under the thresholds restarted
# the confirm). With 25 it was caught at every rate, still before the frame it
# was recorded for at native speed, with no new false alarms on that capture.
# min_cloud_share 55 (detector.ini: 50) stops a false trigger on carved
# pillars while turning; real spawns there have 85% or more in one cloud.
#
# Three checks only Swatch custom has (at 1440p; 0 turns one off):
# steady_cloud_share: min_cloud_share for shards that appear on a view the
#   detector has been watching steadily for 50 ms. min_cloud_share then
#   only applies to what pops into view as a flick ends (a carved arch
#   fading in after a turn). A close spawn at the edge of the box, with
#   pillar edges adding stray specks, had only 45-55% in one cloud.
# min_thickness: the clump's specks must not lie along a line (x100: 0 =
#   a line, 100 = round), on the frame that would trigger and on most of
#   the frames before it. An arch rim sliding past while turning leaves a
#   thin chain of specks (2-13); real spawns measured 28 or more (25 or
#   more over the frames before).
# max_turn: how fast the view may be turning while the shards build up
#   (x10, the same at any frame rate). Turning past carved pillars and
#   arches or strafing past a near pillar, their edges read as shards.
#   Every real spawn measured 25 or less, false triggers 32 or more.

# The game's resolution: 1080p, 1440p or auto (the watched monitor's height).
# The sizes below are written for 1440p; at another resolution all of them
# are scaled to match (0.75 times at 1080p).
resolution = auto

# --- Detection tuning (see detector.ini for what each one does) ---
speck_size = 11
speck_contrast = 24
bright_min = 95
drift_px = 3
min_pixels = 50
min_cells = 14
min_specks = 16
min_clump = 16
clump_px = 160
min_spread = 72
min_cloud_share = 55
steady_cloud_share = 45
min_thickness = 20
max_turn = 28
refresh_ms = 150
spike_rise = 40
confirm_frames = 2
confirm_ms = 25
max_pixels = 4000
bright_shift = 30
max_motion = 80
parallax_px = 12
`
