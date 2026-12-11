package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/realli07kkk/vitropaste/internal/atomicfile"
)

type Config struct {
	Directory string            `json:"directory"`
	Enabled   map[string]bool   `json:"enabled"`
	Shortcuts map[string]string `json:"shortcuts"`
}
type Snapshot struct {
	Config
	Plugins []Plugin
	Problem string
}

func (s Snapshot) Actions() []Action {
	var actions []Action
	for _, p := range s.Plugins {
		if p.Problem != "" || !s.Enabled[p.ID] {
			continue
		}
		for _, c := range p.Commands {
			key := p.ID + "/" + c.ID
			actions = append(actions, Action{key, p.Name + " · " + c.Title, s.Shortcuts[key]})
		}
	}
	return actions
}

type Manager struct {
	mu     sync.Mutex
	path   string
	state  Snapshot
	cancel context.CancelFunc
	done   chan Result
}

func Open(path string) *Manager {
	m := &Manager{path: path}
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &m.state.Config)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		m.state = Snapshot{Problem: err.Error()}
		return m
	}
	m.scan()
	return m
}

// 已发布的快照只读；每次修改前复制配置映射。
func (m *Manager) Snapshot() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}
func (m *Manager) scan() {
	list, err := scan(m.state.Directory)
	m.state.Plugins = list
	m.state.Problem = ""
	if err != nil {
		m.state.Problem = err.Error()
	}
}
func (m *Manager) stop() {
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
		m.done = nil
	}
}
func (m *Manager) Close() { m.mu.Lock(); defer m.mu.Unlock(); m.stop() }
func (m *Manager) save(cfg Config) error {
	if err := atomicfile.Write(m.path, func(w io.Writer) error { return json.NewEncoder(w).Encode(cfg) }); err != nil {
		return err
	}
	m.state.Config = cfg
	return nil
}
func (m *Manager) Directory(path string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if path != "" {
		if !filepath.IsAbs(path) {
			return errors.New("select an absolute plugin directory")
		}
		dir, err := filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
		st, err := os.Stat(dir)
		if err != nil {
			return err
		}
		if !st.IsDir() {
			return errors.New("expected plugin directory")
		}
		path = dir
	}
	if path != m.state.Directory || path == "" {
		if err := m.save(Config{Directory: path}); err != nil {
			return err
		}
	}
	m.stop()
	m.scan()
	return nil
}
func (m *Manager) Rescan() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stop()
	m.scan()
}
func (m *Manager) Enable(id string, on bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.state.Plugins {
		if p.ID != id || on && p.Problem != "" {
			continue
		}
		cfg := m.state.Config
		cfg.Enabled = maps.Clone(cfg.Enabled)
		if cfg.Enabled == nil {
			cfg.Enabled = map[string]bool{}
		}
		if on {
			cfg.Enabled[id] = true
		} else {
			delete(cfg.Enabled, id)
		}
		if err := m.save(cfg); err != nil {
			return err
		}
		m.stop()
		return nil
	}
	return errors.New("plugin unavailable")
}
func (m *Manager) Shortcut(key, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.state.Actions() {
		if a.Key != key {
			continue
		}
		cfg := m.state.Config
		cfg.Shortcuts = maps.Clone(cfg.Shortcuts)
		if cfg.Shortcuts == nil {
			cfg.Shortcuts = map[string]string{}
		}
		if value == "" {
			delete(cfg.Shortcuts, key)
		} else {
			cfg.Shortcuts[key] = value
		}
		return m.save(cfg)
	}
	return errors.New("plugin command unavailable")
}
func (m *Manager) Start(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cancel != nil {
		return errors.New("已有插件命令在运行 / Plugin busy")
	}
	id, cmd, _ := strings.Cut(key, "/")
	for _, p := range m.state.Plugins {
		if p.ID != id || p.Problem != "" || !m.state.Enabled[id] {
			continue
		}
		for _, c := range p.Commands {
			if c.ID != cmd {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			done := make(chan Result, 1)
			m.cancel = cancel
			m.done = done
			go func() {
				defer cancel()
				r, err := run(ctx, p, c)
				r.Err = err
				done <- r
			}()
			return nil
		}
	}
	return errors.New("plugin command unavailable")
}
func (m *Manager) Poll() *Result {
	m.mu.Lock()
	defer m.mu.Unlock()
	select {
	case r := <-m.done:
		m.stop()
		return &r
	default:
		return nil
	}
}
