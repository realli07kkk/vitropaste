package storage

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestLinkPreviewReferencesAndSearch(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, filepath.Join(t.TempDir(), "history.db"))
	const address = "https://example.org/"
	id := recordPlain(t, s, address)
	other := recordPlain(t, s, address+"#section")
	now := time.Now()
	p := LinkPreview{Title: "Two Birds", IconFile: "test.png", ExpiresAt: now.Add(time.Hour).Unix()}
	if err := s.SaveLinkPreview(ctx, id, address, p, false, now); err != nil {
		t.Fatal(err)
	}
	if cached, err := s.UseCachedLink(ctx, other, address, now); err != nil || !cached {
		t.Fatal(cached, err)
	}
	q := ListQuery{Keyword: "birds", Limit: 5, IncludeLinkPreviews: true, ExcludeSensitiveSearch: true}
	page, err := s.Window(ctx, q)
	if err != nil || page.Total != 2 || len(page.Items) != 2 || page.Items[0].Link != p {
		t.Fatal(page, err)
	}
	q.IncludeLinkPreviews = false
	page, err = s.Window(ctx, q)
	if err != nil || page.Total != 0 {
		t.Fatal(page, err)
	}
	execSQL(t, s.db, "UPDATE clipboard_items SET is_sensitive=1 WHERE id=?", id)
	if _, _, err := s.LinkImageFiles(ctx, id); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if icon, _, err := s.LinkImageFiles(ctx, other); err != nil || icon != p.IconFile {
		t.Fatal(icon, err)
	}
	if _, err := s.DeleteItem(ctx, other); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow("SELECT count(*) FROM link_previews").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestUpgradeAndMergeLinkCache(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "legacy.db")
	v1Database(t, path)
	if err := PrepareStaged(ctx, path); err != nil {
		t.Fatal(err)
	}
	stage := openTest(t, path)
	const addr = "https://example.org/archive"
	now := time.Now()
	id := recordPlain(t, stage, addr)
	if err := stage.SaveLinkPreview(ctx, id, addr, LinkPreview{Title: "cached", ExpiresAt: now.Add(time.Hour).Unix()}, false, now); err != nil {
		t.Fatal(err)
	}
	if err := stage.Close(); err != nil {
		t.Fatal(err)
	}
	dest := openTest(t, filepath.Join(t.TempDir(), "destination.db"))
	if r, err := dest.MergeStaged(ctx, path); err != nil || r.Imported != 2 {
		t.Fatal(r, err)
	}
	if raw, err := dest.LinkSource(ctx, id); err != nil || raw != addr {
		t.Fatal(raw, err)
	}
	if ok, err := dest.UseCachedLink(ctx, id, addr, now); err != nil || ok {
		t.Fatal(ok, err)
	}
}
