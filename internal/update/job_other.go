//go:build !windows && !linux

package update

import "os"

func killWithParent(*os.Process) {}
