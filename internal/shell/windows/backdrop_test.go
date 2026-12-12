package windows

import (
	"math"
	"testing"
	"time"
)

func TestBackdropPolicyRetry(t *testing.T) {
	var r backdropRetry
	now := time.Unix(100, 0)
	for _, mode := range []string{materialBlur, materialSolid} {
		r.reset()
		for i := 0; i < 4; i++ {
			r.finish(now, mode, "")
			if r.allow(now.Add(29*time.Second), mode, "") {
				t.Fatal("early retry")
			}
			now = now.Add(30 * time.Second)
			if r.allow(now, mode, "") != (i < 3) {
				t.Fatal(mode, i)
			}
		}
		r.finish(now, materialVibrancy, "")
		if r.allow(now, materialVibrancy, "") || r.allow(now, mode, "remote-session") || r.allow(now, mode, "transparency-disabled") || r.attempts != 0 {
			t.Fatal(r)
		}
	}
}
func TestEdgeGeometry(t *testing.T) {
	for _, dpi := range []float32{1, 1.25, 1.5, 2} {
		for i, b := range edgeBands {
			want := [2]float32{8, 3}[i] * dpi
			if math.Abs(float64(b.inset(dpi)*b.scale-want)) > 1e-5 {
				t.Fatal(b, dpi)
			}
		}
	}
}
