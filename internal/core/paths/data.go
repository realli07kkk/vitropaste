// Package paths resolves environment-specific storage for the desktop app.
package paths

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/realli07kkk/vitropaste/internal/atomicfile"
)

// Environment 通过发布构建的 -ldflags 设置为 prod。
var Environment = "dev"

const identityFile = ".vitropaste-storage.json"

type Layout struct {
	Anchor, Root, Environment string
	// 自定义磁盘暂不可用时保留原位置，避免将回退目录写成新的永久设置。
	OfflineRoot string
}

func (l Layout) Database() string  { return filepath.Join(l.Root, "db", "clipboard.db") }
func (l Layout) Resources() string { return filepath.Join(l.Root, "resources") }
func (l Layout) Settings() string  { return filepath.Join(l.Root, "config", "settings.json") }
func (l Layout) Logs() string      { return filepath.Join(l.Anchor, "logs") }
func (l Layout) CustomRoot(parent string) string {
	return filepath.Join(parent, "VitroPasteData", l.Environment)
}

type manifest struct {
	Version     int       `json:"version"`
	Environment string    `json:"environment"`
	DataDir     string    `json:"dataDir"`
	UpdatedAt   time.Time `json:"updatedAt"`
}
type identity struct {
	Version     int       `json:"version"`
	Environment string    `json:"environment"`
	CreatedAt   time.Time `json:"createdAt"`
}

func Current() (Layout, error) {
	dir, err := os.UserConfigDir()
	if runtime.GOOS == "windows" {
		dir, err = os.UserCacheDir()
	}
	if err != nil {
		return Layout{}, err
	}
	return Resolve(filepath.Join(dir, "VitroPaste"), Environment)
}
func Resolve(base, environment string) (Layout, error) {
	if environment != "dev" && environment != "prod" {
		return Layout{}, fmt.Errorf("unknown environment %q", environment)
	}
	abs, err := filepath.Abs(base)
	if err != nil {
		return Layout{}, err
	}
	anchor := filepath.Join(abs, environment)
	l := Layout{Anchor: anchor, Root: anchor, Environment: environment}
	data, err := os.ReadFile(filepath.Join(anchor, "storage.json"))
	if err == nil {
		var m manifest
		if json.Unmarshal(data, &m) == nil && m.Version == 1 && m.Environment == environment && filepath.IsAbs(m.DataDir) {
			root := filepath.Clean(m.DataDir)
			if root == anchor || validIdentity(root, environment) {
				l.Root = root
				return l, nil
			}
			l.OfflineRoot = root
			slog.Warn("custom storage temporarily unavailable", "root", root)
			return l, nil
		}
		slog.Warn("invalid storage location, using default", "anchor", anchor)
	} else if !errors.Is(err, os.ErrNotExist) {
		return Layout{}, err
	}
	return l, l.save(anchor)
}
func validIdentity(root, environment string) bool {
	data, err := os.ReadFile(filepath.Join(root, identityFile))
	var i identity
	return err == nil && json.Unmarshal(data, &i) == nil && i.Version == 1 && i.Environment == environment
}
func jsonFile(path string, value any) error {
	return atomicfile.Write(path, func(w io.Writer) error { return json.NewEncoder(w).Encode(value) })
}
func (l Layout) save(root string) error {
	return jsonFile(filepath.Join(l.Anchor, "storage.json"), manifest{1, l.Environment, root, time.Now().UTC()})
}

// PrepareTarget 验证目录归属。调用方应在复制数据前调用，再在新数据可用后调用 Activate。
func (l Layout) PrepareTarget(root string) error {
	if !filepath.IsAbs(root) {
		return errors.New("storage root must be absolute")
	}
	if filepath.Clean(root) == l.Anchor || validIdentity(root, l.Environment) {
		return nil
	}
	files, err := os.ReadDir(root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(files) > 0 {
		return errors.New("storage target is not empty or belongs to another environment")
	}
	return jsonFile(filepath.Join(root, identityFile), identity{1, l.Environment, time.Now().UTC()})
}
func (l Layout) Activate(root string) (Layout, error) {
	root = filepath.Clean(root)
	if !filepath.IsAbs(root) || (root != l.Anchor && !validIdentity(root, l.Environment)) {
		return l, errors.New("invalid storage target")
	}
	if err := l.save(root); err != nil {
		return l, err
	}
	l.Root, l.OfflineRoot = root, ""
	return l, nil
}
