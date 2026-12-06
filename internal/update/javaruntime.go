package update

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

// Mojang's Java runtimes (the ones the official launcher installs), used
// when no suitable Java is installed.
var javaRuntimeIndex = "https://launchermeta.mojang.com/v1/products/java-runtime/2ec0cc96c44e5a76b9c8b7c39df7210883d12871/all.json"

// runtimePlatform is Mojang's name for this system, "" where Mojang has no
// runtimes (Linux on ARM, e.g. a Raspberry Pi): Eclipse Temurin is used
// there (temurin.go).
func runtimePlatform() string {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "windows/amd64":
		return "windows-x64"
	case "windows/arm64":
		return "windows-arm64"
	case "windows/386":
		return "windows-x86"
	case "darwin/arm64":
		return "mac-os-arm64"
	case "darwin/amd64":
		return "mac-os"
	case "linux/386":
		return "linux-i386"
	case "linux/amd64":
		return "linux"
	}
	return ""
}

// ownRuntimeJava is the java executable of a runtime downloaded by mcconv.
func ownRuntimeJava(dataDir, component string) string {
	exe := "java"
	if runtime.GOOS == "windows" {
		exe = "java.exe"
	}
	if runtimePlatform() == "" {
		// its own folder: an x64 runtime from older versions may sit in
		// runtime/<component> and cannot start here
		component = "temurin-" + component
	}
	return filepath.Join(dataDir, "runtime", component, "bin", exe)
}

type runtimeFile struct {
	Type       string `json:"type"` // file, directory, link
	Executable bool   `json:"executable"`
	Target     string `json:"target"`
	Downloads  struct {
		Raw struct {
			SHA1 string `json:"sha1"`
			Size int64  `json:"size"`
			URL  string `json:"url"`
		} `json:"raw"`
	} `json:"downloads"`
}

// downloadRuntime installs Mojang's Java runtime <component> into
// dataDir/runtime/<component>, or Temurin's Java <major> where Mojang has
// none (see ownRuntimeJava).
func downloadRuntime(dataDir, component string, major int, progress func(done, total int64)) error {
	if runtimePlatform() == "" {
		return downloadTemurin(filepath.Dir(filepath.Dir(ownRuntimeJava(dataDir, component))), major, progress)
	}
	b, err := httpGet(javaRuntimeIndex)
	if err != nil {
		return err
	}
	var index map[string]map[string][]struct {
		Manifest struct {
			SHA1 string `json:"sha1"`
			URL  string `json:"url"`
		} `json:"manifest"`
		Version struct {
			Name string `json:"name"`
		} `json:"version"`
	}
	if err := json.Unmarshal(b, &index); err != nil {
		return err
	}
	l := index[runtimePlatform()][component]
	if len(l) == 0 {
		return fmt.Errorf("Mojang has no Java runtime %s for %s", component, runtimePlatform())
	}
	mb, err := httpGet(l[0].Manifest.URL)
	if err != nil {
		return err
	}
	if sha1Hex(mb) != l[0].Manifest.SHA1 {
		return fmt.Errorf("%s: checksum mismatch", l[0].Manifest.URL)
	}
	var man struct {
		Files map[string]runtimeFile `json:"files"`
	}
	if err := json.Unmarshal(mb, &man); err != nil {
		return err
	}
	final := filepath.Join(dataDir, "runtime", component)
	// what an earlier, broken run received is kept in tmp: files whose
	// checksum matches are not downloaded again
	tmp := final + ".part"
	var paths []string
	var total int64
	for p, f := range man.Files {
		// the manifest names paths inside the runtime; anything else (a
		// tampered answer) is refused
		if !filepath.IsLocal(filepath.FromSlash(p)) || strings.Contains(p, "\\") {
			return fmt.Errorf("Java runtime manifest: unsafe path %q", p)
		}
		if f.Type == "link" && (path.IsAbs(f.Target) || !filepath.IsLocal(filepath.FromSlash(path.Join(path.Dir(p), f.Target)))) {
			return fmt.Errorf("Java runtime manifest: unsafe link %q -> %q", p, f.Target)
		}
		switch f.Type {
		case "directory":
			if err := os.MkdirAll(filepath.Join(tmp, filepath.FromSlash(p)), 0o755); err != nil {
				return err
			}
		case "file":
			paths = append(paths, p)
			total += f.Downloads.Raw.Size
		}
	}
	sort.Strings(paths)
	var (
		done     atomic.Int64
		firstErr error
		errOnce  sync.Once
		wg       sync.WaitGroup
		next     atomic.Int64
	)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1)) - 1
				if i >= len(paths) {
					return
				}
				f := man.Files[paths[i]]
				dst := filepath.Join(tmp, filepath.FromSlash(paths[i]))
				if fileSHA1(dst) == f.Downloads.Raw.SHA1 {
					progress(done.Add(f.Downloads.Raw.Size), total)
					continue
				}
				var last int64
				err := downloadChecked(f.Downloads.Raw.URL, dst, f.Downloads.Raw.SHA1, func(n int64) {
					progress(done.Add(n-last), total)
					last = n
				})
				if err == nil && f.Executable && runtime.GOOS != "windows" {
					err = os.Chmod(dst, 0o755)
				}
				if err != nil {
					errOnce.Do(func() { firstErr = err })
					return
				}
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return firstErr // tmp is kept for the next run
	}
	// files of an older runtime left in tmp are not part of this one
	filepath.WalkDir(tmp, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(tmp, p)
		if err != nil {
			return nil
		}
		if f, ok := man.Files[filepath.ToSlash(rel)]; !ok || f.Type != "file" {
			os.Remove(p)
		}
		return nil
	})
	if runtime.GOOS != "windows" {
		for p, f := range man.Files {
			if f.Type == "link" {
				os.Symlink(f.Target, filepath.Join(tmp, filepath.FromSlash(p)))
			}
		}
	}
	os.RemoveAll(final)
	return os.Rename(tmp, final)
}
