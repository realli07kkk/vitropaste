package storage

import (
	"context"
	"database/sql"
)

// 只保留最近一个筛选条件的有序行号。过滤和排序在同一快照内完成，
// 深分页只取需要的记录，避免重复分类、计数或为跳过的行加载正文。
const maxWindowRows = 131072
const revisionSQL = "SELECT total_changes(),data_version FROM pragma_data_version"

type windowKey struct {
	where, order, keyword, group, kind string
	favorite, pinned                   sql.NullBool
	changes, version                   int64
}
type windowIndex struct {
	key   windowKey
	ids   []int64
	total int64
}

func filterValue(v *bool) sql.NullBool {
	if v == nil {
		return sql.NullBool{}
	}
	return sql.NullBool{Bool: *v, Valid: true}
}

func (s *Store) windowRows(ctx context.Context, tx *sql.Tx, q ListQuery, where, order string, args []any) ([]int64, int64, error) {
	key := windowKey{where: where, order: order, keyword: q.Keyword, group: q.GroupID, kind: string(q.Kind), favorite: filterValue(q.Favorite), pinned: filterValue(q.Pinned)}
	// Store 使用单连接。total_changes 检测本连接写入，data_version 检测其他连接提交。
	if err := tx.QueryRowContext(ctx, revisionSQL).Scan(&key.changes, &key.version); err != nil {
		return nil, 0, err
	}
	idx := s.window.Load()
	if idx == nil || idx.key != key {
		idx = &windowIndex{key: key}
		// 首屏走原有索引，不因每次收录新记录就构造整库的行号表。
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM clipboard_items i"+where, args...).Scan(&idx.total); err != nil {
			return nil, 0, err
		}
		s.window.Store(idx)
	}
	if idx.total == 0 || int64(q.Offset) >= idx.total {
		return []int64{}, idx.total, nil
	}
	if q.Limit > 500 || idx.total > maxWindowRows {
		return nil, idx.total, nil
	}
	end := min(int(idx.total), q.Offset+q.Limit+1)
	if end > len(idx.ids) {
		if q.Offset < 128 && len(idx.ids) == 0 {
			return nil, idx.total, nil
		}
		// 刚写入后浅层滚动只收集一段行号，跨出已缓存区时再倍增。
		// 同一快照内的排序有 rowid 兜底，追加部分与此前的排序连续。
		start := len(idx.ids)
		size := min(int(idx.total), max(512, 2*start, end))
		ids := make([]int64, start, size)
		copy(ids, idx.ids)
		idx = &windowIndex{key: key, total: idx.total, ids: ids}
		rows, err := tx.QueryContext(ctx, "SELECT i.rowid FROM clipboard_items i"+where+order+" LIMIT ? OFFSET ?", append(args, size-start, start)...)
		if err != nil {
			return nil, 0, err
		}
		defer rows.Close()
		var id int64
		for rows.Next() {
			if err = rows.Scan(&id); err != nil {
				return nil, 0, err
			}
			idx.ids = append(idx.ids, id)
		}
		if err = rows.Err(); err != nil {
			return nil, 0, err
		}
		if len(idx.ids) != size {
			s.window.Store(nil)
			return nil, 0, sql.ErrNoRows
		}
		s.window.Store(idx)
	}
	return idx.ids[q.Offset:end], idx.total, nil
}
