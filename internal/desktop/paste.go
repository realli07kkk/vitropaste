package desktop

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/vision"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/platform"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/realli07kkk/vitropaste/internal/storage"
)

// Caption 仅在第一次定向粘贴成功后调度。原生剪贴板和按键事件均留在主线程。
type Caption struct {
	id, text        string
	generation, seq uint64
	due             time.Time
	board           platform.Board
	focused         func() bool
	paste           func() error
}

func (e *Engine) decoratePaste(ctx context.Context, d *library.Data, item storage.Item, m shell.Message, p *platform.Payload) (*Caption, error) {
	copyText := m.Action == "copy" && m.Mode == "description"
	if !copyText && (m.Action != "paste" || m.Plain || m.Mode == "original") {
		return nil, nil
	}
	values, err := d.Store.Descriptions(ctx, item.ID)
	if err != nil {
		return nil, err
	}
	desc := values[item.ID]
	if len(desc) == 0 && !copyText {
		return nil, nil
	}
	cfg := vision.Load(d.Layout.Anchor)
	if !copyText && !cfg.Enabled {
		return nil, nil
	}
	var texts []string
	for _, v := range desc {
		if copyText {
			if v.Index != m.Index {
				continue
			}
			// 只复制已保存的文字，无须重新读取原图或访问离线磁盘。
			*p = platform.Payload{Kind: clipboard.Text, Text: clipboard.TextPayload{Plain: v.Text}}
			return nil, nil
		}
		path, err := imagePath(d, item, v.Index)
		if err != nil {
			continue
		}
		if item.Kind == clipboard.Files {
			src := imageSource{path: path, maxBytes: int64(d.Settings.Snapshot().Clipboard.Capture.MaxImageMB) << 20}
			hash, err := src.hash()
			if err != nil || hash != v.Hash {
				e.prepareImages(d, item.ID, item.Entry)
				return nil, fmt.Errorf("%w，或在预览中选择「仅粘贴原内容」", errSource)
			}
		} else if clipboard.PNGName(p.PNG) != v.Hash+".png" {
			return nil, errSource
		}
		text := v.Text
		if len(p.Files) > 1 {
			text = fmt.Sprintf("%d. %s", v.Index+1, text)
		}
		texts = append(texts, text)
	}
	if copyText {
		return nil, errors.New("没有可复制的描述")
	}
	if len(texts) == 0 {
		return nil, nil
	}
	text := strings.Join(texts, "\n\n")
	if cfg.Paste == "rich" {
		if fragment := richImages(*p, text); fragment != "" {
			p.Text = clipboard.TextPayload{Plain: text, HTML: fragment}
			return nil, nil
		}
	}
	return &Caption{id: item.ID, text: text, generation: d.Generation}, nil
}

// HTML 只内嵌原始图片。混合文件、不可内嵌格式和过大图组沿用分步粘贴。
func richImages(p platform.Payload, text string) string {
	var b strings.Builder
	left := int64(32 << 20)
	add := func(data []byte) bool {
		left -= int64(len(data))
		if left < 0 {
			return false
		}
		mime := http.DetectContentType(data)
		switch mime {
		case "image/png", "image/jpeg", "image/gif", "image/webp":
		default:
			return false
		}
		b.WriteString(`<img src="data:` + mime + ";base64," + base64.StdEncoding.EncodeToString(data) + `"><br>`)
		return true
	}
	if p.Kind == clipboard.Image && !add(p.PNG) {
		return ""
	}
	for _, f := range p.Files {
		if !clipboard.ImageFileCandidate(f.Path) {
			return ""
		}
		info, err := os.Lstat(f.Path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > left {
			return ""
		}
		raw, err := os.ReadFile(f.Path)
		if err != nil || !add(raw) {
			return ""
		}
	}
	b.WriteString("<p>" + strings.ReplaceAll(html.EscapeString(text), "\n", "<br>") + "</p>")
	return b.String()
}

const CaptionDelay = 220 * time.Millisecond

func (s *Session) FinishCaption() { s.finishCaption(time.Now()) }

func (s *Session) ScheduleCaption(next *Caption, board platform.Board, focused func() bool, paste func() error) {
	if next == nil {
		return
	}
	next.due = time.Now().Add(CaptionDelay)
	next.board, next.focused, next.paste = board, focused, paste
	s.pendingCaption = next
}
func (s *Session) CancelCaption() { s.pendingCaption = nil }
func (s *Session) finishCaption(now time.Time) {
	c := s.pendingCaption
	if c == nil || now.Before(c.due) {
		return
	}
	s.pendingCaption = nil
	if now.Sub(c.due) > time.Second || c.board.Sequence() != c.seq || !c.focused() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.Library.With(func(d *library.Data) error {
		if d.Generation != c.generation {
			return nil
		}
		i, err := d.Store.Item(context.Background(), c.id)
		if err != nil || i.Sensitive {
			return nil
		}
		if c.board.Sequence() != c.seq || !c.focused() {
			return nil
		}
		if err = c.board.Write(platform.Payload{Kind: clipboard.Text, Text: clipboard.TextPayload{Plain: c.text}}); err != nil {
			return err
		}
		s.guard.SuppressWrite(c.board.Sequence(), clipboard.Text, c.text)
		if !c.focused() {
			return nil
		}
		return c.paste()
	})
	if err != nil {
		s.vision.mu.Lock()
		s.vision.events = append(s.vision.events, VisionEvent{Label: shell.Clipboard, Notice: "原内容已粘贴，描述粘贴失败，请单独复制描述"})
		s.vision.mu.Unlock()
	}
}
