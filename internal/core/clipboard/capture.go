// Package clipboard 将平台读取的剪贴板表示转换为可入库的记录。
package clipboard

import (
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/zeebo/blake3"
)

type Kind string

const (
	Text  Kind = "text"
	Image Kind = "image"
	Files Kind = "files"
)

// Entry 保存源表示；SearchText 单独承载可检索的纯文本。
type Entry struct {
	Kind                           Kind
	SubKind                        string
	Content                        string
	SearchText, Summary, FileTypes *string
	Size, Width, Height            *int64
	Sensitive                      bool
}

func Fingerprint(kind Kind, content string) string {
	h := blake3.New()
	h.WriteString(string(kind))
	h.WriteString(":")
	h.WriteString(content)
	return hex.EncodeToString(h.Sum(nil))
}

type TextFormat string

const (
	PlainText TextFormat = "text"
	HTML      TextFormat = "html"
	RTF       TextFormat = "rtf"
)

type TextPayload struct{ Plain, HTML, RTF string }
type TextPolicy struct {
	// 只列出启用的表示，优先级由前到后。
	Order          []TextFormat
	MaxBytes       uint64
	CollectSecrets bool
}

func DefaultTextPolicy() TextPolicy {
	return TextPolicy{Order: []TextFormat{HTML, RTF, PlainText}, MaxBytes: 4 << 20, CollectSecrets: true}
}

// PrepareText 以系统提供的纯文本建立摘要和索引，完整保留选中的富文本源。
func PrepareText(payload TextPayload, policy TextPolicy) (Entry, bool) {
	plain := strings.TrimSpace(payload.Plain)
	if plain == "" || policy.MaxBytes > 0 && uint64(len(payload.Plain)) > policy.MaxBytes {
		return Entry{}, false
	}
	for _, format := range policy.Order {
		var content, subKind string
		switch format {
		case HTML:
			content, subKind = payload.HTML, string(HTML)
		case RTF:
			content, subKind = payload.RTF, string(RTF)
		case PlainText:
			content = payload.Plain
		default:
			continue
		}
		if strings.TrimSpace(content) == "" {
			continue
		}
		if policy.MaxBytes > 0 && uint64(len(content)) > policy.MaxBytes {
			return Entry{}, false
		}
		sensitive := ContainsSecret(plain)
		if sensitive && !policy.CollectSecrets {
			return Entry{}, false
		}
		if format == PlainText {
			subKind = DetectTextKind(plain)
		}
		summary := plain
		n := 0
		for offset := range plain {
			if n == 256 {
				summary = plain[:offset]
				break
			}
			n++
		}
		size := int64(len(content))
		return Entry{Kind: Text, Content: content, SubKind: subKind, SearchText: &payload.Plain, Summary: &summary, Size: &size, Sensitive: sensitive}, true
	}
	return Entry{}, false
}

type File struct {
	Path      string
	Directory bool
}

// 常规文件继续沿用旧版换行分隔，文件名本身含换行时才使用带版本的数组。
const fileListPrefix = "vitropaste-files-v1:"

func FilePaths(content string) []string {
	if encoded, ok := strings.CutPrefix(content, fileListPrefix); ok {
		var paths []string
		if json.Unmarshal([]byte(encoded), &paths) == nil && len(paths) > 0 {
			return paths
		}
	}
	return strings.Split(content, "\n")
}

func PrepareFiles(files []File) (Entry, bool) {
	if len(files) == 0 {
		return Entry{}, false
	}
	var paths, names, kinds []string
	encode := false
	for _, f := range files {
		if strings.TrimSpace(f.Path) == "" {
			return Entry{}, false
		}
		encode = encode || strings.ContainsAny(f.Path, "\r\n") || strings.HasPrefix(f.Path, fileListPrefix)
		paths = append(paths, f.Path)
		names = append(names, filepath.Base(f.Path))
		kind := "f"
		if f.Directory {
			kind = "d"
		}
		kinds = append(kinds, kind)
	}
	text, types := strings.Join(names, "\n"), strings.Join(kinds, ",")
	content := strings.Join(paths, "\n")
	if encode {
		data, _ := json.Marshal(paths)
		content = fileListPrefix + string(data)
	}
	return Entry{Kind: Files, Content: content, SearchText: &text, FileTypes: &types}, true
}
