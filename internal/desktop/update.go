package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/realli07kkk/vitropaste/internal/core/i18n"
	"github.com/realli07kkk/vitropaste/internal/core/update"
	"github.com/realli07kkk/vitropaste/internal/library"
)

type UpdateStatus struct {
	Message   string `json:"message"`
	Available bool   `json:"available"`
	Path      string `json:"path,omitempty"`
	Present   bool   `json:"-"`
}
type updates struct {
	last           UpdateStatus
	downloadedHash string
	sync.Mutex
	busy        bool
	current     *update.Release
	pending     *UpdateStatus
	lastAttempt time.Time
}

func (s *Session) startUpdate(download, manual bool) {
	cfg := s.Settings()
	lang := i18n.Language(cfg.Appearance.Language)
	u := &s.updates
	u.Lock()
	if u.busy {
		u.Unlock()
		return
	}
	u.busy = true
	v := u.current
	u.lastAttempt = time.Now()
	u.Unlock()
	go func() {
		status := UpdateStatus{Present: manual}
		defer func() {
			u.Lock()
			u.current = v
			u.busy = false
			u.pending = &status
			u.last = status
			u.downloadedHash = ""
			if status.Path != "" && v != nil {
				u.downloadedHash = v.Assets[runtime.GOOS+"-"+runtime.GOARCH].SHA256
			}
			u.Unlock()
		}()
		c, err := update.Configured()
		if err != nil {
			status.Message = lang.Text("此构建尚未配置签名更新源。", "No signed release feed is configured for this build.")
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		if download {
			if v == nil {
				status.Message = lang.Text("请先检查更新。", "Check for an update first.")
				return
			}
			var dir string
			s.Library.With(func(d *library.Data) error { dir = filepath.Join(d.Layout.Root, "state", "updates"); return nil })
			path, err := c.Download(ctx, *v, dir)
			if err != nil {
				status.Message = err.Error()
				status.Available = true
				return
			}
			status.Message = lang.Text("已验证安装包：", "Verified installer: ") + path
			status.Path = path
			return
		}
		feeds := []string{update.StableURL}
		if cfg.Update.IncludeBeta {
			feeds = append(feeds, update.BetaURL)
		}
		if cfg.Update.IncludeNightly {
			feeds = append(feeds, update.NightlyURL)
		}
		v, err = c.Check(ctx, Version, feeds)
		if err != nil {
			status.Message = err.Error()
			return
		}
		patch, _ := json.Marshal(map[string]any{"update": map[string]any{"lastCheckedAt": time.Now().UTC()}})
		s.Library.With(func(d *library.Data) error { return d.Settings.Update(patch) })
		if v == nil {
			status.Message = lang.Text("当前已是最新版本。", "You’re up to date.")
			return
		}
		status.Available = true
		status.Message = "VitroPaste " + v.Version + "\n" + v.Notes
		status.Present = manual || cfg.Update.SkippedVersion == nil || *cfg.Update.SkippedVersion != v.Version
	}()
}
func (s *Session) PollUpdate() *UpdateStatus {
	u := &s.updates
	u.Lock()
	defer u.Unlock()
	v := u.pending
	u.pending = nil
	return v
}
func (s *Session) autoUpdate() {
	cfg := s.Settings().Update
	if !cfg.AutoCheck {
		return
	}
	interval := 24 * time.Hour
	switch cfg.Frequency {
	case "weekly":
		interval *= 7
	case "monthly":
		interval *= 30
	}
	if cfg.LastCheckedAt != nil {
		if t, err := time.Parse(time.RFC3339, *cfg.LastCheckedAt); err == nil && time.Since(t) < interval {
			return
		}
	}
	s.updates.Lock()
	recent := time.Since(s.updates.lastAttempt) < interval
	s.updates.Unlock()
	if !recent {
		s.startUpdate(false, false)
	}
}

func (s *Session) UpdateStatus() UpdateStatus {
	u := &s.updates
	u.Lock()
	defer u.Unlock()
	return u.last
}
func (s *Session) VerifiedInstaller() (string, error) {
	u := &s.updates
	u.Lock()
	path, digest := u.last.Path, u.downloadedHash
	u.Unlock()
	want, err := hex.DecodeString(digest)
	if err != nil || len(want) != sha256.Size {
		return "", errors.New("no verified installer")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	hash := sha256.New()
	if _, err = io.Copy(hash, f); err != nil {
		return "", err
	}
	if !bytes.Equal(hash.Sum(nil), want) {
		return "", errors.New("installer has changed")
	}
	return path, nil
}
func (s *Session) SkipUpdate() error {
	u := &s.updates
	u.Lock()
	v := u.current
	u.Unlock()
	if v == nil {
		return errors.New("no update selected")
	}
	patch, _ := json.Marshal(map[string]any{"update": map[string]string{"skippedVersion": v.Version}})
	return s.Library.With(func(d *library.Data) error { return d.Settings.Update(patch) })
}
