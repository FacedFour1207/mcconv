//go:build !windows

package update

// WorldInUse is not checked on this platform.
func WorldInUse(dir string) bool { return false }
