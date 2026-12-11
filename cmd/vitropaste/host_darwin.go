//go:build !cgo

package main

import (
	"github.com/realli07kkk/vitropaste/internal/desktop"
	native "github.com/realli07kkk/vitropaste/internal/platform/darwin"
	"github.com/realli07kkk/vitropaste/internal/shell/darwin"
)

func run(start desktop.Startup) error                    { return darwin.Run(start) }
func locale() string                                     { return native.Locale() }
func preflight(path string, args []string) (bool, error) { return false, nil }

func reportStartup(err error) { native.StartupError(err) }
