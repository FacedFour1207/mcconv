package update

import (
	"os"
	"os/exec"
	"syscall"
)

// hideWindow prepares a child process (a Minecraft server or the data
// generator) the way the Windows build runs it without a console:
//   - its own process group, so Ctrl+C in the terminal reaches only mcconv,
//     which then stops the server itself after saving (a server that got the
//     Ctrl+C too would quit on its own while mcconv still talks to it);
//   - SIGKILL when mcconv dies (also when mcconv is killed), so no server
//     keeps running. This is what the job object does on Windows.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
}

// killWithParent has nothing left to do on Linux: hideWindow set Pdeathsig
// before the process started.
func killWithParent(*os.Process) {}
