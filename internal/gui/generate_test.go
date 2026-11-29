package gui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"mcconv/internal/update"
)

// TestGeneratePauseCancel pauses and cancels a real generation through App
// (needs a built mcconv.exe, an unfinished Java world and a data folder;
// the server is downloaded there if missing):
//
//	MCCONV_EXE=... MCCONV_GEN_WORLD=... MCCONV_GEN_DATA=... go test ./internal/gui -run TestGeneratePauseCancel -v
func TestGeneratePauseCancel(t *testing.T) {
	exe, world, data := os.Getenv("MCCONV_EXE"), os.Getenv("MCCONV_GEN_WORLD"), os.Getenv("MCCONV_GEN_DATA")
	if exe == "" || world == "" || data == "" {
		t.Skip("MCCONV_EXE, MCCONV_GEN_WORLD or MCCONV_GEN_DATA not set")
	}
	src := filepath.Join(t.TempDir(), "src")
	if err := copyTree(world, src); err != nil {
		t.Fatal(err)
	}
	gen := update.GenerateDir(src)
	events := make(chan map[string]any, 1024)
	a := newApp(func(ev map[string]any) { events <- ev })
	a.exe, _ = filepath.Abs(exe)
	a.dataDir, _ = filepath.Abs(data)
	req := StartRequest{Source: src, Target: "bedrock", Name: "gen", DestRoot: t.TempDir(), Dims: []string{"overworld"},
		Compression: 1, Generate: true, AcceptEULA: true}
	// run starts a job and calls stop once the generation has started
	run := func(stop func()) (string, map[string]any) {
		out, err := a.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		stopped := false
		deadline := time.After(10 * time.Minute)
		for {
			select {
			case ev := <-events:
				if ev["t"] == "step" && ev["s"] == "generate" && !stopped {
					stop()
					stopped = true
				}
				if ev["t"] == "exit" {
					if !stopped {
						t.Fatalf("finished before it could be stopped: %v", ev)
					}
					return out, ev
				}
			case <-deadline:
				t.Fatal("timeout")
			}
		}
	}

	out, ev := run(a.Pause)
	if ev["paused"] != true || ev["canceled"] != true {
		t.Fatalf("pause: %v", ev)
	}
	if fileExists(out) {
		t.Error("pause left the partial output")
	}
	st := update.ReadGenerateState(gen)
	if st == nil || st.Finished {
		t.Fatalf("pause did not keep the progress: %+v", st)
	}
	t.Logf("paused with %d of %d tiles saved", len(st.Done), st.Total)

	out, ev = run(a.Cancel)
	if ev["paused"] == true || ev["canceled"] != true {
		t.Fatalf("cancel: %v", ev)
	}
	if fileExists(out) || fileExists(gen) {
		t.Errorf("cancel left output %v / generated copy %v", fileExists(out), fileExists(gen))
	}
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if fi.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
}
