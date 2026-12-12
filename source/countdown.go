package main

// The countdown to the key press on the overlay: after a detection, the
// bottom of the stats box (or the label) shows "E IN 14.4" in place of
// ARMED / DISARMED, then "E DOWN" while the key is held. No Windows calls
// here, so it's tested on any OS.

import (
	"strconv"
	"strings"
	"time"
)

const (
	cdOff  = iota // no key press coming: ARMED / DISARMED shows
	cdWait        // counting down to the key going down
	cdHeld        // the key is being held
)

// countdownText is what the overlay shows at now for a key (vk) that goes
// down at down and up at up. The seconds left are rounded up to a tenth, so
// it never shows 0.0 before the key is down.
func countdownText(now, down, up time.Time, vk int) (string, int) {
	name := strings.ToUpper(KeyName(vk))
	if len(name) > 5 { // (longer names don't fit the label: LSHIFT, ...)
		name = "KEY"
	}
	switch {
	case down.IsZero() || !now.Before(up):
		return "", cdOff
	case now.Before(down):
		tenths := (down.Sub(now) + 100*time.Millisecond - 1) / (100 * time.Millisecond)
		return name + " IN " + strconv.Itoa(int(tenths/10)) + "." + strconv.Itoa(int(tenths%10)), cdWait
	}
	return name + " DOWN", cdHeld
}
