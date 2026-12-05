package archive

import (
	"math"
	"testing"
)

func TestSafePath(t *testing.T) {
	for in, want := range map[string]string{
		"region/r.0.0.mca": "region/r.0.0.mca",
		"db/../level.dat":  "level.dat",
		`db\CURRENT`:       "db/CURRENT",
	} {
		if got, ok := SafePath(in); !ok || got != want {
			t.Errorf("SafePath(%q) = %q, %v", in, got, ok)
		}
	}
	for _, in := range []string{"../x", "a/../../x", "/etc/passwd", `..\x`, "C:/x", ".", ""} {
		if got, ok := SafePath(in); ok {
			t.Errorf("SafePath(%q) = %q, accepted", in, got)
		}
	}
}

// Declared sizes that would wrap around stop at the largest value, so the
// free space check refuses them.
func TestAddSize(t *testing.T) {
	if n := AddSize(10, 5); n != 15 {
		t.Errorf("10+5 = %d", n)
	}
	if n := AddSize(10, math.MaxUint64); n != math.MaxInt64 {
		t.Errorf("huge = %d", n)
	}
	if n := AddSize(math.MaxInt64-1, 2); n != math.MaxInt64 {
		t.Errorf("wrap = %d", n)
	}
}
