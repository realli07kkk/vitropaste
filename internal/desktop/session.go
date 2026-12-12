package desktop

import (
	"context"
	"github.com/realli07kkk/vitropaste/internal/plugins"
	"log/slog"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"github.com/realli07kkk/vitropaste/internal/instance"
	"github.com/realli07kkk/vitropaste/internal/library"
)

type Startup func() (*Session, http.Handler, error)

type Session struct {
	pendingCaption *Caption
	Plugins        *plugins.Manager
	lastRevision   uint64
	selectionTab   string

	updates     updates
	selectionMu sync.RWMutex
	selection   string
	*Engine
	Primary                *instance.Primary
	Launch                 instance.Request
	PendingBackup          string
	nextCheck, lastCleanup time.Time
}

func NewSession(lib *library.Library, p *instance.Primary, launch instance.Request) *Session {
	var config string
	lib.With(func(d *library.Data) error { config = filepath.Join(d.Layout.Anchor, "plugins.json"); return nil })
	return &Session{Plugins: plugins.Open(config), Engine: &Engine{Library: lib}, Primary: p, Launch: launch, PendingBackup: launch.Backup}
}
func (s *Session) Tick(show func(instance.Request)) {
	now := time.Now()
	s.finishCaption(now)
	if now.Before(s.nextCheck) {
		return
	}
	s.nextCheck = now.Add(500 * time.Millisecond)
	s.autoUpdate()
	if s.Primary != nil {
		if err := s.Primary.Drain(func(r instance.Request) error {
			if r.Backup != "" {
				s.PendingBackup = r.Backup
			}
			show(r)
			return nil
		}); err != nil {
			slog.Error("read launch request", "error", err)
		}
	}
	hours := s.Settings().Clipboard.History.CleanupIntervalHours
	if s.lastCleanup.IsZero() || hours > 0 && now.Sub(s.lastCleanup).Hours() >= float64(hours) {
		s.lastCleanup = now
		if err := s.Cleanup(context.Background()); err != nil {
			slog.Error("history cleanup", "error", err)
		}
	}
}

func (s *Session) SearchUpdated() bool {
	now := s.Library.SearchRevision()
	previewChanged := s.links.changed.Swap(false)
	if s.lastRevision == now && !previewChanged {
		return false
	}
	s.lastRevision = now
	return true
}
