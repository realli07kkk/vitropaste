package richtext

import (
	"strings"
	"testing"
)

func TestPreviewSanitization(t *testing.T) {
	value := HTML(`<p hx-get="/action" onclick="x()">hello <b>world</b></p><script>a()</script><img src="https://example.org/x"><button data-action="quit">ok</button>`)
	for _, s := range []string{"hx-get", "onclick", "script", "src=", "data-action", "<button"} {
		if strings.Contains(value, s) {
			t.Fatal(value)
		}
	}
	if !strings.Contains(value, "<b>world</b>") || !strings.Contains(Markdown("**sample**"), "<strong>") {
		t.Fatal(value)
	}
	if got := RTFText(`{\rtf1{\fonttbl hidden}A\par \u20013?\tab B}`); got != "A\n中\tB" {
		t.Fatalf("%q", got)
	}
}

func TestFormattedRTFGroups(t *testing.T) {
	v := Preview("rtf", `{\rtf1\ansi A{\b bold}{\i italic}\u20013?}`, "fallback", "formatted")
	if !strings.Contains(v, "<strong>bold</strong>") || !strings.Contains(v, "<em>italic</em>") || !strings.Contains(v, "中") {
		t.Fatal(v)
	}
}
