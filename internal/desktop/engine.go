// Package desktop connects native clipboard events and user actions to the local library.
package desktop

import (
	"context"
	"errors"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/settings"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/platform"
	"github.com/realli07kkk/vitropaste/internal/platform/sound"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/realli07kkk/vitropaste/internal/storage"
)

type Engine struct {
	Library         *library.Library
	mu              sync.Mutex
	guard           clipboard.WritebackGuard
	initialSequence *uint64
	playCopySound   func()
	pluginSequence  uint64
	pluginImage     string
	links           linkQueue
	vision          visionState
	paused          atomic.Bool
}

func (e *Engine) Paused() bool { return e.paused.Load() }
func (e *Engine) Pause(v bool) { e.paused.Store(v) }

// StartClipboard 保留启动时的剪贴板内容供首次采集，只有之后的复制才发声。
func (e *Engine) StartClipboard(b platform.Board) {
	e.mu.Lock()
	defer e.mu.Unlock()
	seq := b.Sequence()
	e.initialSequence = &seq
}

func (e *Engine) copyFeedback(feedback settings.Feedback) {
	if !feedback.CopySound {
		return
	}
	play := e.playCopySound
	if play == nil {
		play = sound.Play
	}
	play()
}

func (e *Engine) Settings() settings.Settings {
	var cfg settings.Settings
	e.Library.With(func(d *library.Data) error { cfg = d.Settings.Snapshot(); return nil })
	return cfg
}
func excludedSource(cfg settings.Settings, origin storage.Origin) bool {
	return origin.App != nil && slices.ContainsFunc(cfg.Clipboard.Filters.ExcludedAppIDs, func(id string) bool {
		if runtime.GOOS == "windows" {
			return strings.EqualFold(id, origin.App.ID)
		}
		return id == origin.App.ID
	})
}
func (e *Engine) Capture(ctx context.Context, b platform.Board) (result storage.RecordResult, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.Paused() {
		return result, nil
	}
	seq := b.Sequence()
	initial := e.initialSequence != nil && *e.initialSequence == seq
	e.initialSequence = nil
	ownImage := e.pluginImage
	if seq != e.pluginSequence {
		ownImage = ""
	}
	e.pluginImage = ""
	origin := b.Foreground()
	err = e.Library.With(func(d *library.Data) error {
		cfg := d.Settings.Snapshot()
		if excludedSource(cfg, origin) {
			return nil
		}
		var p platform.Payload
		for attempt := 0; ; attempt++ {
			if b.Sequence() != seq {
				return nil
			}
			var readErr error
			p, readErr = b.Read(cfg.Clipboard.Capture)
			if readErr == nil {
				break
			}
			delays := [...]time.Duration{15, 35, 75}
			if attempt == len(delays) {
				return readErr
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delays[attempt] * time.Millisecond):
			}
		}
		if b.Sequence() != seq {
			return nil
		}
		if p.Concealed && !cfg.Clipboard.Sensitive.CollectSecrets {
			return nil
		}
		var entry clipboard.Entry
		var ok bool
		switch p.Kind {
		case clipboard.Text:
			entry, ok = clipboard.PrepareText(p.Text, cfg.TextPolicy())
		case clipboard.Files:
			entry, ok = clipboard.PrepareFiles(p.Files)
		case clipboard.Image:
			if ownImage != "" && ownImage == clipboard.PNGName(p.PNG) {
				return nil
			}
			if max := uint64(cfg.Clipboard.Capture.MaxImageMB) << 20; max > 0 && uint64(len(p.PNG)) > max {
				return nil
			}
			entry, err = clipboard.StorePNG(d.Layout.Resources(), p.PNG)
			if err != nil {
				return err
			}
			ok = true
		}
		if !ok || e.guard.ConsumeWrite(seq, entry.Kind, entry.Content) {
			return nil
		}
		entry.Sensitive = entry.Sensitive || p.Concealed
		cacheIcons(ctx, d, b, p, origin)
		result, err = d.Store.Record(ctx, entry, origin)
		if err == nil && result.ID != "" && !entry.Sensitive {
			e.prepareImages(d.Generation, result.ID, entry)
		}
		if err == nil && result.ID != "" && !initial {
			e.copyFeedback(cfg.Clipboard.Feedback)
		}
		if err == nil && cfg.Clipboard.Content.FetchLinkMetadata && !entry.Sensitive && entry.Kind == clipboard.Text && entry.SearchText != nil && len(*entry.SearchText) <= 8192 && clipboard.SemanticKind(entry.SubKind, *entry.SearchText) == "url" {
			e.QueueLink(d.Generation, result.ID)
		}
		return err
	})
	return result, err
}
func (e *Engine) Write(ctx context.Context, b platform.Board, id string, plain bool) error {
	_, err := e.WriteAction(ctx, b, shell.Message{ID: id, Action: "copy", Plain: plain})
	return err
}

func (e *Engine) WriteAction(ctx context.Context, b platform.Board, m shell.Message) (*Caption, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var next *Caption
	id := m.ID
	err := e.Library.With(func(d *library.Data) error {
		item, err := d.Store.Item(ctx, id)
		if err != nil {
			return err
		}
		p, err := payloadFor(d, item, m.Plain)
		if err != nil {
			return err
		}
		if !item.Sensitive && (item.Kind == clipboard.Image || item.Kind == clipboard.Files) {
			next, err = e.decoratePaste(ctx, d, item, m, &p)
			if err != nil {
				return err
			}
		}
		// 原生通知和入库经同一把锁串行；只在写成功后登记，写失败不会误吞用户的复制。
		if err = b.Write(p); err != nil {
			return err
		}
		seq := b.Sequence()
		if next != nil {
			next.seq = seq
		}
		if p.Text.Plain != "" {
			e.guard.SuppressWrite(seq, clipboard.Text, p.Text.Plain, p.Text.HTML, p.Text.RTF)
		}
		if p.Kind != clipboard.Text {
			e.guard.SuppressWrite(seq, item.Kind, item.Content)
		}
		prefs := d.Settings.Snapshot().Clipboard
		e.copyFeedback(prefs.Feedback)
		c := prefs.Content
		if c.AutoFavorite {
			if err = d.Store.SetFavorite(ctx, id, true); err != nil {
				return err
			}
		}
		if c.UpdateOnReuse {
			return d.Store.MarkUsed(ctx, id)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return next, nil
}

func (e *Engine) Cleanup(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.Library.With(func(d *library.Data) error {
		h := d.Settings.Snapshot().Clipboard.History
		var cutoff time.Time
		if v := int(h.Retention.Value); v > 0 {
			now := time.Now()
			switch h.Retention.Unit {
			case "hours":
				cutoff = now.AddDate(0, 0, -v/24).Add(-time.Duration(v%24) * time.Hour)
			case "days":
				cutoff = now.AddDate(0, 0, -v)
			case "weeks":
				cutoff = now.AddDate(0, 0, -7*v)
			case "months":
				cutoff = now.AddDate(0, -v, 0)
			}
		}
		r, err := d.Store.Cleanup(ctx, cutoff, h.MaxCount)
		if err != nil {
			return err
		}
		return errors.Join(removeImages(d, r), e.cleanLinkFiles(ctx, d), e.cleanVision(ctx, d))
	})
}

// DragPayload 为外部拖放生成一份独立数据。图片以可供目标程序读取的本地文件参与拖放。
func (e *Engine) DragPayload(ctx context.Context, id string) (p platform.Payload, err error) {
	err = e.Library.With(func(d *library.Data) error {
		item, err := d.Store.Item(ctx, id)
		if err != nil {
			return err
		}
		if item.Kind == clipboard.Image {
			path, err := clipboard.ImagePath(d.Layout.Resources(), item.Content, false)
			if err != nil {
				return err
			}
			p = platform.Payload{Kind: clipboard.Files, Files: []clipboard.File{{Path: path}}}
			return nil
		}
		p, err = payloadFor(d, item, false)
		return err
	})
	return p, err
}
func payloadFor(d *library.Data, item storage.Item, plain bool) (platform.Payload, error) {
	p := platform.Payload{Kind: item.Kind}
	switch item.Kind {
	case clipboard.Text:
		p.Text.Plain = item.Content
		if item.SearchText != nil {
			p.Text.Plain = *item.SearchText
		}
		if !plain {
			switch item.SubKind {
			case "html":
				p.Text.HTML = item.Content
			case "rtf":
				p.Text.RTF = item.Content
			}
		}
	case clipboard.Files:
		if plain {
			p.Kind = clipboard.Text
			p.Text.Plain = item.Content
		} else {
			for _, path := range strings.Split(item.Content, "\n") {
				if path != "" {
					p.Files = append(p.Files, clipboard.File{Path: path})
				}
			}
		}
	case clipboard.Image:
		file, err := clipboard.ImagePath(d.Layout.Resources(), item.Content, false)
		if err != nil {
			return platform.Payload{}, err
		}
		p.PNG, err = os.ReadFile(file)
		if err != nil {
			return platform.Payload{}, err
		}
	default:
		return platform.Payload{}, errors.New("unknown history format")
	}
	return p, nil
}

func (e *Engine) IsFile(ctx context.Context, id string) bool {
	var files bool
	e.Library.With(func(d *library.Data) error {
		item, err := d.Store.Item(ctx, id)
		files = item.Kind == clipboard.Files
		return err
	})
	return files
}
