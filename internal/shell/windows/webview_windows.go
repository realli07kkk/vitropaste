//go:build !cgo

package windows

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/realli07kkk/vitropaste/internal/core/i18n"
	native "github.com/realli07kkk/vitropaste/internal/platform/windows"
	"net/http"
	"net/http/httptest"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/realli07kkk/vitropaste/internal/desktop"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/zzl/go-com/com"
	"github.com/zzl/go-webview2/wv2"
	"github.com/zzl/go-win32api/v2/win32"
)

const fileResponseMessage = win32.WM_APP + 21

func (w *window) initialize(env *wv2.ICoreWebView2Environment, e3 *wv2.ICoreWebView2Environment3) {
	if w.initializing || w.view != nil {
		return
	}
	w.initializing = true
	w.ready = false
	w.life = &com.Scope{}
	context := com.GetContext()
	oldScope := context.GetCurrentScope()
	context.SetCurrentScope(w.life)
	defer context.SetCurrentScope(oldScope)
	handler := wv2.NewICoreWebView2CreateCoreWebView2CompositionControllerCompletedHandlerByFunc(func(hr com.Error, comp *wv2.ICoreWebView2CompositionController) com.Error {
		return w.app.callback(func() {
			context := com.GetContext()
			oldScope := context.GetCurrentScope()
			context.SetCurrentScope(w.life)
			defer context.SetCurrentScope(oldScope)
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
			spec, _ := shell.Spec(w.label)
			path := spec.Path
			check("Navigate", int32(w.view.Navigate(shell.WindowsOrigin+path)))
			check("SetIsVisible", int32(w.controller.SetIsVisible(1)))
			if w.requested {
				w.app.show(w)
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
func respond(env *wv2.ICoreWebView2Environment, args *wv2.ICoreWebView2WebResourceRequestedEventArgs, rec *httptest.ResponseRecorder) {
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
			method, uri := comString(req.GetMethod), comString(req.GetUri)
			if !shell.BackgroundImage(shell.WindowsOrigin, uri) {
				respond(env, args, shell.Resource(w.app.router, shell.WindowsOrigin, method, uri))
				return
			}
			// 后台只生成响应字节。WebView2 的对象均在窗口线程使用并释放。
			var deferral *wv2.ICoreWebView2Deferral
			check("GetDeferral", int32(args.GetDeferral(&deferral)))
			args.AddRef()
			view := w.view
			if w.cancelImages == nil {
				w.imageCtx, w.cancelImages = context.WithCancel(context.Background())
			}
			ctx := w.imageCtx
			go func() {
				rec := shell.ResourceContext(ctx, w.app.router, shell.WindowsOrigin, method, uri)
				w.app.fileResponses <- func() {
					defer args.Release()
					defer deferral.Release()
					defer deferral.Complete()
					if ctx.Err() == nil && w.view == view {
						// 页面已切换或请求已取消时，放弃这张预览。
						_ = checked(func() { respond(env, args, rec) })
					}
				}
				win32.PostMessage(w.hwnd, fileResponseMessage, 0, 0)
			}()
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
			if m.ID != "" && (m.Action == "preview" || m.Action == "window") {
				w.app.session.SelectIn(m.ID, m.Mode)
			}
			switch m.Action {
			case "saveImage":
				if path := native.Choose(w.hwnd, "saveImage"); path != "" {
					if err := w.app.session.SaveImage(context.Background(), m.ID, path); err != nil {
						w.app.report(w, err)
					}
				}
			case "openLink", "sendEmail", "reveal":
				target, err := w.app.session.ExternalTarget(context.Background(), m.ID, m.Action)
				if err == nil {
					err = native.OpenTarget(w.hwnd, target, m.Action == "reveal")
				}
				if err != nil {
					w.app.report(w, err)
				}
			case "drag":
				p, err := w.app.session.DragPayload(context.Background(), m.ID)
				if err == nil {
					err = w.app.board.Drag(p)
				}
				if err != nil {
					w.app.report(w, err)
				}
			case "copy", "paste":
				cfg := w.app.session.Settings().Clipboard.Content
				plain := m.Plain
				target := w.app.target
				if m.Action == "paste" {
					if !native.ValidTarget(target) {
						w.app.report(w, errors.New("没有可粘贴的外部窗口"))
						return
					}
					plain = plain || cfg.PastePlain || (w.app.session.IsFile(context.Background(), m.ID) && cfg.PasteFilesAsPath)
				} else {
					plain = plain || cfg.CopyPlain
				}
				m.Plain = plain
				next, err := w.app.session.WriteAction(context.Background(), w.app.board, m)
				if err == nil {
					if m.Action == "paste" {
						w.app.hideClipboard()
						err = native.Paste(target)
						if err == nil && next != nil {
							w.app.session.ScheduleCaption(next, w.app.board, func() bool { return native.Target() == target }, func() error { return native.PasteFocused(target) })
							win32.SetTimer(w.app.clipboard.hwnd, captionTimer, uint32(desktop.CaptionDelay.Milliseconds()), 0)
						}
						if err != nil {
							lang := i18n.Language(w.app.session.Settings().Appearance.Language)
							w.app.show(w.app.clipboard)
							w.app.report(w.app.clipboard, fmt.Errorf("%s · %w", lang.Text("已复制，未能粘贴到目标窗口", "Copied, but could not paste into the target window"), err))
							return
						}
					} else if cfg.CopyThenHideWindow {
						w.app.hideClipboard()
					}
				}
				if err != nil {
					w.app.report(w, err)
				} else {
					w.app.changed()
				}
			case "installUpdate":
				if w.label == shell.Update {
					path, err := w.app.session.VerifiedInstaller()
					if err == nil {
						err = native.OpenTarget(w.hwnd, path, false)
					}
					if err != nil {
						w.app.report(w, err)
					}
				}
			case "choose":
				if path := native.Choose(w.hwnd, m.Mode); path != "" {
					data, _ := json.Marshal(map[string]string{"field": m.Field, "path": path})
					w.Emit(w.label, "chosen", data)
				}
			case "quit":
				win32.PostQuitMessage(0)
			case "glassTint":
				w.setTint(m.Dark)
			case "theme":
				w.app.dark = &m.Dark
				for _, target := range w.app.windows {
					target.appearance()
				}
			case "ready":
				w.ready = true
				if win32.IsWindowVisible(w.hwnd) != 0 {
					w.Emit(w.label, "visible", json.RawMessage("true"))
				} else {
					w.Emit(w.label, "hidden", nil)
				}
				w.app.shortcuts.Notify(w, w.label)
				w.publishBackdrop()
				if w.label == shell.Update {
					v, _ := json.Marshal(w.app.session.UpdateStatus())
					w.Emit(w.label, "release", v)
				}
				w.appearance()
			case "dragPanel":
				w.beginDrag()
			case "geometry":
				w.SyncPreviewGlass(m.Rect, shell.PreviewRadius)
			case "selectPreview":
				w.app.session.Select(m.ID)
			case "preview":
				if w.label == shell.ContextMenu {
					win32.ShowWindow(w.hwnd, win32.SW_HIDE)
				}
				data, _ := json.Marshal(m.ID)
				w.app.clipboard.Emit(shell.Clipboard, "openPreview", data)
			case "window":
				w.app.show(w.app.byLabel(m.Window))
			case "editBegin":
				if w.label == shell.Clipboard || w.label == shell.ContextMenu {
					w.edit(true)
				}
			case "editEnd":
				if w.label == shell.Clipboard || w.label == shell.ContextMenu {
					w.edit(false)
				}
			case "saveShortcut":
				w.app.recording = false
				w.app.shortcuts.Save(w.app.session, w.label, m, w.app.bindKey)
				w.app.shortcuts.Notify(w, w.label)
			case "shortcutRecord":
				w.app.setShortcutRecording(m.Flag, w)
			case "close":
				win32.PostMessage(w.hwnd, win32.WM_CLOSE, 0, 0)
			default:
				w.app.session.Dispatch(w, w.label, m, func(r desktop.Outcome, err error) {
					if desktop.VisionReply(w, w.label, m, err) {
						return
					}
					if err != nil {
						w.app.report(w, err)
						return
					}
					if m.Action == "pause" {
						w.app.syncPause()
					}
					if r.Plugins {
						w.app.syncHotkeys(w)
						w.Emit(w.label, "pluginsChanged", json.RawMessage("null"))
					}
					if r.Settings {
						w.app.refreshPreferences(w)
					}
					if r.Changed {
						switch m.Action {
						case "createGroup", "updateGroup", "deleteGroup", "import", "move", "resetLocation":
							if clipboard := w.app.clipboard; clipboard != nil {
								clipboard.Emit(shell.Clipboard, "groupsChanged", nil)
							}
						}
						w.app.changed()
						w.Emit(w.label, "changed", json.RawMessage("null"))
					}
					if r.Choice != "" {
						v, _ := json.Marshal(map[string]string{"field": "legacyPath", "path": r.Choice})
						w.Emit(w.label, "chosen", v)
					}
					if r.Notice != "" {
						v, _ := json.Marshal(r.Notice)
						w.Emit(w.label, "notice", v)
					}
					if r.Close {
						win32.ShowWindow(w.hwnd, win32.SW_HIDE)
					}
					if r.Show != "" {
						w.app.show(w.app.byLabel(r.Show))
					}
				})
			}
		})
	}, true)
	check("WebMessageReceived", int32(w.view.Add_WebMessageReceived(messages, &token)))
}
func (w *window) publishBackdrop() {
	if w.view != nil {
		live, _ := json.Marshal(w.material == materialVibrancy || w.material == materialBlur)
		w.Emit(w.label, "liveBackdrop", live)
	}
}
func (w *window) appearance() {
	if w.view == nil {
		return
	}
	if w.app.dark != nil {
		w.setTint(*w.app.dark)
		b, _ := json.Marshal(*w.app.dark)
		w.Emit(w.label, "appearance", b)
	}
}
