//go:build !cgo

package windows

import (
	"fmt"
	"log/slog"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/zzl/go-com/com"
	"github.com/zzl/go-win32api/v2/win32"
	"github.com/zzl/go-winrtapi/winrt"
	"golang.org/x/sys/windows"
)

type hresultError struct {
	op   string
	code int32
}

func (e hresultError) Error() string { return fmt.Sprintf("%s: HRESULT %#08x", e.op, uint32(e.code)) }
func check(op string, hr int32) {
	if hr < 0 {
		panic(hresultError{op, hr})
	}
}

// 原生 API 初始化链上任一步失败均保留原 HRESULT，并由外层 COM scope 回收已创建的对象。
func checked(f func()) (err error) {
	defer func() {
		if p := recover(); p != nil {
			if e, ok := p.(hresultError); ok {
				err = e
			} else {
				panic(p)
			}
		}
	}()
	f()
	return nil
}
func qi[T any](p win32.IUnknownObject, iid *syscall.GUID) *T {
	var out *T
	check(fmt.Sprintf("QueryInterface %x", iid), int32(p.GetIUnknown().QueryInterface(iid, unsafe.Pointer(&out))))
	com.GetContext().GetCurrentScope().Add(unsafe.Pointer(out))
	return out
}
func ptr[T any](p *T) uintptr { return uintptr(unsafe.Pointer(p)) }
func create[T any](name string, fn uintptr, object win32.IUnknownObject, args ...uintptr) *T {
	var out *T
	var pin runtime.Pinner
	pin.Pin(&out)
	defer pin.Unpin()
	params := append([]uintptr{ptr(object.GetIUnknown())}, args...)
	params = append(params, ptr(&out))
	hr, _, _ := syscall.SyscallN(fn, params...)
	check(name, int32(hr))
	if out == nil {
		panic(hresultError{name, int32(win32.E_POINTER)})
	}
	com.GetContext().GetCurrentScope().Add(unsafe.Pointer(out))
	return out
}

type scene struct {
	edges           []edge
	shadow          *winrt.IVisual
	fallback        bool
	webTarget       *winrt.IContainerVisual
	web             *winrt.IVisual
	setSize         func(*winrt.IVisual, winrt.Vector2) int32
	setOffset       func(*winrt.IVisual, winrt.Vector3) int32
	setGeometrySize func(*winrt.ICompositionRoundedRectangleGeometry, winrt.Vector2) int32
	setRadius       func(*winrt.ICompositionRoundedRectangleGeometry, winrt.Vector2) int32
	tint            *winrt.ICompositionColorBrush
	glass           *winrt.IVisual
	root            *winrt.IVisual
	geometry        *winrt.ICompositionRoundedRectangleGeometry
}

func dispatcher() {
	type options struct{ Size, ThreadType, ApartmentType uint32 }
	opts := options{12, 2, 2}
	var controller *win32.IUnknown
	f := windows.NewLazySystemDLL("CoreMessaging.dll").NewProc("CreateDispatcherQueueController")
	var createQueue func(options, **win32.IUnknown) int32
	purego.RegisterFunc(&createQueue, f.Addr())
	check("CreateDispatcherQueueController", createQueue(opts, &controller))
	com.AddToScope(controller)
}
func compositor() *winrt.ICompositor {
	name := winrt.NewHStr("Windows.UI.Composition.Compositor")
	var instance *win32.IInspectable
	check("RoActivateInstance Compositor", int32(win32.RoActivateInstance(name.Ptr, &instance)))
	defer instance.Release()
	return qi[winrt.ICompositor](instance, &winrt.IID_ICompositor)
}
func newScene(c *winrt.ICompositor, hwnd win32.HWND, backdrop bool, label shell.WindowLabel) *scene {
	id := syscall.GUID{Data1: 0x29e691fa, Data2: 0x4567, Data3: 0x4dca, Data4: [8]byte{0xb3, 0x19, 0xd0, 0xf2, 0x07, 0xeb, 0x68, 0x07}}
	interop := qi[win32.IUnknown](c, &id)
	target := create[win32.IInspectable]("CreateDesktopWindowTarget", (*interop.LpVtbl)[3], interop, uintptr(hwnd), 0)
	root := create[winrt.IContainerVisual]("CreateContainerVisual", c.Vtbl().CreateContainerVisual, c)
	web := create[winrt.IContainerVisual]("CreateContainerVisual", c.Vtbl().CreateContainerVisual, c)
	sprite := create[winrt.ISpriteVisual]("CreateSpriteVisual", c.Vtbl().CreateSpriteVisual, c)
	s := &scene{webTarget: web, root: qi[winrt.IVisual](root, &winrt.IID_IVisual), glass: qi[winrt.IVisual](sprite, &winrt.IID_IVisual)}
	qi[winrt.ICompositionTarget](target, &winrt.IID_ICompositionTarget).Put_Root(s.root)
	children := root.Get_Children()
	children.InsertAtBottom(s.glass)
	s.web = qi[winrt.IVisual](web, &winrt.IID_IVisual)
	children.InsertAtTop(s.web)
	var brush *winrt.ICompositionBrush
	if backdrop {
		c3 := qi[winrt.ICompositor3](c, &winrt.IID_ICompositor3)
		var host *winrt.ICompositionBackdropBrush
		hr, _, _ := syscall.SyscallN(c3.Vtbl().CreateHostBackdropBrush, ptr(c3), uintptr(unsafe.Pointer(&host)))
		if int32(hr) >= 0 && host != nil {
			com.AddToScope(host)
			back := qi[winrt.ICompositionBrush](host, &winrt.IID_ICompositionBrush)
			brush, s.tint = glassEffect(c, back, nil, nil)
			if label == shell.Clipboard || label == shell.Preview {
				if err := checked(func() { s.buildEdges(c, sprite, back, float32(win32.GetDpiForWindow(hwnd))/96) }); err != nil {
					slog.Warn("edge optics unavailable", "error", err)
				}
			}
		}
	}
	if brush == nil {
		s.fallback = true
		s.tint = create[winrt.ICompositionColorBrush]("CreateColorBrushWithColor", c.Vtbl().CreateColorBrushWithColor, c, 0xffffffb0)
		brush = qi[winrt.ICompositionBrush](s.tint, &winrt.IID_ICompositionBrush)
	}
	sprite.Put_Brush(brush)
	c5 := qi[winrt.ICompositor5](c, &winrt.IID_ICompositor5)
	s.geometry = create[winrt.ICompositionRoundedRectangleGeometry]("CreateRoundedRectangleGeometry", c5.Vtbl().CreateRoundedRectangleGeometry, c5)
	c6 := qi[winrt.ICompositor6](c, &winrt.IID_ICompositor6)
	g := qi[winrt.ICompositionGeometry](s.geometry, &winrt.IID_ICompositionGeometry)
	clip := create[winrt.ICompositionGeometricClip]("CreateGeometricClipWithGeometry", c6.Vtbl().CreateGeometricClipWithGeometry, c6, ptr(g))
	clipping := qi[winrt.ICompositionClip](clip, &winrt.IID_ICompositionClip)
	s.glass.Put_Clip(clipping)
	if label != shell.Preview {
		s.web.Put_Clip(clipping)
	}
	shadow := create[winrt.ISpriteVisual]("shadow visual", c.Vtbl().CreateSpriteVisual, c)
	s.shadow = qi[winrt.IVisual](shadow, &winrt.IID_IVisual)
	children.InsertAtBottom(s.shadow)
	c2 := qi[winrt.ICompositor2](c, &winrt.IID_ICompositor2)
	drop := create[winrt.IDropShadow]("CreateDropShadow", c2.Vtbl().CreateDropShadow, c2)
	var setBlur func(*winrt.IDropShadow, float32) int32
	purego.RegisterFunc(&setBlur, drop.Vtbl().Put_BlurRadius)
	setBlur(drop, 6)
	syscall.SyscallN(drop.Vtbl().Put_Color, ptr(drop), 0x00000028)
	qi[winrt.ISpriteVisual2](shadow, &winrt.IID_ISpriteVisual2).Put_Shadow(qi[winrt.ICompositionShadow](drop, &winrt.IID_ICompositionShadow))
	// Vector2/3 在 ARM64 使用浮点寄存器，必须按实际签名传值。
	purego.RegisterFunc(&s.setSize, s.root.Vtbl().Put_Size)
	purego.RegisterFunc(&s.setOffset, s.glass.Vtbl().Put_Offset)
	purego.RegisterFunc(&s.setGeometrySize, s.geometry.Vtbl().Put_Size)
	purego.RegisterFunc(&s.setRadius, s.geometry.Vtbl().Put_CornerRadius)
	return s
}
func (s *scene) place(r shell.Rect, radius, scale float64) {
	if !r.Valid() {
		s.glass.Put_IsVisible(false)
		s.shadow.Put_IsVisible(false)
		return
	}
	size := winrt.Vector2{X: float32(r.Width * scale), Y: float32(r.Height * scale)}
	rad := float32(radius * scale)
	s.setGeometrySize(s.geometry, size)
	s.setRadius(s.geometry, winrt.Vector2{X: rad, Y: rad})
	s.setSize(s.glass, size)
	s.setOffset(s.glass, winrt.Vector3{X: float32(r.X * scale), Y: float32(r.Y * scale)})
	s.glass.Put_IsVisible(true)
	inset := min(rad*.30, size.X/2, size.Y/2)
	s.setSize(s.shadow, winrt.Vector2{X: size.X - 2*inset, Y: size.Y - 2*inset})
	s.setOffset(s.shadow, winrt.Vector3{X: float32(r.X*scale) + inset, Y: float32(r.Y*scale) + inset + 2})
	s.shadow.Put_IsVisible(true)
	band := min(float32(14*scale), size.X/2, size.Y/2)
	for _, e := range s.edges {
		x, w := edgeSpan(e.dx, size.X, band)
		y, h := edgeSpan(e.dy, size.Y, band)
		s.setSize(e.visual, winrt.Vector2{X: w, Y: h})
		s.setOffset(e.visual, winrt.Vector3{X: x, Y: y})
	}
}

// 八块局部仿射采样覆盖四边和四角。在靠中心的边界采样偏移归零，中心仅保留原生材质。
type edge struct {
	dx, dy int
	visual *winrt.IVisual
}

func edgeSpan(side int, extent, band float32) (float32, float32) {
	switch side {
	case -1:
		return 0, band
	case 1:
		return extent - band, band
	default:
		return band, extent - 2*band
	}
}
func (s *scene) buildEdges(c *winrt.ICompositor, parent *winrt.ISpriteVisual, host *winrt.ICompositionBrush, dpi float32) {
	children := qi[winrt.IContainerVisual](parent, &winrt.IID_IContainerVisual).Get_Children()
	var patches []edge
	for y := -1; y <= 1; y++ {
		for x := -1; x <= 1; x++ {
			if x == 0 && y == 0 {
				continue
			}
			m := [6]float32{1, 0, 0, 1, 0, 0}
			if x != 0 {
				m[0] = 1.20
			}
			if x < 0 {
				m[4] = -2.8 * dpi
			}
			if y != 0 {
				m[3] = 1.20
			}
			if y < 0 {
				m[5] = -2.8 * dpi
			}
			surface := create[winrt.ISpriteVisual]("edge visual", c.Vtbl().CreateSpriteVisual, c)
			brush, _ := glassEffect(c, host, &m, s.tint)
			surface.Put_Brush(brush)
			patches = append(patches, edge{x, y, qi[winrt.IVisual](surface, &winrt.IID_IVisual)})
		}
	}
	for _, patch := range patches {
		children.InsertAtTop(patch.visual)
	}
	s.edges = patches
}
