package sysinfo

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// TotalMemoryMB returns the memory mcconv may use in MiB: the machine's
// memory, or a container's memory limit when that is smaller (0 if unknown).
func TotalMemoryMB() int {
	mb := memTotalMB("/proc/meminfo")
	if lim := cgroupLimitMB("/sys/fs/cgroup/memory.max"); lim > 0 && (mb == 0 || lim < mb) {
		mb = lim
	}
	return mb
}

// memTotalMB reads the MemTotal line ("MemTotal:  65536000 kB").
func memTotalMB(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && fields[0] == "MemTotal:" {
			kb, _ := strconv.ParseInt(fields[1], 10, 64)
			return int(kb / 1024)
		}
	}
	return 0
}

// cgroupLimitMB reads a cgroup v2 memory limit in bytes ("max" = none).
func cgroupLimitMB(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return int(n >> 20)
}

// Volume identifies the file system that holds path (its device number), so
// space on different disks is counted separately.
func Volume(path string) string {
	p, ok := existing(path)
	if !ok {
		return ""
	}
	var st syscall.Stat_t
	if syscall.Stat(p, &st) != nil {
		return ""
	}
	return strconv.FormatUint(uint64(st.Dev), 10)
}

// FastThreads returns the logical processors worth using for heavy work:
// those that have an L3 cache, which leaves out low-power E-cores (Intel
// Core Ultra "LP E-cores" have none). 0 means it cannot be told (no cache
// information, as in many virtual machines): use all.
func FastThreads() int {
	return fastThreads("/sys/devices/system/cpu")
}

func fastThreads(root string) int {
	cpus, _ := filepath.Glob(filepath.Join(root, "cpu[0-9]*"))
	n := 0
	for _, cpu := range cpus {
		levels, _ := filepath.Glob(filepath.Join(cpu, "cache", "index*", "level"))
		for _, l := range levels {
			if b, err := os.ReadFile(l); err == nil && strings.TrimSpace(string(b)) == "3" {
				n++
				break
			}
		}
	}
	return n
}
