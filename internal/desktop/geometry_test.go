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
