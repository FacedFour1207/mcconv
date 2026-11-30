package update

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// A lock only blocks other processes, so the test runs this binary again as
// a helper that holds the lock (the way the game would) until it is killed.
func TestHelperHoldLock(t *testing.T) {
	path, kind := os.Getenv("MCCONV_HOLD_LOCK"), os.Getenv("MCCONV_LOCK_KIND")
	if path == "" {
		t.Skip("helper process only")
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if kind == "flock" {
		err = unix.Flock(int(f.Fd()), unix.LOCK_EX)
	} else {
		lk := unix.Flock_t{Type: unix.F_WRLCK}
		err = unix.FcntlFlock(f.Fd(), unix.F_SETLK, &lk)
	}
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout.WriteString("locked\n")
	select {} // until killed
}

func TestWorldInUseLinux(t *testing.T) {
	for _, c := range []struct{ file, kind string }{
		{"session.lock", "fcntl"}, // Java Edition
		{"db/LOCK", "fcntl"},      // Bedrock (LevelDB)
		{"session.lock", "flock"},
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, filepath.FromSlash(c.file))
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, nil, 0o644)
		if WorldInUse(dir) {
			t.Fatalf("%s: in use before anyone locked it", c.file)
		}
		cmd := exec.Command(os.Args[0], "-test.run=^TestHelperHoldLock$")
		cmd.Env = append(os.Environ(), "MCCONV_HOLD_LOCK="+path, "MCCONV_LOCK_KIND="+c.kind)
		out, _ := cmd.StdoutPipe()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		if line, _ := bufio.NewReader(out).ReadString('\n'); line != "locked\n" {
			cmd.Process.Kill()
			cmd.Wait()
			t.Fatalf("%s %s: helper did not lock: %q", c.file, c.kind, line)
		}
		inUse := WorldInUse(dir)
		cmd.Process.Kill()
		cmd.Wait()
		if !inUse {
			t.Errorf("%s locked with %s: not seen as in use", c.file, c.kind)
		}
		if WorldInUse(dir) {
			t.Errorf("%s %s: still in use after the holder exited", c.file, c.kind)
		}
	}
}
