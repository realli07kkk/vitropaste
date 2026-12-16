//go:build !cgo

package windows

import (
	"log/slog"
	"runtime"
	"sync"
	"sync/atomic"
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

const (
	dwmwaTransitionsForceDisabled = 3
	dwmwaUseImmersiveDarkModeOld  = 19
	dwmwaUseImmersiveDarkMode     = 20
)

var waitForCompositorClock = windows.NewLazySystemDLL("dcomp.dll").NewProc("DCompositionWaitForCompositorClock")

// 仅由窗口线程以外的一次性等待任务调用。旧系统、关屏、超时均按剩余帧时间降级。
func waitForDragFrame(deadline time.Time, interval time.Duration) {
	if waitForCompositorClock.Find() == nil {
		timeout := uintptr((interval*2 + time.Millisecond - 1) / time.Millisecond)
		if result, _, _ := waitForCompositorClock.Call(0, 0, timeout); result == 0 {
			return
		}
	}
	if remaining := time.Until(deadline); remaining > 0 {
		time.Sleep(remaining)
	}
}

// ITypedEventHandler<IInspectable*, CompositionBatchCompletedEventArgs*> 参数化 IID（RFC 4122 UUID v5）。
var (
	iidAgileObject          = guid("{94EA2B94-E9CC-49E0-C0FF-EE64CA8F5B90}")
	iidTypedEventGeneric    = guid("{9DE1C534-6AE1-11E0-84E1-18A905BCC53F}")
	iidBatchCompletedHandle = guid("{9DF03456-3383-508B-9C75-EE840A7E1A39}")
)

// configureWindowDWM 禁用 DWM 自带开关窗过渡（避免与 Composition 动画双重叠影）并预置暗色边框。
func configureWindowDWM(hwnd win32.HWND, dark bool) {
	if hwnd == 0 {
		return
	}
	disable := int32(1)
	dwmSetWindowAttribute.Call(uintptr(hwnd), dwmwaTransitionsForceDisabled, ptr(&disable), unsafe.Sizeof(disable))
	setWindowDarkFrame(hwnd, dark)
}

func setWindowDarkFrame(hwnd win32.HWND, dark bool) {
	if hwnd == 0 {
		return
	}
	val := int32(0)
	if dark {
		val = 1
	}
	hr, _, _ := dwmSetWindowAttribute.Call(uintptr(hwnd), dwmwaUseImmersiveDarkMode, ptr(&val), unsafe.Sizeof(val))
	if int32(hr) < 0 {
		dwmSetWindowAttribute.Call(uintptr(hwnd), dwmwaUseImmersiveDarkModeOld, ptr(&val), unsafe.Sizeof(val))
	}
}

// systemAnimationsEnabled 尊重系统“在 Windows 中显示动画”开关与 RDP 远程会话降级。
func systemAnimationsEnabled() bool {
	if isRemoteSession() {
		return false
	}
	enabled := win32.BOOL(1)
	if ok, _ := win32.SystemParametersInfoW(win32.SPI_GETCLIENTAREAANIMATION, 0, unsafe.Pointer(&enabled), 0); ok == 0 {
		return true
	}
	return enabled != 0
}

func monitorFrameInterval(mon win32.HMONITOR) time.Duration {
	if mon == 0 {
		return dragFrameInterval(60)
	}
	var info win32.MONITORINFOEXW
	info.MonitorInfo.CbSize = uint32(unsafe.Sizeof(info))
	if win32.GetMonitorInfoW(mon, &info.MonitorInfo) == 0 {
		return dragFrameInterval(60)
	}
	var mode win32.DEVMODEW
	mode.DmSize = uint16(unsafe.Sizeof(mode))
	const enumCurrentSettings = win32.ENUM_DISPLAY_SETTINGS_MODE(0xFFFFFFFF)
	if win32.EnumDisplaySettingsW(&info.SzDevice[0], enumCurrentSettings, &mode) == 0 {
		return dragFrameInterval(60)
	}
	return dragFrameInterval(mode.DmDisplayFrequency)
}

// 自建轻量 COM 回调接收 ICompositionScopedBatch.Completed，避免泛化 delegate 的 IID/GC 风险。
type batchHandlerFace struct{ vtbl *uintptr }
type batchHandlerNode struct {
	face *batchHandlerFace
	refs atomic.Uint32
	pin  runtime.Pinner
	once atomic.Bool
	fn   func()
}

var batchHandlers sync.Map

func batchNode(f *batchHandlerFace) *batchHandlerNode {
	v, _ := batchHandlers.Load(f)
	return v.(*batchHandlerNode)
}

func queryBatchHandler(f *batchHandlerFace, iid *syscall.GUID, out **batchHandlerFace) uintptr {
	n := batchNode(f)
	switch *iid {
	case win32.IID_IUnknown, iidAgileObject, iidTypedEventGeneric, iidBatchCompletedHandle:
		*out = n.face
		n.refs.Add(1)
		return 0
	default:
		*out = nil
		return failure(win32.E_NOINTERFACE)
	}
}

func addRefBatchHandler(f *batchHandlerFace) uintptr {
	return uintptr(batchNode(f).refs.Add(1))
}

func releaseBatchHandler(f *batchHandlerFace) uintptr {
	n := batchNode(f)
	count := n.refs.Add(^uint32(0))
	if count == 0 {
		batchHandlers.Delete(n.face)
		n.pin.Unpin()
	}
	return uintptr(count)
}

func invokeBatchHandler(f *batchHandlerFace, _, _ uintptr) uintptr {
	n := batchNode(f)
	if n.once.CompareAndSwap(false, true) && n.fn != nil {
		n.fn()
	}
	return 0
}

var batchHandlerMethods = [4]uintptr{
	syscall.NewCallback(queryBatchHandler),
	syscall.NewCallback(addRefBatchHandler),
	syscall.NewCallback(releaseBatchHandler),
	syscall.NewCallback(invokeBatchHandler),
}

func newBatchCompletedHandler(fn func()) *win32.IUnknown {
	n := &batchHandlerNode{
		face: &batchHandlerFace{vtbl: &batchHandlerMethods[0]},
		fn:   fn,
	}
	n.refs.Store(1)
	n.pin.Pin(n.face)
	batchHandlers.Store(n.face, n)
	return (*win32.IUnknown)(unsafe.Pointer(n.face))
}

type animationKey struct {
	spec    motionParams
	current bool
	prop    string
}

type sceneMotion struct {
	panelObj       *winrt.ICompositionObject
	animations     map[animationKey]*winrt.ICompositionAnimation
	dpi            float64
	rootObj        *winrt.ICompositionObject
	shadowObj      *winrt.ICompositionObject
	setOpacity     func(*winrt.IVisual, float32) int32
	setScale       func(*winrt.IVisual, winrt.Vector3) int32
	setCenter      func(*winrt.IVisual, winrt.Vector3) int32
	createBezier   func(*winrt.ICompositor, winrt.Vector2, winrt.Vector2, **winrt.ICubicBezierEasingFunction) int32
	insertScalarKF func(*winrt.IScalarKeyFrameAnimation, float32, float32, *winrt.ICompositionEasingFunction) int32
	insertVec3KF   func(*winrt.IVector3KeyFrameAnimation, float32, winrt.Vector3, *winrt.ICompositionEasingFunction) int32
	enterEase      *winrt.ICompositionEasingFunction
	exitEase       *winrt.ICompositionEasingFunction
}

func (s *scene) initMotion() {
	if err := checked(func() {
		m := &sceneMotion{
			panelObj:   qi[winrt.ICompositionObject](s.panel, &winrt.IID_ICompositionObject),
			animations: make(map[animationKey]*winrt.ICompositionAnimation),
			rootObj:    qi[winrt.ICompositionObject](s.root, &winrt.IID_ICompositionObject),
		}
		if s.shadowRoot != nil {
			m.shadowObj = qi[winrt.ICompositionObject](s.shadowRoot, &winrt.IID_ICompositionObject)
		}
		purego.RegisterFunc(&m.setOpacity, s.root.Vtbl().Put_Opacity)
		purego.RegisterFunc(&m.setScale, s.root.Vtbl().Put_Scale)
		purego.RegisterFunc(&m.setCenter, s.root.Vtbl().Put_CenterPoint)
		purego.RegisterFunc(&m.createBezier, s.compositor.Vtbl().CreateCubicBezierEasingFunction)

		// 探针对象仅用于注册通用 vtable 函数签名，借当前 scope 管理生命周期。
		scalarProbe := create[winrt.IScalarKeyFrameAnimation]("CreateScalarKeyFrameAnimation", s.compositor.Vtbl().CreateScalarKeyFrameAnimation, s.compositor)
		vec3Probe := create[winrt.IVector3KeyFrameAnimation]("CreateVector3KeyFrameAnimation", s.compositor.Vtbl().CreateVector3KeyFrameAnimation, s.compositor)
		purego.RegisterFunc(&m.insertScalarKF, scalarProbe.Vtbl().InsertKeyFrameWithEasingFunction)
		purego.RegisterFunc(&m.insertVec3KF, vec3Probe.Vtbl().InsertKeyFrameWithEasingFunction)

		makeEase := func(b cubicBezier) *winrt.ICompositionEasingFunction {
			var fn *winrt.ICubicBezierEasingFunction
			check("CreateCubicBezierEasingFunction", m.createBezier(s.compositor, winrt.Vector2{X: b.x1, Y: b.y1}, winrt.Vector2{X: b.x2, Y: b.y2}, &fn))
			com.AddToScope(fn)
			return qi[winrt.ICompositionEasingFunction](fn, &winrt.IID_ICompositionEasingFunction)
		}
		m.enterEase = makeEase(enterBezier)
		m.exitEase = makeEase(exitBezier)
		s.motion = m
	}); err != nil {
		slog.Warn("composition motion unavailable", "window", s.label, "error", err)
		s.motion = nil
	}
}

func (m *sceneMotion) clearCache() {
	if m == nil {
		return
	}
	for key, anim := range m.animations {
		anim.Release()
		delete(m.animations, key)
	}
}

func stopTransforms(obj *winrt.ICompositionObject) {
	if obj == nil {
		return
	}
	for _, prop := range []string{"Scale", "Offset"} {
		name := winrt.NewHStr(prop)
		hr, _, _ := syscall.SyscallN(obj.Vtbl().StopAnimation, ptr(obj), name.Ptr)
		runtime.KeepAlive(name)
		check("StopAnimation "+prop, int32(hr))
	}
}

func (s *scene) setRestState(opacity float32) {
	if s == nil || s.motion == nil {
		return
	}
	m := s.motion
	// 直接写入属性会解除原来的动画绑定。
	m.setOpacity(s.root, opacity)
	if s.shadowRoot != nil {
		m.setOpacity(s.shadowRoot, opacity)
	}
	for _, v := range []*winrt.IVisual{s.panel, s.shadowRoot} {
		if v != nil {
			m.setScale(v, winrt.Vector3{X: 1, Y: 1, Z: 1})
			s.setOffset(v, winrt.Vector3{})
		}
	}
}

// 缓存不可变关键帧。StartAnimation 为每个视觉分别绑定起始值，切换 DPI 时释放旧模板。
func (s *scene) animation(key animationKey) *winrt.ICompositionAnimation {
	m := s.motion
	if anim := m.animations[key]; anim != nil {
		return anim
	}
	spec := key.spec
	ease := m.enterEase
	if spec.toOpacity == 0 {
		ease = m.exitEase
	}
	var anim win32.IUnknownObject
	dur := spec.duration
	if key.prop == "Opacity" {
		a := create[winrt.IScalarKeyFrameAnimation]("CreateScalarKeyFrameAnimation", s.compositor.Vtbl().CreateScalarKeyFrameAnimation, s.compositor)
		if !key.current {
			check("InsertKeyFrame opacity", m.insertScalarKF(a, 0, spec.fromOpacity, ease))
		}
		check("InsertKeyFrame opacity", m.insertScalarKF(a, 1, spec.toOpacity, ease))
		anim = a
		dur = spec.opacityDuration
	} else {
		a := create[winrt.IVector3KeyFrameAnimation]("CreateVector3KeyFrameAnimation", s.compositor.Vtbl().CreateVector3KeyFrameAnimation, s.compositor)
		from, to := winrt.Vector3{Y: spec.fromOffsetY}, winrt.Vector3{Y: spec.toOffsetY}
		if key.prop == "Scale" {
			from = winrt.Vector3{X: spec.fromScale, Y: spec.fromScale, Z: 1}
			to = winrt.Vector3{X: spec.toScale, Y: spec.toScale, Z: 1}
		}
		if !key.current {
			check("InsertKeyFrame "+key.prop, m.insertVec3KF(a, 0, from, ease))
		}
		check("InsertKeyFrame "+key.prop, m.insertVec3KF(a, 1, to, ease))
		anim = a
	}
	kf := qi[winrt.IKeyFrameAnimation](anim, &winrt.IID_IKeyFrameAnimation)
	check("Put_Duration", int32(syscallCall2(kf.Vtbl().Put_Duration, ptr(kf), uintptr(dur.Nanoseconds()/100))))
	check("Put_StopBehavior", int32(syscallCall2(kf.Vtbl().Put_StopBehavior, ptr(kf), uintptr(winrt.AnimationStopBehavior_LeaveCurrentValue))))
	base := qi[winrt.ICompositionAnimation](anim, &winrt.IID_ICompositionAnimation)
	base.AddRef()
	m.animations[key] = base
	return base
}

func (s *scene) animate(spec motionParams, dpi float64, current bool) {
	m := s.motion
	if dpi != m.dpi {
		m.clearCache()
		m.dpi = dpi
	}
	start := func(obj *winrt.ICompositionObject, prop string) {
		base := s.animation(animationKey{spec, current, prop})
		name := winrt.NewHStr(prop)
		hr, _, _ := syscall.SyscallN(obj.Vtbl().StartAnimation, ptr(obj), name.Ptr, ptr(base))
		runtime.KeepAlive(name)
		check("StartAnimation "+prop, int32(hr))
	}
	start(m.rootObj, "Opacity")
	if m.shadowObj != nil {
		start(m.shadowObj, "Opacity")
	}
	for _, obj := range []*winrt.ICompositionObject{m.panelObj, m.shadowObj} {
		if obj == nil {
			continue
		}
		if spec.transform {
			start(obj, "Scale")
			start(obj, "Offset")
		} else {
			// 快速粘贴时冻结未完成的入场，剩下的只有透明度变化。
			stopTransforms(obj)
		}
	}
}

func (s *scene) playEnter(rect shell.Rect, scale float64, cursorAnchor bool, cursorRelX, cursorRelY float64, interrupting bool) {
	if s == nil || s.motion == nil {
		return
	}
	if err := checked(func() {
		com.WithScope(func() {
			// 同一轮入场、退场、反向打断共用同一个物理锚点。
			if !interrupting {
				mx, my, sx, sy := anchorPoints(rect, scale, s.label, cursorAnchor, cursorRelX, cursorRelY)
				check("CenterPoint", s.motion.setCenter(s.panel, winrt.Vector3{X: mx, Y: my}))
				if s.shadowRoot != nil {
					check("CenterPoint shadow", s.motion.setCenter(s.shadowRoot, winrt.Vector3{X: sx, Y: sy}))
				}
			}
			s.animate(motionSpec(s.label, true, false, scale), scale, interrupting)
		})
	}); err != nil {
		slog.Warn("enter animation failed", "window", s.label, "error", err)
		s.setRestState(1)
	}
}

func (s *scene) playExit(scale float64, fast bool, onComplete func()) (time.Duration, bool) {
	spec := motionSpec(s.label, false, fast, scale)
	err := checked(func() {
		com.WithScope(func() {
			batch := create[winrt.ICompositionScopedBatch]("CreateScopedBatch", s.compositor.Vtbl().CreateScopedBatch, s.compositor, uintptr(winrt.CompositionBatchTypes_Animation))
			// 注册、启动任一步失败也必须结束批次，且要在当前 COM 作用域释放前调用。
			defer func() {
				hr, _, _ := syscall.SyscallN(batch.Vtbl().End, ptr(batch))
				check("ScopedBatch.End", int32(hr))
			}()
			s.animate(spec, scale, true)
			handler := newBatchCompletedHandler(onComplete)
			var token winrt.EventRegistrationToken
			hr, _, _ := syscall.SyscallN(batch.Vtbl().Add_Completed, ptr(batch), ptr(handler), uintptr(unsafe.Pointer(&token)))
			handler.Release()
			check("ScopedBatch.Add_Completed", int32(hr))
		})
	})
	if err != nil {
		slog.Warn("exit animation failed", "window", s.label, "error", err)
		return 0, false
	}
	return spec.duration, true
}

func (w *window) cursorRelativeAnchor() (bool, float64, float64) {
	if w.label != shell.Clipboard || w.app.session == nil {
		return false, 0, 0
	}
	if w.app.session.Settings().Clipboard.Window.Position != "followCursor" {
		return false, 0, 0
	}
	var pt win32.POINT
	var r win32.RECT
	win32.GetCursorPos(&pt)
	win32.GetWindowRect(w.hwnd, &r)
	scale := w.scale()
	return true, float64(pt.X-r.Left) / scale, float64(pt.Y-r.Top) / scale
}

// revealNow 在窗口可见后启动入场动画（或关闭动效时直接置终态）。
func (w *window) revealNow(interrupting bool) {
	if w.scene == nil {
		return
	}
	if !w.app.animEnabled || isRemoteSession() {
		w.scene.setRestState(1)
		return
	}
	cursorAnchor, rx, ry := w.cursorRelativeAnchor()
	w.scene.playEnter(w.rect, w.scale(), cursorAnchor, rx, ry, interrupting)
}

// 过期回调即使已经排进 UI 队列也不能影响下一轮显隐。
func (w *window) stopTransition() {
	w.animGen++
	if w.transition != nil {
		w.transition.Stop()
		w.transition = nil
	}
}

func (w *window) afterTransition(delay time.Duration, fn func()) {
	gen := w.animGen
	w.transition = time.AfterFunc(delay, func() {
		w.app.postUI(func() {
			if gen == w.animGen {
				fn()
			}
		})
	})
}

func (w *window) cancelOpening() {
	w.stopTransition()
	w.opening.Cancel()
	w.requested = false
	w.awaitingReady = false
	w.wantEdit = false
}

// HTTRANSPARENT 只在同线程继续命中。退场临时采用与伴随窗相同的跨进程穿透样式。
func (w *window) passInput() bool {
	if w.exitStyles != 0 {
		return true
	}
	ex, err := win32.GetWindowLongPtrW(w.hwnd, win32.GWL_EXSTYLE)
	if ex == 0 && err != 0 {
		return false
	}
	bits := uintptr(win32.WS_EX_LAYERED | win32.WS_EX_TRANSPARENT | win32.WS_EX_NOACTIVATE)
	if prev, err := win32.SetWindowLongPtrW(w.hwnd, win32.GWL_EXSTYLE, ex|bits); prev == 0 && err != 0 {
		return false
	}
	w.exitStyles = bits &^ ex
	ok, _ := win32.SetLayeredWindowAttributes(w.hwnd, 0, 255, win32.LWA_ALPHA)
	return ok != 0
}

func (w *window) restoreInput() {
	if w.exitStyles == 0 {
		return
	}
	ex, _ := win32.GetWindowLongPtrW(w.hwnd, win32.GWL_EXSTYLE)
	win32.SetWindowLongPtrW(w.hwnd, win32.GWL_EXSTYLE, ex&^w.exitStyles)
	w.exitStyles = 0
}

func (w *window) hideAnimated(fast bool) {
	if w == nil || w.hwnd == 0 || !w.requested {
		return
	}
	w.endDrag()
	if win32.GetCapture() == w.hwnd {
		win32.ReleaseCapture()
	}
	w.trace("hide_requested")
	w.cancelOpening()
	if w.label == shell.Clipboard {
		w.app.interactiveID.Store(0)
		w.app.hooks.set(false, false)
	}
	w.hiding = true
	w.app.updateHitSnapshot()
	w.notifyHiddenState()
	if win32.IsWindowVisible(w.hwnd) == 0 || !w.app.animEnabled || isRemoteSession() || w.scene == nil || w.scene.motion == nil || !w.rect.Valid() || !w.passInput() {
		w.finishHide()
		return
	}
	gen := w.animGen
	dur, ok := w.scene.playExit(w.scale(), fast, func() {
		w.app.postUI(func() {
			if w.animGen == gen && w.hiding {
				w.finishHide()
			}
		})
	})
	if !ok {
		w.finishHide()
		return
	}
	w.afterTransition(dur+75*time.Millisecond, w.finishHide)
}

func (w *window) notifyHiddenState() {
	// 拖动中途关闭时，页面可能没有发送 change，不能让预览值留到下一次打开。
	if w.label == shell.Preference && w.look != glassFor(w.app.appearance, w.look.dark) {
		w.restorePreferences()
	}
	if w.cancelImages != nil {
		w.cancelImages()
		w.cancelImages = nil
	}
	if w.label == shell.Clipboard && w.app.session != nil && win32.IsWindowVisible(w.hwnd) != 0 {
		var rect win32.RECT
		win32.GetWindowRect(w.hwnd, &rect)
		w.app.session.Remember(w.label, shell.Rect{
			X:      float64(rect.Left),
			Y:      float64(rect.Top),
			Width:  float64(max(1, rect.Right-rect.Left)),
			Height: float64(max(1, rect.Bottom-rect.Top)),
		})
	}
	// 操作编号已失效，菜单内容留到退场结束再清空。
	if w.view != nil && w.ready && !(w.label.IsMenu() && w.hiding) {
		w.Emit(w.label, "hidden", nil)
	}
}

func (w *window) finishHide() {
	w.stopTransition()
	w.hiding = false
	if win32.IsWindowVisible(w.hwnd) != 0 {
		win32.ShowWindow(w.hwnd, win32.SW_HIDE)
	}
	w.trace("hidden")
	w.syncShadowVisible(false, false)
	w.restoreInput()
	w.scene.setRestState(0)
	if w.label.IsMenu() && w.view != nil && w.ready {
		w.Emit(w.label, "hidden", nil)
	}
	if w.controller != nil && w.label != shell.Clipboard {
		w.controller.SetIsVisible(0)
	}
	w.app.updateHitSnapshot()
}
