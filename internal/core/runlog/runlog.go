// Package runlog 管理 VitroPaste 运行日志的轮转与本地导出。
package runlog

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"gopkg.in/natefinch/lumberjack.v2"
)

const (
	filename   = "vitropaste.log"
	backupName = "vitropaste-2006-01-02T15-04-05.000.log"
	maxSizeMB  = 5
	maxBackups = 3
	maxAgeDays = 14
)

var ErrNoLogs = errors.New("no recent logs")

func Open(dir string) (*lumberjack.Logger, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return &lumberjack.Logger{
		Filename: filepath.Join(dir, filename), MaxSize: maxSizeMB, MaxBackups: maxBackups, MaxAge: maxAgeDays,
	}, nil
}

func Export(ctx context.Context, dir, desktop string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return "", ErrNoLogs
	}
	if err != nil {
		return "", err
	}
	now := time.Now()
	out, err := os.CreateTemp(desktop, "VitroPaste-Logs-"+now.Format("20060102-150405")+"-*.zip")
	if err != nil {
		return "", err
	}
	z := zip.NewWriter(out)
	err = writeLogs(ctx, z, dir, files, now.Add(-maxAgeDays*24*time.Hour))
	if err = errors.Join(err, z.Close(), out.Close(), ctx.Err()); err != nil {
		os.Remove(out.Name())
		return "", err
	}
	return out.Name(), nil
}

func writeLogs(ctx context.Context, z *zip.Writer, dir string, files []os.DirEntry, since time.Time) error {
	count, backups := 0, 0
	// ReadDir 按文件名排序，倒序读取时先取当前文件，再按轮转时间从新到旧收集。
	for _, entry := range slices.Backward(files) {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := entry.Name()
		if !entry.Type().IsRegular() {
			continue
		}
		if name != filename {
			rotated, err := time.Parse(backupName, name)
			if err != nil || rotated.Before(since) || backups >= maxBackups {
				continue
			}
			backups++
		}
		info, err := entry.Info()
		if errors.Is(err, os.ErrNotExist) {
			continue // 收集时文件可能刚好被轮转清理。
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.ModTime().Before(since) || info.Size() > maxSizeMB<<20 {
			continue
		}
		data, err := recentLines(filepath.Join(dir, name), info, since)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if len(data) == 0 {
			continue
		}
		w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: info.ModTime()})
		if err != nil {
			return err
		}
		if _, err = w.Write(data); err != nil {
			return err
		}
		count++
	}
	if count == 0 {
		return ErrNoLogs
	}
	return nil
}

func recentLines(path string, info os.FileInfo, since time.Time) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// 只读取打开前已写入的部分，跳过在此期间被替换的文件。
	if opened, err := f.Stat(); err != nil || !os.SameFile(info, opened) {
		return nil, err
	}
	data := make([]byte, info.Size())
	if _, err := io.ReadFull(f, data); err != nil {
		return nil, err
	}
	// 低频日志可能很久都未轮转。按 slog.TextHandler 的时间戳剔除过期行。
	recent := data[:0]
	for line := range bytes.Lines(data) {
		if rest, ok := bytes.CutPrefix(line, []byte("time=")); ok {
			stamp, _, _ := bytes.Cut(rest, []byte(" "))
			if t, err := time.Parse(time.RFC3339, string(stamp)); err == nil && t.Before(since) {
				continue
			}
		}
		recent = append(recent, line...)
	}
	return recent, nil
}
