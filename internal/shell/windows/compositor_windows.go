//go:build !cgo

package windows

import (
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"syscall"
	"time"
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
	label           shell.WindowLabel
	hwnd            win32.HWND
	compositor      *winrt.ICompositor
	glassSprite     *winrt.ISpriteVisual
	tintVisual      *winrt.IVisual
	blurDPI         float32
	shadowDPI       float32
	material        string
	policy          string
	materialChanged func()
	retry           backdropRetry
	edges           *glassEdges
	motion          *sceneMotion
	inSizeMove      bool
	look            glassLook
	tint            *winrt.ICompositionColorBrush
	shadowRoot      *winrt.IVisual
	ambientVisual   *winrt.IVisual
	contactVisual   *winrt.IVisual
	ambientDrop     *winrt.IDropShadow
	contactDrop     *winrt.IDropShadow
	maskVisual      *winrt.IVisual
	maskSurface     *winrt.ICompositionVisualSurface
	maskGeometry    *winrt.ICompositionRoundedRectangleGeometry
	maskBase        *winrt.ICompositionBrush
	maskNineGrid    *winrt.ICompositionNineGridBrush
	maskSetInset    func(*winrt.ICompositionNineGridBrush, float32) int32
	maskCorner      float32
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
	panel           *winrt.IVisual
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
func newScene(c *winrt.ICompositor, hwnd, shadowHwnd win32.HWND, label shell.WindowLabel) *scene {
	id := syscall.GUID{Data1: 0x29e691fa, Data2: 0x4567, Data3: 0x4dca, Data4: [8]byte{0xb3, 0x19, 0xd0, 0xf2, 0x07, 0xeb, 0x68, 0x07}}
	interop := qi[win32.IUnknown](c, &id)
	target := create[win32.IInspectable]("CreateDesktopWindowTarget", (*interop.LpVtbl)[3], interop, uintptr(hwnd), 0)
	root := create[winrt.IContainerVisual]("CreateContainerVisual", c.Vtbl().CreateContainerVisual, c)
	web := create[winrt.IContainerVisual]("CreateContainerVisual", c.Vtbl().CreateContainerVisual, c)
	sprite := create[winrt.ISpriteVisual]("CreateSpriteVisual", c.Vtbl().CreateSpriteVisual, c)
	wash := create[winrt.ISpriteVisual]("Create tint visual", c.Vtbl().CreateSpriteVisual, c)
	tint := create[winrt.ICompositionColorBrush]("Create tint", c.Vtbl().CreateColorBrushWithColor, c, lightFallbackColor)
	tintBrush := qi[winrt.ICompositionBrush](tint, &winrt.IID_ICompositionBrush)
	check("Put_Brush tint visual", int32(syscallCall2(wash.Vtbl().Put_Brush, ptr(wash), ptr(tintBrush))))
	s := &scene{
		label:       label,
		hwnd:        hwnd,
		compositor:  c,
		glassSprite: sprite,
		tint:        tint,
		tintVisual:  qi[winrt.IVisual](wash, &winrt.IID_IVisual),
		webTarget:   web,
		root:        qi[winrt.IVisual](root, &winrt.IID_IVisual),
		glass:       qi[winrt.IVisual](sprite, &winrt.IID_IVisual),
	}
	qi[winrt.ICompositionTarget](target, &winrt.IID_ICompositionTarget).Put_Root(s.root)
	children := root.Get_Children()
	// 只变换玻璃和阴影。WebView 的视觉坐标始终与 SendMouseInput 的客户区坐标一致。
	panel := create[winrt.IContainerVisual]("Create backdrop container", c.Vtbl().CreateContainerVisual, c)
	s.panel = qi[winrt.IVisual](panel, &winrt.IID_IVisual)
	panel.Get_Children().InsertAtBottom(s.glass)
	children.InsertAtBottom(s.panel)
	// 着色放在背景的子视觉上，跟随同一圆角裁切，WebView 和文字不参与混色。
	layers := qi[winrt.IContainerVisual](sprite, &winrt.IID_IContainerVisual).Get_Children()
	if label == shell.Clipboard && os.Getenv("VITROPASTE_EDGE_OPTICS") == "1" {
		s.initEdges(layers)
	}
	layers.InsertAtTop(s.tintVisual)
	s.web = qi[winrt.IVisual](web, &winrt.IID_IVisual)
	children.InsertAtTop(s.web)
	dpi := float32(win32.GetDpiForWindow(hwnd)) / 96
	if dpi <= 0 {
		dpi = 1
	}
	// 主窗口先于会话创建，等设置可用时再绑定首次笔刷。
	s.blurDPI = dpi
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
			c2 := qi[winrt.ICompositor2](c, &winrt.IID_ICompositor2)
			var maskBrush *winrt.ICompositionBrush
			if err := checked(func() {
				shapeVisual := create[winrt.IShapeVisual]("CreateShapeVisual", c5.Vtbl().CreateShapeVisual, c5)
				maskGeom := create[winrt.ICompositionRoundedRectangleGeometry]("CreateRoundedRectangleGeometry mask", c5.Vtbl().CreateRoundedRectangleGeometry, c5)
				maskGeomBase := qi[winrt.ICompositionGeometry](maskGeom, &winrt.IID_ICompositionGeometry)
				shape := create[winrt.ICompositionSpriteShape]("CreateSpriteShapeWithGeometry", c5.Vtbl().CreateSpriteShapeWithGeometry, c5, ptr(maskGeomBase))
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
				surfaceBrush := qi[winrt.ICompositionBrush](sb, &winrt.IID_ICompositionBrush)
				// 源蒙版保持实心以生成连续的边缘投影，中心在模糊后由伴随窗裁掉。
				if err := checked(func() {
					check("Put_Stretch mask", int32(syscallCall2(sb.Vtbl().Put_Stretch, ptr(sb), uintptr(winrt.CompositionStretch_Fill))))
					ng := create[winrt.ICompositionNineGridBrush]("CreateNineGridBrush mask", c2.Vtbl().CreateNineGridBrush, c2)
					check("Put_IsCenterHollow mask", int32(syscallCall2(ng.Vtbl().Put_IsCenterHollow, ptr(ng), 0)))
					check("Put_Source mask", int32(syscallCall2(ng.Vtbl().Put_Source, ptr(ng), ptr(surfaceBrush))))
					s.maskNineGrid = ng
					s.maskGeometry = maskGeom
					purego.RegisterFunc(&s.maskSetInset, ng.Vtbl().SetInsets)
					maskBrush = qi[winrt.ICompositionBrush](ng, &winrt.IID_ICompositionBrush)
				}); err != nil {
					slog.Warn("nine-grid shadow mask unavailable, falling back", "error", err)
					s.maskNineGrid = nil
					s.maskGeometry = maskGeom
					maskBrush = surfaceBrush
				}
				s.maskBase = surfaceBrush
				s.maskVisual = maskVis
				s.maskSurface = vs
				purego.RegisterFunc(&s.setSurfaceSize, vs.Vtbl().Put_SourceSize)
			}); err != nil {
				slog.Warn("rounded shadow mask unavailable", "error", err)
				s.maskVisual = nil
				s.maskSurface = nil
				s.maskGeometry = nil
				s.maskNineGrid = nil
				maskBrush = nil
			}
			makeShadow := func(color uintptr) (*winrt.IVisual, *winrt.IDropShadow) {
				sv := create[winrt.ISpriteVisual]("shadow visual", c.Vtbl().CreateSpriteVisual, c)
				vis := qi[winrt.IVisual](sv, &winrt.IID_IVisual)
				shadowChildren.InsertAtBottom(vis)
				drop := create[winrt.IDropShadow]("CreateDropShadow", c2.Vtbl().CreateDropShadow, c2)
				syscall.SyscallN(drop.Vtbl().Put_Color, ptr(drop), color)
				qi[winrt.ISpriteVisual2](sv, &winrt.IID_ISpriteVisual2).Put_Shadow(qi[winrt.ICompositionShadow](drop, &winrt.IID_ICompositionShadow))
				return vis, drop
			}
			// InsertAtBottom 先插 contact 再插 ambient，使最终层级为 ambient（最底）→ contact。
			s.contactVisual, s.contactDrop = makeShadow(lightContactShadow)
			s.ambientVisual, s.ambientDrop = makeShadow(lightAmbientShadow)
			if maskBrush != nil && !s.bindMask(maskBrush) {
				s.fallbackMask()
			}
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
	s.initMotion()
	return s
}
func syscallCall2(fn, a1, a2 uintptr) uintptr {
	hr, _, _ := syscall.SyscallN(fn, a1, a2)
	return hr
}

var dwmSetWindowAttribute = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")

func (s *scene) paintTint(color uintptr) {
	check("Put_Color backdrop tint", int32(syscallCall2(s.tint.Vtbl().Put_Color, ptr(s.tint), color)))
}

func (s *scene) paintBackdrop(brush *winrt.ICompositionBrush, mode string) {
	s.paintTint(s.look.color(mode))
	check("Put_Brush backdrop", int32(syscallCall2(s.glassSprite.Vtbl().Put_Brush, ptr(s.glassSprite), ptr(brush))))
}

func (s *scene) attachLiveBackdrop(dpi float32) string {
	const useHostBackdropBrush = 17 // DWMWA_USE_HOSTBACKDROPBRUSH
	enabled := int32(1)
	hr, _, _ := dwmSetWindowAttribute.Call(uintptr(s.hwnd), useHostBackdropBrush, ptr(&enabled), unsafe.Sizeof(enabled))
	check("DWMWA_USE_HOSTBACKDROPBRUSH", int32(hr))
	c3 := qi[winrt.ICompositor3](s.compositor, &winrt.IID_ICompositor3)
	host := create[winrt.ICompositionBackdropBrush]("CreateHostBackdropBrush", c3.Vtbl().CreateHostBackdropBrush, c3)
	source := qi[winrt.ICompositionBrush](host, &winrt.IID_ICompositionBrush)

	err := checked(func() {
		brush := glassEffect(s.compositor, source, s.look.effect(dpi, true))
		s.paintBackdrop(brush, materialVibrancy)
		s.updateEdges(brush, dpi)
	})
	if err == nil {
		return materialVibrancy
	}
	slog.Warn("backdrop vibrancy unavailable", "window", s.label, "error", err)
	s.paintBackdrop(glassEffect(s.compositor, source, s.look.effect(dpi, false)), materialBlur)
	return materialBlur
}

func (s *scene) applyBrush(dpi float32, force bool) {
	s.refreshBrush(dpi, force, false)
}
func (s *scene) refreshBrush(dpi float32, force, show bool) {
	if s.look.style == "" {
		return
	}
	if dpi <= 0 {
		dpi = 1
	}
	// 正常重显且已绑定完整实时材质、DPI 未变、会话形态未变时，跳过注册表查询与材质重建。
	if show && !force && dpi == s.blurDPI && s.material == materialVibrancy && isRemoteSession() == (s.policy == "remote-session") {
		return
	}
	policy := backdropPolicy()
	now := time.Now()
	reset := force || dpi != s.blurDPI || policy != s.policy
	if reset {
		s.retry.reset()
	} else if !show || !s.retry.allow(now, s.material, policy) {
		return
	}
	mode := materialSolid
	if policy == "" {
		err := checked(func() {
			com.WithScope(func() {
				mode = s.attachLiveBackdrop(dpi)
			})
		})
		if err != nil {
			slog.Warn("live backdrop unavailable", "window", s.label, "error", err)
		}
	}
	if mode == materialSolid {
		if err := checked(func() { s.paintBackdrop(nil, materialSolid) }); err != nil {
			slog.Error("cannot apply solid backdrop", "window", s.label, "error", err)
			mode = ""
		}
	}
	if mode != materialVibrancy {
		s.updateEdges(nil, dpi)
	}
	s.retry.finish(now, mode, policy)
	s.material, s.policy, s.blurDPI = mode, policy, dpi
	slog.Info("window backdrop", "window", s.label, "mode", mode, "style", s.look.style, "policy", policy, "dark", s.look.dark, "scale", dpi, "retry", s.retry.attempts)
	// 多种样式共享 vibrancy，模式不变时也要通知 WebView 切换配色。
	if s.materialChanged != nil {
		s.materialChanged()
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
func (s *scene) bindMask(brush *winrt.ICompositionBrush) bool {
	for _, drop := range []*winrt.IDropShadow{s.contactDrop, s.ambientDrop} {
		if hr := int32(syscallCall2(drop.Vtbl().Put_Mask, ptr(drop), ptr(brush))); hr < 0 {
			slog.Warn("shadow mask rejected", "window", s.label, "error", hresultError{"Put_Mask", hr})
			return false
		}
	}
	return true
}

// 两层投影必须一起降级，不能保留半成功的九宫格绑定。
func (s *scene) fallbackMask() {
	if s.maskNineGrid != nil {
		s.maskNineGrid = nil
		if s.bindMask(s.maskBase) {
			return
		}
	}
	s.bindMask(nil)
	s.maskVisual, s.maskSurface, s.maskGeometry, s.maskBase = nil, nil, nil, nil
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
	s.setSize(s.tintVisual, size)
	if s.edges != nil {
		for _, v := range s.edges.visuals {
			s.setSize(v, size)
		}
	}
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
	if s.maskNineGrid != nil && s.maskCorner != rad {
		msize, inset, corner := shadowMaskMetrics(radius, scale)
		dim := winrt.Vector2{X: msize, Y: msize}
		if err := checked(func() {
			check("mask geometry", s.setGeometrySize(s.maskGeometry, dim))
			check("mask corner", s.setRadius(s.maskGeometry, winrt.Vector2{X: corner, Y: corner}))
			check("mask size", s.setSize(s.maskVisual, dim))
			check("mask surface", s.setSurfaceSize(s.maskSurface, dim))
			check("SetInsets", s.maskSetInset(s.maskNineGrid, inset))
		}); err != nil {
			slog.Warn("nine-grid mask failed", "window", s.label, "error", err)
			s.fallbackMask()
		} else {
			s.maskCorner = rad
		}
	}
	if s.maskNineGrid == nil && s.maskVisual != nil {
		if s.setGeometrySize(s.maskGeometry, size) < 0 || s.setRadius(s.maskGeometry, winrt.Vector2{X: rad, Y: rad}) < 0 ||
			s.setSize(s.maskVisual, size) < 0 || s.setSurfaceSize(s.maskSurface, size) < 0 {
			s.fallbackMask()
		}
	}
	if s.maskVisual == nil {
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

func (s *scene) setSizeMove(active bool) {
	if s == nil || s.inSizeMove == active {
		return
	}
	s.inSizeMove = active
	if s.edges != nil && s.edges.bound {
		for _, v := range s.edges.visuals {
			v.Put_IsVisible(!active)
		}
	}
}
