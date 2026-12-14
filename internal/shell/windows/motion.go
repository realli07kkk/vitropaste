package windows

import (
	"image"
	"math"
	"time"

	"github.com/realli07kkk/vitropaste/internal/shell"
)

type shadowPadding struct {
	left, top, right, bottom float64
}

func windowShadowPadding(label shell.WindowLabel) shadowPadding {
	if label.FitsContent() {
		return shadowPadding{left: 20, top: 14, right: 20, bottom: 26}
	}
	return shadowPadding{left: 28, top: 22, right: 28, bottom: 38}
}

// frame 相对主窗口，cutout 相对伴随阴影窗，均为物理像素。
type shadowLayout struct {
	frame, cutout image.Rectangle
	diameter      int
}

func windowShadowLayout(label shell.WindowLabel, r shell.Rect, scale float64, width, height int32) shadowLayout {
	pad := windowShadowPadding(label)
	px := func(v float64) int { return int(math.Round(v * scale)) }
	frame := image.Rect(-px(pad.left), -px(pad.top), int(width)+px(pad.right), int(height)+px(pad.bottom))
	// 缩放时使用原生窗口即将生效的尺寸，避免上一帧的玻璃尺寸留下暗边。
	glass := image.Rect(0, 0, int(width), int(height))
	diameter := px(2 * shell.PanelRadius)
	if label.FitsContent() {
		// 浮层只覆盖宿主的一部分。按两端向外取整，包含亚像素边缘。
		glass = image.Rect(int(math.Floor(r.X*scale)), int(math.Floor(r.Y*scale)),
			int(math.Ceil((r.X+r.Width)*scale)), int(math.Ceil((r.Y+r.Height)*scale)))
		diameter = px(2 * shell.PreviewRadius)
	}
	return shadowLayout{frame: frame, cutout: glass.Sub(frame.Min), diameter: min(diameter, glass.Dx(), glass.Dy())}
}

type cubicBezier struct {
	x1, y1, x2, y2 float32
}

var (
	// 平滑阻尼缓出（对齐 Spotlight / Fluent 2 临界无过冲弹性体感）。
	enterBezier = cubicBezier{x1: 0.16, y1: 1.0, x2: 0.30, y2: 1.0}
	// 利落加速退场，收尾干净不拖泥带水。
	exitBezier = cubicBezier{x1: 0.40, y1: 0.0, x2: 1.0, y2: 1.0}
)

type motionParams struct {
	duration        time.Duration
	opacityDuration time.Duration
	fromOpacity     float32
	toOpacity       float32
	fromScale       float32
	toScale         float32
	fromOffsetY     float32
	toOffsetY       float32
	bezier          cubicBezier
	transform       bool
}

func motionSpec(label shell.WindowLabel, enter, fast bool, scale float64) motionParams {
	if scale <= 0 {
		scale = 1
	}
	dpi := float32(scale)
	if enter {
		if label.FitsContent() {
			return motionParams{
				duration:        115 * time.Millisecond,
				opacityDuration: 90 * time.Millisecond,
				fromOpacity:     0,
				toOpacity:       1,
				fromScale:       0.95,
				toScale:         1,
				fromOffsetY:     4 * dpi,
				toOffsetY:       0,
				bezier:          enterBezier,
				transform:       true,
			}
		}
		return motionParams{
			duration:        150 * time.Millisecond,
			opacityDuration: 110 * time.Millisecond,
			fromOpacity:     0,
			toOpacity:       1,
			fromScale:       0.968,
			toScale:         1,
			fromOffsetY:     8 * dpi,
			toOffsetY:       0,
			bezier:          enterBezier,
			transform:       true,
		}
	}
	// 粘贴路径优先零延迟恢复目标应用，只做极速纯淡出且不阻塞焦点切换。
	if fast {
		return motionParams{
			duration:        60 * time.Millisecond,
			opacityDuration: 60 * time.Millisecond,
			fromOpacity:     1,
			toOpacity:       0,
			fromScale:       1,
			toScale:         1,
			fromOffsetY:     0,
			toOffsetY:       0,
			bezier:          exitBezier,
			transform:       false,
		}
	}
	if label.FitsContent() {
		return motionParams{
			duration:        85 * time.Millisecond,
			opacityDuration: 80 * time.Millisecond,
			fromOpacity:     1,
			toOpacity:       0,
			fromScale:       1,
			toScale:         0.96,
			fromOffsetY:     0,
			toOffsetY:       3 * dpi,
			bezier:          exitBezier,
			transform:       true,
		}
	}
	return motionParams{
		duration:        95 * time.Millisecond,
		opacityDuration: 90 * time.Millisecond,
		fromOpacity:     1,
		toOpacity:       0,
		fromScale:       1,
		toScale:         0.978,
		fromOffsetY:     0,
		toOffsetY:       4 * dpi,
		bezier:          exitBezier,
		transform:       true,
	}
}

// anchorPoints 返回主窗 panel 与伴随阴影窗 shadowRoot 对应的物理像素缩放锚点。
// 阴影窗四边外扩非对称，其锚点必须加上 (left, top) 外扩量以保证主玻璃与阴影缩放完全重合。
func anchorPoints(rect shell.Rect, scale float64, label shell.WindowLabel, cursorAnchor bool, cursorRelX, cursorRelY float64) (mainX, mainY, shadowX, shadowY float32) {
	if scale <= 0 {
		scale = 1
	}
	var ax, ay float64
	if label.FitsContent() {
		ax = rect.X
		ay = rect.Y
	} else if cursorAnchor {
		ax = clampFloat(cursorRelX, rect.X, rect.X+rect.Width)
		ay = clampFloat(cursorRelY, rect.Y, rect.Y+rect.Height)
	} else {
		ax = rect.X + rect.Width/2
		ay = rect.Y + rect.Height/2
	}
	pad := windowShadowPadding(label)
	mainX = float32(ax * scale)
	mainY = float32(ay * scale)
	shadowX = float32((pad.left + ax) * scale)
	shadowY = float32((pad.top + ay) * scale)
	return mainX, mainY, shadowX, shadowY
}

func clampFloat(v, lo, hi float64) float64 {
	if hi < lo {
		return lo
	}
	return math.Max(lo, math.Min(v, hi))
}

// shadowMaskMetrics 返回九宫格圆角阴影蒙版的固定纹理边长、四边内边距与圆角半径（物理像素）。
// 中心至少保留 4px 可拉伸区域，防止 GPU 线性插值把圆角抗锯齿边拉花。
func shadowMaskMetrics(radius, scale float64) (size, inset, corner float32) {
	if scale <= 0 {
		scale = 1
	}
	if radius < 1 {
		radius = 1
	}
	corner = float32(radius * scale)
	inset = float32(math.Ceil(float64(corner))) + 2
	size = inset*2 + 4
	return size, inset, corner
}

// dragFrameInterval 是合成时钟不可用时使用的完整帧周期。
func dragFrameInterval(refreshHz uint32) time.Duration {
	if refreshHz < 30 || refreshHz > 480 {
		refreshHz = 60
	}
	return time.Second / time.Duration(refreshHz)
}
