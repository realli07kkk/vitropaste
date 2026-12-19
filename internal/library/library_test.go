package library

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"github.com/ncruces/go-sqlite3/driver"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/realli07kkk/vitropaste/internal/core/backup"
	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/paths"
	"github.com/realli07kkk/vitropaste/internal/core/transfer"
	"github.com/realli07kkk/vitropaste/internal/storage"
)

func newLibrary(t *testing.T) (*Library, paths.Layout) {
	t.Helper()
	l, err := paths.Resolve(t.TempDir(), "dev")
	if err != nil {
		t.Fatal(err)
	}
	b, err := Open(t.Context(), l, "en-US")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	return b, l
}
func TestTryWithDuringSwitch(t *testing.T) {
	b, _ := newLibrary(t)
	called := false
	read := func(d *Data) error {
		called = true
		return nil
	}
	b.mu.Lock()
	ok, err := b.TryWith(read)
	b.mu.Unlock()
	if called || ok || err != nil {
		t.Fatal("accessed busy library", ok, err)
	}
	if ok, err = b.TryWith(read); !called || !ok || err != nil {
		t.Fatal("missed available library", ok, err)
	}
}

func capture(t *testing.T, b *Library, plain string) {
	t.Helper()
	if err := b.With(func(d *Data) error {
		_, err := d.Store.RecordText(t.Context(), clipboard.TextPayload{Plain: plain}, d.Settings.Snapshot().TextPolicy(), storage.Origin{Platform: "macos"}, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
func checkCount(t *testing.T, b *Library, n int64, gen uint64) {
	t.Helper()
	if err := b.With(func(d *Data) error {
		c, err := d.Store.Counts(t.Context())
		if c.Items != n || gen != d.Generation {
			t.Fatalf("counts %+v generation %d", c, d.Generation)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestBackupRoundTrip(t *testing.T) {
	var progress transfer.Progress
	ctx := progress.Track(t.Context())
	b, l := newLibrary(t)
	capture(t, b, "first")
	if err := os.MkdirAll(l.Resources(), 0700); err != nil {
		t.Fatal(err)
	}
	resource := filepath.Join(l.Resources(), "file.png")
	if err := os.WriteFile(resource, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	plain, err := b.Export(ctx, filepath.Join(t.TempDir(), "plain"), "", "1.0")
	if err != nil {
		t.Fatal(err)
	}
	enc, err := b.Export(ctx, filepath.Join(t.TempDir(), "protected"), "password1", "1.0")
	if err != nil {
		t.Fatal(err)
	}
	if progress.Current() != transfer.Commit {
		t.Fatal("打包结束前未报告写入阶段")
	}
	for path, want := range map[string]bool{plain: false, enc: true} {
		mode, err := backup.Encrypted(path)
		if err != nil || mode != want {
			t.Fatal(mode, err)
		}
	}
	capture(t, b, "second")
	ctx = progress.Track(t.Context())
	if _, err = b.Import(ctx, enc, "wrong", false); err == nil {
		t.Fatal("accepted wrong password")
	}
	if progress.Current() != transfer.Prepare {
		t.Fatal("校验失败仍推进了恢复阶段")
	}
	checkCount(t, b, 2, 1)
	if err = os.WriteFile(resource, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = b.With(func(d *Data) error { return d.Settings.Update([]byte(`{"appearance":{"theme":"dark"}}`)) }); err != nil {
		t.Fatal(err)
	}
	if _, err = b.Import(ctx, enc, "password1", false); err != nil {
		t.Fatal(err)
	}
	if progress.Current() != transfer.Commit {
		t.Fatal("恢复未报告切换阶段")
	}
	checkCount(t, b, 1, 2)
	r, err := os.ReadFile(resource)
	if err != nil || string(r) != "old" {
		t.Fatal(string(r), err)
	}
	dst, _ := newLibrary(t)
	capture(t, dst, "other")
	if err := dst.With(func(d *Data) error { return d.Settings.Update([]byte(`{"appearance":{"theme":"dark"}}`)) }); err != nil {
		t.Fatal(err)
	}
	result, err := dst.Import(ctx, plain, "", true)
	if err != nil || result.Imported != 1 || result.Skipped != 0 {
		t.Fatal(result, err)
	}
	result, err = dst.Import(ctx, plain, "", true)
	if err != nil || result.Imported != 0 || result.Skipped != 1 {
		t.Fatal(result, err)
	}
	checkCount(t, dst, 2, 3)
	dst.With(func(d *Data) error {
		if d.Settings.Snapshot().Appearance.Theme != "dark" {
			t.Fatal("merge overwrote local theme")
		}
		return nil
	})
	// 两代历史签名只影响前缀长度，之后沿用相同的长度字段、JSON 头和密文。
	data, err := os.ReadFile(enc)
	if err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []string{"EASY", "ECO"} {
		legacy := filepath.Join(t.TempDir(), "sample."+prefix+"PASTEBAK")
		if err = os.WriteFile(legacy, append([]byte(prefix+"PASTEBAK1"), data[len("VITROPASTEBAK1"):]...), 0600); err != nil {
			t.Fatal(err)
		}
		tmp, err := backup.Extract(ctx, legacy, "password1", t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		os.RemoveAll(tmp)
	}
}
func TestImportRejectsBrokenArchives(t *testing.T) {
	b, _ := newLibrary(t)
	capture(t, b, "original")
	for _, extra := range []string{"resources/../../escape", "db/clipboard.db", "config/settings.json"} {
		file := filepath.Join(t.TempDir(), "bad.vitropastebak")
		f, err := os.Create(file)
		if err != nil {
			t.Fatal(err)
		}
		z := zip.NewWriter(f)
		for _, v := range []struct{ k, v string }{{"manifest.json", `{"formatVersion":1}`}, {extra, "junk"}} {
			w, err := z.Create(v.k)
			if err != nil {
				t.Fatal(err)
			}
			ioData := []byte(v.v)
			if _, err = w.Write(ioData); err != nil {
				t.Fatal(err)
			}
		}
		if err = z.Close(); err != nil {
			t.Fatal(err)
		}
		f.Close()
		if _, err = b.Import(t.Context(), file, "", false); err == nil {
			t.Fatal("accepted broken archive")
		}
		checkCount(t, b, 1, 1)
	}
}

func TestMoveAndRecover(t *testing.T) {
	var progress transfer.Progress
	ctx := progress.Track(context.Background())
	b, l := newLibrary(t)
	capture(t, b, "move me")
	dest := l.CustomRoot(t.TempDir())
	if err := b.Move(ctx, dest); err != nil {
		t.Fatal(err)
	}
	if progress.Current() != transfer.Commit {
		t.Fatal("迁移未报告切换阶段")
	}
	checkCount(t, b, 1, 2)
	next, err := paths.Resolve(filepath.Dir(l.Anchor), "dev")
	if err != nil || next.Root != dest {
		t.Fatal(next, err)
	}
	if _, err = os.Stat(l.Database()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("old data still at anchor", err)
	}
	if err = b.Close(); err != nil {
		t.Fatal(err)
	}
	work, err := os.MkdirTemp(dest, ".vitropaste-swap-*")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Join(work, "next", "config"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(work, "next", "config", "settings.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(next.Settings())
	if err != nil {
		t.Fatal(err)
	}
	j, err := prepareSwap(dest, work, []string{"db", "config"})
	if err != nil {
		t.Fatal(err)
	}
	if err = install(dest, j); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, next, "en-US")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	checkCount(t, reopened, 1, 1)
	restored, err := os.ReadFile(next.Settings())
	if err != nil || !bytes.Equal(original, restored) {
		t.Fatal("settings not recovered", err)
	}
}

func TestLegacyImportOnlyOnRequest(t *testing.T) {
	b, _ := newLibrary(t)
	file := filepath.Join(t.TempDir(), "previous.db")
	db, err := driver.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE history(id INTEGER,type TEXT,value TEXT,favorite INTEGER,createTime TEXT,note TEXT,width INTEGER,height INTEGER);
	INSERT INTO history VALUES(1,'text','普通记录',0,'2020-02-03 14:15:16','note',0,0),(2,'text','重庆现场记录',1,'2020-02-04 14:15:16','important',0,0)`)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	original, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	r, err := b.ImportLegacy(t.Context(), file, "favorite")
	if err != nil || r.Imported != 1 {
		t.Fatal(r, err)
	}
	r, err = b.ImportLegacy(t.Context(), file, "all")
	if err != nil || r.Imported != 1 || r.Skipped != 1 {
		t.Fatal(r, err)
	}
	err = b.With(func(d *Data) error {
		p, err := d.Store.Query(t.Context(), storage.ListQuery{Tab: "favorite", Limit: 20})
		if err != nil {
			return err
		}
		if len(p.Items) != 1 || *p.Items[0].Note != "important" {
			t.Fatal(p)
		}
		i, err := d.Store.Item(t.Context(), p.Items[0].ID)
		if err != nil {
			return err
		}
		if !strings.HasPrefix(i.CreatedAt, "2020-02-04") || !i.Favorite {
			t.Fatal(i)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(original, after) {
		t.Fatal("source changed", err)
	}
}

func TestLinkCacheBackupAndMerge(t *testing.T) {
	ctx := t.Context()
	b, layout := newLibrary(t)
	const address = "https://example.org/article"
	capture(t, b, address)
	iconDir := filepath.Join(layout.Resources(), "link-icons")
	if err := os.MkdirAll(iconDir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"referenced.png", "orphan.png"} {
		if err := os.WriteFile(filepath.Join(iconDir, file), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var id string
	if err := b.With(func(d *Data) error {
		page, err := d.Store.Window(ctx, storage.ListQuery{Limit: 1})
		if err != nil {
			return err
		}
		id = page.Items[0].ID
		now := time.Now()
		return d.Store.SaveLinkPreview(ctx, id, address, storage.LinkPreview{Title: "Birch", IconFile: "referenced.png", ExpiresAt: now.Add(time.Hour).Unix()}, false, now)
	}); err != nil {
		t.Fatal(err)
	}
	file, err := b.Export(ctx, filepath.Join(t.TempDir(), "links"), "", "test")
	if err != nil {
		t.Fatal(err)
	}
	for _, merge := range []bool{true, false} {
		dest, loc := newLibrary(t)
		if _, err := dest.Import(ctx, file, "", merge); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(loc.Resources(), "link-icons", "orphan.png")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		_, err := os.Stat(filepath.Join(loc.Resources(), "link-icons", "referenced.png"))
		if merge && !errors.Is(err, os.ErrNotExist) || !merge && err != nil {
			t.Fatal(merge, err)
		}
		err = dest.With(func(d *Data) error {
			page, err := d.Store.Window(ctx, storage.ListQuery{Keyword: "Birch", Limit: 5, IncludeLinkPreviews: true})
			if err != nil {
				return err
			}
			if merge && page.Total != 0 || !merge && (page.Total != 1 || page.Items[0].ID != id) {
				t.Fatalf("merge=%t %+v", merge, page)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
