package desktop

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/realli07kkk/vitropaste/internal/shell"
)

type updateTransport func(*http.Request) (*http.Response, error)

func (f updateTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func waitUpdate(t *testing.T, s *Session) UpdateStatus {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		if status := s.PollUpdate(); status != nil && !status.Busy {
			return *status
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("更新未完成")
	return UpdateStatus{}
}

func TestDailyAutoCheck(t *testing.T) {
	s, _, _ := testSession(t)
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = updateTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("[]"))}, nil
	})
	setLastCheck := func(age time.Duration) {
		t.Helper()
		last := time.Now().Add(-age).UTC().Format(time.RFC3339)
		patch := fmt.Sprintf(`{"update":{"lastCheckedAt":%q}}`, last)
		if _, err := s.Apply(t.Context(), shell.Update, shell.Message{Action: "settings", Patch: []byte(patch)}); err != nil {
			t.Fatal(err)
		}
	}
	setLastCheck(23 * time.Hour)
	s.autoUpdate()
	if status := s.PollUpdate(); status != nil {
		t.Fatal("24 小时内不应重复检查", status)
	}
	setLastCheck(25 * time.Hour)
	s.autoUpdate()
	if status := waitUpdate(t, s); status.Available || status.Present {
		t.Fatal(status)
	}
	last, err := time.Parse(time.RFC3339, *s.Settings().Update.LastCheckedAt)
	if err != nil || time.Since(last) > time.Minute {
		t.Fatal("到期后应自动检查并记录时间", last, err)
	}
}

func TestCheckUpdateFromPreferences(t *testing.T) {
	s, _, _ := testSession(t)
	if _, err := s.Apply(t.Context(), shell.Preference, shell.Message{Action: "downloadUpdate"}); err == nil {
		t.Fatal("偏好窗口不能直接下载")
	}
	if _, err := s.Apply(t.Context(), shell.Clipboard, shell.Message{Action: "checkUpdate"}); err == nil {
		t.Fatal("剪贴板窗口不能触发更新")
	}

	name := "VitroPaste-1.2.3-macOS.dmg"
	switch runtime.GOOS {
	case "windows":
		name = "VitroPaste-1.2.3-windows-" + runtime.GOARCH + "-setup.exe"
	case "darwin":
	default:
		t.Skip("安装包只支持 macOS 和 Windows")
	}
	const content = "test installer"
	installer := "https://github.com/realli07kkk/vitropaste/releases/download/v1.2.3/" + name
	list := fmt.Sprintf(`[{"tag_name":"v1.2.3","body":"更新说明","assets":[{"name":%q,"state":"uploaded","browser_download_url":%q,"digest":"sha256:%x"}]}]`,
		name, installer, sha256.Sum256([]byte(content)))
	gate := make(chan struct{})
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = updateTransport(func(req *http.Request) (*http.Response, error) {
		var data string
		switch {
		case req.URL.Host == "api.github.com" && req.URL.Path == "/repos/realli07kkk/vitropaste/releases":
			select {
			case <-gate:
			case <-req.Context().Done():
				return nil, req.Context().Err()
			}
			data = list
		case req.URL.String() == installer:
			data = content
		default:
			return nil, fmt.Errorf("unexpected request %s", req.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
	})

	check := shell.Message{Action: "checkUpdate"}
	out, err := s.Apply(t.Context(), shell.Preference, check)
	progress := s.PollUpdate()
	close(gate)
	if err != nil || out.Show != shell.Update || progress == nil || !progress.Busy || progress.Available {
		t.Fatal(out, err, progress)
	}
	status := waitUpdate(t, s)
	if !status.Available || status.Present || status.Message != "VitroPaste 1.2.3\n更新说明" || s.Settings().Update.LastCheckedAt == nil {
		t.Fatal(status)
	}
	s.startUpdate(false, false)
	if status := waitUpdate(t, s); !status.Present {
		t.Fatal("自动检查未提示新版", status)
	}
	if err := s.SkipUpdate(); err != nil {
		t.Fatal(err)
	}
	s.startUpdate(false, false)
	if status := waitUpdate(t, s); status.Present {
		t.Fatal("自动检查重复提示已跳过的版本", status)
	}
	if _, err := s.Apply(t.Context(), shell.Update, check); err != nil {
		t.Fatal(err)
	}
	if status := waitUpdate(t, s); !status.Available || status.Present {
		t.Fatal("手动检查应显示已跳过的版本且无需重新打开窗口", status)
	}
	if _, err := s.Apply(t.Context(), shell.Update, shell.Message{Action: "downloadUpdate"}); err != nil {
		t.Fatal(err)
	}
	status = waitUpdate(t, s)
	path, err := s.VerifiedInstaller()
	if err != nil || path == "" || path != status.Path {
		t.Fatal(status, path, err)
	}
	if err := os.WriteFile(path, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.VerifiedInstaller(); err == nil {
		t.Fatal("打开前未拒绝被修改的安装包")
	}
}
