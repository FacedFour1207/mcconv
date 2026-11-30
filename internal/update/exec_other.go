//go:build !windows && !linux

package update

import "os/exec"

func hideWindow(*exec.Cmd) {}
