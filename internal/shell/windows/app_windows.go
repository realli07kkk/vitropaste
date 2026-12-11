//go:build !cgo

package windows

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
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
	router  http.Handler
	windows map[win32.HWND]*window
	preview *window
	err     error
	dark    *bool
}

var _ shell.Window = (*window)(nil)

type window struct {
	app   *app
	hwnd  win32.HWND
	label shell.WindowLabel
	*scene
	comp          *wv2.ICoreWebView2CompositionController
	controller    *wv2.ICoreWebView2Controller
	setBounds     func(*wv2.ICoreWebView2Controller, wv2.TagRECT) int32
	view          *wv2.ICoreWebView2
	rect          shell.Rect
	trackingMouse bool
}

func Run(router http.Handler) error {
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
	a := &app{router: router, dark: systemDark(), windows: make(map[win32.HWND]*window)}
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
		for _, label := range []shell.WindowLabel{shell.Clipboard, shell.Preview} {
			x, y, width, height := 160, 120, 420, 540
			if label == shell.Preview {
				x, y, width, height = 490, 170, 360, 310
			}
			h, e := win32.CreateWindowEx(win32.WS_EX_NOREDIRECTIONBITMAP|win32.WS_EX_NOACTIVATE|win32.WS_EX_TOOLWINDOW, class, win32.StrToPwstr(shell.Name), win32.WS_POPUP, int32(float64(x)*dpi), int32(float64(y)*dpi), int32(float64(width)*dpi), int32(float64(height)*dpi), 0, 0, inst, nil)
			if h == 0 {
				a.err = fmt.Errorf("CreateWindowEx: %v", e)
				return
			}
			enabled := int32(1)
			hr, _, _ := windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute").Call(uintptr(h), 17, uintptr(unsafe.Pointer(&enabled)), 4)
			w := &window{hwnd: h, app: a, label: label, scene: newScene(c, h, int32(hr) >= 0, label)}
			a.windows[h] = w
			if label == shell.Preview {
				a.preview = w
			}
			w.resize()
		}
	})
	defer func() {
		for _, w := range a.windows {
			if w.controller != nil {
				w.controller.Close()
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
	dir, err := paths.DevWebViewDir()
	if err != nil {
		return err
	}
	callback := wv2.NewICoreWebView2CreateCoreWebView2EnvironmentCompletedHandlerByFunc(func(hr com.Error, env *wv2.ICoreWebView2Environment) com.Error {
		return a.callback(func() {
			check("WebView2 environment", int32(hr))
			scope.AddComPtr(env, true)
			e3 := qi[wv2.ICoreWebView2Environment3](env, &wv2.IID_ICoreWebView2Environment3)
			for _, w := range a.windows {
				w.initialize(env, e3)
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
	if w.label == shell.Clipboard {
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
	if w.label == shell.Preview {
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
	case win32.WM_SETTINGCHANGE:
		if dark := systemDark(); dark != nil {
			a.dark = dark
			for _, target := range a.windows {
				target.appearance()
			}
		}
	case win32.WM_CLOSE:
		if w.label == shell.Preview {
			win32.ShowWindow(h, win32.SW_HIDE)
		} else {
			win32.PostQuitMessage(0)
		}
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
		return win32.LRESULT(win32.MA_NOACTIVATE)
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
		if w.label == shell.Preview {
			r = shell.PreviewRadius
		}
		dx := max(w.rect.X+r-x, 0, x-(w.rect.X+w.rect.Width-r))
		dy := max(w.rect.Y+r-y, 0, y-(w.rect.Y+w.rect.Height-r))
		if dx*dx+dy*dy > r*r || !w.rect.Valid() {
			return ^uintptr(0)
		}
		if w.label == shell.Clipboard && y < 48 && x < w.rect.Width-130 {
			return win32.LRESULT(win32.HTCAPTION)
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
