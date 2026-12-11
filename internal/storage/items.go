package storage

import (
	"context"
	"errors"
	"math"
	"strings"
	"unicode/utf8"
)

// ListItem 只携带列表所需的元数据，完整正文留在数据库。
type ListItem struct {
	ID, Kind                    string
	Summary                     *string
	Pinned, Favorite, Sensitive bool
}

type Page struct {
	Items   []ListItem
	HasMore bool
}

func (s *Store) Search(ctx context.Context, keyword string, offset, limit int) (Page, error) {
	if offset < 0 || limit <= 0 || limit == math.MaxInt {
		return Page{}, errors.New("invalid history page: offset must be nonnegative and limit must leave room for a lookahead row")
	}
	where, args := searchFilter(keyword)
	query := `SELECT id, kind, summary, is_pinned, is_favorite, is_sensitive
		FROM clipboard_items ` + where + ` ORDER BY is_pinned DESC, updated_at DESC, created_at DESC, rowid DESC LIMIT ? OFFSET ?`
	rows, err := s.db.QueryContext(ctx, query, append(args, limit+1, offset)...)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	page := Page{Items: []ListItem{}}
	for rows.Next() {
		if len(page.Items) == limit {
			page.HasMore = true
			break
		}
		var item ListItem
		if err := rows.Scan(&item.ID, &item.Kind, &item.Summary, &item.Pinned, &item.Favorite, &item.Sensitive); err != nil {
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
	return "WHERE (" + strings.Join(clauses, " OR ") + ")", args
}
