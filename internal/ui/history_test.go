package ui_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/paths"
	"github.com/realli07kkk/vitropaste/internal/desktop"
	"github.com/realli07kkk/vitropaste/internal/instance"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/realli07kkk/vitropaste/internal/storage"
	"github.com/realli07kkk/vitropaste/internal/ui"
)

func TestRealHistorySurfaces(t *testing.T) {
	ctx := t.Context()
	layout, err := paths.Resolve(t.TempDir(), "dev")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(ctx, layout, "en-US")
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	s := desktop.NewSession(lib, nil, instance.Request{})
	r := ui.NewRouter(s)
	get := func(path string) string {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != 200 {
			t.Fatalf("%s: %d", path, w.Code)
		}
		return w.Body.String()
	}
	for _, spec := range shell.Windows {
		if !strings.Contains(get(spec.Path), `lang="en-US"`) {
			t.Fatalf("%s did not render English", spec.Path)
		}
	}
	secret := "client_secret=" + strings.Repeat("x", 40)
	var id string
	err = lib.With(func(d *library.Data) error {
		res, err := d.Store.RecordText(ctx, clipboard.TextPayload{Plain: secret}, d.Settings.Snapshot().TextPolicy(), storage.Origin{Platform: "macos"}, nil)
		id = res.ID
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	note := "private memo"
	if err = lib.With(func(d *library.Data) error { return d.Store.SetNote(ctx, id, &note) }); err != nil {
		t.Fatal(err)
	}
	s.Select(id)
	menu := get("/fragments/context-menu")
	if !strings.Contains(menu, `data-action="preview"`) {
		t.Fatal("masked record lost its hold-to-reveal entry")
	}
	if strings.Contains(menu, note) || strings.Contains(menu, `data-action="editNote"`) || strings.Contains(menu, `id="note"`) {
		t.Error("masked note editor exposed")
	}
	if _, err := s.Apply(ctx, shell.ContextMenu, shell.Message{Action: "note", ID: id}); err == nil {
		t.Error("masked note overwritten")
	}
	if !strings.Contains(get("/fragments/list?q=memo"), id) {
		t.Error("missing note match")
	}
	s.Select("")
	preview := get("/fragments/preview?id=" + id)
	if !strings.Contains(preview, `data-preview-id="`+id+`"`) || !strings.Contains(preview, "Sensitive content hidden") ||
		strings.Contains(preview, `data-action="copy"`) || strings.Contains(preview, `data-action="close"`) {
		t.Fatal("preview must show the requested record without footer actions")
	}
	if strings.Contains(get("/fragments/preview?reveal=1&id="+id), secret) {
		t.Fatal("requested preview bypassed the active selection for reveal")
	}
	s.Select(id)
	if strings.Contains(get("/fragments/list?q=client_secret"), id) {
		t.Fatal("redacted body matched search")
	}
	if !strings.Contains(get("/fragments/preview?reveal=1&id="+id), secret) || strings.Contains(get("/fragments/preview?reveal=1&id=wrong"), secret) {
		t.Fatal("invalid single-record reveal scope")
	}
	for _, p := range []string{"/fragments/list", "/fragments/preview", "/fragments/preview?mode=source"} {
		body := get(p)
		if strings.Contains(body, secret) || !strings.Contains(body, "Sensitive content hidden") {
			t.Fatalf("sensitive content rendered in %s", p)
		}
	}
	if _, err = s.Apply(ctx, shell.Preference, shell.Message{Action: "settings", Patch: []byte(`{"clipboard":{"sensitive":{"redactSecrets":false}}}`)}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(get("/fragments/preview"), secret) {
		t.Fatal("explicit unmask missing")
	}
	if !strings.Contains(get("/fragments/context-menu"), note) {
		t.Fatal("note lost")
	}
	if strings.Contains(get("/fragments/context-menu"), `data-action="preview"`) ||
		strings.Contains(get("/fragments/preview"), `id="preview-mode"`) ||
		strings.Contains(get("/preference"), "showOriginalPreview") {
		t.Fatal("text preview controls still available")
	}
	if _, err := s.Apply(ctx, shell.ContextMenu, shell.Message{Action: "note", ID: id}); err != nil {
		t.Fatal(err)
	}
}

func TestCachedLinkCardAndAssetPrivacy(t *testing.T) {
	ctx := t.Context()
	layout, err := paths.Resolve(t.TempDir(), "dev")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(ctx, layout, "en-US")
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	session := desktop.NewSession(lib, nil, instance.Request{})
	r := ui.NewRouter(session)
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	origin := storage.Origin{Platform: "macos"}
	const address = "https://example.org/article"
	entry, _ := clipboard.PrepareText(clipboard.TextPayload{Plain: address, HTML: "<span>" + address + "</span>"}, clipboard.DefaultTextPolicy())
	var icon bytes.Buffer
	if err := png.Encode(&icon, image.NewNRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(icon.Bytes())
	file := hex.EncodeToString(hash[:]) + ".png"
	var id string
	if err := lib.With(func(d *library.Data) error {
		result, err := d.Store.Record(ctx, entry, origin)
		if err != nil {
			return err
		}
		id = result.ID
		for _, dir := range []string{"link-icons", "link-thumbs"} {
			path := filepath.Join(layout.Resources(), dir)
			if err = os.MkdirAll(path, 0700); err != nil {
				return err
			}
			if err = os.WriteFile(filepath.Join(path, file), icon.Bytes(), 0600); err != nil {
				return err
			}
		}
		now := time.Now()
		return d.Store.SaveLinkPreview(ctx, id, address, storage.LinkPreview{Title: "Birch <tree>", IconFile: file, ImageFile: file, ExpiresAt: now.Add(time.Hour).Unix()}, false, now)
	}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/fragments/list?tab=link", "/fragments/preview?id=" + id} {
		w := get(path)
		if w.Code != 200 || !strings.Contains(w.Body.String(), ">Link<") || strings.Contains(w.Body.String(), ">HTML<") {
			t.Fatalf("missing link label in %s: %s", path, w.Body)
		}
	}
	if strings.Contains(get("/fragments/list?tab=text").Body.String(), id) {
		t.Fatal("link also appears in text")
	}
	search := "/fragments/list?q=birch"
	page := get(search)
	if page.Code != 200 || !strings.Contains(page.Body.String(), "Birch &lt;tree&gt;") || !strings.Contains(page.Body.String(), address) {
		t.Fatal(page.Code, page.Body.String())
	}
	for _, prefix := range []string{"/link-icon/", "/link-thumb/"} {
		asset := get(prefix + id)
		if strings.Contains(page.Body.String(), prefix+id) != (prefix == "/link-icon/") || asset.Code != 200 || asset.Header().Get("Content-Type") != "image/png" || !bytes.Equal(asset.Body.Bytes(), icon.Bytes()) {
			t.Fatal(prefix, asset.Code)
		}
	}

	if _, err := session.Apply(ctx, shell.Preference, shell.Message{Action: "settings", Patch: []byte(`{"clipboard":{"content":{"fetchLinkMetadata":false}}}`)}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(get(search).Body.String(), id) || get("/link-icon/"+id).Code != 404 {
		t.Fatal("cache visible when disabled")
	}

	if _, err := session.Apply(ctx, shell.Preference, shell.Message{Action: "settings", Patch: []byte(`{"clipboard":{"content":{"fetchLinkMetadata":true}}}`)}); err != nil {
		t.Fatal(err)
	}
	entry.Sensitive = true
	if err := lib.With(func(d *library.Data) error { _, err := d.Store.Record(ctx, entry, origin); return err }); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(get(search).Body.String(), id) || get("/link-thumb/"+id).Code != 404 {
		t.Fatal("sensitive record exposed cache")
	}
}

func TestHistoryEmptyFilterMessages(t *testing.T) {
	ctx := t.Context()
	layout, err := paths.Resolve(t.TempDir(), "dev")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(ctx, layout, "en-US")
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	var group storage.Group
	if err := lib.With(func(d *library.Data) error {
		var err error
		group, err = d.Store.CreateGroup(ctx, "Archive", "folder")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	router := ui.NewRouter(desktop.NewSession(lib, nil, instance.Request{}))
	for _, tc := range []struct{ query, message string }{
		{"", "No records"}, {"?tab=favorite", "No favorites yet"}, {"?q=needle", "No matching records"},
		{"?group=" + group.ID, "No records in “Archive”"}, {"?group=" + group.ID + "&q=needle", "No matches in “Archive”"},
		{"?tab=image", "No records in this category"},
	} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/fragments/list"+tc.query, nil))
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, tc.message) || strings.Contains(body, `data-action="clearFilters"`) != (tc.query != "") {
			t.Errorf("%s: %d %s", tc.query, w.Code, body)
		}
	}
}
