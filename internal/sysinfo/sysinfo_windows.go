// Package sysinfo reads the installed memory and the free disk space.
package sysinfo

import (
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procGlobalMemStatus = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

// TotalMemoryMB returns the installed RAM in MB (0 if unknown).
func TotalMemoryMB() int {
	type memStatus struct {
		Length, MemoryLoad                     uint32
		TotalPhys, AvailPhys, TotalPageFile    uint64
		AvailPageFile, TotalVirtual, AvailVirt uint64
		AvailExtendedVirtual                   uint64
	}
	m := memStatus{Length: uint32(unsafe.Sizeof(memStatus{}))}
	if r, _, _ := procGlobalMemStatus.Call(uintptr(unsafe.Pointer(&m))); r == 0 {
		return 0
	}
	return int(m.TotalPhys >> 20)
}

// FreeBytes returns the free space of the drive that holds path (the path
// itself need not exist yet; its nearest existing parent is used).
func FreeBytes(path string) (int64, bool) {
	p, err := filepath.Abs(path)
	if err != nil {
		return 0, false
	}
	for {
		u, err := windows.UTF16PtrFromString(p)
		if err != nil {
			return 0, false
		}
		var free, total, totalFree uint64
		if windows.GetDiskFreeSpaceEx(u, &free, &total, &totalFree) == nil {
			return int64(free), true
		}
		parent := filepath.Dir(p)
		if parent == p {
			return 0, false
		}
		p = parent
	}
}

// Volume names the drive of a path ("C:"), to add up what goes on one drive.
func Volume(path string) string {
	p, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return filepath.VolumeName(p)
}
