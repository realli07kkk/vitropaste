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

type shadowPadding struct {
	left, top, right, bottom float64
}

func windowShadowPadding(label shell.WindowLabel) shadowPadding {
	if label.FitsContent() {
		return shadowPadding{left: 20, top: 14, right: 20, bottom: 26}
	}
	return shadowPadding{left: 28, top: 22, right: 28, bottom: 38}
}

type scene struct {
	label           shell.WindowLabel
	compositor      *winrt.ICompositor
	hostBackdrop    *winrt.ICompositionBrush
	glassSprite     *winrt.ISpriteVisual
	blurDPI         float32
	shadowDPI       float32
	backdropUsed    bool
	brushSet        bool
	dark            bool
	tint            *winrt.ICompositionColorBrush
	tintBrush       *winrt.ICompositionBrush
	shadowRoot      *winrt.IVisual
	ambientVisual   *winrt.IVisual
	contactVisual   *winrt.IVisual
	ambientDrop     *winrt.IDropShadow
	contactDrop     *winrt.IDropShadow
	maskVisual      *winrt.IVisual
	maskSurface     *winrt.ICompositionVisualSurface
	webTarget       *winrt.IContainerVisual
	web             *winrt.IVisual
	setSize         func(*winrt.IVisual, winrt.Vector2) int32
	setOffset       func(*winrt.IVisual, winrt.Vector3) int32
	setGeometrySize func(*winrt.ICompositionRoundedRectangleGeometry, winrt.Vector2) int32
	setRadius       func(*winrt.ICompositionRoundedRectangleGeometry, winrt.Vector2) int32
	setSurfaceSize  func(*winrt.ICompositionVisualSurface, winrt.Vector2) int32
	setShadowBlur   func(*winrt.IDropShadow, float32) int32
	setShadowOffset func(*winrt.IDropShadow, winrt.Vector3) int32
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
func newScene(c *winrt.ICompositor, hwnd, shadowHwnd win32.HWND, backdrop bool, label shell.WindowLabel) *scene {
	id := syscall.GUID{Data1: 0x29e691fa, Data2: 0x4567, Data3: 0x4dca, Data4: [8]byte{0xb3, 0x19, 0xd0, 0xf2, 0x07, 0xeb, 0x68, 0x07}}
	interop := qi[win32.IUnknown](c, &id)
	target := create[win32.IInspectable]("CreateDesktopWindowTarget", (*interop.LpVtbl)[3], interop, uintptr(hwnd), 0)
	root := create[winrt.IContainerVisual]("CreateContainerVisual", c.Vtbl().CreateContainerVisual, c)
	web := create[winrt.IContainerVisual]("CreateContainerVisual", c.Vtbl().CreateContainerVisual, c)
	sprite := create[winrt.ISpriteVisual]("CreateSpriteVisual", c.Vtbl().CreateSpriteVisual, c)
	tint := create[winrt.ICompositionColorBrush]("Create tint", c.Vtbl().CreateColorBrushWithColor, c, lightFallbackColor)
	s := &scene{
		label:       label,
		compositor:  c,
		glassSprite: sprite,
		tint:        tint,
		tintBrush:   qi[winrt.ICompositionBrush](tint, &winrt.IID_ICompositionBrush),
		webTarget:   web,
		root:        qi[winrt.IVisual](root, &winrt.IID_IVisual),
		glass:       qi[winrt.IVisual](sprite, &winrt.IID_IVisual),
	}
	qi[winrt.ICompositionTarget](target, &winrt.IID_ICompositionTarget).Put_Root(s.root)
	children := root.Get_Children()
	children.InsertAtBottom(s.glass)
	s.web = qi[winrt.IVisual](web, &winrt.IID_IVisual)
	children.InsertAtTop(s.web)
	dpi := float32(win32.GetDpiForWindow(hwnd)) / 96
	if dpi <= 0 {
		dpi = 1
	}
	if backdrop {
		c3 := qi[winrt.ICompositor3](c, &winrt.IID_ICompositor3)
		var host *winrt.ICompositionBackdropBrush
		hr, _, _ := syscall.SyscallN(c3.Vtbl().CreateHostBackdropBrush, ptr(c3), uintptr(unsafe.Pointer(&host)))
		if int32(hr) >= 0 && host != nil {
			com.AddToScope(host)
			s.hostBackdrop = qi[winrt.ICompositionBrush](host, &winrt.IID_ICompositionBrush)
		}
	}
	s.applyBrush(dpi, true)
	c5 := qi[winrt.ICompositor5](c, &winrt.IID_ICompositor5)
	s.geometry = create[winrt.ICompositionRoundedRectangleGeometry]("CreateRoundedRectangleGeometry", c5.Vtbl().CreateRoundedRectangleGeometry, c5)
	c6 := qi[winrt.ICompositor6](c, &winrt.IID_ICompositor6)
	g := qi[winrt.ICompositionGeometry](s.geometry, &winrt.IID_ICompositionGeometry)
	clip := create[winrt.ICompositionGeometricClip]("CreateGeometricClipWithGeometry", c6.Vtbl().CreateGeometricClipWithGeometry, c6, ptr(g))
	clipping := qi[winrt.ICompositionClip](clip, &winrt.IID_ICompositionClip)
	s.glass.Put_Clip(clipping)
	if !label.FitsContent() {
		s.web.Put_Clip(clipping)
	}
	// Vector2/3 与 float32 在 ARM64 使用浮点寄存器，必须按实际签名传值。
	purego.RegisterFunc(&s.setSize, s.root.Vtbl().Put_Size)
	purego.RegisterFunc(&s.setOffset, s.glass.Vtbl().Put_Offset)
	purego.RegisterFunc(&s.setGeometrySize, s.geometry.Vtbl().Put_Size)
	purego.RegisterFunc(&s.setRadius, s.geometry.Vtbl().Put_CornerRadius)
	// 外投影托管在独立的 WS_EX_TRANSPARENT 伴随阴影窗内，保证阴影区 100% 跨进程鼠标穿透。
	if shadowHwnd != 0 {
		if err := checked(func() {
			shadowTarget := create[win32.IInspectable]("CreateDesktopWindowTarget shadow", (*interop.LpVtbl)[3], interop, uintptr(shadowHwnd), 0)
			shadowRoot := create[winrt.IContainerVisual]("CreateContainerVisual shadow", c.Vtbl().CreateContainerVisual, c)
			s.shadowRoot = qi[winrt.IVisual](shadowRoot, &winrt.IID_IVisual)
			qi[winrt.ICompositionTarget](shadowTarget, &winrt.IID_ICompositionTarget).Put_Root(s.shadowRoot)
			shadowChildren := shadowRoot.Get_Children()
			var maskBrush *winrt.ICompositionBrush
			if err := checked(func() {
				shapeVisual := create[winrt.IShapeVisual]("CreateShapeVisual", c5.Vtbl().CreateShapeVisual, c5)
				shape := create[winrt.ICompositionSpriteShape]("CreateSpriteShapeWithGeometry", c5.Vtbl().CreateSpriteShapeWithGeometry, c5, ptr(g))
				white := create[winrt.ICompositionColorBrush]("Create mask fill", c.Vtbl().CreateColorBrushWithColor, c, 0xffffffff)
				whiteBrush := qi[winrt.ICompositionBrush](white, &winrt.IID_ICompositionBrush)
				check("Put_FillBrush", int32(syscallCall2(shape.Vtbl().Put_FillBrush, ptr(shape), ptr(whiteBrush))))
				shapes := shapeVisual.Get_Shapes()
				shapeBase := qi[winrt.ICompositionShape](shape, &winrt.IID_ICompositionShape)
				check("Shapes.Append", int32(syscallCall2(shapes.Vtbl().Append, ptr(shapes), ptr(shapeBase))))
				cws := qi[winrt.ICompositorWithVisualSurface](c, &winrt.IID_ICompositorWithVisualSurface)
				vs := create[winrt.ICompositionVisualSurface]("CreateVisualSurface", cws.Vtbl().CreateVisualSurface, cws)
				maskVis := qi[winrt.IVisual](shapeVisual, &winrt.IID_IVisual)
				check("Put_SourceVisual", int32(syscallCall2(vs.Vtbl().Put_SourceVisual, ptr(vs), ptr(maskVis))))
				surface := qi[winrt.ICompositionSurface](vs, &winrt.IID_ICompositionSurface)
				sb := create[winrt.ICompositionSurfaceBrush]("CreateSurfaceBrushWithSurface", c.Vtbl().CreateSurfaceBrushWithSurface, c, ptr(surface))
				maskBrush = qi[winrt.ICompositionBrush](sb, &winrt.IID_ICompositionBrush)
				s.maskVisual = maskVis
				s.maskSurface = vs
				purego.RegisterFunc(&s.setSurfaceSize, vs.Vtbl().Put_SourceSize)
			}); err != nil {
				slog.Warn("rounded shadow mask unavailable", "error", err)
				s.maskVisual = nil
				s.maskSurface = nil
				maskBrush = nil
			}
			c2 := qi[winrt.ICompositor2](c, &winrt.IID_ICompositor2)
			makeShadow := func(color uintptr) (*winrt.IVisual, *winrt.IDropShadow) {
				sv := create[winrt.ISpriteVisual]("shadow visual", c.Vtbl().CreateSpriteVisual, c)
				vis := qi[winrt.IVisual](sv, &winrt.IID_IVisual)
				shadowChildren.InsertAtBottom(vis)
				drop := create[winrt.IDropShadow]("CreateDropShadow", c2.Vtbl().CreateDropShadow, c2)
				syscall.SyscallN(drop.Vtbl().Put_Color, ptr(drop), color)
				if maskBrush != nil {
					syscall.SyscallN(drop.Vtbl().Put_Mask, ptr(drop), ptr(maskBrush))
				}
				qi[winrt.ISpriteVisual2](sv, &winrt.IID_ISpriteVisual2).Put_Shadow(qi[winrt.ICompositionShadow](drop, &winrt.IID_ICompositionShadow))
				return vis, drop
			}
			// InsertAtBottom 先插 contact 再插 ambient，使最终层级为 ambient（最底）→ contact。
			s.contactVisual, s.contactDrop = makeShadow(lightContactShadow)
			s.ambientVisual, s.ambientDrop = makeShadow(lightAmbientShadow)
			purego.RegisterFunc(&s.setShadowBlur, s.ambientDrop.Vtbl().Put_BlurRadius)
			purego.RegisterFunc(&s.setShadowOffset, s.ambientDrop.Vtbl().Put_Offset)
			s.updateShadowDPI(dpi)
		}); err != nil {
			slog.Warn("companion shadow unavailable", "error", err)
			s.shadowRoot = nil
			s.ambientVisual, s.contactVisual = nil, nil
			s.ambientDrop, s.contactDrop = nil, nil
		}
	}
	return s
}
func syscallCall2(fn, a1, a2 uintptr) uintptr {
	hr, _, _ := syscall.SyscallN(fn, a1, a2)
	return hr
}
func (s *scene) applyBrush(dpi float32, force bool) {
	if dpi <= 0 {
		dpi = 1
	}
	wantBackdrop := s.hostBackdrop != nil && hostBackdropActive()
	if wantBackdrop {
		tintColor := lightTintColor
		if s.dark {
			tintColor = darkTintColor
		}
		syscall.SyscallN(s.tint.Vtbl().Put_Color, ptr(s.tint), tintColor)
		if !s.backdropUsed || !s.brushSet || force || s.blurDPI != dpi {
			if err := checked(func() {
				com.WithScope(func() {
					brush, _ := glassEffect(s.compositor, s.hostBackdrop, dpi, s.dark, s.tint)
					s.glassSprite.Put_Brush(brush)
				})
			}); err != nil {
				slog.Warn("backdrop vibrancy glass unavailable, falling back", "error", err)
				wantBackdrop = false
			} else {
				s.backdropUsed = true
				s.brushSet = true
				s.blurDPI = dpi
			}
		}
	}
	if !wantBackdrop {
		fallbackColor := lightFallbackColor
		if s.dark {
			fallbackColor = darkFallbackColor
		}
		syscall.SyscallN(s.tint.Vtbl().Put_Color, ptr(s.tint), fallbackColor)
		if s.backdropUsed || !s.brushSet {
			s.glassSprite.Put_Brush(s.tintBrush)
			s.backdropUsed = false
			s.brushSet = true
		}
		s.blurDPI = dpi
	}
}
func (s *scene) updateShadowDPI(dpi float32) {
	if s.ambientDrop == nil || s.contactDrop == nil {
		return
	}
	if dpi <= 0 {
		dpi = 1
	}
	ambientBlur, ambientY := float32(26)*dpi, float32(8)*dpi
	contactBlur, contactY := float32(6)*dpi, float32(1.5)*dpi
	if s.label.FitsContent() {
		ambientBlur, ambientY = float32(18)*dpi, float32(5)*dpi
		contactBlur, contactY = float32(4)*dpi, float32(1)*dpi
	}
	s.setShadowBlur(s.ambientDrop, ambientBlur)
	s.setShadowOffset(s.ambientDrop, winrt.Vector3{X: 0, Y: ambientY, Z: 0})
	s.setShadowBlur(s.contactDrop, contactBlur)
	s.setShadowOffset(s.contactDrop, winrt.Vector3{X: 0, Y: contactY, Z: 0})
	s.shadowDPI = dpi
}
func (s *scene) place(r shell.Rect, radius, scale float64) {
	if !r.Valid() {
		s.glass.Put_IsVisible(false)
		if s.ambientVisual != nil {
			s.ambientVisual.Put_IsVisible(false)
		}
		if s.contactVisual != nil {
			s.contactVisual.Put_IsVisible(false)
		}
		return
	}
	dpi := float32(scale)
	if s.blurDPI != dpi {
		s.applyBrush(dpi, false)
	}
	if s.shadowDPI != dpi {
		s.updateShadowDPI(dpi)
	}
	size := winrt.Vector2{X: float32(r.Width * scale), Y: float32(r.Height * scale)}
	rad := float32(radius * scale)
	offset := winrt.Vector3{X: float32(r.X * scale), Y: float32(r.Y * scale), Z: 0}
	s.setGeometrySize(s.geometry, size)
	s.setRadius(s.geometry, winrt.Vector2{X: rad, Y: rad})
	s.setSize(s.glass, size)
	s.setOffset(s.glass, offset)
	s.glass.Put_IsVisible(true)
	if s.ambientVisual == nil || s.contactVisual == nil {
		return
	}
	pad := windowShadowPadding(s.label)
	shadowOffset := winrt.Vector3{
		X: float32((pad.left + r.X) * scale),
		Y: float32((pad.top + r.Y) * scale),
		Z: 0,
	}
	shadowSize := size
	if s.maskVisual != nil && s.maskSurface != nil {
		s.setSize(s.maskVisual, size)
		s.setSurfaceSize(s.maskSurface, size)
	} else {
		inset := min(rad*.25, size.X/2, size.Y/2)
		shadowSize = winrt.Vector2{X: size.X - 2*inset, Y: size.Y - 2*inset}
		shadowOffset = winrt.Vector3{X: shadowOffset.X + inset, Y: shadowOffset.Y + inset, Z: 0}
	}
	for _, vis := range []*winrt.IVisual{s.ambientVisual, s.contactVisual} {
		s.setSize(vis, shadowSize)
		s.setOffset(vis, shadowOffset)
		vis.Put_IsVisible(true)
	}
}
