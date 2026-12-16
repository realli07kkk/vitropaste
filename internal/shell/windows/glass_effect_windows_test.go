//go:build !cgo

package windows

import (
	"os"
	"runtime"
	"testing"

	"github.com/ebitengine/purego"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/zzl/go-com/com"
	"github.com/zzl/go-win32api/v2/win32"
	"github.com/zzl/go-winrtapi/winrt"
)

// 只读回隐藏测试窗的实际区域，验证 GDI 差集的方向、圆角和重复设置。
func TestShadowWindowRegion(t *testing.T) {
	if os.Getenv("VITROPASTE_NATIVE_TEST") != "1" {
		t.Skip("需要 Windows 桌面会话和 VITROPASTE_NATIVE_TEST=1")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	inst, _ := win32.GetModuleHandle(nil)
	hwnd, err := win32.CreateWindowEx(shadowWindowStyle, win32.StrToPwstr("STATIC"), nil,
		win32.WS_POPUP, 0, 0, 1022, 655, 0, 0, inst, nil)
	if hwnd == 0 {
		t.Fatalf("create shadow window: %v", err)
	}
	defer win32.DestroyWindow(hwnd)
	region := win32.CreateRectRgn(0, 0, 0, 0)
	if region == 0 {
		t.Fatal("create test region")
	}
	defer win32.DeleteObject(region)
	for _, layout := range []shadowLayout{
		windowShadowLayout(shell.Clipboard, shell.Rect{Width: 966, Height: 595}, 1, 966, 595),
		windowShadowLayout(shell.ContextMenu, shell.Rect{X: 4, Y: 6, Width: 160, Height: 72}, 1.25, 300, 438),
	} {
		if !layout.clip(hwnd) || win32.GetWindowRgn(hwnd, region) != win32.COMPLEXREGION {
			t.Fatalf("missing outer shadow region: %+v", layout)
		}
		r := layout.cutout
		cx, cy := (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2
		for _, p := range []struct {
			x, y    int
			visible bool
		}{
			{cx, cy, false}, {r.Min.X, cy, false}, {cx, r.Min.Y, false},
			{r.Max.X - 1, cy, false}, {cx, r.Max.Y - 1, false},
			{r.Min.X, r.Min.Y, true}, {cx, r.Min.Y - 1, true},
			{r.Max.X, cy, true}, {cx, r.Max.Y, true},
		} {
			if got := win32.PtInRegion(region, int32(p.x), int32(p.y)) != 0; got != p.visible {
				t.Errorf("shadow visible at (%d,%d) = %v, want %v (glass %v)", p.x, p.y, got, p.visible, r)
			}
		}
	}
}

// 用真实效果工厂验证参数。固定颜色作为输入即可复现 E_INVALIDARG，无需读取用户桌面。
func TestGlassEffectFactory(t *testing.T) {
	if os.Getenv("VITROPASTE_NATIVE_TEST") != "1" {
		t.Skip("需要 Windows 桌面会话和 VITROPASTE_NATIVE_TEST=1")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr := win32.RoInitialize(win32.RO_INIT_SINGLETHREADED); hr < 0 {
		t.Fatal(hresultError{"RoInitialize", int32(hr)})
	}
	defer win32.RoUninitialize()
	com.InitializeContext()
	defer com.UninitializeContext()
	scope := com.NewScope()
	defer scope.Leave()
	if err := checked(func() {
		dispatcher()
		c := compositor()
		testMotion(t, c)
		color := create[winrt.ICompositionColorBrush]("Create test color", c.Vtbl().CreateColorBrushWithColor, c, 0xffffffff)
		source := qi[winrt.ICompositionBrush](color, &winrt.IID_ICompositionBrush)
		for _, dark := range []bool{false, true} {
			for _, style := range []string{"regular", "clear", "frosted", ""} {
				look := glassLook{style: style, dark: dark}
				err := checked(func() {
					com.WithScope(func() {
						brush := glassEffect(c, source, look.effect(1, style != ""))
						if (style == "regular" || style == "clear") && os.Getenv("VITROPASTE_EDGE_OPTICS") == "1" {
							container := create[winrt.IContainerVisual]("CreateContainerVisual", c.Vtbl().CreateContainerVisual, c)
							s := &scene{compositor: c, look: look, material: materialVibrancy}
							s.initEdges(container.Get_Children())
							if s.edges == nil {
								t.Error("edge initialization failed")
								return
							}
							for _, dpi := range []float32{1, 1.25, 1.5, 2} {
								s.updateEdges(brush, dpi)
								for _, v := range s.edges.visuals {
									if !v.Get_IsVisible() {
										t.Errorf("edge binding failed at %v", dpi)
									}
								}
							}
							s.look.style = "frosted"
							s.updateEdges(brush, 1)
							s.setSizeMove(true)
							s.setSizeMove(false)
							for _, v := range s.edges.visuals {
								if v.Get_IsVisible() {
									t.Error("frosted glass restored an optical edge after moving")
								}
							}
							s.look = look
							s.updateEdges(brush, 1)
							s.updateEdges(nil, 1)
							for _, v := range s.edges.visuals {
								if v.Get_IsVisible() {
									t.Error("fallback left visible edge")
								}
							}
						}
					})
				})
				if err != nil {
					t.Errorf("dark=%t style=%q: %v", dark, style, err)
				}
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
}

// 沿用上面的 STA 和 dispatcher，验证两棵视觉树可复用关键帧，以及反向、快速退场和 DPI 切换。
func testMotion(t *testing.T, c *winrt.ICompositor) {
	t.Helper()
	visual := func() *winrt.IVisual {
		container := create[winrt.IContainerVisual]("Create test visual", c.Vtbl().CreateContainerVisual, c)
		return qi[winrt.IVisual](container, &winrt.IID_IVisual)
	}
	s := &scene{compositor: c, label: shell.Clipboard, root: visual(), panel: visual(), shadowRoot: visual()}
	purego.RegisterFunc(&s.setOffset, s.root.Vtbl().Put_Offset)
	s.initMotion()
	if s.motion == nil {
		t.Error("motion initialization failed")
		return
	}
	defer s.motion.clearCache()
	s.setRestState(0)
	rect := shell.Rect{Width: 966, Height: 595}
	for _, dpi := range []float64{1, 1.5, 2, 1} {
		s.playEnter(rect, dpi, true, 2, 3, false)
		key := animationKey{motionSpec(s.label, true, false, dpi), false, "Opacity"}
		first := s.motion.animations[key]
		if first == nil || len(s.motion.animations) != 3 {
			t.Errorf("unexpected initial keyframes at DPI %g", dpi)
		}
		s.playEnter(rect, dpi, true, 2, 3, false)
		if first != s.motion.animations[key] {
			t.Error("identical enter did not reuse the animation")
		}
		for _, fast := range []bool{false, true} {
			if _, ok := s.playExit(dpi, fast, func() {}); !ok {
				t.Errorf("exit failed at DPI %g, fast=%t", dpi, fast)
			}
			s.playEnter(rect, dpi, false, 0, 0, true)
		}
		s.setRestState(1)
	}
}
