//go:build !cgo && (darwin || windows)

package main

import (
	"context"
	"errors"
	"fmt"
	"gopkg.in/natefinch/lumberjack.v2"
	"log"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/realli07kkk/vitropaste/internal/core/paths"
	"github.com/realli07kkk/vitropaste/internal/desktop"
	"github.com/realli07kkk/vitropaste/internal/instance"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/ui"
)

func init() { runtime.LockOSThread() }
func main() {
	if slices.Contains(os.Args[1:], "--version") {
		fmt.Println("VitroPaste " + desktop.Version)
		return
	}
	if err := launch(os.Args[1:]); err != nil {
		reportStartup(err)
		log.Fatal(err)
	}
}
func launch(args []string) error {
	layout, err := paths.Current()
	if err != nil {
		return err
	}
	elevated, err := preflight(layout.Settings(), args)
	if err != nil || elevated {
		return err
	}
	logDir := filepath.Join(layout.Anchor, "logs")
	if err = os.MkdirAll(logDir, 0700); err != nil {
		return err
	}
	logPath := filepath.Join(logDir, "vitropaste.log")
	logFile := &lumberjack.Logger{Filename: logPath, MaxSize: 5, MaxBackups: 3, MaxAge: 14}
	defer logFile.Close()
	slog.SetDefault(slog.New(slog.NewTextHandler(logFile, nil)))
	request, err := instance.Arguments(args)
	if err != nil {
		return err
	}
	primary, err := instance.Acquire(layout.Anchor, request)
	if err != nil || primary == nil {
		return err
	}
	defer primary.Close()
	var lib *library.Library
	var session *desktop.Session
	defer func() {
		if session != nil {
			session.FlushGeometry()
			session.StopTransfer()
			session.Plugins.Close()
			session.CancelLinkPreviews()
		}
		if lib != nil {
			lib.Close()
		}
	}()
	return run(func() (*desktop.Session, http.Handler, error) {
		if lib != nil {
			return nil, nil, errors.New("desktop already initialized")
		}
		lib, err = library.Open(context.Background(), layout, locale())
		if err != nil {
			return nil, nil, err
		}
		session = desktop.NewSession(lib, primary, request)
		return session, ui.NewRouter(session), nil
	})
}
