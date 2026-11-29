package update

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// WorldInUse reports whether a game (or a server) has the world open: Java
// Edition locks session.lock, Bedrock keeps db/LOCK open, while the world
// is played. Reading it meanwhile could copy half-written files.
func WorldInUse(dir string) bool {
	return lockedByOther(filepath.Join(dir, "session.lock")) || lockedByOther(filepath.Join(dir, "db", "LOCK"))
}

func lockedByOther(path string) bool {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		// opened without sharing by the game
		return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION)
	}
	defer f.Close()
	h := windows.Handle(f.Fd())
	ol := new(windows.Overlapped)
	if err := windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, ol); err != nil {
		return true // locked by the game
	}
	windows.UnlockFileEx(h, 0, 1, 0, ol)
	return false
}
