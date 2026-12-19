//go:build !cgo

package windows

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/realli07kkk/vitropaste/internal/desktop"
	native "github.com/realli07kkk/vitropaste/internal/platform/windows"
	"github.com/realli07kkk/vitropaste/internal/shell"
)

func (a *app) stopWrite() {
	if a.cancelWrite != nil {
		a.cancelWrite()
		a.cancelWrite = nil
	}
}

// 耗时准备串行执行，取消旧任务后不会同时解码多张原图。仅 UI 线程操作窗口和系统剪贴板。
func (a *app) startWrite(w *window, m shell.Message) {
	if m.IsMarkup() && (w != a.clipboard || m.OpenID != w.opening.OpenID || m.ID != a.session.Selected() || m.RequestID == "") {
		m.MarkupResult(w, false)
		a.report(w, errors.New("图片预览已失效，请重新打开"))
		return
	}
	a.stopWrite()
	a.cancelPaste()
	a.session.CancelCaption()
	a.clipboard.trace("write_requested")
	target := a.target
	if m.Action == "paste" && !native.ValidTarget(target) {
		m.MarkupResult(w, false)
		a.report(w, errors.New("没有可粘贴的外部窗口"))
		return
	}
	before := a.board.Sequence()
	ctx, cancel := context.WithCancel(context.Background())
	a.cancelWrite = cancel
	a.writeWG.Go(func() {
		select {
		case <-ctx.Done():
			return
		case a.writeGate <- struct{}{}:
		}
		defer func() { <-a.writeGate }()
		if ctx.Err() != nil {
			return
		}
		fail := func(err error) {
			a.postUI(func() {
				if ctx.Err() == nil {
					a.stopWrite()
					m.MarkupResult(w, false)
					a.report(w, err)
				}
			})
		}
		cfg := a.session.Settings().Clipboard.Content
		if m.Action == "paste" {
			m.Plain = m.Plain || cfg.PastePlain || (cfg.PasteFilesAsPath && a.session.IsFile(ctx, m.ID))
		} else {
			m.Plain = m.Plain || cfg.CopyPlain
		}
		prepared, err := a.session.PrepareWrite(ctx, m)
		if err != nil {
			fail(err)
			return
		}
		if ctx.Err() != nil {
			return
		}
		wire, err := a.board.Prepare(prepared.Payload)
		if err != nil {
			fail(err)
			return
		}
		defer wire.Close()
		// UI 在确认发布或取消后交回句柄所有权。取消和提交在同一消息线程串行发生。
		published := make(chan bool, 1)
		deadline := time.Now().Add(time.Second)
		var commit func()
		commit = func() {
			if ctx.Err() != nil {
				return
			}
			if !w.requested || m.OpenID != w.opening.OpenID || (w.label.IsMenu() && !w.opening.AcceptMenu(m, a.session.Selected())) {
				a.stopWrite()
				return
			}
			if m.IsMarkup() && m.ID != a.session.Selected() {
				a.stopWrite()
				m.MarkupResult(w, false)
				a.report(w, errors.New("图片预览已失效，请重新打开"))
				return
			}
			if a.board.Sequence() != before {
				a.stopWrite()
				m.MarkupResult(w, false)
				a.report(w, errors.New("剪贴板内容已变化，已取消写回"))
				return
			}
			if m.Action == "paste" && (a.target != target || !native.ValidTarget(target)) {
				a.stopWrite()
				m.MarkupResult(w, false)
				a.report(w, errors.New("粘贴目标已改变"))
				return
			}
			seq, next, err := a.session.TryPublish(ctx, prepared, func() (uint64, error) { return wire.Publish(before) })
			if ctx.Err() != nil {
				return
			}
			if errors.Is(err, desktop.ErrWriteBusy) && time.Now().Before(deadline) {
				time.AfterFunc(8*time.Millisecond, func() {
					if ctx.Err() == nil {
						a.postUI(commit)
					}
				})
				return
			}
			a.cancelWrite = nil
			published <- err == nil
			m.MarkupResult(w, err == nil)
			if err != nil {
				a.report(w, err)
				return
			}
			a.clipboard.trace("published")
			if m.Action == "paste" {
				a.hideClipboard(true)
				a.beginPaste(target, next, seq)
			} else if cfg.CopyThenHideWindow {
				a.hideClipboard(false)
			}
		}
		a.postUI(commit)
		select {
		case <-ctx.Done():
			return
		case ok := <-published:
			cancel()
			if !ok {
				return
			}
		}
		if err := a.session.RecordReuse(context.Background(), prepared); err != nil {
			slog.Warn("record clipboard reuse", "error", err)
		}
		a.postUI(func() { m.NotifyReuse(a.clipboard, cfg.CopyThenHideWindow) })
	})
}
