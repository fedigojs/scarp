//go:build windows

package testrunner

import "os/exec"

func ownProcessGroup(cmd *exec.Cmd) {}
