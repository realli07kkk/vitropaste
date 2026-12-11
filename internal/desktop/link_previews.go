package desktop

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/realli07kkk/vitropaste/internal/atomicfile"
	"github.com/realli07kkk/vitropaste/internal/core/linkpreview"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/storage"
)

type linkJob struct {
	generation uint64
	id         string
}
type linkQueue struct {
	mu      sync.Mutex
	pending []linkJob
	active  linkJob
	cancel  context.CancelFunc
	changed atomic.Bool
	files   sync.Mutex
}

// QueueLink 将当前代的记录交给单个后台 worker。重复刷新不会重复排队。
func (e *Engine) QueueLink(generation uint64, id string) {
	q := &e.links
	job := linkJob{generation, id}
	q.mu.Lock()
	defer q.mu.Unlock()
	if job == q.active || len(q.pending) >= 64 || slices.Contains(q.pending, job) {
		return
	}
	q.pending = append(q.pending, job)
	if q.active.id == "" {
		q.startNext(e)
	}
}

// 调用方持有 mu。只在队列非空时运行。
func (q *linkQueue) startNext(e *Engine) {
	if len(q.pending) == 0 {
		q.active = linkJob{}
		q.cancel = nil
		return
	}
	job := q.pending[0]
	q.pending = q.pending[1:]
	ctx, cancel := context.WithCancel(context.Background())
	q.active, q.cancel = job, cancel
	go func() {
		err := e.fetchLink(ctx, job, linkpreview.Fetch)
		if err != nil && ctx.Err() == nil && !errors.Is(err, sql.ErrNoRows) {
			slog.Warn("link preview cache update failed", "error", err)
		}
		cancel()
		q.mu.Lock()
		defer q.mu.Unlock()
		q.startNext(e)
	}()
}

func (e *Engine) CancelLinkPreviews() {
	q := &e.links
	q.mu.Lock()
	defer q.mu.Unlock()
	q.pending = nil
	if q.cancel != nil {
		q.cancel()
	}
}

func (e *Engine) fetchLink(ctx context.Context, job linkJob, fetch func(context.Context, string) (linkpreview.Result, error)) error {
	var address string
	var cached bool
	enabled := func(d *library.Data) bool {
		return ctx.Err() == nil && job.generation == d.Generation && d.Settings.Snapshot().Clipboard.Content.FetchLinkMetadata
	}
	err := e.Library.With(func(d *library.Data) error {
		if !enabled(d) {
			return nil
		}
		raw, err := d.Store.LinkSource(ctx, job.id)
		if err != nil || raw == "" {
			return err
		}
		address, err = linkpreview.Normalize(raw)
		if err != nil {
			address = ""
			return nil
		}
		cached, err = d.Store.UseCachedLink(ctx, job.id, address, time.Now())
		return err
	})
	if err != nil || address == "" || ctx.Err() != nil {
		return err
	}
	if cached {
		e.links.changed.Store(true)
		return nil
	}

	// 网络等待期间不持有历史库或剪贴板采集锁。
	meta, fetchErr := fetch(ctx, address)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return e.Library.With(func(d *library.Data) error {
		if !enabled(d) {
			return nil
		}
		now := time.Now()
		p := storage.LinkPreview{ExpiresAt: now.Add(6 * time.Hour).Unix()}
		e.links.files.Lock()
		defer e.links.files.Unlock()
		if fetchErr == nil {
			p.ExpiresAt = now.Add(7 * 24 * time.Hour).Unix()
			p.Title, p.SiteName, p.Description = meta.Title, meta.SiteName, meta.Description
			var err error
			p.IconFile, err = writeLinkPNG(d.Layout.Resources(), "link-icons", meta.Icon)
			if err != nil {
				return err
			}
			p.ImageFile, err = writeLinkPNG(d.Layout.Resources(), "link-thumbs", meta.Image)
			if err != nil {
				return err
			}
		}
		if err := d.Store.SaveLinkPreview(ctx, job.id, address, p, fetchErr != nil, now); err != nil {
			return err
		}
		e.links.changed.Store(true)
		return nil
	})
}

func writeLinkPNG(root, dir string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", nil
	}
	hash := sha256.Sum256(data)
	name := hex.EncodeToString(hash[:]) + ".png"
	path := filepath.Join(root, dir, name)
	if _, err := os.Stat(path); err == nil {
		return name, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	err := atomicfile.Write(path, func(w io.Writer) error { _, err := w.Write(data); return err })
	return name, err
}

// 与文件发布互斥，回收最后一条记录已删除、刷新后被替换或异常退出遗留的预览资源。
func (e *Engine) cleanLinkFiles(ctx context.Context, d *library.Data) error {
	e.links.files.Lock()
	defer e.links.files.Unlock()
	icons, imgs, err := d.Store.ReferencedLinkFiles(ctx)
	if err != nil {
		return err
	}
	for dir, keep := range map[string]map[string]bool{"link-icons": icons, "link-thumbs": imgs} {
		path := filepath.Join(d.Layout.Resources(), dir)
		entries, err := os.ReadDir(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.Type().IsRegular() && !keep[entry.Name()] {
				if err := os.Remove(filepath.Join(path, entry.Name())); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
