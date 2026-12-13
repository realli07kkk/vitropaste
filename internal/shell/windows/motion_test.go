package windows

import (
	"math"
	"testing"
	"time"

	"github.com/realli07kkk/vitropaste/internal/shell"
)

func TestMotionSpec(t *testing.T) {
	enter := motionSpec(shell.Clipboard, true, false, 1.5)
	if enter.duration != 150*time.Millisecond || enter.fromOpacity != 0 || enter.toOpacity != 1 {
		t.Fatalf("unexpected clipboard enter spec: %+v", enter)
	}
	if !enter.transform || enter.fromOffsetY != 12 {
		t.Fatalf("expected scaled enter offset 12, got %+v", enter)
	}

	fastExit := motionSpec(shell.Clipboard, false, true, 1.5)
	if fastExit.duration != 60*time.Millisecond || fastExit.transform || fastExit.toOpacity != 0 {
		t.Fatalf("paste exit must be fast opacity-only fade: %+v", fastExit)
	}

	menuEnter := motionSpec(shell.ContextMenu, true, false, 2)
	if menuEnter.duration >= enter.duration || menuEnter.fromOffsetY != 8 {
		t.Fatalf("unexpected menu enter spec: %+v", menuEnter)
	}
}

func TestAnchorPointsAlignShadowWithMain(t *testing.T) {
	rect := shell.Rect{X: 0, Y: 0, Width: 966, Height: 595}
	scale := 1.5
	mx, my, sx, sy := anchorPoints(rect, scale, shell.Clipboard, false, 0, 0)
	pad := windowShadowPadding(shell.Clipboard)
	if math.Abs(float64(mx)-966*scale/2) > 0.01 || math.Abs(float64(my)-595*scale/2) > 0.01 {
		t.Fatalf("unexpected center anchor: (%v, %v)", mx, my)
	}
	if math.Abs(float64(sx-mx)-pad.left*scale) > 0.01 || math.Abs(float64(sy-my)-pad.top*scale) > 0.01 {
		t.Fatalf("shadow anchor drifted from main window: main=(%v,%v) shadow=(%v,%v)", mx, my, sx, sy)
	}

	// followCursor 锚点超界时需钳位在面板边界内，且阴影窗仍精确同步偏移。
	cmx, cmy, csx, csy := anchorPoints(rect, 2, shell.Clipboard, true, -50, 900)
	if cmx != 0 || cmy != float32(rect.Height*2) {
		t.Fatalf("cursor anchor not clamped: (%v, %v)", cmx, cmy)
	}
	if math.Abs(float64(csx-cmx)-pad.left*2) > 0.01 || math.Abs(float64(csy-cmy)-pad.top*2) > 0.01 {
		t.Fatalf("clamped shadow anchor drifted: main=(%v,%v) shadow=(%v,%v)", cmx, cmy, csx, csy)
	}

	// FitsContent 浮窗以面板左上角为锚点。
	mRect := shell.Rect{X: 4, Y: 6, Width: 240, Height: 300}
	mmx, mmy, msx, msy := anchorPoints(mRect, 1.25, shell.ContextMenu, false, 0, 0)
	mPad := windowShadowPadding(shell.ContextMenu)
	if math.Abs(float64(mmx)-4*1.25) > 0.01 || math.Abs(float64(mmy)-6*1.25) > 0.01 {
		t.Fatalf("unexpected menu anchor: (%v, %v)", mmx, mmy)
	}
	if math.Abs(float64(msx-mmx)-mPad.left*1.25) > 0.01 || math.Abs(float64(msy-mmy)-mPad.top*1.25) > 0.01 {
		t.Fatalf("menu shadow anchor drifted: main=(%v,%v) shadow=(%v,%v)", mmx, mmy, msx, msy)
	}
}

func TestShadowMaskMetrics(t *testing.T) {
	for _, scale := range []float64{1, 1.25, 1.5, 2} {
		size, inset, corner := shadowMaskMetrics(shell.PanelRadius, scale)
		if inset < corner+2 {
			t.Fatalf("scale=%v: inset %v too small for corner %v", scale, inset, corner)
		}
		if size < inset*2+4 {
			t.Fatalf("scale=%v: mask size %v leaves insufficient stretchable center for inset %v", scale, size, inset)
		}
	}
}

func TestDragFrameInterval(t *testing.T) {
	if got := dragFrameInterval(60); got < 8*time.Millisecond || got > 10*time.Millisecond {
		t.Fatalf("60Hz interval out of range: %v", got)
	}
	if got := dragFrameInterval(120); got < 4*time.Millisecond || got > 5*time.Millisecond {
		t.Fatalf("120Hz interval out of range: %v", got)
	}
	if got := dragFrameInterval(240); got < 2*time.Millisecond || got > 3*time.Millisecond {
		t.Fatalf("240Hz interval out of range: %v", got)
	}
	if got := dragFrameInterval(0); got != dragFrameInterval(60) {
		t.Fatalf("zero refresh rate should fall back to 60Hz, got %v", got)
	}
}
