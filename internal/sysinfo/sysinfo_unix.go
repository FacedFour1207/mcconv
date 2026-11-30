//go:build !windows

package sysinfo

import (
	"path/filepath"
	"syscall"
)

// FreeBytes returns the free space of the file system that holds path.
func FreeBytes(path string) (int64, bool) {
	p, ok := existing(path)
	if !ok {
		return 0, false
	}
	var st syscall.Statfs_t
	if syscall.Statfs(p, &st) != nil {
		return 0, false
	}
	return int64(st.Bavail) * int64(st.Bsize), true
}

// existing returns path or its nearest parent that exists: the output folder
// is usually not created yet when the space is checked.
func existing(path string) (string, bool) {
	p, err := filepath.Abs(path)
	if err != nil {
		p = path
	}
	for {
		var st syscall.Stat_t
		if syscall.Stat(p, &st) == nil {
			return p, true
		}
		parent := filepath.Dir(p)
		if parent == p {
			return "", false
		}
		p = parent
	}
}
