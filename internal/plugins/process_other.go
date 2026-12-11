//go:build !windows

package plugins

import "os/exec"

func configureProcess(cmd *exec.Cmd) {}
