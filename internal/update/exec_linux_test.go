package update

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Plays mcconv: starts a long child (standing in for a Minecraft server) the
// way the server is started, prints its pid, then waits to be killed.
func TestHelperStartServer(t *testing.T) {
	if os.Getenv("MCCONV_START_CHILD") == "" {
		t.Skip("helper process only")
	}
	cmd := exec.Command("sleep", "60")
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	fmt.Printf("%d\n", cmd.Process.Pid)
	select {}
}

// alive reports whether pid still runs (a zombie waiting to be reaped does not).
func alive(pid int) bool {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	return i < 0 || i+2 >= len(s) || s[i+2] != 'Z'
}

func TestServerStopsWithMcconv(t *testing.T) {
	if _, err := exec.LookPath("sleep"); err != nil {
		t.Skip("no sleep command")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperStartServer$")
	cmd.Env = append(os.Environ(), "MCCONV_START_CHILD=1")
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, _ := bufio.NewReader(out).ReadString('\n')
	pid, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		t.Fatalf("helper said %q", line)
	}
	if !alive(pid) {
		t.Fatal("child not running")
	}
	cmd.Process.Kill() // mcconv is killed
	cmd.Wait()
	for i := 0; i < 50 && alive(pid); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if alive(pid) {
		exec.Command("kill", "-9", strconv.Itoa(pid)).Run()
		t.Fatal("the child kept running after its parent was killed")
	}
}
