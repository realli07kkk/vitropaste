package clipboard

import (
	"slices"
	"sync"
	"time"
)

const writebackTTL = 2 * time.Second

// WritebackGuard 的零值可用。每次登记只抵消一次同指纹的监听事件。
type WritebackGuard struct {
	mu      sync.Mutex
	pending []pendingWrite
}
type pendingWrite struct {
	hash    string
	expires time.Time
}

func (g *WritebackGuard) prune(now time.Time) {
	g.pending = slices.DeleteFunc(g.pending, func(p pendingWrite) bool { return now.After(p.expires) })
}
func (g *WritebackGuard) Suppress(kind Kind, content string) {
	hash := Fingerprint(kind, content)
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	g.prune(now)
	g.pending = append(g.pending, pendingWrite{hash: hash, expires: now.Add(writebackTTL)})
}
func (g *WritebackGuard) Consume(kind Kind, content string) bool {
	hash := Fingerprint(kind, content)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.prune(time.Now())
	for i, p := range g.pending {
		if p.hash == hash {
			g.pending = slices.Delete(g.pending, i, i+1)
			return true
		}
	}
	return false
}
