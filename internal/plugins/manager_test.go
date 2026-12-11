package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// 构建文档里的原样示例，覆盖真实子进程、平台入口和线协议。
func TestPublishedPlugin(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("example targets macOS and Windows")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "color-chip")
	sample := filepath.Join("..", "..", "examples", "plugins", "color-chip")
	raw, err := os.ReadFile(filepath.Join(sample, "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	if err = json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(dir, manifest.Entrypoints[targetPlatform()])
	if err = os.MkdirAll(filepath.Dir(entry), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "plugin.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("go", "build", "-o", entry, filepath.Join(sample, "main.go"))
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	config := filepath.Join(t.TempDir(), "plugins.json")
	m := Open(config)
	defer m.Close()
	if err := m.Directory(root); err != nil {
		t.Fatal(err)
	}
	s := m.Snapshot()
	if len(s.Plugins) != 1 || s.Plugins[0].Problem != "" {
		t.Fatal(s)
	}
	const key = "color-chip/generate"
	if m.Start(key) == nil {
		t.Fatal("ran disabled plugin")
	}
	if err := m.Enable("color-chip", true); err != nil {
		t.Fatal(err)
	}
	if err := m.Shortcut(key, "Alt+G"); err != nil {
		t.Fatal(err)
	}
	m = Open(config)
	defer m.Close()
	if a := m.Snapshot().Actions(); len(a) != 1 || a[0].Shortcut != "Alt+G" {
		t.Fatal(a)
	}
	if err := m.Start(key); err != nil {
		t.Fatal(err)
	}
	if m.Start(key) == nil {
		t.Fatal("accepted concurrent call")
	}
	deadline := time.After(10 * time.Second)
	for {
		if r := m.Poll(); r != nil {
			if r.Err != nil || !bytes.HasPrefix(r.PNG, []byte("\x89PNG")) || r.SourceID != "plugin:color-chip" {
				t.Fatal(r.Err, r.SourceID)
			}
			break
		}
		select {
		case <-deadline:
			t.Fatal("no plugin result")
		case <-time.After(10 * time.Millisecond):
		}
	}
	p := m.Snapshot().Plugins[0]
	_, err = run(t.Context(), p, Command{ID: "missing"})
	if err == nil || !strings.Contains(err.Error(), "unknown-command") {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = run(ctx, p, p.Commands[0]); err != context.Canceled {
		t.Fatal(err)
	}
	if err = m.Start(key); err != nil {
		t.Fatal(err)
	}
	m.Rescan()
	if m.Poll() != nil {
		t.Fatal("stale result")
	}
	if err = m.Enable("color-chip", false); err != nil || m.Start(key) == nil {
		t.Fatal("disable", err)
	}
	if err = m.Directory(t.TempDir()); err != nil || len(m.Snapshot().Shortcuts) != 0 {
		t.Fatal("root switch", err)
	}
}
func TestInvalidResponse(t *testing.T) {
	for _, data := range []string{
		"{}", strings.Repeat("a", maxHeader+1) + "\n",
		`{"status":"ok","type":"image/png","size":1}` + "\nxy",
		`{"status":"ok","type":"image/png","size":1}` + "\nx",
	} {
		if _, err := parseOutput([]byte(data)); err == nil {
			t.Fatal("accepted invalid response")
		}
	}
}
func TestPackagePaths(t *testing.T) {
	dir := t.TempDir()
	for _, s := range []string{"../entry", "/entry", `C:\entry.exe`, "nested/../entry"} {
		if _, _, err := localFile(dir, s); err == nil {
			t.Fatal(s)
		}
	}
	if runtime.GOOS != "windows" {
		file := filepath.Join(t.TempDir(), "entry")
		if err := os.WriteFile(file, nil, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(file, filepath.Join(dir, "link")); err != nil {
			t.Fatal(err)
		}
		if _, _, err := localFile(dir, "link"); err == nil {
			t.Fatal("followed linked executable")
		}
	}
}
