package storage

import (
	"context"
	"encoding/json"
	"time"
)

type ImageDescription struct {
	Index             int
	Hash, Text, Model string
}

// 保留空描述作为缩略图引用。同一文件路径内容变化时，不继承旧描述。
func (s *Store) TrackImage(ctx context.Context, id string, index int, hash string) error {
	now := timestamp(time.Now())
	_, err := s.db.ExecContext(ctx, `INSERT INTO image_descriptions(item_id,file_index,source_hash,created_at,updated_at)
 SELECT id,?,?,?,? FROM clipboard_items WHERE id=? AND is_sensitive=0 AND kind IN ('image','files')
 ON CONFLICT(item_id,file_index) DO UPDATE SET source_hash=excluded.source_hash,description='',model_id='',updated_at=excluded.updated_at
 WHERE image_descriptions.source_hash<>excluded.source_hash`, index, hash, now, now, id)
	return err
}

// FileDescriptionHash 允许后台预览只检查当前文件，避免加载整组说明。
func (s *Store) FileDescriptionHash(ctx context.Context, id string, index int) string {
	var hash string
	_ = s.db.QueryRowContext(ctx, "SELECT source_hash FROM image_descriptions WHERE item_id=? AND file_index=? AND description<>''", id, index).Scan(&hash)
	return hash
}

func (s *Store) SaveDescription(ctx context.Context, id string, v ImageDescription) error {
	return s.updateOne(ctx, `UPDATE image_descriptions SET description=?,model_id=?,updated_at=?
 WHERE item_id=? AND file_index=? AND source_hash=? AND EXISTS (SELECT 1 FROM clipboard_items WHERE id=? AND is_sensitive=0)`,
		v.Text, v.Model, timestamp(time.Now()), id, v.Index, v.Hash, id)
}

func (s *Store) Descriptions(ctx context.Context, ids ...string) (map[string][]ImageDescription, error) {
	result := make(map[string][]ImageDescription)
	if len(ids) == 0 {
		return result, nil
	}
	keys, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT item_id,file_index,source_hash,description,model_id FROM image_descriptions
 WHERE item_id IN (SELECT value FROM json_each(?)) AND description<>'' ORDER BY item_id,file_index`, string(keys))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var d ImageDescription
		if err := rows.Scan(&id, &d.Index, &d.Hash, &d.Text, &d.Model); err != nil {
			return nil, err
		}
		result[id] = append(result[id], d)
	}
	return result, rows.Err()
}

func (s *Store) ImageCacheKeys(ctx context.Context) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT DISTINCT source_hash FROM image_descriptions")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keep := make(map[string]bool)
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		keep[key] = true
	}
	return keep, rows.Err()
}

func (s *Store) TrackedImages(ctx context.Context, id string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT DISTINCT source_hash FROM image_descriptions WHERE item_id=?", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var hash string
		if err = rows.Scan(&hash); err != nil {
			return nil, err
		}
		keys = append(keys, hash)
	}
	return keys, rows.Err()
}
func (s *Store) TrackedImage(ctx context.Context, id string, index int) (string, error) {
	var hash string
	err := s.db.QueryRowContext(ctx, "SELECT COALESCE((SELECT source_hash FROM image_descriptions WHERE item_id=? AND file_index=?),'')", id, index).Scan(&hash)
	return hash, err
}
func (s *Store) ImageKeyReferenced(ctx context.Context, key string) (bool, error) {
	var used bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM image_descriptions WHERE source_hash=?)", key).Scan(&used)
	return used, err
}
