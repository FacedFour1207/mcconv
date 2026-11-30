package update

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// WorldInUse reports whether a game (or a server) has the world open: Java
// Edition locks session.lock (FileChannel.tryLock, an fcntl lock on Linux)
// and Bedrock's LevelDB locks db/LOCK the same way while the world is played.
// Reading it meanwhile could copy half-written files.
func WorldInUse(dir string) bool {
	return lockedByOther(filepath.Join(dir, "session.lock")) || lockedByOther(filepath.Join(dir, "db", "LOCK"))
}

func lockedByOther(path string) bool {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return false // no lock file: not open
	}
	defer f.Close()
	fd := int(f.Fd())
	// fcntl record locks (POSIX or open-file-description): only asks, takes nothing
	lk := unix.Flock_t{Type: unix.F_WRLCK, Whence: 0, Start: 0, Len: 0}
	if err := unix.FcntlFlock(f.Fd(), unix.F_GETLK, &lk); err == nil && lk.Type != unix.F_UNLCK {
		return true
	}
	// flock locks, which fcntl does not see
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return err == unix.EWOULDBLOCK
	}
	unix.Flock(fd, unix.LOCK_UN)
	return false
}
