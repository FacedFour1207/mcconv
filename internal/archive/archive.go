// Package archive reads and writes worlds packed in a file: .mcworld
// (Bedrock: a zip with the world files at the top) and .zip (a world folder
// zipped, often with the folder itself inside).
package archive

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/klauspost/compress/flate"
	"github.com/klauspost/compress/zip"
)

// ErrCanceled is returned when the cancel channel was closed.
var ErrCanceled = errors.New("canceled")

// IsArchive reports whether p is a .mcworld or .zip file.
func IsArchive(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".mcworld", ".zip":
	default:
		return false
	}
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

// World is a world found in an archive.
type World struct {
	Prefix  string // folder inside the archive ("" or "Name/")
	Edition string // "java" | "bedrock"
}

// Reader is an archive opened once to read several of its world's files:
// the zip's table of contents is read a single time.
type Reader struct {
	World World
	zr    *zip.ReadCloser
	names []string             // every entry, "/"-separated, in zip order
	files map[string]*zip.File // by that name (the first of duplicates)
}

// Open opens the archive and finds its world (see Find).
func Open(p string) (*Reader, error) {
	zr, err := zip.OpenReader(p)
	if err != nil {
		return nil, err
	}
	r := &Reader{zr: zr, files: make(map[string]*zip.File, len(zr.File))}
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		r.names = append(r.names, name)
		if _, dup := r.files[name]; !dup {
			r.files[name] = f
		}
	}
	if r.World, err = findWorld(r.names, p); err != nil {
		zr.Close()
		return nil, err
	}
	return r, nil
}

// Close closes the archive.
func (r *Reader) Close() error { return r.zr.Close() }

// ReadFile reads one file of the world (name relative to the world).
func (r *Reader) ReadFile(name string) ([]byte, error) {
	f, ok := r.files[r.World.Prefix+name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, 64<<20))
}

// List returns the names of the world's files (relative to the world).
func (r *Reader) List() []string {
	var out []string
	for _, name := range r.names {
		if strings.HasPrefix(name, r.World.Prefix) && !strings.HasSuffix(name, "/") {
			out = append(out, strings.TrimPrefix(name, r.World.Prefix))
		}
	}
	return out
}

// Find looks for the world: level.dat at the top or one folder down.
func Find(p string) (World, error) {
	r, err := Open(p)
	if err != nil {
		return World{}, err
	}
	defer r.Close()
	return r.World, nil
}

func findWorld(names []string, p string) (World, error) {
	best := ""
	found := false
	for _, name := range names {
		if path.Base(name) != "level.dat" {
			continue
		}
		dir := strings.TrimSuffix(name, "level.dat")
		if strings.Count(dir, "/") > 1 {
			continue // deeper than one folder
		}
		if !found || len(dir) < len(best) {
			best, found = dir, true
		}
	}
	if !found {
		return World{}, fmt.Errorf("%s has no Minecraft world (no level.dat at the top or in its folder)", filepath.Base(p))
	}
	w := World{Prefix: best, Edition: "java"}
	for _, name := range names {
		if strings.HasPrefix(name, best+"db/") {
			w.Edition = "bedrock"
			break
		}
	}
	return w, nil
}

// ReadFile reads one file of the world (name relative to the world).
func ReadFile(p string, w World, name string) ([]byte, error) {
	r, err := Open(p)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	r.World = w
	return r.ReadFile(name)
}

// Size is the unpacked size of the world.
func Size(p string) int64 {
	r, err := zip.OpenReader(p)
	if err != nil {
		return 0
	}
	defer r.Close()
	var n int64
	for _, f := range r.File {
		n = AddSize(n, f.UncompressedSize64)
	}
	return n
}

// AddSize adds a size an archive declares to n (>= 0) without overflowing:
// a crafted archive could declare sizes that wrap around to a small or
// negative total and pass the free space check.
func AddSize(n int64, size uint64) int64 {
	if size > uint64(math.MaxInt64-n) {
		return math.MaxInt64
	}
	return n + int64(size)
}

// SafePath cleans a path inside an archive ("/"-separated, relative to the
// world) and reports whether it stays inside: no "../", no absolute path,
// no drive.
func SafePath(rel string) (string, bool) {
	clean := path.Clean(strings.ReplaceAll(rel, "\\", "/"))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) || strings.Contains(clean, ":") {
		return "", false
	}
	return clean, true
}

// WorkDir is the folder next to the archive where it is unpacked; the world
// is WorkDir/world. It is kept while a generation of it can be continued.
func WorkDir(p string) string { return p + ".mcconv-unzip" }

// WorldDir is the unpacked world.
func WorldDir(p string) string { return filepath.Join(WorkDir(p), "world") }

const markerFile = "mcconv-unzip.json"

type marker struct {
	Size    int64 `json:"size"`
	ModTime int64 `json:"modTime"`
	Done    bool  `json:"done"`
}

func stamp(p string) marker {
	st, err := os.Stat(p)
	if err != nil {
		return marker{}
	}
	return marker{Size: st.Size(), ModTime: st.ModTime().UnixNano()}
}

// Unpacked reports whether the archive is already unpacked in WorkDir.
func Unpacked(p string) bool {
	b, err := os.ReadFile(filepath.Join(WorkDir(p), markerFile))
	if err != nil {
		return false
	}
	var m marker
	s := stamp(p)
	return json.Unmarshal(b, &m) == nil && m.Done && m.Size == s.Size && m.ModTime == s.ModTime
}

// Unpack unpacks the world of the archive into WorldDir (or keeps the one
// unpacked earlier) and returns that folder.
func Unpack(p string, cancel <-chan struct{}, progress func(done, total int64)) (string, error) {
	dst := WorldDir(p)
	if Unpacked(p) {
		return dst, nil
	}
	w, err := Find(p)
	if err != nil {
		return "", err
	}
	work := WorkDir(p)
	if err := os.RemoveAll(work); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return "", err
	}
	r, err := zip.OpenReader(p)
	if err != nil {
		return "", err
	}
	defer r.Close()
	var total, done int64
	for _, f := range r.File {
		total = AddSize(total, f.UncompressedSize64)
	}
	for _, f := range r.File {
		select {
		case <-cancel:
			return "", ErrCanceled
		default:
		}
		name := strings.ReplaceAll(f.Name, "\\", "/")
		if !strings.HasPrefix(name, w.Prefix) {
			continue
		}
		rel := strings.TrimPrefix(name, w.Prefix)
		if rel == "" || path.Base(rel) == "session.lock" {
			continue
		}
		// never write outside the folder ("../" in a crafted archive)
		clean, ok := SafePath(rel)
		if !ok {
			return "", fmt.Errorf("%s: unsafe path %q in the archive", filepath.Base(p), f.Name)
		}
		out := filepath.Join(dst, filepath.FromSlash(clean))
		if f.FileInfo().IsDir() || strings.HasSuffix(name, "/") {
			if err := os.MkdirAll(out, 0o755); err != nil {
				return "", err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return "", err
		}
		n, err := extractFile(f, out)
		if err != nil {
			return "", fmt.Errorf("unpack %s: %w", f.Name, err)
		}
		done += n
		if progress != nil {
			progress(done, total)
		}
	}
	m := stamp(p)
	m.Done = true
	b, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(work, markerFile), b, 0o644); err != nil {
		return "", err
	}
	if progress != nil {
		progress(total, total)
	}
	return dst, nil
}

func extractFile(f *zip.File, out string) (int64, error) {
	rc, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer rc.Close()
	w, err := os.Create(out)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(w, rc)
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	if err == nil && !f.Modified.IsZero() {
		os.Chtimes(out, f.Modified, f.Modified)
	}
	return n, err
}

// Pack writes the folder dir into the archive dst: with inner "" the files
// are at the top (.mcworld), else inside the folder inner (a Java world
// .zip that unpacks into its own folder). It writes dst through a
// temporary file, so a stopped run leaves no half archive.
func Pack(dir, dst, inner string, cancel <-chan struct{}, progress func(done, total int64)) error {
	var total int64
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				total += fi.Size()
			}
		}
		return nil
	})
	tmp := dst + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
			os.Remove(tmp)
		}
	}()
	zw := zip.NewWriter(f)
	// fast deflate: worlds are large and partly compressed already
	zw.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, flate.BestSpeed) })
	var done int64
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		select {
		case <-cancel:
			return ErrCanceled
		default:
		}
		rel, _ := filepath.Rel(dir, p)
		if rel == "." || d.Name() == "session.lock" {
			return nil
		}
		name := inner + filepath.ToSlash(rel)
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			_, err := zw.CreateHeader(&zip.FileHeader{Name: name + "/", Modified: fi.ModTime()})
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		h, err := zip.FileInfoHeader(fi)
		if err != nil {
			return err
		}
		h.Name, h.Method = name, zip.Deflate
		w, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		n, err := io.Copy(w, in)
		in.Close()
		done += n
		if progress != nil {
			progress(done, total)
		}
		return err
	})
	if err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	ok = true
	os.Remove(dst)
	if err := os.Rename(tmp, dst); err != nil {
		return err
	}
	if progress != nil {
		progress(total, total)
	}
	return nil
}

// List returns the names of the world's files (relative to the world).
func List(p string, w World) ([]string, error) {
	r, err := Open(p)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	r.World = w
	return r.List(), nil
}
