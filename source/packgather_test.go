package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The second pack zip extracted into its own folder (Windows' Extract All):
// its clips are found and moved into the pack folder next to the program.
func TestGatherPack(t *testing.T) {
	dl := t.TempDir() // Downloads
	app := filepath.Join(dl, "SpawnDetector_v4.8_part1", "SpawnDetector v4.8")
	other := filepath.Join(dl, "SpawnDetector_v4.8_part2", "SpawnDetector v4.8", "pack")
	pack := filepath.Join(app, "pack")
	os.MkdirAll(pack, 0755)
	os.MkdirAll(other, 0755)
	os.WriteFile(filepath.Join(pack, "pack.json"), []byte(`{"version":"1","clips":[{"name":"a.sdclip","kind":"real"},{"name":"b.sdclip","kind":"false"},{"name":"c.sdclip","kind":"real"}]}`), 0644)
	os.WriteFile(filepath.Join(pack, "a.sdclip"), []byte("a"), 0644)
	os.WriteFile(filepath.Join(other, "b.sdclip"), []byte("b"), 0644)
	os.WriteFile(filepath.Join(other, "notes.txt"), []byte("x"), 0644)

	missing, err := gatherPack(pack)
	if err != nil || len(missing) != 1 || missing[0] != "c.sdclip" {
		t.Fatalf("missing %v, err %v", missing, err)
	}
	if b, _ := os.ReadFile(filepath.Join(pack, "b.sdclip")); string(b) != "b" {
		t.Error("b.sdclip not moved in")
	}
	if _, err := os.Stat(filepath.Join(other, "notes.txt")); err != nil {
		t.Error("a file the pack doesn't name was moved")
	}
	os.WriteFile(filepath.Join(other, "c.sdclip"), []byte("c"), 0644)
	if missing, err = gatherPack(pack); err != nil || len(missing) != 0 {
		t.Fatalf("missing %v, err %v", missing, err)
	}
	// no pack at all
	if _, err := gatherPack(filepath.Join(t.TempDir(), "x", "pack")); err == nil {
		t.Error("no error without a pack")
	}
}
