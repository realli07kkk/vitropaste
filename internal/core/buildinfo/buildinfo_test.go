package buildinfo

import (
	"runtime"
	"testing"
	"time"
)

func TestCurrent(t *testing.T) {
	oldTime, oldHost, oldCommit, oldModified := builtAt, host, commit, modified
	t.Cleanup(func() { builtAt, host, commit, modified = oldTime, oldHost, oldCommit, oldModified })
	builtAt, host, commit, modified = "2026-12-13T10:23:45Z", "darwin/arm64", "abcdef123456", "true"
	info := Current()
	if info.BuiltAt.Format(time.RFC3339) != builtAt || info.Host != host || info.Commit != commit || !info.Modified {
		t.Fatal(info)
	}
	if info.GoVersion != runtime.Version() || info.Target != runtime.GOOS+"/"+runtime.GOARCH {
		t.Fatal(info)
	}
	builtAt, host, commit, modified = "", "", "", ""
	if info := Current(); !info.BuiltAt.IsZero() || info.Commit != "" || info.Modified || info.Host != "" {
		t.Fatal("开发构建不应伪造打包信息", info)
	}
}
