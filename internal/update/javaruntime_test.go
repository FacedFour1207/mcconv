package update

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// A runtime download that breaks keeps what came: the next run downloads
// only the missing files, and drops files the runtime no longer has.
func TestRuntimeDownloadContinues(t *testing.T) {
	if runtimePlatform() == "" {
		t.Skip("no Mojang runtime for this system")
	}
	files := map[string]string{"bin/java": "java!", "lib/a": "aaaa", "lib/b": "bbbb"}
	var mu sync.Mutex
	asked := map[string]int{}
	var broken atomic.Bool
	broken.Store(true)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index":
			man := "/manifest"
			sum := sha1.Sum(manifest(srv.URL, files))
			json.NewEncoder(w).Encode(map[string]map[string][]any{runtimePlatform(): {"java-runtime-test": {
				map[string]any{"manifest": map[string]string{"sha1": hex.EncodeToString(sum[:]), "url": srv.URL + man}}}}})
		case "/manifest":
			w.Write(manifest(srv.URL, files))
		default:
			name := strings.TrimPrefix(r.URL.Path, "/f/")
			mu.Lock()
			asked[name]++
			mu.Unlock()
			if name == "lib/b" && broken.Load() {
				http.NotFound(w, r) // not retried
				return
			}
			w.Write([]byte(files[name]))
		}
	}))
	defer srv.Close()
	old := javaRuntimeIndex
	javaRuntimeIndex = srv.URL + "/index"
	defer func() { javaRuntimeIndex = old }()

	data := t.TempDir()
	stale := filepath.Join(data, "runtime", "java-runtime-test.part", "lib", "old")
	os.MkdirAll(filepath.Dir(stale), 0o755)
	os.WriteFile(stale, []byte("from an older runtime"), 0o644)

	if err := downloadRuntime(data, "java-runtime-test", 0, func(int64, int64) {}); err == nil {
		t.Fatal("no error although a file was missing")
	}
	broken.Store(false)
	var last, total int64
	// the files come at the same time: the progress is called from each
	if err := downloadRuntime(data, "java-runtime-test", 0, func(d, n int64) { mu.Lock(); last, total = max(last, d), n; mu.Unlock() }); err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		if b, err := os.ReadFile(filepath.Join(data, "runtime", "java-runtime-test", filepath.FromSlash(name))); err != nil || string(b) != want {
			t.Errorf("%s: %q %v", name, b, err)
		}
		n := 1
		if name == "lib/b" {
			n = 2
		}
		if asked[name] != n {
			t.Errorf("%s was asked for %d times, want %d", name, asked[name], n)
		}
	}
	if _, err := os.Stat(filepath.Join(data, "runtime", "java-runtime-test", "lib", "old")); !os.IsNotExist(err) {
		t.Errorf("the older runtime's file is left: %v", err)
	}
	if last != total {
		t.Errorf("progress ended at %d of %d", last, total)
	}
}

func manifest(base string, files map[string]string) []byte {
	m := map[string]any{}
	for name, body := range files {
		s := sha1.Sum([]byte(body))
		f := map[string]any{"type": "file", "downloads": map[string]any{"raw": map[string]any{"sha1": hex.EncodeToString(s[:]), "size": len(body), "url": base + "/f/" + name}}}
		m[name] = f
	}
	m["lib"] = map[string]any{"type": "directory"}
	b, _ := json.Marshal(map[string]any{"files": m})
	return b
}
