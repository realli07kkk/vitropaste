//go:build !cgo

package darwin

import (
	"errors"
	"slices"
	"testing"
)

func TestGuidePastePermission(t *testing.T) {
	for _, tc := range []struct {
		name          string
		before, after bool
		opens         []bool
		want          PermissionResult
		calls         []string
	}{
		{"already allowed", true, true, nil, PermissionResult{Granted: true}, []string{"check"}},
		{"granted at prompt", false, true, nil, PermissionResult{Granted: true}, []string{"check", "request", "check"}},
		{"prompt suppressed", false, false, []bool{true}, PermissionResult{SettingsOpened: true}, []string{"check", "request", "check", pastePrivacyPane}},
		{"fallback to privacy", false, false, []bool{false, true}, PermissionResult{SettingsOpened: true}, []string{"check", "request", "check", pastePrivacyPane, privacySettings}},
		{"settings unavailable", false, false, []bool{false, false}, PermissionResult{}, []string{"check", "request", "check", pastePrivacyPane, privacySettings}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			allowed := tc.before
			var calls []string
			opened := 0
			result := guidePermission(func() bool { calls = append(calls, "check"); return allowed }, func() bool {
				calls = append(calls, "request")
				allowed = tc.after
				return false
			}, func(uri string) bool {
				calls = append(calls, uri)
				if opened >= len(tc.opens) {
					t.Fatal("unexpected settings launch")
				}
				ok := tc.opens[opened]
				opened++
				return ok
			})
			if result != tc.want || !slices.Equal(calls, tc.calls) {
				t.Fatalf("result %+v, calls %v", result, calls)
			}
		})
	}
}

func TestDeniedPasteUsesPermissionGuide(t *testing.T) {
	input := Input{check: func() bool { return false }}
	if err := input.CheckPaste(0); !errors.Is(err, ErrPastePermission) {
		t.Fatalf("before clipboard write: %v", err)
	}
	if err := input.Paste(0, 0); !errors.Is(err, ErrPastePermission) {
		t.Fatalf("before window or input changes: %v", err)
	}
}
