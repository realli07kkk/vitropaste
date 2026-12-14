package ui_test

import (
	"bytes"
	"github.com/realli07kkk/vitropaste/internal/core/paths"
	"github.com/realli07kkk/vitropaste/internal/desktop"
	"github.com/realli07kkk/vitropaste/internal/instance"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/storage"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/realli07kkk/vitropaste/internal/ui"
)

func TestMemoryRoutes(t *testing.T) {
	layout, err := paths.Resolve(t.TempDir(), "dev")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(t.Context(), layout, "zh")
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	r := ui.NewRouter(desktop.NewSession(lib, nil, instance.Request{}))
	for _, origin := range []string{shell.MacOrigin, shell.WindowsOrigin} {
		for _, tc := range []struct {
			method, path  string
			status        int
			mime, content string
		}{
			{"GET", "/", 200, "text/html", `class="search-clear"`},
			{"GET", "/preference", 200, "text/html", `class="shortcut-recorder"`},
			{"GET", "/preference", 200, "text/html", `data-action="checkUpdate"`},
			{"GET", "/preference", 200, "text/html", `data-action="collectLogs"`},
			{"GET", "/preference", 200, "text/html", `aria-controls="build-info"`},
			{"GET", "/preference", 200, "text/html", runtime.Version()},
			{"GET", "/preference", 200, "text/html", runtime.GOOS + "/" + runtime.GOARCH},
			{"GET", "/update", 200, "text/html", `data-action="checkUpdate"`},
			{"GET", "/fragments/plugins", 200, "text/html", `id="pluginFolder"`},
			{"GET", "/onboarding", 200, "text/html", `class="shortcut-recorder"`},
			{"GET", "/preview", 200, "text/html", `id="preview"`},
			{"GET", "/fragments/preview", 200, "text/html", "选一条记录即可预览"},
			{"GET", "/assets/glass.css", 200, "text/css", "-webkit-search-cancel-button"},
			{"GET", "/assets/app.js", 200, "javascript", "compositionend"},
			{"GET", "/assets/markup.js", 200, "javascript", "MarkupEditor"},
			{"GET", "/assets/fabric.min.js", 200, "javascript", "7.4.0"},
			{"GET", "/assets/htmx.min.js", 200, "javascript", "htmx"},
			{"HEAD", "/", 200, "text/html", ""},
			{"GET", "/missing", 404, "text/plain", ""},
			{"POST", "/preview", 405, "text/plain", ""},
		} {
			t.Run(origin+tc.method+tc.path, func(t *testing.T) {
				got := shell.Resource(r, origin, tc.method, origin+tc.path)
				if got.Code != tc.status || !strings.Contains(got.Header().Get("Content-Type"), tc.mime) || !strings.Contains(got.Body.String(), tc.content) {
					t.Fatalf("status=%d type=%q length=%d", got.Code, got.Header().Get("Content-Type"), got.Body.Len())
				}
				if tc.method == "HEAD" && got.Body.Len() != 0 {
					t.Fatal("HEAD returned a body")
				}
			})
		}
	}
}
func TestForeignOriginNeverReachesRouter(t *testing.T) {
	h := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("unexpected dispatch") })
	for _, raw := range []string{"https://vitropaste.local.evil/", "https://vitropaste.local:8443/", "https://user@vitropaste.local/", "vitropaste://app/", "/assets/app.js"} {
		if w := shell.Resource(h, shell.WindowsOrigin, "GET", raw); w.Code != 403 {
			t.Errorf("%q returned %d", raw, w.Code)
		}
	}
}

func TestFileIconCachePreservesNoStore(t *testing.T) {
	layout, err := paths.Resolve(t.TempDir(), "dev")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(t.Context(), layout, "zh")
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()

	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	const fileName = "cached-icon.png"
	iconDir := filepath.Join(layout.Resources(), "file-icons")
	if err := os.MkdirAll(iconDir, 0700); err != nil {
		t.Fatal(err)
	}
	iconPath := filepath.Join(iconDir, fileName)
	if err := os.WriteFile(iconPath, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := lib.With(func(d *library.Data) error {
		return d.Store.SetFileIcon(t.Context(), storage.FileIcon{Key: ".txt", Platform: "windows", File: fileName})
	}); err != nil {
		t.Fatal(err)
	}

	r := ui.NewRouter(desktop.NewSession(lib, nil, instance.Request{}))
	uri := shell.WindowsOrigin + "/file-icon?platform=windows&key=.txt"
	first := shell.Resource(r, shell.WindowsOrigin, "GET", uri)
	if first.Code != 200 || first.Header().Get("Cache-Control") != "no-store" || !bytes.Equal(first.Body.Bytes(), buf.Bytes()) {
		t.Fatalf("first icon fetch failed: code=%d cc=%q len=%d", first.Code, first.Header().Get("Cache-Control"), first.Body.Len())
	}

	// 删除磁盘文件后，内存只读缓存仍命中且保持 no-store 响应头。
	if err := os.Remove(iconPath); err != nil {
		t.Fatal(err)
	}
	second := shell.Resource(r, shell.WindowsOrigin, "GET", uri)
	if second.Code != 200 || second.Header().Get("Cache-Control") != "no-store" || !bytes.Equal(second.Body.Bytes(), buf.Bytes()) {
		t.Fatalf("cached icon fetch failed: code=%d cc=%q len=%d", second.Code, second.Header().Get("Cache-Control"), second.Body.Len())
	}
}
