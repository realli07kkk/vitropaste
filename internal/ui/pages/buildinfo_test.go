package pages

import (
	"strings"
	"testing"
	"time"

	"github.com/realli07kkk/vitropaste/internal/core/buildinfo"
	"github.com/realli07kkk/vitropaste/internal/core/i18n"
)

func TestBuildPanel(t *testing.T) {
	info := buildinfo.Info{
		BuiltAt: time.Date(2026, 12, 13, 6, 5, 4, 0, time.UTC),
		Commit:  "0123456789abcdef0123456789abcdef01234567",
		Host:    "darwin/arm64", Target: "windows/amd64", GoVersion: "go1.27.4",
	}
	for _, tc := range []struct {
		language i18n.Language
		modified bool
		want     string
	}{
		{i18n.Chinese, true, "包含未提交的改动"},
		{i18n.English, false, "Matches commit"},
	} {
		info.Modified = tc.modified
		var out strings.Builder
		if err := buildInfo(Screen{Build: info, L: tc.language, Version: "0.2.0"}).Render(t.Context(), &out); err != nil {
			t.Fatal(err)
		}
		for _, value := range []string{"0.2.0", info.GoVersion, info.Commit, info.Host, info.Target, tc.want, info.BuiltAt.Local().Format("2006-01-02 15:04:05 UTC-07:00")} {
			if !strings.Contains(out.String(), value) {
				t.Fatalf("missing %q in %s", value, out.String())
			}
		}
	}
	var out strings.Builder
	if err := buildInfo(Screen{L: i18n.Chinese}).Render(t.Context(), &out); err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), "未记录") != 3 || strings.Contains(out.String(), "与提交一致") {
		t.Fatal(out.String())
	}
}
