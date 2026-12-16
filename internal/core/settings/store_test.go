package settings

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestDeletePolicy(t *testing.T) {
	c := Content{DeleteConfirm: true}
	if ok, _ := c.DeletePolicy(true, false, "all"); ok {
		t.Fatal("pinned unprotected")
	}
	if ok, _ := c.DeletePolicy(false, true, "favorite"); ok {
		t.Fatal("favorite unprotected")
	}
	c.DeleteFavoriteItems = true
	c.DeleteFavoriteItemsOnlyInFavoriteGroup = true
	if ok, _ := c.DeletePolicy(false, true, "all"); ok {
		t.Fatal("favorite outside group")
	}
	if ok, ask := c.DeletePolicy(false, true, "favorite"); !ok || !ask {
		t.Fatal(ok, ask)
	}
	c.DeleteConfirm = false
	c.DeletePinnedItems = true
	c.DeletePinnedConfirm = true
	if ok, ask := c.DeletePolicy(true, true, "favorite"); !ok || !ask {
		t.Fatal(ok, ask)
	}
	if ok, ask := c.DeletePolicy(false, false, "all"); !ok || ask {
		t.Fatal(ok, ask)
	}
}

func TestUpdateDefaultsAndSavedPreference(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s, err := Open(path, "zh")
	if err != nil {
		t.Fatal(err)
	}
	if u := s.Snapshot().Update; !u.AutoCheck || u.Frequency != "daily" || u.IncludeBeta || u.IncludeNightly {
		t.Fatalf("新安装应每天自动检查正式版，实际为 %+v", u)
	}
	if err := s.Update([]byte(`{"update":{"autoCheck":false,"frequency":"weekly"}}`)); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path, "zh")
	if err != nil {
		t.Fatal(err)
	}
	if u := reopened.Snapshot().Update; u.AutoCheck || u.Frequency != "weekly" {
		t.Fatalf("已有更新偏好被覆盖 %+v", u)
	}
}

func TestGlassPreferences(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"appearance":{"theme":"dark","language":"en-US"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path, "zh")
	if err != nil {
		t.Fatal(err)
	}
	if a := s.Snapshot().Appearance; a.GlassStyle != "regular" || a.RegularGlassTint != 20 || a.ClearGlassTint != 65 {
		t.Fatalf("旧配置未补齐默认样式 %+v", a)
	}
	for _, patch := range []string{
		`{"appearance":{"glassStyle":"clear","clearGlassTint":0}}`,
		`{"appearance":{"glassStyle":"regular","regularGlassTint":100}}`,
		`{"appearance":{"glassStyle":"frosted"}}`,
	} {
		if err := s.Update([]byte(patch)); err != nil {
			t.Fatal(err)
		}
	}
	want := s.JSON()
	for _, bad := range []string{`{"glassStyle":"unknown"}`, `{"regularGlassTint":101}`, `{"clearGlassTint":101}`, `{"clearGlassTint":-1}`} {
		if err := s.Update([]byte(`{"appearance":` + bad + `}`)); err == nil {
			t.Errorf("非法玻璃设置被接受 %s", bad)
		}
	}
	reopened, err := Open(path, "zh")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(want, reopened.JSON()) {
		t.Fatal("非法设置覆盖了已保存的外观")
	}
	if a := reopened.Snapshot().Appearance; a.Theme != "dark" || a.Language != "en-US" || a.GlassStyle != "frosted" || a.RegularGlassTint != 100 || a.ClearGlassTint != 0 {
		t.Fatalf("切换样式后未保留偏好 %+v", a)
	}
}

func TestUpdates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config", "settings.json")
	s, err := Open(path, "en_US.UTF-8")
	if err != nil {
		t.Fatal(err)
	}
	if s.Snapshot().Appearance.Language != "en-US" {
		t.Fatal("locale")
	}
	var wg sync.WaitGroup
	for _, patch := range []string{`{"appearance":{"theme":"dark"}}`, `{"clipboard":{"capture":{"order":["text"],"maxTextMb":0},"filters":{"excludedAppIds":[]}}}`, `{"future":{"enabled":true}}`} {
		wg.Go(func() {
			if err := s.Update([]byte(patch)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if err = s.Update([]byte(`{"update":{"skippedVersion":"v1"}}`)); err != nil {
		t.Fatal(err)
	}
	if err = s.Update([]byte(`{"update":{"skippedVersion":null}}`)); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path, "zh")
	if err != nil {
		t.Fatal(err)
	}
	v := reopened.Snapshot()
	policy := v.TextPolicy()
	if v.Appearance.Theme != "dark" || v.Appearance.Language != "en-US" || len(policy.Order) != 3 || policy.Order[0] != "text" || policy.MaxBytes != 0 || len(v.Clipboard.Filters.ExcludedAppIDs) != 0 || !bytes.Contains(reopened.JSON(), []byte("future")) {
		t.Fatal(v)
	}
	before := s.JSON()
	for _, bad := range []string{`null`, `[]`, `{"clipboard":{"capture":{"text":null}}}`, `{"appearance":{"theme":"broken"}}`, `{"shortcuts":{"openClipboard":" alt + X "}}`, `{"clipboard":{"window":{"selectGroupOnOpen":"group: "}}}`} {
		if err = s.Update([]byte(bad)); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	disk, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, disk) || !bytes.Equal(before, s.JSON()) {
		t.Fatal("failed update mutated settings")
	}
	if err = s.Reset(); err != nil || s.Snapshot().Appearance.Theme != "auto" {
		t.Fatal(err)
	}
}

func TestFilesCategoryPreserved(t *testing.T) {
	data, err := Document([]byte(`{"clipboard":{"window":{"selectCategoryOnOpen":"files"}},"appearance":{"theme":"dark"}}`), "zh")
	if err != nil || !bytes.Contains(data, []byte(`"selectCategoryOnOpen": "files"`)) || !bytes.Contains(data, []byte(`"theme": "dark"`)) {
		t.Fatal(string(data), err)
	}
}

func TestFailedPublishLeavesSnapshot(t *testing.T) {
	root := t.TempDir()
	config := filepath.Join(root, "config")
	s, err := Open(filepath.Join(config, "settings.json"), "zh")
	if err != nil {
		t.Fatal(err)
	}
	before := s.JSON()
	if err = os.Rename(config, filepath.Join(root, "saved")); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(config, []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = s.Update([]byte(`{"appearance":{"theme":"dark"}}`)); err == nil {
		t.Fatal("expected write failure")
	}
	if !bytes.Equal(before, s.JSON()) {
		t.Fatal("published failed patch")
	}
}

func TestClipboardShortcutCanUseAltS(t *testing.T) {
	cfg := Defaults("zh")
	cfg.Shortcuts.OpenClipboard = "Alt+S"
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
}
