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
