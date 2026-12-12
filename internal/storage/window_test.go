package storage

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func fixtureWindow(t testing.TB, n int) *Store {
	s := openTest(t, filepath.Join(t.TempDir(), "history.db"))
	execSQL(t, s.db, "INSERT INTO clipboard_groups(id,name,icon,created_at,updated_at) VALUES ('g','demo','folder','2026','2026')")
	execSQL(t, s.db, `WITH RECURSIVE seq(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM seq WHERE x<?)
 INSERT INTO clipboard_items(id,kind,content,content_hash,search_text,search_pinyin,search_pinyin_initials,platform,created_at,updated_at,note,is_sensitive,is_favorite,group_id)
 SELECT 'r-'||x, CASE WHEN x%10=1 THEN 'image' ELSE 'text' END,'sample','h'||x,
 CASE WHEN x%10=0 THEN 'https://example.org/'||x ELSE '工作记录'||x END,
 'gongzuojilu','gzjl','macos',printf('%07d',x),printf('%07d',x),
 CASE WHEN x%7=0 THEN 'meeting' END, x%41=0, x%5=0,CASE WHEN x%3=0 THEN 'g' END FROM seq`, n)
	return s
}

func TestWindowCountInvalidation(t *testing.T) {
	s := fixtureWindow(t, 100)
	q := ListQuery{Tab: "link", Limit: 5, ExcludeSensitiveSearch: true}
	check := func(want int64) {
		t.Helper()
		p, err := s.Window(t.Context(), q)
		if err != nil || p.Total != want {
			t.Fatalf("%+v: got %d want %d (%v)", q, p.Total, want, err)
		}
	}
	check(10)
	q.Offset = 5
	check(10)
	execSQL(t, s.db, "UPDATE clipboard_items SET is_sensitive=1 WHERE id='r-10'")
	check(9)
	q.ExcludeSensitiveSearch = false
	check(10)
	q.GroupID = "g"
	check(3)
	q = ListQuery{Keyword: "story", Limit: 5}
	check(0)
	if err := s.SetNote(t.Context(), "r-10", new("story")); err != nil {
		t.Fatal(err)
	}
	check(1)
	execSQL(t, s.db, "DELETE FROM clipboard_items WHERE id='r-10'")
	check(0)
}

func TestWindowIndexMatchesQueryAndExternalChanges(t *testing.T) {
	s := fixtureWindow(t, 2100)
	ctx := t.Context()
	for _, q := range []ListQuery{{Tab: "all"}, {Tab: "text", GroupID: "g"}, {Tab: "link", ExcludeSensitiveSearch: true}, {Keyword: "meeting"}, {Tab: "favorite", Sort: "createdAtDesc"}, {Tab: "image", Sort: "useCountDesc"}} {
		q.Limit = 30
		for _, offset := range []int{0, 130, 2, 200, 505, 1020, 210, 2098, 2200} {
			q.Offset = offset
			got, err := s.Window(ctx, q)
			if err != nil {
				t.Fatal(err)
			}
			want, err := s.Query(ctx, q)
			if err != nil || len(got.Items) != len(want.Items) || got.HasMore != want.HasMore {
				t.Fatal(q, err)
			}
			for i, item := range got.Items {
				if item.ID != want.Items[i].ID {
					t.Fatalf("%+v row %d: %v vs %v", q, i, item.ID, want.Items[i].ID)
				}
			}
		}
	}
	var name string
	if err := s.db.QueryRow("SELECT file FROM pragma_database_list WHERE name='main'").Scan(&name); err != nil {
		t.Fatal(err)
	}
	second := openTest(t, name)
	q := ListQuery{Tab: "link", Limit: 30, Offset: 150}
	before, err := s.Window(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	execSQL(t, second.db, "DELETE FROM clipboard_items WHERE id=?", before.Items[0].ID)
	after, err := s.Window(ctx, q)
	if err != nil || after.Total != before.Total-1 || after.Items[0].ID == before.Items[0].ID {
		t.Fatal(after.Total, err)
	}
}

func BenchmarkWindow(b *testing.B) {
	for _, size := range []int{50000, 100000} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			s := fixtureWindow(b, size)
			for name, q := range map[string]ListQuery{
				"all": {Tab: "all"}, "text": {Tab: "text"}, "link": {Tab: "link"}, "image": {Tab: "image"}, "favorite": {Tab: "favorite"},
				"pinyin": {Keyword: "gongzuo"}, "keyword": {Keyword: "工作记录"}, "note": {Keyword: "meeting"},
				"group": {Tab: "text", GroupID: "g"}, "sensitive": {Tab: "link", ExcludeSensitiveSearch: true},
			} {
				b.Run(name, func(b *testing.B) {
					q.Limit = 30
					start := time.Now()
					p, err := s.Window(b.Context(), q)
					first := time.Since(start)
					if err != nil || p.Total < 60 {
						b.Fatal(p.Total, err)
					}
					var samples []time.Duration
					for b.Loop() {
						q.Offset = (len(samples) * 30) % int(p.Total-30)
						if len(samples)%2 == 1 {
							q.Offset = int(p.Total) - 30 - q.Offset
						}
						start = time.Now()
						page, err := s.Window(b.Context(), q)
						if err != nil || len(page.Items) != 30 || page.Total != p.Total {
							b.Fatal(page.Total, err)
						}
						samples = append(samples, time.Since(start))
					}
					slices.Sort(samples)
					b.ReportMetric(float64(first.Microseconds())/1000, "ms/first")
					b.ReportMetric(float64(samples[(len(samples)*95-1)/100].Microseconds())/1000, "ms/p95")
				})
			}
		})
	}
}

// 区分刚写入后首次深滚和已经缓存的相邻分页。
func BenchmarkWindowAfterWrite(b *testing.B) {
	s := fixtureWindow(b, 50000)
	for _, q := range []ListQuery{{Tab: "all"}, {Tab: "text"}, {Tab: "link"}, {Tab: "search", Keyword: "工作记录"}} {
		b.Run(q.Tab, func(b *testing.B) {
			if q.Tab == "search" {
				q.Tab = "all"
			}
			q.Limit = 30
			q.IncludeLinkPreviews = true
			q.ExcludeSensitiveSearch = true
			var cold, warm time.Duration
			for b.Loop() {
				if err := s.MarkUsed(b.Context(), "r-1"); err != nil {
					b.Fatal(err)
				}
				for _, offset := range []int{0, 200, 300} {
					q.Offset = offset
					start := time.Now()
					if _, err := s.Window(b.Context(), q); err != nil {
						b.Fatal(err)
					}
					if offset == 200 {
						cold += time.Since(start)
					} else if offset == 300 {
						warm += time.Since(start)
					}
				}
			}
			b.ReportMetric(float64(cold.Microseconds())/1000/float64(b.N), "ms/cold")
			b.ReportMetric(float64(warm.Microseconds())/1000/float64(b.N), "ms/warm")
		})
	}
}
