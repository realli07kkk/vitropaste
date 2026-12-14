package ui

import (
	"bytes"
	"container/list"
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/a-h/templ"
	"github.com/realli07kkk/vitropaste/internal/core/buildinfo"
	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/i18n"
	"github.com/realli07kkk/vitropaste/internal/core/richtext"
	"github.com/realli07kkk/vitropaste/internal/core/vision"
	"github.com/realli07kkk/vitropaste/internal/desktop"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/realli07kkk/vitropaste/internal/storage"
	"github.com/realli07kkk/vitropaste/internal/ui/pages"
)

//go:generate go run github.com/a-h/templ/cmd/templ@v0.3.1118 generate

//go:embed assets/*.css assets/*.js
var files embed.FS

type fileIconKey struct {
	generation    uint64
	platform, key string
}

type pngCacheEntry struct {
	path string
	data []byte
}

// 仅缓存内容寻址的只读 PNG（图标与缩略图），减少 Windows 下反复翻页触发的 NTFS 打开开销。
// HTTP 响应头仍保持 Cache-Control: no-store，不向 WebView 磁盘缓存落盘。
type pngCache struct {
	mu       sync.Mutex
	entries  map[string]*list.Element
	order    *list.List
	bytes    int
	maxBytes int
	maxCount int
	maxItem  int
}

func newPNGCache() *pngCache {
	return &pngCache{
		entries:  make(map[string]*list.Element),
		order:    list.New(),
		maxBytes: 8 << 20,
		maxCount: 256,
		maxItem:  256 << 10,
	}
}

func (c *pngCache) get(path string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.entries[path]; ok {
		c.order.MoveToFront(el)
		return el.Value.(*pngCacheEntry).data, true
	}
	return nil, false
}

func (c *pngCache) put(path string, data []byte) {
	if len(data) == 0 || len(data) > c.maxItem {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.entries[path]; ok {
		entry := el.Value.(*pngCacheEntry)
		c.bytes += len(data) - len(entry.data)
		entry.data = data
		c.order.MoveToFront(el)
	} else {
		el := c.order.PushFront(&pngCacheEntry{path: path, data: data})
		c.entries[path] = el
		c.bytes += len(data)
	}
	for len(c.entries) > c.maxCount || c.bytes > c.maxBytes {
		tail := c.order.Back()
		if tail == nil {
			break
		}
		entry := c.order.Remove(tail).(*pngCacheEntry)
		delete(c.entries, entry.path)
		c.bytes -= len(entry.data)
	}
}

type Router struct {
	mux       *http.ServeMux
	session   *desktop.Session
	pngs      *pngCache
	iconMu    sync.RWMutex
	fileIcons map[fileIconKey]string
}

func NewRouter(session *desktop.Session) *Router {
	r := &Router{
		mux:       http.NewServeMux(),
		session:   session,
		pngs:      newPNGCache(),
		fileIcons: make(map[fileIconKey]string),
	}
	for _, spec := range shell.Windows {
		path := spec.Path
		if path == "/" {
			path = "/{$}"
		}
		r.mux.HandleFunc("GET "+path, func(w http.ResponseWriter, q *http.Request) {
			r.render(w, q, spec.Label, func(s pages.Screen, d *library.Data) (templ.Component, error) { return pages.Page(s), nil })
		})
	}
	r.mux.HandleFunc("GET /fragments/list", r.list)
	r.mux.HandleFunc("GET /fragments/plugins", func(w http.ResponseWriter, q *http.Request) {
		r.render(w, q, shell.Preference, func(s pages.Screen, d *library.Data) (templ.Component, error) { return pages.PluginSettings(s), nil })
	})
	for _, label := range []shell.WindowLabel{shell.Preview, shell.ContextMenu, shell.ContextSubmenu} {
		spec, _ := shell.Spec(label)
		r.mux.HandleFunc("GET /fragments"+spec.Path, func(w http.ResponseWriter, q *http.Request) { r.detail(w, q, label) })
	}
	r.mux.HandleFunc("GET /image/{id}", r.image)
	r.mux.HandleFunc("GET "+shell.FileImagePath+"{id}/{index}", r.fileImage)
	r.mux.HandleFunc("GET /icon/{id}", r.icon)
	r.mux.HandleFunc("GET /link-icon/{id}", r.linkImage(false))
	r.mux.HandleFunc("GET /link-thumb/{id}", r.linkImage(true))
	r.mux.HandleFunc("GET /file-icon", r.fileIcon)
	for _, name := range []string{"glass.css", "app.js", "htmx.min.js", "markup.js", "fabric.min.js"} {
		path := "assets/" + name
		r.mux.HandleFunc("GET /"+path, func(w http.ResponseWriter, q *http.Request) { http.ServeFileFS(w, q, files, path) })
	}
	return r
}
func (r *Router) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-src 'none'; form-action 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	r.mux.ServeHTTP(w, q)
}
func (r *Router) render(w http.ResponseWriter, q *http.Request, label shell.WindowLabel, fn func(pages.Screen, *library.Data) (templ.Component, error)) {
	var component templ.Component
	err := r.session.Library.With(func(d *library.Data) error {
		cfg := d.Settings.Snapshot()
		groups, err := d.Store.Groups(q.Context())
		if err != nil {
			return err
		}
		s := pages.Screen{L: i18n.Language(cfg.Appearance.Language), Label: label, Config: cfg, Groups: groups, Root: d.Layout.Root, OfflineRoot: d.Layout.OfflineRoot, BackupPath: r.session.PendingBackup(), Version: desktop.Version, Paused: r.session.Paused()}
		if label == shell.Clipboard || label == shell.Preference || label == shell.Preview {
			cfg := vision.Load(d.Layout.Anchor)
			s.VisionReady, s.HasKey = cfg.Ready(), cfg.Key != ""
			if label == shell.Preference {
				cfg.Key = ""
				s.Vision = cfg
			}
		}
		if label == shell.Preference {
			s.Build = buildinfo.Current()
			s.Plugins = r.session.Plugins.Snapshot()
		}
		component, err = fn(s, d)
		return err
	})
	if err != nil {
		http.Error(w, "Unable to load local history", 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err = component.Render(q.Context(), w); err != nil {
		return
	}
}
func (r *Router) list(w http.ResponseWriter, q *http.Request) {
	v := q.URL.Query()
	offset, _ := strconv.Atoi(v.Get("offset"))
	limit, _ := strconv.Atoi(v.Get("limit"))
	if limit <= 0 {
		limit = 30
	}
	r.render(w, q, shell.Clipboard, func(s pages.Screen, d *library.Data) (templ.Component, error) {
		query := storage.ListQuery{IncludeLinkPreviews: s.Config.Clipboard.Content.FetchLinkMetadata, ExcludeSensitiveSearch: s.Config.Clipboard.Sensitive.RedactSecrets, Keyword: v.Get("q"), Tab: v.Get("tab"), GroupID: v.Get("group"), Offset: max(0, offset), Limit: limit, Sort: s.Config.Clipboard.Content.Sort}
		page, err := d.Store.Window(q.Context(), query)
		if err != nil {
			return nil, err
		}
		if page.Total > 0 && int64(query.Offset) >= page.Total {
			query.Offset = max(0, int(page.Total)-limit)
			page, err = d.Store.Window(q.Context(), query)
			if err != nil {
				return nil, err
			}
		}
		now := time.Now()
		m := pages.List{Screen: s, Total: page.Total, Offset: query.Offset, Height: max(80, 46+int(s.Config.Clipboard.Display.TextMaxLines)*20)}
		if page.Total == 0 {
			switch {
			case query.GroupID != "":
				m.EmptyFilter = s.T("当前分组没有记录", "No records in this group")
				if query.Keyword != "" {
					m.EmptyFilter = s.T("当前分组没有匹配的记录", "No matches in this group")
				}
				for _, g := range s.Groups {
					if g.ID == query.GroupID {
						message := s.T("「%s」分组没有记录", "No records in “%s”")
						if query.Keyword != "" {
							message = s.T("「%s」分组没有匹配的记录", "No matches in “%s”")
						}
						m.EmptyFilter = fmt.Sprintf(message, g.Name)
						break
					}
				}
			case query.Keyword != "":
				m.EmptyFilter = s.T("没有匹配的记录", "No matching records")
			case query.Tab == "favorite":
				m.EmptyFilter = s.T("还没有收藏记录", "No favorites yet")
			case query.Tab != "" && query.Tab != "all":
				m.EmptyFilter = s.T("当前分类没有记录", "No records in this category")
			}
		}
		var imageIDs []string
		for _, i := range page.Items {
			if !i.Sensitive && (i.Kind == "image" || i.Kind == "files") {
				imageIDs = append(imageIDs, i.ID)
			}
		}
		descriptions, err := d.Store.Descriptions(q.Context(), imageIDs...)
		if err != nil {
			return nil, err
		}
		for _, i := range page.Items {
			kind := kindLabel(s, i.Kind, i.IsLink)
			c := pages.Card{ID: i.ID, Kind: i.Kind, KindLabel: kind, Meta: kind, Pinned: i.Pinned, Favorite: i.Favorite, Sensitive: i.Sensitive}
			if i.AppName != nil {
				c.Source = *i.AppName
				c.Meta += " · " + *i.AppName
			}
			if i.AppIcon != nil && !(i.Sensitive && s.Config.Clipboard.Sensitive.RedactSecrets) {
				c.Icon = "/icon/" + i.ID
			}
			if tm, err := time.Parse(time.RFC3339Nano, i.UpdatedAt); err == nil {
				local := tm.Local()
				c.Meta += " · " + local.Format("01-02 15:04")
				c.Time = formatCardTime(local, now)
			}
			enrichCard(&c, s, i, query.GroupID)
			if query.IncludeLinkPreviews {
				r.linkCard(d, i, &c)
			}
			if i.Kind == "files" && !(i.Sensitive && s.Config.Clipboard.Sensitive.RedactSecrets) {
				c.Files, c.ExtraFiles = r.fileChips(q.Context(), d, i, max(1, int(s.Config.Clipboard.Display.FileMaxCount)))
				if len(c.Files) == 1 && c.ExtraFiles == 0 && c.Files[0].Image != "" {
					file := c.Files[0]
					c.Image, c.Title = file.Image+"?thumbnail=1", file.Name
					_, dir := splitPath(file.Path, i.Platform == "windows")
					c.Subtitle = compactDirectory(dir)
				}
			}
			c.DeleteAllowed, c.DeleteConfirm = s.Config.Clipboard.Content.DeletePolicy(c.Pinned, c.Favorite, query.Tab)
			if !i.Sensitive && (i.Kind == "image" || i.Kind == "files") {
				r.imageAI(&c, d.Generation, s.VisionReady, descriptions[i.ID])
				if i.Kind == "files" && c.ExtraFiles > 0 && !c.AI.Available && s.VisionReady {
					files := historyFiles{platform: i.Platform, paths: clipboard.FilePaths(i.DisplayContent), types: strings.Split(i.FileTypes, ",")}
					for j := len(c.Files); j < len(files.paths); j++ {
						if files.entry(j).Image != "" {
							c.AI.Available, c.AI.Multiple = true, true
							break
						}
					}
				}
			}
			c.Actions = s.Commands(c, query.Tab)
			m.Cards = append(m.Cards, c)
		}
		return pages.Rows(m), nil
	})
}
func kindLabel(s pages.Screen, k string, link bool) string {
	switch {
	case k == "image":
		return s.T("图片", "Image")
	case k == "files":
		return s.T("文件", "Files")
	case link:
		return s.T("链接", "Link")
	default:
		return s.T("文本", "Text")
	}
}
func formatCardTime(tm, now time.Time) string {
	if tm.Year() == now.Year() && tm.YearDay() == now.YearDay() {
		return tm.Format("15:04")
	}
	if tm.Year() == now.Year() {
		return tm.Format("01-02 15:04")
	}
	return tm.Format("2006-01-02 15:04")
}
func (r *Router) detail(w http.ResponseWriter, q *http.Request, label shell.WindowLabel) {
	r.render(w, q, label, func(s pages.Screen, d *library.Data) (templ.Component, error) {
		id, tab := r.session.Selection()
		m := pages.Detail{Screen: s, Tab: tab, Mode: q.URL.Query().Get("mode")}
		if requested := q.URL.Query().Get("id"); label == shell.Preview && requested != "" && q.URL.Query().Get("reveal") != "1" {
			id = requested
		}
		if id != "" {
			i, err := d.Store.Item(q.Context(), id)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
			if err == nil {
				m.Card = pages.Card{ID: i.ID, Kind: string(i.Kind), Pinned: i.Pinned, Favorite: i.Favorite, Sensitive: i.Sensitive}
				m.Card.DeleteAllowed, m.Card.DeleteConfirm = s.Config.Clipboard.Content.DeletePolicy(i.Pinned, i.Favorite, m.Tab)
				m.Card.SubKind = i.SubKind
				if i.Kind == clipboard.Text && i.SearchText != nil {
					m.Card.SubKind = clipboard.SemanticKind(i.SubKind, *i.SearchText)
				}
				m.Masked = i.Sensitive && s.Config.Clipboard.Sensitive.RedactSecrets
				plain := i.Content
				if i.SearchText != nil && i.Kind == clipboard.Text {
					plain = *i.SearchText
				}
				link := !m.Masked && i.Kind == clipboard.Text && (i.SearchText != nil || (i.SubKind != "html" && i.SubKind != "rtf")) && clipboard.IsLink(plain)
				m.Card.Meta = kindLabel(s, string(i.Kind), link)
				reveal := label == shell.Preview && q.URL.Query().Get("reveal") == "1" && q.URL.Query().Get("id") == id
				if m.Masked && !reveal {
					m.Card.SubKind = ""
					m.Body = s.T("敏感内容已遮盖", "Sensitive content hidden")
				} else {
					if i.Note != nil {
						m.Card.Note = *i.Note
					}
					if i.Kind == clipboard.Image {
						m.Card.Image = "/image/" + i.ID
						if label == shell.Preview && !i.Sensitive {
							m.MarkupSource = desktop.MarkupSource(d.Generation, i.Content)
						}
						if m.Masked && reveal {
							m.Card.Image += "?reveal=1"
						}
					} else if i.Kind == clipboard.Files {
						if label == shell.Preview {
							m.Card.Files = itemFiles(i).preview(m.Masked && reveal)
						}
					} else {
						if m.Card.SubKind == "color" && clipboard.DetectTextKind(plain) == "color" {
							m.Card.Color = strings.TrimSpace(plain)
						}
						if m.Mode == "source" && !s.Config.Clipboard.Content.ShowOriginalPreview {
							m.Mode = "formatted"
						}
						if m.Masked && reveal {
							m.Mode = "source"
						}
						m.Body = richtext.Preview(i.SubKind, i.Content, plain, m.Mode)
					}
				}
			}
		}
		if label == shell.Preview {
			if !m.Card.Sensitive && (m.Card.Kind == "image" || m.Card.Kind == "files") {
				desc, err := d.Store.Descriptions(q.Context(), id)
				if err != nil {
					return nil, err
				}
				r.imageAI(&m.Card, d.Generation, s.VisionReady, desc[id])
			}
			return pages.PreviewContent(m), nil
		}
		return pages.Menu(m, label == shell.ContextSubmenu), nil
	})
}
func (r *Router) image(w http.ResponseWriter, q *http.Request) {
	var gen uint64
	if q.URL.Query().Get("thumbnail") == "1" {
		var err error
		gen, err = r.session.EnsureThumbnail(q.Context(), q.PathValue("id"))
		if err != nil {
			http.NotFound(w, q)
			return
		}
	}
	r.servePNG(w, q, func(ctx context.Context, d *library.Data) (string, error) {
		i, err := d.Store.Item(ctx, q.PathValue("id"))
		if err != nil {
			return "", err
		}
		if i.Sensitive && d.Settings.Snapshot().Clipboard.Sensitive.RedactSecrets && !(q.URL.Query().Get("reveal") == "1" && r.session.Selected() == i.ID) {
			return "", sql.ErrNoRows
		}
		if i.Kind != clipboard.Image {
			return "", sql.ErrNoRows
		}
		if gen != 0 {
			if d.Generation != gen {
				return "", sql.ErrNoRows
			}
			return clipboard.ImagePath(d.Layout.Resources(), i.Content, true)
		}
		return clipboard.ImagePath(d.Layout.Resources(), i.Content, false)
	})
}
func (r *Router) fileIconName(ctx context.Context, d *library.Data, platform, key string) (string, error) {
	ck := fileIconKey{generation: d.Generation, platform: platform, key: key}
	r.iconMu.RLock()
	if name, ok := r.fileIcons[ck]; ok {
		r.iconMu.RUnlock()
		return name, nil
	}
	r.iconMu.RUnlock()

	name, err := d.Store.FileIcon(ctx, key, platform)
	if err != nil {
		return "", err
	}
	r.iconMu.Lock()
	for existing := range r.fileIcons {
		if existing.generation != d.Generation {
			delete(r.fileIcons, existing)
		}
	}
	if len(r.fileIcons) < 512 {
		r.fileIcons[ck] = name
	}
	r.iconMu.Unlock()
	return name, nil
}
func (r *Router) fileChips(ctx context.Context, d *library.Data, item storage.ListItem, limit int) ([]pages.FileChip, int) {
	files := historyFiles{id: item.ID, platform: item.Platform, paths: clipboard.FilePaths(item.DisplayContent), types: strings.Split(item.FileTypes, ",")}
	chips := make([]pages.FileChip, min(limit, len(files.paths)))
	for i := range chips {
		chip := files.entry(i)
		key := strings.ToLower(filepath.Ext(chip.Name))
		if chip.Directory {
			key = "directory"
		} else if key == "" {
			key = "file"
		}
		if _, err := r.fileIconName(ctx, d, item.Platform, key); err == nil {
			chip.IconURL = "/file-icon?platform=" + url.QueryEscape(item.Platform) + "&key=" + url.QueryEscape(key)
		}
		chips[i] = chip
	}
	return chips, len(files.paths) - len(chips)
}
func (r *Router) fileIcon(w http.ResponseWriter, q *http.Request) {
	v := q.URL.Query()
	platform, key := v.Get("platform"), v.Get("key")
	if (platform != "macos" && platform != "windows") || key == "" || len(key) > 255 || strings.ContainsAny(key, `/\`) {
		http.NotFound(w, q)
		return
	}
	r.servePNG(w, q, func(ctx context.Context, d *library.Data) (string, error) {
		name, err := r.fileIconName(ctx, d, platform, key)
		if err != nil {
			return "", err
		}
		if filepath.Base(name) != name || !filepath.IsLocal(name) || !strings.HasSuffix(name, ".png") {
			return "", sql.ErrNoRows
		}
		return filepath.Join(d.Layout.Resources(), "file-icons", name), nil
	})
}
func (r *Router) icon(w http.ResponseWriter, q *http.Request) {
	r.servePNG(w, q, func(ctx context.Context, d *library.Data) (string, error) {
		name, err := d.Store.ItemAppIcon(ctx, q.PathValue("id"), d.Settings.Snapshot().Clipboard.Sensitive.RedactSecrets)
		if err != nil {
			return "", err
		}
		if name == nil || filepath.Base(*name) != *name || !strings.HasSuffix(*name, ".png") {
			return "", sql.ErrNoRows
		}
		return filepath.Join(d.Layout.Resources(), "app-icons", *name), nil
	})
}
func (r *Router) servePNG(w http.ResponseWriter, q *http.Request, locate func(context.Context, *library.Data) (string, error)) {
	var path string
	err := r.session.Library.With(func(d *library.Data) error {
		var err error
		path, err = locate(q.Context(), d)
		return err
	})
	if err != nil {
		http.NotFound(w, q)
		return
	}
	if data, ok := r.pngs.get(path); ok {
		w.Header().Set("Content-Type", "image/png")
		http.ServeContent(w, q, "image.png", time.Time{}, bytes.NewReader(data))
		return
	}
	err = r.session.Library.With(func(d *library.Data) error {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		stat, err := f.Stat()
		if err != nil {
			return err
		}
		if !stat.Mode().IsRegular() {
			return fmt.Errorf("invalid local image")
		}
		if stat.Size() > 0 && stat.Size() <= int64(r.pngs.maxItem) {
			data, err := io.ReadAll(io.LimitReader(f, int64(r.pngs.maxItem)+1))
			if err != nil {
				return err
			}
			if len(data) <= r.pngs.maxItem {
				r.pngs.put(path, data)
			}
			w.Header().Set("Content-Type", "image/png")
			http.ServeContent(w, q, "image.png", time.Time{}, bytes.NewReader(data))
			return nil
		}
		w.Header().Set("Content-Type", "image/png")
		http.ServeContent(w, q, "image.png", stat.ModTime(), f)
		return nil
	})
	if err != nil {
		http.NotFound(w, q)
	}
}
