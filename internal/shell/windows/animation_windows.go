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
)

const (
	dwmwaTransitionsForceDisabled = 3
	dwmwaUseImmersiveDarkModeOld  = 19
	dwmwaUseImmersiveDarkMode     = 20
)

const (
	hideTimer  = 5
	readyTimer = 6
	dragTimer  = 7
)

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

func monitorFrameInterval(hwnd win32.HWND) time.Duration {
	if hwnd == 0 {
		return dragFrameInterval(60)
	}
	mon := win32.MonitorFromWindow(hwnd, win32.MONITOR_DEFAULTTONEAREST)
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

type sceneMotion struct {
	rootObj        *winrt.ICompositionObject
	shadowObj      *winrt.ICompositionObject
	setOpacity     func(*winrt.IVisual, float32) int32
	setScale       func(*winrt.IVisual, winrt.Vector3) int32
	setCenter      func(*winrt.IVisual, winrt.Vector3) int32
	createBezier   func(*winrt.ICompositor, winrt.Vector2, winrt.Vector2, **winrt.ICubicBezierEasingFunction) int32
	putDuration    func(*winrt.IKeyFrameAnimation, int64) int32
	insertScalarKF func(*winrt.IScalarKeyFrameAnimation, float32, float32, *winrt.ICompositionEasingFunction) int32
	insertVec3KF   func(*winrt.IVector3KeyFrameAnimation, float32, winrt.Vector3, *winrt.ICompositionEasingFunction) int32
	enterEase      *winrt.ICompositionEasingFunction
	exitEase       *winrt.ICompositionEasingFunction
}

func (s *scene) initMotion() {
	if err := checked(func() {
		m := &sceneMotion{
			rootObj: qi[winrt.ICompositionObject](s.root, &winrt.IID_ICompositionObject),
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
		kfProbe := qi[winrt.IKeyFrameAnimation](scalarProbe, &winrt.IID_IKeyFrameAnimation)
		purego.RegisterFunc(&m.putDuration, kfProbe.Vtbl().Put_Duration)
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

func (s *scene) stopVisualAnimations(obj *winrt.ICompositionObject) {
	if obj == nil {
		return
	}
	for _, prop := range []string{"Opacity", "Scale", "Offset"} {
		h := winrt.NewHStr(prop)
		syscall.SyscallN(obj.Vtbl().StopAnimation, ptr(obj), h.Ptr)
		runtime.KeepAlive(h)
	}
}

func (s *scene) setRestState(opacity float32) {
	if s == nil || s.motion == nil {
		return
	}
	m := s.motion
	s.stopVisualAnimations(m.rootObj)
	s.stopVisualAnimations(m.shadowObj)
	unit := winrt.Vector3{X: 1, Y: 1, Z: 1}
	zero := winrt.Vector3{}
	m.setOpacity(s.root, opacity)
	m.setScale(s.root, unit)
	s.setOffset(s.root, zero)
	if s.shadowRoot != nil {
		m.setOpacity(s.shadowRoot, opacity)
		m.setScale(s.shadowRoot, unit)
		s.setOffset(s.shadowRoot, zero)
	}
}

func (s *scene) startScalarAnim(obj *winrt.ICompositionObject, prop string, from, to float32, dur time.Duration, ease *winrt.ICompositionEasingFunction, fromCurrent bool) {
	m := s.motion
	anim := create[winrt.IScalarKeyFrameAnimation]("CreateScalarKeyFrameAnimation", s.compositor.Vtbl().CreateScalarKeyFrameAnimation, s.compositor)
	kf := qi[winrt.IKeyFrameAnimation](anim, &winrt.IID_IKeyFrameAnimation)
	check("Put_Duration scalar", m.putDuration(kf, dur.Nanoseconds()/100))
	if !fromCurrent {
		check("InsertKeyFrame scalar 0", m.insertScalarKF(anim, 0, from, nil))
	}
	check("InsertKeyFrame scalar 1", m.insertScalarKF(anim, 1, to, ease))
	base := qi[winrt.ICompositionAnimation](anim, &winrt.IID_ICompositionAnimation)
	name := winrt.NewHStr(prop)
	hr, _, _ := syscall.SyscallN(obj.Vtbl().StartAnimation, ptr(obj), name.Ptr, ptr(base))
	runtime.KeepAlive(name)
	check("StartAnimation "+prop, int32(hr))
}

func (s *scene) startVec3Anim(obj *winrt.ICompositionObject, prop string, from, to winrt.Vector3, dur time.Duration, ease *winrt.ICompositionEasingFunction, fromCurrent bool) {
	m := s.motion
	anim := create[winrt.IVector3KeyFrameAnimation]("CreateVector3KeyFrameAnimation", s.compositor.Vtbl().CreateVector3KeyFrameAnimation, s.compositor)
	kf := qi[winrt.IKeyFrameAnimation](anim, &winrt.IID_IKeyFrameAnimation)
	check("Put_Duration vec3", m.putDuration(kf, dur.Nanoseconds()/100))
	if !fromCurrent {
		check("InsertKeyFrame vec3 0", m.insertVec3KF(anim, 0, from, nil))
	}
	check("InsertKeyFrame vec3 1", m.insertVec3KF(anim, 1, to, ease))
	base := qi[winrt.ICompositionAnimation](anim, &winrt.IID_ICompositionAnimation)
	name := winrt.NewHStr(prop)
	hr, _, _ := syscall.SyscallN(obj.Vtbl().StartAnimation, ptr(obj), name.Ptr, ptr(base))
	runtime.KeepAlive(name)
	check("StartAnimation "+prop, int32(hr))
}

func (s *scene) playEnter(rect shell.Rect, scale float64, cursorAnchor bool, cursorRelX, cursorRelY float64, interrupting bool) {
	if s == nil || s.motion == nil {
		return
	}
	spec := motionSpec(s.label, true, false, scale)
	mx, my, sx, sy := anchorPoints(rect, scale, s.label, cursorAnchor, cursorRelX, cursorRelY)
	m := s.motion
	if err := checked(func() {
		com.WithScope(func() {
			m.setCenter(s.root, winrt.Vector3{X: mx, Y: my, Z: 0})
			if s.shadowRoot != nil {
				m.setCenter(s.shadowRoot, winrt.Vector3{X: sx, Y: sy, Z: 0})
			}
			apply := func(obj *winrt.ICompositionObject) {
				if obj == nil {
					return
				}
				s.startScalarAnim(obj, "Opacity", spec.fromOpacity, spec.toOpacity, spec.opacityDuration, m.enterEase, interrupting)
				if spec.transform {
					s.startVec3Anim(obj, "Scale",
						winrt.Vector3{X: spec.fromScale, Y: spec.fromScale, Z: 1},
						winrt.Vector3{X: spec.toScale, Y: spec.toScale, Z: 1},
						spec.duration, m.enterEase, interrupting)
					s.startVec3Anim(obj, "Offset",
						winrt.Vector3{X: 0, Y: spec.fromOffsetY, Z: 0},
						winrt.Vector3{X: 0, Y: spec.toOffsetY, Z: 0},
						spec.duration, m.enterEase, interrupting)
				}
			}
			apply(m.rootObj)
			apply(m.shadowObj)
		})
	}); err != nil {
		slog.Warn("enter animation failed", "window", s.label, "error", err)
		s.setRestState(1)
	}
}

// playExit 提交主窗与阴影窗的同批次退场动画，并在 ScopedBatch.Completed 触发 onComplete。
// 返回 false 表示未能启动 GPU 动画，调用方应直接同步隐藏窗口。
func (s *scene) playExit(rect shell.Rect, scale float64, fast bool, onComplete func()) (time.Duration, bool) {
	if s == nil || s.motion == nil {
		return 0, false
	}
	spec := motionSpec(s.label, false, fast, scale)
	mx, my, sx, sy := anchorPoints(rect, scale, s.label, false, 0, 0)
	m := s.motion
	err := checked(func() {
		com.WithScope(func() {
			batch := create[winrt.ICompositionScopedBatch]("CreateScopedBatch", s.compositor.Vtbl().CreateScopedBatch, s.compositor, uintptr(winrt.CompositionBatchTypes_Animation))
			if spec.transform {
				m.setCenter(s.root, winrt.Vector3{X: mx, Y: my, Z: 0})
				if s.shadowRoot != nil {
					m.setCenter(s.shadowRoot, winrt.Vector3{X: sx, Y: sy, Z: 0})
				}
			}
			apply := func(obj *winrt.ICompositionObject) {
				if obj == nil {
					return
				}
				s.startScalarAnim(obj, "Opacity", spec.fromOpacity, spec.toOpacity, spec.opacityDuration, m.exitEase, true)
				if spec.transform {
					s.startVec3Anim(obj, "Scale",
						winrt.Vector3{X: spec.fromScale, Y: spec.fromScale, Z: 1},
						winrt.Vector3{X: spec.toScale, Y: spec.toScale, Z: 1},
						spec.duration, m.exitEase, true)
					s.startVec3Anim(obj, "Offset",
						winrt.Vector3{X: 0, Y: spec.fromOffsetY, Z: 0},
						winrt.Vector3{X: 0, Y: spec.toOffsetY, Z: 0},
						spec.duration, m.exitEase, true)
				}
			}
			apply(m.rootObj)
			apply(m.shadowObj)

			if onComplete != nil {
				handler := newBatchCompletedHandler(onComplete)
				var token winrt.EventRegistrationToken
				hr, _, _ := syscall.SyscallN(batch.Vtbl().Add_Completed, ptr(batch), ptr(handler), ptr(&token))
				handler.Release()
				check("ScopedBatch.Add_Completed", int32(hr))
			}
			hr, _, _ := syscall.SyscallN(batch.Vtbl().End, ptr(batch))
			check("ScopedBatch.End", int32(hr))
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
	win32.KillTimer(w.hwnd, readyTimer)
	w.awaitingReady = false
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

// hideAnimated 播放 GPU 退场动画，结束后再真正 SW_HIDE；带超时兜底且可随时被 show 打断。
func (w *window) hideAnimated(fast bool) {
	if w == nil || w.hwnd == 0 {
		return
	}
	if win32.IsWindowVisible(w.hwnd) == 0 {
		w.finishHide()
		return
	}
	// 已经在退场时，若切换为 fast（如粘贴）则加快收尾，否则不重复启动。
	if w.hiding && !fast {
		return
	}
	w.endDrag()
	w.animGen++
	gen := w.animGen
	win32.KillTimer(w.hwnd, readyTimer)
	w.awaitingReady = false

	// 退场期间立刻解除键鼠拦截，并由 WM_NCHITTEST / hitTestSnapshot 穿透，避免吃掉底层窗口点击或按键。
	if w.label == shell.Clipboard {
		w.app.hooks.set(false, false)
	}
	if !w.app.animEnabled || isRemoteSession() || w.scene == nil || w.scene.motion == nil || !w.rect.Valid() {
		w.finishHide()
		return
	}
	w.hiding = true
	w.app.updateHitSnapshot()
	w.hideNotified = true
	w.notifyHiddenState()
	dur, ok := w.scene.playExit(w.rect, w.scale(), fast, func() {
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
	// 兜底定时器：防止窗口被锁屏/遮挡时 Compositor 挂起 Completed 回调（借鉴 Windows Terminal 经验）。
	fallbackMs := uint32(dur.Milliseconds()) + 75
	win32.SetTimer(w.hwnd, hideTimer, fallbackMs, 0)
}

func (w *window) notifyHiddenState() {
	if w.cancelImages != nil {
		w.cancelImages()
		w.cancelImages = nil
	}
	if w.label == shell.Clipboard && w.app.session != nil {
		var rect win32.RECT
		win32.GetWindowRect(w.hwnd, &rect)
		w.app.session.Remember(w.label, shell.Rect{
			X:      float64(rect.Left),
			Y:      float64(rect.Top),
			Width:  float64(max(1, rect.Right-rect.Left)),
			Height: float64(max(1, rect.Bottom-rect.Top)),
		})
		if w.view != nil {
			w.Emit(w.label, "hidden", nil)
		}
	} else if w.label == shell.Preview && w.view != nil {
		w.Emit(w.label, "hidden", nil)
	}
}

func (w *window) finishHide() {
	win32.KillTimer(w.hwnd, hideTimer)
	win32.KillTimer(w.hwnd, readyTimer)
	w.hiding = false
	w.awaitingReady = false
	if w.scene != nil {
		w.scene.setRestState(1)
	}
	if w.hwnd != 0 && win32.IsWindowVisible(w.hwnd) != 0 {
		win32.ShowWindow(w.hwnd, win32.SW_HIDE)
	}
	w.syncShadowVisible(false, false)
	w.hideNotified = false
	w.app.updateHitSnapshot()
}
