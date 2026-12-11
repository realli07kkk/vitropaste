package ui

import (
	"strings"
	"testing"

	"github.com/realli07kkk/vitropaste/internal/core/i18n"
	"github.com/realli07kkk/vitropaste/internal/storage"
	"github.com/realli07kkk/vitropaste/internal/ui/pages"
)

func TestLocalCardEnrichment(t *testing.T) {
	s := pages.Screen{L: i18n.English, Groups: []storage.Group{{ID: "g", Name: "Design"}}}
	group, note := "g", "testing"
	url := "https://example.org/docs/api/one/get?utm_source=ref&q=1"
	i := storage.ListItem{Kind: "text", SubKind: "html", SemanticText: url, GroupID: &group, Note: &note, UseCount: 5}
	c := pages.Card{}
	enrichCard(&c, s, i, "")
	if c.Title != "example.org / docs / … / get" || c.Subtitle != "https://example.org/docs/api/one/get?q=1" ||
		c.SubKind != "url" || c.DetailMeta != "HTML · ×5 · Design" || c.Note != note {
		t.Fatalf("link: %#v", c)
	}
	c = pages.Card{}
	enrichCard(&c, s, i, group)
	if strings.Contains(c.DetailMeta, "Design") {
		t.Fatal("repeated the selected group")
	}
	s.Config.Clipboard.Sensitive.RedactSecrets = true
	i.Sensitive = true
	c = pages.Card{}
	enrichCard(&c, s, i, "")
	if c.Summary != "Sensitive content hidden" || c.Title+c.Subtitle+c.SubKind+c.DetailMeta+c.Note != "" {
		t.Fatal("redacted record has derived details")
	}
	w, h, size := int64(1920), int64(1080), int64(248<<10)
	c = pages.Card{}
	enrichCard(&c, s, storage.ListItem{Kind: "image", ID: "a", Width: &w, Height: &h, Size: &size, Note: &note}, "")
	if c.Title != "1920 × 1080 · PNG · 248 KiB" || c.Subtitle != "Landscape" || c.Image != "/image/a?thumbnail=1" || c.Note != note {
		t.Fatalf("image: %#v", c)
	}
}

func TestImportedFileDirectories(t *testing.T) {
	for _, tc := range []struct {
		windows bool
		paths   []string
		want    string
	}{
		{false, []string{"/docs/a/README", "/docs/b/README"}, "/docs"},
		{false, []string{"/a/file", "/a2/file"}, "/"},
		{true, []string{`C:\Dir\a.txt`, `c:\dir\sub\b.txt`}, "C:/Dir"},
		{true, []string{`C:\dir\a`, `D:\dir\a`}, ""},
		{true, []string{`\\server\share\a.txt`, `\\server\share\sub\b`}, "//server/share"},
		{true, []string{`\\server\one\a`, `\\server\two\b`}, ""},
	} {
		if got := commonDirectory(tc.paths, tc.windows); got != tc.want {
			t.Errorf("directories for %q: %q, want %q", tc.paths, got, tc.want)
		}
	}
}

func TestStructuredCardHints(t *testing.T) {
	s := pages.Screen{L: i18n.English}
	for _, tc := range []struct{ plain, hint string }{
		{`{"enabled":true, "rows":[]}`, "JSON · 2 keys"},
		{`{plain}`, ""},
		{"*/15 * * * *", "Cron · Every 15 minutes"},
		{"20 7 * * *", "Cron · Daily at 07:20"},
		{"60 24 * * *", ""},
		{"0 9 * * MON-FRI", "Cron · Weekdays at 09:00"},
		{"0,30 8-22/2 3 JAN,MAR *", "Cron"},
		{"2- 9 * * MON", ""},
		{"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJkZW1vIn0.signature", "JWT"},
	} {
		if got, _ := structuredText(s, tc.plain); got != tc.hint {
			t.Errorf("%q: got %q, want %q", tc.plain, got, tc.hint)
		}
	}
	sec, mono := structuredText(s, "1796967610")
	ms, _ := structuredText(s, "1796967610000")
	if !mono || !strings.HasPrefix(sec, "2026-12-") || sec != ms {
		t.Fatalf("timestamp conversion: %q, %q", sec, ms)
	}
}
