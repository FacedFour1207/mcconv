//go:build !windows && !linux

package sysinfo

// TotalMemoryMB is not read on this platform.
func TotalMemoryMB() int { return 0 }

// Volume is "" here: everything is treated as one file system.
func Volume(string) string { return "" }

// FastThreads is not read on this platform (0: use all).
func FastThreads() int { return 0 }
