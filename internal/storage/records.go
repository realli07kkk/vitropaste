package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/pinyin"
)

type SourceApp struct {
	ID, Name string
	IconFile *string
}
type Origin struct {
	Platform string
	App      *SourceApp
}
type RecordResult struct {
	ID           string
	Deduplicated bool
}

func timestamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.999999999-07:00") }

// 沿用已发布的指纹，命中候选后再区分富文本表示及其原始纯文本。
// 普通文本的链接、颜色等语义分类不参与判重。合并和采集共用这两列。
const textFormat = "CASE WHEN kind='text' AND sub_kind IN ('html','rtf') THEN sub_kind ELSE '' END"
const richPlain = "CASE WHEN kind='text' AND sub_kind IN ('html','rtf') THEN COALESCE(search_text,content) ELSE '' END"

// Record 在同一写事务内选择或插入生效行，兼容历史库中非唯一的指纹索引。
func (s *Store) Record(ctx context.Context, entry clipboard.Entry, origin Origin) (RecordResult, error) {
	if (entry.Kind != clipboard.Text && entry.Kind != clipboard.Files && entry.Kind != clipboard.Image) || strings.TrimSpace(entry.Content) == "" {
		return RecordResult{}, errors.New("invalid clipboard entry")
	}
	if origin.Platform != "macos" && origin.Platform != "windows" {
		return RecordResult{}, errors.New("invalid clipboard platform")
	}
	if origin.App != nil && origin.App.ID == "" {
		return RecordResult{}, errors.New("missing source app id")
	}
	hash := clipboard.Fingerprint(entry.Kind, entry.Content)
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return RecordResult{}, err
	}
	defer tx.Rollback()
	now := timestamp(time.Now())
	var appID *string
	if app := origin.App; app != nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO clipboard_apps(id,name,icon_file,platform,created_at,updated_at) VALUES(?,?,?,?,?,?)
			ON CONFLICT(id) DO UPDATE SET name=excluded.name,icon_file=excluded.icon_file,updated_at=excluded.updated_at`, app.ID, app.Name, app.IconFile, origin.Platform, now, now)
		if err != nil {
			return RecordResult{}, err
		}
		appID = &app.ID
	}
	var result RecordResult
	var format, plain string
	if entry.Kind == clipboard.Text && (entry.SubKind == "html" || entry.SubKind == "rtf") {
		format, plain = entry.SubKind, entry.Content
		if entry.SearchText != nil {
			plain = *entry.SearchText
		}
	}
	err = tx.QueryRowContext(ctx, `UPDATE clipboard_items SET use_count=use_count+1,updated_at=?,is_sensitive=MAX(is_sensitive,?)
		WHERE id=(SELECT id FROM clipboard_items WHERE content_hash=? AND kind=? AND `+textFormat+`=? AND `+richPlain+`=? ORDER BY created_at DESC,rowid DESC LIMIT 1)
		RETURNING id`, now, entry.Sensitive, hash, entry.Kind, format, plain).Scan(&result.ID)
	switch {
	case err == nil:
		result.Deduplicated = true
	case errors.Is(err, sql.ErrNoRows):
		id, err := uuid.NewRandom()
		if err != nil {
			return RecordResult{}, err
		}
		result.ID = id.String()
		var alias pinyin.Alias
		if entry.SearchText != nil {
			alias = pinyin.Derive(*entry.SearchText)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO clipboard_items
			(id,kind,sub_kind,source_app_id,content,content_hash,search_text,summary,file_types,size,width,height,is_sensitive,
			platform,created_at,updated_at,search_pinyin,search_pinyin_initials,search_pinyin_version)
			VALUES(?,?,NULLIF(?,''),?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			result.ID, entry.Kind, entry.SubKind, appID, entry.Content, hash, entry.SearchText, entry.Summary, entry.FileTypes,
			entry.Size, entry.Width, entry.Height, entry.Sensitive, origin.Platform, now, now, alias.Full, alias.Initials, pinyin.Version)
		if err != nil {
			return RecordResult{}, err
		}
	default:
		return RecordResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return RecordResult{}, err
	}
	return result, nil
}

type Item struct {
	clipboard.Entry
	contentHash                        string
	ID, Platform, CreatedAt, UpdatedAt string
	GroupID, SourceAppID, Note         *string
	UseCount                           int64
	Favorite, Pinned                   bool
}

func (s *Store) Item(ctx context.Context, id string) (Item, error) {
	var i Item
	err := s.db.QueryRowContext(ctx, `SELECT id,kind,COALESCE(sub_kind,''),content,search_text,summary,file_types,size,width,height,
		is_sensitive,platform,group_id,source_app_id,note,use_count,is_favorite,is_pinned,created_at,updated_at,content_hash
		FROM clipboard_items WHERE id=?`, id).Scan(&i.ID, &i.Kind, &i.SubKind, &i.Content, &i.SearchText, &i.Summary, &i.FileTypes, &i.Size, &i.Width, &i.Height,
		&i.Sensitive, &i.Platform, &i.GroupID, &i.SourceAppID, &i.Note, &i.UseCount, &i.Favorite, &i.Pinned, &i.CreatedAt, &i.UpdatedAt, &i.contentHash)
	return i, err
}

// MatchesWrite 复核准备时的记录身份和遮盖属性，不再读取正文或富文本。
func (s *Store) MatchesWrite(ctx context.Context, item Item) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM clipboard_items
		WHERE id=? AND content_hash=? AND kind=? AND COALESCE(sub_kind,'')=? AND is_sensitive=?)`,
		item.ID, item.contentHash, item.Kind, item.SubKind, item.Sensitive).Scan(&ok)
	return ok, err
}

func (s *Store) updateOne(ctx context.Context, query string, args ...any) error {
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return sql.ErrNoRows
	}
	return err
}

func (s *Store) MarkUsed(ctx context.Context, id string) error {
	return s.updateOne(ctx, "UPDATE clipboard_items SET use_count=use_count+1,updated_at=? WHERE id=?", timestamp(time.Now()), id)
}
func (s *Store) CountUse(ctx context.Context, id string) error {
	return s.updateOne(ctx, "UPDATE clipboard_items SET use_count=use_count+1 WHERE id=?", id)
}
func (s *Store) SetFavorite(ctx context.Context, id string, favorite bool) error {
	return s.updateOne(ctx, "UPDATE clipboard_items SET is_favorite=? WHERE id=?", favorite, id)
}
func (s *Store) SetPinned(ctx context.Context, id string, pinned bool) error {
	return s.updateOne(ctx, "UPDATE clipboard_items SET is_pinned=? WHERE id=?", pinned, id)
}
func (s *Store) SetNote(ctx context.Context, id string, note *string) error {
	return s.updateOne(ctx, "UPDATE clipboard_items SET note=? WHERE id=?", note, id)
}

// EditNote 在写入语句中检查敏感标志，防止菜单打开后记录变成敏感项。
func (s *Store) EditNote(ctx context.Context, id string, note *string, redact bool) error {
	return s.updateOne(ctx, "UPDATE clipboard_items SET note=? WHERE id=? AND (NOT ? OR is_sensitive=0)", note, id, redact)
}
func (s *Store) SetGroup(ctx context.Context, id string, groupID *string) error {
	return s.updateOne(ctx, "UPDATE clipboard_items SET group_id=? WHERE id=?", groupID, id)
}

// RecordText 是文本采集入口。未选中表示、过滤或命中自身写回时，返回空 ID。
func (s *Store) RecordText(ctx context.Context, payload clipboard.TextPayload, policy clipboard.TextPolicy, origin Origin, guard *clipboard.WritebackGuard) (RecordResult, error) {
	if err := ctx.Err(); err != nil {
		return RecordResult{}, err
	}
	entry, ok := clipboard.PrepareText(payload, policy)
	if !ok || (guard != nil && guard.Consume(entry.Kind, entry.Content)) {
		return RecordResult{}, nil
	}
	return s.Record(ctx, entry, origin)
}
