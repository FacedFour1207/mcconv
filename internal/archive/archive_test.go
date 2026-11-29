package archive

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/klauspost/compress/zip"
)

func writeZip(t *testing.T, p string, files map[string]string) {
	t.Helper()
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	zw.Close()
	f.Close()
}

func TestFindAndUnpack(t *testing.T) {
	dir := t.TempDir()
	// a .mcworld: world files at the top
	mc := filepath.Join(dir, "a.mcworld")
	writeZip(t, mc, map[string]string{"level.dat": "B", "db/CURRENT": "x", "levelname.txt": "A"})
	w, err := Find(mc)
	if err != nil || w.Prefix != "" || w.Edition != "bedrock" {
		t.Fatalf("mcworld: %+v %v", w, err)
	}
	// a zip with the world folder inside (one level down), and a deeper decoy
	z := filepath.Join(dir, "b.zip")
	writeZip(t, z, map[string]string{"My World/level.dat": "J", "My World/region/r.0.0.mca": "R", "My World/session.lock": "L",
		"My World/backup/old/level.dat": "decoy"})
	w, err = Find(z)
	if err != nil || w.Prefix != "My World/" || w.Edition != "java" {
		t.Fatalf("zip: %+v %v", w, err)
	}
	if b, err := ReadFile(z, w, "level.dat"); err != nil || string(b) != "J" {
		t.Fatalf("ReadFile: %q %v", b, err)
	}
	got, err := Unpack(z, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got != WorldDir(z) {
		t.Errorf("dir %s", got)
	}
	for name, want := range map[string]string{"level.dat": "J", "region/r.0.0.mca": "R", "backup/old/level.dat": "decoy"} {
		b, err := os.ReadFile(filepath.Join(got, filepath.FromSlash(name)))
		if err != nil || string(b) != want {
			t.Errorf("%s: %q %v", name, b, err)
		}
	}
	if _, err := os.Stat(filepath.Join(got, "session.lock")); err == nil {
		t.Error("session.lock unpacked")
	}
	if !Unpacked(z) {
		t.Error("not marked as unpacked")
	}
	// too deep: not a world
	d := filepath.Join(dir, "c.zip")
	writeZip(t, d, map[string]string{"a/b/level.dat": "x"})
	if _, err := Find(d); err == nil {
		t.Error("a world two folders down was accepted")
	}
	// a crafted path must not escape
	e := filepath.Join(dir, "evil.zip")
	writeZip(t, e, map[string]string{"level.dat": "J", "../escape.txt": "x"})
	if _, err := Unpack(e, nil, nil); err == nil {
		t.Error("an archive with ../ was unpacked")
	}
	if _, err := os.Stat(filepath.Join(dir, "escape.txt")); err == nil {
		t.Error("a file was written outside the folder")
	}
}

func TestPack(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "w")
	os.MkdirAll(filepath.Join(src, "db"), 0o755)
	os.WriteFile(filepath.Join(src, "level.dat"), bytes.Repeat([]byte("L"), 5000), 0o644)
	os.WriteFile(filepath.Join(src, "db", "CURRENT"), []byte("MANIFEST"), 0o644)
	for _, inner := range []string{"", "World/"} {
		out := filepath.Join(dir, "out"+inner[:min(len(inner), 1)]+".zip")
		if err := Pack(src, out, inner, nil, nil); err != nil {
			t.Fatal(err)
		}
		w, err := Find(out)
		if err != nil || w.Prefix != inner || w.Edition != "bedrock" {
			t.Fatalf("packed %q: %+v %v", inner, w, err)
		}
		if b, err := ReadFile(out, w, "db/CURRENT"); err != nil || string(b) != "MANIFEST" {
			t.Errorf("packed %q: %q %v", inner, b, err)
		}
		if _, err := os.Stat(out + ".part"); err == nil {
			t.Error("temporary file left")
		}
	}
}
