package ui_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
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
	"github.com/realli07kkk/vitropaste/internal/shell"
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
	var selected, imageID, imageHash string
	if err = lib.With(func(d *library.Data) error {
		if err := d.Settings.Update([]byte(`{"clipboard":{"content":{"fetchLinkMetadata":false}}}`)); err != nil {
			return err
		}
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
		second := clipboard.File{Path: filepath.Join(t.TempDir(), "插图.png")}
		if err = os.WriteFile(second.Path, buf.Bytes(), 0600); err != nil {
			return err
		}
		for _, files := range [][]clipboard.File{
			{{Path: filepath.Join(t.TempDir(), "说明.txt")}, file, second},
			{{Path: filepath.Join(t.TempDir(), "已移走.JPG")}},
			{file},
		} {
			entry, _ := clipboard.PrepareFiles(files)
			record, err := d.Store.Record(ctx, entry, origin)
			if err != nil {
				return err
			}
			if strings.HasSuffix(files[0].Path, ".JPG") {
				if err = d.Store.TrackImage(ctx, record.ID, 0, "offline"); err != nil {
					return err
				}
				if err = d.Store.SaveDescription(ctx, record.ID, storage.ImageDescription{Hash: "offline", Text: "离线描述"}); err != nil {
					return err
				}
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
			case 4:
				plain = "synthetic visibility test"
			}
			r, err := d.Store.RecordText(ctx, clipboard.TextPayload{Plain: plain}, clipboard.DefaultTextPolicy(), origin, nil)
			if err != nil {
				return err
			}
			if i == 4 {
				selected = r.ID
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
		imageID, imageHash = r.ID, strings.TrimSuffix(img.Content, ".png")
		return d.Store.TrackImage(ctx, imageID, 0, imageHash)
	}); err != nil {
		t.Fatal(err)
	}
	session := desktop.NewSession(lib, nil, instance.Request{})
	session.Select(selected)
	mux := http.NewServeMux()
	mux.Handle("/", ui.NewRouter(session))
	// 让浏览器真实导出的图层经过桌面合成，再核对像素，不发布到系统剪贴板。
	mux.HandleFunc("POST /fixture/markup", func(w http.ResponseWriter, r *http.Request) {
		var m shell.Message
		if err := json.NewDecoder(r.Body).Decode(&m); err != nil || !m.IsMarkup() {
			http.Error(w, "invalid markup", 400)
			return
		}
		write, err := session.PrepareWrite(r.Context(), m)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(write.Payload.PNG)
	})
	mux.HandleFunc("POST /fixture/select", func(w http.ResponseWriter, r *http.Request) {
		session.Select(r.URL.Query().Get("id"))
	})
	mux.HandleFunc("POST /fixture/flag", func(w http.ResponseWriter, r *http.Request) {
		var m shell.Message
		if err := json.NewDecoder(r.Body).Decode(&m); err != nil || (m.Action != "favorite" && m.Action != "pin") || m.ID != imageID {
			http.Error(w, "unexpected record action", 400)
			return
		}
		if _, err := session.Apply(r.Context(), shell.Clipboard, m); err != nil {
			http.Error(w, err.Error(), 500)
		}
	})
	mux.HandleFunc("POST /fixture/mask", func(w http.ResponseWriter, r *http.Request) {
		if err := lib.With(func(d *library.Data) error {
			id := r.URL.Query().Get("id")
			if id == "" {
				id = selected
			}
			v, err := d.Store.Item(ctx, id)
			if err != nil {
				return err
			}
			v.Sensitive = true
			_, err = d.Store.Record(ctx, v.Entry, storage.Origin{Platform: v.Platform})
			return err
		}); err != nil {
			http.Error(w, err.Error(), 500)
		}
	})
	mux.HandleFunc("POST /fixture/narrow", func(w http.ResponseWriter, r *http.Request) {
		if err := lib.With(func(d *library.Data) error {
			return d.Settings.Update([]byte(`{"appearance":{"language":"en-US"},"clipboard":{"window":{"selectCategoryOnOpen":"link"},"content":{"itemActions":["paste","pastePlain","pastePath","copy","copyPlain","openLink","sendEmail","reveal","note","pinItem","delete"]}}}`))
		}); err != nil {
			http.Error(w, err.Error(), 500)
		}
	})
	server := httptest.NewServer(mux)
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
	if os.Getenv("VITROPASTE_UI_BENCH") == "1" {
		bench, err := filepath.Abs("testdata/performance.js")
		if err != nil {
			t.Fatal(err)
		}
		t.Log(run("run-code", "--filename="+bench))
		return
	}
	run("snapshot")
	opening, err := filepath.Abs("testdata/opening.js")
	if err != nil {
		t.Fatal(err)
	}
	if result := run("run-code", "--filename="+opening); !strings.Contains(result, `"opening checks passed"`) {
		t.Fatal(result)
	}
	session.Select(selected)
	run("goto", server.URL)
	markup, err := filepath.Abs("testdata/markup.js")
	if err != nil {
		t.Fatal(err)
	}
	if result := run("run-code", "--filename="+markup); !strings.Contains(result, `"markup checks passed"`) {
		t.Fatal(result)
	}
	// 先验证只有标注与 AI 入口的预览，再验证已有描述时的操作区。
	if err = lib.With(func(d *library.Data) error {
		if err := d.Store.SaveDescription(ctx, imageID, storage.ImageDescription{Hash: imageHash, Text: "蓝绿色渐变的横向图片，右侧逐渐变亮。"}); err != nil {
			return err
		}
		note := "封面草稿"
		return d.Store.SetNote(ctx, imageID, &note)
	}); err != nil {
		t.Fatal(err)
	}
	run("goto", server.URL)
	out := run("run-code", "--filename="+script)
	if !strings.Contains(out, `### Result`+"\n"+`"history checks passed"`) {
		t.Fatal(out)
	}
	extra, err := filepath.Abs("testdata/interaction.js")
	if err != nil {
		t.Fatal(err)
	}
	if result := run("run-code", "--filename="+extra); !strings.Contains(result, `"interaction checks passed"`) {
		t.Fatal(result)
	}
	if dest := os.Getenv("VITROPASTE_UI_ARTIFACTS"); dest != "" {
		if err := os.MkdirAll(dest, 0700); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"light.png", "dark.png", "appearance.png", "narrow.png", "files.png", "file-preview.png", "vision.png", "vision-settings.png", "markup.png", "markup-narrow.png", "preview-actions.png", "loupe.png", "compare.png", "crop.png", "crop-narrow.png"} {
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
