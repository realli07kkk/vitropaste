package storage

import (
	"context"
	"github.com/ncruces/go-sqlite3/driver"
	"path/filepath"
	"testing"
)

func TestDamagedStagedFTS(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stage.db")
	s := openTest(t, path)
	recordPlain(t, s, "会议纪要")
	execSQL(t, s.db, "INSERT INTO clipboard_items_fts(clipboard_items_fts) VALUES('delete-all')")
	s.Close()
	if err := PrepareStaged(t.Context(), path); err == nil {
		t.Fatal("mismatched FTS accepted")
	}
}
func TestStagedMigrationAndIcons(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v1.db")
	v1Database(t, path)
	if err := PrepareStaged(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	db, err := driver.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var version int
	if err = db.QueryRow("SELECT max(version) FROM _sqlx_migrations").Scan(&version); err != nil || version != len(migrations) {
		t.Fatal(version, err)
	}
	var indexes int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE type='index' AND name IN ('idx_clipboard_items_pin_created','idx_clipboard_items_pin_used','idx_clipboard_items_pin_updated','idx_clipboard_items_group_id')").Scan(&indexes); err != nil || indexes != 4 {
		t.Fatal(indexes, err)
	}
	s := openTest(t, filepath.Join(t.TempDir(), "app.db"))
	icon := FileIcon{"doc", "macos", "one.png"}
	if err = s.SetFileIcon(context.Background(), icon); err != nil {
		t.Fatal(err)
	}
	icon.File = "two.png"
	if err = s.SetFileIcon(t.Context(), icon); err != nil {
		t.Fatal(err)
	}
	if f, err := s.FileIcon(t.Context(), "doc", "macos"); err != nil || f != "two.png" {
		t.Fatal(f, err)
	}
}
