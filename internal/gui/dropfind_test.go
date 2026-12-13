package gui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A dropped file is found where it is when name, size, time and end match.
func TestFindFile(t *testing.T) {
	root := t.TempDir()
	body := bytes.Repeat([]byte("Steve's world "), 10000) // 140 000 bytes
	tail := body[len(body)-dropTailMax:]
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	put := func(rel string, b []byte) string {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, b, 0o644)
		os.Chtimes(p, at, at)
		return p
	}
	other := append(bytes.Clone(body[:len(body)-1]), '!') // same size, other end
	put("a/world.zip", other)
	want := put("b/c/world.zip", body)
	put(".hidden/world.zip", body)
	deep := put("x/y/z/w/v/deep.zip", body)

	size, ms := int64(len(body)), at.UnixMilli()
	if got := findFile([]string{root}, "world.zip", size, ms, tail); got != want {
		t.Errorf("found %q, want %q", got, want)
	}
	// time off by a second (a FAT drive keeps 2 seconds): still the same
	if got := findFile([]string{root}, "world.zip", size, ms+1000, tail); got != want {
		t.Errorf("1 s off: %q", got)
	}
	for _, c := range []struct {
		why  string
		name string
		size int64
		ms   int64
		tail []byte
	}{
		{"other time", "world.zip", size, ms + 60000, tail},
		{"other size", "world.zip", size + 1, ms, tail},
		{"other end", "world.zip", size, ms, append([]byte{'?'}, tail[1:]...)},
		{"too deep", filepath.Base(deep), size, ms, tail},
		{"missing", "none.zip", size, ms, tail},
	} {
		if got := findFile([]string{root}, c.name, c.size, c.ms, c.tail); got != "" {
			t.Errorf("%s: found %q", c.why, got)
		}
	}
	// the deep one is found from a place nearer to it
	if got := findFile([]string{filepath.Join(root, "x", "y")}, filepath.Base(deep), size, ms, tail); got != deep {
		t.Errorf("nearer place: %q", got)
	}
	// no time known: name, size and end decide
	if got := findFile([]string{root}, "world.zip", size, 0, tail); got != want {
		t.Errorf("no time: %q", got)
	}
}

func TestXDGUserDirs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", "")
	os.MkdirAll(filepath.Join(home, ".config"), 0o755)
	os.WriteFile(filepath.Join(home, ".config", "user-dirs.dirs"), []byte(
		"# comment\nXDG_DESKTOP_DIR=\"$HOME/デスクトップ\"\nXDG_DOWNLOAD_DIR=\"$HOME/ダウンロード\"\nXDG_MUSIC_DIR=\"$HOME/Music\"\n"), 0o644)
	got := xdgUserDirs(home)
	if len(got) != 2 || got[0] != filepath.Join(home, "デスクトップ") || got[1] != filepath.Join(home, "ダウンロード") {
		t.Errorf("%v", got)
	}
}

// The page gets the path of a dropped file mcconv finds, and 404 otherwise.
func TestWebFindDrop(t *testing.T) {
	_, base, c, _ := startWeb(t)
	dir := t.TempDir()
	body := []byte("PK world data")
	p := filepath.Join(dir, "Alex.zip")
	os.WriteFile(p, body, 0o644)
	st, _ := os.Stat(p)
	old := dropDirs
	dropDirs = func() []string { return []string{dir} }
	t.Cleanup(func() { dropDirs = old })

	ask := func(name string, size int, tail []byte) (int, string) {
		req, _ := http.NewRequest("POST", fmt.Sprintf("%s/find-drop?name=%s&size=%d&mtime=%d", base, name, size, st.ModTime().UnixMilli()), bytes.NewReader(tail))
		req.Header.Set("X-Mcconv", "1")
		r, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		var out struct{ Path string }
		json.NewDecoder(r.Body).Decode(&out)
		return r.StatusCode, out.Path
	}
	if code, got := ask("Alex.zip", len(body), body); code != 200 || got != p {
		t.Errorf("found: %d %q", code, got)
	}
	if code, _ := ask("Alex.zip", len(body), []byte("PK world dat!")); code != 404 {
		t.Errorf("other content: %d", code)
	}
	if code, _ := ask("..%2FAlex.zip", len(body), body); code != 400 {
		t.Errorf("name with a path: %d", code)
	}
	if code, _ := ask("Alex.zip", len(body), body[1:]); code != 400 {
		t.Errorf("short end: %d", code)
	}
}
