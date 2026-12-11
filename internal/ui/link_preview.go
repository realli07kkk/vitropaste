package ui

import (
	"database/sql"
	"encoding/hex"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/storage"
	"github.com/realli07kkk/vitropaste/internal/ui/pages"
)

func (r *Router) linkCard(d *library.Data, i storage.ListItem, c *pages.Card) {
	if i.Sensitive || c.SubKind != "url" || i.SemanticText == "" {
		return
	}
	if i.Link.ExpiresAt <= time.Now().Unix() {
		r.session.QueueLink(d.Generation, i.ID)
	}
	if i.Link.Title != "" {
		c.Title = i.Link.Title
	}
	if i.Link.Title != "" || i.Link.SiteName != "" || i.Link.Description != "" {
		address, _ := url.Parse(c.Subtitle)
		site := i.Link.SiteName
		if site == "" && address != nil {
			site = address.Host
		}
		detail := i.Link.Description
		if detail == "" && address != nil {
			detail = strings.Trim(address.EscapedPath(), "/")
		}
		switch {
		case site == "":
			c.Subtitle = detail
		case detail == "":
			c.Subtitle = site
		default:
			c.Subtitle = site + " · " + detail
		}
	}
	if i.Link.IconFile != "" {
		c.SiteIcon = "/link-icon/" + i.ID
	}
	if i.Link.ImageFile != "" {
		c.Cover = "/link-thumb/" + i.ID
	}
}

// 路由只接受记录 ID，磁盘名须为程序生成的 PNG 内容哈希。
func (r *Router) linkImage(cover bool) http.HandlerFunc {
	return func(w http.ResponseWriter, q *http.Request) {
		err := r.session.Library.With(func(d *library.Data) error {
			if !d.Settings.Snapshot().Clipboard.Content.FetchLinkMetadata {
				return sql.ErrNoRows
			}
			icon, thumb, err := d.Store.LinkImageFiles(q.Context(), q.PathValue("id"))
			if err != nil {
				return err
			}
			dir, name := "link-icons", icon
			if cover {
				dir, name = "link-thumbs", thumb
			}
			digest, ok := strings.CutSuffix(name, ".png")
			if !ok || len(digest) != 64 {
				return sql.ErrNoRows
			}
			if _, err := hex.DecodeString(digest); err != nil {
				return sql.ErrNoRows
			}
			f, err := os.Open(filepath.Join(d.Layout.Resources(), dir, name))
			if err != nil {
				return err
			}
			defer f.Close()
			w.Header().Set("Content-Type", "image/png")
			http.ServeContent(w, q, name, time.Time{}, f)
			return nil
		})
		if err != nil {
			http.NotFound(w, q)
		}
	}
}
