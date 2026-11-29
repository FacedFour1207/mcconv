package gui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"mcconv/internal/archive"
)

func TestExport(t *testing.T) {
	dir := t.TempDir()
	w := filepath.Join(dir, "conv")
	os.MkdirAll(filepath.Join(w, "region"), 0o755)
	os.WriteFile(filepath.Join(w, "level.dat"), []byte("J"), 0o644)
	os.WriteFile(filepath.Join(w, "region", "r.0.0.mca"), make([]byte, 100000), 0o644)
	events := make(chan map[string]any, 100)
	a := newApp(func(ev map[string]any) { events <- ev })

	// canceled dialog: nothing happens
	if p, err := a.Export(w, "java", "My World", func(string, string) string { return "" }); p != "" || err != nil {
		t.Fatalf("canceled: %q %v", p, err)
	}
	var gotName, gotExt string
	dst := filepath.Join(dir, "My World.zip")
	p, err := a.Export(w, "java", "My World", func(n, e string) string { gotName, gotExt = n, e; return dst })
	if err != nil || p != dst {
		t.Fatalf("export: %q %v", p, err)
	}
	if gotName != "My World.zip" || gotExt != "zip" {
		t.Errorf("dialog got %q %q", gotName, gotExt)
	}
	for {
		select {
		case ev := <-events:
			switch ev["t"] {
			case "packerr":
				t.Fatal(ev["m"])
			case "packed":
				fw, err := archive.Find(dst)
				if err != nil || fw.Prefix != "My World/" || fw.Edition != "java" {
					t.Fatalf("packed zip: %+v %v", fw, err)
				}
				return
			}
		case <-time.After(30 * time.Second):
			t.Fatal("timeout")
		}
	}
}
