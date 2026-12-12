package desktop

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"testing"

	"github.com/realli07kkk/vitropaste/internal/core/paths"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/plugins"
	"github.com/realli07kkk/vitropaste/internal/storage"
)

func TestPluginImageHistoryPolicy(t *testing.T) {
	layout, err := paths.Resolve(t.TempDir(), "dev")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(t.Context(), layout, "zh")
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	plays := 0
	e := Engine{Library: lib, playCopySound: func() { plays++ }}
	b := &fakeBoard{origin: storage.Origin{Platform: "macos"}}
	var raw bytes.Buffer
	if err := png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 3, 3))); err != nil {
		t.Fatal(err)
	}
	result := plugins.Result{PNG: raw.Bytes(), SourceID: "sample.editor", SourceName: "Sample Editor"}
	for _, tc := range []struct {
		name, patch    string
		paused, record bool
		wantPlays      int
	}{
		{"pause", "{}", true, false, 1},
		{"image-disabled", `{"clipboard":{"capture":{"image":false}}}`, false, false, 1},
		{"source-excluded", `{"clipboard":{"capture":{"image":true},"filters":{"excludedAppIds":["sample.editor"]}}}`, false, false, 1},
		{"record", `{"clipboard":{"filters":{"excludedAppIds":[]}}}`, false, true, 1},
		{"muted", `{"clipboard":{"feedback":{"copySound":false}}}`, false, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := lib.With(func(d *library.Data) error { return d.Settings.Update([]byte(tc.patch)) }); err != nil {
				t.Fatal(err)
			}
			e.Pause(tc.paused)
			before := plays
			saved, copied, err := e.publishPluginImage(b, result)
			if err != nil || saved != tc.record || !copied || !bytes.Equal(b.p.PNG, result.PNG) {
				t.Fatal(saved, copied, err)
			}
			e.Pause(false)
			if evt, err := e.Capture(t.Context(), b); err != nil || evt.ID != "" {
				t.Fatal("captured own write", evt, err)
			}
			if got := plays - before; got != tc.wantPlays {
				t.Fatalf("copy sound played %d times, want %d", got, tc.wantPlays)
			}
			err = lib.With(func(d *library.Data) error {
				page, err := d.Store.Window(t.Context(), storage.ListQuery{Limit: 10})
				if err != nil {
					return err
				}
				if tc.record {
					if page.Total != 1 || page.Items[0].AppName == nil || *page.Items[0].AppName != result.SourceName {
						t.Fatal(page)
					}
				} else if page.Total != 0 {
					t.Fatal(page.Total)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
	before := plays
	b.seq++
	if r, err := e.Capture(t.Context(), b); err != nil || r.ID == "" {
		t.Fatal("suppressed a later independent copy", r, err)
	}
	if plays != before {
		t.Fatal("muted capture played a sound")
	}
	if err := lib.With(func(d *library.Data) error {
		return d.Settings.Update([]byte(`{"clipboard":{"feedback":{"copySound":true}}}`))
	}); err != nil {
		t.Fatal(err)
	}
	b.writeErr = errors.New("clipboard unavailable")
	if saved, copied, err := e.publishPluginImage(b, result); err == nil || saved || copied || plays != before {
		t.Fatal("failed clipboard write", saved, copied, err, plays)
	}
}
