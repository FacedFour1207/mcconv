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

var procGetLPIEx = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetLogicalProcessorInformationEx")

// FastThreads returns the logical processors worth using for heavy work:
// those that share an L3 cache. Low-power E-cores (Intel Core Ultra "LP
// E-cores" on the SoC tile) have no L3 and are slow; using them makes a
// conversion slower. 0 if it cannot be told (then use all).
func FastThreads() int {
	const relationCache = 2
	var size uint32
	procGetLPIEx.Call(relationCache, 0, uintptr(unsafe.Pointer(&size)))
	if size == 0 {
		return 0
	}
	buf := make([]byte, size)
	if r, _, _ := procGetLPIEx.Call(relationCache, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))); r == 0 {
		return 0
	}
	// union of the processors of every L3 cache, per processor group
	masks := map[uint16]uint64{}
	for off := 0; off+8 <= int(size); {
		rel := *(*uint32)(unsafe.Pointer(&buf[off]))
		n := int(*(*uint32)(unsafe.Pointer(&buf[off+4])))
		if n <= 0 || off+n > int(size) {
			break
		}
		// CACHE_RELATIONSHIP: Level byte, Associativity byte, LineSize uint16,
		// CacheSize uint32, Type uint32, Reserved [18]byte, GroupCount uint16,
		// then GROUP_AFFINITY (Mask uint64, Group uint16, Reserved [3]uint16)
		c := buf[off+8 : off+n]
		if rel == relationCache && len(c) >= 32+16 && c[0] == 3 {
			count := int(*(*uint16)(unsafe.Pointer(&c[30])))
			if count == 0 {
				count = 1 // older Windows: one GroupMask
			}
			for g := 0; g < count && 32+16*(g+1) <= len(c); g++ {
				a := c[32+16*g:]
				masks[*(*uint16)(unsafe.Pointer(&a[8]))] |= *(*uint64)(unsafe.Pointer(&a[0]))
			}
		}
		off += n
	}
	total := 0
	for _, m := range masks {
		for ; m != 0; m &= m - 1 {
			total++
		}
	}
	return total
}
