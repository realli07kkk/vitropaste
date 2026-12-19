package desktop

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/paths"
	"github.com/realli07kkk/vitropaste/internal/core/settings"
	"github.com/realli07kkk/vitropaste/internal/instance"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/platform"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/realli07kkk/vitropaste/internal/storage"
)

type fakeBoard struct {
	p           platform.Payload
	origin      storage.Origin
	seq         uint64
	fail, reads int
	writeErr    error
}

func (b *fakeBoard) Sequence() uint64 { return b.seq }
func (b *fakeBoard) Read(settings.Capture) (platform.Payload, error) {
	b.reads++
	if b.fail > 0 {
		b.fail--
		return platform.Payload{}, errors.New("busy")
	}
	return b.p, nil
}
func (b *fakeBoard) Write(p platform.Payload) error {
	if b.writeErr != nil {
		return b.writeErr
	}
	b.p = p
	b.seq++
	return nil
}
func (b *fakeBoard) Foreground() storage.Origin { return b.origin }
func TestRichWritebackDoesNotConsumeNextCopy(t *testing.T) {
	ctx := t.Context()
	l, err := paths.Resolve(t.TempDir(), "dev")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(ctx, l, "zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	e := Engine{Library: lib, playCopySound: func() {}}
	for _, p := range []clipboard.TextPayload{{Plain: "  formatting\n", HTML: "<b>formatting</b>"}, {Plain: "  formatting\n", RTF: "{\\rtf1 formatting}"}} {
		b := &fakeBoard{p: platform.Payload{Kind: clipboard.Text, Text: p}, origin: storage.Origin{Platform: "macos"}, seq: 10}
		r, err := e.Capture(ctx, b)
		if err != nil || r.ID == "" {
			t.Fatal(r, err)
		}
		for _, consume := range []bool{true, false} {
			if err = e.Write(ctx, b, r.ID, false); err != nil {
				t.Fatal(err)
			}
			if consume {
				if self, err := e.Capture(ctx, b); err != nil || self.ID != "" {
					t.Fatal(self, err)
				}
			}
			b.seq++
			b.p.Text = clipboard.TextPayload{Plain: p.Plain}
			if external, err := e.Capture(ctx, b); err != nil || external.ID == "" {
				t.Fatal("external copy lost", consume, external, err)
			}
		}
	}
}
func TestCapturePipeline(t *testing.T) {
	ctx := context.Background()
	l, err := paths.Resolve(t.TempDir(), "dev")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(ctx, l, "zh")
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	plays := 0
	e := Engine{Library: lib, playCopySound: func() { plays++ }}
	b := &fakeBoard{origin: storage.Origin{Platform: "macos", App: &storage.SourceApp{ID: "excluded", Name: "sample"}}}
	err = lib.With(func(d *library.Data) error {
		return d.Settings.Update([]byte(`{"clipboard":{"filters":{"excludedAppIds":["excluded"]}}}`))
	})
	if err != nil {
		t.Fatal(err)
	}
	e.Capture(ctx, b)
	if b.reads != 0 || plays != 0 {
		t.Fatal("processed excluded source")
	}
	b.origin.App = nil
	b.p = platform.Payload{Kind: clipboard.Text, Text: clipboard.TextPayload{Plain: "    会议\n    纪要\n", RTF: "{\\rtf1 sample}"}}
	e.StartClipboard(b)
	if initial, err := e.Capture(ctx, b); err != nil || initial.ID == "" || plays != 0 {
		t.Fatal("initial clipboard snapshot", initial, err, plays)
	}
	b.seq++
	b.fail = 3
	reads := b.reads
	r, err := e.Capture(ctx, b)
	if err != nil || r.ID == "" || b.reads != reads+4 || plays != 1 {
		t.Fatal(r, err, b.reads, plays)
	}
	if err = e.Write(ctx, b, r.ID, true); err != nil || b.p.Text.RTF != "" || b.p.Text.Plain != "    会议\n    纪要\n" || plays != 2 {
		t.Fatal(b.p, err, plays)
	}
	if duplicate, err := e.Capture(ctx, b); err != nil || duplicate.ID != "" || plays != 2 {
		t.Fatal(duplicate, err, plays)
	}
	e.Pause(true)
	prior := b.reads
	e.Capture(ctx, b)
	if b.reads != prior {
		t.Fatal("paused read")
	}
	e.Pause(false)
	var data bytes.Buffer
	png.Encode(&data, image.NewNRGBA(image.Rect(0, 0, 620, 30)))
	b.p = platform.Payload{Kind: clipboard.Image, PNG: data.Bytes()}
	r, err = e.Capture(ctx, b)
	if err != nil || r.ID == "" || plays != 3 {
		t.Fatal(r, err, plays)
	}
	p, err := e.DragPayload(ctx, r.ID)
	if err != nil || len(p.Files) != 1 {
		t.Fatal(p, err)
	}
	raw, err := os.ReadFile(p.Files[0].Path)
	if err != nil || !bytes.Equal(raw, data.Bytes()) {
		t.Fatal(err)
	}
	err = lib.With(func(d *library.Data) error {
		item, err := d.Store.Item(ctx, r.ID)
		if err != nil {
			return err
		}
		thumb, err := clipboard.Thumbnail(d.Layout.Resources(), item.Content)
		if err != nil {
			return err
		}
		f, err := os.Open(thumb)
		if err != nil {
			return err
		}
		defer f.Close()
		cfg, err := png.DecodeConfig(f)
		if err != nil || cfg.Width != 300 {
			t.Fatal(cfg, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func testSession(t *testing.T) (*Session, *fakeBoard, paths.Layout) {
	t.Helper()
	l, err := paths.Resolve(t.TempDir(), "dev")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(t.Context(), l, "zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lib.Close() })
	s := NewSession(lib, nil, instance.Request{})
	s.playCopySound = func() {}
	return s, &fakeBoard{seq: 42, origin: storage.Origin{Platform: "macos"}}, l
}

func TestOwnImageDeletedBeforeNotification(t *testing.T) {
	s, b, l := testSession(t)
	ctx := t.Context()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	b.p = platform.Payload{Kind: clipboard.Image, PNG: buf.Bytes()}
	r, err := s.Capture(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Write(ctx, b, r.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Apply(ctx, shell.Clipboard, shell.Message{Action: "delete", ID: r.ID, Confirmed: true}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Capture(ctx, b); err != nil || got.ID != "" {
		t.Fatal(got, err)
	}
	path, _ := clipboard.ImagePath(l.Resources(), clipboard.PNGName(buf.Bytes()), false)
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Error("迟到的通知重新创建原图", err)
	}
	b.seq++
	if got, err := s.Capture(ctx, b); err != nil || got.ID == "" {
		t.Fatal("吞掉了外部复制", got, err)
	}
}

func TestReusePolicyAndFileNames(t *testing.T) {
	s, b, _ := testSession(t)
	ctx := t.Context()
	if _, err := s.Apply(ctx, shell.Preference, shell.Message{Action: "settings", Patch: []byte(`{"clipboard":{"content":{"updateOnReuse":false}}}`)}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "one\nname.txt")
	b.p = platform.Payload{Kind: clipboard.Files, Files: []clipboard.File{{Path: path}}, Concealed: true}
	r, err := s.Capture(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Write(ctx, b, r.ID, false); err != nil {
		t.Fatal(err)
	}
	if !b.p.Concealed || len(b.p.Files) != 1 || b.p.Files[0].Path != path {
		t.Errorf("写回失真 %+v", b.p)
	}
	if err = s.Write(ctx, b, r.ID, true); err != nil || b.p.Text.Plain != path || !b.p.Concealed {
		t.Error(b.p, err)
	}
	if err = s.Library.With(func(d *library.Data) error {
		i, err := d.Store.Item(ctx, r.ID)
		if i.UseCount != 3 || i.CreatedAt != i.UpdatedAt {
			t.Error(i.UseCount, i.CreatedAt, i.UpdatedAt)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestClipboardMonitor(t *testing.T) {
	s, b, _ := testSession(t)
	plays := 0
	s.playCopySound = func() { plays++ }
	b.p = platform.Payload{Kind: clipboard.Text, Text: clipboard.TextPayload{Plain: "before"}}
	s.StartClipboard(b)
	now := time.Now()
	b.fail = 4
	for n := range 4 {
		changed, delay, err := s.PollClipboard(b, now)
		if changed || delay <= 0 || err != nil || b.reads != n+1 {
			t.Fatal(changed, delay, err, b.reads)
		}
		now = now.Add(delay)
	}
	if ok, _, err := s.PollClipboard(b, now); !ok || err != nil || plays != 0 {
		t.Fatal(ok, err, plays)
	}
	if ok, _, _ := s.PollClipboard(b, now); ok || b.reads != 5 {
		t.Fatal("重复收录")
	}
	b.seq++
	b.fail = 1
	s.PollClipboard(b, now)
	b.seq++
	b.p.Text.Plain = "new"
	if ok, _, err := s.PollClipboard(b, now); !ok || err != nil || plays != 1 {
		t.Fatal(ok, err, plays)
	}
	b.seq++
	b.fail = 100
	for i := 0; i <= len(readDelays); i++ {
		_, d, err := s.PollClipboard(b, now)
		if (err != nil) != (i == len(readDelays)) {
			t.Fatal(i, d, err)
		}
		now = now.Add(d)
	}
	reads := b.reads
	s.PollClipboard(b, now.Add(time.Hour))
	if b.reads != reads {
		t.Fatal("无限重试")
	}
}

func TestAutomaticHistoryLimitNotifies(t *testing.T) {
	s, b, _ := testSession(t)
	s.lastCleanup = time.Now()
	if _, err := s.Apply(t.Context(), shell.Preference, shell.Message{Action: "settings", Patch: []byte(`{"update":{"autoCheck":false},"clipboard":{"history":{"maxCount":1}}}`)}); err != nil {
		t.Fatal(err)
	}
	s.lastPolicy = s.Settings().Clipboard.History
	s.lastCacheSweep = time.Now()
	for _, text := range []string{"A", "B", "C"} {
		b.seq++
		b.p = platform.Payload{Kind: clipboard.Text, Text: clipboard.TextPayload{Plain: text}}
		if _, err := s.Capture(t.Context(), b); err != nil {
			t.Fatal(err)
		}
	}
	s.Tick(func(instance.Request) {})
	waitVision(t, s.SearchUpdated)
	if err := s.Library.With(func(d *library.Data) error {
		p, err := d.Store.Window(t.Context(), storage.ListQuery{Limit: 3})
		if err != nil || p.Total != 1 || *p.Items[0].Summary != "C" {
			t.Fatal(p, err)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestThumbnailLifecycle(t *testing.T) {
	s, b, l := testSession(t)
	ctx := t.Context()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 930, 620))); err != nil {
		t.Fatal(err)
	}
	b.p = platform.Payload{Kind: clipboard.Image, PNG: buf.Bytes()}
	result, err := s.Capture(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	thumb, err := clipboard.ImagePath(l.Resources(), clipboard.PNGName(buf.Bytes()), true)
	if err != nil {
		t.Fatal(err)
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = s.EnsureThumbnail(stopped, result.ID); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	errs := make(chan error, 8)
	for range cap(errs) {
		go func() { _, err := s.EnsureThumbnail(ctx, result.ID); errs <- err }()
	}
	for range cap(errs) {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(thumb)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != 300 || cfg.Height != 200 {
		t.Fatal(cfg, err)
	}
	b.seq++
	b.p.Concealed = true
	if r, err := s.Capture(ctx, b); err != nil || r.ID != result.ID {
		t.Fatal(r, err)
	}
	if _, err = s.EnsureThumbnail(ctx, result.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("敏感记录仍能取缩略图", err)
	}
	if _, err = s.Apply(ctx, shell.Clipboard, shell.Message{Action: "delete", ID: result.ID, Confirmed: true}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.EnsureThumbnail(ctx, result.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if _, err = os.Stat(thumb); !os.IsNotExist(err) {
		t.Fatal("缩略图未删除", err)
	}
}

type transferWindow struct {
	shell.Window
	events []string
	stages []string
}

func (w *transferWindow) Emit(_ shell.WindowLabel, name string, payload json.RawMessage) error {
	if name == "transferStage" {
		w.stages = append(w.stages, string(payload))
		return nil
	}
	w.events = append(w.events, name+string(payload))
	return nil
}
func TestTransferDispatch(t *testing.T) {
	s, b, _ := testSession(t)
	defer s.StopTransfer()
	w := new(transferWindow)
	m := shell.Message{Action: "export", Path: filepath.Join(t.TempDir(), "copy"), Password: "password"}
	complete := false
	s.Dispatch(w, shell.Preference, m, func(result Outcome, err error) {
		if err != nil || result.Notice == "" {
			t.Fatal(result, err)
		}
		complete = true
	})
	if complete || !s.TransferActive(shell.Preference) {
		t.Fatal("窗口同步执行了备份")
	}
	s.transfer.update()
	if len(w.stages) == 0 {
		t.Fatal("未报告任务阶段")
	}
	rejected := false
	s.Dispatch(w, shell.Preference, m, func(_ Outcome, err error) { rejected = err != nil })
	if !rejected {
		t.Fatal("未阻止重复导出")
	}
	b.p = platform.Payload{Kind: clipboard.Text, Text: clipboard.TextPayload{Plain: "during backup"}}
	if r, err := s.Capture(t.Context(), b); err != nil || r.ID == "" {
		t.Fatal(r, err)
	}
	waitVision(t, func() bool { s.pollTransfer(); return complete })
	if len(w.events) != 2 || w.events[0] != "transferBusytrue" || w.events[1] != "transferBusyfalse" || s.TransferActive(shell.Preference) {
		t.Fatal(w.events)
	}
	last := 0
	for _, raw := range w.stages {
		var msg struct {
			Action string
			Stage  int
		}
		if err := json.Unmarshal([]byte(raw), &msg); err != nil || msg.Action != "export" || msg.Stage <= last || msg.Stage > 3 {
			t.Fatal(w.stages)
		}
		last = msg.Stage
	}
}

func TestAutomaticRetention(t *testing.T) {
	s, _, _ := testSession(t)
	if _, err := s.Apply(t.Context(), shell.Preference, shell.Message{Action: "settings", Patch: []byte(`{"update":{"autoCheck":false},"clipboard":{"history":{"retention":{"unit":"hours","value":2},"cleanupIntervalHours":0}}}`)}); err != nil {
		t.Fatal(err)
	}
	s.lastPolicy = s.Settings().Clipboard.History
	s.lastCleanup = time.Now().Add(-2 * time.Hour)
	s.lastCacheSweep = time.Now()
	s.Tick(func(instance.Request) {})
	if time.Since(s.lastCleanup) > time.Minute {
		t.Fatal("设置保留时长后未按小时检查")
	}
	waitVision(t, func() bool { return !s.maintenance.Load() })
}

func TestPreparedWriteValidation(t *testing.T) {
	s, b, _ := testSession(t)
	b.p = platform.Payload{Kind: clipboard.Text, Text: clipboard.TextPayload{Plain: "test prepared write"}}
	record, err := s.Capture(t.Context(), b)
	if err != nil {
		t.Fatal(err)
	}
	m := shell.Message{Action: "paste", ID: record.ID}
	w, err := s.PrepareWrite(t.Context(), m)
	if err != nil {
		t.Fatal(err)
	}
	writes := 0
	write := func() (uint64, error) { writes++; return 47, nil }
	s.mu.Lock()
	_, _, err = s.TryPublish(t.Context(), w, write)
	s.mu.Unlock()
	if !errors.Is(err, ErrWriteBusy) || writes != 0 {
		t.Fatal("busy commit", err, writes)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err = s.TryPublish(ctx, w, write); err == nil || writes != 0 {
		t.Fatal("cancelled", err, writes)
	}
	w.generation++
	if _, _, err = s.TryPublish(t.Context(), w, write); err == nil || writes != 0 {
		t.Fatal("wrong library", err, writes)
	}
	w.generation--
	w.item.Sensitive = true
	if _, _, err = s.TryPublish(t.Context(), w, write); !errors.Is(err, errSource) || writes != 0 {
		t.Fatal("sensitivity changed", err, writes)
	}
	w.item.Sensitive = false
	seq, next, err := s.TryPublish(t.Context(), w, write)
	if err != nil || seq != 47 || next != nil || writes != 1 {
		t.Fatal(seq, next, err, writes)
	}
	if !s.guard.ConsumeWrite(seq, clipboard.Text, b.p.Text.Plain) || s.guard.ConsumeWrite(seq, clipboard.Text, b.p.Text.Plain) {
		t.Fatal("prepared write was not suppressed exactly once")
	}
	if err = s.RecordReuse(t.Context(), w); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Apply(t.Context(), shell.Clipboard, shell.Message{Action: "delete", ID: record.ID, Confirmed: true}); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.TryPublish(t.Context(), w, write); err == nil || writes != 1 {
		t.Fatal("deleted", err, writes)
	}
}

func TestPendingBackupPreservesLaterRequest(t *testing.T) {
	s, _, _ := testSession(t)
	s.SetPendingBackup("first")
	s.SetPendingBackup("second")
	s.clearPendingBackup("first")
	if s.PendingBackup() != "second" {
		t.Fatal("overwrote new backup request")
	}
	s.clearPendingBackup("second")
	if s.PendingBackup() != "" {
		t.Fatal("backup still pending")
	}
}
