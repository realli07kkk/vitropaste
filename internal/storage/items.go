package storage

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
)

// ListItem 只携带列表所需的元数据，完整正文留在数据库。
type ListItem struct {
	Platform, FileTypes, SubKind, DisplayContent string
	Note, GroupID, AppName, AppIcon              *string
	UseCount                                     int64
	UpdatedAt                                    string
	ID, Kind                                     string
	Summary                                      *string
	Pinned, Favorite, Sensitive                  bool
}

type Page struct {
	Items   []ListItem
	HasMore bool
	Total   int64
}

type ListQuery struct {
	ExcludeSensitiveSearch bool
	Keyword, GroupID       string
	Kind                   clipboard.Kind
	Favorite, Pinned       *bool
	// Tab 显式指定时优先于 Kind 和 Favorite；自定义分组和置顶仍可叠加。
	Tab           string
	Sort          string
	Offset, Limit int
}

func (s *Store) Search(ctx context.Context, keyword string, offset, limit int) (Page, error) {
	return s.Query(ctx, ListQuery{Keyword: keyword, Offset: offset, Limit: limit})
}

func (s *Store) Query(ctx context.Context, q ListQuery) (Page, error) {
	return s.query(ctx, q, false)
}

func (s *Store) Window(ctx context.Context, q ListQuery) (Page, error) { return s.query(ctx, q, true) }
func (s *Store) query(ctx context.Context, q ListQuery, count bool) (Page, error) {
	if q.Offset < 0 || q.Limit <= 0 || q.Limit == math.MaxInt {
		return Page{}, errors.New("invalid history pagination")
	}
	switch q.Tab {
	case "":
	case "all":
		q.Kind, q.Favorite = "", nil
	case "favorite":
		favorite := true
		q.Kind, q.Favorite = "", &favorite
	case "text", "image", "files":
		q.Kind, q.Favorite = clipboard.Kind(q.Tab), nil
	default:
		return Page{}, errors.New("unknown history tab")
	}
	var order string
	switch q.Sort {
	case "", "updatedAtDesc":
		order = "updated_at DESC, created_at DESC"
	case "createdAtDesc":
		order = "created_at DESC"
	case "useCountDesc":
		order = "use_count DESC, created_at DESC"
	default:
		return Page{}, errors.New("unknown history sort")
	}
	expr, args := searchFilter(q.Keyword)
	var filters []string
	if expr != "" {
		if q.ExcludeSensitiveSearch {
			expr = "((is_sensitive=0 AND (" + expr + ")) OR (is_sensitive=1 AND instr(lower(note),lower(?))>0))"
			args = append(args, strings.TrimSpace(q.Keyword))
		}
		filters = append(filters, expr)
	}
	if q.Kind != "" {
		filters = append(filters, "kind=?")
		args = append(args, q.Kind)
	}
	if q.GroupID != "" {
		filters = append(filters, "group_id=?")
		args = append(args, q.GroupID)
	}
	if q.Favorite != nil {
		filters = append(filters, "is_favorite=?")
		args = append(args, *q.Favorite)
	}
	if q.Pinned != nil {
		filters = append(filters, "is_pinned=?")
		args = append(args, *q.Pinned)
	}
	where := ""
	if len(filters) > 0 {
		where = " WHERE " + strings.Join(filters, " AND ")
	}
	query := `SELECT i.id,i.platform,COALESCE(file_types,''),kind,summary,is_pinned,is_favorite,is_sensitive,COALESCE(sub_kind,''),CASE WHEN kind='text' THEN '' ELSE content END,note,group_id,a.name,a.icon_file,use_count,i.updated_at FROM clipboard_items i LEFT JOIN clipboard_apps a ON a.id=i.source_app_id`
	// rowid 和时间戳始终指向历史记录，来源应用可为空。
	where = strings.ReplaceAll(where, "rowid IN", "i.rowid IN")
	order = strings.ReplaceAll(strings.ReplaceAll(order, "created_at", "i.created_at"), "updated_at", "i.updated_at")
	query += where + " ORDER BY is_pinned DESC, " + order + ", i.rowid DESC LIMIT ? OFFSET ?"
	page := Page{Items: []ListItem{}}
	var rows *sql.Rows
	var err error
	if count {
		tx, e := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if e != nil {
			return Page{}, e
		}
		defer tx.Rollback()
		if e = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM clipboard_items i"+where, args...).Scan(&page.Total); e != nil {
			return Page{}, e
		}
		rows, err = tx.QueryContext(ctx, query, append(args, q.Limit+1, q.Offset)...)
	} else {
		rows, err = s.db.QueryContext(ctx, query, append(args, q.Limit+1, q.Offset)...)
	}
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(page.Items) == q.Limit {
			page.HasMore = true
			break
		}
		var item ListItem
		if err := rows.Scan(&item.ID, &item.Platform, &item.FileTypes, &item.Kind, &item.Summary, &item.Pinned, &item.Favorite, &item.Sensitive, &item.SubKind, &item.DisplayContent, &item.Note, &item.GroupID, &item.AppName, &item.AppIcon, &item.UseCount, &item.UpdatedAt); err != nil {
			return Page{}, err
		}
		page.Items = append(page.Items, item)
	}
	return page, rows.Err()
}

func searchFilter(keyword string) (string, []any) {
	keyword = strings.TrimSpace(keyword)
	tokens := strings.Fields(keyword)
	if len(tokens) == 0 {
		return "", nil
	}
	var literal []string
	for _, word := range tokens {
		if utf8.RuneCountInString(word) < 3 {
			literal = nil
			break
		}
		literal = append(literal, `"`+strings.ReplaceAll(word, `"`, `""`)+`"*`)
	}
	const match = "rowid IN (SELECT rowid FROM clipboard_items_fts WHERE clipboard_items_fts MATCH ?)"
	const literalLike = `(search_text LIKE ? ESCAPE '\' OR note LIKE ? ESCAPE '\')`
	const pinyinLike = `(search_pinyin LIKE ? ESCAPE '\' OR search_pinyin_initials LIKE ? ESCAPE '\')`
	// 字面与拼音分别对各自的列求值，最后才取并集。
	var fts, clauses []string
	var args []any
	if len(literal) > 0 {
		fts = append(fts, "{search_text note} : ("+strings.Join(literal, " AND ")+")")
	} else {
		pattern := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(keyword) + "%"
		clauses = append(clauses, literalLike)
		args = append(args, pattern, pattern)
	}
	compact := strings.Join(tokens, "")
	if len(compact) >= 2 && strings.IndexFunc(compact, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') }) < 0 {
		compact = strings.ToLower(compact)
		if len(compact) == 2 {
			clauses = append(clauses, pinyinLike)
			args = append(args, "%"+compact+"%", "%"+compact+"%")
		} else {
			fts = append(fts, `{search_pinyin search_pinyin_initials} : "`+compact+`"*`)
		}
	}
	if len(fts) > 0 {
		clauses = append(clauses, match)
		args = append(args, strings.Join(fts, " OR "))
	}
	return "(" + strings.Join(clauses, " OR ") + ")", args
}
