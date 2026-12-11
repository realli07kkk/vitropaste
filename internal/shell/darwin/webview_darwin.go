//go:build !cgo

package darwin

import (
	"encoding/json"
	"unsafe"

	"github.com/go-macos/objc"
	"github.com/realli07kkk/vitropaste/internal/shell"
)

func (a *app) register() error {
	c, err := objc.RegisterClassWithProtocols("VitroPasteWebHandler", objc.GetClass("NSObject"), []*objc.Protocol{objc.GetProtocol("WKURLSchemeHandler"), objc.GetProtocol("WKScriptMessageHandler")}, []objc.MethodDef{
		{Cmd: sel("webView:startURLSchemeTask:"), Fn: func(_ id, _ objc.SEL, _ id, task id) { a.serve(task) }},
		// 同步完成响应，没有待取消的异步任务。
		{Cmd: sel("webView:stopURLSchemeTask:"), Fn: func(_ id, _ objc.SEL, _ id, _ id) {}},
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
func (a *app) serve(task id) {
	req := msg(task, "request")
	url := msg(req, "URL")
	w := shell.Resource(a.router, shell.MacOrigin, objc.GoString(msg(req, "HTTPMethod")), objc.GoString(msg(url, "absoluteString")))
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
