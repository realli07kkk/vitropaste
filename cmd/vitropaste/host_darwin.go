//go:build !cgo

package main

import (
	"net/http"

	"github.com/realli07kkk/vitropaste/internal/shell/darwin"
)

func run(h http.Handler) error { return darwin.Run(h) }
