package update

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Mojang publishes no Java runtimes for Linux on ARM (a Raspberry Pi, for
// example). There mcconv downloads Eclipse Temurin, the free OpenJDK build
// of the Adoptium project, checked against the SHA-256 Adoptium lists.
const temurinAPI = "https://api.adoptium.net/v3/assets/latest/%d/hotspot?architecture=%s&image_type=jre&os=%s&vendor=eclipse"

// temurinArch is Adoptium's name for this CPU.
func temurinArch() string {
	switch runtime.GOARCH {
	case "amd64":
		return "x64"
	case "arm64":
		return "aarch64"
	case "386":
		return "x86-32"
	}
	return runtime.GOARCH // arm, ppc64le, s390x, riscv64
}

// replaced in tests
var temurinURL = func(major int) string {
	return fmt.Sprintf(temurinAPI, major, temurinArch(), runtime.GOOS)
}

// downloadTemurin installs the newest Temurin JRE <major> into dir (its
// bin/java directly below dir).
func downloadTemurin(dir string, major int, progress func(done, total int64)) error {
	b, err := httpGet(temurinURL(major))
	if err != nil {
		return err
	}
	var assets []struct {
		Binary struct {
			Package struct {
				Name     string `json:"name"`
				Link     string `json:"link"`
				Checksum string `json:"checksum"`
				Size     int64  `json:"size"`
			} `json:"package"`
		} `json:"binary"`
	}
	if err := json.Unmarshal(b, &assets); err != nil {
		return fmt.Errorf("Adoptium: %w", err)
	}
	if len(assets) == 0 || assets[0].Binary.Package.Link == "" {
		return fmt.Errorf("Adoptium has no Java %d for %s/%s", major, runtime.GOOS, temurinArch())
	}
	pkg := assets[0].Binary.Package
	if len(pkg.Checksum) != 64 {
		return errors.New("Adoptium lists no SHA-256 for " + pkg.Name)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	arc := dir + ".tar.gz"
	err = downloadHashed(pkg.Link, arc, strings.ToLower(pkg.Checksum), sha256.New, func(n int64) { progress(n, pkg.Size) })
	if err != nil {
		return err
	}
	defer os.Remove(arc)
	tmp := dir + ".part"
	os.RemoveAll(tmp)
	if err := untarGz(arc, tmp); err != nil {
		os.RemoveAll(tmp)
		return err
	}
	os.RemoveAll(dir)
	return os.Rename(tmp, dir)
}

// untarGz unpacks a .tar.gz into dst, leaving out the single top folder
// (jdk-25...-jre/). Nothing is written outside dst.
func untarGz(arc, dst string) error {
	f, err := os.Open(arc)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(filepath.ToSlash(h.Name), "./")
		_, rest, ok := strings.Cut(name, "/")
		if !ok || rest == "" {
			continue // the top folder itself
		}
		rel := filepath.FromSlash(strings.TrimSuffix(rest, "/"))
		if !filepath.IsLocal(rel) {
			return fmt.Errorf("unsafe path in the archive: %s", h.Name)
		}
		p := filepath.Join(dst, rel)
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(p, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(0o644)
			if h.Mode&0o111 != 0 {
				mode = 0o755
			}
			out, err := os.OpenFile(p, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
			if err != nil {
				return err
			}
			_, err = io.Copy(out, tr)
			if cerr := out.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		case tar.TypeSymlink:
			// links must stay inside the runtime
			if strings.HasPrefix(h.Linkname, "/") || filepath.IsAbs(h.Linkname) || !filepath.IsLocal(filepath.Join(filepath.Dir(rel), h.Linkname)) {
				return fmt.Errorf("unsafe link in the archive: %s -> %s", h.Name, h.Linkname)
			}
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return err
			}
			if runtime.GOOS != "windows" {
				if err := os.Symlink(h.Linkname, p); err != nil {
					return err
				}
			}
		}
	}
}
