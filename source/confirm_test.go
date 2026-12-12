package main

import "testing"

// confirm_ms: the shards must stay above threshold for that long (in time,
// not frames), so it means the same at 35 fps and at 144 fps. A flicker that
// falls back sooner never triggers; a spawn triggers once that time is up.

// confirmRun shows 20 static specks, then from t=224 ms adds a spawn of 120
// specks that stays for blipMs (0 = for good). Frames come every stepMs
// (224 is on both the 8 ms and the 16 ms grid).
// Returns the time of the first trigger (-1 = none).
func confirmRun(t *testing.T, confirmMs int, stepMs, blipMs int64) int64 {
	t.Helper()
	s := legacyConfig().Settings
	s.MinPixels, s.MinCells, s.SpikeRise, s.ConfirmFrames, s.ConfirmMs = 60, 14, 40, 2, confirmMs
	const fullW, fullH = 400, 400
	d := NewDetector(s, fullW, fullH)
	static := make([][2]int, 20)
	for i := range static {
		static[i] = [2]int{(i * 5) % (fullW / 2), (i * 11) % (fullH / 2)}
	}
	spawn := make([][2]int, 120)
	for i := range spawn {
		spawn[i] = [2]int{50 + (i*3)%100, 50 + (i*7)%100}
	}
	quiet := greyImage(fullW, fullH, 200, static, 40)
	busy := greyImage(fullW, fullH, 200, append(append([][2]int{}, static...), spawn...), 40)
	for now := int64(0); now <= 600; now += stepMs {
		img := quiet
		if now >= 224 && (blipMs == 0 || now < 224+blipMs) {
			img = busy
		}
		d.LoadGray(img, fullW)
		if r := d.Process(now); r.Triggered && now >= 224 {
			return now
		}
	}
	return -1
}

func TestConfirmMsWaitsForTheTime(t *testing.T) {
	cases := []struct {
		name               string
		confirmMs          int
		step, blip, wantAt int64
	}{
		{"off: 2nd frame, as before (60 fps)", 0, 16, 0, 240},
		{"off: 2nd frame, as before (125 fps)", 0, 8, 0, 232},
		{"34 ms at 125 fps: first frame >= 224+34", 34, 8, 0, 264},
		{"34 ms at 60 fps: first frame >= 224+34", 34, 16, 0, 272},
		{"34 ms at 30 fps (spawn first seen at 231)", 34, 33, 0, 297},
		{"34 ms: 25 ms flicker never triggers", 34, 8, 25, -1},
		{"34 ms: 30 ms flicker never triggers (60 fps)", 34, 16, 30, -1},
		{"off: the same 25 ms flicker does trigger", 0, 8, 25, 232},
		{"34 ms: 45 ms burst is long enough", 34, 8, 45, 264},
	}
	for _, c := range cases {
		if got := confirmRun(t, c.confirmMs, c.step, c.blip); got != c.wantAt {
			t.Errorf("%s: triggered at %d, want %d", c.name, got, c.wantAt)
		}
	}
}

func TestConfirmMsInIni(t *testing.T) {
	if legacyConfig().ConfirmMs != 0 { // (old files: see TestOldFilesKeepOldTuning)
		t.Error("confirm_ms must default to off so existing setups behave as before")
	}
	if !contains(addedKeys, "confirm_ms") {
		t.Error("confirm_ms must be added to older detector.ini files")
	}
}
