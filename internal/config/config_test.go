package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultDir(t *testing.T) {
	bin := t.TempDir()
	exe := filepath.Join(bin, "mcconv")
	home := filepath.Join(t.TempDir(), "home")
	next := filepath.Join(bin, "mcconv-data")

	if got := defaultDir("windows", exe, home, ""); got != next {
		t.Errorf("windows: %s, want %s", got, next)
	}
	// no folder next to the program: the user's data folder
	if got, want := defaultDir("linux", exe, home, ""), filepath.Join(home, ".local", "share", "mcconv"); got != want {
		t.Errorf("linux: %s, want %s", got, want)
	}
	xdg := filepath.Join(t.TempDir(), "xdg")
	if got, want := defaultDir("linux", exe, home, xdg), filepath.Join(xdg, "mcconv"); got != want {
		t.Errorf("linux with XDG_DATA_HOME: %s, want %s", got, want)
	}
	if got, want := defaultDir("linux", exe, home, "relative"), filepath.Join(home, ".local", "share", "mcconv"); got != want {
		t.Errorf("relative XDG_DATA_HOME is ignored: %s, want %s", got, want)
	}
	// a folder next to the program (portable use) wins
	if err := os.Mkdir(next, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := defaultDir("linux", exe, home, xdg); got != next {
		t.Errorf("linux with mcconv-data next to it: %s, want %s", got, next)
	}
	if got := defaultDir("linux", "", home, ""); got != "mcconv-data" {
		t.Errorf("unknown program path: %s", got)
	}
}
