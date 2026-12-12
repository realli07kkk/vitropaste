package storage

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
)

func TestTextIdentityAndMerge(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "source.db")
	src := openTest(t, path)
	dst := openTest(t, filepath.Join(t.TempDir(), "dest.db"))
	const body = "<b>code</b>"
	recordPlain(t, dst, body)
	for _, p := range []clipboard.TextPayload{{Plain: "code", HTML: body}, {Plain: body}, {Plain: " code ", HTML: body}} {
		for i := range 2 {
			r, err := src.RecordText(ctx, p, clipboard.DefaultTextPolicy(), Origin{Platform: "macos"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if r.Deduplicated != (i == 1) {
				t.Errorf("错误合并 %+v", p)
			}
		}
	}
	if err := src.Close(); err != nil {
		t.Fatal(err)
	}
	if r, err := dst.MergeStaged(ctx, path); err != nil || r.Imported != 2 || r.Skipped != 1 {
		t.Fatal(r, err)
	}
}
func TestMetadataUpdatesSkipFTS(t *testing.T) {
	s := openTest(t, filepath.Join(t.TempDir(), "history.db"))
	id := recordPlain(t, s, "searchable")
	var n int
	if err := s.db.QueryRow("SELECT total_changes()").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkUsed(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	var diff int
	if err := s.db.QueryRow("SELECT total_changes()-?", n).Scan(&diff); err != nil || diff != 1 {
		t.Fatal("更新计数重写了索引", diff, err)
	}
	if err := s.SetNote(t.Context(), id, new("visible note")); err != nil {
		t.Fatal(err)
	}
	execSQL(t, s.db, "INSERT INTO clipboard_items_fts(clipboard_items_fts,rank) VALUES('integrity-check',1)")
}
func TestTransientRefreshKeepsLink(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, filepath.Join(t.TempDir(), "history.db"))
	url := "https://example.org/hello"
	id := recordPlain(t, s, url)
	now := time.Now()
	if err := s.SaveLinkPreview(ctx, id, url, LinkPreview{Title: "saved title", IconFile: "saved.png", ExpiresAt: now.Unix() - 1}, false, now); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveLinkPreview(ctx, id, url, LinkPreview{ExpiresAt: now.Add(time.Hour).Unix()}, true, now); err != nil {
		t.Fatal(err)
	}
	p, err := s.Window(ctx, ListQuery{Keyword: "saved", Limit: 1, IncludeLinkPreviews: true})
	if err != nil || p.Total != 1 || p.Items[0].Link.IconFile != "saved.png" || p.Items[0].Link.ExpiresAt <= now.Unix() {
		t.Fatal(p, err)
	}
}
