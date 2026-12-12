package darwin

import (
	"bytes"
	"github.com/go-macos/objc"
	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/paths"
	"github.com/realli07kkk/vitropaste/internal/core/settings"
	"github.com/realli07kkk/vitropaste/internal/desktop"
	"github.com/realli07kkk/vitropaste/internal/instance"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/platform"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestPrivatePasteboard(t *testing.T) {
	if os.Getenv("VITROPASTE_NATIVE_TEST") != "1" {
		t.Skip("requires a macOS desktop session")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := objc.Load(objc.AppKit); err != nil {
		t.Fatal(err)
	}
	l, err := paths.Resolve(t.TempDir(), "dev")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(t.Context(), l, "zh")
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	e := desktop.Engine{Library: lib}
	objc.AutoreleasePool(func() {
		board := &Board{send(class("NSPasteboard"), "pasteboardWithUniqueName")}
		defer send(board.pb, "releaseGlobally")
		cfg := settings.Defaults("zh").Clipboard.Capture
		seq := board.Sequence()
		payload := platform.Payload{Kind: clipboard.Text, Text: clipboard.TextPayload{Plain: "集成测试", HTML: "<b>集成测试</b>"}}
		if err := board.Write(payload); err != nil {
			t.Fatal(err)
		}
		got, err := board.Read(cfg)
		if err != nil || got.Text != payload.Text || board.Sequence() == seq {
			t.Fatal(got.Text, err)
		}
		rec, err := e.Capture(t.Context(), board)
		if err != nil || rec.ID == "" {
			t.Fatal(rec, err)
		}
		if err = e.Write(t.Context(), board, rec.ID, false); err != nil {
			t.Fatal(err)
		}
		rec, err = e.Capture(t.Context(), board)
		if err != nil || rec.ID != "" {
			t.Fatal("writeback collected", rec, err)
		}
		file := filepath.Join(t.TempDir(), "sample.txt")
		if err = os.WriteFile(file, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		if err = board.Write(platform.Payload{Kind: clipboard.Files, Files: []clipboard.File{{Path: file}}}); err != nil {
			t.Fatal(err)
		}
		got, err = board.Read(cfg)
		if err != nil || len(got.Files) != 1 || got.Files[0].Path != file {
			t.Fatal(got.Files, err)
		}
		png := []byte("fixture raw PNG bytes")
		if err = board.Write(platform.Payload{Kind: clipboard.Image, PNG: png}); err != nil {
			t.Fatal(err)
		}
		got, err = board.Read(cfg)
		if err != nil || !bytes.Equal(got.PNG, png) {
			t.Fatal(got.Kind, err)
		}
		caption := clipboard.TextPayload{Plain: "说明", HTML: "<p>说明</p>"}
		for _, payload := range []platform.Payload{
			{Kind: clipboard.Image, PNG: png, Text: caption},
			{Kind: clipboard.Files, Files: []clipboard.File{{Path: file}}, Text: caption},
		} {
			if err = board.Write(payload); err != nil {
				t.Fatal(err)
			}
			got, err = board.Read(cfg)
			if err != nil || got.Kind != payload.Kind || got.Kind == clipboard.Files && (len(got.Files) != 1 || got.Files[0].Path != file) || got.Kind == clipboard.Image && !bytes.Equal(got.PNG, png) {
				t.Fatal("原内容未保留", got, err)
			}
			for format, want := range map[string]string{"html": caption.HTML, "text": caption.Plain} {
				if value, err := board.Text(format, 0); err != nil || value != want {
					t.Fatal(format, value, err)
				}
			}
		}
		for _, v := range []platform.Payload{payload, {Kind: clipboard.Files, Files: []clipboard.File{{Path: file}}}, {Kind: clipboard.Image, PNG: png}} {
			v.Concealed = true
			if err := board.Write(v); err != nil {
				t.Fatal(err)
			}
			got, err := board.Read(cfg)
			if err != nil || !got.Concealed || got.Kind != v.Kind {
				t.Fatal("隐藏标记或表示丢失", got, err)
			}
		}
		input, err := NewInput()
		if err != nil {
			t.Fatal(err)
		}
		if pid := FrontPID(); pid > 0 && input.FrontWindow(pid) == 0 {
			t.Log("当前前台应用没有可用窗口，连续粘贴将停止")
		}
	})
}

// 使用独立命名剪贴板，覆盖用户选择目录后从插件命令到系统图片和历史记录的完整路径。
func TestPrivatePasteboardPlugin(t *testing.T) {
	if os.Getenv("VITROPASTE_NATIVE_TEST") != "1" {
		t.Skip("requires a macOS desktop session")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "color-chip")
	sample := filepath.Join("..", "..", "..", "examples", "plugins", "color-chip")
	entry := filepath.Join(dir, "bin", "darwin-"+runtime.GOARCH, "color-chip")
	if err := os.MkdirAll(filepath.Dir(entry), 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(sample, "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "plugin.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("go", "build", "-o", entry, filepath.Join(sample, "main.go")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	layout, err := paths.Resolve(t.TempDir(), "dev")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(t.Context(), layout, "zh")
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	s := desktop.NewSession(lib, nil, instance.Request{})
	defer s.Plugins.Close()
	for _, m := range []shell.Message{
		{Action: "pluginDirectory", Path: root}, {Action: "pluginEnable", ID: "color-chip"},
		{Action: "pluginRun", ID: "color-chip/generate"},
	} {
		if _, err := s.Apply(t.Context(), shell.Preference, m); err != nil {
			t.Fatal(err)
		}
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := objc.Load(objc.AppKit); err != nil {
		t.Fatal(err)
	}
	objc.AutoreleasePool(func() {
		board := &Board{send(class("NSPasteboard"), "pasteboardWithUniqueName")}
		defer send(board.pb, "releaseGlobally")
		deadline := time.Now().Add(10 * time.Second)
		for {
			msg, saved := s.PollPlugin(board)
			if msg != "" {
				if !saved {
					t.Fatal(msg)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("plugin timed out")
			}
			time.Sleep(10 * time.Millisecond)
		}
		p, err := board.Read(s.Settings().Clipboard.Capture)
		if err != nil || p.Kind != clipboard.Image {
			t.Fatal(p.Kind, err)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(p.PNG))
		if err != nil || cfg.Width != 64 || cfg.Height != 64 {
			t.Fatal(cfg, err)
		}
		if r, err := s.Capture(t.Context(), board); err != nil || r.ID != "" {
			t.Fatal("duplicate history", r, err)
		}
	})
}
