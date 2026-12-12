// Package storage 管理本地剪贴板历史数据库。
package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"

	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
)

type Store struct {
	path   string
	db     *sql.DB
	window atomic.Pointer[windowIndex]
}

// Open 打开调用方明确指定的数据库路径，并在返回前完成兼容性检查及迁移。
func Open(ctx context.Context, path string) (*Store, error) {
	return openAt(ctx, path, true)
}

func openAt(ctx context.Context, path string, keepSnapshot bool) (*Store, error) {
	if path == "" {
		return nil, errors.New("empty history database path")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	store := &Store{path: path}
	db, err := driver.Open(path, func(conn *sqlite3.Conn) error {
		store.window.Store(nil) // 连接重建后 total_changes 由零开始。
		if err := conn.CreateFunction("is_link", 1, sqlite3.DETERMINISTIC|sqlite3.DIRECTONLY, func(ctx sqlite3.Context, args ...sqlite3.Value) {
			ctx.ResultBool(clipboard.IsLink(args[0].Text()))
		}); err != nil {
			return err
		}
		return conn.Exec("PRAGMA busy_timeout=5000; PRAGMA foreign_keys=ON; PRAGMA synchronous=NORMAL")
	})
	if err != nil {
		return nil, err
	}
	// 历史库只有一个可写连接，避免 Windows 上的多连接 WAL 写竞争。
	db.SetMaxOpenConns(1)
	var mode string
	if err = db.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&mode); err == nil && mode != "wal" {
		err = fmt.Errorf("could not enable WAL: journal mode %q", mode)
	}
	if err == nil {
		err = migrate(ctx, db, path, keepSnapshot)
	}
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("open history database %q: %w", path, err)
	}
	store.db = db
	return store, nil
}

func (s *Store) Close() error { return s.db.Close() }
