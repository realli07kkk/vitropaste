package library

import (
	"archive/zip"
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/paths"
	"github.com/realli07kkk/vitropaste/internal/storage"
)

func mustOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestOfflineRootIsRemembered(t *testing.T) {
	b, l := newLibrary(t)
	capture(t, b, "keep")
	dest := l.CustomRoot(t.TempDir())
	mustOK(t, b.Move(t.Context(), dest))
	mustOK(t, b.Close())
	mustOK(t, os.Rename(dest, dest+".offline"))
	fallback, err := paths.Resolve(filepath.Dir(l.Anchor), "dev")
	mustOK(t, err)
	mustOK(t, os.Rename(dest+".offline", dest))
	online, err := paths.Resolve(filepath.Dir(l.Anchor), "dev")
	mustOK(t, err)
	if online.Root != dest {
		t.Error("断开目录导致永久回退")
	}
	other, err := Open(t.Context(), fallback, "zh")
	mustOK(t, err)
	defer other.Close()
	capture(t, other, "offline")
	if err = other.Move(t.Context(), dest); err == nil {
		t.Fatal("覆盖了已存在的自定义数据库")
	}
	path, err := other.Export(t.Context(), filepath.Join(t.TempDir(), "offline"), "", "test")
	mustOK(t, err)
	live, err := Open(t.Context(), online, "zh")
	mustOK(t, err)
	defer live.Close()
	checkCount(t, live, 1, 1)
	_, err = live.Import(t.Context(), path, "", true)
	mustOK(t, err)
	checkCount(t, live, 2, 2)
}
func addImage(t *testing.T, b *Library, l paths.Layout) string {
	var buf bytes.Buffer
	mustOK(t, png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 8, 9))))
	e, err := clipboard.StorePNG(l.Resources(), buf.Bytes())
	mustOK(t, err)
	_, err = clipboard.Thumbnail(l.Resources(), e.Content)
	mustOK(t, err)
	mustOK(t, b.With(func(d *Data) error {
		_, err := d.Store.Record(t.Context(), e, storage.Origin{Platform: "macos"})
		return err
	}))
	return e.Content
}

func TestLegacySelectedImageResources(t *testing.T) {
	src, l := newLibrary(t)
	name := addImage(t, src, l)
	mustOK(t, src.With(func(d *Data) error {
		r, err := d.Store.RecordText(t.Context(), clipboard.TextPayload{Plain: "keep"}, clipboard.DefaultTextPolicy(), storage.Origin{Platform: "macos"}, nil)
		if err != nil {
			return err
		}
		return d.Store.SetFavorite(t.Context(), r.ID, true)
	}))
	mustOK(t, src.Close())
	dst, d := newLibrary(t)
	_, err := dst.ImportLegacy(t.Context(), l.Database(), "favorite")
	mustOK(t, err)
	checkCount(t, dst, 1, 2)
	for _, thumb := range []bool{false, true} {
		path, err := clipboard.ImagePath(d.Resources(), name, thumb)
		mustOK(t, err)
		if _, err = os.Stat(path); !os.IsNotExist(err) {
			t.Error("导入了被过滤的图片", path)
		}
	}
	// 模拟已有的无引用资源，确保导出时也按快照过滤。
	mustOK(t, copySelected(l.Resources(), d.Resources(), copyOptions{}))
	path, err := dst.Export(t.Context(), filepath.Join(t.TempDir(), "selected"), "", "test")
	mustOK(t, err)
	z, err := zip.OpenReader(path)
	mustOK(t, err)
	defer z.Close()
	for _, f := range z.File {
		if strings.Contains(f.Name, name) {
			t.Errorf("导出了未选中的图片 %s", f.Name)
		}
	}
}

func TestMissingImageAbortsBackup(t *testing.T) {
	ctx := t.Context()
	b, l := newLibrary(t)
	name := addImage(t, b, l)
	good, err := b.Export(ctx, filepath.Join(t.TempDir(), "good"), "", "test")
	mustOK(t, err)
	dst, _ := newLibrary(t)
	_, err = dst.Import(ctx, good, "", false)
	mustOK(t, err)
	capture(t, dst, "keep")
	original, err := clipboard.ImagePath(l.Resources(), name, false)
	mustOK(t, err)
	mustOK(t, os.Rename(original, original+".tmp"))
	if _, err = b.Export(ctx, filepath.Join(t.TempDir(), "missing"), "", "test"); err == nil {
		t.Error("缺失原图仍能导出")
	}
	z, err := zip.OpenReader(good)
	mustOK(t, err)
	defer z.Close()
	bad := filepath.Join(t.TempDir(), "incomplete.vitropastebak")
	out, err := os.Create(bad)
	mustOK(t, err)
	w := zip.NewWriter(out)
	for _, f := range z.File {
		if !strings.Contains(f.Name, "/origin/") {
			mustOK(t, w.Copy(f))
		}
	}
	mustOK(t, w.Close())
	mustOK(t, out.Close())
	if _, err = dst.Import(ctx, bad, "", false); err == nil {
		t.Fatal("缺失原图仍能覆盖")
	}
	checkCount(t, dst, 2, 2)
}

func TestImportDoesNotOverwriteConcurrentCapture(t *testing.T) {
	b, l := newLibrary(t)
	path, err := b.Export(t.Context(), filepath.Join(t.TempDir(), "snapshot"), "", "test")
	mustOK(t, err)
	done := make(chan error, 1)
	// 暂时保留读锁，模拟覆盖包已在后台解压、尚未切换数据库时的复制。
	mustOK(t, b.With(func(d *Data) error {
		go func() { _, err := b.Import(t.Context(), path, "", false); done <- err }()
		deadline := time.Now().Add(5 * time.Second)
		for {
			folders, err := filepath.Glob(filepath.Join(l.Root, ".vitropaste-import-*"))
			if err != nil {
				return err
			}
			if len(folders) > 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("等待解压超时")
			}
			time.Sleep(time.Millisecond)
		}
		_, err := d.Store.RecordText(t.Context(), clipboard.TextPayload{Plain: "new"}, clipboard.DefaultTextPolicy(), storage.Origin{Platform: "macos"}, nil)
		return err
	}))
	if err := <-done; err == nil || !strings.Contains(err.Error(), "已取消覆盖") {
		t.Fatal(err)
	}
	checkCount(t, b, 1, 1)
}
