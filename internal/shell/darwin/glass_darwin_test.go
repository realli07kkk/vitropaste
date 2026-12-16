//go:build !cgo

package darwin

import (
	"testing"

	"github.com/realli07kkk/vitropaste/internal/core/settings"
	"github.com/realli07kkk/vitropaste/internal/shell"
)

func TestGlassFor(t *testing.T) {
	a := settings.Defaults("zh").Appearance
	a.RegularGlassTint, a.ClearGlassTint = 0, 78
	for _, tc := range []struct {
		style       string
		light, dark uint8
	}{
		{"regular", 0, 0},
		{"clear", 78, 78},
		{"frosted", 6, 0},
	} {
		a.GlassStyle = tc.style
		for dark, tint := range map[bool]uint8{false: tc.light, true: tc.dark} {
			want := glassLook{tc.style, dark, tint}
			if got := glassFor(a, dark); got != want {
				t.Errorf("got %+v, want %+v", got, want)
			}
		}
	}
}

func TestIgnoreInvalidGlassPreview(t *testing.T) {
	for _, tc := range []struct {
		window               shell.WindowLabel
		current, mode, value string
	}{
		{shell.Clipboard, "regular", "regular", "40"},
		{shell.Preference, "regular", "clear", "40"},
		{shell.Preference, "frosted", "frosted", "40"},
		{shell.Preference, "", "", "40"},
		{shell.Preference, "clear", "clear", "101"},
		{shell.Preference, "regular", "regular", "-1"},
	} {
		before := glassLook{tc.current, true, 25}
		w := window{label: tc.window, look: before}
		w.previewGlassTint(tc.mode, tc.value)
		if w.look != before {
			t.Errorf("unexpected preview for %+v", tc)
		}
	}
}
