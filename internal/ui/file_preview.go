package ui

import (
	"bytes"
	"database/sql"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/platform/fileimage"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/realli07kkk/vitropaste/internal/storage"
	"github.com/realli07kkk/vitropaste/internal/ui/pages"
)

type historyFiles struct {
	id, platform string
	paths, types []string
}

func itemFiles(item storage.Item) historyFiles {
	files := historyFiles{id: item.ID, platform: item.Platform, paths: clipboard.FilePaths(item.Content)}
	if item.FileTypes != nil {
		files.types = strings.Split(*item.FileTypes, ",")
	}
	return files
}

// 文件序号与记录中的顺序一致，列表折叠或混入目录都不会改变预览目标。
func (files historyFiles) entry(i int) pages.FileChip {
	if i < 0 || i >= len(files.paths) {
		return pages.FileChip{}
	}
	f := pages.FileChip{Path: files.paths[i], Directory: i < len(files.types) && files.types[i] == "d"}
	f.Name, _ = splitPath(f.Path, files.platform == "windows")
	if !f.Directory && (files.platform == "windows") == (runtime.GOOS == "windows") && clipboard.ImageFileCandidate(f.Path) {
		f.Image = shell.FileImagePath + files.id + "/" + strconv.Itoa(i)
	}
	return f
}

func (files historyFiles) preview(reveal bool) []pages.FileChip {
	entries := make([]pages.FileChip, len(files.paths))
	for i := range entries {
		entries[i] = files.entry(i)
		if reveal && entries[i].Image != "" {
			entries[i].Image += "?reveal=1"
		}
	}
	return entries
}

// 只从记录 ID 和文件序号定位，WebView 不能指定本地路径。
func (r *Router) fileImage(w http.ResponseWriter, q *http.Request) {
	index, err := strconv.Atoi(q.PathValue("index"))
	if err != nil || index < 0 {
		http.NotFound(w, q)
		return
	}
	var path string
	var maxBytes int64
	var generation uint64
	var describedHash string
	lookup := func(d *library.Data) error {
		i, err := d.Store.Item(q.Context(), q.PathValue("id"))
		if err != nil || i.Kind != clipboard.Files {
			return sql.ErrNoRows
		}
		cfg := d.Settings.Snapshot().Clipboard
		if i.Sensitive && cfg.Sensitive.RedactSecrets && !(q.URL.Query().Get("reveal") == "1" && r.session.Selected() == i.ID) {
			return sql.ErrNoRows
		}
		file := itemFiles(i).entry(index)
		if file.Image == "" {
			return sql.ErrNoRows
		}
		if path != "" && (path != file.Path || generation != d.Generation) {
			return sql.ErrNoRows
		}
		if path == "" && !i.Sensitive {
			describedHash = d.Store.FileDescriptionHash(q.Context(), i.ID, index)
		}
		path, generation = file.Path, d.Generation
		maxBytes = int64(cfg.Capture.MaxImageMB) << 20
		return nil
	}
	if r.session.Library.With(lookup) != nil {
		http.NotFound(w, q)
		return
	}
	// 耗时解码不持有历史库锁，返回前再检查记录、遮盖偏好和当前选中项。
	data := fileimage.PNG(q.Context(), path, q.URL.Query().Get("thumbnail") == "1", maxBytes)
	if len(data) > 0 && describedHash != "" {
		r.session.CheckFileDescription(q.Context(), generation, q.PathValue("id"), index, describedHash)
	}
	if len(data) == 0 || r.session.Library.With(lookup) != nil {
		http.NotFound(w, q)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	http.ServeContent(w, q, "preview.png", time.Time{}, bytes.NewReader(data))
}

// 文件列表裁剪只影响显示，操作始终使用原始序号。
func (r *Router) imageAI(c *pages.Card, gen uint64, ready bool, descriptions []storage.ImageDescription) {
	texts := make(map[int]string, len(descriptions))
	for _, d := range descriptions {
		texts[d.Index] = d.Text
	}
	state := func(index int) pages.ImageAI {
		return pages.ImageAI{Index: index, Available: ready, Busy: r.session.VisionBusy(gen, c.ID, index), Text: texts[index]}
	}
	if c.Image != "" {
		c.AI = state(0)
	}
	for i, f := range c.Files {
		if f.Image == "" {
			continue
		}
		v := state(i)
		c.Files[i].AI = v
		if c.Image == "" {
			c.AI.Multiple = len(c.Files)+c.ExtraFiles > 1
			c.AI.Available = ready
			c.AI.Busy = c.AI.Busy || v.Busy
			if v.Text != "" {
				c.AI.Text = v.Text
			}
		}
	}
}
