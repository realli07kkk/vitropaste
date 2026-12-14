//go:build !cgo

package darwin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/go-macos/objc"
	"github.com/realli07kkk/vitropaste/internal/desktop"
	"github.com/realli07kkk/vitropaste/internal/shell"
)

// 耗时的 PNG 解码、标注合成和编码放在后台，写回前在窗口线程再次确认目标。
func (a *app) startMarkup(w *window, m shell.Message) {
	fail := func(err error) {
		m.MarkupResult(w, false)
		a.report(w, err)
	}
	if w.label != shell.Clipboard || m.OpenID != w.opening.OpenID || m.ID != a.session.Selected() || m.RequestID == "" {
		fail(errors.New("图片预览已失效，请重新打开"))
		return
	}
	if a.preparingMarkup {
		fail(desktop.ErrWriteBusy)
		return
	}
	target := a.target
	if m.Action == "paste" {
		if err := a.input.CheckPaste(target); err != nil {
			fail(err)
			return
		}
	}
	a.session.CancelCaption()
	a.preparingMarkup = true
	before := a.board.Sequence()
	ctx := context.Background()
	go func() {
		prepared, err := a.session.PrepareWrite(ctx, m)
		deadline := time.Now().Add(time.Second)
		var commit func()
		commit = func() {
			a.preparingMarkup = false
			if m.OpenID != w.opening.OpenID || !objc.Send[bool](w.panel, sel("isVisible")) {
				return
			}
			if err != nil {
				fail(err)
				return
			}
			if m.ID != a.session.Selected() || a.board.Sequence() != before {
				fail(errors.New("图片或剪贴板内容已变化，已取消写回"))
				return
			}
			if m.Action == "paste" {
				if target != a.target {
					fail(errors.New("粘贴目标已改变"))
					return
				}
				if err := a.input.CheckPaste(target); err != nil {
					fail(err)
					return
				}
			}
			_, _, publishErr := a.session.TryPublish(ctx, prepared, func() (uint64, error) {
				if err := a.board.Write(prepared.Payload); err != nil {
					return 0, err
				}
				return a.board.Sequence(), nil
			})
			if errors.Is(publishErr, desktop.ErrWriteBusy) && time.Now().Before(deadline) {
				a.preparingMarkup = true
				time.AfterFunc(8*time.Millisecond, func() { objc.DispatchMain(commit) })
				return
			}
			if publishErr != nil {
				fail(publishErr)
				return
			}
			m.MarkupResult(w, true)
			a.finishWrite(m.Action, target, nil, a.session.Settings().Clipboard.Content.CopyThenHideWindow)
			go func() {
				if err := a.session.RecordReuse(ctx, prepared); err != nil {
					slog.Warn("record clipboard reuse", "error", err)
				}
				objc.DispatchMain(a.changed)
			}()
		}
		objc.DispatchMain(commit)
	}()
}

func (a *app) finishWrite(action string, target int32, next *desktop.Caption, hideCopy bool) {
	panel := a.windows[shell.Clipboard]
	if action == "copy" {
		if hideCopy {
			a.hide(panel)
		}
		return
	}
	err := a.input.Paste(target, panel.panel)
	if err == nil && next != nil {
		win := a.input.FrontWindow(target)
		a.session.ScheduleCaption(next, a.board, func() bool { return win != 0 && a.input.FrontWindow(target) == win }, func() error { return a.input.PasteFocused(target) })
		time.AfterFunc(desktop.CaptionDelay, func() { objc.DispatchMain(a.session.FinishCaption) })
	}
	if !objc.Send[bool](panel.panel, sel("isVisible")) {
		a.hide(panel)
	}
	if err != nil {
		a.show(shell.Clipboard)
		a.report(panel, fmt.Errorf("已复制，未能粘贴到目标应用 · %w", err))
	}
}
