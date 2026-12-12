package storage

import (
	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"path/filepath"
	"testing"
)

func TestImageDescriptionUpgradeSearchMerge(t *testing.T) {
	ctx := t.Context()
	src := filepath.Join(t.TempDir(), "old.db")
	v1Database(t, src)
	s := openTest(t, src)
	entry, _ := clipboard.PrepareFiles([]clipboard.File{{Path: "/a.jpg"}, {Path: "/b.png"}})
	result, err := s.Record(ctx, entry, Origin{Platform: "macos"})
	if err != nil {
		t.Fatal(err)
	}
	id := result.ID
	desc := ImageDescription{Index: 1, Hash: "hash", Text: "监控图 CPU", Model: "vision"}
	if err = s.TrackImage(ctx, id, 1, desc.Hash); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveDescription(ctx, id, desc); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	if err = PrepareStaged(ctx, src); err != nil {
		t.Fatal(err)
	}
	dst := openTest(t, filepath.Join(t.TempDir(), "new.db"))
	if got, err := dst.MergeStaged(ctx, src); err != nil || got.Imported != 2 {
		t.Fatal(got, err)
	}
	for _, keyword := range []string{"cpu", "监控"} {
		page, err := dst.Window(ctx, ListQuery{Keyword: keyword, Limit: 10, Tab: "files"})
		if err != nil || page.Total != 1 || page.Items[0].ID != id {
			t.Fatal(page, err)
		}
	}
	desc.Text = "本机保留"
	if err = dst.SaveDescription(ctx, id, desc); err != nil {
		t.Fatal(err)
	}
	if result, err := dst.MergeStaged(ctx, src); err != nil || result.Imported != 0 {
		t.Fatal(result, err)
	}
	got, err := dst.Descriptions(ctx, id)
	if err != nil || len(got[id]) != 1 || got[id][0] != desc {
		t.Fatal(got, err)
	}
	if err = dst.TrackImage(ctx, id, 1, "changed"); err != nil {
		t.Fatal(err)
	}
	if err = dst.SaveDescription(ctx, id, desc); err == nil {
		t.Fatal("stale description saved")
	}
	if got, err = dst.Descriptions(ctx, id); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	if _, err = dst.DeleteItem(ctx, id); err != nil {
		t.Fatal(err)
	}
	if keys, err := dst.ImageCacheKeys(ctx); err != nil || len(keys) != 0 {
		t.Fatal(keys, err)
	}
}
