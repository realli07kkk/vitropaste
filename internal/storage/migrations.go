package storage

import (
	"bytes"
	"context"
	"crypto/sha512"
	"database/sql"
	_ "embed"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ncruces/go-sqlite3/driver"
)

// 已发布迁移的 SQL 原文参与 SQLx 的 SHA-384 校验。
//
//go:embed migrations/0001_init.sql
var initialSQL string

//go:embed migrations/0002_pinyin_search.sql
var pinyinSQL string

//go:embed migrations/0003_list_indexes.sql
var listIndexesSQL string

//go:embed migrations/0004_link_previews.sql
var linkPreviewsSQL string

//go:embed migrations/0005_image_descriptions.sql
var imageDescriptionsSQL string

//go:embed migrations/0006_selective_fts.sql
var selectiveFTSSQL string

type migration struct{ description, script string }

var migrations = []migration{{"init", initialSQL}, {"pinyin search", pinyinSQL}, {"list indexes", listIndexesSQL}, {"link previews", linkPreviewsSQL}, {"image descriptions", imageDescriptionsSQL}, {"selective fts", selectiveFTSSQL}}

const migrationLedger = `CREATE TABLE IF NOT EXISTS _sqlx_migrations (
	version BIGINT PRIMARY KEY,
	description TEXT NOT NULL,
	installed_on TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
	success BOOLEAN NOT NULL,
	checksum BLOB NOT NULL,
	execution_time BIGINT NOT NULL
)`

func appliedVersion(ctx context.Context, tx *sql.Tx) (int, error) {
	rows, err := tx.QueryContext(ctx, "SELECT version,success,checksum FROM _sqlx_migrations ORDER BY version")
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var version int
		var success bool
		var sum []byte
		if err := rows.Scan(&version, &success, &sum); err != nil {
			return 0, err
		}
		if !success || version != count+1 || version > len(migrations) {
			return 0, fmt.Errorf("unsupported or incomplete migration %d", version)
		}
		script := migrations[count].script
		checksum := sha512.Sum384([]byte(script))
		if !bytes.Equal(sum, checksum[:]) {
			// 部分历史 Windows 构建从 CRLF 工作区嵌入了相同脚本。
			crlf := sha512.Sum384([]byte(strings.ReplaceAll(script, "\n", "\r\n")))
			if !bytes.Equal(sum, crlf[:]) {
				return 0, fmt.Errorf("migration %d checksum mismatch", version)
			}
		}
		count++
	}
	return count, rows.Err()
}

func migrate(ctx context.Context, db *sql.DB, path string, keepSnapshot bool) error {
	// BEGIN IMMEDIATE 让并发启动者在检查版本之前先取得写锁。
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var populated, ledgerExists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name NOT GLOB 'sqlite_*'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='_sqlx_migrations')`).Scan(&populated, &ledgerExists); err != nil {
		return err
	}
	if populated && !ledgerExists {
		return fmt.Errorf("existing database has no migration ledger")
	}
	if _, err = tx.ExecContext(ctx, migrationLedger); err != nil {
		return err
	}
	version, err := appliedVersion(ctx, tx)
	if err != nil {
		return err
	}
	if keepSnapshot && version > 0 && version < len(migrations) {
		if err := snapshot(ctx, path); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			slog.Warn("pre-upgrade snapshot failed; continuing migration", "path", path, "error", err)
		}
	}
	for i := version; i < len(migrations); i++ {
		m := migrations[i]
		start := time.Now()
		if _, err := tx.ExecContext(ctx, m.script); err != nil {
			return fmt.Errorf("apply migration %d: %w", i+1, err)
		}
		sum := sha512.Sum384([]byte(m.script))
		_, err := tx.ExecContext(ctx, `INSERT INTO _sqlx_migrations(version, description, success, checksum, execution_time) VALUES(?,?,1,?,?)`, i+1, m.description, sum[:], time.Since(start).Nanoseconds())
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func snapshot(ctx context.Context, path string) error {
	// VACUUM INTO 必须在事务外执行；写锁保证旧版本不会在复制时被另一进程升级。
	reader, err := driver.Open(path)
	if err != nil {
		return err
	}
	defer reader.Close()
	dest := path + ".pre-upgrade"
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(dest)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err = tmp.Close(); err != nil {
		return err
	}
	if _, err = reader.ExecContext(ctx, "VACUUM INTO ?", tmp.Name()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dest)
}
