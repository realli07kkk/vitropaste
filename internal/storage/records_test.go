package storage

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
)

func recordPlain(t *testing.T, s *Store, text string) string {
	t.Helper()
	entry, ok := clipboard.PrepareText(clipboard.TextPayload{Plain: text}, clipboard.DefaultTextPolicy())
	if !ok {
		t.Fatal("empty fixture")
	}
	result, err := s.Record(t.Context(), entry, Origin{Platform: "macos"})
	if err != nil {
		t.Fatal(err)
	}
	return result.ID
}

func TestRecordAndOrganize(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, filepath.Join(t.TempDir(), "history.db"))
	origin := Origin{Platform: "macos", App: &SourceApp{ID: "app.one", Name: "One"}}
	entry, _ := clipboard.PrepareText(clipboard.TextPayload{Plain: " 重庆银行 ", HTML: "<b>重庆银行</b>"}, clipboard.DefaultTextPolicy())
	first, err := s.Record(ctx, entry, origin)
	if err != nil || first.Deduplicated {
		t.Fatal(first, err)
	}
	page, err := s.Search(ctx, "cqyh", 0, 10)
	if err != nil || len(page.Items) != 1 || *page.Items[0].Summary != "重庆银行" {
		t.Fatal(page, err)
	}
	saved, err := s.Item(ctx, first.ID)
	if err != nil || saved.Content != entry.Content || saved.UseCount != 1 || saved.SubKind != "html" || saved.Platform != "macos" || *saved.SourceAppID != "app.one" {
		t.Fatal(saved, err)
	}
	g, err := s.CreateGroup(ctx, "资料", "folder")
	if err != nil {
		t.Fatal(err)
	}
	g2, err := s.CreateGroup(ctx, "临时", "clock")
	if err != nil || g2.Order != g.Order+1 {
		t.Fatal(g2, err)
	}
	g.Name = "参考资料"
	g.Hidden = true
	if err = s.UpdateGroup(ctx, g); err != nil {
		t.Fatal(err)
	}
	groups, err := s.Groups(ctx)
	if err != nil || len(groups) != 2 || groups[0] != g {
		t.Fatal(groups, err)
	}
	note := "北区预算"
	for _, err := range []error{s.SetNote(ctx, first.ID, &note), s.SetGroup(ctx, first.ID, &g.ID), s.SetFavorite(ctx, first.ID, true), s.SetPinned(ctx, first.ID, true)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	organized, err := s.Item(ctx, first.ID)
	if err != nil || saved.UpdatedAt != organized.UpdatedAt || organized.UseCount != 1 || !organized.Favorite || !organized.Pinned || *organized.GroupID != g.ID || *organized.Note != note {
		t.Fatal(organized, err)
	}
	page, err = s.Search(ctx, note, 0, 10)
	if err != nil || len(page.Items) != 1 {
		t.Fatal(page, err)
	}
	execSQL(t, s.db, "UPDATE clipboard_items SET updated_at='2020-01-01' WHERE id=?", first.ID)
	duplicate, err := s.Record(ctx, entry, Origin{Platform: "macos", App: &SourceApp{ID: "app.two", Name: "Two"}})
	if err != nil || !duplicate.Deduplicated || first.ID != duplicate.ID {
		t.Fatal(duplicate, err)
	}
	after, err := s.Item(ctx, first.ID)
	if err != nil || after.UseCount != 2 || after.CreatedAt != saved.CreatedAt || after.UpdatedAt == "2020-01-01" || *after.SourceAppID != "app.one" || *after.GroupID != g.ID || !after.Pinned || !after.Favorite || *after.Note != note {
		t.Fatal(after, err)
	}
	if err = s.DeleteGroup(ctx, g.ID); err != nil {
		t.Fatal(err)
	}
	got, err := s.Item(ctx, first.ID)
	if err != nil || got.GroupID != nil || got.UpdatedAt != after.UpdatedAt {
		t.Fatal(got, err)
	}
	if err = s.MarkUsed(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	got, err = s.Item(ctx, first.ID)
	if err != nil || got.UseCount != 3 {
		t.Fatal(got, err)
	}
	if err = s.SetNote(ctx, "absent", nil); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}

func TestConcurrentDuplicateAcrossConnections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.db")
	stores := []*Store{openTest(t, path), openTest(t, path)}
	entry, _ := clipboard.PrepareText(clipboard.TextPayload{Plain: "same"}, clipboard.DefaultTextPolicy())
	type outcome struct {
		RecordResult
		err error
	}
	const n = 12
	start := make(chan struct{})
	results := make(chan outcome, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			<-start
			r, err := stores[i%2].Record(t.Context(), entry, Origin{Platform: "windows"})
			results <- outcome{r, err}
		})
	}
	close(start)
	wg.Wait()
	close(results)
	inserted := 0
	var id string
	for r := range results {
		if r.err != nil {
			t.Fatal(r.err)
		}
		if !r.Deduplicated {
			inserted++
		}
		if id != "" && r.ID != id {
			t.Fatal("split record")
		}
		id = r.ID
	}
	item, err := stores[0].Item(t.Context(), id)
	if err != nil || inserted != 1 || item.UseCount != n {
		t.Fatal(inserted, item, err)
	}
}

func TestProtectedCleanup(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, filepath.Join(t.TempDir(), "history.db"))
	pinned := recordPlain(t, s, "pinned")
	fav := recordPlain(t, s, "favorite")
	keep := recordPlain(t, s, "newest")
	if err := s.SetPinned(ctx, pinned, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFavorite(ctx, fav, true); err != nil {
		t.Fatal(err)
	}
	execSQL(t, s.db, "UPDATE clipboard_items SET created_at='2000' WHERE id IN (?,?)", pinned, fav)
	old := recordPlain(t, s, "ancient")
	execSQL(t, s.db, "UPDATE clipboard_items SET created_at='2000' WHERE id=?", old)
	img, err := s.Record(ctx, clipboard.Entry{Kind: clipboard.Image, Content: "example.png"}, Origin{Platform: "windows"})
	if err != nil {
		t.Fatal(err)
	}
	execSQL(t, s.db, "UPDATE clipboard_items SET created_at='2020' WHERE id=?", img.ID)
	execSQL(t, s.db, "UPDATE clipboard_items SET created_at='2030' WHERE id=?", keep)
	r, err := s.Cleanup(ctx, time.Date(2010, 1, 1, 0, 0, 0, 0, time.UTC), 1)
	if err != nil || r.Removed != 2 || len(r.ImageFiles) != 1 || r.ImageFiles[0] != "example.png" {
		t.Fatal(r, err)
	}
	for _, id := range []string{pinned, fav, keep} {
		if _, err := s.Item(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	r, err = s.ClearHistory(ctx)
	if err != nil || r.Removed != 1 {
		t.Fatal(r, err)
	}
	page, err := s.Search(ctx, "", 0, 10)
	if err != nil || len(page.Items) != 2 {
		t.Fatal(page, err)
	}
	execSQL(t, s.db, "INSERT INTO clipboard_items_fts(clipboard_items_fts,rank) VALUES('integrity-check',1)")
}

func TestRecordRollsBackSource(t *testing.T) {
	s := openTest(t, filepath.Join(t.TempDir(), "history.db"))
	execSQL(t, s.db, "CREATE TRIGGER reject BEFORE INSERT ON clipboard_items BEGIN SELECT RAISE(ABORT,'fixture'); END")
	_, err := s.Record(t.Context(), clipboard.Entry{Kind: clipboard.Text, Content: "abc"}, Origin{Platform: "macos", App: &SourceApp{ID: "new", Name: "New"}})
	if err == nil {
		t.Fatal("expected rejection")
	}
	var count int
	if err = s.db.QueryRow("SELECT COUNT(*) FROM clipboard_apps").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = s.Record(ctx, clipboard.Entry{Kind: clipboard.Text, Content: "abc"}, Origin{Platform: "macos"}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestRecordTextPipeline(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, filepath.Join(t.TempDir(), "history.db"))
	var guard clipboard.WritebackGuard
	p := clipboard.TextPayload{Plain: "会议", HTML: "<p>会议</p>"}
	origin := Origin{Platform: "macos"}
	guard.Suppress(clipboard.Text, p.HTML)
	policy := clipboard.DefaultTextPolicy()
	result, err := s.RecordText(ctx, p, policy, origin, &guard)
	if err != nil || result.ID != "" {
		t.Fatal(result, err)
	}
	first, err := s.RecordText(ctx, p, policy, origin, &guard)
	if err != nil || first.ID == "" || first.Deduplicated {
		t.Fatal(first, err)
	}
	again, err := s.RecordText(ctx, p, policy, origin, &guard)
	if err != nil || again.ID != first.ID || !again.Deduplicated {
		t.Fatal(again, err)
	}
	policy.CollectSecrets = false
	secret := clipboard.TextPayload{Plain: "-----BEGIN PRIVATE KEY-----"}
	result, err = s.RecordText(ctx, secret, policy, origin, &guard)
	if err != nil || result.ID != "" {
		t.Fatal(result, err)
	}
	page, err := s.Search(ctx, "", 0, 10)
	if err != nil || len(page.Items) != 1 {
		t.Fatal(page, err)
	}
}

func TestCleanupSharedImageAndRollback(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, filepath.Join(t.TempDir(), "history.db"))
	image, err := s.Record(ctx, clipboard.Entry{Kind: clipboard.Image, Content: "shared.png"}, Origin{Platform: "macos"})
	if err != nil {
		t.Fatal(err)
	}
	execSQL(t, s.db, `INSERT INTO clipboard_items(id,kind,content,content_hash,is_pinned,platform,created_at,updated_at)
		SELECT 'legacy',kind,content,content_hash,1,platform,created_at,updated_at FROM clipboard_items WHERE id=?`, image.ID)
	r, err := s.ClearHistory(ctx)
	if err != nil || r.Removed != 1 || len(r.ImageFiles) != 0 {
		t.Fatal(r, err)
	}
	r, err = s.DeleteItem(ctx, "legacy")
	if err != nil || r.Removed != 1 || len(r.ImageFiles) != 1 || r.ImageFiles[0] != "shared.png" {
		t.Fatal(r, err)
	}
	a := recordPlain(t, s, "expired")
	b := recordPlain(t, s, "overflow")
	recordPlain(t, s, "recent")
	execSQL(t, s.db, "UPDATE clipboard_items SET created_at='2000' WHERE id=?", a)
	execSQL(t, s.db, "UPDATE clipboard_items SET created_at='2020' WHERE id=?", b)
	execSQL(t, s.db, `CREATE TRIGGER reject_cleanup BEFORE DELETE ON clipboard_items WHEN old.content='overflow' BEGIN SELECT RAISE(ABORT,'fixture'); END`)
	r, err = s.Cleanup(ctx, time.Date(2010, 1, 1, 0, 0, 0, 0, time.UTC), 1)
	if err == nil || r.Removed != 0 {
		t.Fatal(r, err)
	}
	if _, err = s.Item(ctx, a); err != nil {
		t.Fatal("retention escaped rollback", err)
	}
}

func TestFilterPrecedenceAndSorting(t *testing.T) {
	s := openTest(t, filepath.Join(t.TempDir(), "history.db"))
	ctx := t.Context()
	a := recordPlain(t, s, "会议 alpha")
	b := recordPlain(t, s, "huiyi literal")
	c := recordPlain(t, s, "会议 again")
	group, err := s.CreateGroup(ctx, "会议", "folder")
	if err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{s.SetGroup(ctx, a, &group.ID), s.SetGroup(ctx, b, &group.ID), s.SetFavorite(ctx, b, true), s.MarkUsed(ctx, a), s.SetPinned(ctx, c, true)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	q := ListQuery{Keyword: "huiyi", GroupID: group.ID, Tab: "favorite", Kind: clipboard.Image, Limit: 10}
	page, err := s.Query(ctx, q)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != b {
		t.Fatal(page, err)
	}
	q.Tab = "all"
	q.Sort = "useCountDesc"
	q.GroupID = ""
	page, err = s.Query(ctx, q)
	if err != nil || len(page.Items) != 3 || page.Items[0].ID != c || page.Items[1].ID != a {
		t.Fatal(page, err)
	}
}

func TestItemAppIconRedaction(t *testing.T) {
	s := openTest(t, filepath.Join(t.TempDir(), "history.db"))
	ctx := t.Context()
	icon := "source.png"
	origin := Origin{Platform: "macos", App: &SourceApp{ID: "fixture", Name: "Notes", IconFile: &icon}}
	for _, sensitive := range []bool{false, true} {
		entry := clipboard.Entry{Kind: clipboard.Text, Content: "ordinary"}
		if sensitive {
			entry.Content = "hidden"
			entry.Sensitive = true
		}
		item, err := s.Record(ctx, entry, origin)
		if err != nil {
			t.Fatal(err)
		}
		for _, redact := range []bool{false, true} {
			file, err := s.ItemAppIcon(ctx, item.ID, redact)
			if sensitive && redact {
				if !errors.Is(err, sql.ErrNoRows) || file != nil {
					t.Fatalf("redacted icon returned %v, %v", file, err)
				}
			} else if err != nil || file == nil || *file != icon {
				t.Fatalf("sensitive=%v redact=%v: %v, %v", sensitive, redact, file, err)
			}
		}
	}
}

func TestClearHistoryMixedImageReferences(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, filepath.Join(t.TempDir(), "history.db"))
	for _, name := range []string{"shared.png", `old "copy".png`} {
		image, err := s.Record(ctx, clipboard.Entry{Kind: clipboard.Image, Content: name}, Origin{Platform: "macos"})
		if err != nil {
			t.Fatal(err)
		}
		execSQL(t, s.db, `INSERT INTO clipboard_items(id,kind,content,content_hash,is_pinned,platform,created_at,updated_at)
            SELECT id||'-duplicate',kind,content,content_hash,?,platform,created_at,updated_at FROM clipboard_items WHERE id=?`, name == "shared.png", image.ID)
	}
	result, err := s.ClearHistory(ctx)
	if err != nil || result.Removed != 3 || len(result.ImageFiles) != 1 || result.ImageFiles[0] != `old "copy".png` {
		t.Fatal(result, err)
	}
}
