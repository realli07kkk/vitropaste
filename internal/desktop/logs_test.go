package desktop

import (
	"archive/zip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/realli07kkk/vitropaste/internal/shell"
)

func TestCollectLogsFromPreferences(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 通过系统查找桌面，不能用 HOME 隔离")
	}
	t.Setenv("HOME", t.TempDir())
	desktop := filepath.Join(os.Getenv("HOME"), "Desktop")
	if err := os.Mkdir(desktop, 0700); err != nil {
		t.Fatal(err)
	}
	s, _, layout := testSession(t)
	defer s.StopTransfer()
	dir := filepath.Join(layout.Anchor, "logs")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "vitropaste.log"), []byte("test log\n"), 0600); err != nil {
		t.Fatal(err)
	}
	m := shell.Message{Action: "collectLogs", Path: filepath.Join(t.TempDir(), "ignored.zip")}
	if _, err := s.Apply(t.Context(), shell.Clipboard, m); err == nil {
		t.Fatal("只允许偏好设置收集日志")
	}
	w := new(transferWindow)
	var notice string
	s.Dispatch(w, shell.Preference, m, func(out Outcome, err error) {
		if err != nil {
			t.Fatal(err)
		}
		notice = out.Notice
	})
	if !s.TransferActive(shell.Preference) {
		t.Fatal("收集日志应在后台执行")
	}
	waitVision(t, func() bool { s.pollTransfer(); return !s.TransferActive(shell.Preference) })
	files, err := os.ReadDir(desktop)
	if err != nil || len(files) != 1 || !strings.HasSuffix(files[0].Name(), ".zip") || !strings.Contains(notice, files[0].Name()) {
		t.Fatal(files, err, notice)
	}
	z, err := zip.OpenReader(filepath.Join(desktop, files[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if len(z.File) != 1 || z.File[0].Name != "vitropaste.log" {
		t.Fatal(z.File)
	}
}
