//go:build !cgo && (darwin || windows)

package main

import (
	"log"
	"runtime"

	"github.com/realli07kkk/vitropaste/internal/ui"
)

// AppKit 必须在进程的初始线程运行。
func init() { runtime.LockOSThread() }
func main() {
	if err := run(ui.NewRouter()); err != nil {
		log.Fatal(err)
	}
}
