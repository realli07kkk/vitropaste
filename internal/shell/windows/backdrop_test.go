package windows

import (
	"math"
	"testing"
	"time"

	"github.com/realli07kkk/vitropaste/internal/core/settings"
	"github.com/realli07kkk/vitropaste/internal/shell"
)

func TestGlassProfiles(t *testing.T) {
	a := settings.Defaults("zh").Appearance
	for _, dark := range []bool{false, true} {
		a.GlassStyle = "regular"
		regular := glassFor(a, dark)
		a.GlassStyle = "clear"
		clear := glassFor(a, dark)
		a.GlassStyle = "frosted"
		frosted := glassFor(a, dark)
		if regular.tint != 20 || clear.tint != 65 || frosted.tint != 0 {
			t.Fatalf("unexpected tint values: %+v %+v %+v", regular, clear, frosted)
		}
		wantFrost, wantClear, wantRegular := uintptr(0xfefaf70f), uintptr(0xffffff32), uintptr(0xfcf7f50f)
		wantSat := float32(1.85)
		if dark {
			wantFrost, wantClear, wantRegular = 0x241d1b1f, 0x00000032, 0x1412120f
			wantSat = 1.75
		}
		if frosted.color(materialVibrancy) != wantFrost || regular.color(materialVibrancy) != wantRegular || clear.color(materialVibrancy) != wantClear {
			t.Errorf("dark=%v: tints %08x %08x %08x", dark, frosted.color(materialVibrancy), regular.color(materialVibrancy), clear.color(materialVibrancy))
		}
		wantBlur, wantSolid := uintptr(0xfefcf980), uintptr(0xf2eae6ff)
		if dark {
			wantBlur, wantSolid = 0x241d1b9e, 0x2b2421ff
		}
		for _, look := range []glassLook{regular, clear, frosted} {
			if look.color(materialBlur) != wantBlur || look.color(materialSolid) != wantSolid {
				t.Errorf("unexpected fallback color for %+v", look)
			}
		}
		for _, dpi := range []float32{1, 1.25, 1.5, 2, 3} {
			f, r, c := frosted.effect(dpi, true), regular.effect(dpi, true), clear.effect(dpi, true)
			if f.sigma != blurSigma(dpi) || f.saturation != wantSat || f.matrix != vibrancyMatrix(dark) {
				t.Errorf("frosted changed: %+v", f)
			}
			if !(c.sigma < r.sigma && r.sigma < f.sigma && c.saturation < r.saturation && r.saturation < f.saturation) {
				t.Errorf("unexpected profiles at %v: %+v %+v %+v", dpi, c, r, f)
			}
			for _, look := range []glassLook{regular, clear, frosted} {
				basic := look.effect(dpi, false)
				if basic.sigma != blurSigma(dpi) || basic.saturation != 0 || look.effect(dpi, true).matrix[19] != 1 {
					t.Errorf("invalid blur fallback or alpha: %+v", look)
				}
			}
		}
	}
}

func TestAdjustableGlassContrast(t *testing.T) {
	for _, style := range []string{"regular", "clear"} {
		for _, dark := range []bool{false, true} {
			g := glassLook{style: style, dark: dark}
			base := g.effect(1, true)
			for n := 0; n <= 100; n++ {
				g.tint = uint8(n)
				if g.effect(1, true) != base {
					t.Fatal("tint must not affect the effect graph")
				}
				color := g.color(materialVibrancy)
				alpha := float64(color&255) / 255
				if math.Abs(alpha-float64(n)*0.003) > 0.5/255+1e-9 {
					t.Fatal(g, alpha)
				}
				var white, black float64
				for i := range 3 {
					tint := float64((color >> (8 * (i + 1))) & 255)
					channel := float64(base.matrix[16+i])*255*(1-alpha) + tint*alpha
					black += channel / 3
					white += (channel + float64(base.matrix[i*5])*255*(1-alpha)) / 3
				}
				if dark {
					if white > 100 {
						t.Errorf("%+v: dark panel too bright %.1f", g, white)
					}
				} else if black < 105 || white < 225 || white > 240 || (255-white)*0.38 < 6 {
					t.Errorf("%+v: black %.1f white %.1f", g, black, white)
				}
			}
		}
	}
}

func TestGlassPreviewAndFallback(t *testing.T) {
	for _, style := range []string{"regular", "clear", "frosted"} {
		g := glassLook{style: style, tint: 20}
		for _, mode := range []string{materialVibrancy, materialBlur, materialSolid, ""} {
			if got := g.activeStyle(mode); (mode == materialVibrancy && got != style) || (mode != materialVibrancy && got != "") {
				t.Error(style, mode, got)
			}
			for _, tc := range []struct {
				label        shell.WindowLabel
				style, value string
				valid        bool
			}{
				{shell.Preference, style, "0", true}, {shell.Preference, style, "100", true},
				{shell.Preference, style, "101", false}, {shell.Preference, style, "-1", false},
				{shell.Preference, style, "", false}, {shell.Preference, "other", "34", false},
				{shell.Clipboard, style, "45", false},
			} {
				got := g.preview(tc.label, mode, tc.style, tc.value)
				want := g
				if tc.valid && mode == materialVibrancy && style != "frosted" {
					want.tint = 0
					if tc.value == "100" {
						want.tint = 100
					}
				}
				if got != want {
					t.Errorf("%s %+v: got %+v want %+v", mode, tc, got, want)
				}
			}
		}
	}
}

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
