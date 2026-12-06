package gui

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"mcconv/internal/anvil"
	"mcconv/internal/nbt"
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

// The chosen dimensions are sampled, in the old (DIM-1) and the 26.x
// (dimensions/minecraft/...) layout: here only the Nether is unfinished.
func TestSampleArchiveDimensions(t *testing.T) {
	region := func(status string) []byte {
		p := filepath.Join(t.TempDir(), "r.0.0.mca")
		w, err := anvil.CreateRegion(p)
		if err != nil {
			t.Fatal(err)
		}
		raw := nbt.Encode("", nbt.Compound{"Status": status}, nbt.BigEndian)
		if err := w.WriteCompressed(0, 0, anvil.CompressZlib(raw, 6)); err != nil {
			t.Fatal(err)
		}
		w.Close()
		b, _ := os.ReadFile(p)
		return b
	}
	full, noise := region("minecraft:full"), region("minecraft:noise")
	for _, c := range []struct{ name, over, nether string }{
		{"old", "W/region/", "W/DIM-1/region/"},
		{"26", "W/dimensions/minecraft/overworld/region/", "W/dimensions/minecraft/the_nether/region/"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "w.zip")
			f, _ := os.Create(p)
			zw := zip.NewWriter(f)
			for n, b := range map[string][]byte{"W/level.dat": []byte("x"), c.over + "r.0.0.mca": full, c.nether + "r.0.0.mca": noise} {
				w, _ := zw.Create(n)
				w.Write(b)
			}
			zw.Close()
			f.Close()
			if s, u := sampleArchive(p, []world.Dimension{world.Overworld}); s != 1 || u != 0 {
				t.Errorf("overworld: %d of %d unfinished", u, s)
			}
			if s, u := sampleArchive(p, []world.Dimension{world.Nether}); s != 1 || u != 1 {
				t.Errorf("nether: %d of %d unfinished", u, s)
			}
			if s, u := sampleArchive(p, []world.Dimension{world.Overworld, world.Nether}); s != 2 || u != 1 {
				t.Errorf("both: %d of %d unfinished", u, s)
			}
		})
	}
}
