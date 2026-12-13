package desktop

import (
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/realli07kkk/vitropaste/internal/atomicfile"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/shell"
)

type geometryKey struct {
	generation uint64
	label      shell.WindowLabel
}

type geometryEntry struct {
	rect  shell.Rect
	valid bool
}

type geometryWrite struct {
	path string
	rect shell.Rect
}

type geometryStore struct {
	mu      sync.Mutex
	entries map[geometryKey]geometryEntry
	pending map[string]shell.Rect
	writing bool
	done    chan struct{}
}

func (g *geometryStore) flush() {
	g.mu.Lock()
	done := g.done
	g.mu.Unlock()
	if done != nil {
		<-done
	}
}

func (s *Session) Geometry(label shell.WindowLabel) (r shell.Rect) {
	var gen uint64
	var path string
	if s.Library.With(func(d *library.Data) error {
		gen = d.Generation
		path = filepath.Join(d.Layout.Root, "state", runtime.GOOS+"-"+string(label)+".json")
		return nil
	}) != nil {
		return r
	}
	key := geometryKey{generation: gen, label: label}
	g := &s.geometry
	g.mu.Lock()
	if entry, ok := g.entries[key]; ok {
		g.mu.Unlock()
		return entry.rect
	}
	g.mu.Unlock()

	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &r)
	}
	g.mu.Lock()
	if g.entries == nil {
		g.entries = make(map[geometryKey]geometryEntry)
	}
	// 只保留当前代缓存，避免换库后累积旧记录。
	for k := range g.entries {
		if k.generation != gen {
			delete(g.entries, k)
		}
	}
	if _, exists := g.entries[key]; !exists {
		g.entries[key] = geometryEntry{rect: r, valid: r.Valid()}
	} else {
		r = g.entries[key].rect
	}
	g.mu.Unlock()
	return r
}

func (s *Session) Remember(label shell.WindowLabel, r shell.Rect) {
	if !r.Valid() {
		return
	}
	var gen uint64
	var path string
	if s.Library.With(func(d *library.Data) error {
		gen = d.Generation
		path = filepath.Join(d.Layout.Root, "state", runtime.GOOS+"-"+string(label)+".json")
		return nil
	}) != nil {
		return
	}
	key := geometryKey{generation: gen, label: label}
	g := &s.geometry
	g.mu.Lock()
	if entry, ok := g.entries[key]; ok && entry.valid && entry.rect == r {
		g.mu.Unlock()
		return
	}
	if g.entries == nil {
		g.entries = make(map[geometryKey]geometryEntry)
	}
	g.entries[key] = geometryEntry{rect: r, valid: true}
	if g.pending == nil {
		g.pending = make(map[string]shell.Rect)
	}
	g.pending[path] = r
	if g.writing {
		g.mu.Unlock()
		return
	}
	g.writing = true
	done := make(chan struct{})
	g.done = done
	g.mu.Unlock()

	go func() {
		defer close(done)
		for {
			g.mu.Lock()
			if len(g.pending) == 0 {
				g.writing = false
				g.done = nil
				g.mu.Unlock()
				return
			}
			batch := make([]geometryWrite, 0, len(g.pending))
			for p, rect := range g.pending {
				batch = append(batch, geometryWrite{path: p, rect: rect})
				delete(g.pending, p)
			}
			g.mu.Unlock()
			for _, item := range batch {
				if err := atomicfile.Write(item.path, func(w io.Writer) error { return json.NewEncoder(w).Encode(item.rect) }); err != nil {
					slog.Warn("save window geometry", "path", item.path, "error", err)
				}
			}
		}
	}()
}

func (s *Session) FlushGeometry() { s.geometry.flush() }
