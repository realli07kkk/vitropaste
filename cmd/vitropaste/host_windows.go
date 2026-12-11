//go:build !cgo

package main

import (
	"github.com/realli07kkk/vitropaste/internal/desktop"
	native "github.com/realli07kkk/vitropaste/internal/platform/windows"
	"github.com/realli07kkk/vitropaste/internal/shell/windows"
)

func run(start desktop.Startup) error                    { return windows.Run(start) }
func locale() string                                     { return native.Locale() }
func preflight(path string, args []string) (bool, error) { return native.ElevateIfNeeded(path, args) }

func reportStartup(err error) { native.StartupError(err) }
