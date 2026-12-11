//go:build !cgo

package windows

import (
	"encoding/json"
	"net/http"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/zzl/go-com/com"
	"github.com/zzl/go-webview2/wv2"
	"github.com/zzl/go-win32api/v2/win32"
)

func (w *window) initialize(env *wv2.ICoreWebView2Environment, e3 *wv2.ICoreWebView2Environment3) {
	handler := wv2.NewICoreWebView2CreateCoreWebView2CompositionControllerCompletedHandlerByFunc(func(hr com.Error, comp *wv2.ICoreWebView2CompositionController) com.Error {
		return w.app.callback(func() {
			check("Create composition controller", int32(hr))
			com.GetContext().GetCurrentScope().AddComPtr(comp, true)
			w.comp = comp
			w.controller = qi[wv2.ICoreWebView2Controller](comp, &wv2.IID_ICoreWebView2Controller)
			purego.RegisterFunc(&w.setBounds, (*w.controller.LpVtbl)[6])
			c2 := qi[wv2.ICoreWebView2Controller2](comp, &wv2.IID_ICoreWebView2Controller2)
			check("transparent WebView", int32(c2.SetDefaultBackgroundColor(wv2.COREWEBVIEW2_COLOR{})))
			check("RootVisualTarget", int32(comp.SetRootVisualTarget(w.webTarget.GetIUnknown())))
			check("get WebView", int32(w.controller.GetCoreWebView2(&w.view)))
			com.AddToScope(w.view)
			w.resize()
			w.bind(env)
			path := "/"
			if w.label == shell.Preview {
				path = "/preview"
			}
			check("Navigate", int32(w.view.Navigate(shell.WindowsOrigin+path)))
			check("SetIsVisible", int32(w.controller.SetIsVisible(1)))
			if w.label == shell.Clipboard {
				win32.ShowWindow(w.hwnd, win32.SW_SHOWNOACTIVATE)
			}
		})
	}, true)
	check("CreateCoreWebView2CompositionController", int32(e3.CreateCoreWebView2CompositionController(w.hwnd, handler)))
}
func comString(get func(*win32.PWSTR) com.Error) string {
	var p win32.PWSTR
	check("WebView string", int32(get(&p)))
	defer win32.CoTaskMemFree(unsafe.Pointer(p))
	return win32.PwstrToStr(p)
}
func (w *window) bind(env *wv2.ICoreWebView2Environment) {
	var token wv2.EventRegistrationToken
	cursor := wv2.NewICoreWebView2CursorChangedEventHandlerByFunc(func(comp *wv2.ICoreWebView2CompositionController, _ *win32.IUnknown) com.Error {
		var p win32.POINT
		win32.GetCursorPos(&p)
		if win32.WindowFromPoint(p) == w.hwnd {
			var c win32.HICON
			if comp.GetCursor(&c) >= 0 {
				win32.SetCursor(c)
			}
		}
		return 0
	}, true)
	check("CursorChanged", int32(w.comp.Add_CursorChanged(cursor, &token)))
	check("AddWebResourceRequestedFilter", int32(w.view.AddWebResourceRequestedFilter(shell.WindowsOrigin+"/*", wv2.COREWEBVIEW2_WEB_RESOURCE_CONTEXT.COREWEBVIEW2_WEB_RESOURCE_CONTEXT_ALL)))
	resource := wv2.NewICoreWebView2WebResourceRequestedEventHandlerByFunc(func(_ *wv2.ICoreWebView2, args *wv2.ICoreWebView2WebResourceRequestedEventArgs) com.Error {
		return w.app.callback(func() {
			var req *wv2.ICoreWebView2WebResourceRequest
			check("get request", int32(args.GetRequest(&req)))
			defer req.Release()
			rec := shell.Resource(w.app.router, shell.WindowsOrigin, comString(req.GetMethod), comString(req.GetUri))
			b := rec.Body.Bytes()
			stream := win32.SHCreateMemStream(unsafe.SliceData(b), uint32(len(b)))
			if stream == nil {
				panic(hresultError{"SHCreateMemStream", int32(win32.E_OUTOFMEMORY)})
			}
			defer stream.Release()
			var response *wv2.ICoreWebView2WebResourceResponse
			var headers strings.Builder
			rec.Header().Write(&headers)
			check("CreateWebResourceResponse", int32(env.CreateWebResourceResponse(stream, int32(rec.Code), http.StatusText(rec.Code), headers.String(), &response)))
			defer response.Release()
			check("SetResponse", int32(args.SetResponse(response)))
		})
	}, true)
	check("WebResourceRequested", int32(w.view.Add_WebResourceRequested(resource, &token)))
	nav := wv2.NewICoreWebView2NavigationStartingEventHandlerByFunc(func(_ *wv2.ICoreWebView2, args *wv2.ICoreWebView2NavigationStartingEventArgs) com.Error {
		return w.app.callback(func() {
			if !shell.LocalURL(shell.WindowsOrigin, comString(args.GetUri)) {
				args.SetCancel(1)
			}
		})
	}, true)
	check("NavigationStarting", int32(w.view.Add_NavigationStarting(nav, &token)))
	messages := wv2.NewICoreWebView2WebMessageReceivedEventHandlerByFunc(func(_ *wv2.ICoreWebView2, args *wv2.ICoreWebView2WebMessageReceivedEventArgs) com.Error {
		return w.app.callback(func() {
			if !shell.LocalURL(shell.WindowsOrigin, comString(args.GetSource)) {
				return
			}
			var m shell.Message
			if json.Unmarshal([]byte(comString(args.GetWebMessageAsJson)), &m) != nil {
				return
			}
			switch m.Action {
			case "theme":
				w.app.dark = &m.Dark
				for _, target := range w.app.windows {
					target.appearance()
				}
			case "ready":
				w.appearance()
			case "geometry":
				w.SyncPreviewGlass(m.Rect, shell.PreviewRadius)
			case "preview":
				win32.ShowWindow(w.app.preview.hwnd, win32.SW_SHOWNOACTIVATE)
			case "close":
				win32.PostMessage(w.hwnd, win32.WM_CLOSE, 0, 0)
			}
		})
	}, true)
	check("WebMessageReceived", int32(w.view.Add_WebMessageReceived(messages, &token)))
}
func (w *window) appearance() {
	if w.app.dark != nil && w.view != nil {
		w.setTint(*w.app.dark)
		b, _ := json.Marshal(*w.app.dark)
		w.Emit(w.label, "appearance", b)
	}
}
