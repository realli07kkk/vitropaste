package desktop

import (
	"context"
	"errors"
	"github.com/realli07kkk/vitropaste/internal/atomicfile"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/library"
)

// ExternalTarget 由明确的记录动作解析 URL 或要在文件管理器中定位的本地路径。
func (s *Session) ExternalTarget(ctx context.Context, id, action string) (target string, err error) {
	err = s.Library.With(func(d *library.Data) error {
		item, err := d.Store.Item(ctx, id)
		if err != nil {
			return err
		}
		plain := item.Content
		if item.SearchText != nil {
			plain = *item.SearchText
		}
		plain = strings.TrimSpace(plain)
		kind := item.SubKind
		if item.Kind == clipboard.Text {
			kind = clipboard.SemanticKind(kind, plain)
		}
		switch action {
		case "openLink":
			if kind != "url" {
				break
			}
			target = plain
			if strings.HasPrefix(strings.ToLower(target), "www.") {
				target = "https://" + target
			}
			u, err := url.Parse(target)
			if err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http" || u.Scheme == "ftp") {
				return nil
			}
		case "sendEmail":
			if kind == "email" && !strings.ContainsAny(plain, "\r\n?#") {
				target = "mailto:" + plain
				return nil
			}
		case "reveal":
			switch {
			case item.Kind == clipboard.Image:
				target, err = clipboard.ImagePath(d.Layout.Resources(), item.Content, false)
				return err
			case item.Kind == clipboard.Files:
				target, _, _ = strings.Cut(item.Content, "\n")
			case kind == "path":
				target = plain
			}
			if filepath.IsAbs(target) {
				return nil
			}
		}
		return errors.New("action is unavailable for this record")
	})
	return target, err
}

func (s *Session) SaveImage(ctx context.Context, id, destination string) error {
	if filepath.Ext(destination) == "" {
		destination += ".png"
	}
	if !strings.EqualFold(filepath.Ext(destination), ".png") {
		return errors.New("use a .png destination")
	}
	return s.Library.With(func(d *library.Data) error {
		item, err := d.Store.Item(ctx, id)
		if err != nil {
			return err
		}
		if item.Kind != clipboard.Image {
			return errors.New("not an image")
		}
		src, err := clipboard.ImagePath(d.Layout.Resources(), item.Content, false)
		if err != nil {
			return err
		}
		f, err := os.Open(src)
		if err != nil {
			return err
		}
		defer f.Close()
		return atomicfile.Write(destination, func(w io.Writer) error { _, err := io.Copy(w, f); return err })
	})
}
