package desktop

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"os"

	"github.com/realli07kkk/vitropaste/internal/atomicfile"
	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/library"
)

var screenshotDecoders = make(chan struct{}, 2)

// EnsureThumbnail 在原生后台资源处理器运行。相同原图共享生成任务，
// 等待者可以独立取消；生成者被取消时仍在等待的请求可接手。
func (s *Session) EnsureThumbnail(ctx context.Context, id string) (uint64, error) {
	var root, name, dest string
	var generation uint64
	lookup := func(d *library.Data) error {
		item, err := d.Store.Item(ctx, id)
		if err != nil {
			return err
		}
		if item.Kind != clipboard.Image || item.Sensitive && d.Settings.Snapshot().Clipboard.Sensitive.RedactSecrets {
			return sql.ErrNoRows
		}
		if name != "" && (item.Content != name || d.Generation != generation) {
			return sql.ErrNoRows
		}
		generation, root, name = d.Generation, d.Layout.Resources(), item.Content
		dest, err = clipboard.ImagePath(root, name, true)
		return err
	}
	if err := s.Library.With(lookup); err != nil {
		return 0, err
	}
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if _, err := os.Stat(dest); err == nil {
			return generation, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return 0, err
		}
		done := make(chan struct{})
		if active, loaded := s.thumbnails.LoadOrStore(dest, done); loaded {
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case <-active.(chan struct{}):
				continue
			}
		}
		defer close(done)
		defer s.thumbnails.Delete(dest)
		break
	}
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	case screenshotDecoders <- struct{}{}:
		defer func() { <-screenshotDecoders }()
	}
	data, err := clipboard.RenderThumbnail(root, name)
	if err != nil {
		return 0, err
	}
	if err = ctx.Err(); err != nil {
		return 0, err
	}
	// 与删除和清理互斥，只在发布阶段短暂占锁。
	s.mu.Lock()
	defer s.mu.Unlock()
	err = s.Library.With(func(d *library.Data) error {
		if err := lookup(d); err != nil {
			return err
		}
		return atomicfile.Write(dest, func(w io.Writer) error { _, err := w.Write(data); return err })
	})
	return generation, err
}
