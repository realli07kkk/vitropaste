package runlog

import (
	"archive/zip"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestExportRecentLogs(t *testing.T) {
	dir, desktop := t.TempDir(), t.TempDir()
	log, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	handler := slog.NewTextHandler(log, nil)
	now := time.Now().UTC()
	write := func(at time.Time, message string) {
		t.Helper()
		if err := handler.Handle(t.Context(), slog.NewRecord(at, slog.LevelInfo, message, 0)); err != nil {
			t.Fatal(err)
		}
	}
	write(now.Add(-15*24*time.Hour), "expired")
	write(now.Add(-time.Hour), "previous")
	if err := log.Rotate(); err != nil {
		t.Fatal(err)
	}
	write(now, "current")
	for i := range 2 {
		path, err := Export(t.Context(), dir, desktop)
		if err != nil {
			t.Fatal(err)
		}
		z, err := zip.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		defer z.Close()
		if len(z.File) != 2 || z.File[0].Name != filename {
			t.Fatal(z.File)
		}
		for index, want := range []string{"current", "previous"} {
			data, err := fs.ReadFile(z, z.File[index].Name)
			if err != nil || !strings.Contains(string(data), want) || strings.Contains(string(data), "expired") {
				t.Fatal(string(data), err)
			}
		}
		files, err := os.ReadDir(desktop)
		if err != nil || len(files) != i+1 {
			t.Fatal("多次导出不得覆盖已有压缩包", files, err)
		}
	}
}

func TestExportLogSelection(t *testing.T) {
	dir, desktop := t.TempDir(), t.TempDir()
	now := time.Now().UTC()
	name := func(days int) string { return now.AddDate(0, 0, -days).Format(backupName) }
	for _, file := range []string{name(1), name(2), name(3), name(4), name(21), "settings.json", "other.log", "vitropaste-private.log"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(file), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(filepath.Join(dir, "settings.json"), filepath.Join(dir, filename)); err != nil {
			t.Fatal(err)
		}
	}
	path, err := Export(t.Context(), dir, desktop)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if len(z.File) != 3 {
		t.Fatal(z.File)
	}
	for i, file := range z.File {
		if file.Name != name(i+1) || file.Method != zip.Deflate {
			t.Fatal(file.Name, file.Method)
		}
	}
}

func TestExportNoLogsAndCancellation(t *testing.T) {
	dir, desktop := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, filename), []byte("time=2000-01-01T01:00:00Z level=INFO msg=old\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Export(t.Context(), dir, desktop); !errors.Is(err, ErrNoLogs) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Export(ctx, dir, desktop); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	files, err := os.ReadDir(desktop)
	if err != nil || len(files) != 0 {
		t.Fatal("不应留下空包或临时文件", files, err)
	}
}
