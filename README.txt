SPAWN DETECTOR v4.8
===================

Watches one area of your screen in Destiny 2 for the add-spawn effect (a
burst of dark shards). The moment it sees one it beeps and, after a set
delay counted from the spawn's first frame, holds a key for you (E by
default). Everything is set and shown in one main window; in game, a small
stats box at the top of the screen shows whether it's armed, with live
numbers, and counts down to the key press after a detection.

NEW IN v4.8
  - A new look for the main window: soft rounded cards instead of boxed
    frames, a graphite colour scheme, smooth (anti-aliased) corners,
    buttons that light up under the mouse, and even spacing throughout.
    The live readout under Activity is bigger: a dot that's lit while
    armed, then detections, frame rate and processing time.
  - Every setting is where it was and works the same. Open folder,
    Replay clip and Show box moved up next to the Activity title.
  - If you never changed the window colours (white on black), it shows
    the new colours; Save writes them to detector.ini. Colours you picked
    yourself are kept.
  - Detection is exactly the same as v4.7, and a tuned profile doesn't
    ask for a Quick re-check because of this update.
  - The clip pack for the Tuning tab now comes with the program, in two
    zips (part1 and part2, too big for one). Extract both into the same
    folder. If part 2 ended up in a folder of its own anyway, Start
    tuning finds its clips nearby and moves them into the "pack" folder
    next to SpawnDetector.exe. The separate v4.6 pack zips aren't needed.

NEW IN v4.7
  - Tuning matches your game's frame rate: the clip pack is now replayed
    the way your game draws it (the frames per second measured in your
    F10 sample), not at the pack's own ~166 fps. The Tuning tab says which rate it used. A
    result on the pack is now a result at your fps. Run Quick re-check
    on the Tuning tab after updating.
  - Spawn start at low frame rates (Swatch custom and Tuned, 1440p):
    strafing past carved walls no longer drags the start back to the
    first frame anything appeared anywhere on screen (it was up to 3
    frames early at 60-144 fps), and right after a flash the start is
    no longer a frame or two early when the first steady frame after it
    is a softer one. Checked on 3,162 replays of every clip at 60-144
    fps: 24 starts fixed, none worse.
  - Default (detector.ini) and 1080p detection unchanged (every past
    clip gives exactly the same result). On Swatch custom, every past
    clip detects as before; starts moved on 3 clips only, each closer
    to the true first frame (strafing clip: -87 ms now -41 ms, exact).

NEW IN v4.6.1
  - Faster engine: each frame is checked in about 40% less time on a 4-core CPU (the
    heavy pixel work is shared across CPU cores). Every frame's result,
    and every spawn's start frame, are exactly the same as v4.6 (checked
    frame by frame on all 36 clips, both profiles, and 1080p).
  - Rails: when your PC checks a frame well within the game's own frame
    time (D2 usually draws about 100-170 fps), the Tuned profile now
    checks every frame the game draws, like the pack at full rate. If
    it can't keep up, it falls back to 240, 144 or 120 a second as
    before. With frame generation above 240 fps it stays at 240 (the
    cap). Run Quick re-check on the Tuning tab after updating.

NEW IN v4.6
  - Tuning tab: Tune this PC. One button tunes the detection for your PC
    on Hollow's clip pack (clips where the right answer is known), so it
    detects the way his setup does, with nothing else to set. Press
    Start tuning, go in game where you stand for spawns, press F10 (F11 /
    F12 if you use F10): two bars fill on the overlay in about 10 s
    (frame rate, and your view matched to the reference for brightness).
    Then the pack is replayed on your PC as your setup sees it, for up to
    about 45 minutes, with a progress bar (detection keeps working). The
    result is a Tuned profile (detector_tuned.ini). See THE TUNING TAB.
  - Rails: the Tuned profile checks frames on a fixed schedule (every
    frame the game draws, or 240, 144 or 120 a second, the best your PC
    holds in game), the same frames
    a replay of the pack checks, so a result on the pack is a result live.
    Its watch area is locked to the reference's.
  - Health stamp: every clip saved on the Tuned profile gets a second
    look (in the activity log, and in the clip viewer's summary): real
    spawn or not sure, and anything you caused (armed late, turning, spawn
    at the edge of the box, small or far spawn), each with its fix.
  - The Tuned profile learns: a small start correction from your clean
    detections (at most 2 frames), Verified in game after 3 clean ones,
    and a warning when your brightness or frame rate drifts from the
    tuning. Every fix it asks of you gets at most 2 tries; then it
    carries on and says what's left.
  - Default (detector.ini), Swatch custom and 1080p detection unchanged
    (every past clip gives exactly the same result).

NEW IN v4.5
  - Tuning tab (the buttons on the left of the main window: Main, Tuning).
    It measures your setup against the reference (Hollow's 1440p setup,
    where every setting was tuned) from the clips saved at detections:
    brightness (dark, mid and bright greys), frames captured per second
    and the watch area size, and says what differs. The detector reads
    the picture before it reaches the monitor, so the monitor's own
    settings never matter; the in-game Brightness slider, HDR and GPU
    colour settings do. Brightness match (off unless you turn it on, per
    settings file): every frame's brightness is matched to the reference
    before detection. Nothing changes for anyone who doesn't turn it on,
    and a measurement within 4 greys of the reference is never applied.
    See THE TUNING TAB.
  - Swatch custom (1440p): fewer stray specks on walls and edges while
    turning (about a quarter fewer). Each small patch of the view is lined
    up with the past on its own on every frame with new specks (before:
    only on frames that already looked like a spawn), so pillar edges and
    arch outlines sliding at their own speed aren't counted. Every
    detection in the recordings is unchanged; two starts land closer to the
    first frame. detector.ini and 1080p unchanged.
  - Swatch custom (1440p): right after arming, frames are compared with the
    first 3 frames since arming instead of the first one alone. Carved
    texture flickers a little between frames, and against one frame it read
    as new specks: a carved beam set off a false trigger 67 ms after arming
    (Swatch's clip spawn_0004_222427, no spawn). detector.ini and 1080p
    unchanged.
  - Swatch custom checked against captures at 60-144 fps (real frames, not
    blended; 1440p; detector.ini and 1080p unchanged):
      * One cloud needs 3% more than min_cloud_share (55 -> 58) for shards
        that don't appear on a steadily watched view: stops a false trigger
        on the carved arch as a pan stops (100 fps) and one on the carved
        pillars (75 fps); both had 56% in one cloud, real spawns 85%+.
        Nothing to change in detector_swatch.ini (it stays 55 there, so
        1080p is untouched).
      * max_motion now counts per 7 ms of frame: at 60-100 fps an ordinary
        turn went over it and the detector threw its history away as after
        a flick, so a spawn right then was found 90-120 ms late or missed.
      * The start search stops after two frames in a row without the
        spawn's specks: after a quick turn it walked into the turn's specks
        (up to 9 frames early at 90-100 fps).
  - Swatch custom: spawn start at high frame rates (1440p; detector.ini
    and 1080p unchanged; native-speed results unchanged):
      * A flick is now also recognised by how fast the view moves per ms,
        not only per frame. At 480-540 fps a flick moves so little between
        two frames that it wasn't seen as one, and its leftovers were
        taken for shards: a start came out 60-70 ms early. Now 11-13 ms.
      * The start search stops at a frame with (next to) no specks near
        the spawn, instead of bridging it: at 240 fps, armed during a turn,
        it walked on into specks from the turn (53 ms early, now 3).
  - Swatch custom: fewer false triggers while turning (1440p; detector.ini
    and 1080p unchanged; what is detected on a real spawn is unchanged):
      * New detector_swatch.ini setting max_turn 28 (0 = off; an older
        detector_swatch.ini gets it at 28): no trigger while the view
        turns faster than any real spawn was seen with. It's measured the
        same way at any frame rate. Stops: strafing past a near pillar
        right after arming (native speed), and turns past carved pillars
        and arches (a false trigger at 60, 120, 144 and 360 fps, another
        at 240-540 fps). Real spawns: 25 at most, those false ones 32+.
      * min_thickness now also looks at the whole streak, not just the
        frame that would trigger: turning slowly past a carved ceiling,
        armed during the turn, the specks lay along the carving's rims on
        most frames and one rounder frame got through (657 ms early).
  - Swatch custom tuned (1440p; detector.ini and 1080p unchanged):
      * Start search only counts the spawn's own shards. A dark ornament
        at the edge of the watch area that crept a pixel or two looked
        like shards fading in: a real clip's start came out 39 ms early.
      * Spawn right after a flick: after a camera flick nothing can be
        compared for refresh_ms (150 ms), so a spawn starting then was
        timed from when the detector could see again (89 ms late on a real
        clip). Now the start search looks back to the first steady frame
        after the flick. What is detected and when is unchanged.
      * min_cloud_share 55 (was 50) in detector_swatch.ini: stops a false
        trigger on the carved pillars while turning. An existing
        detector_swatch.ini keeps its own value: change that line to 55.
      * Two new detector_swatch.ini settings, only for Swatch custom at
        1440p (0 = off; detector.ini and 1080p never use them; an older
        detector_swatch.ini gets them at their tuned values):
        - min_thickness 20: a thin line of specks along an arch rim
          sliding past while turning isn't a spawn (stopped a false
          trigger that still fired 337 ms after the one 55 stopped).
        - steady_cloud_share 45: on a view the detector has watched
          steadily for 50 ms, 45% in one cloud is enough; 55 is kept for
          what pops into view as a flick ends. A close spawn at the edge
          of the box was caught 59 ms late; now 8 ms before.
      * Faint first frames: the noise is measured near the spawn's own
        shards, not across busy carving (a start came out a frame late);
        while the camera is turning that look-back is skipped (scenery
        edges sliding past read as shards fading in).
  - Show on stream: the main window (and the clip viewer) can be seen on your stream and in recordings. See STREAMING.
  - Spawn start at 1440p: the key press is timed from the spawn's first
    frame, and that frame is now found even when its shards are faint
    (bright or washed-out pictures: high brightness or gamma, HDR,
    upscaling, frame generation). Before, it could be found up to 4
    frames (25 ms) late there, so the key press came late by the same.
    What is detected and when is unchanged; other resolutions unchanged.
  - The clip viewer opens bigger and fills the space for wide clips.
  - Swatch custom (main window, Detection settings): detects with
    detector_swatch.ini instead of detector.ini's tuning, at once. Made for
    a bright, washed-out picture at high refresh rates (confirm_ms 25). The
    file has its own resolution (1080p, 1440p or auto) that scales all of
    its sizes. Edit it, then untick and tick the box to reload it.
  - Arm key during a key press: pressing the arm key while the overlay
    counts down to the key press (E IN 14.4), or while the key is held,
    calls the press off (lets go of the key at once) and arms again. For
    when a false detection happens.
  - Show area on stream (Saving and window): the red watch-area box can be
    seen in screenshots, OBS and Discord. It's drawn just outside the area,
    so the detector never sees it.
  - NVIDIA clipping (Saving and window): NVIDIA Instant Replay with
    Desktop capture on refuses to run while any window is hidden from screen
    captures ("Spawn Detector ... is preventing desktop capture"). Ticked,
    no window of the program is hidden: the main window works as with Show
    on stream, and the ARMED label / stats box shows in recordings and moves
    to the first corner clear of the watch area if it's over it (so the
    detector never sees it). The red watch-area box never shows in clips:
    while it's on screen (setting the area, or the box key) it's hidden
    from captures, so NVIDIA may pause Desktop capture just for then. Detection and timings are unchanged. Or leave
    it off and turn off Desktop capture in the NVIDIA overlay (Alt+Z, gear,
    Video capture): Instant Replay then records the game itself.
  - Same spawn, same start (1440p): when a spawn's numbers dipped below
    the thresholds for one frame after they'd started, the trigger came a
    few frames later and the start search could no longer reach the real
    first frame (one replay of a video out of three: 66 ms late). A dip of
    one frame (at 50 fps and up) no longer cuts the start search short.
    Detection itself is unchanged.
  - Back wall (1440p, detector.ini and Swatch custom): the disc on the far
    wall slides shut just before a spawn, and its moving seams looked like
    faint shards to the start search. With a spawn right over it, the start
    came out 27 ms late, and swung by up to 65 ms with the frame rate. The
    start search now leaves out spots that were already changing before
    the spawn began: that clip's start lands within a frame of its real
    first frame at 60-540 fps. Detection, trigger and press timing are
    unchanged; 1080p is unchanged.
  - Busy walls (1440p, detector.ini and Swatch custom): after the jump in
    new shards, the dark specks have to stay up ("must stick"). That was
    counted over the whole watch area, and on the patterned walls there the
    area holds ~10,000 dark texture pixels that swing by hundreds from frame
    to frame, more than a spawn adds. In a real clip it reset a spawn that
    was already over every threshold twice, and it was detected 60 ms later
    than at higher frame rates. Now staying up in the square around the
    spawn is enough too. On every other clip at 60-540 fps nothing changes;
    the start (and so the key press) is unchanged; 1080p is unchanged.
  - High refresh rates (240-540 Hz, frame generation), 1440p: the spawn
    start is found within a few ms of the same frame at any frame rate,
    and clips keep their full 2.7 s at up to ~550 fps.
  - No more setup guide: everything is in the main window. Resolution
    (Auto / 1080p / 1440p) is under Detection settings; Show box is under
    Activity (F7 still sets the area); the monitor is next to Save; how a run goes is
    the first lines of Activity. An old detector.ini's setup_done line is
    ignored and dropped at the next Save.
  - Key press delay: 14.470 s by default (NA). The main window notes the
    EU timing, 14.445 s, next to the key. A detector.ini you already have
    keeps its own delay: type 14.470 (or press Defaults) to change it.
  - New installs start with Hollow's tuned 1440p settings: the big watch
    area (roi 0.16, 0.0417, 0.48 x 0.4938 = 1229 x 711 at 2560 x 1440) and
    all its detection tuning (speck_size 11, min_pixels 50, min_specks 16,
    min_clump 16, min_spread 72, min_cloud_share 50, confirm_ms 34, ...).
    Before, a new detector.ini got an older, much smaller watch area and
    tuning. An existing detector.ini is not changed: tuning lines it
    doesn't have yet are added with the value it detected with before.

NEW IN v4.4
  - Any screen size: the detection sizes follow the watched monitor's
    resolution by themselves (no Resolution setting, no separate 1080p
    copy). At 1440p nothing changed.
  - Monitor, next to Save: pick the monitor to watch.
  - Setup guide (gone again in v4.5: all in the main window).
  - The overlay counts down to the key press: E IN 14.4, then E DOWN.
  - Replay clip: step through a saved clip frame by frame.


WHAT IT DOES
------------
1. While armed, it checks every frame the screen shows, in the watch area
   only.
2. When a burst of new dark shards appears there (many small separate
   specks at once, bunched together in a cloud, and still there 34 ms
   later), that's
   a spawn. It beeps, writes it in Activity and in detections.csv, saves a
   snapshot and a clip (both can be turned off), and disarms: one
   detection per arm, so press the arm key again for the next one (or use
   testing mode).
3. It looks back (at most 0.1 s) for the frame where those shards first
   appeared, and presses the key press_delay seconds after that frame
   (14.470 s by default; 14.445 s for EU), holding it for press_hold seconds
   (2.000 s). Activity shows the exact moment it goes down and up:
     >>> E DOWN 20:14:19.242   14.470 s after spawn #1 started (timer error +0.004 ms)
         E UP   20:14:21.212   held 2.000 s
   If a new detection comes before the key went down, it replaces that
   press. If the detector is closed while the key is held, it's let go.
4. While disarmed nothing is detected and the screen capture is switched
   off completely, so it costs next to nothing.
5. Saving snapshots, clips and detections.csv happens on separate
   low-priority threads: the detection loop only hands the data over
   (well under a millisecond), so saving never holds up detection or
   takes CPU time from the game.


QUICK START
-----------
1. Unzip the folder anywhere (e.g. your Desktop). If you already have a
   detector.ini from an earlier copy, put it in the new folder: it keeps
   your watch area and settings, and newer settings it doesn't have yet
   are added by themselves. Otherwise one is written the first time it
   starts, with the tuned 1440p settings: the wide watch area and the
   false-alarm settings tested on recordings and clips (delay 14.470 s).
2. Borderless windowed is simplest; fullscreen works too. Windows HDR
   should be off. If Windows runs the screen in 16-bit colour
   (Windows 11 auto colour management does this), the detector converts it;
   the "Screen format:" line in Activity says which it is.
3. Double-click SpawnDetector.exe.
   Windows may say "Windows protected your PC". Click "More info", then
   "Run anyway". (It says this for any program that isn't from a known
   publisher.) If Windows Security removes it as a threat, see WINDOWS
   SECURITY below.
4. The main window opens: settings on the left, Activity on the right.
   Pick the monitor the game is on next to Save, check Resolution under
   Detection settings (Auto is right unless the game runs at another
   resolution than the monitor), and set the key press (14.470 for NA,
   14.445 for EU). Leave the main window open and go into the game.
5. First time: stand in your usual spot and press F6 to see the watch
   area as a red box (or Show box under Activity, or F8: a screenshot next
   to the .exe with the box drawn in). Check the box covers where the
   shards appear; if not, press F7 and drag a new one.
6. Press F5 when you want it watching: the bottom of the stats box turns
   from red DISARMED to green ARMED. (The hotkeys don't work while the main
   window itself is the active window, so a key can be picked there without
   it also arming.) Arm before the spawn starts, not during it: it can
   only tell shards from scenery if it saw the place without them. With
   a steady view it's ready from the second frame after arming; armed
   while you're turning it needs about 0.2 s. Half a second before the
   spawn is plenty either way. If a spawn's start is found less than
   0.1 s after it could first see, Activity says so under the detection
   ("it could only see from ... ms before that"): that start may be
   late.
7. When it sees a spawn it beeps and Activity shows a line like:
     >>> SPAWN #1 detected 20:14:03.512   shards=52 clump=24 ...
   and the bottom of the stats box counts down to the key press:
   E IN 14.4 ... E IN 0.1, then E DOWN (green) while it's held.


KEYS
----
These work while you're in game. They're the defaults: change them in the
main window.
F5  Arm / disarm. It starts disarmed (to start armed, set start_armed = 1
    in detector.ini). The bottom of the stats box shows the state: green
    ARMED or red DISARMED.
F6  Show / hide the watch area as a red box on screen while you play.
F7  Set the watch area. The mouse is freed from the game and shows as a
    crosshair, and a small "SET WATCH AREA" box appears at the top of the
    screen. Click and drag over where the spawn shards appear (the box you
    drag shows in green), then let go. It's used and saved at once, and
    the new area shows on screen for 5 seconds. Click back into the game to
    keep playing. Esc, right-click or F7 again cancels: nothing changes and
    nothing stays on screen.
    Make the area cover the whole spot where the cloud forms, with room
    around it, but keep your gun out of it (see IMPORTANT).
F8  Screenshot, saved next to the .exe as screenshot_*.bmp, with the watch
    area drawn as a red box. It should look like your game; if it's black
    or washed out, send it along with the "Screen format:" line from
    Activity.
F9  Testing mode on / off. While it's on, a detection doesn't disarm the
    detector, so you can keep watching the fps and see every detection.
    The stats box says TESTING (amber) instead of ARMED, and the line at
    the top of Activity says TESTING MODE. The key press still happens on
    each detection (untick "Hold a key after each detection" to test
    without it). It's off every time the detector starts.

The red box, the stats box and the "SET ..." boxes are always left out of
screen captures, so they never affect detection and don't show up in
Medal/OBS recordings. So is the main window, unless "Show on stream" is
ticked (see STREAMING).


THE STATS BOX (in game)
-----------------------
A small see-through black box at the top of the screen. It updates 4 times
a second while armed. Pick its rows in the main window; it shows them in
this order:
  FPS      frames the detector saw per second: checked, or skipped because
           nothing changed in the watch area. It can't be more than the
           frames the screen shows (the game's frame rate, at most the
           monitor's refresh rate); it's lower only if the game slows down
           or frames go by unseen.
  PROC     how long checking one frame takes
  LATENCY  from the frame appearing on your screen to it being checked
  SHARDS   the most new shards seen in one frame in the last quarter
           second / how many it takes to trigger (min_specks). Watch it
           during a spawn to tune min_specks.
  SPAWNS   detections since the detector started
Along its bottom, in small letters: ARMED (green), DISARMED (red) or
TESTING (amber). While disarmed the capture is off, so all rows but SPAWNS
show a dash. After a detection with the key press on, it shows the
countdown instead: E IN 14.4 (white, in tenths of a second, rounded up),
then E DOWN (green) while the key is held, then the state again. A key
with a long name shows as KEY (KEY IN 14.4).
Each row name has its own colour (blue, amber, violet, green and coral to
start with); the FPS number is in the FPS colour, the other numbers are
white. Untick "Stats box" in the main window to hide it: then a bigger
ARMED / DISARMED label shows in its place (with the same countdown).


THE MAIN WINDOW
---------------
Left side:
  Hotkeys        The keys above. Click a box and press a key: it's saved
                 and used at once. Esc keeps the old key; a key another
                 setting already uses is refused (the line under Save says
                 why). Untick On to turn a hotkey off.
  Key press after a detection
                 Hold a key after each detection (on / off), the key, the
                 delay (seconds from the spawn's first frame) and how long
                 to hold it. Next to the key: the delay for NA (14.470,
                 the default) and EU (14.445) servers.
  Saving and window
                 Save snapshots, Save clips, Show console window, Show on
                 stream (see STREAMING), and the main window's Text and
                 Background colours (click one to
                 pick a colour; they show at once, and colours too close
                 to read are refused).
  Save / Defaults
                 Save applies and writes detector.ini. Defaults fills in
                 the defaults (press Save to use them). The line underneath
                 says what happened.
  Monitor        Next to Save: the monitor watched, "main" or its number.
                 Click it for the list (number, size, which is the main
                 one). Picking another saves it straight away; close the
                 detector and open it again to watch that monitor (the
                 line under Save says so). Defaults leaves it as it is.

Right side:
  Detection settings
    Swatch custom  Detect with detector_swatch.ini (applies at once).
    Resolution   Auto, 1080p or 1440p: the resolution the detection sizes
                 are scaled to, for the settings in use (detector.ini's,
                 or detector_swatch.ini's while Swatch custom is ticked).
                 Saved and used at once. Auto = the watched monitor's
                 height; pick a fixed one only if the game runs at another
                 resolution than the monitor (the line under Save warns
                 if it doesn't match). Neither ticked: the file has
                 another height (like 1200p), which still works.
  In-game overlay
    Position     Top center, Top right or Custom. Click Custom and the
                 game screen gets a small "SET POSITION" box at the top
                 (nothing else); double-click where the top-left corner of
                 the stats box should go. It moves there and is saved at
                 once. Esc, right-click or the watch-area key cancels. Click
                 Custom again to move it. It's always kept on screen.
    Stats box    On / off, and which rows it shows (FPS, PROC, LATENCY,
                 SHARDS, SPAWNS). ARMED / DISARMED and the countdown are
                 along its bottom.
    Colours      The small square under each row name is its colour in the
                 stats box: click it to pick another. Colours too dark to
                 read on the black box are refused. The colour picker's
                 first custom colours are the starting ones, to go back to
                 them. A row that's turned off has its square faded.
  Activity       Everything the detector reports, newest at the bottom:
                 blue = detections and key presses, amber = warnings, red
                 = something failed, green = saved or reconnected. It
                 follows new lines unless you've scrolled up, and shows the
                 last 500. Select text in it like in any text - drag over
                 it, double-click a word, Shift+click to extend - and copy
                 it with Ctrl+C or right-click > Copy (Ctrl+A or right-click
                 > Select all for everything). Each line is copied as its
                 time, a tab and the text. While you hold the mouse button
                 down to select, new lines wait and come in when you let
                 go.
                 Open folder opens the detector's folder. Replay clip opens
                 a saved clip in the clip viewer (see REPLAYING A CLIP).
                 Show box: shows or hides the red watch-area box in game,
                 like F6.
                 The line above it shows the detections so far and, while
                 armed, the fps and the time to check a frame ("60 of 120
                 fps" if the screen showed more frames than were checked).

What saves when: a key picked in a key box, a Custom position, the
Monitor, Swatch custom and Resolution are saved straight away. Everything else applies when you press
Save.

Three seconds after each time you arm, one line in Activity says how many
frames a second the screen showed and how many the detector checked, and
why any weren't:
  "had nothing new in the watch area"  the picture there didn't change
  "went by while it was still busy"    the detector couldn't keep up
                                       (shown in amber)
If the screen itself only shows 60, the game is running at 60 (its
frame-rate cap or V-Sync) or Windows has the monitor at 60 Hz. At startup
Activity also shows the monitor's refresh rate, a "Sizes for ..." line
(the resolution the sizes are scaled to), and a "Trigger:" line with the
detection settings in use. Checks that are off (set to 0) aren't in it:
with the included settings at 1440p it ends "... >= 16 in one 160 px clump
spread over >= 72 px, >= 50% of them in one 320 px square ...", and at
1080p "... >= 16 in one 120 px clump spread over >= 54 px, >= 50% of them
in one 240 px square ..." (the same on screen, scaled). If the "spread" or
"square" part is missing, your detector.ini has min_spread or
min_cloud_share at 0.

Drag the window's edges (or maximise it) to make it bigger: the Activity
list takes the extra room, and the size is remembered. Closing the main
window quits the detector (a key it's holding is let go first).
Show console window opens a black console with the same lines as Activity.
Close it by unticking that and pressing Save: closing the console itself
ends the detector, so its close button is greyed out. (If it opens in
Windows Terminal instead, the tab's X still works: don't use it.)


STREAMING
---------
Tick "Show on stream" (Saving and window, main window) and press Save
(Activity then says "Show on stream is on"). The main window - and the
clip viewer when it's open - can then be captured
like any other window:
  OBS      add a Window Capture source and pick "Spawn Detector v4.5"
           (Capture Method: Automatic or Windows 10). It's captured even
           while the game is in front of it, so on one monitor put it in
           your scene next to or over the game. Game Capture never shows
           other windows. A Display Capture shows it only where it's
           actually on screen.
  Discord  share that window, or the screen it's on.
The window shows on stream all the time, focused or not. The detector
watches the screen the same way, though, so while the window is in front
of the game over the watch area (you've clicked on it and it covers part
of that area), the detector sees the window there instead of the game:
nothing there counts as a spawn until the game is back in front, and then
it starts afresh (it's ready a couple of frames later). So click back into
the game before the spawn, as you would anyway. Behind the game, or away
from the watch area, the window changes nothing.
The in-game overlay (red box, stats box) stays off stream, unless NVIDIA
clipping is ticked (then the stats box shows, clear of the watch area).


THE TUNING TAB
--------------
Click Tuning on the left of the main window (Main goes back).

Tune this PC
  Needs the clip pack, which comes in the program's two zips (part1 and
  part2): extract both into the same folder, so there is one folder
  called "pack" next to SpawnDetector.exe. (Start tuning looks for part
  2's clips nearby if they landed elsewhere, and moves them in.)
  Start tuning     go in game, stand where you stand for spawns, look at
                   the spawn area, press F10 (F11 or F12 if F10 is one of
                   your keys). Two bars fill on the overlay: FPS (your
                   PC's real pace with the game running) and VIEW (your
                   view matched to the reference, for brightness). You can
                   leave the game when the overlay goes back to normal.
                   Then up to about 45 minutes of replays, with a progress
                   bar and the time left. Press it again while it waits
                   for F10 to call it off.
  Quick re-check   the 10 s sample plus one replay of the pack (about 2
                   minutes). Use it after a game or driver update, or when
                   the app says your brightness or frame rate changed.
                   If it fails, run Start tuning.
  Reset to tuned   puts detector_tuned.ini back as tuning wrote it.
  Use the tuned profile   on after tuning; untick to go back to your own
                   settings (detector.ini / Swatch custom) and watch area.
  While the tuned profile is in use, Swatch custom, the resolution and
  the watch area (F7) are locked; your keys, delay, overlay and the rest
  stay yours.
  What the sample may ask you to fix (each gets 2 tries, then tuning
  carries on and notes it):
    - frame generation on: turn it off (game and driver). Checked with
      PresentMon if PresentMon.exe is next to SpawnDetector.exe (free,
      from github.com/GameTechDev/PresentMon); Windows may ask for admin
      once. Without it, make sure frame generation is off yourself.
    - HDR on: turn it off (Windows display settings and the game).
    - black screen or no new frames: run the game borderless on the
      monitor picked at the bottom of the Main tab.
    - view not matched: stand where you stand for spawns, facing the
      spawn wall. After 2 tries it tunes without the brightness match.
  The status box shows Tuned / Verified in game, the frames per second
  it checks, clean detections so far, and any start correction.
  Health stamp: each clip saved on the tuned profile gets
  <clip>.json next to it: real spawn or "not sure", and what you can fix:
  On you        armed late, turning as it spawned, spawn at the edge of
                the box, small or far spawn (these clips never teach the
                start correction or count for Verified).
  Quick re-check  your PC didn't keep the tuned frame rate.
  On the detector  the replay disagreed with the live detection: send
                Hollow the clip.
  These are estimates; Hollow's frame-by-frame check is the truth.

Measure this setup
  Measure last 10 clips   measures the newest clips in the clips folder
                          (Save clips must be on: a clip is saved at
                          each detection).
  Measure clips...        pick one or more clips yourself.
  Each clip's frames from before its detection are lined up with the
  reference frame that shows the same view (built into the program), and
  the greys of the matching flat areas are compared. It takes up to a
  minute, on a low-priority thread (detection keeps running). The box
  shows:
    - brightness against the reference: how many greys yours are off at
      dark, mid and bright greys, and a row per grey (Diff = what would
      be added to yours to match; "-" = not enough of that grey seen, or
      the clips disagreed). The reference's own clips measure within
      about 4 greys of each other: that much is noise.
    - frames captured per second (the reference's: 60-130). Above 200
      (frame generation, very high refresh): Swatch custom is tuned for
      that.
    - the watch area's size (the reference's: 1228 x 710, the default
      area at 2560x1440). Another size can't be compared exactly.
  Stand where you usually wait for spawns: frames that don't show the
  spawn wall aren't used.
  What changes the picture the detector sees: the in-game Brightness
  slider, HDR (in game, or Windows' HDR / auto colour), GPU colour
  settings (digital vibrance, filters, NVIDIA app filters). A monitor's
  own brightness, contrast or black level does NOT: the detector reads
  the picture before it's sent to the monitor. Fixing the setting in game
  is better than matching it here.

Brightness match
  For the settings in use: detector.ini's, or detector_swatch.ini's while
  Swatch custom is ticked (each keeps its own).
  Use last measurement  saves the last measurement and turns the match on.
  Match brightness ...  turns it on or off (the measurement stays).
  Clear                 forgets the measurement (and turns it off).
  All three are saved and used at once. With the match on, every frame's
  brightness goes through the measured curve before detection, so dark and
  mid greys look as they do on the reference. Clips keep the picture as
  captured, so they can be measured again; the clip viewer shows them with
  the match, as the detector sees them.
  Off by default. In the recordings, matching brightness alone didn't make
  the default settings as good as Swatch custom on a 200 fps,
  frame-generation setup: the frame rate and how fast you turn matter
  more. Use it when your brightness can't be set like the reference's.


REPLAYING A CLIP
----------------
Replay clip (under Activity) opens a clip from the clips folder and runs
it through the detector with your current settings, armed at its first
frame, exactly as live (on a low-priority thread, so it never slows down
detection; a big clip takes a second or two). The viewer shows what the
detector saw, with the new shards it found in red, and under it:
  - a strip with every frame: blue = the frame the spawn started (what the
    key press is timed from), green = the detection, amber = the frame the
    clip was saved for, grey = some new shards. Click or drag in it.
  - the frame's number and time (ms from the saved detection), its numbers
    (shards, clump, pixels, cells, rise, streak) and why a frame was held
    back, if it was.
  - for the whole clip: when the replay detected and when that spawn
    started.
Keys: Left / Right one frame (Shift: 10), Page Up / Down 10, Home / End,
Space plays it at the recorded speed, S jumps to the spawn's start, D to
the detection, Esc closes. The mouse wheel steps too.
Frames that show the same picture as the one before are skipped by the
detector (as live) and say so.


FILES IT CREATES
----------------
detector.ini     All the settings. Most are set from the main window; the
                 rest in Notepad (save, then restart the detector). Each
                 line has a comment saying what it does.
                 tune_match and tune_curve (Tuning tab's brightness match)
                 are added at the end once you save one; detector_swatch.ini
                 can have its own.
detector_tuned.ini  The Tuned profile's detection settings (Tuning tab).
                 Written by tuning; don't edit it by hand.
tuning_state.json   What the tuned profile learned (start correction,
                 Verified, drift watch).
detections.csv   One line per detection with its time and numbers.
snapshots\       A picture of the watch area for every detection, with the
                 shards it found painted red. Use these to check false
                 alarms. On / off: "Save snapshots".
clips\           What the detector saw from 2 s before every detection to
                 0.7 s after it (.sdclip, a few MB each, compressed without
                 loss). The detector can be replayed on these exactly, so
                 send them - false alarms AND real spawns. On / off: "Save
                 clips".
screenshot_*.bmp From F8.


TUNING (detector.ini)
---------------------
Moving the watch area by hand:
  roi_x / roi_y = top-left corner, roi_w / roi_h = size, all as fractions
  of the screen (0.5 = halfway). Example: roi_x = 0.16 on a 2560-wide
  screen starts at pixel 410. Press F8 after changing it to check.

Too many false alarms -> look in the snapshots folder at what it marked
                         red. A flat row (text) or a thin column: raise
                         min_spread (tested up to 84). Red specks all over
                         the area with only a small bunch (turning past a
                         detailed wall): raise min_cloud_share (tested up
                         to 55). Up to those values, neither moved the
                         found spawn start in the tests. Raising min_specks
                         or min_clump can move it by a frame or two.
Misses spawns or late -> first check the area covers where the cloud forms
                         (F8). Then watch SHARDS in the stats box during a
                         spawn and set min_specks to about half of what it
                         reaches. Lower speck_contrast (e.g. 20) if the
                         shards look faint.
Never sees anything   -> the area may be darker on your screen: lower
                         bright_min (e.g. 80).
Spawns close together -> rearm_ms (500): after a spawn beeps, the next can
                         beep once nothing new has appeared there for this
                         long. One spawn can come in two stages (shard
                         cloud, then big shards ~0.7 s later); 500 keeps
                         that to one beep. Lower it (e.g. 200) to catch
                         spawns closer together, at the risk of a second
                         beep for stage two.
Key press early/late  -> first check Activity: that the detection is the
                         spawn and not something else before it, and that
                         there's no "it could only see from ..." line
                         under it (armed too late, see Quick start, 6). If it's still off every time, change
                         the delay in the main window, in steps of 0.017 s
                         (one frame at 60 fps).
Testing on a video    -> a recording playing on screen isn't the same as
                         the game: video players often stall and skip
                         frames, so detections and timing differ from one
                         playback to the next. Send the recording instead;
                         it can be run through the detector frame by frame.
No beep               -> beep = 0 turns it off.
Other monitor         -> pick it next to Save.

Settings that weaken detection (measured):
  refresh_ms below ~150: a shard only counts as new for that long, so the
  cloud stops counting almost as soon as it forms.
  drift_px above ~3: new shards next to earlier ones are hidden, which is
  most of a dense cloud.
  parallax_px 6 or less: walking/turning false alarms come back (12 was
  the best measured).
  confirm_frames 1, confirm_ms 0, or low min_specks / min_pixels: more
  false alarms.

What a shard is (measured on your clips): a small dark blue-grey fleck,
2-8 px across, 25-45 levels darker than the stone or snow behind it (stone
~100-130, snow ~150+). A spawn is dozens of these appearing within a
fraction of a second. TUNING.txt has the measurements behind the included
settings and the delay.


HOW IT AVOIDS FALSE ALARMS
--------------------------
  - Only small separate specks count. A bigger connected dark patch (an
    enemy's body, a player's legs or cape, an edge) is ignored.
  - min_specks (16): a spawn is many separate shards at once. Texture,
    characters and enemies measured 15 or fewer even while panning, and
    fewer still with the checks below.
  - min_clump (16 in a 160 px square): the shards must be bunched
    together. Menus, text and scattered flicker are spread out.
  - min_spread (72): the shards in that square must spread at least 72
    screen pixels both across AND up and down. A spawn is a cloud; HUD
    text appearing (the boss timer row, "Super charged" and other
    messages) is a flat row of specks, and a pole or the edge of a
    character a thin column. It's checked only on the frame that would
    trigger, so a spawn's start (what the key press is timed from) is
    found exactly the same way. 0 = off.
  - min_cloud_share (50): at least half of all the new specks in the frame
    must be inside one 320 px square (twice clump_px). A spawn is one
    cloud, so nearly all its specks are (59-98% measured). Turning past a
    detailed wall makes new specks appear all over the view with only a
    patch of them bunched up (26-33%). Checked the same way as min_spread,
    only on the frame that would trigger. 0 = off.
  - "New" means nothing was there 150 ms ago (refresh_ms). When you turn,
    the detector lines that older view up with the current one, so stone
    texture scrolling into view never counts as new.
  - max_motion (80): if the view changes in a way it can't follow (a flick
    faster than ~48 px per frame), that frame can't trigger and its memory
    starts fresh.
  - spike_rise (40): the new specks AND the total of dark specks must have
    jumped by this much within the last 150 ms. A spawn adds shards;
    texture that only looks new because the view shifted adds none.
  - parallax_px (12): walking or turning near walls makes near and far
    things slide by different amounts, so edges look new. On frames that
    look like a spawn, each 48 px patch may line up with the past on its
    own; edges that only slid stop counting, while scattered shards don't
    line up with anything. A thin strip along the area's edges is ignored
    (scenery slides in there when you walk or turn).
  - bright_shift (30): if the area's brightness jumps between frames
    (muzzle flash, ability effect) or changes by more than half of that
    over 200 ms (loading screen fading in, walking into shadow), it can't
    trigger until it settles.
  - max_pixels (4000): ignores huge speck counts from scene changes or
    flashes.
  - Confirmation: the shards must stay above all of this for 2 frames in a
    row (confirm_frames) and for 34 ms (confirm_ms), and the new specks
    must still be there on the confirming frame. Flickers from camera turns
    and effects fall back within ~17-30 ms; spawn shards stay and grow.
  - Repeated identical frames (the game running slower than your screen
    refresh) are skipped.


IMPORTANT
---------
- Your gun must NOT be inside the watch area. Its movement and muzzle flash
  look like dark specks.
- Other dark particle effects in the area (Void abilities, other enemies
  breaking apart) can cause false alarms. Send clips of any you see.
- If the screen capture gets interrupted (alt-tab out of fullscreen), it
  reconnects by itself. If the screen's resolution changes, the detector
  stops and says so: open it again and the sizes follow the new
  resolution.
- Resolution: the sizes in detector.ini are written for 1440p and scaled
  to the watched monitor's height (x0.75 at 1080p). Tested at 1440p and
  1080p; other heights use the same scaling (Activity notes that at
  startup). To fix it to one height instead, set resolution = 1080p (or
  another) in detector.ini.


WINDOWS SECURITY
----------------
Windows Security (Defender) sometimes flags small programs that aren't
signed by a known company - especially ones written in Go that read the
screen and press keys, as this one does - as "Trojan:Win32/Wacatac" or
similar ("!ml" at the end means it's a guess by its machine-learning
check, not a known virus). It's a false alarm: everything the program
does is in the source folder, and you can build the .exe from it
yourself (below). If it's removed:
  1. Windows Security > Virus & threat protection > Protection history.
  2. Open the entry for SpawnDetector.exe, Actions > Restore (or Allow on
     device).
  3. To stop it happening again, Virus & threat protection > Manage
     settings > Exclusions > Add an exclusion > Folder, and pick the
     detector's folder.
You can also report the false alarm to Microsoft (search "Microsoft submit
a file for malware analysis"), which clears it for everyone after a while.


SOURCE CODE
-----------
The "source" folder has everything used to build the .exe (written in Go):
  detector.go          the detection logic (incl. the parallax, shape and
                       cloud checks)
  rearm.go             one beep per spawn, ready again when it dies down
  swar.go              fast byte maths for the shape filters
  motion.go            following camera pans
  onset.go             finding the spawn's first frame
  clip.go              saving/reading .sdclip files
  rails.go             the tuned profile's fixed frame schedule
  tuned.go             detector_tuned.ini and the locked watch area
  pack.go, tuner.go    replaying the clip pack as your setup, and tuning
  sample.go            the in-game sample (frame rate, view, PresentMon)
  stamp.go             the health stamp on tuned clips
  tunestate.go         start correction, Verified, drift watch
  tuneflow.go, tunerun.go, tunerun_windows.go, sampleloop_windows.go,
  presentmon_windows.go   the Tune this PC flow
  capture_windows.go   screen capture (Windows Desktop Duplication API)
  frameclock.go        when to capture, and each frame's on-screen time
  main_windows.go      the program: hotkeys, the detection loop, logging
  monitors.go          the monitor list
  stream_windows.go    Show on stream
  replay.go            replaying a clip (replay_windows.go = the viewer)
  countdown.go         the countdown to the key press on the overlay
  log.go               the activity list (logview.go = its text, stats.go =
                       the live numbers)
  overlay_windows.go   the red box, the watch-area and position pickers,
                       the ARMED label and the stats box
  settings_windows.go  the main window (settings_layout.go = its layout,
                       options.go = saving, window and overlay options)
  console_windows.go   the optional console window
  keys.go              key names, hotkey and key-press settings
  press.go             the timed key press (press_windows.go = SendInput)
  config.go            reading and writing detector.ini
  bmp.go               saving screenshots/snapshots
  *_test.go            tests, incl. a replay test that runs the detector on
                       a clip
  tools/inpaint.py     makes the spawn-free "before" frames the tests use
  spawn.ico            the program's icon; rsrc_windows_amd64.syso holds it
                       and the version information (Properties > Details)
                       for the build (Go puts it into the .exe by itself).
                       Made with tools/mkicon.py (picture -> spawn.ico) and
                       tools/mkrsrc (spawn.ico + version -> .syso), see
                       their first lines.

To build it yourself:
  1. Install Go from https://go.dev/dl/
  2. Open a command prompt in the source folder and run:
       go build -trimpath -ldflags "-H windowsgui" -o SpawnDetector.exe .
     (-H windowsgui makes it a window program with no console of its own.)
