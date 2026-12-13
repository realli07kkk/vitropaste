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
			for _, vibrancy := range []bool{true, false} {
				err := checked(func() {
					com.WithScope(func() {
						brush := glassEffect(c, source, 1, dark, vibrancy)
						if vibrancy && os.Getenv("VITROPASTE_EDGE_OPTICS") == "1" {
							container := create[winrt.IContainerVisual]("CreateContainerVisual", c.Vtbl().CreateContainerVisual, c)
							s := &scene{compositor: c}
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
					t.Errorf("dark=%t vibrancy=%t: %v", dark, vibrancy, err)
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
