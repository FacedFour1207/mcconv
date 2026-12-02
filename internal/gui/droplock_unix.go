//go:build !windows

package gui

import (
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// lockDropDir keeps dir/.mcconv-lock locked until the returned function is
// called (or mcconv ends, however it ends: the system drops the lock).
func lockDropDir(dir string) func() {
	f, err := os.OpenFile(filepath.Join(dir, dropLockName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return func() {}
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return func() {}
	}
	return func() { f.Close() }
}

// staleDropAge is how old a mcconv-drop-* folder without a lock file must
// be before it is taken for left behind (another mcconv may have just made
// it and not locked it yet; folders from older versions have no lock).
const staleDropAge = time.Hour

// removeStaleDrops removes the mcconv-drop-* folders in the temporary folder
// that no running mcconv uses: what a mcconv ended by kill -9 or a power cut
// left behind.
func removeStaleDrops() {
	dirs, _ := filepath.Glob(filepath.Join(os.TempDir(), "mcconv-drop-*"))
	for _, d := range dirs {
		if fi, err := os.Lstat(d); err != nil || !fi.IsDir() {
			continue
		}
		f, err := os.OpenFile(filepath.Join(d, dropLockName), os.O_RDWR, 0)
		if err != nil {
			if fi, err := os.Stat(d); err == nil && time.Since(fi.ModTime()) > staleDropAge {
				os.RemoveAll(d)
			}
			continue
		}
		// a lock that can be taken is held by no running mcconv
		free := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil
		f.Close()
		if free {
			os.RemoveAll(d)
		}
	}
}
