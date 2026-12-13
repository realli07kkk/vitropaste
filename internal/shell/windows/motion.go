package windows

import (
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

// anchorPoints 返回主窗 root 与伴随阴影窗 shadowRoot 对应的物理像素缩放锚点。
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

// dragFrameInterval 根据当前显示器刷新率计算拖拽合帧间隔，防止 1000Hz 高刷鼠标塞满 DWM 提交队列。
func dragFrameInterval(refreshHz uint32) time.Duration {
	if refreshHz < 30 || refreshHz > 480 {
		refreshHz = 60
	}
	// 取约 0.55 倍帧周期作为节流下限，既把 1000Hz 鼠标收敛到显示器节拍，又不引入额外一帧延迟。
	us := int64(550000) / int64(refreshHz)
	d := time.Duration(us) * time.Microsecond
	if d < 2*time.Millisecond {
		return 2 * time.Millisecond
	}
	if d > 10*time.Millisecond {
		return 10 * time.Millisecond
	}
	return d
}
