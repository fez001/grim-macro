package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Are clips 3 and 5 the same footage? And how often does the picture change?
func TestClipSame(t *testing.T) {
	dirp := os.Getenv("SPAWN_CLIPS")
	if dirp == "" {
		t.Skip()
	}
	load := func(n string) []clipFrame {
		_, _, _, fr, err := readClip(filepath.Join(dirp, n))
		if err != nil {
			t.Fatal(err)
		}
		return fr
	}
	names := []string{"spawn_0001_145026.sdclip", "spawn_0002_145033.sdclip", "spawn_0003_145043.sdclip", "spawn_0005_145141.sdclip"}
	for _, n := range names {
		fr := load(n)
		uniq, lastT, gaps := 0, int64(0), []int64{}
		for i := range fr {
			if i == 0 || string(fr[i].pix) != string(fr[i-1].pix) {
				if uniq > 0 {
					gaps = append(gaps, fr[i].t-lastT)
				}
				uniq++
				lastT = fr[i].t
			}
		}
		var sum int64
		for _, g := range gaps {
			sum += g
		}
		span := fr[len(fr)-1].t - fr[0].t
		t.Logf("%s: %d captured frames, %d different pictures in %d ms -> picture changes every %.1f ms (%.0f fps)",
			n[:10], len(fr), uniq, span, float64(sum)/float64(len(gaps)), 1000*float64(len(gaps))/float64(sum))
	}
	a, b := load(names[2]), load(names[3])
	best, bi, bj := 1<<62, 0, 0
	for i := 0; i < len(a); i += 3 {
		for j := 0; j < len(b); j++ {
			var d int
			pa, pb := a[i].pix, b[j].pix
			for k := 0; k < len(pa); k += 7 {
				x := int(pa[k]) - int(pb[k])
				if x < 0 {
					x = -x
				}
				d += x
			}
			if d < best {
				best, bi, bj = d, i, j
			}
		}
	}
	t.Logf("closest frames clip3 #%d vs clip5 #%d: mean abs difference %.2f grey levels", bi, bj, float64(best)/float64(len(a[0].pix)/7))
}
