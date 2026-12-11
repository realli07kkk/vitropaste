//go:build !cgo

package main

import (
	"net/http"

	"github.com/realli07kkk/vitropaste/internal/shell/windows"
)

func run(h http.Handler) error { return windows.Run(h) }
