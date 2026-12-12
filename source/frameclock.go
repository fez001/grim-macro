package main

// Small decisions of the live loop, kept here (not in the Windows-only
// files) so they are tested on any OS.

// captureNeeded reports whether the screen has to be captured this time
// round. Disarmed (outside the clip recorder's last 0.7 s after a detection)
// or while picking a new watch area, frames would only be thrown away, so the
// capture is stopped instead and costs nothing. A screenshot always captures.
func captureNeeded(armed, editing, recBusy, wantShot bool) bool {
	return wantShot || (!editing && (armed || recBusy))
}

// presentMs converts the time Windows says a frame was put on screen (a
// QueryPerformanceCounter value) to the same millisecond clock as NowMs.
// Timing frames by when they were shown, not by when this program got round
// to processing them, keeps processing hiccups out of the spawn-start time.
// If the time is missing or not believable (in the future, or more than
// 250 ms old - the same check the key press uses), nowMs is returned.
func presentMs(presentQPC, nowQPC, qpf, nowMs int64) int64 {
	if presentQPC <= 0 || qpf <= 0 || presentQPC > nowQPC || nowQPC-presentQPC > qpf/4 {
		return nowMs
	}
	return presentQPC * 1000 / qpf
}

// lateSightMs: a spawn start found within this long of the moment the
// detector could first see (Detector.SeeingSince: after arming, or after a
// flick too fast to follow) may not be the real start. Shards already there
// at that moment can't be told from scenery, so it finds a later start
// (measured on the real clips, armed at every 5 ms: up to 190 ms later, found
// up to 82 ms after it could see) or none. With more than this in between,
// the start was always within a frame of where it's found armed long before.
const lateSightMs = 100

// lateSight reports whether a spawn's start was found so soon after the
// detector could first see (seeSinceMs, -1 if unknown) that the spawn may
// have begun before, and how long after it was.
func lateSight(seeSinceMs, onsetMs int64) (afterMs int64, late bool) {
	if seeSinceMs < 0 || onsetMs <= 0 {
		return 0, false
	}
	afterMs = max(onsetMs-seeSinceMs, 0)
	return afterMs, afterMs < lateSightMs
}
