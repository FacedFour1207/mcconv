package gui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"mcconv/internal/archive"
)

// TestArchiveJob converts a zipped Java world through App with a built
// mcconv.exe (MCCONV_EXE) and MCCONV_ZIP_WORLD (a .zip with the world one
// folder down).
func TestArchiveJob(t *testing.T) {
	exe, zipWorld := os.Getenv("MCCONV_EXE"), os.Getenv("MCCONV_ZIP_WORLD")
	if exe == "" || zipWorld == "" {
		t.Skip("MCCONV_EXE or MCCONV_ZIP_WORLD not set")
	}
	src := filepath.Join(t.TempDir(), "w.zip")
	b, err := os.ReadFile(zipWorld)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(src, b, 0o644)
	events := make(chan map[string]any, 4096)
	a := newApp(func(ev map[string]any) { events <- ev })
	a.exe, _ = filepath.Abs(exe)
	a.dataDir = t.TempDir()
	w, err := a.Inspect(src)
	if err != nil || !w.Archive || w.Edition != "java" {
		t.Fatalf("inspect: %+v %v", w, err)
	}
	t.Logf("inspected: %s (%s %s)", w.Name, w.Edition, w.Version)
	root := filepath.Join(t.TempDir(), "minecraftWorlds")
	os.MkdirAll(root, 0o755)
	out, err := a.Start(StartRequest{Source: src, Target: "bedrock", Name: w.Name, DestRoot: root, Dims: []string{"overworld", "nether", "end"}, Compression: 1})
	if err != nil {
		t.Fatal(err)
	}
	unpackSeen := false
	for {
		select {
		case ev := <-events:
			if ev["t"] == "step" && ev["s"] == "unzip" {
				unpackSeen = true
			}
			if ev["t"] == "exit" {
				if ev["ok"] != true {
					t.Fatalf("job failed: %v", ev)
				}
				if !unpackSeen {
					t.Error("no unpack progress")
				}
				if _, err := os.Stat(filepath.Join(out, "db")); err != nil {
					t.Error("no converted world:", err)
				}
				if _, err := os.Stat(archive.WorkDir(src)); err == nil {
					t.Error("the unpacked copy was left")
				}
				return
			}
		case <-time.After(5 * time.Minute):
			t.Fatal("timeout")
		}
	}
}
