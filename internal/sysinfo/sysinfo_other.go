//go:build !windows

package sysinfo

import "syscall"

// TotalMemoryMB is not read on this platform.
func TotalMemoryMB() int { return 0 }

// FreeBytes returns the free space of the file system that holds path.
func FreeBytes(path string) (int64, bool) {
	for p := path; ; {
		var st syscall.Statfs_t
		if syscall.Statfs(p, &st) == nil {
			return int64(st.Bavail) * int64(st.Bsize), true
		}
		next := p[:max(0, len(p)-1)]
		for len(next) > 0 && next[len(next)-1] != '/' {
			next = next[:len(next)-1]
		}
		if next == "" || next == p {
			return 0, false
		}
		p = next
	}
}

// Volume is "" here: everything is treated as one file system.
func Volume(string) string { return "" }

// FastThreads is not read on this platform (0: use all).
func FastThreads() int { return 0 }
