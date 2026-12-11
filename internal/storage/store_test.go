package storage

import (
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ncruces/go-sqlite3/driver"
)

func execSQL(t testing.TB, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}
func openTest(t testing.TB, path string) *Store {
	t.Helper()
	store, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}
func v1Database(t *testing.T, path string) {
	t.Helper()
	db, err := driver.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	execSQL(t, db, migrationLedger)
	execSQL(t, db, initialSQL)
	// 固定已发布的 SQLx 指纹，避免用被测脚本自我生成预期值。
	sum, err := hex.DecodeString("bfa656aa68eed66f8dab5bacb9efa4bafeb11713fd417239e05f7b4c5757330fae5eafeeb138771c6d18785670c44b05")
	if err != nil {
		t.Fatal(err)
	}
	execSQL(t, db, `INSERT INTO _sqlx_migrations(version,description,success,checksum,execution_time) VALUES(1,'init',1,?,1)`, sum)
	execSQL(t, db, `INSERT INTO clipboard_items(id,kind,content,search_text,content_hash,platform,created_at,updated_at)
	VALUES('original','text','历史记录','历史记录','hash','macos','2026-01-01','2026-01-02')`)
}
func TestUpgradeAndSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "历史 #%1.db")
	v1Database(t, path)
	s := openTest(t, path)
	var ts, checksum string
	if err := s.db.QueryRow("SELECT updated_at FROM clipboard_items WHERE id='original'").Scan(&ts); err != nil || ts != "2026-01-02" {
		t.Fatal(ts, err)
	}
	if err := s.db.QueryRow("SELECT lower(hex(checksum)) FROM _sqlx_migrations WHERE version=2").Scan(&checksum); err != nil || checksum != "7e85ad35639ef5e0ff6e8bcdfe30a3f6fb1614e466dce059a34b10725b37206ee0bb16d1b642343d62f3a1d19b0ec1f3" {
		t.Fatal(checksum, err)
	}
	execSQL(t, s.db, "INSERT INTO clipboard_items_fts(clipboard_items_fts,rank) VALUES('integrity-check',1)")
	snap := path + ".pre-upgrade"
	before, err := os.Stat(snap)
	if err != nil {
		t.Fatal(err)
	}
	db, err := driver.Open(snap)
	if err != nil {
		t.Fatal(err)
	}
	var version, count int
	if err := db.QueryRow("SELECT MAX(version),(SELECT COUNT(*) FROM clipboard_items WHERE id='original') FROM _sqlx_migrations").Scan(&version, &count); err != nil || version != 1 || count != 1 {
		t.Fatal(version, count, err)
	}
	db.Close()
	s.Close()
	openTest(t, path)
	after, err := os.Stat(snap)
	if err != nil || !os.SameFile(before, after) {
		t.Fatal("snapshot replaced on reopen", err)
	}
}
func TestInvalidLedger(t *testing.T) {
	for _, tc := range []struct{ name, change string }{
		{"checksum", "UPDATE _sqlx_migrations SET checksum=x'12'"},
		{"dirty", "UPDATE _sqlx_migrations SET success=0"},
		{"future", "UPDATE _sqlx_migrations SET version=3"},
		{"gap", "UPDATE _sqlx_migrations SET version=2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "history.db")
			v1Database(t, path)
			db, err := driver.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			execSQL(t, db, tc.change)
			db.Close()
			if s, err := Open(t.Context(), path); err == nil {
				s.Close()
				t.Fatal("invalid ledger accepted")
			}
			if _, err := os.Stat(path + ".pre-upgrade"); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("unexpected snapshot", err)
			}
		})
	}
}
func TestSearch(t *testing.T) {
	s := openTest(t, filepath.Join(t.TempDir(), "dev", "db", "clipboard.db"))
	for _, v := range []struct {
		id, text, note, full, initials string
		pin                            int
	}{
		{"meeting", "会议纪要", "讨论预算", "huiyijiyao", "hyjy", 1},
		{"literal", "alpha 项目记录", "beta huiyi", "", "", 0},
		{"mixed", "alpha 标记", "", "betatest", "", 0},
		{"special", `100%_\`, "", "", "", 0},
	} {
		execSQL(t, s.db, `INSERT INTO clipboard_items(id,kind,content,content_hash,search_text,note,search_pinyin,search_pinyin_initials,is_pinned,platform,created_at,updated_at)
		VALUES(?,'text',?,'hash',?,?,?,?,?,'windows','2026','2026')`, v.id, v.text, v.text, v.note, v.full, v.initials, v.pin)
	}
	for _, tc := range []struct {
		q    string
		want []string
	}{
		{"会议", []string{"meeting"}}, {"讨论预算", []string{"meeting"}}, {"会议纪", []string{"meeting"}},
		{"HY", []string{"meeting"}}, {"HUI YI", []string{"meeting"}}, {"huiyi", []string{"meeting", "literal"}},
		{"alpha beta", []string{"literal"}}, {"beta", []string{"mixed", "literal"}},
		{"h", []string{"mixed", "literal"}}, {"%_", []string{"special"}}, {`\`, []string{"special"}}, {`a"b`, nil},
	} {
		t.Run(tc.q, func(t *testing.T) {
			page, err := s.Search(t.Context(), tc.q, 0, 10)
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, v := range page.Items {
				ids = append(ids, v.ID)
			}
			if !slices.Equal(ids, tc.want) {
				t.Fatalf("got %v, want %v", ids, tc.want)
			}
		})
	}
	p, err := s.Search(t.Context(), "", 0, 2)
	if err != nil || !p.HasMore || p.Items[0].ID != "meeting" {
		t.Fatal(p, err)
	}
	p, err = s.Search(t.Context(), "", 2, 2)
	if err != nil || p.HasMore || len(p.Items) != 2 {
		t.Fatal(p, err)
	}
}

func TestBackfillIsResumable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.db")
	v1Database(t, path)
	s := openTest(t, path)
	execSQL(t, s.db, `WITH RECURSIVE seq(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM seq WHERE x<210)
	INSERT INTO clipboard_items(id,kind,content,content_hash,search_text,platform,created_at,updated_at)
	SELECT 'row-'||x,'text','重庆银行','hash',CASE WHEN x=1 THEN NULL WHEN x=2 THEN '' ELSE '重庆'||char(0)||'银行' END,'windows','start','keep' FROM seq`)
	for _, want := range []int64{211, 0} {
		n, err := s.BackfillPinyin(t.Context())
		if err != nil || n != want {
			t.Fatalf("updated %d, want %d: %v", n, want, err)
		}
	}
	page, err := s.Search(t.Context(), "cqyh", 0, 5)
	if err != nil || len(page.Items) != 5 || !page.HasMore {
		t.Fatal(page, err)
	}
	var count int
	if err = s.db.QueryRow("SELECT COUNT(*) FROM clipboard_items WHERE updated_at='keep' AND search_pinyin_version=1").Scan(&count); err != nil || count != 210 {
		t.Fatal(count, err)
	}
}

func BenchmarkSearch50k(b *testing.B) {
	s := openTest(b, filepath.Join(b.TempDir(), "history.db"))
	execSQL(b, s.db, `WITH RECURSIVE seq(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM seq WHERE x<50000)
	INSERT INTO clipboard_items(id,kind,content,content_hash,search_text,search_pinyin,search_pinyin_initials,platform,created_at,updated_at)
	SELECT printf('r-%05d',x),'text','sample','h'||x,
	CASE WHEN x%100=0 THEN '会议纪要'||x ELSE '工作记录'||x END,
	CASE WHEN x%100=0 THEN 'huiyijiyao' ELSE 'gongzuojilu' END,
	CASE WHEN x%100=0 THEN 'hyjy' ELSE 'gzjl' END,'macos','2026','2026' FROM seq`)
	for _, q := range []string{"会议", "会议纪要", "hy", "huiyi"} {
		b.Run(q, func(b *testing.B) {
			for b.Loop() {
				page, err := s.Search(b.Context(), q, 0, 30)
				if err != nil || !page.HasMore || len(page.Items) != 30 {
					b.Fatal(page, err)
				}
			}
		})
	}
}

func TestOpenRejectsUnrelatedSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "different.db")
	db, err := driver.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	execSQL(t, db, "CREATE TABLE unrelated (id INTEGER)")
	if s, err := Open(t.Context(), path); err == nil {
		s.Close()
		t.Fatal("unexpectedly adopted unrelated database")
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_schema WHERE name IN ('clipboard_items','_sqlx_migrations')").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}
