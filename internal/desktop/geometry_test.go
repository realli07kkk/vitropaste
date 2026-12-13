package desktop

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/platform"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/realli07kkk/vitropaste/internal/storage"
)

func TestGeometryCacheAndCoalescedSave(t *testing.T) {
	s, _, l := testSession(t)
	first := shell.Rect{X: 120, Y: 80, Width: 966, Height: 595}
	s.Remember(shell.Clipboard, first)
	if got := s.Geometry(shell.Clipboard); got != first {
		t.Fatalf("cached geometry = %+v, want %+v", got, first)
	}
	s.FlushGeometry()

	file := filepath.Join(l.Root, "state", runtime.GOOS+"-"+string(shell.Clipboard)+".json")
	info1, err := os.Stat(file)
	if err != nil {
		t.Fatalf("geometry file missing: %v", err)
	}

	// 坐标未变化时不再写盘。
	time.Sleep(15 * time.Millisecond)
	s.Remember(shell.Clipboard, first)
	s.FlushGeometry()
	info2, err := os.Stat(file)
	if err != nil {
		t.Fatalf("stat after unchanged remember: %v", err)
	}
	if !info1.ModTime().Equal(info2.ModTime()) {
		t.Fatalf("unchanged geometry rewrote disk file: %v -> %v", info1.ModTime(), info2.ModTime())
	}

	// 新会话应能从磁盘读回。
	s2 := NewSession(s.Library, nil, s.Launch)
	if got := s2.Geometry(shell.Clipboard); got != first {
		t.Fatalf("reloaded geometry = %+v, want %+v", got, first)
	}
}

func TestPollClipboardOriginUsesPreset(t *testing.T) {
	s, b, _ := testSession(t)
	b.seq = 42
	b.p = platform.Payload{Kind: clipboard.Text, Text: clipboard.TextPayload{Plain: "preset origin test"}}
	b.origin = storage.Origin{Platform: "windows", App: &storage.SourceApp{ID: "wrong.exe", Name: "wrong.exe"}}

	preset := storage.Origin{Platform: "windows", App: &storage.SourceApp{ID: `C:\App\editor.exe`, Name: "editor.exe"}}
	changed, retry, err := s.PollClipboardOrigin(b, 42, preset, time.Now())
	if err != nil || retry != 0 || !changed {
		t.Fatalf("PollClipboardOrigin = (%v, %v, %v)", changed, retry, err)
	}
	var page storage.Page
	err = s.Library.With(func(d *library.Data) error {
		var qerr error
		page, qerr = d.Store.Query(t.Context(), storage.ListQuery{Limit: 5})
		return qerr
	})
	if err != nil || len(page.Items) != 1 || page.Items[0].AppName == nil || *page.Items[0].AppName != "editor.exe" {
		t.Fatalf("unexpected origin recorded: %+v err=%v", page.Items, err)
	}
}

func TestPollClipboardOriginRejectsStaleWork(t *testing.T) {
	s, b, _ := testSession(t)
	if err := s.Library.With(func(d *library.Data) error {
		return d.Settings.Update([]byte(`{"clipboard":{"filters":{"excludedAppIds":["excluded.exe"]}}}`))
	}); err != nil {
		t.Fatal(err)
	}
	b.p = platform.Payload{Kind: clipboard.Text, Text: clipboard.TextPayload{Plain: "synthetic"}}
	b.origin = storage.Origin{Platform: "windows", App: &storage.SourceApp{ID: "editor.exe", Name: "editor.exe"}}
	excluded := storage.Origin{Platform: "windows", App: &storage.SourceApp{ID: "excluded.exe", Name: "excluded.exe"}}
	now := time.Now()
	b.fail = 1
	if changed, delay, err := s.PollClipboardOrigin(b, b.seq, b.origin, now); changed || delay == 0 || err != nil {
		t.Fatal(changed, delay, err)
	}
	b.seq++
	// 忙重试到达时新内容已存在，携带正确来源的通知还在排队。
	for _, req := range []struct {
		seq    uint64
		origin storage.Origin
	}{{b.seq - 1, b.origin}, {b.seq, excluded}} {
		if changed, delay, err := s.PollClipboardOrigin(b, req.seq, req.origin, now.Add(time.Second)); changed || delay != 0 || err != nil || b.reads != 1 {
			t.Fatal("stale or excluded content was read", changed, delay, err, b.reads)
		}
	}
	b.seq++
	s.Pause(true)
	s.PollClipboardOrigin(b, b.seq, b.origin, now)
	s.Pause(false)
	if changed, _, _ := s.PollClipboardOrigin(b, b.seq, b.origin, now); changed || b.reads != 1 {
		t.Fatal("replayed paused content")
	}
	b.seq++
	if changed, _, err := s.PollClipboardOrigin(b, b.seq, b.origin, now); !changed || err != nil {
		t.Fatal("missed next valid copy", err)
	}
}
