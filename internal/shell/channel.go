package shell

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
)

// 文件图片需要读取原文件并解码，两端在后台处理这条路由。
const FileImagePath = "/file-image/"

// 截图和外部文件预览都可能需要解码，避免占用窗口消息循环。
func BackgroundImage(origin, raw string) bool {
	return strings.HasPrefix(raw, origin+FileImagePath) || strings.HasPrefix(raw, origin+"/image/")
}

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
