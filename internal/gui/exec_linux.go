package gui

import (
	"os/exec"
	"syscall"
)

// hideWindow prepares the child mcconv that converts: it gets its own
// process group (Ctrl+C in the terminal reaches only this program, which
// then stops the child properly), and it is killed if this program dies.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
}
