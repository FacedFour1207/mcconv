package sysinfo

import "runtime"

// DefaultWorkers is the default number of conversion threads: the fast
// ones (without low-power E-cores), or all when that cannot be told.
func DefaultWorkers() int {
	all := runtime.NumCPU()
	if n := FastThreads(); n > 0 && n < all {
		return n
	}
	return all
}
