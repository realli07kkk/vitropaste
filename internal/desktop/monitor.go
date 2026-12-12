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
	m := &s.monitor
	seq := b.Sequence()
	if !m.seen || m.seq != seq {
		*m = clipboardMonitor{seen: true, seq: seq}
		if !s.Paused() {
			m.origin = b.Foreground()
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
