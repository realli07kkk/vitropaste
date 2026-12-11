package paths

import (
	"os"
	"path/filepath"
)

// DevWebViewDir 为 M1 演示壳隔离 WebView2 运行时缓存。
func DevWebViewDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "VitroPaste", Environment, "WebView2")
	return dir, os.MkdirAll(dir, 0700)
}
