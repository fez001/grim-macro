package main

// Re-arming without a fixed cooldown: after a spawn beeps, the next beep can
// come as soon as that spawn has died down - no spawn-like activity (new
// shards) in the area for quietMs. A spawn's shards stop counting as new
// once they've been there refresh_ms, so this normally takes a few hundred
// ms; a spawn that keeps throwing shards around keeps it blocked until it's
// over, so each spawn beeps once.
type rearm struct {
	quietMs    int64
	minActive  int // this many new shards = still active
	blocked    bool
	lastActive int64
}

func newRearm(quietMs, minSpecks int) *rearm {
	return &rearm{quietMs: int64(quietMs), minActive: max(minSpecks/2, 1)}
}

// step reports whether this frame's result should beep.
func (r *rearm) step(now int64, res Result) bool {
	if r.blocked {
		if res.Blobs >= r.minActive {
			r.lastActive = now
		}
		if now-r.lastActive < r.quietMs {
			return false
		}
		r.blocked = false
	}
	if res.Triggered {
		r.blocked, r.lastActive = true, now
		return true
	}
	return false
}

// Ready reports whether a new spawn could beep now.
func (r *rearm) Ready() bool { return !r.blocked }

// Reset forgets the last spawn (after disarm/re-arm or a new watch area).
func (r *rearm) Reset() { r.blocked = false }
