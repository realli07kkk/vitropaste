package desktop

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/paths"
	"github.com/realli07kkk/vitropaste/internal/core/vision"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/realli07kkk/vitropaste/internal/storage"
)

func encodeMarkupPNG(t *testing.T, im image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestMarkupWrite(t *testing.T) {
	ctx := t.Context()
	l, err := paths.Resolve(t.TempDir(), "dev")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(ctx, l, "zh")
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	cfg := vision.Load(l.Anchor)
	cfg.Enabled, cfg.Key = true, "test"
	if err = cfg.Save(l.Anchor); err != nil {
		t.Fatal(err)
	}
	e := Engine{Library: lib, playCopySound: func() {}}
	src := image.NewNRGBA(image.Rect(0, 0, 32, 16))
	src.SetNRGBA(4, 4, color.NRGBA{G: 220, A: 255})
	src.SetNRGBA(25, 7, color.NRGBA{B: 255, A: 255})
	src.SetNRGBA(30, 15, color.NRGBA{R: 240, A: 100})
	raw := encodeMarkupPNG(t, src)
	name := clipboard.PNGName(raw)
	layer := image.NewNRGBA(src.Bounds())
	layer.SetNRGBA(25, 7, color.NRGBA{R: 255, A: 128})
	b := &fakeBoard{seq: 12, origin: storage.Origin{Platform: "macos"}}
	m := shell.Message{Action: "paste", Mode: "annotated", Plain: true, Markup: &shell.ImageMarkup{
		Layer:   base64.StdEncoding.EncodeToString(encodeMarkupPNG(t, layer)),
		Mosaics: []image.Rectangle{image.Rect(1, 2, 7, 7)},
	}}
	if err = lib.With(func(d *library.Data) error {
		entry, err := clipboard.StorePNG(l.Resources(), raw)
		if err != nil {
			return err
		}
		r, err := d.Store.Record(ctx, entry, b.origin)
		if err != nil {
			return err
		}
		m.ID = r.ID
		m.Markup.Source = MarkupSource(d.Generation, name)
		hash := name[:64]
		if err = d.Store.TrackImage(ctx, r.ID, 0, hash); err != nil {
			return err
		}
		return d.Store.SaveDescription(ctx, r.ID, storage.ImageDescription{Hash: hash, Text: "原图描述"})
	}); err != nil {
		t.Fatal(err)
	}
	// 无效的图层或失效的历史库不能退化为粘贴原图。
	for _, bad := range []*shell.ImageMarkup{
		nil, {Source: "other", Layer: m.Markup.Layer}, {Source: m.Markup.Source, Layer: "invalid"},
		{Source: m.Markup.Source}, {Source: "other", Original: true},
		{Source: m.Markup.Source, Original: true, Layer: m.Markup.Layer},
		{Source: m.Markup.Source, Original: true, Mosaics: m.Markup.Mosaics},
	} {
		wrong := m
		wrong.Markup = bad
		if _, err = e.WriteAction(ctx, b, wrong); err == nil || b.seq != 12 {
			t.Fatal("stale or invalid edit was published", err)
		}
	}
	for _, action := range []string{"paste", "copy"} {
		restored, err := e.PrepareWrite(ctx, shell.Message{Action: action, ID: m.ID, Mode: "annotated",
			Markup: &shell.ImageMarkup{Source: m.Markup.Source, Original: true}})
		if err != nil || restored.next != nil || restored.Payload.Kind != clipboard.Image ||
			restored.Payload.Text != (clipboard.TextPayload{}) || !bytes.Equal(restored.Payload.PNG, raw) {
			t.Fatal("restore must write only the exact original PNG", action, err)
		}
		m.Action = action
		m.Plain = action == "copy"
		caption, err := e.WriteAction(ctx, b, m)
		if err != nil || caption != nil || b.p.Kind != clipboard.Image || b.p.Text != (clipboard.TextPayload{}) {
			t.Fatal("incorrect image payload", err, caption, b.p.Text)
		}
		got, err := png.Decode(bytes.NewReader(b.p.PNG))
		if err != nil || got.Bounds() != src.Bounds() {
			t.Fatal("image dimensions", err)
		}
		for pt, want := range map[image.Point]color.NRGBA{
			{1, 2}: {G: 220, A: 255}, {0, 2}: {}, {7, 7}: {},
			{25, 7}: {R: 128, B: 127, A: 255}, {30, 15}: {R: 240, A: 100},
		} {
			if c := color.NRGBAModel.Convert(got.At(pt.X, pt.Y)); c != want {
				t.Errorf("at %v got %v, want %v", pt, c, want)
			}
		}
		if seen, err := e.Capture(ctx, b); err != nil || seen.ID != "" {
			t.Fatal("recaptured edited image", err, seen)
		}
	}
	if err = lib.With(func(d *library.Data) error {
		i, err := d.Store.Item(ctx, m.ID)
		// 初次入库记一次，粘贴和复制各记一次。
		if err != nil || i.Content != name || i.UseCount != 3 {
			t.Fatal("changed original", i, err)
		}
		path, _ := clipboard.ImagePath(l.Resources(), name, false)
		saved, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(saved, raw) {
			t.Fatal("modified original file", err)
		}
		out, _ := clipboard.ImagePath(l.Resources(), clipboard.PNGName(b.p.PNG), false)
		if _, err = os.Stat(out); !os.IsNotExist(err) {
			t.Fatal("output was persisted")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	plain, err := e.PrepareWrite(ctx, shell.Message{Action: "paste", ID: m.ID})
	if err != nil || !bytes.Equal(plain.Payload.PNG, raw) || plain.next == nil {
		t.Fatal("regular paste lost its original or description", err)
	}
	// 外部应用再次复制成品应正常入库。
	cfg.Enabled = false
	if err := cfg.Save(l.Anchor); err != nil {
		t.Fatal(err)
	}
	b.seq++
	if r, err := e.Capture(ctx, b); err != nil || r.ID == "" || r.ID == m.ID {
		t.Fatal("external copy lost", r, err)
	}
}

func TestMarkupBounds(t *testing.T) {
	src := encodeMarkupPNG(t, image.NewNRGBA(image.Rect(0, 0, 16, 16)))
	small := encodeMarkupPNG(t, image.NewNRGBA(image.Rect(0, 0, 16, 15)))
	for _, bad := range []shell.ImageMarkup{
		{Layer: base64.StdEncoding.EncodeToString(small)},
		{Layer: base64.StdEncoding.EncodeToString(src), Mosaics: []image.Rectangle{image.Rect(-1, 0, 5, 6)}},
		{Layer: base64.StdEncoding.EncodeToString(src), Mosaics: []image.Rectangle{image.Rect(0, 0, 0, 0)}},
	} {
		if out, err := composeMarkup(t.Context(), src, &bad); err == nil || out != nil {
			t.Fatal("accepted invalid edit")
		}
	}
}
