package storage

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
)

func TestCardMetadataUsesPlainTextAndBoundsSemanticData(t *testing.T) {
	s := openTest(t, filepath.Join(t.TempDir(), "clipboard.db"))
	for _, tc := range []struct {
		plain        string
		sensitive    bool
		count, lines int64
		wantSemantic bool
	}{
		{strings.Repeat("界", 300) + "\n四", false, 302, 2, true},
		{strings.Repeat("界", 2800), false, 2800, 1, false},
		{"sensitive", true, 9, 1, false},
	} {
		visibleSummary := "短摘要"
		id, err := s.Record(t.Context(), clipboard.Entry{
			Kind: clipboard.Text, SubKind: "html", Content: "<b>" + tc.plain + "</b>",
			SearchText: &tc.plain, Summary: &visibleSummary, Sensitive: tc.sensitive,
		}, Origin{Platform: "macos"})
		if err != nil {
			t.Fatal(err)
		}
		pg, err := s.Window(t.Context(), ListQuery{Limit: 1})
		if err != nil {
			t.Fatal(err)
		}
		i := pg.Items[0]
		if i.ID != id.ID || i.TextCharacters != tc.count || i.TextLines != tc.lines ||
			(tc.wantSemantic && i.SemanticText != tc.plain) || (!tc.wantSemantic && i.SemanticText != "") {
			t.Fatalf("count=%d, lines=%d, semantic bytes=%d", i.TextCharacters, i.TextLines, len(i.SemanticText))
		}
	}
}

func TestHistoryCategories(t *testing.T) {
	s := openTest(t, filepath.Join(t.TempDir(), "clipboard.db"))
	for _, tc := range []struct {
		kind                    clipboard.Kind
		format, plain, category string
	}{
		{clipboard.Text, "html", "# Review\n**需求**", "text"},
		{clipboard.Text, "html", "做一个可交互的html", "text"},
		{clipboard.Text, "html", "参考 https://example.org", "text"},
		{clipboard.Text, "rtf", " https://example.org ", "link"},
		{clipboard.Text, "", "www.example.org", "link"},
		{clipboard.Text, "path", "/tmp/photo.JPG", "text"},
		{clipboard.Files, "", "/tmp/a.txt", "files"},
		{clipboard.Files, "", "/tmp/photo.JPG", "files"},
		{clipboard.Image, "", "a.png", "image"},
	} {
		entry := clipboard.Entry{Kind: tc.kind, SubKind: tc.format, Content: tc.plain}
		if tc.format == "html" || tc.format == "rtf" {
			entry.SearchText = &tc.plain
			entry.Content = "<span>" + tc.plain + "</span>"
		}
		res, err := s.Record(t.Context(), entry, Origin{Platform: "macos"})
		if err != nil {
			t.Fatal(err)
		}
		for _, tab := range []string{"text", "image", "link", "files"} {
			page, err := s.Window(t.Context(), ListQuery{Tab: tab, Limit: 20})
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, item := range page.Items {
				if item.ID == res.ID {
					found = true
				}
			}
			if found != (tab == tc.category) {
				t.Errorf("%q in %s: %t", tc.plain, tab, found)
			}
		}
	}
}
