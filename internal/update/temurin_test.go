package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func tarGz(t *testing.T, files map[string]string, links map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: "jdk-25-jre/", Typeflag: tar.TypeDir, Mode: 0o755})
	for name, body := range files {
		mode := int64(0o644)
		if strings.Contains(name, "/bin/") {
			mode = 0o755
		}
		tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: mode, Size: int64(len(body))})
		tw.Write([]byte(body))
	}
	for name, to := range links {
		tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeSymlink, Linkname: to})
	}
	tw.Close()
	gz.Close()
	return b.Bytes()
}

func TestDownloadTemurin(t *testing.T) {
	arc := tarGz(t, map[string]string{
		"jdk-25-jre/release":  "JAVA_VERSION=\"25.0.1\"\nOS_ARCH=\"" + map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH] + "\"\n",
		"jdk-25-jre/bin/java": "#!/bin/sh\n",
	}, map[string]string{"jdk-25-jre/legal/java.base/LICENSE": "../../release"})
	sum := sha256.Sum256(arc)
	good := hex.EncodeToString(sum[:])
	var checksum string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/jre.tar.gz" {
			w.Write(arc)
			return
		}
		fmt.Fprintf(w, `[{"binary":{"package":{"name":"jre.tar.gz","link":"http://%s/jre.tar.gz","checksum":"%s","size":%d}}}]`, r.Host, checksum, len(arc))
	}))
	defer srv.Close()
	old := temurinURL
	temurinURL = func(int) string { return srv.URL + "/api" }
	defer func() { temurinURL = old }()

	dir := filepath.Join(t.TempDir(), "runtime", "temurin-java-runtime-epsilon")
	checksum = strings.Repeat("0", 64)
	if err := downloadTemurin(dir, 25, func(int64, int64) {}); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("a wrong checksum: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("installed although the checksum was wrong: %v", err)
	}
	checksum = good
	var last int64
	if err := downloadTemurin(dir, 25, func(d, total int64) { last = d }); err != nil {
		t.Fatal(err)
	}
	if last != int64(len(arc)) {
		t.Errorf("progress ended at %d of %d", last, len(arc))
	}
	java := filepath.Join(dir, "bin", "java")
	if got := javaMajor(java); got != 25 {
		t.Errorf("javaMajor of the installed runtime = %d", got)
	}
	if _, err := os.Stat(dir + ".tar.gz"); !os.IsNotExist(err) {
		t.Errorf("the archive was left behind: %v", err)
	}
}

func TestUntarRefusesEscapes(t *testing.T) {
	for _, c := range []struct {
		files, links map[string]string
	}{
		{files: map[string]string{"jdk/../../evil": "x"}},
		{links: map[string]string{"jdk/lib/x": "../../../etc/passwd"}},
		{links: map[string]string{"jdk/lib/x": "/etc/passwd"}},
	} {
		p := filepath.Join(t.TempDir(), "a.tar.gz")
		os.WriteFile(p, tarGz(t, c.files, c.links), 0o644)
		if err := untarGz(p, filepath.Join(t.TempDir(), "out")); err == nil {
			t.Errorf("%v %v: unpacked", c.files, c.links)
		}
	}
}

func TestJavaMajorArch(t *testing.T) {
	other := "aarch64"
	if runtime.GOARCH == "arm64" {
		other = "x86_64"
	}
	for _, c := range []struct {
		release string
		want    int
	}{
		{`JAVA_VERSION="25.0.1"`, 25},                             // Mojang's runtimes name no CPU
		{"JAVA_VERSION=\"21.0.2\"\nOS_ARCH=\"" + other + "\"", 0}, // another CPU
		{"JAVA_VERSION=\"21.0.2\"\nOS_ARCH=\"riscv-future\"", 21}, // unknown name: accepted
	} {
		dir := t.TempDir()
		os.MkdirAll(filepath.Join(dir, "bin"), 0o755)
		os.WriteFile(filepath.Join(dir, "release"), []byte(c.release+"\n"), 0o644)
		if got := javaMajor(filepath.Join(dir, "bin", "java")); got != c.want {
			t.Errorf("%q: %d, want %d", c.release, got, c.want)
		}
	}
}

// /usr/bin/java is a link into the real runtime, whose release file is read
func TestJavaMajorFollowsLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need extra rights on Windows")
	}
	dir := t.TempDir()
	jvm := filepath.Join(dir, "lib", "jvm", "java-25")
	os.MkdirAll(filepath.Join(jvm, "bin"), 0o755)
	os.WriteFile(filepath.Join(jvm, "release"), []byte(`JAVA_VERSION="25.0.1"`), 0o644)
	os.WriteFile(filepath.Join(jvm, "bin", "java"), nil, 0o755)
	os.MkdirAll(filepath.Join(dir, "bin"), 0o755)
	link := filepath.Join(dir, "bin", "java")
	if err := os.Symlink(filepath.Join(jvm, "bin", "java"), link); err != nil {
		t.Fatal(err)
	}
	if got := javaMajor(link); got != 25 {
		t.Errorf("javaMajor through a link = %d", got)
	}
}
