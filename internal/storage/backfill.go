package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/ncruces/go-sqlite3"
	"github.com/realli07kkk/vitropaste/internal/core/pinyin"
)

type pendingAlias struct {
	rowid int64
	id    string
	text  []byte
	alias pinyin.Alias
}

// SQLite 的文本 substr 会在 NUL 终止。此时保留足够字节供 Derive 截取完整字符。
const pinyinPrefix = `CASE WHEN instr(search_text,char(0))>0 THEN substr(CAST(search_text AS BLOB),1,4*?) ELSE substr(search_text,1,?) END`

// BackfillPinyin 可在后台运行。每批独立提交，取消或重启后按版本跳过已完成的行。
func (s *Store) BackfillPinyin(ctx context.Context) (int64, error) {
	var cursor, updated int64
	for {
		rows, err := s.db.QueryContext(ctx, `SELECT rowid,id,`+pinyinPrefix+`
			FROM clipboard_items WHERE rowid>? AND search_pinyin_version<? ORDER BY rowid LIMIT 200`, pinyin.MaxRunes, pinyin.MaxRunes, cursor, pinyin.Version)
		if err != nil {
			return updated, err
		}
		var batch []pendingAlias
		for rows.Next() {
			var r pendingAlias
			if err = rows.Scan(&r.rowid, &r.id, &r.text); err != nil {
				rows.Close()
				return updated, err
			}
			batch = append(batch, r)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return updated, err
		}
		if len(batch) == 0 {
			return updated, nil
		}
		for i := range batch {
			batch[i].alias = pinyin.Derive(string(batch[i].text))
		}
		for attempt := 0; ; attempt++ {
			start := time.Now()
			n, err := s.writeAliases(ctx, batch)
			if err == nil {
				updated += n
				break
			}
			if attempt >= 6 || time.Since(start) >= time.Second || !(errors.Is(err, sqlite3.BUSY) || errors.Is(err, sqlite3.LOCKED)) {
				return updated, err
			}
			select {
			case <-ctx.Done():
				return updated, ctx.Err()
			case <-time.After((50 * time.Millisecond) << attempt):
			}
		}
		cursor = batch[len(batch)-1].rowid
	}
}

func (s *Store) writeAliases(ctx context.Context, batch []pendingAlias) (int64, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	// 同时复查版本和原文前缀，避免覆盖读取后被修改的内容。NULL 和空串的别名相同。
	stmt, err := tx.PrepareContext(ctx, `UPDATE clipboard_items SET search_pinyin=?,search_pinyin_initials=?,search_pinyin_version=?
		WHERE rowid=? AND id=? AND search_pinyin_version<? AND CAST(COALESCE(`+pinyinPrefix+`, '') AS BLOB) = CAST(? AS BLOB)`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	var updated int64
	for _, r := range batch {
		res, err := stmt.ExecContext(ctx, r.alias.Full, r.alias.Initials, pinyin.Version, r.rowid, r.id, pinyin.Version, pinyin.MaxRunes, pinyin.MaxRunes, string(r.text))
		if err != nil {
			return 0, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, err
		}
		updated += n
	}
	return updated, tx.Commit()
}
