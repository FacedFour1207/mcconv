package gui

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// A browser does not tell where a dropped file is, so the page sends the
// whole file to mcconv (minutes for a few GB on a Raspberry Pi's SD card).
// Before that, the page asks mcconv to look for the same file in the usual
// places: same name, size and time, and the same last bytes. When it is
// found, the world is opened from there, as with "Open a file".

const (
	dropTailMax   = 64 << 10 // the last bytes the page sends
	dropFindDepth = 3        // folders below each place
	dropFindMax   = 50000    // entries looked at, at most
	dropFindTime  = 3 * time.Second
)

// findDrop answers {"path": ...} for /find-drop?name=&size=&mtime= (the
// body is the end of the file), or 404 when the file was not found.
func (s *webServer) findDrop(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	size, err1 := strconv.ParseInt(r.URL.Query().Get("size"), 10, 64)
	mtime, _ := strconv.ParseInt(r.URL.Query().Get("mtime"), 10, 64)
	tail, err2 := io.ReadAll(io.LimitReader(r.Body, dropTailMax+1))
	if err1 != nil || err2 != nil || size <= 0 || len(tail) > dropTailMax || int64(len(tail)) != min(size, dropTailMax) ||
		name == "" || name != filepath.Base(name) {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p := findFile(dropDirs(), name, size, mtime, tail)
	if p == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"path": p})
}

// replaced in tests
var dropDirs = dropSearchDirs

// dropSearchDirs are the places a dropped file is looked for, the likeliest
// first: next to mcconv, the folder it was started in, the desktop /
// downloads / documents folders, the home folder and removable drives.
func dropSearchDirs() []string {
	var dirs []string
	if exe, err := os.Executable(); err == nil {
		if e, err := filepath.EvalSymlinks(exe); err == nil {
			exe = e
		}
		dirs = append(dirs, filepath.Dir(exe))
	}
	if wd, err := os.Getwd(); err == nil {
		dirs = append(dirs, wd)
	}
	home, _ := os.UserHomeDir()
	if home != "" {
		dirs = append(dirs, xdgUserDirs(home)...)
		for _, d := range []string{"Downloads", "Desktop", "Documents", "ダウンロード", "デスクトップ", "ドキュメント"} {
			dirs = append(dirs, filepath.Join(home, d))
		}
		dirs = append(dirs, home)
	}
	if u := os.Getenv("USER"); u != "" && filepath.Base(u) == u {
		dirs = append(dirs, filepath.Join("/media", u), filepath.Join("/run/media", u))
	}
	return dirs
}

// xdgUserDirs reads the desktop, download and documents folders of
// ~/.config/user-dirs.dirs (their names depend on the language).
func xdgUserDirs(home string) []string {
	conf := os.Getenv("XDG_CONFIG_HOME")
	if conf == "" || !filepath.IsAbs(conf) {
		conf = filepath.Join(home, ".config")
	}
	f, err := os.Open(filepath.Join(conf, "user-dirs.dirs"))
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if !ok || (k != "XDG_DOWNLOAD_DIR" && k != "XDG_DESKTOP_DIR" && k != "XDG_DOCUMENTS_DIR") {
			continue
		}
		v = strings.Trim(v, `"`)
		if rest, ok := strings.CutPrefix(v, "$HOME"); ok {
			v = home + rest
		}
		if filepath.IsAbs(v) {
			out = append(out, filepath.Clean(v))
		}
	}
	return out
}

// findFile looks in dirs (and dropFindDepth folders below them, hidden
// folders skipped) for a file named name of size bytes, changed at mtime
// (milliseconds, 0 = not known; a file system may keep only 2 seconds),
// that ends with tail. "" when none is found within the limits.
func findFile(dirs []string, name string, size, mtime int64, tail []byte) string {
	seen := map[string]bool{}
	looked := 0
	deadline := time.Now().Add(dropFindTime)
	type item struct {
		dir   string
		depth int
	}
	var queue []item
	for _, d := range dirs {
		if d == "" {
			continue
		}
		if a, err := filepath.Abs(d); err == nil {
			queue = append(queue, item{a, 0})
		}
	}
	// breadth first, so a file near a place is found before deep folders
	for len(queue) > 0 && looked < dropFindMax && time.Now().Before(deadline) {
		it := queue[0]
		queue = queue[1:]
		if seen[it.dir] {
			continue
		}
		seen[it.dir] = true
		entries, err := os.ReadDir(it.dir)
		if err != nil {
			continue
		}
		looked += len(entries)
		for _, e := range entries {
			p := filepath.Join(it.dir, e.Name())
			switch {
			case e.IsDir():
				if it.depth < dropFindDepth && !strings.HasPrefix(e.Name(), ".") {
					queue = append(queue, item{p, it.depth + 1})
				}
			case e.Name() == name && sameFile(p, size, mtime, tail):
				return p
			}
		}
	}
	return ""
}

func sameFile(p string, size, mtime int64, tail []byte) bool {
	st, err := os.Stat(p)
	if err != nil || !st.Mode().IsRegular() || st.Size() != size {
		return false
	}
	if d := st.ModTime().UnixMilli() - mtime; mtime > 0 && (d > 2000 || d < -2000) {
		return false
	}
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	b := make([]byte, len(tail))
	if _, err := f.ReadAt(b, size-int64(len(tail))); err != nil {
		return false
	}
	return bytes.Equal(b, tail)
}
