package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/linkpreview"
	"github.com/realli07kkk/vitropaste/internal/core/paths"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/storage"
)

func TestLinkWorkerEligibilityRetryAndCleanup(t *testing.T) {
	ctx := t.Context()
	layout, err := paths.Resolve(t.TempDir(), "dev")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(ctx, layout, "zh")
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	e := Engine{Library: lib}
	var plain, sensitive, fail linkJob
	err = lib.With(func(d *library.Data) error {
		if err := d.Settings.Update([]byte(`{"clipboard":{"content":{"fetchLinkMetadata":false}}}`)); err != nil {
			return err
		}
		for i, job := range []*linkJob{&plain, &sensitive, &fail} {
			entry, _ := clipboard.PrepareText(clipboard.TextPayload{Plain: []string{"https://example.org/", "https://example.org/concealed", "https://example.org/missing"}[i]}, clipboard.DefaultTextPolicy())
			entry.Sensitive = i == 1
			r, err := d.Store.Record(ctx, entry, storage.Origin{Platform: "macos"})
			if err != nil {
				return err
			}
			*job = linkJob{d.Generation, r.ID}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	fetch := func(ctx context.Context, url string) (linkpreview.Result, error) {
		count++
		if url == "https://example.org/missing" {
			return linkpreview.Result{}, errors.New("gone")
		}
		return linkpreview.Result{Title: "Example", Icon: []byte("sample")}, nil
	}
	if err = e.fetchLink(ctx, plain, fetch); err != nil || count != 0 {
		t.Fatal(err, count)
	}
	if err = lib.With(func(d *library.Data) error {
		return d.Settings.Update([]byte(`{"clipboard":{"content":{"fetchLinkMetadata":true},"sensitive":{"redactSecrets":false}}}`))
	}); err != nil {
		t.Fatal(err)
	}
	for _, job := range []linkJob{sensitive, {9, plain.id}, plain, plain, fail, fail} {
		if err := e.fetchLink(ctx, job, fetch); err != nil {
			t.Fatal(err)
		}
	}
	if count != 2 {
		t.Fatalf("fetch count %d", count)
	}
	var file string
	if err := lib.With(func(d *library.Data) error {
		icon, _, err := d.Store.LinkImageFiles(ctx, plain.id)
		if err != nil {
			return err
		}
		file = filepath.Join(layout.Resources(), "link-icons", icon)
		if _, err = os.Stat(file); err != nil {
			return err
		}
		_, err = d.Store.ClearHistory(ctx)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}
