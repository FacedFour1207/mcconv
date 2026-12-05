package update

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Old Java worlds (saved before the oldest format mcconv reads) are
// upgraded with the official Minecraft server: a copy of the world is
// opened with --forceUpgrade, which runs the game's own data fixers on every
// chunk. The original world is not changed.

const versionManifest = "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"

// UpgradeOptions configures UpgradeWorld.
type UpgradeOptions struct {
	DataDir string // cache for the server jar and the Java runtime
	Version string // game version whose server upgrades the world ("26.3")
	WorkDir string // folder for the copy; created, must not exist
	Logf    func(format string, args ...any)
	// Progress reports a step: "server" (downloading the server, bytes),
	// "java" (downloading Java, bytes), "copy" (copying the world, bytes)
	// or "upgrade" (chunks).
	Progress func(step string, done, total int64)
}

func (o *UpgradeOptions) logf(format string, args ...any) {
	if o.Logf != nil {
		o.Logf(format, args...)
	}
}

func (o *UpgradeOptions) progress(step string, done, total int64) {
	if o.Progress != nil {
		o.Progress(step, done, total)
	}
}

// serverVersion is the part of a version JSON the upgrade needs.
type serverVersion struct {
	Downloads struct {
		Server struct {
			SHA1 string `json:"sha1"`
			Size int64  `json:"size"`
			URL  string `json:"url"`
		} `json:"server"`
	} `json:"downloads"`
	JavaVersion struct {
		Component    string `json:"component"`
		MajorVersion int    `json:"majorVersion"`
	} `json:"javaVersion"`
}

// UpgradeWorld copies the Java world src to o.WorkDir/world and upgrades
// the copy with the official server of o.Version. It returns the folder of
// the upgraded copy. The caller removes o.WorkDir.
func UpgradeWorld(src string, o UpgradeOptions) (string, error) {
	if a, err := filepath.Abs(o.DataDir); err == nil {
		o.DataDir = a
	}
	o.serialize()
	prep := startPrepare(&o, false) // while the world is copied

	world := filepath.Join(o.WorkDir, "world")
	if err := os.MkdirAll(o.WorkDir, 0o755); err != nil {
		return "", err
	}
	o.logf("copying the world to %s", world)
	stamp := sourceStamp(src, nil)
	if err := copyWorld(src, world, func(done, total int64) { o.progress("copy", done, total) }); err != nil {
		return "", fmt.Errorf("copy the world: %w", err)
	}
	if sourceStamp(src, nil) != stamp {
		return "", ErrSourceChanged
	}
	removeForced(world)
	if err := prep.wait(); err != nil {
		return "", err
	}
	if err := runUpgrade(prep.java, prep.sdir, o.WorkDir, &o); err != nil {
		return "", err
	}
	return world, nil
}

// loadServerVersion reads the version JSON of a release from Mojang (and
// keeps a copy, used when there is no connection).
func loadServerVersion(version, dir string) (*serverVersion, error) {
	cache := filepath.Join(dir, "version.json")
	raw, err := fetchVersionJSON(version)
	if err != nil {
		b, cerr := os.ReadFile(cache)
		if cerr != nil {
			return nil, fmt.Errorf("Minecraft %s version information: %w", version, err)
		}
		raw = b
	} else {
		os.WriteFile(cache, raw, 0o644)
	}
	var v serverVersion
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	if v.Downloads.Server.URL == "" || v.Downloads.Server.SHA1 == "" {
		return nil, fmt.Errorf("Minecraft %s has no server download", version)
	}
	return &v, nil
}

func fetchVersionJSON(version string) ([]byte, error) {
	b, err := httpGet(versionManifest)
	if err != nil {
		return nil, err
	}
	var m struct {
		Versions []struct {
			ID   string `json:"id"`
			URL  string `json:"url"`
			SHA1 string `json:"sha1"`
		} `json:"versions"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	for _, v := range m.Versions {
		if v.ID == version {
			b, err := httpGet(v.URL)
			if err != nil {
				return nil, err
			}
			if v.SHA1 != "" && sha1Hex(b) != v.SHA1 {
				return nil, fmt.Errorf("%s: checksum mismatch", v.URL)
			}
			return b, nil
		}
	}
	return nil, fmt.Errorf("version %s is not in the Minecraft version list", version)
}

// Downloads are tried again when the connection breaks (a reset, a
// timeout, a 5xx answer): school and dorm networks, VPNs and busy servers
// drop connections now and then.
const downloadAttempts = 5

// retryWait is how long to wait before attempt n (1, 2, ...); replaced in
// tests.
var retryWait = func(n int) time.Duration { return time.Duration(1<<n) * time.Second }

// retryStatus reports whether an HTTP status may go away when asked again.
func retryStatus(code int) bool {
	return code >= 500 || code == http.StatusTooManyRequests || code == http.StatusRequestTimeout
}

func httpGet(url string) ([]byte, error) {
	var err error
	for n := 0; n < downloadAttempts; n++ {
		if n > 0 {
			time.Sleep(retryWait(n))
		}
		var b []byte
		var retry bool
		b, retry, err = httpGetOnce(url)
		if err == nil || !retry {
			return b, err
		}
	}
	return nil, err
}

func httpGetOnce(url string) ([]byte, bool, error) {
	resp, err := client.Get(url)
	if err != nil {
		return nil, true, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, retryStatus(resp.StatusCode), fmt.Errorf("%s: %s", url, resp.Status)
	}
	b, err := io.ReadAll(resp.Body)
	return b, err != nil, err
}

// bigClient downloads large files: no overall time limit, but a server
// that sends nothing for stallTimeout (no answer, or a connection that hangs
// without breaking) ends the attempt, which is tried again.
var bigClient = &http.Client{Transport: &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	ResponseHeaderTimeout: time.Minute,
	TLSHandshakeTimeout:   30 * time.Second,
}}

// stallTimeout: how long a download may receive nothing (replaced in tests).
var stallTimeout = time.Minute

// errStalled is the error of a download that received nothing for stallTimeout.
var errStalled = errors.New("the download stopped receiving data")

// downloadChecked downloads url to dst (through a temporary file) and
// checks its SHA-1.
func downloadChecked(url, dst, sum string, progress func(done int64)) error {
	return downloadHashed(url, dst, sum, sha1.New, progress)
}

// downloadHashed downloads url to dst (through dst.part) and checks its hash
// (hex). A broken connection is tried again from where it stopped; what
// came is kept in dst.part, so the next run continues it too.
func downloadHashed(url, dst, sum string, newHash func() hash.Hash, progress func(done int64)) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	var err error
	for n := 0; n < downloadAttempts; n++ {
		if n > 0 {
			time.Sleep(retryWait(n))
		}
		var retry bool
		retry, err = downloadOnce(url, dst, sum, newHash, progress)
		if err == nil || !retry {
			return err
		}
	}
	return err
}

// downloadOnce is one attempt of downloadHashed: it continues dst.part
// with a range request when the server allows it. retry tells whether
// another attempt may succeed.
func downloadOnce(url, dst, sum string, newHash func() hash.Hash, progress func(done int64)) (retry bool, err error) {
	tmp := dst + ".part"
	f, err := os.OpenFile(tmp, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return false, err
	}
	defer f.Close()
	h := newHash()
	have, err := io.Copy(h, f) // what earlier attempts received
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stalled atomic.Bool // set by the watch, read here
	watch := time.AfterFunc(stallTimeout, func() { stalled.Store(true); cancel() })
	defer watch.Stop()
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("User-Agent", userAgent)
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	resp, err := bigClient.Do(req)
	if err != nil {
		if stalled.Load() {
			err = errStalled
		}
		return true, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusPartialContent && have > 0:
		// continues the part
	case resp.StatusCode == http.StatusOK:
		// the whole file (no ranges): start over
		if err := f.Truncate(0); err != nil {
			return false, err
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return false, err
		}
		h, have = newHash(), 0
	case resp.StatusCode == http.StatusRequestedRangeNotSatisfiable:
		// the part is not a beginning of this file: start over
		f.Truncate(0)
		return true, fmt.Errorf("%s: %s", url, resp.Status)
	default:
		return retryStatus(resp.StatusCode), fmt.Errorf("%s: %s", url, resp.Status)
	}
	done := have
	if progress != nil {
		progress(done)
	}
	buf := make([]byte, 256<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			watch.Reset(stallTimeout)
			if _, err := f.Write(buf[:n]); err != nil {
				return false, err
			}
			h.Write(buf[:n])
			done += int64(n)
			if progress != nil {
				progress(done)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			if stalled.Load() {
				rerr = errStalled
			}
			return true, rerr // the part is kept for the next attempt
		}
	}
	if err := f.Close(); err != nil {
		return false, err
	}
	if got := hex.EncodeToString(h.Sum(nil)); sum != "" && got != sum {
		os.Remove(tmp)
		return true, fmt.Errorf("%s: checksum mismatch", url)
	}
	os.Remove(dst)
	return false, os.Rename(tmp, dst)
}

func fileSHA1(p string) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha1.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

func sha1Hex(b []byte) string {
	s := sha1.Sum(b)
	return hex.EncodeToString(s[:])
}

// serverJava finds a Java runtime for the server (java.exe, which keeps
// the console streams), downloading Mojang's runtime if there is none.
func serverJava(dataDir, component string, major int, o *UpgradeOptions) (string, error) {
	own := ownRuntimeJava(dataDir, component)
	if javaMajor(own) >= major {
		return own, nil
	}
	if p, err := findJavaRuntime(component, major); err == nil {
		if c := filepath.Join(filepath.Dir(p), "java.exe"); strings.EqualFold(filepath.Base(p), "javaw.exe") && fileExists(c) {
			p = c
		}
		return p, nil
	}
	if runtimePlatform() == "" {
		o.logf("no Java %d found: downloading Eclipse Temurin %d from Adoptium (Mojang has none for this system)", major, major)
	} else {
		o.logf("no Java %d found: downloading the official Java runtime (%s) from Mojang", major, component)
	}
	if err := downloadRuntime(dataDir, component, major, func(done, total int64) { o.progress("java", done, total) }); err != nil {
		return "", fmt.Errorf("download Java: %w", err)
	}
	if javaMajor(own) < major {
		return "", fmt.Errorf("the downloaded Java runtime is not Java %d", major)
	}
	return own, nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// copyWorld copies a world folder (without session.lock).
func copyWorld(src, dst string, progress func(done, total int64)) error {
	return copyTree(src, dst, false, nil, progress)
}

// copyTree copies a world folder (without session.lock). Each copied file
// gets the time of its source, so with resume files already copied by an
// earlier, stopped run (same size and time) are kept. It stops between files
// with ErrGenerateCanceled when cancel is closed.
func copyTree(src, dst string, resume bool, cancel <-chan struct{}, progress func(done, total int64)) error {
	var total int64
	filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && d.Name() != "session.lock" {
			if fi, err := d.Info(); err == nil {
				total += fi.Size()
			}
		}
		return nil
	})
	var done int64
	canceled := false
	defer func() {
		if !canceled {
			progress(total, total) // the last call may be throttled away
		}
	}()
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		select {
		case <-cancel:
			canceled = true
			return ErrGenerateCanceled
		default:
		}
		rel, _ := filepath.Rel(src, p)
		out := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		if d.Name() == "session.lock" || !d.Type().IsRegular() {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if resume {
			if o, err := os.Stat(out); err == nil && o.Size() == fi.Size() && o.ModTime().Equal(fi.ModTime()) {
				done += fi.Size()
				progress(done, total)
				return nil
			}
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		f, err := os.Create(out)
		if err != nil {
			return err
		}
		n, err := io.Copy(f, in)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err == nil {
			err = os.Chtimes(out, fi.ModTime(), fi.ModTime())
		}
		done += n
		progress(done, total)
		return err
	})
}

var (
	reChunks   = regexp.MustCompile(`(\d+)% completed \((\d+) / (\d+) chunks\)`)
	reFinished = regexp.MustCompile(`World optimization finished`)
)

// runUpgrade runs the server in sdir (where it unpacks its libraries once)
// on workDir/world with --forceUpgrade and stops it once it has started.
func runUpgrade(java, sdir, workDir string, o *UpgradeOptions) error {
	port, err := freePort()
	if err != nil {
		return err
	}
	// written for each run: the user accepted the EULA for this conversion
	if err := os.WriteFile(filepath.Join(sdir, "eula.txt"), []byte("eula=true\n"), 0o644); err != nil {
		return err
	}
	props := fmt.Sprintf("level-name=world\nserver-ip=127.0.0.1\nserver-port=%d\nonline-mode=false\nenable-query=false\nenable-rcon=false\nmax-tick-time=-1\n", port)
	if err := os.WriteFile(filepath.Join(sdir, "server.properties"), []byte(props), 0o644); err != nil {
		return err
	}
	abs, err := filepath.Abs(workDir)
	if err != nil {
		return err
	}
	// Java on Windows makes a Unix domain socket file for its internal pipes
	// in the temp folder; where that fails ("Unable to establish loopback
	// connection") the server cannot start, so use a folder of our own.
	sock := filepath.Join(sdir, "tmp")
	if a, err := filepath.Abs(sock); err == nil {
		sock = a
	}
	if os.MkdirAll(sock, 0o755) != nil {
		sock = os.TempDir()
	}
	cmd := exec.Command(java, "-Djdk.net.unixdomain.tmpdir="+sock, "-jar", "server.jar",
		"--forceUpgrade", "--eraseCache", "--nogui", "--universe", abs, "--world", "world")
	cmd.Dir = sdir
	hideWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout
	o.logf("upgrading the world with the official Minecraft server (--forceUpgrade)")
	start := time.Now()
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start the Minecraft server: %w", err)
	}
	killWithParent(cmd.Process) // also stopped if mcconv is stopped
	var (
		mu       sync.Mutex
		tail     []string
		finished bool
		started  bool
	)
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		mu.Lock()
		tail = append(tail, line)
		if len(tail) > 15 {
			tail = tail[1:]
		}
		mu.Unlock()
		if m := reChunks.FindStringSubmatch(line); m != nil {
			d, _ := strconv.ParseInt(m[2], 10, 64)
			n, _ := strconv.ParseInt(m[3], 10, 64)
			o.progress("upgrade", d, n)
		}
		if reFinished.MatchString(line) {
			finished = true
			o.logf("upgrade finished in %v", time.Since(start).Round(time.Second))
		}
		if !started && strings.Contains(line, "Done (") {
			started = true
			io.WriteString(stdin, "stop\n") // saves level.dat and exits
		}
	}
	err = cmd.Wait()
	if !finished {
		if err == nil {
			err = errors.New("the server stopped before the upgrade finished")
		}
		return fmt.Errorf("upgrade with the Minecraft server failed: %v\n%s", err, strings.Join(tail, "\n"))
	}
	if !started || err != nil {
		return fmt.Errorf("the Minecraft server did not stop normally after the upgrade (%v)\n%s", err, strings.Join(tail, "\n"))
	}
	return nil
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// prepared is the server and Java, made ready in the background while the
// world is copied (downloads use the network, the copy the disk).
type prepared struct {
	done     chan struct{}
	java     string
	sdir     string // official server folder
	paperDir string // Paper folder ("" if not wanted or not available)
	err      error  // the official server or Java could not be prepared
	paperErr error
}

// startPrepare downloads the official server and Java (and Paper when
// paper is set) if they are missing.
func startPrepare(o *UpgradeOptions, paper bool) *prepared {
	p := &prepared{done: make(chan struct{})}
	go func() {
		defer close(p.done)
		p.java, p.sdir, p.err = prepareServer(o)
		if p.err == nil && paper {
			p.paperDir, p.paperErr = preparePaper(o)
		}
		if p.err == nil {
			o.logf("the server and Java are ready")
		}
	}()
	return p
}

func (p *prepared) wait() error {
	<-p.done
	return p.err
}

// serialize makes Logf and Progress safe to call from several goroutines.
func (o *UpgradeOptions) serialize() {
	var mu sync.Mutex
	if f := o.Logf; f != nil {
		o.Logf = func(format string, args ...any) {
			mu.Lock()
			defer mu.Unlock()
			f(format, args...)
		}
	}
	if f := o.Progress; f != nil {
		o.Progress = func(step string, done, total int64) {
			mu.Lock()
			defer mu.Unlock()
			f(step, done, total)
		}
	}
}
