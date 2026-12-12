package desktop

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/paths"
	"github.com/realli07kkk/vitropaste/internal/core/vision"
	"github.com/realli07kkk/vitropaste/internal/instance"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/platform"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/realli07kkk/vitropaste/internal/storage"
)

func waitVision(t *testing.T, ready func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ready(); {
		if time.Now().After(deadline) {
			t.Fatal("后台任务超时")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestVisionPipeline(t *testing.T) {
	ctx := t.Context()
	l, err := paths.Resolve(t.TempDir(), "dev")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(ctx, l, "zh")
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	s := NewSession(lib, nil, instance.Request{})
	plays := 0
	s.playCopySound = func() { plays++ }
	img := image.NewRGBA(image.Rect(0, 0, 2300, 800))
	var buf bytes.Buffer
	if err = png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	src := buf.Bytes()
	var calls atomic.Int32
	var block atomic.Bool
	entered := make(chan struct{}, 1)
	unblock := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		if bytes.Contains(body, []byte(base64.StdEncoding.EncodeToString(src))) || bytes.Contains(body, []byte("private-file")) || len(body) > 3_000_000 || !bytes.Contains(body, []byte("data:image/")) {
			t.Error("model input contains original or path")
		}
		if block.Load() {
			entered <- struct{}{}
			<-unblock
		}
		if r.URL.Path != "/responses" || !bytes.Contains(body, []byte(`"model":"deepseek-flash"`)) || !bytes.Contains(body, []byte(`"type":"input_image"`)) {
			t.Error("unexpected default vision protocol or model")
		}
		io.WriteString(w, `{"output":[{"type":"message","content":[{"type":"output_text","text":"说明 <img> & 原文"}]}]}`)
	}))
	defer server.Close()
	defer close(unblock)
	cfg := vision.Load(l.Anchor)
	cfg.BaseURL, cfg.Enabled = server.URL, true
	save := func() {
		patch, _ := json.Marshal(cfg)
		_, err := s.Apply(ctx, shell.Preference, shell.Message{Action: "visionSave", Patch: patch, Password: "private-key"})
		if err != nil {
			t.Fatal(err)
		}
	}
	save()
	if raw, err := os.ReadFile(l.Settings()); err != nil || bytes.Contains(raw, []byte("private-key")) {
		t.Fatal("key leaked to backup settings", err)
	}
	if v := vision.Load(l.Anchor); v.Key != "private-key" || !v.Ready() {
		t.Fatal("missing local config")
	}
	if info, err := os.Stat(filepath.Join(l.Anchor, "vision.json")); err != nil || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		t.Fatal(info, err)
	}
	b := &fakeBoard{p: platform.Payload{Kind: clipboard.Image, PNG: src}, origin: storage.Origin{Platform: "macos"}}
	if runtime.GOOS == "windows" {
		b.origin.Platform = "windows"
	}
	rec, err := s.Capture(ctx, b)
	if err != nil || rec.ID == "" {
		t.Fatal(rec, err)
	}
	cache := filepath.Join(l.Anchor, "cache", "ai-images", strings.TrimSuffix(clipboard.PNGName(src), ".png")+".thumb")
	waitVision(t, func() bool {
		data, err := os.ReadFile(cache)
		return err == nil && vision.Valid(data) && !bytes.Equal(data, src)
	})
	if calls.Load() != 0 {
		t.Fatal("automatic upload")
	}
	apply := func(action, id string, index int) {
		t.Helper()
		if _, err := s.Apply(ctx, shell.Clipboard, shell.Message{Action: action, ID: id, Index: index}); err != nil {
			t.Fatal(action, err)
		}
	}
	described := func(id string) []storage.ImageDescription {
		var desc map[string][]storage.ImageDescription
		if err := lib.With(func(d *library.Data) error { var err error; desc, err = d.Store.Descriptions(ctx, id); return err }); err != nil {
			t.Fatal(err)
		}
		return desc[id]
	}
	apply("visionStart", rec.ID, 0)
	waitVision(t, func() bool { return !s.VisionBusy(1, rec.ID, 0) })
	if events := s.PollVision(); len(events) != 1 || events[0].Notice != "" || len(described(rec.ID)) != 1 {
		t.Fatal(events)
	}
	paste := shell.Message{Action: "paste", ID: rec.ID}
	next, err := s.WriteAction(ctx, b, paste)
	if err != nil || next == nil || !bytes.Equal(b.p.PNG, src) || b.p.Text.Plain != "" {
		t.Fatal("lost original", err)
	}
	if rec, err := s.Capture(ctx, b); err != nil || rec.ID != "" {
		t.Fatal("recaptured image", err)
	}
	sent := 0
	focused := true
	schedule := func(c *Caption) {
		s.ScheduleCaption(c, b, func() bool { return focused }, func() error { sent++; return nil })
	}
	schedule(next)
	s.finishCaption(next.due)
	if sent != 1 || b.p.Text.Plain != "说明 <img> & 原文" || plays != 2 {
		t.Fatal(sent, plays, b.p.Text)
	}
	if rec, err := s.Capture(ctx, b); err != nil || rec.ID != "" {
		t.Fatal("recaptured caption", err)
	}
	if err = lib.With(func(d *library.Data) error {
		item, err := d.Store.Item(ctx, rec.ID)
		if item.UseCount != 2 {
			t.Fatal(item.UseCount)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, focus := range []bool{false, true} {
		next, err = s.WriteAction(ctx, b, paste)
		if err != nil || next == nil {
			t.Fatal(err)
		}
		schedule(next)
		focused = focus
		if focus {
			b.seq++
		}
		s.finishCaption(next.due)
		if sent != 1 || b.p.Kind != clipboard.Image {
			t.Fatal("lost focus or sequence change ignored")
		}
	}
	cfg.Paste = "rich"
	save()
	next, err = s.WriteAction(ctx, b, paste)
	if err != nil || next != nil || !bytes.Equal(b.p.PNG, src) || !strings.Contains(b.p.Text.HTML, base64.StdEncoding.EncodeToString(src)) || !strings.Contains(b.p.Text.HTML, "&lt;img&gt; &amp;") {
		t.Fatal("rich representation", err)
	}
	b.p = platform.Payload{Kind: clipboard.Text, Text: b.p.Text}
	if rec, err := s.Capture(ctx, b); err != nil || rec.ID != "" {
		t.Fatal("recaptured rich data", err)
	}
	apply("visionRemove", rec.ID, 0)
	if next, err = s.WriteAction(ctx, b, paste); next != nil || err != nil || b.p.Text.Plain != "" {
		t.Fatal("removal", err)
	}
	file := filepath.Join(t.TempDir(), "private-file.png")
	if err := os.WriteFile(file, src, 0600); err != nil {
		t.Fatal(err)
	}
	b.p = platform.Payload{Kind: clipboard.Files, Files: []clipboard.File{{Path: "any.txt"}, {Path: file}}}
	b.seq++
	files, err := s.Capture(ctx, b)
	if err != nil || files.ID == "" {
		t.Fatal(files, err)
	}
	apply("visionStart", files.ID, 1)
	waitVision(t, func() bool { return !s.VisionBusy(1, files.ID, 1) })
	if desc := described(files.ID); len(desc) != 1 || desc[0].Index != 1 {
		t.Fatal(desc)
	}
	next, err = s.WriteAction(ctx, b, shell.Message{Action: "paste", ID: files.ID})
	if err != nil || next == nil || next.text != "2. 说明 <img> & 原文" || len(b.p.Files) != 2 {
		t.Fatal(next, err)
	}
	block.Store(true)
	apply("visionStart", rec.ID, 0)
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("request never started")
	}
	apply("visionCancel", rec.ID, 0)
	if len(described(rec.ID)) != 0 || s.VisionBusy(1, rec.ID, 0) {
		t.Fatal("cancel failed")
	}
	if err := os.WriteFile(file, append(src, 1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.WriteAction(ctx, b, shell.Message{Action: "paste", ID: files.ID}); err == nil {
		t.Fatal("stale file description")
	}
	waitVision(t, func() bool { return len(described(files.ID)) == 0 })
	if calls.Load() != 3 {
		t.Fatal("unexpected calls", calls.Load())
	}
}

func TestVisionLifecycle(t *testing.T) {
	s, b, l := testSession(t)
	ctx := t.Context()
	file := filepath.Join(t.TempDir(), "revised.png")
	b.p = platform.Payload{Kind: clipboard.Files, Files: []clipboard.File{{Path: file}}}
	var id string
	for n := range 4 {
		img := image.NewNRGBA(image.Rect(0, 0, 100, 100))
		img.Pix[0] = byte(30 * n)
		img.Pix[3] = 255
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, buf.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		if n == 1 {
			cfg := vision.Load(l.Anchor)
			cfg.Enabled = true
			cfg.BaseURL = "http://localhost"
			if err := cfg.Save(l.Anchor); err != nil {
				t.Fatal(err)
			}
		}
		b.seq++
		r, err := s.Capture(ctx, b)
		if err != nil || r.ID == "" || id != "" && r.ID != id {
			t.Fatal(r, err)
		}
		id = r.ID
		waitVision(t, func() bool { s.vision.mu.Lock(); defer s.vision.mu.Unlock(); return s.vision.workers == 0 })
		files, _ := os.ReadDir(filepath.Join(l.Anchor, "cache", "ai-images"))
		if n == 0 && len(files) != 0 || n > 0 && len(files) != 1 {
			t.Errorf("n=%d 缓存数量 %d", n, len(files))
		}
		if n == 3 {
			if err = s.Library.With(func(d *library.Data) error {
				return d.Store.SaveDescription(ctx, id, storage.ImageDescription{Hash: strings.TrimSuffix(clipboard.PNGName(buf.Bytes()), ".png"), Text: "saved text"})
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.Rename(file, file+".offline"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WriteAction(ctx, b, shell.Message{Action: "copy", Mode: "description", ID: id}); err != nil || b.p.Text.Plain != "saved text" {
		t.Fatal(b.p, err)
	}
}
