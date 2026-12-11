package desktop

import (
	"bytes"
	"context"
	"errors"
	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/paths"
	"github.com/realli07kkk/vitropaste/internal/core/settings"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/platform"
	"github.com/realli07kkk/vitropaste/internal/storage"
	"image"
	"image/png"
	"os"
	"testing"
)

type fakeBoard struct {
	p           platform.Payload
	origin      storage.Origin
	seq         uint64
	fail, reads int
}

func (b *fakeBoard) Sequence() uint64 { return b.seq }
func (b *fakeBoard) Read(settings.Capture) (platform.Payload, error) {
	b.reads++
	if b.fail > 0 {
		b.fail--
		return platform.Payload{}, errors.New("busy")
	}
	return b.p, nil
}
func (b *fakeBoard) Write(p platform.Payload) error { b.p = p; b.seq++; return nil }
func (b *fakeBoard) Foreground() storage.Origin     { return b.origin }
func TestCapturePipeline(t *testing.T) {
	ctx := context.Background()
	l, err := paths.Resolve(t.TempDir(), "dev")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(ctx, l, "zh")
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	e := Engine{Library: lib}
	b := &fakeBoard{origin: storage.Origin{Platform: "macos", App: &storage.SourceApp{ID: "excluded", Name: "sample"}}}
	err = lib.With(func(d *library.Data) error {
		return d.Settings.Update([]byte(`{"clipboard":{"filters":{"excludedAppIds":["excluded"]}}}`))
	})
	if err != nil {
		t.Fatal(err)
	}
	e.Capture(ctx, b)
	if b.reads != 0 {
		t.Fatal("read excluded source")
	}
	b.origin.App = nil
	b.fail = 3
	b.p = platform.Payload{Kind: clipboard.Text, Text: clipboard.TextPayload{Plain: "    会议\n    纪要\n", RTF: "{\\rtf1 sample}"}}
	r, err := e.Capture(ctx, b)
	if err != nil || r.ID == "" || b.reads != 4 {
		t.Fatal(r, err, b.reads)
	}
	if err = e.Write(ctx, b, r.ID, true); err != nil || b.p.Text.RTF != "" || b.p.Text.Plain != "    会议\n    纪要\n" {
		t.Fatal(b.p, err)
	}
	if duplicate, err := e.Capture(ctx, b); err != nil || duplicate.ID != "" {
		t.Fatal(duplicate, err)
	}
	e.Pause(true)
	prior := b.reads
	e.Capture(ctx, b)
	if b.reads != prior {
		t.Fatal("paused read")
	}
	e.Pause(false)
	var data bytes.Buffer
	png.Encode(&data, image.NewNRGBA(image.Rect(0, 0, 620, 30)))
	b.p = platform.Payload{Kind: clipboard.Image, PNG: data.Bytes()}
	r, err = e.Capture(ctx, b)
	if err != nil || r.ID == "" {
		t.Fatal(r, err)
	}
	p, err := e.DragPayload(ctx, r.ID)
	if err != nil || len(p.Files) != 1 {
		t.Fatal(p, err)
	}
	raw, err := os.ReadFile(p.Files[0].Path)
	if err != nil || !bytes.Equal(raw, data.Bytes()) {
		t.Fatal(err)
	}
	err = lib.With(func(d *library.Data) error {
		item, err := d.Store.Item(ctx, r.ID)
		if err != nil {
			return err
		}
		thumb, err := clipboard.Thumbnail(d.Layout.Resources(), item.Content)
		if err != nil {
			return err
		}
		f, err := os.Open(thumb)
		if err != nil {
			return err
		}
		defer f.Close()
		cfg, err := png.DecodeConfig(f)
		if err != nil || cfg.Width != 300 {
			t.Fatal(cfg, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
