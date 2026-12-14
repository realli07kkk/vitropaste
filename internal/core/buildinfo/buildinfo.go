// Package buildinfo 提供当前可执行文件的构建信息。
package buildinfo

import (
	"runtime"
	"time"
)

// 打包脚本通过 -ldflags -X 注入。没有打包或 Git 信息时保留空值。
var builtAt, host, commit, modified string

type Info struct {
	BuiltAt   time.Time
	Host      string
	Target    string
	GoVersion string
	Commit    string
	Modified  bool
}

func Current() Info {
	t, _ := time.Parse(time.RFC3339, builtAt)
	return Info{
		BuiltAt:   t,
		Host:      host,
		Target:    runtime.GOOS + "/" + runtime.GOARCH,
		GoVersion: runtime.Version(),
		Commit:    commit,
		Modified:  modified == "true",
	}
}
