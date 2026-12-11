//go:build !cgo

package windows

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/realli07kkk/vitropaste/internal/desktop"
	"github.com/realli07kkk/vitropaste/internal/instance"
	native "github.com/realli07kkk/vitropaste/internal/platform/windows"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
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

type app struct {
	winVHook  win32.HHOOK
	winVProc  uintptr
	hooks     panelHooks
	env       *wv2.ICoreWebView2Environment
	e3        *wv2.ICoreWebView2Environment3
	router    http.Handler
	windows   map[win32.HWND]*window
	err       error
	dark      *bool
	session   *desktop.Session
	board     *native.Board
	clipboard *window
	target    win32.HWND
	tray      win32.NOTIFYICONDATAW
	recording bool
	last      uint64
}

var _ shell.Window = (*window)(nil)

type window struct {
	life                    *com.Scope
	hiddenAt                time.Time
	initializing, requested bool
	app                     *app
	hwnd                    win32.HWND
	label                   shell.WindowLabel
	*scene
	comp          *wv2.ICoreWebView2CompositionController
	controller    *wv2.ICoreWebView2Controller
	setBounds     func(*wv2.ICoreWebView2Controller, wv2.TagRECT) int32
	view          *wv2.ICoreWebView2
	rect          shell.Rect
	trackingMouse bool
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
	a := &app{dark: systemDark(), windows: make(map[win32.HWND]*window)}
	err = checked(func() {
		dispatcher()
		c := compositor()
		check("SetCurrentProcessExplicitAppUserModelID", int32(win32.SetCurrentProcessExplicitAppUserModelID(win32.StrToPwstr(shell.AppID))))
		class := win32.StrToPwstr("VitroPastePanel")
		inst, _ := win32.GetModuleHandle(nil)
		wc := win32.WNDCLASSEX{HInstance: inst, LpszClassName: class, LpfnWndProc: syscall.NewCallback(a.wndProc)}
		wc.CbSize = uint32(unsafe.Sizeof(wc))
		wc.HCursor, _ = win32.LoadCursor(0, win32.IDC_ARROW)
		if atom, e := win32.RegisterClassEx(&wc); atom == 0 {
			a.err = fmt.Errorf("RegisterClassEx: %v", e)
			return
		}
		dpi := float64(win32.GetDpiForSystem()) / 96
		for _, spec := range shell.Windows {
			label := spec.Label
			x, y, width, height := 160, 120, spec.Width, spec.Height
			if label == shell.Preview {
				x, y = 490, 170
			}
			ex := win32.WS_EX_NOREDIRECTIONBITMAP | win32.WS_EX_TOOLWINDOW
			if !spec.Focusable {
				ex |= win32.WS_EX_NOACTIVATE
			}
			h, e := win32.CreateWindowEx(ex, class, win32.StrToPwstr(shell.Name), win32.WS_POPUP, int32(float64(x)*dpi), int32(float64(y)*dpi), int32(float64(width)*dpi), int32(float64(height)*dpi), 0, 0, inst, nil)
			if h == 0 {
				a.err = fmt.Errorf("CreateWindowEx: %v", e)
				return
			}
			enabled := int32(1)
			hr, _, _ := windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute").Call(uintptr(h), 17, uintptr(unsafe.Pointer(&enabled)), 4)
			w := &window{hwnd: h, app: a, label: label, scene: newScene(c, h, int32(hr) >= 0, label)}
			a.windows[h] = w
			if label == shell.Clipboard {
				a.clipboard = w
			}
			w.resize()
		}
	})
	defer func() {
		for _, w := range a.windows {
			if w.controller != nil {
				w.controller.Close()
				if w.life != nil {
					w.life.Clear()
				}
			}
			delete(a.windows, w.hwnd)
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
				if a.session.PendingBackup != "" {
					a.show(a.byLabel(shell.Preference))
				} else if !a.session.Settings().Onboarding.Completed {
					a.show(a.byLabel(shell.Onboarding))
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
func (w *window) scale() float64 { return float64(win32.GetDpiForWindow(w.hwnd)) / 96 }
func (w *window) resize() {
	var r win32.RECT
	win32.GetClientRect(w.hwnd, &r)
	scale := w.scale()
	size := winrt.Vector2{X: float32(r.Right), Y: float32(r.Bottom)}
	w.setSize(w.root, size)
	w.setSize(w.web, size)
	if !w.label.FitsContent() {
		w.rect = shell.Rect{Width: float64(r.Right) / scale, Height: float64(r.Bottom) / scale}
		w.place(w.rect, shell.PanelRadius, scale)
	} else {
		w.place(w.rect, shell.PreviewRadius, scale)
	}
	if w.controller != nil {
		w.setBounds(w.controller, wv2.TagRECT(r))
	}
}
func (w *window) SyncPreviewGlass(r shell.Rect, radius float64) {
	if w.label.FitsContent() {
		w.rect = r
		w.place(r, radius, w.scale())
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
func (a *app) wndProc(h win32.HWND, m uint32, wp win32.WPARAM, lp win32.LPARAM) win32.LRESULT {
	w := a.windows[h]
	if w == nil {
		return win32.DefWindowProc(h, m, wp, lp)
	}
	switch m {
	case win32.WM_SHOWWINDOW:
		if wp == 0 && w.label == shell.Preview && w.view != nil {
			w.Emit(w.label, "hidden", nil)
		}
		if w.label == shell.Clipboard {
			a.hooks.set(wp != 0, false)
			if wp == 0 && a.session != nil {
				var rect win32.RECT
				win32.GetWindowRect(h, &rect)
				a.session.Remember(w.label, shell.Rect{X: float64(rect.Left), Y: float64(rect.Top), Width: float64(rect.Right - rect.Left), Height: float64(rect.Bottom - rect.Top)})
				if w.view != nil {
					w.Emit(w.label, "hidden", nil)
				}
			}
		}
	case navMessage:
		if w.view != nil && win32.IsWindowVisible(h) != 0 {
			key, _ := json.Marshal(navKeys[uint32(wp)])
			w.Emit(w.label, "navigation", key)
		}
		return 0
	case outsideMessage:
		if w.label == shell.Clipboard {
			a.hideClipboard()
		}
		return 0
	case win32.WM_CLIPBOARDUPDATE:
		if a.board == nil {
			return 0
		}
		if seq := a.board.Sequence(); seq != a.last {
			a.last = seq
			r, err := a.session.Capture(context.Background(), a.board)
			if err != nil {
				slog.Warn("clipboard read", "error", err)
			} else if r.ID != "" {
				a.changed()
			}
		}
		return 0
	case win32.WM_TIMER:
		if a.session != nil && a.session.SearchUpdated() {
			a.changed()
		}
		if a.session != nil {
			a.releaseIdle()
		}
		if a.session != nil {
			a.session.Tick(func(r instance.Request) {
				if r.Backup != "" {
					a.show(a.byLabel(shell.Preference))
				} else {
					a.show(a.clipboard)
				}
			})
		}
		if a.session != nil {
			if u := a.session.PollUpdate(); u != nil && u.Present {
				w := a.byLabel(shell.Update)
				a.show(w)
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
			a.show(a.byLabel(shell.Preference))
		}
		return 0
	case trayMessage:
		a.trayEvent(uint32(lp))
		return 0
	case win32.WM_SETTINGCHANGE:
		if dark := systemDark(); dark != nil && a.session != nil && a.session.Settings().Appearance.Theme == "auto" {
			a.dark = dark
			for _, target := range a.windows {
				target.appearance()
			}
		}
	case uninstallMessage:
		win32.PostQuitMessage(0)
		return 0
	case win32.WM_CLOSE:
		if w == a.clipboard {
			a.hideClipboard()
		} else {
			if (w.label == shell.Preference || w.label == shell.Onboarding) && a.recording {
				a.setShortcutRecording(false, nil)
			}
			win32.ShowWindow(h, win32.SW_HIDE)
		}
		return 0
	case win32.WM_DPICHANGED:
		suggested := (*win32.RECT)(unsafe.Pointer(lp))
		win32.SetWindowPos(h, 0, suggested.Left, suggested.Top, suggested.Right-suggested.Left, suggested.Bottom-suggested.Top, win32.SWP_NOZORDER|win32.SWP_NOACTIVATE)
		w.resize()
		return 0
	case win32.WM_SIZE:
		w.resize()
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
		if w.comp != nil {
			var c win32.HICON
			if w.comp.GetCursor(&c) >= 0 && c != 0 {
				win32.SetCursor(c)
				return 1
			}
		}
	case win32.WM_NCHITTEST:
		p := win32.POINT{X: int32(int16(lp)), Y: int32(int16(lp >> 16))}
		win32.ScreenToClient(h, &p)
		x, y := float64(p.X)/w.scale(), float64(p.Y)/w.scale()
		r := float64(shell.PanelRadius)
		if w.label.FitsContent() {
			r = shell.PreviewRadius
		}
		dx := max(w.rect.X+r-x, 0, x-(w.rect.X+w.rect.Width-r))
		dy := max(w.rect.Y+r-y, 0, y-(w.rect.Y+w.rect.Height-r))
		if dx*dx+dy*dy > r*r || !w.rect.Valid() {
			return ^uintptr(0)
		}
		if w.label == shell.Clipboard && x > w.rect.Width-16 && y > w.rect.Height-16 {
			return win32.LRESULT(win32.HTBOTTOMRIGHT)
		}
	case win32.WM_MOUSEMOVE, win32.WM_LBUTTONDOWN, win32.WM_LBUTTONUP, win32.WM_RBUTTONDOWN, win32.WM_RBUTTONUP, win32.WM_MOUSEWHEEL, win32.WM_MOUSEHWHEEL:
		if w.comp != nil {
			if m == win32.WM_MOUSEMOVE && !w.trackingMouse {
				t := win32.TRACKMOUSEEVENT{DwFlags: win32.TME_LEAVE, HwndTrack: h}
				t.CbSize = uint32(unsafe.Sizeof(t))
				ok, _ := win32.TrackMouseEvent(&t)
				w.trackingMouse = ok != 0
			}
			if m == win32.WM_LBUTTONDOWN {
				win32.SetCapture(h)
			}
			if m == win32.WM_LBUTTONUP && win32.GetCapture() == h {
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
