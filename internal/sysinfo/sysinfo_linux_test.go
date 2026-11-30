package sysinfo

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A CPU like the Core Ultra 7 255H: cores with an L3 cache and LP E-cores
// with only L1/L2.
func TestFastThreadsLinux(t *testing.T) {
	root := t.TempDir()
	for _, c := range []string{"cpu0", "cpu1", "cpu2"} {
		write(t, filepath.Join(root, c, "cache", "index0", "level"), "1\n")
		write(t, filepath.Join(root, c, "cache", "index2", "level"), "2\n")
		write(t, filepath.Join(root, c, "cache", "index3", "level"), "3\n")
	}
	for _, c := range []string{"cpu3", "cpu4"} { // LP E-cores
		write(t, filepath.Join(root, c, "cache", "index0", "level"), "1\n")
		write(t, filepath.Join(root, c, "cache", "index2", "level"), "2\n")
	}
	write(t, filepath.Join(root, "cpufreq", "x"), "") // not a CPU
	if n := fastThreads(root); n != 3 {
		t.Errorf("fast threads = %d, want 3", n)
	}
	if n := fastThreads(t.TempDir()); n != 0 {
		t.Errorf("no cache information: %d, want 0", n)
	}
}

func TestMemoryLinux(t *testing.T) {
	dir := t.TempDir()
	mi := filepath.Join(dir, "meminfo")
	write(t, mi, "MemTotal:       65536000 kB\nMemFree:         1000 kB\n")
	if mb := memTotalMB(mi); mb != 64000 {
		t.Errorf("MemTotal = %d MiB, want 64000", mb)
	}
	lim := filepath.Join(dir, "memory.max")
	write(t, lim, "max\n")
	if mb := cgroupLimitMB(lim); mb != 0 {
		t.Errorf("no limit = %d, want 0", mb)
	}
	write(t, lim, "8589934592\n")
	if mb := cgroupLimitMB(lim); mb != 8192 {
		t.Errorf("limit = %d MiB, want 8192", mb)
	}
	t.Logf("this machine: %d MiB, %d fast threads", TotalMemoryMB(), FastThreads())
}

func TestVolumeLinux(t *testing.T) {
	dir := t.TempDir()
	if v := Volume(filepath.Join(dir, "not", "made", "yet")); v == "" || v != Volume(dir) {
		t.Errorf("a missing folder should use its parent's volume: %q vs %q", v, Volume(dir))
	}
	if free, ok := FreeBytes(filepath.Join(dir, "not", "made")); !ok || free <= 0 {
		t.Errorf("free space = %d, %v", free, ok)
	}
}
