//go:build !windows && !linux

package gui

import "os/exec"

func hideWindow(*exec.Cmd) {}
