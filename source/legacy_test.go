package main

// legacyConfig is the built-in defaults before v4.5 made Hollow's tuned
// detector.ini the defaults: the synthetic detection tests were written and
// checked against these numbers, so they keep using them.
func legacyConfig() Config {
	c := DefaultConfig()
	c.ROIX, c.ROIY, c.ROIW, c.ROIH = 0.328, 0.104, 0.156, 0.3125
	c.SpeckSize, c.MinPixels, c.MinSpecks, c.MinClump = 7, 60, 15, 12
	c.MinSpread, c.MinCloudShare, c.ConfirmMs = 0, 0, 0
	return c
}
