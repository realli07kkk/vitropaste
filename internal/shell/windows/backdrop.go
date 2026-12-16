package windows

import (
	"math"
	"strconv"
	"time"

	"github.com/realli07kkk/vitropaste/internal/core/settings"
	"github.com/realli07kkk/vitropaste/internal/shell"
)

const (
	materialVibrancy = "vibrancy"
	materialBlur     = "blur"
	materialSolid    = "solid"

	lightBlurTintColor = uintptr(0xfefcf980) // 基础模糊用 50% 亮雾保证黑底可读
	darkBlurTintColor  = uintptr(0x241d1b9e) // 深色基础模糊用 62% 暗雾保证白底可读
	lightFallbackColor = uintptr(0xf2eae6ff) // rgb(230, 234, 242) 冷银玻璃雾底，避免 96% 纯白压平层次与未模糊文字重影
	darkFallbackColor  = uintptr(0x2b2421ff) // rgb(33, 36, 43) 炭灰雾底
)

// 样式是用户选择，material 是本次绑定成功的渲染能力。降级时保留原选择。
type glassLook struct {
	style string
	dark  bool
	tint  uint8
}

func glassFor(a settings.Appearance, dark bool) glassLook {
	switch a.GlassStyle {
	case "clear":
		return glassLook{"clear", dark, a.ClearGlassTint}
	case "frosted":
		return glassLook{"frosted", dark, 0}
	default:
		return glassLook{"regular", dark, a.RegularGlassTint}
	}
}

func (g glassLook) activeStyle(material string) string {
	if material == materialVibrancy {
		return g.style
	}
	return ""
}

func (g glassLook) preview(label shell.WindowLabel, material, style, value string) glassLook {
	if label != shell.Preference || style != g.activeStyle(material) || (style != "regular" && style != "clear") {
		return g
	}
	if n, err := strconv.ParseUint(value, 10, 8); err == nil && n <= 100 {
		g.tint = uint8(n)
	}
	return g
}

// WinRT Color 低字节为 Alpha。可调样式保留矩阵托底，额外着色最多 30%，防止遮住背景。
func (g glassLook) color(material string) uintptr {
	if material == materialBlur {
		if g.dark {
			return darkBlurTintColor
		}
		return lightBlurTintColor
	}
	if material != materialVibrancy {
		if g.dark {
			return darkFallbackColor
		}
		return lightFallbackColor
	}
	if g.style == "frosted" {
		if g.dark {
			return 0x241d1b1f // 原版深色 12%
		}
		return 0xfefaf70f // 原版浅色 6%
	}
	alpha := uintptr(math.Round(float64(g.tint) * 0.30 * 255 / 100))
	if g.style == "clear" {
		if g.dark {
			return alpha
		}
		return 0xffffff00 | alpha
	}
	if g.dark {
		return 0x14121200 | alpha
	}
	return 0xfcf7f500 | alpha
}

type glassParams struct {
	sigma, saturation float32
	matrix            [20]float32
}

func (g glassLook) effect(dpi float32, vibrancy bool) glassParams {
	if dpi <= 0 {
		dpi = 1
	}
	// 基础模糊没有亮度矩阵，始终使用原版强模糊与固定雾色。
	if !vibrancy {
		return glassParams{sigma: blurSigma(dpi)}
	}
	switch g.style {
	case "clear":
		// 通透使用中性黑白，避免深色壁纸被染蓝。
		p := glassParams{sigma: min(max(4*dpi, 3), 12), saturation: 1.10}
		p.matrix = glassMatrix(0.48, 0.43, 0.43, 0.43)
		if g.dark {
			p.matrix = glassMatrix(0.36, 0.03, 0.03, 0.03)
		}
		return p
	case "regular":
		p := glassParams{sigma: min(max(13*dpi, 11), 34), saturation: 1.45}
		p.matrix = glassMatrix(0.40, 0.49, 0.50, 0.51)
		if g.dark {
			p.matrix = glassMatrix(0.30, 0.038, 0.04, 0.05)
		}
		return p
	default:
		p := glassParams{sigma: blurSigma(dpi), saturation: 1.85, matrix: vibrancyMatrix(g.dark)}
		if g.dark {
			p.saturation = 1.75
		}
		return p
	}
}

// 只在重显时重试，系统主动禁止透明时不创建实时材质。
type backdropRetry struct {
	next     time.Time
	attempts int
}

func (r *backdropRetry) reset() { *r = backdropRetry{} }
func (r *backdropRetry) allow(now time.Time, mode, policy string) bool {
	if policy != "" || mode == materialVibrancy || r.attempts >= 3 || now.Before(r.next) {
		return false
	}
	r.attempts++
	return true
}
func (r *backdropRetry) finish(now time.Time, mode, policy string) {
	if mode == materialVibrancy || policy != "" {
		r.reset()
		return
	}
	r.next = now.Add(30 * time.Second)
}

type edgeBand struct{ width, scale float32 }

var edgeBands = [2]edgeBand{{8, 1.02}, {3, 1.08}}

func (b edgeBand) inset(dpi float32) float32 { return b.width * dpi / b.scale }

// 磨砂与基础模糊沿用原版参数。
func blurSigma(dpi float32) float32 {
	if dpi <= 0 {
		dpi = 1
	}
	return min(max(18*dpi, 16), 44)
}

func vibrancyMatrix(dark bool) [20]float32 {
	if dark {
		return glassMatrix(0.46, 0.04, 0.045, 0.06)
	}
	return glassMatrix(0.48, 0.41, 0.42, 0.435)
}

// 为纯白背景保留高光余量，同时守住黑底正文对比度。Alpha 固定为 1，避免透出未模糊的原文。
func glassMatrix(slope, r, g, b float32) [20]float32 {
	return [20]float32{
		slope, 0, 0, 0,
		0, slope, 0, 0,
		0, 0, slope, 0,
		0, 0, 0, 0,
		r, g, b, 1,
	}
}
