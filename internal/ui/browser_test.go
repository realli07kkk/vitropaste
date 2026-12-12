package ui_test

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/paths"
	"github.com/realli07kkk/vitropaste/internal/core/vision"
	"github.com/realli07kkk/vitropaste/internal/desktop"
	"github.com/realli07kkk/vitropaste/internal/instance"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/storage"
	"github.com/realli07kkk/vitropaste/internal/ui"
)

// 使用真实内存路由和临时历史库。原生消息由浏览器内的测试桥捕获，不写系统剪贴板。
func TestBrowserHistory(t *testing.T) {
	if os.Getenv("VITROPASTE_UI_TEST") != "1" {
		t.Skip("需要本机 playwright-cli 及 Chrome")
	}
	ctx := t.Context()
	layout, err := paths.Resolve(t.TempDir(), "dev")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(ctx, layout, "zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	cfg := vision.Load(layout.Anchor)
	cfg.Enabled, cfg.Key = true, "never-render-this-key"
	if err := cfg.Save(layout.Anchor); err != nil {
		t.Fatal(err)
	}
	if err = lib.With(func(d *library.Data) error {
		group, err := d.Store.CreateGroup(ctx, "稍后阅读", "folder")
		if err != nil {
			return err
		}
		origin := storage.Origin{Platform: "macos", App: &storage.SourceApp{ID: "com.example.demo", Name: "Notes"}}
		if runtime.GOOS == "windows" {
			origin.Platform = "windows"
		}
		var buf bytes.Buffer
		pic := image.NewNRGBA(image.Rect(0, 0, 240, 120))
		for y := range 120 {
			for x := range 240 {
				pic.SetNRGBA(x, y, color.NRGBA{R: uint8(20 + x/2), G: uint8(170 - y), B: 228, A: 255})
			}
		}
		if err = png.Encode(&buf, pic); err != nil {
			return err
		}
		file := clipboard.File{Path: filepath.Join(t.TempDir(), "封面.PNG")}
		if err = os.WriteFile(file.Path, buf.Bytes(), 0600); err != nil {
			return err
		}
		for _, files := range [][]clipboard.File{
			{{Path: filepath.Join(t.TempDir(), "说明.txt")}, file},
			{{Path: filepath.Join(t.TempDir(), "已移走.JPG")}},
			{file},
		} {
			entry, _ := clipboard.PrepareFiles(files)
			if _, err = d.Store.Record(ctx, entry, origin); err != nil {
				return err
			}
		}
		for i := 1020; i >= 0; i-- {
			plain := fmt.Sprintf("Sample record %04d", i)
			switch i {
			case 0:
				plain = "整理本周评审记录，周五前确认下个版本的交付范围。"
			case 1:
				plain = "https://example.org/design/glass"
			case 2:
				plain = `{"theme":"system","language":"zh-CN"}`
			case 3:
				plain = "#008CFF"
			}
			r, err := d.Store.RecordText(ctx, clipboard.TextPayload{Plain: plain}, clipboard.DefaultTextPolicy(), origin, nil)
			if err != nil {
				return err
			}
			if i == 1 {
				if err = d.Store.SetGroup(ctx, r.ID, &group.ID); err != nil {
					return err
				}
			}
		}
		img, err := clipboard.StorePNG(d.Layout.Resources(), buf.Bytes())
		if err != nil {
			return err
		}
		r, err := d.Store.Record(ctx, img, origin)
		if err != nil {
			return err
		}
		hash := strings.TrimSuffix(img.Content, ".png")
		if err = d.Store.TrackImage(ctx, r.ID, 0, hash); err != nil {
			return err
		}
		if err = d.Store.SaveDescription(ctx, r.ID, storage.ImageDescription{Hash: hash, Text: "蓝绿色渐变的横向图片，右侧逐渐变亮。"}); err != nil {
			return err
		}
		note := "封面草稿"
		return d.Store.SetNote(ctx, r.ID, &note)
	}); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(ui.NewRouter(desktop.NewSession(lib, nil, instance.Request{})))
	defer server.Close()
	script, err := filepath.Abs("testdata/history.js")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, "playwright-cli", append([]string{fmt.Sprintf("-s=vp%d", os.Getpid())}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil || bytes.Contains(out, []byte("### Error")) {
			t.Fatalf("%v: %s", err, out)
		}
		return string(out)
	}
	run("open", server.URL, "--browser=chrome")
	defer run("close")
	run("snapshot")
	out := run("run-code", "--filename="+script)
	if !strings.Contains(out, `### Result`+"\n"+`"history checks passed"`) {
		t.Fatal(out)
	}
	if dest := os.Getenv("VITROPASTE_UI_ARTIFACTS"); dest != "" {
		if err := os.MkdirAll(dest, 0700); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"light.png", "dark.png", "narrow.png", "files.png", "file-preview.png", "vision.png", "vision-settings.png"} {
			shot, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(dest, name), shot, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
