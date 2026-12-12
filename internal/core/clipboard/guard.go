package clipboard

import (
	"slices"
	"sync"
	"time"
)

const writebackTTL = 2 * time.Second

// 一次原生写回可以有多种表示，监听到其中一种即消费整组。
type WritebackGuard struct {
	mu      sync.Mutex
	pending []pendingWrite
}
type pendingWrite struct {
	sequence uint64
	hashes   []string
	expires  time.Time
}

func (g *WritebackGuard) prune(now time.Time, seq uint64) {
	// 原生序列在真正写入时变化，模态窗口可能延迟数秒才收到同一条通知。
	g.pending = slices.DeleteFunc(g.pending, func(p pendingWrite) bool {
		if p.sequence != 0 {
			return seq != 0 && p.sequence != seq
		}
		return now.After(p.expires)
	})
}
func (g *WritebackGuard) Suppress(kind Kind, content string) {
	g.SuppressWrite(0, kind, content)
}

func (g *WritebackGuard) SuppressWrite(seq uint64, kind Kind, values ...string) {
	var hashes []string
	for _, value := range values {
		if value != "" {
			hashes = append(hashes, Fingerprint(kind, value))
		}
	}
	if len(hashes) == 0 {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	g.prune(now, seq)
	// 非零序列通常只登记图文两种表示，限制异常平台重复返回相同序列时的积累。
	if seq != 0 && len(g.pending) >= 8 {
		g.pending = slices.Delete(g.pending, 0, len(g.pending)-7)
	}
	g.pending = append(g.pending, pendingWrite{sequence: seq, hashes: hashes, expires: now.Add(writebackTTL)})
}
func (g *WritebackGuard) Consume(kind Kind, content string) bool {
	return g.ConsumeWrite(0, kind, content)
}

func (g *WritebackGuard) ConsumeWrite(seq uint64, kind Kind, content string) bool {
	hash := Fingerprint(kind, content)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.prune(time.Now(), seq)
	for i, p := range g.pending {
		if p.sequence == seq && slices.Contains(p.hashes, hash) {
			g.pending = slices.Delete(g.pending, i, i+1)
			return true
		}
	}
	return false
}
