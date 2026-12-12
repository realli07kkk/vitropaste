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

// ListItem 包含卡片摘要和语义识别所需的短纯文本，不读取富文本源或超长正文。
type ListItem struct {
	Link                                         LinkPreview
	Width, Height, Size                          *int64
	TextCharacters, TextLines                    int64
	SemanticText                                 string
	Platform, FileTypes, SubKind, DisplayContent string
	Note, GroupID, AppName, AppIcon              *string
	UseCount                                     int64
	UpdatedAt                                    string
	ID, Kind                                     string
	Summary                                      *string
	Pinned, Favorite, Sensitive, IsLink          bool
}

type Page struct {
	Items   []ListItem
	HasMore bool
	Total   int64
}

type ListQuery struct {
	IncludeLinkPreviews    bool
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
	case "text", "link":
		q.Kind, q.Favorite = "", nil
	case "image", "files":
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
	// 旧富文本也按纯文本识别；遮盖中的记录不通过链接筛选透露内容。
	link := "CASE WHEN kind='text'"
	if q.ExcludeSensitiveSearch {
		link += " AND is_sensitive=0"
	}
	link += " THEN is_link(" + plainText + ") ELSE 0 END"
	switch q.Tab {
	case "link":
		filters = append(filters, link)
	case "text":
		filters = append(filters, "kind='text' AND NOT ("+link+")")
	}
	if expr != "" {
		expr = "(" + expr + " OR (i.is_sensitive=0 AND i.id IN (SELECT item_id FROM image_descriptions WHERE description<>'' AND instr(lower(description),lower(?))>0)))"
		args = append(args, strings.TrimSpace(q.Keyword))
		if q.IncludeLinkPreviews {
			expr = "(" + expr + " OR (i.is_sensitive=0 AND i.id IN (SELECT l.item_id FROM link_preview_items l JOIN link_previews p ON p.url_hash=l.url_hash WHERE p.status='ready' AND instr(lower(p.title),lower(?))>0)))"
			args = append(args, strings.TrimSpace(q.Keyword))
		}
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
	var linkColumns, linkJoin string
	if q.IncludeLinkPreviews {
		linkColumns = "COALESCE(p.title,''),COALESCE(p.site_name,''),COALESCE(p.description,''),COALESCE(p.icon_file,''),COALESCE(p.image_file,''),COALESCE(p.expires_at,0),"
		linkJoin = " LEFT JOIN link_preview_items l ON l.item_id=i.id AND i.is_sensitive=0 LEFT JOIN link_previews p ON p.url_hash=l.url_hash"
	}
	const displayText = "COALESCE(" + plainText + ",summary,'')"
	query := `SELECT ` + linkColumns + `i.id,i.platform,COALESCE(file_types,''),kind,summary,is_pinned,is_favorite,is_sensitive,COALESCE(sub_kind,''),CASE WHEN kind='text' THEN '' ELSE content END,note,group_id,a.name,a.icon_file,use_count,i.updated_at,
		i.width,i.height,i.size,
		CASE WHEN kind='text' THEN length(` + displayText + `) ELSE 0 END,
		CASE WHEN kind='text' THEN 1+octet_length(` + displayText + `)-octet_length(replace(` + displayText + `,char(10),'')) ELSE 0 END,
		CASE WHEN kind='text' AND is_sensitive=0 AND octet_length(` + plainText + `)<=8192 THEN ` + plainText + ` ELSE '' END, ` + link + `
		FROM clipboard_items i LEFT JOIN clipboard_apps a ON a.id=i.source_app_id` + linkJoin
	// rowid 和时间戳始终指向历史记录，来源应用可为空。
	where = strings.ReplaceAll(where, "rowid IN", "i.rowid IN")
	order = strings.ReplaceAll(strings.ReplaceAll(order, "created_at", "i.created_at"), "updated_at", "i.updated_at")
	ordering := " ORDER BY is_pinned DESC, " + order + ", i.rowid DESC"
	const paging = " LIMIT ? OFFSET ?"
	page := Page{Items: []ListItem{}}
	var rows *sql.Rows
	var err error
	if count {
		tx, e := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if e != nil {
			return Page{}, e
		}
		defer tx.Rollback()
		ids, total, e := s.windowRows(ctx, tx, q, where, ordering, args)
		if e != nil {
			return Page{}, e
		}
		page.Total = total
		if ids != nil {
			if len(ids) == 0 {
				return page, nil
			}
			where = " WHERE i.rowid IN (?" + strings.Repeat(",?", len(ids)-1) + ")"
			args = make([]any, len(ids))
			for i, id := range ids {
				args[i] = id
			}
			q.Offset = 0
		}
		rows, err = tx.QueryContext(ctx, query+where+ordering+paging, append(args, q.Limit+1, q.Offset)...)
	} else {
		rows, err = s.db.QueryContext(ctx, query+where+ordering+paging, append(args, q.Limit+1, q.Offset)...)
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
		cols := []any{}
		if q.IncludeLinkPreviews {
			p := &item.Link
			cols = append(cols, &p.Title, &p.SiteName, &p.Description, &p.IconFile, &p.ImageFile, &p.ExpiresAt)
		}
		cols = append(cols, &item.ID, &item.Platform, &item.FileTypes, &item.Kind, &item.Summary, &item.Pinned, &item.Favorite, &item.Sensitive, &item.SubKind, &item.DisplayContent, &item.Note, &item.GroupID, &item.AppName, &item.AppIcon, &item.UseCount, &item.UpdatedAt, &item.Width, &item.Height, &item.Size, &item.TextCharacters, &item.TextLines, &item.SemanticText, &item.IsLink)
		if err := rows.Scan(cols...); err != nil {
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
