package ui_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
}
