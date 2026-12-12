package desktop

import (
	"context"
	"errors"
	"fmt"
	"runtime"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/i18n"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/platform"
	"github.com/realli07kkk/vitropaste/internal/plugins"
	"github.com/realli07kkk/vitropaste/internal/storage"
)

// PollPlugin 从桌面消息循环调用，原生剪贴板操作始终在所属线程执行。
func (s *Session) PollPlugin(board platform.Board) (notice string, changed bool) {
	r := s.Plugins.Poll()
	if r == nil {
		return "", false
	}
	if r.Err != nil {
		return r.Err.Error(), false
	}
	lang := i18n.Language(s.Settings().Appearance.Language)
	saved, copied, err := s.publishPluginImage(board, *r)
	if err != nil {
		if copied {
			return lang.Text("已复制，历史保存失败", "Copied, saving history failed") + " · " + err.Error(), false
		}
		return err.Error(), false
	}
	if saved {
		return lang.Text("图片已复制并保存到历史", "Image copied and saved to history"), true
	}
	return lang.Text("图片已复制", "Image copied"), false
}
func (e *Engine) publishPluginImage(board platform.Board, r plugins.Result) (saved, copied bool, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	origin := storage.Origin{Platform: "windows", App: &storage.SourceApp{ID: r.SourceID, Name: r.SourceName}}
	if runtime.GOOS == "darwin" {
		origin.Platform = "macos"
	}
	err = e.Library.With(func(d *library.Data) error {
		cfg := d.Settings.Snapshot()
		if err := board.Write(platform.Payload{Kind: clipboard.Image, PNG: r.PNG}); err != nil {
			return err
		}
		copied = true
		e.copyFeedback(cfg.Clipboard.Feedback)
		e.pluginSequence = board.Sequence()
		e.pluginImage = clipboard.PNGName(r.PNG)
		c := cfg.Clipboard.Capture
		if e.Paused() || !c.Image || excludedSource(cfg, origin) || c.MaxImageMB > 0 && uint64(len(r.PNG)) > uint64(c.MaxImageMB)<<20 {
			return nil
		}
		entry, err := clipboard.StorePNG(d.Layout.Resources(), r.PNG)
		if err != nil {
			return err
		}
		rec, err := d.Store.Record(context.Background(), entry, origin)
		if err != nil {
			return errors.Join(err, discardUnreferenced(d, entry.Content))
		}
		saved = true
		if cfg.Clipboard.History.MaxCount > 0 {
			e.cleanupNeeded.Store(true)
		}
		e.prepareImages(d, rec.ID, entry)
		return err
	})
	return
}
func (s *Session) setPluginShortcut(key, value string) error {
	k, err := platform.ParseShortcut(value)
	if err != nil {
		return err
	}
	if k.Key != "" {
		cfg := s.Settings().Shortcuts
		values := []string{cfg.OpenClipboard, cfg.OpenPreference}
		if cfg.WinV && runtime.GOOS == "windows" {
			values = append(values, "Win+V")
		}
		for _, a := range s.Plugins.Snapshot().Actions() {
			if a.Key != key {
				values = append(values, a.Shortcut)
			}
		}
		for _, v := range values {
			other, _ := platform.ParseShortcut(v)
			if k == other {
				return fmt.Errorf("shortcut already in use: %s", value)
			}
		}
	}
	return s.Plugins.Shortcut(key, value)
}
