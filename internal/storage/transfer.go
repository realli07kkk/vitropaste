package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/ncruces/go-sqlite3/driver"
)

// Revision 只在同一代库内比较，用于防止后台准备覆盖包时漏掉并发写入。
func (s *Store) Revision(ctx context.Context) ([2]int64, error) {
	var revision [2]int64
	err := s.db.QueryRowContext(ctx, revisionSQL).Scan(&revision[0], &revision[1])
	return revision, err
}

func (s *Store) SnapshotTo(ctx context.Context, path string) error {
	// 快照独占读连接，避免备份长期占用历史库唯一的写连接。
	reader, err := openReadOnly(s.path)
	if err != nil {
		return err
	}
	defer reader.Close()
	_, err = reader.ExecContext(ctx, "VACUUM INTO ?", path)
	return err
}

type Counts struct{ Items, Text, Images, Files int64 }

func (s *Store) Counts(ctx context.Context) (Counts, error) {
	var c Counts
	err := s.db.QueryRowContext(ctx, `SELECT count(*),count(*) FILTER(WHERE kind='text'),count(*) FILTER(WHERE kind='image'),count(*) FILTER(WHERE kind='files') FROM clipboard_items`).Scan(&c.Items, &c.Text, &c.Images, &c.Files)
	return c, err
}

var transferTables = []struct{ name, columns string }{
	{"clipboard_groups", "id,name,icon,is_hidden,sort_order,created_at,updated_at"},
	{"clipboard_apps", "id,name,icon_file,platform,created_at,updated_at"},
	{"file_type_icons", "cache_key,platform,icon_file,created_at,updated_at"},
	{"clipboard_items", "id,kind,sub_kind,group_id,source_app_id,content,content_hash,search_text,summary,file_types,size,width,height,use_count,is_favorite,is_pinned,is_sensitive,platform,note,created_at,updated_at"},
}

// PrepareStaged 仅接受私有暂存库。先检查历史表，再迁移及验证，最后将 WAL 合并入主文件。
func PrepareStaged(ctx context.Context, path string) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Size() == 0 {
		return errors.New("empty or invalid staged database")
	}
	db, err := driver.Open(path)
	if err != nil {
		return err
	}
	check := func() error {
		for _, t := range transferTables {
			var typ string
			if err := db.QueryRowContext(ctx, "SELECT type FROM sqlite_schema WHERE name=?", t.name).Scan(&typ); err != nil {
				return fmt.Errorf("staged table %s: %w", t.name, err)
			}
			if typ != "table" {
				return errors.New("invalid history schema")
			}
			rows, err := db.QueryContext(ctx, "SELECT "+t.columns+" FROM "+t.name+" LIMIT 0")
			if err != nil {
				return err
			}
			if err = rows.Close(); err != nil {
				return err
			}
		}
		return nil
	}()
	closeErr := db.Close()
	if check != nil {
		return check
	}
	if closeErr != nil {
		return closeErr
	}
	s, err := openAt(ctx, path, false)
	if err != nil {
		return err
	}
	defer s.Close()
	metadata, err := s.db.QueryContext(ctx, "SELECT i.search_pinyin,i.search_pinyin_initials,i.search_pinyin_version,p.url,p.title,p.site_name,p.description,p.status,p.icon_file,p.image_file,p.fetched_at,p.expires_at FROM clipboard_items i LEFT JOIN link_preview_items l ON l.item_id=i.id LEFT JOIN link_previews p ON p.url_hash=l.url_hash LIMIT 0")
	if err != nil {
		return err
	}
	if err = metadata.Close(); err != nil {
		return err
	}
	desc, err := s.db.QueryContext(ctx, "SELECT item_id,file_index,source_hash,description,model_id,created_at,updated_at FROM image_descriptions LIMIT 0")
	if err != nil {
		return err
	}
	if err = desc.Close(); err != nil {
		return err
	}
	var result string
	if err = s.db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return errors.New("backup database failed quick_check")
	}
	rows, err := s.db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	invalid := rows.Next()
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if invalid {
		return errors.New("backup contains invalid foreign keys")
	}
	if _, err = s.db.ExecContext(ctx, "INSERT INTO clipboard_items_fts(clipboard_items_fts,rank) VALUES('integrity-check',1)"); err != nil {
		return err
	}
	return s.Checkpoint(ctx)
}
func (s *Store) Checkpoint(ctx context.Context) error {
	var busy, log, done int
	if err := s.db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &log, &done); err != nil {
		return err
	}
	if busy != 0 {
		return errors.New("database checkpoint is busy")
	}
	return nil
}

type MergeResult struct{ Imported, Skipped int64 }

// MergeStaged 向当前库导入已经验证的暂存库。数据库事务涵盖元数据和所有历史记录。
func (s *Store) MergeStaged(ctx context.Context, path string) (MergeResult, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return MergeResult{}, err
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, "ATTACH DATABASE ? AS incoming", path); err != nil {
		return MergeResult{}, err
	}
	defer conn.ExecContext(context.Background(), "DETACH DATABASE incoming")
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return MergeResult{}, err
	}
	defer tx.Rollback()
	var total int64
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM incoming.clipboard_items").Scan(&total); err != nil {
		return MergeResult{}, err
	}
	for _, t := range transferTables[:3] {
		query := "INSERT OR IGNORE INTO main." + t.name + "(" + t.columns + ") SELECT " + t.columns + " FROM incoming." + t.name
		if _, err = tx.ExecContext(ctx, query); err != nil {
			return MergeResult{}, err
		}
	}
	cols := transferTables[3].columns + ",search_pinyin,search_pinyin_initials,search_pinyin_version"
	// 同一备份内也可能包含重复指纹。优先保留最早、且 id 未被现用库占用的记录。
	query := `INSERT INTO main.clipboard_items (` + cols + `) SELECT ` + cols + ` FROM (
 SELECT i.*,row_number() OVER(PARTITION BY kind,content_hash,fmt,rich_text ORDER BY created_at,source_row) AS pick
 FROM (SELECT *,rowid AS source_row,` + textFormat + ` AS fmt,` + richPlain + ` AS rich_text FROM incoming.clipboard_items) i
 WHERE NOT EXISTS (SELECT 1 FROM main.clipboard_items c WHERE c.id=i.id)
 AND NOT EXISTS (SELECT 1 FROM main.clipboard_items c WHERE c.kind=i.kind AND c.content_hash=i.content_hash
 AND ` + textFormat + `=i.fmt AND ` + richPlain + `=i.rich_text)
 ) WHERE pick=1`
	rows, err := tx.QueryContext(ctx, query+" RETURNING id")
	if err != nil {
		return MergeResult{}, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return MergeResult{}, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return MergeResult{}, err
	}
	n := int64(len(ids))
	// 只合并确实新增的行，避免备份里的同 ID 或同指纹记录覆盖本机说明。
	keys, err := json.Marshal(ids)
	if err != nil {
		return MergeResult{}, err
	}
	const fields = "item_id,file_index,source_hash,description,model_id,created_at,updated_at"
	if _, err = tx.ExecContext(ctx, "INSERT INTO main.image_descriptions("+fields+") SELECT "+fields+" FROM incoming.image_descriptions WHERE description<>'' AND item_id IN (SELECT value FROM json_each(?)) AND item_id IN (SELECT id FROM main.clipboard_items WHERE is_sensitive=0 AND kind IN ('image','files'))", string(keys)); err != nil {
		return MergeResult{}, err
	}
	if err = tx.Commit(); err != nil {
		return MergeResult{}, err
	}
	return MergeResult{n, total - n}, nil
}

type FileIcon struct{ Key, Platform, File string }

func (s *Store) SetFileIcon(ctx context.Context, v FileIcon) error {
	if strings.TrimSpace(v.Key) == "" || v.File == "" {
		return errors.New("invalid file icon")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO file_type_icons(cache_key,platform,icon_file,created_at,updated_at)
	VALUES(?,?,?,strftime('%Y-%m-%dT%H:%M:%f+00:00','now'),strftime('%Y-%m-%dT%H:%M:%f+00:00','now'))
	ON CONFLICT(cache_key,platform) DO UPDATE SET icon_file=excluded.icon_file,updated_at=excluded.updated_at`, v.Key, v.Platform, v.File)
	return err
}
func (s *Store) FileIcon(ctx context.Context, key, platform string) (string, error) {
	var file string
	err := s.db.QueryRowContext(ctx, "SELECT icon_file FROM file_type_icons WHERE cache_key=? AND platform=?", key, platform).Scan(&file)
	return file, err
}
func (s *Store) Apps(ctx context.Context) ([]SourceApp, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,name,icon_file FROM clipboard_apps ORDER BY name COLLATE NOCASE,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	apps := []SourceApp{}
	for rows.Next() {
		var a SourceApp
		if err := rows.Scan(&a.ID, &a.Name, &a.IconFile); err != nil {
			return nil, err
		}
		apps = append(apps, a)
	}
	return apps, rows.Err()
}

func (s *Store) AppIcon(ctx context.Context, id string) (*string, error) {
	var name *string
	err := s.db.QueryRowContext(ctx, "SELECT icon_file FROM clipboard_apps WHERE id=?", id).Scan(&name)
	return name, err
}

func (s *Store) ItemAppIcon(ctx context.Context, id string, redact bool) (*string, error) {
	var name *string
	err := s.db.QueryRowContext(ctx, `SELECT a.icon_file FROM clipboard_items i
        JOIN clipboard_apps a ON a.id=i.source_app_id WHERE i.id=? AND (NOT ? OR i.is_sensitive=0)`, id, redact).Scan(&name)
	return name, err
}
