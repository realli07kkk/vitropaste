package desktop

import (
	"context"
	"log/slog"
	"net/http"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/realli07kkk/vitropaste/internal/core/settings"
	"github.com/realli07kkk/vitropaste/internal/instance"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/plugins"
)

type Startup func() (*Session, http.Handler, error)

type Session struct {
	transfer       *transferJob
	monitor        clipboardMonitor
	thumbnails     sync.Map
	pendingCaption *Caption
	Plugins        *plugins.Manager
	lastRevision   uint64
	selectionTab   string

	updates     updates
	selectionMu sync.RWMutex
	selection   string
	*Engine
	Primary                                *instance.Primary
	Launch                                 instance.Request
	backupMu                               sync.Mutex
	pendingBackup                          string
	geometry                               geometryStore
	inboxMu                                sync.Mutex
	inboxPending                           []instance.Request
	inboxBusy                              atomic.Bool
	nextCheck, lastCleanup, lastCacheSweep time.Time
	maintenance                            atomic.Bool
	lastPolicy                             settings.History
}

func NewSession(lib *library.Library, p *instance.Primary, launch instance.Request) *Session {
	var config string
	lib.With(func(d *library.Data) error { config = filepath.Join(d.Layout.Anchor, "plugins.json"); return nil })
	return &Session{Plugins: plugins.Open(config), Engine: &Engine{Library: lib}, Primary: p, Launch: launch, pendingBackup: launch.Backup}
}
func (s *Session) PendingBackup() string {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	return s.pendingBackup
}

func (s *Session) SetPendingBackup(path string) {
	s.backupMu.Lock()
	s.pendingBackup = path
	s.backupMu.Unlock()
}

func (s *Session) clearPendingBackup(path string) {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	if s.pendingBackup == path {
		s.pendingBackup = ""
	}
}

func (s *Session) deliverInbox(show func(instance.Request)) {
	s.inboxMu.Lock()
	pending := s.inboxPending
	s.inboxPending = nil
	s.inboxMu.Unlock()
	for _, r := range pending {
		if r.Backup != "" {
			s.SetPendingBackup(r.Backup)
		}
		show(r)
	}
}
func (s *Session) Tick(show func(instance.Request)) {
	now := time.Now()
	s.finishCaption(now)
	s.pollTransfer()
	s.deliverInbox(show)
	if now.Before(s.nextCheck) {
		return
	}
	s.nextCheck = now.Add(500 * time.Millisecond)
	s.autoUpdate()
	if s.Primary != nil && !s.inboxBusy.Swap(true) {
		primary := s.Primary
		go func() {
			defer s.inboxBusy.Store(false)
			if err := primary.Drain(func(r instance.Request) error {
				s.inboxMu.Lock()
				s.inboxPending = append(s.inboxPending, r)
				s.inboxMu.Unlock()
				return nil
			}); err != nil {
				slog.Error("read launch request", "error", err)
			}
		}()
	}
	if s.maintenance.Load() {
		return
	}
	h := s.Settings().Clipboard.History
	// 间隔为零时按上限及时裁剪，设置保留时长后至少每小时检查一次。
	hours := h.CleanupIntervalHours
	if hours == 0 && h.Retention.Unit != "forever" && h.Retention.Value != 0 {
		hours = 1
	}
	due := s.lastCleanup.IsZero() || s.lastPolicy != h || hours > 0 && now.Sub(s.lastCleanup).Hours() >= float64(hours)
	trim := s.cleanupNeeded.Swap(false) || due
	sweep := now.Sub(s.lastCacheSweep) >= time.Hour || s.cacheDirty.Load() && now.Sub(s.lastCacheSweep) >= time.Minute
	if !trim && !sweep {
		return
	}
	if due {
		s.lastCleanup = now
		s.lastPolicy = h
	}
	if sweep {
		s.lastCacheSweep = now
	}
	s.maintenance.Store(true)
	go func() {
		defer s.maintenance.Store(false)
		if err := s.maintain(context.Background(), trim, sweep); err != nil {
			slog.Error("history cleanup", "error", err)
		}
	}()
}

func (s *Session) SearchUpdated() bool {
	now := s.Library.SearchRevision()
	previewChanged := s.links.changed.Swap(false)
	removed := s.removed.Swap(false)
	if s.lastRevision == now && !previewChanged && !removed {
		return false
	}
	s.lastRevision = now
	return true
}
