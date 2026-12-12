//go:build !cgo

package windows

import (
	"os"
	"runtime"
	"testing"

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
