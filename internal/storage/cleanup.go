package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

type CleanupResult struct {
	Removed    int64
	ImageFiles []string
}

const unprotected = "is_pinned=0 AND is_favorite=0"
const removedImage = " RETURNING CASE WHEN kind='image' THEN content END"

// Cleanup 按创建时间淘汰过期记录，再在普通记录中保留最新的 maxCount 条。零值表示停用相应条件。
func (s *Store) Cleanup(ctx context.Context, cutoff time.Time, maxCount uint32) (CleanupResult, error) {
	if cutoff.IsZero() && maxCount == 0 {
		return CleanupResult{}, nil
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return CleanupResult{}, err
	}
	defer tx.Rollback()
	var result CleanupResult
	if !cutoff.IsZero() {
		err = deleteReturning(ctx, tx, &result, "DELETE FROM clipboard_items WHERE "+unprotected+" AND created_at<?"+removedImage, timestamp(cutoff))
		if err != nil {
			return CleanupResult{}, err
		}
	}
	if maxCount > 0 {
		err = deleteReturning(ctx, tx, &result, `DELETE FROM clipboard_items WHERE rowid IN (SELECT rowid FROM clipboard_items WHERE `+unprotected+
			` ORDER BY created_at DESC,rowid DESC LIMIT -1 OFFSET ?)`+removedImage, maxCount)
		if err != nil {
			return CleanupResult{}, err
		}
	}
	return finishDeletion(ctx, tx, result)
}

// ClearHistory 清空普通记录，收藏和置顶项始终保留。
func (s *Store) ClearHistory(ctx context.Context) (CleanupResult, error) {
	return s.remove(ctx, "DELETE FROM clipboard_items WHERE "+unprotected+removedImage)
}

// DeleteItem 由用户明确选择单条记录时调用。
func (s *Store) DeleteItem(ctx context.Context, id string) (CleanupResult, error) {
	return s.remove(ctx, "DELETE FROM clipboard_items WHERE id=?"+removedImage, id)
}

func (s *Store) remove(ctx context.Context, statement string, args ...any) (CleanupResult, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return CleanupResult{}, err
	}
	defer tx.Rollback()
	var result CleanupResult
	if err = deleteReturning(ctx, tx, &result, statement, args...); err != nil {
		return CleanupResult{}, err
	}
	return finishDeletion(ctx, tx, result)
}

func finishDeletion(ctx context.Context, tx *sql.Tx, result CleanupResult) (CleanupResult, error) {
	if len(result.ImageFiles) > 0 {
		// 历史库的指纹索引非唯一。删除行后仍有引用的图片不能交给资源层回收。
		names, err := json.Marshal(result.ImageFiles)
		if err != nil {
			return CleanupResult{}, err
		}
		rows, err := tx.QueryContext(ctx, `SELECT DISTINCT content FROM clipboard_items
            WHERE kind='image' AND content IN (SELECT value FROM json_each(?))`, string(names))
		if err != nil {
			return CleanupResult{}, err
		}
		referenced := make(map[string]bool)
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				rows.Close()
				return CleanupResult{}, err
			}
			referenced[name] = true
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return CleanupResult{}, err
		}
		rows.Close()
		orphans := result.ImageFiles[:0]
		for _, name := range result.ImageFiles {
			if !referenced[name] {
				orphans = append(orphans, name)
				referenced[name] = true
			}
		}
		result.ImageFiles = orphans
	}
	if err := tx.Commit(); err != nil {
		return CleanupResult{}, err
	}
	return result, nil
}

// 仅返回图片文件名，避免批量删除大文本时把正文带回 Go。
func deleteReturning(ctx context.Context, q *sql.Tx, result *CleanupResult, statement string, args ...any) error {
	rows, err := q.QueryContext(ctx, statement, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var image sql.NullString
		if err := rows.Scan(&image); err != nil {
			return err
		}
		result.Removed++
		if image.Valid {
			result.ImageFiles = append(result.ImageFiles, image.String)
		}
	}
	return rows.Err()
}
