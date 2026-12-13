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

func TestBlurSigmaBounds(t *testing.T) {
	cases := []struct {
		dpi, want float32
	}{
		{0, 18},
		{0.5, 16},
		{1, 18},
		{1.25, 22.5},
		{1.5, 27},
		{2, 36},
		{3, 44},
	}
	for _, tc := range cases {
		if got := blurSigma(tc.dpi); math.Abs(float64(got-tc.want)) > 1e-5 {
			t.Fatalf("blurSigma(%v) = %v, want %v", tc.dpi, got, tc.want)
		}
	}
}

func TestLightVibrancyHeadroom(t *testing.T) {
	m := vibrancyMatrix(false)
	// 验证浅色矩阵在纯白背景上保留足够顶部余量，避免叠加原生 6% 亮雾和 CSS 雾面后触顶发白；
	// 同时在纯黑背景上维持可读托底。
	for ch, slopeIdx := range []int{0, 5, 10} {
		slope := m[slopeIdx]
		offset := m[16+ch]
		if offset < 0.40 {
			t.Fatalf("channel %d black floor too dark: %v", ch, offset)
		}
		white := slope + offset
		if white >= 0.92 {
			t.Fatalf("channel %d white output clips headroom: %v", ch, white)
		}
		// 模拟原生 6% 亮雾 + CSS 10% 冷雾叠加，保证纯白背景与 #FFFFFF 拉开至少 ~20 级色差。
		afterTint := white*0.94 + 0.06
		afterPanel := afterTint*0.90 + 0.91*0.10
		if 255-afterPanel*255 < 19 {
			t.Fatalf("channel %d final white separation too small: %.1f", ch, 255-afterPanel*255)
		}
	}
	if m[19] != 1 {
		t.Fatalf("light vibrancy alpha = %v, want 1", m[19])
	}
	dark := vibrancyMatrix(true)
	if dark[0] != 0.46 || dark[19] != 1 {
		t.Fatalf("unexpected dark vibrancy matrix: slope=%v alpha=%v", dark[0], dark[19])
	}
}
