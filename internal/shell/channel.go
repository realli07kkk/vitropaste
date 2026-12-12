package shell

import (
	"context"
	"net/http"
	"net/http/httptest"
)

// 文件图片需要读取原文件并解码，两端在后台处理这条路由。
const FileImagePath = "/file-image/"

func Resource(handler http.Handler, origin, method, raw string) *httptest.ResponseRecorder {
	return ResourceContext(context.Background(), handler, origin, method, raw)
}

func ResourceContext(ctx context.Context, handler http.Handler, origin, method, raw string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	if !LocalURL(origin, raw) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return w
	}
	r, err := http.NewRequestWithContext(ctx, method, raw, nil)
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
