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
	"strings"
	"sync"
	"time"

	"github.com/realli07kkk/vitropaste/internal/core/i18n"
	"github.com/realli07kkk/vitropaste/internal/core/update"
	"github.com/realli07kkk/vitropaste/internal/library"
)

type UpdateStatus struct {
	Message   string `json:"message"`
	Busy      bool   `json:"busy"`
	Available bool   `json:"available"`
	Path      string `json:"path,omitempty"`
	Present   bool   `json:"-"`
}
type updates struct {
	last           UpdateStatus
	downloadedHash string
	sync.Mutex
	current     *update.Release
	pending     *UpdateStatus
	lastAttempt time.Time
}

func (s *Session) startUpdate(download, manual bool) {
	cfg := s.Settings()
	lang := i18n.Language(cfg.Appearance.Language)
	u := &s.updates
	u.Lock()
	if u.last.Busy {
		u.Unlock()
		return
	}
	v := u.current
	progress := UpdateStatus{Busy: true, Message: lang.Text("正在检查更新…", "Checking for updates…")}
	if download {
		progress.Message = lang.Text("正在下载并校验安装包…", "Downloading and verifying the installer…")
	} else {
		v = nil
	}
	u.last = progress
	u.pending = &progress
	u.current = nil
	u.downloadedHash = ""
	u.lastAttempt = time.Now()
	u.Unlock()
	go func() {
		var status UpdateStatus
		defer func() {
			u.Lock()
			u.current = v
			u.pending = &status
			u.last = status
			if status.Path != "" && v != nil {
				u.downloadedHash = v.Assets[runtime.GOOS+"-"+runtime.GOARCH].SHA256
			}
			u.Unlock()
		}()
		c, err := update.Configured()
		if err != nil {
			status.Message = lang.Text("自定义更新源的签名公钥配置无效。", "Invalid signing key for the custom update feed.")
			return
		}
		defer c.HTTP.CloseIdleConnections()
		timeout := 20 * time.Second
		if download {
			timeout = 3 * time.Minute
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		if download {
			if v == nil {
				status.Message = lang.Text("请先检查更新。", "Check for an update first.")
				return
			}
			var dir string
			if err := s.Library.With(func(d *library.Data) error { dir = filepath.Join(d.Layout.Root, "state", "updates"); return nil }); err != nil {
				status.Message = err.Error()
				status.Available = true
				return
			}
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
		v, err = c.CheckChannels(ctx, Version, cfg.Update.IncludeBeta, cfg.Update.IncludeNightly)
		if err != nil {
			switch {
			case errors.Is(err, update.ErrNoInstaller):
				status.Message = lang.Text("发现新版本，暂未发布匹配本机系统和架构的安装包。", "A newer release has no installer for this platform and architecture yet.")
			case errors.Is(err, update.ErrChecksum):
				status.Message = lang.Text("新版本缺少有效的 SHA-256 校验值，无法下载。", "The new installer has no valid SHA-256 checksum and cannot be downloaded.")
			default:
				status.Message = lang.Text("检查更新失败。", "Update check failed. ") + err.Error()
			}
			return
		}
		patch, _ := json.Marshal(map[string]any{"update": map[string]any{"lastCheckedAt": time.Now().UTC()}})
		s.Library.With(func(d *library.Data) error { return d.Settings.Update(patch) })
		if v == nil {
			status.Message = lang.Text("未发现适用于本机的新版本。", "No newer version is available for this device.")
			return
		}
		status.Available = true
		status.Message = strings.TrimSpace("VitroPaste " + v.Version + "\n" + v.Notes)
		// 手动检查时窗口已经打开，收到结果时无需再次抢占焦点。
		skipped := cfg.Update.SkippedVersion
		status.Present = !manual && (skipped == nil || strings.TrimPrefix(*skipped, "v") != strings.TrimPrefix(v.Version, "v"))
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
