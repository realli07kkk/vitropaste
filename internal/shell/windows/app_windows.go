//go:build !cgo

package windows

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/realli07kkk/vitropaste/internal/core/i18n"
	"github.com/realli07kkk/vitropaste/internal/core/settings"
	"github.com/realli07kkk/vitropaste/internal/desktop"
	"github.com/realli07kkk/vitropaste/internal/instance"
	native "github.com/realli07kkk/vitropaste/internal/platform/windows"
	"github.com/realli07kkk/vitropaste/internal/storage"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/realli07kkk/vitropaste/internal/core/paths"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/zzl/go-com/com"
	"github.com/zzl/go-webview2/wv2"
	"github.com/zzl/go-win32api/v2/win32"
	"github.com/zzl/go-winrtapi/winrt"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type hitWindow struct {
	hwnd        win32.HWND
	rect        shell.Rect
	scale       float64
	fitsContent bool
}

type shadowState struct {
	visible    bool
	x, y, w, h int32
	zAfter     win32.HWND
	layout     shadowLayout
}

const shadowWindowStyle = win32.WS_EX_NOREDIRECTIONBITMAP | win32.WS_EX_LAYERED | win32.WS_EX_TRANSPARENT | win32.WS_EX_NOACTIVATE | win32.WS_EX_TOOLWINDOW

type captureRequest struct {
	seq    uint64
	origin storage.Origin
	valid  bool
}

type pasteJob struct {
	seq           uint64
	target        win32.HWND
	next          *desktop.Caption
	altDeadline   time.Time
	focusDeadline time.Time
}

type app struct {
	scope       *com.Scope
	compositor  *winrt.ICompositor
	inst        win32.HINSTANCE
	class       win32.PWSTR
	shadowClass win32.PWSTR

	uiMu     sync.Mutex
	uiQueue  []func()
	uiPosted atomic.Bool

	captureMu   sync.Mutex
	captureReq  captureRequest
	captureWake chan struct{}
	captureStop chan struct{}
	captureDone chan struct{}

	pendingPaste *pasteJob
	cancelWrite  context.CancelFunc
	writeWG      sync.WaitGroup
	writeGate    chan struct{}

	sysMu          sync.Mutex
	lastAutoStart  *bool
	lastRunAsAdmin *bool
	sysWantAuto    *bool
	sysWantAdmin   *bool
	sysSyncBusy    bool
	sysReport      bool

	shortcuts     desktop.ShortcutBindings
	hooks         panelHooks
	env           *wv2.ICoreWebView2Environment
	e3            *wv2.ICoreWebView2Environment3
	router        http.Handler
	windows       map[win32.HWND]*window
	hitWindows    atomic.Pointer[[]hitWindow]
	err           error
	appearance    settings.Appearance
	dark          *bool
	animEnabled   bool
	session       *desktop.Session
	board         *native.Board
	clipboard     *window
	target        win32.HWND
	targetAtom    atomic.Uintptr
	interactiveID atomic.Uint64
	tray          win32.NOTIFYICONDATAW
	recording     bool
}

var _ shell.Window = (*window)(nil)

type window struct {
	imageCtx                       context.Context
	cancelImages                   context.CancelFunc
	resourceCtx                    context.Context
	cancelResources                context.CancelFunc
	life                           *com.Scope
	hiddenAt                       time.Time
	initializing, requested, ready bool
	brushDirty                     bool
	dpiScale                       float64
	frameInterval                  time.Duration
	opening                        shell.Opening
	traceID                        uint64
	traceStart                     time.Time
	transition                     *time.Timer
	interrupting, wantEdit         bool
	exitStyles                     uintptr
	animGen                        uint64
	hiding                         bool
	awaitingReady                  bool
	inDeferShadow                  bool
	shadow                         shadowState
	app                            *app
	hwnd                           win32.HWND
	shadowHwnd                     win32.HWND
	label                          shell.WindowLabel
	*scene
	comp            *wv2.ICoreWebView2CompositionController
	controller      *wv2.ICoreWebView2Controller
	setBounds       func(*wv2.ICoreWebView2Controller, wv2.TagRECT) int32
	view            *wv2.ICoreWebView2
	rect            shell.Rect
	leftDown        bool
	dragging        bool
	dragPending     bool
	dragQueued      bool
	dragGeneration  uint64
	dragMonitor     win32.HMONITOR
	lastSize        win32.RECT
	lastScale       float64
	boundController *wv2.ICoreWebView2Controller
	dragCursor      win32.POINT
	dragOrigin      win32.POINT
	dragTarget      win32.POINT
	lastDragCommit  time.Time
	trackingMouse   bool
}

var traceMotion = os.Getenv("VITROPASTE_MOTION_TRACE") == "1"

// 只记录窗口、打开编号和相对耗时，不记录剪贴板内容、记录 ID、目标或按键。
func (w *window) trace(stage string) {
	if traceMotion && !w.traceStart.IsZero() {
		slog.Info("window timing", "window", w.label, "opening", w.traceID, "stage", stage, "elapsed_us", time.Since(w.traceStart).Microseconds())
	}
}

func (a *app) setTarget(h win32.HWND) {
	a.target = h
	a.targetAtom.Store(uintptr(h))
}

func (a *app) postUI(fn func()) {
	a.uiMu.Lock()
	a.uiQueue = append(a.uiQueue, fn)
	a.uiMu.Unlock()
	if a.clipboard != nil && a.clipboard.hwnd != 0 && a.uiPosted.CompareAndSwap(false, true) {
		win32.PostMessage(a.clipboard.hwnd, uiCallbackMessage, 0, 0)
	}
}

func (a *app) drainUI() {
	const maxBatch = 32
	a.uiPosted.Store(false)
	a.uiMu.Lock()
	n := len(a.uiQueue)
	if n == 0 {
		a.uiMu.Unlock()
		return
	}
	if n > maxBatch {
		n = maxBatch
	}
	batch := make([]func(), n)
	copy(batch, a.uiQueue[:n])
	copy(a.uiQueue, a.uiQueue[n:])
	for i := len(a.uiQueue) - n; i < len(a.uiQueue); i++ {
		a.uiQueue[i] = nil
	}
	a.uiQueue = a.uiQueue[:len(a.uiQueue)-n]
	more := len(a.uiQueue) > 0
	a.uiMu.Unlock()

	for _, fn := range batch {
		fn()
	}
	if more && a.clipboard != nil && a.clipboard.hwnd != 0 && a.uiPosted.CompareAndSwap(false, true) {
		win32.PostMessage(a.clipboard.hwnd, uiCallbackMessage, 0, 0)
	}
}

func (a *app) updateHitSnapshot() {
	snap := make([]hitWindow, 0, len(a.windows))
	for h, w := range a.windows {
		if w.hiding || w.awaitingReady || !w.requested {
			continue
		}
		snap = append(snap, hitWindow{
			hwnd:        h,
			rect:        w.rect,
			scale:       w.scale(),
			fitsContent: w.label.FitsContent(),
		})
	}
	a.hitWindows.Store(&snap)
}

func hitRect(rect shell.Rect, fitsContent bool, x, y float64) bool {
	if !rect.Valid() {
		return false
	}
	r := float64(shell.PanelRadius)
	if fitsContent {
		r = shell.PreviewRadius
	}
	dx := max(rect.X+r-x, 0, x-(rect.X+rect.Width-r))
	dy := max(rect.Y+r-y, 0, y-(rect.Y+rect.Height-r))
	return dx*dx+dy*dy <= r*r
}

func (a *app) hitTestSnapshot(hwnd win32.HWND, pt win32.POINT) bool {
	snap := a.hitWindows.Load()
	if snap == nil {
		return false
	}
	for _, w := range *snap {
		if w.hwnd != hwnd {
			continue
		}
		if win32.IsWindowVisible(hwnd) == 0 {
			return false
		}
		p := pt
		win32.ScreenToClient(hwnd, &p)
		scale := w.scale
		if scale <= 0 {
			scale = 1
		}
		return hitRect(w.rect, w.fitsContent, float64(p.X)/scale, float64(p.Y)/scale)
	}
	return false
}

func (a *app) createWindow(spec shell.WindowSpec) (*window, error) {
	label := spec.Label
	x, y, width, height := 160, 120, spec.Width, spec.Height
	if label == shell.Preview {
		x, y = 490, 170
	}
	ex := win32.WS_EX_NOREDIRECTIONBITMAP | win32.WS_EX_TOOLWINDOW
	if !spec.Focusable {
		ex |= win32.WS_EX_NOACTIVATE
	}
	dpi := float64(win32.GetDpiForSystem()) / 96
	if dpi <= 0 {
		dpi = 1
	}
	winW := int32(math.Round(float64(width) * dpi))
	winH := int32(math.Round(float64(height) * dpi))
	winX := int32(math.Round(float64(x) * dpi))
	winY := int32(math.Round(float64(y) * dpi))
	h, e := win32.CreateWindowEx(ex, a.class, win32.StrToPwstr(shell.Name), win32.WS_POPUP, winX, winY, winW, winH, 0, 0, a.inst, nil)
	if h == 0 {
		return nil, fmt.Errorf("CreateWindowEx: %v", e)
	}
	var sh win32.HWND
	if a.shadowClass != nil {
		pad := windowShadowPadding(label)
		sex := shadowWindowStyle
		if !spec.Focusable {
			sex |= win32.WS_EX_TOPMOST
		}
		shW := int32(math.Round((float64(width) + pad.left + pad.right) * dpi))
		shH := int32(math.Round((float64(height) + pad.top + pad.bottom) * dpi))
		shX := int32(math.Round((float64(x) - pad.left) * dpi))
		shY := int32(math.Round((float64(y) - pad.top) * dpi))
		var se win32.WIN32_ERROR
		sh, se = win32.CreateWindowEx(sex, a.shadowClass, win32.StrToPwstr(shell.Name), win32.WS_POPUP, shX, shY, shW, shH, 0, 0, a.inst, nil)
		if sh != 0 {
			win32.SetLayeredWindowAttributes(sh, 0, 255, win32.LWA_ALPHA)
		} else {
			slog.Warn("CreateWindowEx shadow", "error", se)
		}
	}
	var sc *scene
	if err := checked(func() {
		ctx := com.GetContext()
		oldScope := ctx.GetCurrentScope()
		if a.scope != nil {
			ctx.SetCurrentScope(a.scope)
			defer ctx.SetCurrentScope(oldScope)
		}
		sc = newScene(a.compositor, h, sh, label)
	}); err != nil {
		if sh != 0 {
			win32.DestroyWindow(sh)
		}
		win32.DestroyWindow(h)
		return nil, err
	}
	dark := a.dark != nil && *a.dark
	configureWindowDWM(h, dark)
	configureWindowDWM(sh, dark)
	w := &window{hwnd: h, shadowHwnd: sh, app: a, label: label, scene: sc}
	w.refreshDPI()
	w.materialChanged = w.publishBackdrop
	if a.animEnabled {
		w.scene.setRestState(0)
	}
	a.windows[h] = w
	if label == shell.Clipboard {
		a.clipboard = w
	}
	w.resize()
	a.updateHitSnapshot()
	return w, nil
}

func (a *app) ensureWindow(label shell.WindowLabel) *window {
	if w := a.byLabel(label); w != nil {
		return w
	}
	spec, ok := shell.Spec(label)
	if !ok {
		return nil
	}
	w, err := a.createWindow(spec)
	if err != nil {
		slog.Error("create window", "window", label, "error", err)
		return nil
	}
	w.appearance()
	return w
}

func Run(start desktop.Startup) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	loader := windows.NewLazyDLL(filepath.Join(filepath.Dir(exe), "WebView2Loader.dll")).NewProc("CreateCoreWebView2EnvironmentWithOptions")
	if err = loader.Find(); err != nil {
		return fmt.Errorf("WebView2Loader.dll: %w", err)
	}
	win32.SetProcessDpiAwarenessContext(win32.DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2)
	checkHR := win32.RoInitialize(win32.RO_INIT_SINGLETHREADED)
	if checkHR < 0 {
		return hresultError{"RoInitialize", int32(checkHR)}
	}
	defer win32.RoUninitialize()
	com.InitializeContext()
	defer com.UninitializeContext()
	scope := com.NewScope()
	defer scope.Leave()
	a := &app{
		scope:       scope,
		writeGate:   make(chan struct{}, 1),
		dark:        systemDark(),
		animEnabled: systemAnimationsEnabled(),
		windows:     make(map[win32.HWND]*window),
	}
	err = checked(func() {
		dispatcher()
		c := compositor()
		a.compositor = c
		check("SetCurrentProcessExplicitAppUserModelID", int32(win32.SetCurrentProcessExplicitAppUserModelID(win32.StrToPwstr(shell.AppID))))
		class := win32.StrToPwstr("VitroPastePanel")
		shadowClass := win32.StrToPwstr("VitroPasteShadow")
		inst, _ := win32.GetModuleHandle(nil)
		a.inst = inst
		a.class = class
		a.shadowClass = shadowClass
		wc := win32.WNDCLASSEX{HInstance: inst, LpszClassName: class, LpfnWndProc: syscall.NewCallback(a.wndProc)}
		wc.CbSize = uint32(unsafe.Sizeof(wc))
		wc.HCursor, _ = win32.LoadCursor(0, win32.IDC_ARROW)
		if atom, e := win32.RegisterClassEx(&wc); atom == 0 {
			a.err = fmt.Errorf("RegisterClassEx: %v", e)
			return
		}
		swc := win32.WNDCLASSEX{HInstance: inst, LpszClassName: shadowClass, LpfnWndProc: syscall.NewCallback(shadowWndProc)}
		swc.CbSize = uint32(unsafe.Sizeof(swc))
		if atom, e := win32.RegisterClassEx(&swc); atom == 0 {
			slog.Warn("RegisterClassEx shadow", "error", e)
			a.shadowClass = nil
		}
		// 启动时只创建主剪贴板窗，次级窗口按需懒创建，避免空耗 DWM 合成与系统设置广播重建。
		spec, _ := shell.Spec(shell.Clipboard)
		if _, e := a.createWindow(spec); e != nil {
			a.err = e
			return
		}
	})
	defer func() {
		for _, w := range a.windows {
			w.stopTransition()
			w.endDrag()
			w.motion.clearCache()
			if w.cancelImages != nil {
				w.cancelImages()
				w.cancelImages = nil
			}
			if w.cancelResources != nil {
				w.cancelResources()
				w.cancelResources = nil
			}
			if w.controller != nil {
				w.controller.Close()
				if w.life != nil {
					w.life.Clear()
				}
			}
			delete(a.windows, w.hwnd)
			if w.shadowHwnd != 0 {
				win32.DestroyWindow(w.shadowHwnd)
			}
			win32.DestroyWindow(w.hwnd)
		}
	}()
	if err != nil {
		return err
	}
	if a.err != nil {
		return a.err
	}
	a.session, a.router, err = start()
	if err != nil {
		return err
	}
	a.board, err = native.NewBoard(a.clipboard.hwnd)
	if err != nil {
		return err
	}
	a.session.StartClipboard(a.board)
	if err = a.installSystem(); err != nil {
		return err
	}
	defer a.removeSystem()
	dir, err := paths.DevWebViewDir()
	if err != nil {
		return err
	}
	callback := wv2.NewICoreWebView2CreateCoreWebView2EnvironmentCompletedHandlerByFunc(func(hr com.Error, env *wv2.ICoreWebView2Environment) com.Error {
		return a.callback(func() {
			check("WebView2 environment", int32(hr))
			scope.AddComPtr(env, true)
			e3 := qi[wv2.ICoreWebView2Environment3](env, &wv2.IID_ICoreWebView2Environment3)
			a.env, a.e3 = env, e3
			for _, w := range a.windows {
				if w.label == shell.Clipboard || w.requested {
					w.initialize(env, e3)
				}
			}
			if !a.session.Launch.AutoLaunch {
				if a.session.PendingBackup() != "" {
					a.show(a.ensureWindow(shell.Preference))
				} else if !a.session.Settings().Onboarding.Completed {
					a.show(a.ensureWindow(shell.Onboarding))
				} else {
					a.show(a.clipboard)
				}
			}
		})
	}, true)
	hr, _, _ := loader.Call(0, uintptr(unsafe.Pointer(win32.StrToPwstr(dir))), 0, ptr(callback))
	if int32(hr) < 0 {
		return hresultError{"CreateCoreWebView2EnvironmentWithOptions", int32(hr)}
	}
	var m win32.MSG
	for {
		ret, e := win32.GetMessage(&m, 0, 0, 0)
		if ret < 0 {
			return fmt.Errorf("GetMessage: %v", e)
		}
		if ret == 0 {
			return a.err
		}
		win32.TranslateMessage(&m)
		win32.DispatchMessage(&m)
	}
}
func (a *app) callback(fn func()) com.Error {
	if err := checked(fn); err != nil {
		a.err = err
		win32.PostQuitMessage(1)
	}
	return 0
}
func systemDark() *bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	light, _, err := k.GetIntegerValue("AppsUseLightTheme")
	if err != nil {
		return nil
	}
	dark := light == 0
	return &dark
}
func (w *window) refreshDPI() float64 {
	dpi := float64(win32.GetDpiForWindow(w.hwnd)) / 96
	if dpi <= 0 {
		dpi = 1
	}
	w.dpiScale = dpi
	return dpi
}
func (w *window) scale() float64 {
	if w.dpiScale > 0 {
		return w.dpiScale
	}
	return w.refreshDPI()
}
func (w *window) hitClient(x, y float64) bool {
	return hitRect(w.rect, w.label.FitsContent(), x, y)
}
func shadowWndProc(h win32.HWND, m uint32, wp win32.WPARAM, lp win32.LPARAM) win32.LRESULT {
	if m == win32.WM_MOUSEACTIVATE {
		return win32.LRESULT(win32.MA_NOACTIVATE)
	}
	return win32.DefWindowProc(h, m, wp, lp)
}

// 在伴随窗口裁掉两层投影模糊后的内部区域，防止主窗的 HostBackdrop 再采样到自身阴影。
func (l shadowLayout) clip(hwnd win32.HWND) bool {
	r, d := l.cutout, int32(l.diameter)
	hole := win32.CreateRoundRectRgn(int32(r.Min.X), int32(r.Min.Y), int32(r.Max.X), int32(r.Max.Y), d, d)
	if hole == 0 {
		return false
	}
	defer win32.DeleteObject(hole)
	outer := win32.CreateRectRgn(0, 0, int32(l.frame.Dx()), int32(l.frame.Dy()))
	if outer == 0 {
		return false
	}
	// SetWindowRgn 成功后区域归系统所有，只有失败时才由本端释放。
	if win32.CombineRgn(outer, outer, hole, win32.RGN_DIFF) == win32.RGN_ERROR ||
		win32.SetWindowRgn(hwnd, outer, 1) == 0 {
		win32.DeleteObject(outer)
		return false
	}
	return true
}

func (w *window) hideShadow() {
	if w.shadow.visible {
		win32.ShowWindow(w.shadowHwnd, win32.SW_HIDE)
		w.shadow.visible = false
	}
}

func (w *window) syncShadowRect(left, top, right, bottom int32, visible, restack bool) {
	if w.shadowHwnd == 0 || w.scene == nil || w.scene.shadowRoot == nil {
		return
	}
	if !visible || !w.rect.Valid() || right <= left || bottom <= top {
		w.hideShadow()
		return
	}
	layout := windowShadowLayout(w.label, w.rect, w.scale(), right-left, bottom-top)
	sx, sy := left+int32(layout.frame.Min.X), top+int32(layout.frame.Min.Y)
	sw, sh := int32(layout.frame.Dx()), int32(layout.frame.Dy())
	if w.shadow.layout != layout {
		if !layout.clip(w.shadowHwnd) {
			w.hideShadow()
			slog.Warn("companion shadow clip failed", "window", w.label)
			return
		}
		if w.shadow.layout.frame.Size() != layout.frame.Size() {
			w.setSize(w.shadowRoot, winrt.Vector2{X: float32(sw), Y: float32(sh)})
		}
		w.shadow.layout = layout
	}
	flags := win32.SWP_NOACTIVATE
	if !w.shadow.visible {
		flags |= win32.SWP_SHOWWINDOW
	}
	if w.shadow.visible && w.shadow.x == sx && w.shadow.y == sy {
		flags |= win32.SWP_NOMOVE
	}
	if w.shadow.visible && w.shadow.w == sw && w.shadow.h == sh {
		flags |= win32.SWP_NOSIZE
	}
	if w.shadow.visible && !restack && w.shadow.zAfter == w.hwnd {
		flags |= win32.SWP_NOZORDER
	}
	if w.shadow.visible && flags == win32.SWP_NOACTIVATE|win32.SWP_NOMOVE|win32.SWP_NOSIZE|win32.SWP_NOZORDER {
		return
	}
	if ok, _ := win32.SetWindowPos(w.shadowHwnd, w.hwnd, sx, sy, sw, sh, flags); ok == 0 {
		w.hideShadow()
		return
	}
	w.shadow.visible = true
	w.shadow.x, w.shadow.y, w.shadow.w, w.shadow.h = sx, sy, sw, sh
	w.shadow.zAfter = w.hwnd
}
func (w *window) syncShadowVisible(visible, restack bool) {
	if w.shadowHwnd == 0 || w.scene == nil || w.scene.shadowRoot == nil {
		return
	}
	if !visible || !w.rect.Valid() {
		w.syncShadowRect(0, 0, 0, 0, false, restack)
		return
	}
	var r win32.RECT
	win32.GetWindowRect(w.hwnd, &r)
	w.syncShadowRect(r.Left, r.Top, r.Right, r.Bottom, true, restack)
}
func (w *window) syncShadow() {
	w.syncShadowVisible(win32.IsWindowVisible(w.hwnd) != 0, false)
}
func (w *window) beginDrag() {
	if !w.leftDown {
		return
	}
	var pt win32.POINT
	var r win32.RECT
	win32.GetCursorPos(&pt)
	win32.GetWindowRect(w.hwnd, &r)
	w.dragging = true
	w.dragPending = false
	w.dragCursor = pt
	w.dragOrigin = win32.POINT{X: r.Left, Y: r.Top}
	w.dragTarget = w.dragOrigin
	w.dragGeneration++
	w.dragQueued = false
	w.refreshDragMonitor(true)
	w.lastDragCommit = time.Time{}
	w.setSizeMove(true)
	win32.SetCapture(w.hwnd)
}
func (w *window) flushDrag() {
	if !w.dragPending {
		return
	}
	w.dragPending = false
	w.lastDragCommit = time.Now()
	w.moveWithShadow(w.dragTarget.X, w.dragTarget.Y)
}
func (w *window) scheduleDrag(nx, ny int32) {
	w.dragTarget = win32.POINT{X: nx, Y: ny}
	w.dragPending = true
	if w.dragQueued {
		return
	}
	w.refreshDragMonitor(false)
	if w.lastDragCommit.IsZero() || time.Since(w.lastDragCommit) >= w.frameInterval {
		w.flushDrag()
		return
	}
	w.dragQueued = true
	gen := w.dragGeneration
	deadline := w.lastDragCommit.Add(w.frameInterval)
	interval := w.frameInterval
	go func() {
		waitForDragFrame(deadline, interval)
		w.app.postUI(func() {
			if !w.dragging || w.dragGeneration != gen {
				return
			}
			w.dragQueued = false
			w.flushDrag()
		})
	}()
}

func (w *window) refreshDragMonitor(force bool) {
	if !w.dragging {
		return
	}
	mon := win32.MonitorFromWindow(w.hwnd, win32.MONITOR_DEFAULTTONEAREST)
	if force || w.dragMonitor != mon {
		w.dragMonitor = mon
		w.frameInterval = monitorFrameInterval(mon)
	}
}

// 松键时不等待下一次合成，直接使用最终光标位置。
func (w *window) finishDragAtCursor() {
	var pt win32.POINT
	if ok, _ := win32.GetCursorPos(&pt); ok != 0 {
		w.dragTarget = win32.POINT{X: w.dragOrigin.X + pt.X - w.dragCursor.X, Y: w.dragOrigin.Y + pt.Y - w.dragCursor.Y}
		w.dragPending = true
	}
	w.endDrag()
}

func (w *window) endDrag() {
	if !w.dragging {
		return
	}
	w.flushDrag()
	w.dragging = false
	w.dragGeneration++
	w.dragQueued = false
	w.setSizeMove(false)
	if win32.GetCapture() == w.hwnd {
		win32.ReleaseCapture()
	}
}
func (w *window) moveWithShadow(nx, ny int32) {
	if w.shadowHwnd == 0 || !w.shadow.visible {
		win32.SetWindowPos(w.hwnd, 0, nx, ny, 0, 0, win32.SWP_NOSIZE|win32.SWP_NOZORDER|win32.SWP_NOACTIVATE)
		return
	}
	offset := w.shadow.layout.frame.Min
	sx, sy := nx+int32(offset.X), ny+int32(offset.Y)
	oldScale := w.scale()
	if hdwp, _ := win32.BeginDeferWindowPos(2); hdwp != 0 {
		hdwp, _ = win32.DeferWindowPos(hdwp, w.hwnd, 0, nx, ny, 0, 0, win32.SWP_NOSIZE|win32.SWP_NOZORDER|win32.SWP_NOACTIVATE)
		if hdwp != 0 {
			hdwp, _ = win32.DeferWindowPos(hdwp, w.shadowHwnd, 0, sx, sy, 0, 0, win32.SWP_NOSIZE|win32.SWP_NOZORDER|win32.SWP_NOACTIVATE)
		}
		if hdwp != 0 {
			w.inDeferShadow = true
			ok, _ := win32.EndDeferWindowPos(hdwp)
			w.inDeferShadow = false
			if ok != 0 {
				w.shadow.x, w.shadow.y = sx, sy
				if oldScale != w.scale() {
					w.syncShadow()
				}
				return
			}
		}
	}
	win32.SetWindowPos(w.hwnd, 0, nx, ny, 0, 0, win32.SWP_NOSIZE|win32.SWP_NOZORDER|win32.SWP_NOACTIVATE)
	w.syncShadow()
}
func (w *window) resize() {
	var r win32.RECT
	win32.GetClientRect(w.hwnd, &r)
	scale := w.scale()
	if r == w.lastSize && w.lastScale == scale && w.boundController == w.controller {
		return
	}
	w.lastSize, w.lastScale, w.boundController = r, scale, w.controller
	size := winrt.Vector2{X: float32(r.Right), Y: float32(r.Bottom)}
	w.setSize(w.root, size)
	w.setSize(w.panel, size)
	w.setSize(w.web, size)
	if !w.label.FitsContent() {
		w.rect = shell.Rect{Width: float64(r.Right) / scale, Height: float64(r.Bottom) / scale}
		w.place(w.rect, shell.PanelRadius, scale)
	} else {
		w.place(w.rect, shell.PreviewRadius, scale)
	}
	if w.controller != nil {
		if hr := w.setBounds(w.controller, wv2.TagRECT(r)); hr < 0 {
			w.boundController = nil
		}
	}
	w.syncShadow()
	w.app.updateHitSnapshot()
}
func (w *window) SyncPreviewGlass(r shell.Rect, radius float64) {
	if w.label.FitsContent() {
		w.rect = r
		w.place(r, radius, w.scale())
		w.syncShadow()
		w.app.updateHitSnapshot()
	}
}
func (w *window) Emit(label shell.WindowLabel, name string, data json.RawMessage) error {
	if label != w.label || w.view == nil {
		return errors.New("window unavailable")
	}
	b, err := shell.Event(name, data)
	if err != nil {
		return err
	}
	if hr := w.view.PostWebMessageAsJson(string(b)); hr < 0 {
		return hresultError{"PostWebMessageAsJson", int32(hr)}
	}
	return nil
}

const (
	captionTimer = 3
	pasteTimer   = 4
)

func (a *app) startClipboardWorker() {
	a.captureWake = make(chan struct{}, 1)
	a.captureStop = make(chan struct{})
	a.captureDone = make(chan struct{})
	go func() {
		// 剪贴板位图编码、文件图标提取（SHGetFileInfoW）与 SQLite 入库全部在后台单线程串行执行。
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(a.captureDone)
		if win32.CoInitializeEx(nil, win32.COINIT_APARTMENTTHREADED) >= 0 {
			defer win32.CoUninitialize()
		}
		var retry *time.Timer
		stopTimer := func() {
			if retry != nil {
				if !retry.Stop() {
					select {
					case <-retry.C:
					default:
					}
				}
				retry = nil
			}
		}
		defer stopTimer()
		for {
			var retryC <-chan time.Time
			if retry != nil {
				retryC = retry.C
			}
			select {
			case <-a.captureStop:
				return
			case <-a.captureWake:
				stopTimer()
			case <-retryC:
				retry = nil
			}
			a.captureMu.Lock()
			req := a.captureReq
			a.captureMu.Unlock()
			if !req.valid || a.board == nil || a.session == nil {
				continue
			}
			changed, delay, err := a.session.PollClipboardOrigin(a.board, req.seq, req.origin, time.Now())
			if err != nil {
				slog.Warn("clipboard read", "error", err)
			}
			if changed {
				a.postUI(a.changed)
			}
			if delay > 0 {
				retry = time.NewTimer(delay)
			}
		}
	}()
}

func (a *app) stopClipboardWorker() {
	if a.captureStop != nil {
		close(a.captureStop)
		<-a.captureDone
		a.captureStop = nil
		a.captureDone = nil
	}
}

func (a *app) captureClipboard() {
	if a.board == nil || a.session == nil {
		return
	}
	seq := a.board.Sequence()
	var origin storage.Origin
	collect := !a.session.Paused()
	if collect {
		origin = a.board.Foreground()
	}
	a.captureMu.Lock()
	if a.captureReq.seq != seq || !collect {
		a.captureReq = captureRequest{seq: seq, origin: origin, valid: collect}
	}
	a.captureMu.Unlock()
	select {
	case a.captureWake <- struct{}{}:
	default:
	}
}

func (a *app) cancelPaste() {
	if a.pendingPaste != nil {
		a.pendingPaste = nil
		if a.clipboard != nil {
			win32.KillTimer(a.clipboard.hwnd, pasteTimer)
		}
	}
}

func (a *app) finishPaste(target win32.HWND, next *desktop.Caption, err error) {
	if err == nil {
		a.clipboard.trace("paste_sent")
		if next != nil {
			a.session.ScheduleCaption(next, a.board, func() bool { return native.Target() == target }, func() error { return native.PasteFocused(target) })
			win32.SetTimer(a.clipboard.hwnd, captionTimer, uint32(desktop.CaptionDelay.Milliseconds()), 0)
		}
		return
	}
	lang := i18n.Language(a.session.Settings().Appearance.Language)
	a.show(a.clipboard)
	a.report(a.clipboard, fmt.Errorf("%s · %w", lang.Text("已复制，未能粘贴到目标窗口", "Copied, but could not paste into the target window"), err))
}

func (a *app) beginPaste(target win32.HWND, next *desktop.Caption, seq uint64) {
	a.cancelPaste()
	if seq == 0 || a.board.Sequence() != seq {
		a.finishPaste(target, next, errors.New("剪贴板内容已变化，已取消粘贴"))
		return
	}
	if err := native.BeginPaste(target); err != nil {
		a.finishPaste(target, next, err)
		return
	}
	now := time.Now()
	altDeadline := now.Add(180 * time.Millisecond)
	focusDeadline := now.Add(520 * time.Millisecond)
	if done, err := native.TryPasteSequence(target, seq, now, altDeadline, focusDeadline); done {
		a.finishPaste(target, next, err)
		return
	}
	a.pendingPaste = &pasteJob{
		seq:           seq,
		target:        target,
		next:          next,
		altDeadline:   altDeadline,
		focusDeadline: focusDeadline,
	}
	if id, err := win32.SetTimer(a.clipboard.hwnd, pasteTimer, 15, 0); id == 0 {
		a.cancelPaste()
		a.finishPaste(target, next, err)
	}
}

func (a *app) stepPaste() {
	job := a.pendingPaste
	if job == nil {
		win32.KillTimer(a.clipboard.hwnd, pasteTimer)
		return
	}
	if done, err := native.TryPasteSequence(job.target, job.seq, time.Now(), job.altDeadline, job.focusDeadline); done {
		a.cancelPaste()
		a.finishPaste(job.target, job.next, err)
	}
}

// LPARAM 也可能是数值。仅在已知携带结构体的同步窗口消息中复制，
// 不将任意整数解释为 Go 指针，不让系统缓冲区逃逸到异步回调。
var moveMemory = windows.NewLazySystemDLL("ntdll.dll").NewProc("RtlMoveMemory")

func readWindowParam[T win32.WINDOWPOS | win32.MINMAXINFO | win32.RECT](lp win32.LPARAM) (value T) {
	if lp != 0 {
		moveMemory.Call(uintptr(unsafe.Pointer(&value)), lp, unsafe.Sizeof(value))
	}
	return value
}

func (a *app) wndProc(h win32.HWND, m uint32, wp win32.WPARAM, lp win32.LPARAM) win32.LRESULT {
	w := a.windows[h]
	if w == nil {
		return win32.DefWindowProc(h, m, wp, lp)
	}
	switch m {
	case win32.WM_SHOWWINDOW:
		if wp == 0 {
			w.endDrag()
			if w.requested && !w.awaitingReady {
				w.cancelOpening()
				w.notifyHiddenState()
			}
		} else {
			// 隐藏期间可能换过会话或修改过主题/透明设置。已有实时笔刷且未标脏时直接复用。
			if a.dark != nil && w.look.dark != *a.dark {
				w.appearance()
			}
			w.refreshBrush(float32(w.scale()), w.brushDirty, true)
			w.brushDirty = false
		}
		w.syncShadowVisible(wp != 0, true)
		if w.label == shell.Clipboard && wp == 0 {
			a.interactiveID.Store(0)
			a.hooks.set(false, false)
		}
	case uiCallbackMessage:
		a.drainUI()
		return 0
	case navMessage:
		if w.view != nil && w.requested && !w.awaitingReady && uint64(lp) == w.opening.OpenID && win32.IsWindowVisible(h) != 0 {
			key, _ := json.Marshal(navKeys[uint32(wp)])
			w.Emit(w.label, "navigation", key)
		}
		return 0
	case outsideMessage:
		if w.label == shell.Clipboard && uint64(lp) == w.opening.OpenID {
			a.hideClipboard(false)
		}
		return 0
	case win32.WM_CLIPBOARDUPDATE:
		if a.board == nil {
			return 0
		}
		a.captureClipboard()
		return 0
	case win32.WM_TIMER:
		switch wp {
		case pasteTimer:
			a.stepPaste()
			return 0
		case captionTimer:
			win32.KillTimer(h, captionTimer)
			a.session.FinishCaption()
			return 0
		}
		if a.session != nil && a.session.SearchUpdated() {
			a.changed()
		}
		if a.session != nil {
			a.releaseIdle()
		}
		if a.session != nil {
			a.pollPlugin()
			for _, event := range a.session.PollVision() {
				if target := a.byLabel(event.Label); target != nil && target.view != nil {
					data, _ := json.Marshal(event)
					target.Emit(target.label, "visionChanged", data)
				}
			}
			a.session.Tick(func(r instance.Request) {
				if r.Backup != "" {
					a.show(a.ensureWindow(shell.Preference))
				} else {
					a.show(a.clipboard)
				}
			})
		}
		if a.session != nil {
			if u := a.session.PollUpdate(); u != nil {
				w := a.byLabel(shell.Update)
				if u.Present {
					w = a.ensureWindow(shell.Update)
					a.show(w)
				}
				if w != nil && w.view != nil {
					data, _ := json.Marshal(u)
					w.Emit(w.label, "release", data)
				}
			}
		}
		return 0
	case win32.WM_HOTKEY:
		switch wp {
		case 1, 3:
			a.toggle()
		case 2:
			a.show(a.ensureWindow(shell.Preference))
		default:
			a.runPlugin(int(wp))
		}
		return 0
	case trayMessage:
		a.trayEvent(uint32(lp))
		return 0
	case win32.WM_SETTINGCHANGE:
		a.animEnabled = systemAnimationsEnabled()
		visible := win32.IsWindowVisible(h) != 0
		if dark := systemDark(); dark != nil && a.appearance.Theme == "auto" {
			a.dark = dark
			if w.look.dark != *dark {
				if visible {
					w.appearance()
				} else {
					w.brushDirty = true
				}
			}
		}
		policy := backdropPolicy()
		if policy != w.policy {
			if visible {
				w.applyBrush(w.blurDPI, true)
			} else {
				w.brushDirty = true
			}
		}
	case win32.WM_DWMCOMPOSITIONCHANGED:
		if win32.IsWindowVisible(h) != 0 {
			w.applyBrush(w.blurDPI, true)
		} else {
			w.brushDirty = true
		}
	case uninstallMessage:
		win32.PostQuitMessage(0)
		return 0
	case win32.WM_CLOSE:
		w.closeWindow()
		return 0
	case win32.WM_DPICHANGED:
		w.refreshDPI()
		w.refreshDragMonitor(true)
		if lp == 0 {
			break
		}
		suggested := readWindowParam[win32.RECT](lp)
		win32.SetWindowPos(h, 0, suggested.Left, suggested.Top, suggested.Right-suggested.Left, suggested.Bottom-suggested.Top, win32.SWP_NOZORDER|win32.SWP_NOACTIVATE)
		w.resize()
		return 0
	case win32.WM_DISPLAYCHANGE:
		w.refreshDragMonitor(true)
	case win32.WM_ENTERSIZEMOVE:
		w.setSizeMove(true)
		return 0
	case win32.WM_EXITSIZEMOVE:
		w.setSizeMove(false)
		w.syncShadow()
		return 0
	case win32.WM_SIZE:
		w.resize()
		return 0
	case win32.WM_MOVE:
		if w.controller != nil {
			w.controller.NotifyParentWindowPositionChanged()
		}
		return 0
	case win32.WM_WINDOWPOSCHANGING:
		if !w.inDeferShadow && w.shadowHwnd != 0 && w.shadow.visible && lp != 0 {
			pos := readWindowParam[win32.WINDOWPOS](lp)
			if pos.Flags&(win32.SWP_NOMOVE|win32.SWP_NOSIZE) != (win32.SWP_NOMOVE | win32.SWP_NOSIZE) {
				var cur win32.RECT
				win32.GetWindowRect(h, &cur)
				left, top := cur.Left, cur.Top
				width, height := cur.Right-cur.Left, cur.Bottom-cur.Top
				if pos.Flags&win32.SWP_NOMOVE == 0 {
					left, top = pos.X, pos.Y
				}
				if pos.Flags&win32.SWP_NOSIZE == 0 {
					width, height = pos.Cx, pos.Cy
				}
				w.syncShadowRect(left, top, left+width, top+height, true, pos.Flags&win32.SWP_NOZORDER == 0)
			}
		}
	case win32.WM_WINDOWPOSCHANGED:
		if !w.inDeferShadow {
			pos := readWindowParam[win32.WINDOWPOS](lp)
			restack := lp == 0 || pos.Flags&win32.SWP_NOZORDER == 0
			w.syncShadowVisible(win32.IsWindowVisible(h) != 0, restack)
		}
	case win32.WM_GETMINMAXINFO:
		if w.label == shell.Clipboard && lp != 0 {
			info := readWindowParam[win32.MINMAXINFO](lp)
			scale := w.scale()
			info.PtMinTrackSize.X = int32(math.Round(420 * scale))
			info.PtMinTrackSize.Y = int32(math.Round(320 * scale))
			moveMemory.Call(lp, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info))
			return 0
		}
	case win32.WM_CAPTURECHANGED:
		w.leftDown = false
		if w.dragging {
			w.endDrag()
		}
		return 0
	case win32.WM_MOUSELEAVE:
		w.trackingMouse = false
		if w.comp != nil {
			w.comp.SendMouseInput(int32(m), 0, 0, wv2.TagPOINT{})
		}
		return 0
	case win32.WM_MOUSEACTIVATE:
		ex, _ := win32.GetWindowLongPtrW(h, win32.GWL_EXSTYLE)
		if ex&uintptr(win32.WS_EX_NOACTIVATE) != 0 {
			return win32.LRESULT(win32.MA_NOACTIVATE)
		}
	case win32.WM_SETFOCUS:
		if w.controller != nil {
			w.controller.MoveFocus(0)
		}
	case win32.WM_SETCURSOR:
		if w.dragging {
			return 1
		}
		if uint32(lp)&0xffff == uint32(win32.HTCLIENT) && w.comp != nil {
			var c win32.HICON
			if w.comp.GetCursor(&c) >= 0 && c != 0 {
				win32.SetCursor(c)
				return 1
			}
		}
	case win32.WM_NCHITTEST:
		if w.hiding || w.awaitingReady {
			return ^uintptr(0)
		}
		p := win32.POINT{X: int32(int16(lp)), Y: int32(int16(lp >> 16))}
		win32.ScreenToClient(h, &p)
		x, y := float64(p.X)/w.scale(), float64(p.Y)/w.scale()
		if !w.hitClient(x, y) {
			return ^uintptr(0)
		}
		if w.label == shell.Clipboard {
			if x > w.rect.X+w.rect.Width-16 && y > w.rect.Y+w.rect.Height-16 {
				return win32.LRESULT(win32.HTBOTTOMRIGHT)
			}
			// 主面板左侧拖拽标与顶栏上缘留白直走原生 HTCAPTION，兼顾低延迟与 RDP 输入兼容。
			if y < 10 || (x < 42 && y < 52) {
				return win32.LRESULT(win32.HTCAPTION)
			}
		} else if !w.label.FitsContent() && y < 54 && x < w.rect.Width-66 {
			// 次级窗口标题栏（避开右侧内置关闭按钮）直接走原生 HTCAPTION，避免选字并保证可靠拖动。
			return win32.LRESULT(win32.HTCAPTION)
		}
	case win32.WM_MOUSEMOVE, win32.WM_LBUTTONDOWN, win32.WM_LBUTTONUP, win32.WM_RBUTTONDOWN, win32.WM_RBUTTONUP, win32.WM_MBUTTONDOWN, win32.WM_MBUTTONUP, win32.WM_MOUSEWHEEL, win32.WM_MOUSEHWHEEL:
		if m == win32.WM_LBUTTONDOWN {
			w.leftDown = true
		} else if m == win32.WM_LBUTTONUP {
			w.leftDown = false
		}
		if w.dragging {
			if m == win32.WM_MOUSEMOVE {
				if wp&uintptr(win32.MK_LBUTTON) == 0 {
					w.finishDragAtCursor()
				} else {
					var pt win32.POINT
					win32.GetCursorPos(&pt)
					nx := w.dragOrigin.X + (pt.X - w.dragCursor.X)
					ny := w.dragOrigin.Y + (pt.Y - w.dragCursor.Y)
					w.scheduleDrag(nx, ny)
				}
				return 0
			}
			if m == win32.WM_LBUTTONUP {
				w.finishDragAtCursor()
				return 0
			}
		}
		if w.comp != nil {
			if m == win32.WM_MOUSEMOVE && !w.trackingMouse {
				t := win32.TRACKMOUSEEVENT{DwFlags: win32.TME_LEAVE, HwndTrack: h}
				t.CbSize = uint32(unsafe.Sizeof(t))
				ok, _ := win32.TrackMouseEvent(&t)
				w.trackingMouse = ok != 0
			}
			if m == win32.WM_LBUTTONDOWN || m == win32.WM_MBUTTONDOWN {
				win32.SetCapture(h)
			}
			if (m == win32.WM_LBUTTONUP || m == win32.WM_MBUTTONUP) && win32.GetCapture() == h {
				win32.ReleaseCapture()
			}
			p := win32.POINT{X: int32(int16(lp)), Y: int32(int16(lp >> 16))}
			if m == win32.WM_MOUSEWHEEL || m == win32.WM_MOUSEHWHEEL {
				win32.ScreenToClient(h, &p)
			}
			w.comp.SendMouseInput(int32(m), int32(wp&0xffff), uint32(int32(int16(wp>>16))), wv2.TagPOINT(p))
		}
		return 0
	}
	return win32.DefWindowProc(h, m, wp, lp)
}
