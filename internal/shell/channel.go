package shell

import (
	"net/http"
	"net/http/httptest"
)

// Resource 只同步调用内存中的 Handler。原生层在返回回调前复制响应字节。
func Resource(handler http.Handler, origin, method, raw string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	if !LocalURL(origin, raw) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return w
	}
	r, err := http.NewRequest(method, raw, nil)
	if err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return w
	}
	handler.ServeHTTP(w, r)
	if method == http.MethodHead {
		w.Body.Reset()
	}
	return w
}
