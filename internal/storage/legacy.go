package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/ncruces/go-sqlite3/driver"
	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/paths"
	"github.com/realli07kkk/vitropaste/internal/core/settings"
)

func openReadOnly(path string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("select a history database")
	}
	normalized := filepath.ToSlash(abs)
	if !strings.HasPrefix(normalized, "/") {
		normalized = "/" + normalized
	}
	u := url.URL{Scheme: "file", Path: normalized, RawQuery: "mode=ro"}
	return driver.Open(u.String())
}

// FindLegacy 在引导页的显式扫描请求后，只探测已知位置及其自定义目录清单。
func FindLegacy(ctx context.Context, env string) (string, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	local := config
	if runtime.GOOS == "windows" {
		local, _ = os.UserCacheDir()
	}
	classic := "Eco" + "Paste"
	previous := "easy" + "paste"
	var candidates []string
	for _, base := range []string{local, config} {
		root := filepath.Join(base, "com.realli07kkk."+previous, env)
		candidates = append(candidates, filepath.Join(root, "db", "clipboard.db"))
		if raw, err := os.ReadFile(filepath.Join(root, "storage.json")); err == nil {
			var m struct{ DataDir, Environment string }
			if json.Unmarshal(raw, &m) == nil && m.Environment == env && filepath.IsAbs(m.DataDir) {
				candidates = append(candidates, filepath.Join(m.DataDir, "db", "clipboard.db"))
			}
		}
	}
	suffix := ""
	if env == "dev" {
		suffix = ".dev"
	}
	dirs := []string{filepath.Join(config, "com.ayangweb."+classic), filepath.Join(config, classic)}
	for _, dir := range dirs {
		for _, name := range []string{".store" + suffix + ".json", "store" + suffix + ".json"} {
			if raw, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
				var m struct {
					GlobalStore struct{ Env struct{ SaveDataDir string } }
				}
				if json.Unmarshal(raw, &m) == nil && filepath.IsAbs(m.GlobalStore.Env.SaveDataDir) {
					dirs = append(dirs, m.GlobalStore.Env.SaveDataDir)
				}
			}
		}
	}
	for _, dir := range dirs {
		for _, name := range []string{classic + suffix + ".db", classic + ".v2" + suffix + ".db", ".store" + suffix + ".db", ".window-state" + suffix + ".db"} {
			candidates = append(candidates, filepath.Join(dir, name))
		}
	}
	best := ""
	var maxCount int64 = -1
	for _, p := range candidates {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		db, err := openReadOnly(p)
		if err != nil {
			continue
		}
		for _, table := range []string{"clipboard_items", "history"} {
			var count int64
			if db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count) == nil && count > maxCount {
				best, maxCount = p, count
			}
		}
		db.Close()
	}
	if best == "" {
		return "", errors.New("no compatible local history found")
	}
	return best, nil
}

// StageLegacy 将显式选定的源只读转换到私有工作区。返回需要随数据库复制的资源目录。
func StageLegacy(ctx context.Context, file, root, mode string, cfg settings.Settings) (string, error) {
	if mode != "all" && mode != "normal" && mode != "favorite" {
		return "", errors.New("invalid import selection")
	}
	source, err := openReadOnly(file)
	if err != nil {
		return "", err
	}
	defer source.Close()
	l := paths.Layout{Root: root}
	if err = os.MkdirAll(filepath.Dir(l.Database()), 0700); err != nil {
		return "", err
	}
	var modern bool
	if err = source.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name='clipboard_items' AND type='table')").Scan(&modern); err != nil {
		return "", err
	}
	if modern {
		if _, err = source.ExecContext(ctx, "VACUUM INTO ?", l.Database()); err != nil {
			return "", err
		}
		if err = PrepareStaged(ctx, l.Database()); err != nil {
			return "", err
		}
		s, err := Open(ctx, l.Database())
		if err != nil {
			return "", err
		}
		defer s.Close()
		if mode != "all" {
			if _, err = s.db.ExecContext(ctx, "DELETE FROM clipboard_items WHERE is_favorite!=?", mode == "favorite"); err != nil {
				return "", err
			}
		}
		dir := filepath.Dir(file)
		if filepath.Base(dir) == "db" {
			dir = filepath.Dir(dir)
		}
		return filepath.Join(dir, "resources"), nil
	}
	s, err := Open(ctx, l.Database())
	if err != nil {
		return "", err
	}
	defer s.Close()
	query := "SELECT type,value,COALESCE(favorite,0),COALESCE(createTime,''),COALESCE(note,'') FROM history"
	var args []any
	if mode != "all" {
		query += " WHERE COALESCE(favorite,0)=?"
		args = append(args, mode == "favorite")
	}
	rows, err := source.QueryContext(ctx, query+" ORDER BY createTime,id", args...)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	platform := runtime.GOOS
	if platform == "darwin" {
		platform = "macos"
	}
	images, openErr := os.OpenRoot(filepath.Join(filepath.Dir(file), "images"))
	if openErr == nil {
		defer images.Close()
	}
	for rows.Next() {
		var kind, value sql.NullString
		var created, note string
		var fav bool
		if err = rows.Scan(&kind, &value, &fav, &created, &note); err != nil {
			return "", err
		}
		var entry clipboard.Entry
		var ok bool
		switch kind.String {
		case "text":
			if !cfg.Clipboard.Capture.Text {
				continue
			}
			entry, ok = clipboard.PrepareText(clipboard.TextPayload{Plain: value.String}, cfg.TextPolicy())
		case "files":
			if !cfg.Clipboard.Capture.Files {
				continue
			}
			var names []string
			if json.Unmarshal([]byte(value.String), &names) != nil {
				continue
			}
			var files []clipboard.File
			for _, p := range names {
				st, e := os.Stat(p)
				files = append(files, clipboard.File{Path: p, Directory: e == nil && st.IsDir()})
			}
			entry, ok = clipboard.PrepareFiles(files)
		case "image":
			if !cfg.Clipboard.Capture.Image || images == nil || !filepath.IsLocal(value.String) {
				continue
			}
			st, err := images.Stat(value.String)
			if err != nil || !st.Mode().IsRegular() {
				continue
			}
			if max := int64(cfg.Clipboard.Capture.MaxImageMB) << 20; max > 0 && st.Size() > max {
				continue
			}
			data, err := images.ReadFile(value.String)
			if err != nil {
				return "", err
			}
			entry, err = clipboard.StorePNG(l.Resources(), data)
			if err != nil {
				return "", err
			}
			ok = true
		}
		if !ok {
			continue
		}
		r, err := s.Record(ctx, entry, Origin{Platform: platform})
		if err != nil {
			return "", err
		}
		if r.Deduplicated {
			continue
		}
		t, e := time.ParseInLocation("2006-01-02 15:04:05", created, time.Local)
		if e != nil {
			t = time.Now()
		}
		if _, err = s.db.ExecContext(ctx, "UPDATE clipboard_items SET note=NULLIF(?,''),is_favorite=?,created_at=?,updated_at=? WHERE id=?", strings.TrimSpace(note), fav, timestamp(t), timestamp(t), r.ID); err != nil {
			return "", err
		}
	}
	return "", rows.Err()
}
