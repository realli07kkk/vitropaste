// Package library coordinates the history pool, preferences, resources and their location.
package library

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/realli07kkk/vitropaste/internal/atomicfile"
	"github.com/realli07kkk/vitropaste/internal/core/backup"
	"github.com/realli07kkk/vitropaste/internal/core/paths"
	"github.com/realli07kkk/vitropaste/internal/core/settings"
	"github.com/realli07kkk/vitropaste/internal/core/transfer"
	"github.com/realli07kkk/vitropaste/internal/storage"
)

type Data struct {
	Store      *storage.Store
	Settings   *settings.Store
	Layout     paths.Layout
	Generation uint64
}
type Library struct {
	searchRevision atomic.Uint64
	mu             sync.RWMutex
	current        *Data
	locale         string
	stopBackfill   func()
}

func load(ctx context.Context, l paths.Layout, locale string, gen uint64) (*Data, error) {
	cfg, err := settings.Open(l.Settings(), locale)
	if err != nil {
		return nil, err
	}
	s, err := storage.Open(ctx, l.Database())
	if err != nil {
		return nil, err
	}
	return &Data{s, cfg, l, gen}, nil
}
func Open(ctx context.Context, l paths.Layout, locale string) (*Library, error) {
	if err := recoverSwap(l.Root); err != nil {
		return nil, err
	}
	d, err := load(ctx, l, locale, 1)
	if err != nil {
		return nil, err
	}
	b := &Library{current: d, locale: locale}
	b.startBackfill()
	return b, nil
}

// 每一代拥有独立的取消句柄，换池前必须等旧任务退出。
func (b *Library) startBackfill() {
	if b.current == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	d := b.current
	go func() {
		defer close(done)
		n, err := d.Store.BackfillPinyin(ctx)
		if n > 0 {
			b.searchRevision.Add(1)
		}
		if err != nil && ctx.Err() == nil {
			slog.Error("history backfill", "generation", d.Generation, "error", err)
		}
	}()
	b.stopBackfill = func() { cancel(); <-done }
}

// With 中的库、资源路径与设置属于同一代，不可保留到回调外。
func (b *Library) With(fn func(*Data) error) error {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.withCurrent(fn)
}

// TryWith 供窗口线程发布已准备的数据。正在换库时返回 false，由消息循环稍后重试。
func (b *Library) TryWith(fn func(*Data) error) (bool, error) {
	if !b.mu.TryRLock() {
		return false, nil
	}
	defer b.mu.RUnlock()
	return true, b.withCurrent(fn)
}

func (b *Library) withCurrent(fn func(*Data) error) error {
	if b.current == nil {
		return errors.New("library closed")
	}
	return fn(b.current)
}
func (b *Library) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.current == nil {
		return nil
	}
	b.stopBackfill()
	err := b.current.Store.Close()
	b.current = nil
	return err
}
func (b *Library) Export(ctx context.Context, dest, password, version string) (string, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	d := b.current
	if d == nil {
		return "", errors.New("library closed")
	}
	return backup.Export(ctx, d.Layout, d.Store, d.Settings.JSON(), dest, password, version)
}
func clone(ctx context.Context, d *Data, target string, parts []string, merge bool) error {
	for _, p := range parts {
		dst := filepath.Join(target, p)
		if p == "db" {
			if err := os.MkdirAll(dst, 0700); err != nil {
				return err
			}
			if err := d.Store.SnapshotTo(ctx, filepath.Join(dst, "clipboard.db")); err != nil {
				return err
			}
		} else if err := copySelected(filepath.Join(d.Layout.Root, p), dst, copyOptions{link: merge && p == "resources"}); err != nil {
			return err
		}
	}
	return atomicfile.Write(filepath.Join(target, "config", "settings.json"), func(w io.Writer) error { _, err := w.Write(d.Settings.JSON()); return err })
}
func (b *Library) Import(ctx context.Context, file, password string, merge bool) (storage.MergeResult, error) {
	// 解密、解压和校验暂存库不需要独占当前历史库。
	var root string
	var generation uint64
	var revision [2]int64
	var config []byte
	if err := b.With(func(d *Data) error {
		root, generation = d.Layout.Root, d.Generation
		if !merge {
			config = d.Settings.JSON()
			var err error
			revision, err = d.Store.Revision(ctx)
			return err
		}
		return nil
	}); err != nil {
		return storage.MergeResult{}, err
	}
	incoming, err := backup.Extract(ctx, file, password, root)
	if err != nil {
		return storage.MergeResult{}, err
	}
	defer os.RemoveAll(incoming)
	b.mu.Lock()
	defer b.mu.Unlock()
	d := b.current
	if d == nil || d.Generation != generation {
		return storage.MergeResult{}, errors.New("数据目录已切换，请重新导入")
	}
	if !merge {
		latest, err := d.Store.Revision(ctx)
		if err != nil {
			return storage.MergeResult{}, err
		}
		if revision != latest || !bytes.Equal(config, d.Settings.JSON()) {
			return storage.MergeResult{}, errors.New("导入期间历史或设置已更新，已取消覆盖。请确认后重试，或选择合并")
		}
	}
	return b.installImport(ctx, d, incoming, merge, false)
}
func (b *Library) installImport(ctx context.Context, d *Data, incoming string, merge, legacy bool) (storage.MergeResult, error) {
	transfer.Report(ctx, transfer.Process)
	root := d.Layout.Root
	work, err := os.MkdirTemp(root, ".vitropaste-swap-*")
	if err != nil {
		return storage.MergeResult{}, err
	}
	defer discardStage(root, work)
	next := filepath.Join(work, "next")
	parts := dataParts[:3]
	var result storage.MergeResult
	if merge {
		if err = clone(ctx, d, next, parts, true); err != nil {
			return result, err
		}
		s, err := storage.Open(ctx, filepath.Join(next, "db", "clipboard.db"))
		if err != nil {
			return result, err
		}
		result, err = s.MergeStaged(ctx, filepath.Join(incoming, "db", "clipboard.db"))
		refs, refErr := s.ImageResources(ctx)
		closeErr := errors.Join(refErr, s.Close())
		if err != nil {
			return storage.MergeResult{}, err
		}
		if closeErr != nil {
			return storage.MergeResult{}, closeErr
		}
		if err = copySelected(filepath.Join(incoming, "resources"), filepath.Join(next, "resources"), copyOptions{merge: true, link: true, images: refs}); err != nil {
			return storage.MergeResult{}, err
		}
		if legacy {
			cfg, err := settings.Open(filepath.Join(next, "config", "settings.json"), b.locale)
			if err != nil {
				return storage.MergeResult{}, err
			}
			raw, err := os.ReadFile(filepath.Join(incoming, "config", "settings.json"))
			if err != nil {
				return storage.MergeResult{}, err
			}
			if err = cfg.Update(raw); err != nil {
				return storage.MergeResult{}, err
			}
		}
		if err = storage.PrepareStaged(ctx, filepath.Join(next, "db", "clipboard.db")); err != nil {
			return result, err
		}
	} else {
		// 覆盖包在 Extract 中已经完整校验，锁内只切换目录。
		if err = os.Rename(incoming, next); err != nil {
			return result, err
		}
	}
	transfer.Report(ctx, transfer.Commit)
	if err = b.swap(ctx, d.Layout, work, parts); err != nil {
		return storage.MergeResult{}, err
	}
	return result, nil
}
func discardStage(root, work string) {
	if _, err := os.Stat(filepath.Join(root, journalName)); errors.Is(err, os.ErrNotExist) {
		os.RemoveAll(work)
	}
}

// Move 将可持久化内容复制到选定目录，通过校验后再切换启动锚点。
func (b *Library) Move(ctx context.Context, target string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	d := b.current
	if d == nil {
		return errors.New("library closed")
	}
	old := d.Layout
	target = filepath.Clean(target)
	if target == old.Root {
		if old.OfflineRoot != "" && target == old.Anchor {
			l, err := old.Activate(target)
			if err == nil {
				d.Layout = l
			}
			return err
		}
		return nil
	}
	if !filepath.IsAbs(target) {
		return errors.New("storage target must be absolute")
	}
	if err := os.MkdirAll(target, 0700); err != nil {
		return err
	}
	src, err := filepath.EvalSymlinks(old.Root)
	if err != nil {
		return err
	}
	dst, err := filepath.EvalSymlinks(target)
	if err != nil {
		return err
	}
	for _, pair := range [][2]string{{src, dst}, {dst, src}} {
		rel, err := filepath.Rel(pair[0], pair[1])
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return errors.New("storage roots overlap")
		}
	}
	if err = old.PrepareTarget(target); err != nil {
		return err
	}
	if err = recoverSwap(target); err != nil {
		return err
	}
	// 环境标识只说明归属，不能授权以当前库覆盖已有数据库。
	for _, part := range dataParts {
		if _, err = os.Lstat(filepath.Join(target, part)); err == nil {
			return fmt.Errorf("目标已有历史库，已取消迁移。请先备份并合并，或重新连接原目录：%s", target)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	work, err := os.MkdirTemp(target, ".vitropaste-swap-*")
	if err != nil {
		return err
	}
	defer discardStage(target, work)
	transfer.Report(ctx, transfer.Process)
	if err = clone(ctx, d, filepath.Join(work, "next"), dataParts, false); err != nil {
		return err
	}
	if err := storage.PrepareStaged(ctx, filepath.Join(work, "next", "db", "clipboard.db")); err != nil {
		return err
	}
	l := old
	l.Root, l.OfflineRoot = target, ""
	transfer.Report(ctx, transfer.Commit)
	if err = b.swap(ctx, l, work, dataParts); err != nil {
		return err
	}
	for _, part := range dataParts {
		if e := os.RemoveAll(filepath.Join(old.Root, part)); e != nil {
			slog.Warn("old storage cleanup", "error", e)
		}
	}
	return nil
}
func (b *Library) swap(ctx context.Context, l paths.Layout, work string, parts []string) error {
	old := b.current
	moving := old.Layout.Root != l.Root
	b.stopBackfill()
	defer b.startBackfill()
	if err := old.Store.Checkpoint(ctx); err != nil {
		return err
	}
	j, err := prepareSwap(l.Root, work, parts)
	if err != nil {
		return err
	}
	var next *Data
	if !moving {
		err = old.Store.Close()
	}
	if err == nil {
		err = install(l.Root, j)
	}
	if err == nil {
		next, err = load(ctx, l, b.locale, old.Generation+1)
	}
	if err == nil {
		err = os.Remove(filepath.Join(l.Root, journalName))
	}
	if err == nil && moving {
		_, err = l.Activate(l.Root)
		if err != nil {
			// 目标已安装但启动锚点写入失败；重新登记回滚，保住目标先前的内容。
			if journalErr := atomicfile.Write(filepath.Join(l.Root, journalName), func(w io.Writer) error { return json.NewEncoder(w).Encode(j) }); journalErr != nil {
				next.Store.Close()
				return errors.Join(err, journalErr)
			}
		}
	}
	if err != nil {
		if next != nil {
			next.Store.Close()
		}
		recovery := recoverSwap(l.Root)
		if !moving {
			b.current = nil
			if recovery == nil {
				b.current, recovery = load(context.Background(), old.Layout, b.locale, old.Generation)
			}
		}
		return errors.Join(fmt.Errorf("install storage: %w", err), recovery)
	}
	b.current = next
	if moving {
		old.Store.Close()
	}
	return nil
}

func (b *Library) ImportLegacy(ctx context.Context, file, mode string) (storage.MergeResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	d := b.current
	if d == nil {
		return storage.MergeResult{}, errors.New("library closed")
	}
	live, err := os.Stat(d.Layout.Database())
	if err != nil {
		return storage.MergeResult{}, err
	}
	other, err := os.Stat(file)
	if err != nil {
		return storage.MergeResult{}, err
	}
	if os.SameFile(live, other) {
		return storage.MergeResult{}, errors.New("selected current database")
	}
	stage, err := os.MkdirTemp(d.Layout.Root, ".vitropaste-legacy-*")
	if err != nil {
		return storage.MergeResult{}, err
	}
	defer os.RemoveAll(stage)
	src, err := storage.StageLegacy(ctx, file, stage, mode, d.Settings.Snapshot())
	if err != nil {
		return storage.MergeResult{}, err
	}
	if src != "" {
		staged, err := storage.Open(ctx, filepath.Join(stage, "db", "clipboard.db"))
		if err != nil {
			return storage.MergeResult{}, err
		}
		refs, err := staged.ImageResources(ctx)
		if err = errors.Join(err, staged.Close()); err != nil {
			return storage.MergeResult{}, err
		}
		if err = refs.CheckOriginals(src); err != nil {
			return storage.MergeResult{}, err
		}
		if err = copySelected(src, filepath.Join(stage, "resources"), copyOptions{images: refs}); err != nil {
			return storage.MergeResult{}, err
		}
	}
	meta, _ := json.Marshal(map[string]any{"onboarding": map[string]any{"legacyImport": map[string]any{"checked": true, "imported": true, "importedAt": time.Now().UTC(), "importTypes": map[string][]string{"all": {"normal", "favorite"}, "favorite": {"favorite"}, "normal": {"normal"}}[mode]}}})
	if err = atomicfile.Write(filepath.Join(stage, "config", "settings.json"), func(w io.Writer) error { _, err := w.Write(meta); return err }); err != nil {
		return storage.MergeResult{}, err
	}
	return b.installImport(ctx, d, stage, true, true)
}

func (b *Library) SearchRevision() uint64 { return b.searchRevision.Load() }
