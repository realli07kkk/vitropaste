package desktop

import (
	"context"
	"time"

	"github.com/realli07kkk/vitropaste/internal/platform"
	"github.com/realli07kkk/vitropaste/internal/storage"
)

var readDelays = [...]time.Duration{
	15 * time.Millisecond, 35 * time.Millisecond, 75 * time.Millisecond,
	150 * time.Millisecond, 300 * time.Millisecond, 600 * time.Millisecond,
}

// 只在原生线程调用。保留第一次通知的来源，防止切换应用后错误归属或绕过排除规则。
type clipboardMonitor struct {
	seen, done bool
	seq        uint64
	origin     storage.Origin
	retries    int
	next       time.Time
}

func (s *Session) PollClipboard(b platform.Board, now time.Time) (changed bool, retry time.Duration, err error) {
	return s.pollClipboard(b, b.Sequence(), nil, now)
}

// PollClipboardOrigin 允许调用方在收到系统剪贴板事件瞬间捕获来源应用，再在后台串行读取。
func (s *Session) PollClipboardOrigin(b platform.Board, seq uint64, origin storage.Origin, now time.Time) (changed bool, retry time.Duration, err error) {
	return s.pollClipboard(b, seq, &origin, now)
}

func (s *Session) pollClipboard(b platform.Board, seq uint64, preset *storage.Origin, now time.Time) (changed bool, retry time.Duration, err error) {
	m := &s.monitor
	cur := b.Sequence()
	if cur != seq {
		seq = cur
		preset = nil
	}
	if !m.seen || m.seq != seq {
		*m = clipboardMonitor{seen: true, seq: seq}
		if !s.Paused() {
			if preset != nil {
				m.origin = *preset
			} else {
				m.origin = b.Foreground()
			}
		}
	}
	if m.done || s.Paused() {
		m.done = true
		return false, 0, nil
	}
	if now.Before(m.next) {
		return false, m.next.Sub(now), nil
	}
	r, err := s.captureOnce(context.Background(), b, seq, m.origin)
	if _, busy := err.(readFailure); busy && m.retries < len(readDelays) {
		delay := readDelays[m.retries]
		m.next = now.Add(delay)
		m.retries++
		return false, delay, nil
	}
	m.done = true
	return r.ID != "", 0, err
}
