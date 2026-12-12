package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"
)

// LinkPreview 是可重建的展示缓存，时间均为 Unix 秒。
type LinkPreview struct {
	Title, SiteName, Description, IconFile, ImageFile string
	ExpiresAt                                         int64
}

func linkHash(address string) string {
	h := sha256.Sum256([]byte(address))
	return hex.EncodeToString(h[:])
}

// UseCachedLink 将相同网址的不同历史记录绑定到仍有效的缓存（含失败退避）。
func (s *Store) UseCachedLink(ctx context.Context, id, address string, now time.Time) (bool, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO link_preview_items(item_id,url_hash)
		SELECT i.id,p.url_hash FROM clipboard_items i, link_previews p
		WHERE i.id=? AND i.kind='text' AND i.is_sensitive=0 AND p.url_hash=? AND p.expires_at>?
		ON CONFLICT(item_id) DO UPDATE SET url_hash=excluded.url_hash`, id, linkHash(address), now.Unix())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n != 0, err
}

func (s *Store) SaveLinkPreview(ctx context.Context, id, address string, p LinkPreview, failed bool, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// 抓取期间记录可能被删除或标为敏感。在同一事务内再次核对。
	var exists bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM clipboard_items WHERE id=? AND kind='text' AND is_sensitive=0)", id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return sql.ErrNoRows
	}
	status := "ready"
	if failed {
		status = "failed"
	}
	hash := linkHash(address)
	// 短暂断网仅推迟下一次请求，保留上一次成功的标题和图标。
	if failed {
		if _, err = tx.ExecContext(ctx, `UPDATE link_previews SET expires_at=? WHERE url_hash=? AND status='ready'`, p.ExpiresAt, hash); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO link_previews(url_hash,url,title,site_name,description,icon_file,image_file,status,fetched_at,expires_at)
		VALUES (?,?,?,?,?,?,?,?,?,?) ON CONFLICT(url_hash) DO UPDATE SET
		title=excluded.title,site_name=excluded.site_name,description=excluded.description,icon_file=excluded.icon_file,image_file=excluded.image_file,
		status=excluded.status,fetched_at=excluded.fetched_at,expires_at=excluded.expires_at
 WHERE excluded.status='ready' OR link_previews.status<>'ready'`, hash, address, p.Title, p.SiteName, p.Description, p.IconFile, p.ImageFile, status, now.Unix(), p.ExpiresAt)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO link_preview_items(item_id,url_hash) VALUES(?,?) ON CONFLICT(item_id) DO UPDATE SET url_hash=excluded.url_hash`, id, hash); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) LinkImageFiles(ctx context.Context, id string) (icon, cover string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT p.icon_file,p.image_file FROM clipboard_items i JOIN link_preview_items l ON l.item_id=i.id
		JOIN link_previews p ON l.url_hash=p.url_hash WHERE i.id=? AND i.is_sensitive=0 AND p.status='ready'`, id).Scan(&icon, &cover)
	return
}

func (s *Store) ReferencedLinkFiles(ctx context.Context) (icons, images map[string]bool, err error) {
	rows, err := s.db.QueryContext(ctx, "SELECT icon_file,image_file FROM link_previews WHERE icon_file<>'' OR image_file<>''")
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	icons, images = make(map[string]bool), make(map[string]bool)
	for rows.Next() {
		var a, b string
		if err = rows.Scan(&a, &b); err != nil {
			return nil, nil, err
		}
		icons[a], images[b] = true, true
	}
	return icons, images, rows.Err()
}

// 某些旧文本记录缺少搜索字段，只有纯文本才可用正文补齐。
const plainText = "COALESCE(search_text, CASE WHEN COALESCE(sub_kind,'') NOT IN ('html','rtf') THEN content END)"

// LinkSource 只读取有资格参与后台任务的完整短文本。
func (s *Store) LinkSource(ctx context.Context, id string) (string, error) {
	var raw sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT `+plainText+` FROM clipboard_items WHERE id=? AND kind='text' AND is_sensitive=0
		AND octet_length(`+plainText+`) BETWEEN 1 AND 8192`, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return raw.String, err
}
