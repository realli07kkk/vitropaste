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
	Library                            *library.Library
	mu                                 sync.Mutex
	guard                              clipboard.WritebackGuard
	initialSequence                    *uint64
	playCopySound                      func()
	pluginSequence                     uint64
	pluginImage                        string
	links                              linkQueue
	vision                             visionState
	paused                             atomic.Bool
	cleanupNeeded, removed, cacheDirty atomic.Bool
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

type readFailure struct{ error }

// 非窗口调用保留同步重试。原生窗口每次只读一次，重试交给消息循环。
func (e *Engine) Capture(ctx context.Context, b platform.Board) (storage.RecordResult, error) {
	seq := b.Sequence()
	if e.Paused() {
		return storage.RecordResult{}, nil
	}
	origin := b.Foreground()
	for attempt := 0; ; attempt++ {
		r, err := e.captureOnce(ctx, b, seq, origin)
		if _, busy := err.(readFailure); !busy || attempt == len(readDelays) {
			return r, err
		}
		select {
		case <-ctx.Done():
			return storage.RecordResult{}, ctx.Err()
		case <-time.After(readDelays[attempt]):
		}
	}
}

func (e *Engine) captureOnce(ctx context.Context, b platform.Board, seq uint64, origin storage.Origin) (result storage.RecordResult, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.Paused() {
		return result, nil
	}
	initial := e.initialSequence != nil && *e.initialSequence == seq
	ownImage := e.pluginImage
	if seq != e.pluginSequence {
		ownImage = ""
	}
	err = e.Library.With(func(d *library.Data) error {
		cfg := d.Settings.Snapshot()
		if excludedSource(cfg, origin) {
			return nil
		}
		if b.Sequence() != seq {
			return nil
		}
		p, readErr := b.Read(cfg.Clipboard.Capture)
		if readErr != nil {
			return readFailure{readErr}
		}
		if b.Sequence() != seq {
			return nil
		}
		e.initialSequence = nil
		e.pluginImage = ""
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
			if max := uint64(cfg.Clipboard.Capture.MaxImageMB) << 20; max > 0 && uint64(len(p.PNG)) > max {
				return nil
			}
			name := clipboard.PNGName(p.PNG)
			if ownImage == name || e.guard.ConsumeWrite(seq, clipboard.Image, name) {
				return nil
			}
			entry, err = clipboard.StorePNG(d.Layout.Resources(), p.PNG)
			if err != nil {
				return err
			}
			ok = true
		}
		if !ok || entry.Kind != clipboard.Image && e.guard.ConsumeWrite(seq, entry.Kind, entry.Content) {
			return nil
		}
		entry.Sensitive = entry.Sensitive || p.Concealed
		cacheIcons(ctx, d, b, p, origin)
		result, err = d.Store.Record(ctx, entry, origin)
		if err != nil && entry.Kind == clipboard.Image {
			err = errors.Join(err, discardUnreferenced(d, entry.Content))
		}
		if err == nil && result.ID != "" && cfg.Clipboard.History.MaxCount > 0 {
			e.cleanupNeeded.Store(true)
		}
		if err == nil && result.ID != "" && !entry.Sensitive {
			e.prepareImages(d, result.ID, entry)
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

// PreparedWrite 只包含当前记录的快照。文件读取、图文组装和平台编码均可在发布前完成。
type PreparedWrite struct {
	Payload        platform.Payload
	item           storage.Item
	generation     uint64
	next           *Caption
	text, original clipboard.Writeback
}

func (e *Engine) PrepareWrite(ctx context.Context, m shell.Message) (*PreparedWrite, error) {
	var w PreparedWrite
	err := e.Library.With(func(d *library.Data) error {
		return e.prepareWrite(ctx, d, m, &w)
	})
	if err != nil {
		return nil, err
	}
	return &w, nil
}

func (e *Engine) prepareWrite(ctx context.Context, d *library.Data, m shell.Message, w *PreparedWrite) error {
	item, err := d.Store.Item(ctx, m.ID)
	if err != nil {
		return err
	}
	w.item, w.generation = item, d.Generation
	if m.IsMarkup() {
		return prepareMarkup(ctx, d, item, m, w)
	}
	if m.Action == "copy" && m.Mode == "description" {
		if item.Sensitive || (item.Kind != clipboard.Files && item.Kind != clipboard.Image) {
			return errSource
		}
	} else {
		w.Payload, err = payloadFor(d, item, m.Plain)
		if err != nil {
			return err
		}
	}
	if !item.Sensitive && (item.Kind == clipboard.Image || item.Kind == clipboard.Files) {
		w.next, err = e.decoratePaste(ctx, d, item, m, &w.Payload)
		if err != nil {
			return err
		}
	}
	p := w.Payload
	if p.Text.Plain != "" {
		w.text = clipboard.PrepareWriteback(clipboard.Text, p.Text.Plain, p.Text.HTML, p.Text.RTF)
	}
	if p.Kind != clipboard.Text {
		w.original = clipboard.PrepareWriteback(item.Kind, item.Content)
	}
	return nil
}

// ErrWriteBusy 允许原生消息循环稍后重试，无需等后台采集、清理或缩略图发布完成。
var ErrWriteBusy = errors.New("剪贴板正在处理其他操作")

func (e *Engine) TryPublish(ctx context.Context, w *PreparedWrite, write func() (uint64, error)) (uint64, *Caption, error) {
	if !e.mu.TryLock() {
		return 0, nil, ErrWriteBusy
	}
	defer e.mu.Unlock()
	var seq uint64
	acquired, err := e.Library.TryWith(func(d *library.Data) error {
		if d.Generation != w.generation {
			return errSource
		}
		// 单连接可能被后台查询占用。只限制复核等待，不能在已执行系统写回后重试。
		probe, cancel := context.WithTimeout(ctx, 5*time.Millisecond)
		defer cancel()
		valid, err := d.Store.MatchesWrite(probe, w.item)
		if err != nil {
			if probe.Err() == context.DeadlineExceeded && ctx.Err() == nil {
				return ErrWriteBusy
			}
			return err
		}
		if !valid {
			return errSource
		}
		seq, err = e.publish(ctx, d, w, write)
		return err
	})
	if !acquired {
		return 0, nil, ErrWriteBusy
	}
	if err != nil {
		return 0, nil, err
	}
	return seq, w.next, nil
}

func (e *Engine) publish(ctx context.Context, d *library.Data, w *PreparedWrite, write func() (uint64, error)) (uint64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	seq, err := write()
	if err != nil {
		return 0, err
	}
	if w.next != nil {
		w.next.seq = seq
	}
	e.guard.SuppressPrepared(seq, w.text)
	e.guard.SuppressPrepared(seq, w.original)
	e.copyFeedback(d.Settings.Snapshot().Clipboard.Feedback)
	return seq, nil
}

// RecordReuse 在成功写回后执行，即使窗口已经收起也要记录本次复用。
func (e *Engine) RecordReuse(ctx context.Context, w *PreparedWrite) error {
	return e.Library.With(func(d *library.Data) error {
		if d.Generation != w.generation {
			return nil
		}
		return w.recordReuse(ctx, d)
	})
}

func (w *PreparedWrite) recordReuse(ctx context.Context, d *library.Data) error {
	c := d.Settings.Snapshot().Clipboard.Content
	id := w.item.ID
	if c.AutoFavorite {
		if err := d.Store.SetFavorite(ctx, id, true); err != nil {
			return err
		}
	}
	if c.UpdateOnReuse {
		return d.Store.MarkUsed(ctx, id)
	}
	return d.Store.CountUse(ctx, id)
}

func (e *Engine) WriteAction(ctx context.Context, b platform.Board, m shell.Message) (*Caption, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var w PreparedWrite
	err := e.Library.With(func(d *library.Data) error {
		if err := e.prepareWrite(ctx, d, m, &w); err != nil {
			return err
		}
		if _, err := e.publish(ctx, d, &w, func() (uint64, error) {
			if err := b.Write(w.Payload); err != nil {
				return 0, err
			}
			return b.Sequence(), nil
		}); err != nil {
			return err
		}
		return w.recordReuse(ctx, d)
	})
	if err != nil {
		return nil, err
	}
	return w.next, nil
}

func (e *Engine) Cleanup(ctx context.Context) error {
	return e.maintain(ctx, true, true)
}

func (e *Engine) maintain(ctx context.Context, history, caches bool) error {
	var err error
	if history {
		err = e.trimHistory(ctx)
	}
	if caches {
		e.cacheDirty.Store(false)
		err = errors.Join(err, e.Library.With(func(d *library.Data) error {
			return errors.Join(e.cleanLinkFiles(ctx, d), e.cleanVision(ctx, d))
		}))
	}
	return err
}

func (e *Engine) trimHistory(ctx context.Context) error {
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
		if r.Removed > 0 {
			e.removed.Store(true)
			e.cacheDirty.Store(true)
		}
		return removeImages(d, r)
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
	p := platform.Payload{Kind: item.Kind, Concealed: item.Sensitive}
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
			p.Text.Plain = strings.Join(clipboard.FilePaths(item.Content), "\n")
		} else {
			for _, path := range clipboard.FilePaths(item.Content) {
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
