package gui

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"mcconv/internal/world"
)

// Looking for unfinished chunks in a packed world unpacks a few region
// files into a temporary folder: a crafted name ("../") must not write
// outside it.
func TestSampleArchiveStaysInside(t *testing.T) {
	root := t.TempDir()
	tmpdir := filepath.Join(root, "a", "b")
	os.MkdirAll(tmpdir, 0o755)
	for _, v := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(v, tmpdir)
	}
	p := filepath.Join(root, "w.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, n := range []string{"W/level.dat", "W/region/r.0.0.mca", "W/../../escaped/region/r.1.0.mca"} {
		w, _ := zw.Create(n)
		w.Write([]byte("x"))
	}
	zw.Close()
	f.Close()

	sampleArchive(p, []world.Dimension{world.Overworld})
	if _, err := os.Stat(filepath.Join(root, "a", "escaped")); !os.IsNotExist(err) {
		t.Errorf("a file was written outside the temporary folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "escaped")); !os.IsNotExist(err) {
		t.Errorf("a file was written outside the temporary folder: %v", err)
	}
}
