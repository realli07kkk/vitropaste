//go:build !cgo

package darwin

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"unsafe"

	"github.com/go-macos/objc"
	"github.com/realli07kkk/vitropaste/internal/shell"
)

func (a *app) register() error {
	pending := make(map[id]context.CancelFunc)
	c, err := objc.RegisterClassWithProtocols("VitroPasteWebHandler", objc.GetClass("NSObject"), []*objc.Protocol{objc.GetProtocol("WKURLSchemeHandler"), objc.GetProtocol("WKScriptMessageHandler")}, []objc.MethodDef{
		{Cmd: sel("webView:startURLSchemeTask:"), Fn: func(_ id, _ objc.SEL, _ id, task id) { a.serve(task, pending) }},
		{Cmd: sel("webView:stopURLSchemeTask:"), Fn: func(_ id, _ objc.SEL, _ id, task id) {
			if cancel := pending[task]; cancel != nil {
				cancel()
				delete(pending, task)
			}
		}},
		{Cmd: sel("userContentController:didReceiveScriptMessage:"), Fn: func(_ id, _ objc.SEL, _ id, m id) {
			frame := msg(m, "frameInfo")
			if !objc.Send[bool](frame, sel("isMainFrame")) {
				return
			}
			raw := objc.GoString(msg(msg(msg(frame, "request"), "URL"), "absoluteString"))
			if !shell.LocalURL(shell.MacOrigin, raw) {
				return
			}
			body := msg(m, "body")
			if !objc.Send[bool](body, sel("isKindOfClass:"), objc.GetClass("NSString")) {
				return
			}
			var cm shell.Message
			if json.Unmarshal([]byte(objc.GoString(body)), &cm) != nil {
				return
			}
			for _, w := range a.windows {
				if w.view == msg(m, "webView") {
					a.command(w, cm)
					return
				}
			}
		}},
	})
	if err != nil {
		return err
	}
	a.handler = msg(id(c), "new")
	return nil
}
func (a *app) serve(task id, pending map[id]context.CancelFunc) {
	req := msg(task, "request")
	method := objc.GoString(msg(req, "HTTPMethod"))
	raw := objc.GoString(msg(msg(req, "URL"), "absoluteString"))
	if !strings.HasPrefix(raw, shell.MacOrigin+shell.FileImagePath) {
		respond(task, shell.Resource(a.router, shell.MacOrigin, method, raw))
		return
	}
	// WebKit 取消后不能再向 task 发送响应。登记、取消和回调均在主线程完成。
	ctx, cancel := context.WithCancel(context.Background())
	pending[task] = cancel
	msg(task, "retain")
	go func() {
		result := shell.ResourceContext(ctx, a.router, shell.MacOrigin, method, raw)
		objc.DispatchMain(func() {
			defer msg(task, "release")
			if ctx.Err() == nil {
				delete(pending, task)
				cancel()
				respond(task, result)
			}
		})
	}()
}

func respond(task id, w *httptest.ResponseRecorder) {
	url := msg(msg(task, "request"), "URL")
	headers := msg(objc.ClassID("NSMutableDictionary"), "dictionary")
	for key := range w.Header() {
		msg(headers, "setObject:forKey:", str(w.Header().Get(key)), str(key))
	}
	response := msg(alloc("NSHTTPURLResponse"), "initWithURL:statusCode:HTTPVersion:headerFields:", url, w.Code, str("HTTP/1.1"), headers)
	msg(task, "didReceiveResponse:", response)
	msg(response, "release")
	if b := w.Body.Bytes(); len(b) > 0 {
		data := msg(objc.ClassID("NSData"), "dataWithBytes:length:", unsafe.Pointer(&b[0]), uintptr(len(b)))
		msg(task, "didReceiveData:", data)
	}
	msg(task, "didFinish")
}
