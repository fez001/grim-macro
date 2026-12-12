package main

import (
	"os"
	"path/filepath"
	"testing"
)

// tempCopy lets tests load a user's ini without LoadConfig updating the original.
func tempCopy(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	q := filepath.Join(t.TempDir(), "detector.ini")
	os.WriteFile(q, b, 0644)
	return q
}

// Scores a user's detector.ini on the same scenarios as TestSweep.
//
//	SPAWN_INI=path go test -run UserINI -v
func TestUserINI(t *testing.T) {
	p := os.Getenv("SPAWN_INI")
	if p == "" {
		t.Skip("set SPAWN_INI")
	}
	genDir(t)
	cfg, _, err := LoadConfig(tempCopy(t, p))
	if err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]Settings{"defaults": legacyConfig().Settings, "your ini": cfg.Settings} {
		sc := scoreSettings(t, s)
		t.Logf("%-9s cloud %d/5 user-area %d/5 old %d/2 replay first=%d neg(%s) pans false %d/%d\n   pans:%s",
			name, sc.cloudTrig, sc.userTrig, sc.oldTrig, sc.replayFirst, sc.replayNegMax, sc.panFalse, sc.panRuns, sc.panDetail)
	}
}
