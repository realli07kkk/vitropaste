//go:build !cgo

package darwin

import (
	"strconv"

	"github.com/go-macos/objc"
	"github.com/realli07kkk/vitropaste/internal/core/settings"
	"github.com/realli07kkk/vitropaste/internal/shell"
)

type glassLook struct {
	style string
	dark  bool
	tint  uint8
}

func glassFor(a settings.Appearance, dark bool) glassLook {
	switch a.GlassStyle {
	case "clear":
		return glassLook{"clear", dark, a.ClearGlassTint}
	case "regular":
		return glassLook{"regular", dark, a.RegularGlassTint}
	default:
		// 磨砂沿用旧版 Regular 材质、浅色 6% 着色和深色系统默认着色。
		if dark {
			return glassLook{"frosted", true, 0}
		}
		return glassLook{"frosted", false, 6}
	}
}

func (g glassLook) color() id {
	if g.tint == 0 {
		return 0
	}
	// Clear 会放大近白色中微小的色差。用纯白或纯黑维持中性，避免深色壁纸偏蓝。
	r, green, b := 0.96, 0.97, 0.99
	switch {
	case g.style == "clear" && g.dark:
		r, green, b = 0, 0, 0
	case g.style == "clear":
		r, green, b = 1, 1, 1
	case g.dark:
		r, green, b = 0.07, 0.07, 0.08
	}
	return msg(objc.ClassID("NSColor"), "colorWithSRGBRed:green:blue:alpha:", r, green, b, float64(g.tint)/100)
}

func responds(view id, name string) bool {
	return objc.Send[bool](view, sel("respondsToSelector:"), sel(name))
}

func (w *window) setGlass(g glassLook) {
	if g == w.look {
		return
	}
	if g.style != w.look.style {
		style := 0 // NSGlassEffectViewStyleRegular
		if g.style == "clear" {
			style = 1 // NSGlassEffectViewStyleClear
		}
		msg(w.glass, "setStyle:", style)
		// 两个外观调节接口均非公开 API。分别探测，缺失时沿用系统的聚焦效果。
		// 仅标准玻璃抑制聚焦时的增亮。通透玻璃进入 subdued 状态反而更模糊。
		if responds(w.glass, "set_subduedState:") {
			state := 0
			if g.style == "regular" {
				state = 1
			}
			msg(w.glass, "set_subduedState:", state)
		}
	}
	force := g.style == "clear" || (g.style == "regular" && g.tint > 0)
	if force != w.forcedMain && responds(w.panel, "_setForceMainAppearance:") && responds(w.panel, "_forceMainAppearance") {
		// 只恢复自己设过的覆盖值，不改变面板的键盘焦点。
		if !force || !objc.Send[bool](w.panel, sel("_forceMainAppearance")) {
			msg(w.panel, "_setForceMainAppearance:", force)
			w.forcedMain = force
		}
	}
	msg(w.glass, "setTintColor:", g.color())
	w.look = g
}

// 拖动时仅预览偏好窗口，松手后由常规 settings 消息保存并同步其他窗口。
func (w *window) previewGlassTint(mode, value string) {
	if w.label != shell.Preference || mode != w.look.style || (mode != "regular" && mode != "clear") {
		return
	}
	n, err := strconv.ParseUint(value, 10, 8)
	if err != nil || n > 100 {
		return
	}
	next := w.look
	next.tint = uint8(n)
	w.setGlass(next)
}
