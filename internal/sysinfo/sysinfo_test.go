package sysinfo

import (
	"runtime"
	"testing"
)

func TestFastThreads(t *testing.T) {
	n := FastThreads()
	t.Logf("fast threads: %d of %d", n, runtime.NumCPU())
	if n < 0 || n > runtime.NumCPU() {
		t.Errorf("fast threads %d out of range", n)
	}
}
