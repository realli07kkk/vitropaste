package windows

import (
	"image"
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

func TestShadowExcludesPanelDuringResize(t *testing.T) {
	// WM_WINDOWPOSCHANGING 先于 WM_SIZE，此时玻璃记录的尺寸仍是旧值。
	old := shell.Rect{Width: 420, Height: 320}
	for _, tc := range []struct {
		scale    float64
		w, h     int32
		frame    image.Rectangle
		cutout   image.Rectangle
		diameter int
	}{
		{1, 966, 595, image.Rect(-28, -22, 994, 633), image.Rect(28, 22, 994, 617), 44},
		{1.25, 1208, 744, image.Rect(-35, -28, 1243, 792), image.Rect(35, 28, 1243, 772), 55},
		{1.5, 1449, 893, image.Rect(-42, -33, 1491, 950), image.Rect(42, 33, 1491, 926), 66},
		{2, 1932, 1190, image.Rect(-56, -44, 1988, 1266), image.Rect(56, 44, 1988, 1234), 88},
	} {
		got := windowShadowLayout(shell.Clipboard, old, tc.scale, tc.w, tc.h)
		if got.frame != tc.frame || got.cutout != tc.cutout || got.diameter != tc.diameter {
			t.Errorf("scale=%g: shadow frame=%v cutout=%v diameter=%d, want %v %v %d",
				tc.scale, got.frame, got.cutout, got.diameter, tc.frame, tc.cutout, tc.diameter)
		}
	}
}

func TestShadowTracksFloatingGlass(t *testing.T) {
	r := shell.Rect{X: 4.5, Y: 6.25, Width: 199.75, Height: 83.75}
	for _, label := range []shell.WindowLabel{shell.Preview, shell.ContextMenu, shell.ContextSubmenu} {
		got := windowShadowLayout(label, r, 1.25, 300, 438)
		if got.frame != image.Rect(-25, -18, 325, 471) || got.cutout != image.Rect(30, 25, 281, 131) || got.diameter != 35 {
			t.Errorf("%s: fractional glass cutout = %+v", label, got)
		}
		// 同一个 HWND 内浮层可能只变位置、不改宿主尺寸。
		moved := r
		moved.X += 8
		next := windowShadowLayout(label, moved, 1.25, 300, 438)
		if next.frame != got.frame || next.cutout != got.cutout.Add(image.Pt(10, 0)) {
			t.Errorf("%s: stale cutout after moving glass: %+v", label, next)
		}
	}
}

func TestDragFrameInterval(t *testing.T) {
	for _, hz := range []uint32{30, 60, 120, 144, 240, 480} {
		if got, want := dragFrameInterval(hz), time.Second/time.Duration(hz); got != want {
			t.Fatalf("%d Hz interval %v, want %v", hz, got, want)
		}
	}
	for _, invalid := range []uint32{0, 1, 29, 481, 1000} {
		if dragFrameInterval(invalid) != dragFrameInterval(60) {
			t.Fatalf("invalid rate %d", invalid)
		}
	}
}
