package ui

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/storage"
	"github.com/realli07kkk/vitropaste/internal/ui/pages"
)

// enrichCard 只生成展示用的派生值，复制、搜索与拖动仍然使用记录原文。
func enrichCard(c *pages.Card, s pages.Screen, i storage.ListItem, group string) {
	if i.Sensitive && s.Config.Clipboard.Sensitive.RedactSecrets {
		c.Summary = s.T("敏感内容已遮盖", "Sensitive content hidden")
		return
	}
	if i.Note != nil {
		c.Note = *i.Note
	}
	var meta []string
	switch i.Kind {
	case "image":
		c.Image = "/image/" + i.ID + "?thumbnail=1"
		c.Title = "PNG"
		if i.Width != nil && i.Height != nil && *i.Width > 0 && *i.Height > 0 {
			w, h := *i.Width, *i.Height
			c.Title = fmt.Sprintf("%d × %d · PNG", w, h)
			switch {
			case w > h:
				c.Subtitle = s.T("横向", "Landscape")
			case w < h:
				c.Subtitle = s.T("纵向", "Portrait")
			default:
				c.Subtitle = s.T("正方形", "Square")
			}
		}
		if i.Size != nil && *i.Size >= 0 {
			c.Title += " · " + byteSize(*i.Size)
		}
	case "files":
		paths := strings.Split(i.DisplayContent, "\n")
		c.Context = fmt.Sprintf(s.T("共 %d 项", "%d items"), len(paths))
		if dir := commonDirectory(paths, i.Platform == "windows"); dir != "" {
			c.Context += " · " + compactDirectory(dir)
		}
	case "text":
		if i.Summary != nil {
			c.Summary = *i.Summary
		}
		plain := strings.TrimSpace(i.SemanticText)
		if plain == "" && i.TextCharacters <= 256 {
			plain = strings.TrimSpace(c.Summary)
		}
		c.SubKind = clipboard.SemanticKind(i.SubKind, plain)
		if i.SubKind == "html" || i.SubKind == "rtf" {
			meta = append(meta, strings.ToUpper(i.SubKind))
		}
		if i.TextLines > 1 {
			meta = append(meta, fmt.Sprintf(s.T("%d 行", "%d lines"), i.TextLines))
		}
		if i.TextCharacters >= 80 || i.TextLines > 1 {
			meta = append(meta, fmt.Sprintf(s.T("%d 字", "%d chars"), i.TextCharacters))
		}
		switch c.SubKind {
		case "url":
			c.Title, c.Subtitle = linkLabel(plain)
		case "email":
			c.Title = plain
		case "path":
			if plain != "" {
				name, dir := splitPath(plain, i.Platform == "windows")
				c.Title, c.Subtitle = name, compactDirectory(dir)
				c.Context = strings.TrimPrefix(strings.ToUpper(path.Ext(c.Title)), ".")
			}
		case "color":
			if clipboard.DetectTextKind(plain) == "color" {
				c.Color = plain
			}
		default:
			c.Context, c.Monospace = structuredText(s, plain)
		}
	}
	if i.UseCount > 1 {
		meta = append(meta, "×"+strconv.FormatInt(i.UseCount, 10))
	}
	if group == "" && i.GroupID != nil {
		for _, g := range s.Groups {
			if g.ID == *i.GroupID {
				meta = append(meta, g.Name)
				break
			}
		}
	}
	c.DetailMeta = strings.Join(meta, " · ")
}

func byteSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KiB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// 按记录来源解析路径。导入 Windows 备份时仍然认识盘符和 UNC 共享根目录。
func splitPath(v string, windows bool) (name, dir string) {
	root := ""
	if windows {
		v = strings.ReplaceAll(v, `\`, "/")
		switch {
		case strings.HasPrefix(v, "//"):
			parts := strings.SplitN(strings.TrimLeft(v, "/"), "/", 3)
			root = "//" + parts[0]
			if len(parts) > 1 {
				root += "/" + parts[1]
			}
		case len(v) >= 3 && v[1:3] == ":/":
			root = v[:3]
		}
	}
	if root == "" && strings.HasPrefix(v, "/") {
		root = "/"
	}
	tail := strings.Trim(strings.TrimPrefix(v, root), "/")
	if tail == "" {
		return root, ""
	}
	index := strings.LastIndex(tail, "/")
	if index < 0 {
		return tail, root
	}
	if root == "" {
		return tail[index+1:], tail[:index]
	}
	return tail[index+1:], strings.TrimRight(root, "/") + "/" + tail[:index]
}

func commonDirectory(paths []string, windows bool) string {
	_, common := splitPath(paths[0], windows)
	for _, v := range paths[1:] {
		_, dir := splitPath(v, windows)
		for common != "" {
			prefix, name := common, dir
			if windows {
				prefix, name = strings.ToLower(prefix), strings.ToLower(name)
			}
			if name == prefix || strings.HasPrefix(name, strings.TrimRight(prefix, "/")+"/") {
				break
			}
			_, common = splitPath(common, windows)
		}
	}
	return common
}

func compactDirectory(dir string) string {
	if home, err := os.UserHomeDir(); err == nil {
		home = strings.ReplaceAll(home, `\`, "/")
		if dir == home || strings.HasPrefix(dir, home+"/") {
			return "~" + strings.TrimPrefix(dir, home)
		}
	}
	return dir
}

func linkLabel(raw string) (string, string) {
	if strings.HasPrefix(strings.ToLower(raw), "www.") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", ""
	}
	u.User = nil
	query := u.Query()
	for key := range query {
		if strings.HasPrefix(strings.ToLower(key), "utm_") || key == "fbclid" || key == "gclid" {
			query.Del(key)
		}
	}
	u.RawQuery = query.Encode()
	parts := strings.FieldsFunc(u.EscapedPath(), func(r rune) bool { return r == '/' })
	if len(parts) > 3 {
		parts = []string{parts[0], "…", parts[len(parts)-1]}
	}
	title := strings.Join(append([]string{u.Host}, parts...), " / ")
	return title, u.String()
}

func structuredText(s pages.Screen, v string) (string, bool) {
	if len(v) == 10 || len(v) == 13 {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && v[0] >= '1' && v[0] <= '9' {
			if len(v) == 10 {
				n *= 1000
			}
			return time.UnixMilli(n).Local().Format("2006-01-02 15:04:05 MST"), true
		}
	}
	if strings.HasPrefix(v, "{") {
		var object map[string]json.RawMessage
		if json.Unmarshal([]byte(v), &object) == nil {
			return fmt.Sprintf(s.T("JSON · %d 个键", "JSON · %d keys"), len(object)), true
		}
	}
	if strings.HasPrefix(v, "[") && json.Valid([]byte(v)) {
		return "JSON", true
	}
	if strings.HasPrefix(v, "eyJ") {
		if parts := strings.Split(v, "."); len(parts) == 3 && parts[2] != "" {
			header, err := base64.RawURLEncoding.DecodeString(parts[0])
			var jwt struct{ Alg string }
			if err == nil && json.Unmarshal(header, &jwt) == nil && jwt.Alg != "" {
				return "JWT", true
			}
		}
	}
	if schedule := cronLabel(v, s); schedule != "" {
		return schedule, true
	}
	for _, prefix := range []string{"git ", "go ", "npm ", "curl ", "docker ", "$ ", "#!", "func ", "const ", "SELECT "} {
		if strings.HasPrefix(v, prefix) {
			return "", true
		}
	}
	return "", false
}

// 按标准五字段 Cron 识别；为常见调度提供简明释义。
func cronLabel(v string, s pages.Screen) string {
	f := strings.Fields(v)
	if len(f) != 5 {
		return ""
	}
	fields := []struct {
		min, max int
		names    string
	}{{0, 59, ""}, {0, 23, ""}, {1, 31, ""}, {1, 12, "JAN FEB MAR APR MAY JUN JUL AUG SEP OCT NOV DEC"}, {0, 7, "SUN MON TUE WED THU FRI SAT"}}
	for i, bounds := range fields {
		if !validCronField(f[i], bounds.min, bounds.max, bounds.names) {
			return ""
		}
	}
	if f[2] != "*" || f[3] != "*" {
		return "Cron"
	}
	if f[1] == "*" && f[4] == "*" {
		if f[0] == "*" {
			return s.T("Cron · 每分钟", "Cron · Every minute")
		}
		if step, ok := strings.CutPrefix(f[0], "*/"); ok {
			if n, err := strconv.Atoi(step); err == nil && n >= 1 && n <= 59 {
				return fmt.Sprintf(s.T("Cron · 每 %d 分钟", "Cron · Every %d minutes"), n)
			}
		}
	}
	minute, minErr := strconv.Atoi(f[0])
	hour, hourErr := strconv.Atoi(f[1])
	if minErr == nil && hourErr == nil {
		switch strings.ToUpper(f[4]) {
		case "*":
			return fmt.Sprintf(s.T("Cron · 每天 %02d:%02d", "Cron · Daily at %02d:%02d"), hour, minute)
		case "1-5", "MON-FRI":
			return fmt.Sprintf(s.T("Cron · 工作日 %02d:%02d", "Cron · Weekdays at %02d:%02d"), hour, minute)
		}
	}
	return "Cron"
}

func validCronField(field string, min, max int, names string) bool {
	value := func(s string) (int, bool) {
		for i, name := range strings.Fields(names) {
			if strings.EqualFold(name, s) {
				return min + i, true
			}
		}
		n, err := strconv.Atoi(s)
		return n, s != "" && s[0] >= '0' && s[0] <= '9' && err == nil && n >= min && n <= max
	}
	for part := range strings.SplitSeq(field, ",") {
		base, step, stepped := strings.Cut(part, "/")
		if stepped {
			n, err := strconv.ParseUint(step, 10, 32)
			if err != nil || n == 0 || n > uint64(max-min+1) {
				return false
			}
		}
		if base == "*" {
			continue
		}
		start, end, ranged := strings.Cut(base, "-")
		lo, ok := value(start)
		if !ok {
			return false
		}
		if ranged {
			if hi, ok := value(end); !ok || lo > hi {
				return false
			}
		}
	}
	return true
}
