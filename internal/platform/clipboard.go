// Package platform defines the formats exchanged with native clipboards.
package platform

import (
	"strings"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/settings"
	"github.com/realli07kkk/vitropaste/internal/storage"
)

type Payload struct {
	Concealed bool
	Kind      clipboard.Kind
	Text      clipboard.TextPayload
	Files     []clipboard.File
	PNG       []byte
}
type Board interface {
	Sequence() uint64
	Read(settings.Capture) (Payload, error)
	Write(Payload) error
	Foreground() storage.Origin
}

// Formats is scoped to one native clipboard read; nil data denotes an unavailable format.
type Formats interface {
	Text(format string, limit uint64) (string, error)
	Files() ([]clipboard.File, error)
	Image(limit uint64) ([]byte, error)
}

func Select(c settings.Capture, f Formats) (Payload, error) {
	var text clipboard.TextPayload
	var readPlain bool
	for _, kind := range c.OrderedKinds() {
		switch kind {
		case "files":
			if !c.Files {
				continue
			}
			files, err := f.Files()
			if err != nil {
				return Payload{}, err
			}
			if len(files) > 0 {
				return Payload{Kind: clipboard.Files, Files: files}, nil
			}
		case "image":
			if !c.Image {
				continue
			}
			png, err := f.Image(uint64(c.MaxImageMB) << 20)
			if err != nil {
				return Payload{}, err
			}
			if len(png) > 0 {
				return Payload{Kind: clipboard.Image, PNG: png}, nil
			}
		case "text", "html", "rtf":
			if (kind == "text" && !c.Text) || (kind == "html" && !c.HTML) || (kind == "rtf" && !c.RTF) {
				continue
			}
			if !readPlain {
				var err error
				text.Plain, err = f.Text("text", uint64(c.MaxTextMB)<<20)
				if err != nil {
					return Payload{}, err
				}
				readPlain = true
			}
			if strings.TrimSpace(text.Plain) == "" {
				continue
			}
			if kind != "text" {
				v, err := f.Text(kind, uint64(c.MaxTextMB)<<20)
				if err != nil {
					return Payload{}, err
				}
				if strings.TrimSpace(v) == "" {
					continue
				}
				if kind == "html" {
					text.HTML = v
				} else {
					text.RTF = v
				}
			}
			return Payload{Kind: clipboard.Text, Text: text}, nil
		}
	}
	return Payload{}, nil
}
