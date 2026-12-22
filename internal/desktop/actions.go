package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/i18n"
	"github.com/realli07kkk/vitropaste/internal/core/paths"
	"github.com/realli07kkk/vitropaste/internal/core/runlog"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/realli07kkk/vitropaste/internal/storage"
)

type Outcome struct {
	Plugins                  bool
	Choice                   string
	Changed, Settings, Close bool
	Show                     shell.WindowLabel
	Notice                   string
}

func (s *Session) Selected() string { id, _ := s.Selection(); return id }
func (s *Session) Selection() (string, string) {
	s.selectionMu.RLock()
	defer s.selectionMu.RUnlock()
	return s.selection, s.selectionTab
}
func (s *Session) Select(id string) { s.SelectIn(id, "") }
func (s *Session) SelectIn(id, tab string) {
	s.selectionMu.Lock()
	s.selection, s.selectionTab = id, tab
	s.selectionMu.Unlock()
}

// Apply 执行仅来自受信任本地页面的显式操作。偏好与数据写入沿用相同仓储入口。
func (s *Session) Apply(ctx context.Context, label shell.WindowLabel, m shell.Message) (Outcome, error) {
	result := Outcome{}
	switch m.Action {
	case "visionSave", "visionTest", "visionStart", "visionCancel", "visionRemove", "visionEdit":
		return s.visionAction(ctx, label, m)
	case "pluginDirectory", "pluginRescan", "pluginEnable", "pluginDisable", "pluginRun", "pluginShortcut":
		if label != shell.Preference {
			return result, errors.New("plugin settings require preferences")
		}
		result.Plugins = true
		switch m.Action {
		case "pluginDirectory":
			return result, s.Plugins.Directory(m.Path)
		case "pluginEnable", "pluginDisable":
			return result, s.Plugins.Enable(m.ID, m.Action == "pluginEnable")
		case "pluginShortcut":
			return result, s.setPluginShortcut(m.ID, m.Value)
		case "pluginRun":
			result.Plugins = false
			return result, s.Plugins.Start(m.ID)
		default:
			s.Plugins.Rescan()
			return result, nil
		}
	case "settings", "finish":
		if label != shell.Preference && label != shell.Onboarding && label != shell.Clipboard && label != shell.Update {
			return result, errors.New("invalid settings window")
		}
		patch := m.Patch
		if m.Action == "finish" {
			if label != shell.Onboarding {
				return result, errors.New("invalid onboarding window")
			}
			patch = json.RawMessage(`{"onboarding":{"completed":true}}`)
			result.Close = true
			result.Show = shell.Clipboard
		}
		err := s.Library.With(func(d *library.Data) error { return d.Settings.Update(patch) })
		if err == nil && !s.Settings().Clipboard.Content.FetchLinkMetadata {
			s.CancelLinkPreviews()
		}
		result.Settings = err == nil && m.Action != "finish"
		return result, err
	case "collectLogs":
		if label != shell.Preference {
			return result, errors.New("log collection requires preferences")
		}
		var dir string
		var lang i18n.Language
		if err := s.Library.With(func(d *library.Data) error {
			dir = d.Layout.Logs()
			lang = i18n.Language(d.Settings.Snapshot().Appearance.Language)
			return nil
		}); err != nil {
			return result, err
		}
		desktop, err := paths.Desktop()
		if err != nil {
			return result, errors.New(lang.Text("无法定位桌面文件夹。", "Could not locate your Desktop folder."))
		}
		path, err := runlog.Export(ctx, dir, desktop)
		switch {
		case errors.Is(err, runlog.ErrNoLogs):
			return result, errors.New(lang.Text("暂无可收集的运行日志。", "No recent logs to collect."))
		case errors.Is(err, os.ErrPermission):
			return result, errors.New(lang.Text("无法收集日志，请检查日志和桌面文件夹的访问权限。", "Check access to the logs and Desktop folders."))
		case err != nil:
			return result, fmt.Errorf("%s %w", lang.Text("收集日志失败。", "Could not collect logs."), err)
		}
		result.Notice = fmt.Sprintf(lang.Text("已将 %s 保存到桌面", "Saved %s to your Desktop"), filepath.Base(path))
		return result, nil
	case "export", "import", "move", "resetLocation":
		if label != shell.Preference && label != shell.Onboarding {
			return result, errors.New("invalid data window")
		}
		switch m.Action {
		case "export":
			path, err := s.Library.Export(ctx, m.Path, m.Password, Version)
			result.Notice = path
			return result, err
		case "import":
			if m.Mode != "merge" && m.Mode != "overwrite" {
				return result, errors.New("choose an import strategy")
			}
			s.cancelVision("", -1)
			_, err := s.Library.Import(ctx, m.Path, m.Password, m.Mode == "merge")
			if err == nil {
				s.Select("")
				s.cleanupNeeded.Store(true)
				s.cacheDirty.Store(true)
			}
			result.Changed = true
			result.Settings = true
			return result, err
		default:
			var target string
			err := s.Library.With(func(d *library.Data) error {
				if m.Action == "resetLocation" {
					target = d.Layout.Anchor
				} else {
					if m.Path == "" {
						return errors.New("missing destination")
					}
					target = d.Layout.CustomRoot(m.Path)
				}
				return nil
			})
			if err == nil {
				err = s.Library.Move(ctx, target)
			}
			result.Changed = true
			result.Settings = true
			return result, err
		}
	case "skipUpdate":
		if label != shell.Update {
			return result, errors.New("invalid update window")
		}
		result.Close = true
		return result, s.SkipUpdate()
	case "checkUpdate", "downloadUpdate":
		if label == shell.Preference && m.Action == "checkUpdate" {
			result.Show = shell.Update
		} else if label != shell.Update {
			return result, errors.New("invalid update window")
		}
		s.startUpdate(m.Action == "downloadUpdate", true)
		return result, nil
	case "scanLegacy":
		if label != shell.Onboarding {
			return result, errors.New("invalid scan window")
		}
		var env string
		s.Library.With(func(d *library.Data) error { env = d.Layout.Environment; return nil })
		path, err := storage.FindLegacy(ctx, env)
		result.Choice = path
		return result, err
	case "legacy":
		if label != shell.Onboarding {
			return result, errors.New("invalid import window")
		}
		r, err := s.Library.ImportLegacy(ctx, m.Path, m.Mode)
		if err != nil {
			return result, err
		}
		result.Changed = true
		s.cleanupNeeded.Store(true)
		s.cacheDirty.Store(true)
		result.Notice = fmt.Sprintf("Imported %d · Skipped %d", r.Imported, r.Skipped)
		return result, nil
	case "pause":
		s.Pause(!s.Paused())
		result.Changed = true
		return result, nil
	}
	if m.Action == "delete" || m.Action == "clear" {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	err := s.Library.With(func(d *library.Data) error {
		st := d.Store
		switch m.Action {
		case "favorite":
			return st.SetFavorite(ctx, m.ID, m.Value == "true")
		case "pin":
			return st.SetPinned(ctx, m.ID, m.Value == "true")
		case "note":
			return st.EditNote(ctx, m.ID, optional(m.Value), d.Settings.Snapshot().Clipboard.Sensitive.RedactSecrets)
		case "group":
			return st.SetGroup(ctx, m.ID, optional(m.Value))
		case "createGroup":
			if m.Value == "" {
				return errors.New("missing group name")
			}
			_, err := st.CreateGroup(ctx, m.Value, "folder")
			return err
		case "updateGroup":
			if m.Value == "" {
				return errors.New("missing group name")
			}
			order, err := strconv.ParseInt(m.Mode, 10, 64)
			if err != nil {
				return err
			}
			return st.UpdateGroup(ctx, storage.Group{ID: m.ID, Name: m.Value, Icon: "folder", Order: order, Hidden: m.Flag})
		case "deleteGroup":
			return st.DeleteGroup(ctx, m.ID)
		case "clear":
			if !m.Confirmed {
				return errors.New("clear requires confirmation")
			}
			s.cancelVision("", -1)
			r, err := st.ClearHistory(ctx)
			if err == nil {
				err = errors.Join(removeImages(d, r), s.cleanVision(ctx, d))
			}
			return err
		case "delete":
			i, err := st.Item(ctx, m.ID)
			if err != nil {
				return err
			}
			p := d.Settings.Snapshot().Clipboard.Content
			allowed, confirm := p.DeletePolicy(i.Pinned, i.Favorite, m.Mode)
			if !allowed {
				return errors.New("protected history item")
			}
			if !m.Confirmed && confirm {
				return errors.New("delete requires confirmation")
			}
			s.cancelVision(i.ID, -1)
			var keys []string
			if i.Kind == clipboard.Files || i.Kind == clipboard.Image {
				s.vision.files.Lock()
				defer s.vision.files.Unlock()
				keys, err = st.TrackedImages(ctx, i.ID)
				if err != nil {
					return err
				}
			}
			r, err := st.DeleteItem(ctx, i.ID)
			if err == nil && (i.Kind == clipboard.Files || i.Kind == clipboard.Image) {
				err = errors.Join(removeImages(d, r), discardThumbnails(ctx, d, keys))
			}
			return err
		default:
			return fmt.Errorf("unknown command %q", m.Action)
		}
	})
	result.Changed = err == nil
	if err == nil && (m.Action == "favorite" || m.Action == "pin") && s.Settings().Clipboard.History.MaxCount > 0 {
		s.cleanupNeeded.Store(true)
	}
	return result, err
}
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

const Version = "1.1.0"

func removeImages(d *library.Data, r storage.CleanupResult) error {
	for _, name := range r.ImageFiles {
		for _, thumb := range []bool{false, true} {
			path, err := clipboard.ImagePath(d.Layout.Resources(), name, thumb)
			if err != nil {
				continue
			}
			if err = os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

// 仅处理入库失败的单个候选，仍有旧记录引用的原图必须保留。
func discardUnreferenced(d *library.Data, name string) error {
	live, err := d.Store.ImageReferenced(context.Background(), name)
	if live || err != nil {
		return err
	}
	return removeImages(d, storage.CleanupResult{ImageFiles: []string{name}})
}
