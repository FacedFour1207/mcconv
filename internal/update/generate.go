package update

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"mcconv/internal/anvil"
	"mcconv/internal/java"
	"mcconv/internal/nbt"
	"mcconv/internal/world"
)

// Some maps (Earth maps made with external tools, for example) are shipped
// with chunks the game has not finished: the terrain is there, but caves,
// ores, trees and other features are added by the game when a player first
// comes near. mcconv skips such chunks, and Bedrock would never decorate
// them, so GenerateWorld lets the official server finish them first.
//
// The server works through the world in tiles of 16 x 16 chunks: each tile
// is kept loaded with /forceload until the game has fully loaded every chunk
// of it (checked with a small data pack), then released. A few tiles run at
// the same time. The work copy and the list of finished tiles are kept, so
// a stopped run continues where it left off.

// GenerateOptions configures GenerateWorld.
type GenerateOptions struct {
	// DataDir, Version, Logf and Progress as for UpgradeWorld; Progress
	// also reports "generate" (chunks). WorkDir holds the copy and is kept
	// between runs (the caller removes it when it is no longer needed).
	UpgradeOptions
	Upgrade  bool   // the world is older than mcconv reads: --forceUpgrade first
	Parallel int    // tiles generated at the same time (0 = automatic, see autoParallel)
	Server   string // "paper" (default; the official server if Paper is not available) or "official"
	// Servers is the number of servers that generate at the same time: 1 or
	// 2 (the world is split into a west and an east part; 0 = 2 for worlds at
	// least AutoTwoColumns region files wide).
	Servers int
	// Cancel, when closed, stops the generation: the servers save what they
	// generated and stop (ErrGenerateCanceled), so the next run continues
	// cleanly.
	Cancel     <-chan struct{}
	Dimensions []world.Dimension // dimensions to generate

	heapMB int // Java memory limit of each server (0 = Java's default)
}

// DefaultParallel is the most tiles generated at the same time (also when
// the memory is unknown).
const DefaultParallel = 8

// genHeapMB is the Java memory limit of each of n servers: half the PC's
// memory between them, at most 8 GB each (0 when the memory is unknown).
// Without it Java takes a quarter, too little for a Raspberry Pi.
func genHeapMB(n int) int {
	total := totalMemoryMB()
	if total <= 0 || n <= 0 {
		return 0
	}
	return min(total/2/n, 8192)
}

// autoParallel is how many tiles a server generates at the same time: fewer
// on small or slow PCs (about 300 MB of memory and one CPU thread each), so
// the server does not stall for long while it loads them (a Raspberry Pi 4
// with 4 GB: 4).
func autoParallel(heapMB int) int {
	if heapMB <= 0 {
		return DefaultParallel
	}
	return max(1, min(DefaultParallel, heapMB/300, numCPU()))
}

// GenerateStateFile is the file in the work folder that records the progress.
const GenerateStateFile = "mcconv-generate.json"

// GenerateState is the progress of a generation, kept in the work folder.
type GenerateState struct {
	Source   string   `json:"source"`   // absolute path of the source world
	Stamp    string   `json:"stamp"`    // changes when the source world changes
	Version  string   `json:"version"`  // server version
	Upgraded bool     `json:"upgraded"` // the copy was upgraded with --forceUpgrade
	Done     []string `json:"done"`     // finished tiles ("dim:tx:tz"), saved to disk
	Total    int      `json:"total"`    // number of tiles
	Chunks   int64    `json:"chunks"`   // chunks of all tiles
	DoneCh   int64    `json:"doneChunks"`
	Finished bool     `json:"finished"`
	// Stage is "copy" while the world is being copied (a stopped copy is
	// continued), "prepare" while it is upgraded or split (started again if
	// stopped), "" once generation can start.
	Stage string `json:"stage,omitempty"`
	// two servers: the world is split at region column Split (part 0 owns
	// the columns west of it); Merge is the merge step reached (see mergeParts)
	Parts     int  `json:"parts,omitempty"`
	Split     int  `json:"split,omitempty"`
	Generated bool `json:"generated,omitempty"`
	Merge     int  `json:"merge,omitempty"`
}

// ReadGenerateState reads the progress kept in a work folder (nil if there
// is none).
func ReadGenerateState(workDir string) *GenerateState {
	b, err := os.ReadFile(filepath.Join(workDir, GenerateStateFile))
	if err != nil {
		return nil
	}
	var s GenerateState
	if json.Unmarshal(b, &s) != nil {
		return nil
	}
	return &s
}

func (s *GenerateState) save(workDir string) error {
	b, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return err
	}
	p := filepath.Join(workDir, GenerateStateFile)
	if err := os.WriteFile(p+".tmp", b, 0o644); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

// Matches reports whether the state belongs to this source world.
func (s *GenerateState) Matches(src string, dims []world.Dimension, version string) bool {
	abs, err := filepath.Abs(src)
	if err != nil || s == nil {
		return false
	}
	return strings.EqualFold(s.Source, abs) && s.Stamp == sourceStamp(src, dims) && s.Version == version
}

// sourceStamp identifies the state of a source world: level.dat and the
// region files of the dimensions.
func sourceStamp(src string, dims []world.Dimension) string {
	// every file but session.lock: count, size and the newest change, so a
	// file rewritten in place (same size) is noticed too
	var files, bytes, newest int64
	filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || d.Name() == "session.lock" {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			files++
			bytes += fi.Size()
			newest = max(newest, fi.ModTime().UnixNano())
		}
		return nil
	})
	var dn []string
	for _, d := range dims {
		dn = append(dn, strconv.Itoa(int(d)))
	}
	return fmt.Sprintf("%d-%d-%d-%s", files, bytes, newest, strings.Join(dn, ","))
}

// ChunkSet is a set of chunk positions per dimension.
type ChunkSet struct {
	m map[regionKey]*[16]uint64
	n int
}

type regionKey struct {
	dim    world.Dimension
	rx, rz int
}

func (s *ChunkSet) add(dim world.Dimension, cx, cz int) {
	if s.m == nil {
		s.m = map[regionKey]*[16]uint64{}
	}
	k := regionKey{dim, cx >> 5, cz >> 5}
	b := s.m[k]
	if b == nil {
		b = new([16]uint64)
		s.m[k] = b
	}
	i := (cz&31)*32 + cx&31
	if b[i>>6]&(1<<(i&63)) == 0 {
		b[i>>6] |= 1 << (i & 63)
		s.n++
	}
}

// Has reports whether the chunk is in the set.
func (s *ChunkSet) Has(dim world.Dimension, cx, cz int) bool {
	if s == nil {
		return false
	}
	b := s.m[regionKey{dim, cx >> 5, cz >> 5}]
	if b == nil {
		return false
	}
	i := (cz&31)*32 + cx&31
	return b[i>>6]&(1<<(i&63)) != 0
}

// Len returns the number of chunks in the set.
func (s *ChunkSet) Len() int { return s.n }

// SourceChunks returns the chunks stored in a Java world (read from the
// region file headers).
func SourceChunks(src string, dims []world.Dimension) (*ChunkSet, error) {
	w, err := java.Open(src)
	if err != nil {
		return nil, err
	}
	s := &ChunkSet{}
	for _, d := range dims {
		files, err := anvil.ListRegions(w.RegionDir(d))
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			rx, rz, _ := anvil.ParseRegionName(filepath.Base(f))
			hdr, err := readHeader(f)
			if err != nil {
				return nil, err
			}
			for i := 0; i < 1024; i++ {
				if binary.BigEndian.Uint32(hdr[i*4:]) != 0 {
					s.add(d, rx*32+i%32, rz*32+i/32)
				}
			}
		}
	}
	return s, nil
}

func readHeader(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	hdr := make([]byte, 4096)
	if _, err := io.ReadFull(f, hdr); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
			return make([]byte, 4096), nil // empty or broken file: no chunks
		}
		return nil, err
	}
	return hdr, nil
}

// genTile is a rectangle of chunks (at most 16 x 16, inside one 16 x 16
// tile) that is generated in one go.
type genTile struct {
	dim                    world.Dimension
	tx, tz                 int // tile position (chunk >> 4)
	minX, minZ, maxX, maxZ int // chunk rectangle
}

func (t genTile) key() string { return fmt.Sprintf("%d:%d:%d", t.dim, t.tx, t.tz) }
func (t genTile) chunks() int64 {
	return int64(t.maxX-t.minX+1) * int64(t.maxZ-t.minZ+1)
}

// tiles splits the chunks of the set into tiles; each tile covers the
// bounding rectangle of the set's chunks inside it.
func (s *ChunkSet) tiles() []genTile {
	m := map[[3]int]*genTile{}
	for k, b := range s.m {
		for i := 0; i < 1024; i++ {
			if b[i>>6]&(1<<(i&63)) == 0 {
				continue
			}
			cx, cz := k.rx*32+i%32, k.rz*32+i/32
			tk := [3]int{int(k.dim), cx >> 4, cz >> 4}
			t := m[tk]
			if t == nil {
				t = &genTile{dim: k.dim, tx: cx >> 4, tz: cz >> 4, minX: cx, minZ: cz, maxX: cx, maxZ: cz}
				m[tk] = t
			}
			t.minX, t.maxX = min(t.minX, cx), max(t.maxX, cx)
			t.minZ, t.maxZ = min(t.minZ, cz), max(t.maxZ, cz)
		}
	}
	out := make([]genTile, 0, len(m))
	for _, t := range m {
		out = append(out, *t)
	}
	// row by row, so neighbouring tiles (which share the chunks around their
	// edges) are generated close in time
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.dim != b.dim {
			return a.dim < b.dim
		}
		if a.tz != b.tz {
			return a.tz < b.tz
		}
		return a.tx < b.tx
	})
	return out
}

func dimID(d world.Dimension) string {
	switch d {
	case world.Nether:
		return "minecraft:the_nether"
	case world.End:
		return "minecraft:the_end"
	}
	return "minecraft:overworld"
}

// GenerateWorld returns a copy of the Java world src (in o.WorkDir/world) in
// which the official server has finished generating every chunk of the
// source in o.Dimensions. A copy left by an earlier run of the same source
// is continued. It also returns the chunks of the source (the server
// generates some chunks around them too, which should not be converted).
// The caller removes o.WorkDir when it is no longer needed.
func GenerateWorld(src string, o GenerateOptions) (string, *ChunkSet, error) {
	if a, err := filepath.Abs(o.DataDir); err == nil {
		o.DataDir = a
	}
	set, err := SourceChunks(src, o.Dimensions)
	if err != nil {
		return "", nil, err
	}
	tiles := set.tiles()
	var total int64
	for _, t := range tiles {
		total += t.chunks()
	}
	world := filepath.Join(o.WorkDir, "world")
	st := ReadGenerateState(o.WorkDir)
	if st != nil && (!st.Matches(src, o.Dimensions, o.Version) || (o.Upgrade && !st.Upgraded && st.Stage != "copy")) {
		o.logf("the generated copy in %s belongs to another or a changed world: starting again", o.WorkDir)
		st = nil
	}
	if st != nil && st.Stage == "prepare" {
		o.logf("the copy in %s was stopped while it was prepared: starting again", o.WorkDir)
		st = nil
	}
	if st != nil && st.Finished {
		o.logf("using the copy generated earlier (%s)", world)
		return world, set, nil
	}
	// the server, Java and Paper are downloaded while the world is copied
	o.serialize()
	wantPaper := o.Server != "official" && (st == nil || !st.Generated)
	prep := startPrepare(&o.UpgradeOptions, wantPaper)
	if st == nil || st.Stage == "copy" {
		resume := st != nil
		if !resume {
			if err := removeAllRetry(o.WorkDir); err != nil {
				return "", nil, fmt.Errorf("remove the old copy: %w", err)
			}
			if err := os.MkdirAll(o.WorkDir, 0o755); err != nil {
				return "", nil, err
			}
			abs, _ := filepath.Abs(src)
			st = &GenerateState{Source: abs, Stamp: sourceStamp(src, o.Dimensions), Version: o.Version, Parts: 1, Stage: "copy"}
			if err := st.save(o.WorkDir); err != nil {
				return "", nil, err
			}
			o.logf("copying the world to %s", world)
		} else {
			o.logf("continuing the copy of the world to %s", world)
		}
		// a pause stops the copy between files; the next run continues it
		if err := copyTree(src, world, resume, o.Cancel, func(done, total int64) { o.progress("copy", done, total) }); err != nil {
			if errors.Is(err, ErrGenerateCanceled) {
				return "", nil, err
			}
			return "", nil, fmt.Errorf("copy the world: %w", err)
		}
		// the world must not have changed while it was copied (or since the
		// copy began, for a continued copy)
		if sourceStamp(src, o.Dimensions) != st.Stamp {
			os.Remove(filepath.Join(o.WorkDir, GenerateStateFile)) // the next run starts again
			return "", nil, ErrSourceChanged
		}
		st.Stage = "prepare"
		if err := st.save(o.WorkDir); err != nil {
			return "", nil, err
		}
		removeForced(world)
		if o.Upgrade {
			if err := prep.wait(); err != nil {
				return "", nil, err
			}
			if err := runUpgrade(prep.java, prep.sdir, o.WorkDir, &o.UpgradeOptions); err != nil {
				return "", nil, err
			}
		}
		st.Upgraded = o.Upgrade
		if n, split := partsFor(tiles, o.Servers); n == 2 {
			o.logf("splitting the world for 2 servers at region column %d", split)
			if err := splitWorld(o.WorkDir, split); err != nil {
				return "", nil, fmt.Errorf("split the world: %w", err)
			}
			st.Parts, st.Split = 2, split
		}
		st.Stage = ""
	} else {
		if st.Parts == 0 {
			st.Parts = 1
		}
		if o.Servers != 0 && o.Servers != st.Parts {
			o.logf("continuing with %d server(s) as before", st.Parts)
		}
		o.logf("continuing the generation in %s (%d of %d tiles done)", o.WorkDir, len(st.Done), st.Total)
	}
	if err := prep.wait(); err != nil {
		return "", nil, err
	}
	jv, sdir := prep.java, prep.sdir
	parts := genParts(o.WorkDir, tiles, st)
	o.heapMB = genHeapMB(len(parts))
	if o.Parallel <= 0 {
		o.Parallel = autoParallel(o.heapMB)
	}
	st.Total, st.Chunks = 0, 0
	for _, pt := range parts {
		st.Total += len(pt.tiles)
		for _, t := range pt.tiles {
			st.Chunks += t.chunks()
		}
	}
	if err := st.save(o.WorkDir); err != nil {
		return "", nil, err
	}
	if !st.Generated {
		srv := genServerSpec{dir: sdir, jar: "server.jar", name: "the official Minecraft server"}
		if wantPaper {
			if prep.paperErr != nil {
				o.logf("Paper is not available (%v): using the official server", prep.paperErr)
			} else {
				srv = genServerSpec{dir: prep.paperDir, jar: "paper.jar", name: "Paper", paper: true}
			}
		}
		err := runParts(jv, srv, parts, st, &o)
		var ns errNotStarted
		if err != nil && srv.paper && errors.As(err, &ns) {
			o.logf("Paper did not start (%v): using the official server", ns.err)
			srv = genServerSpec{dir: sdir, jar: "server.jar", name: "the official Minecraft server"}
			err = runParts(jv, srv, parts, st, &o)
		}
		if err != nil {
			return "", nil, err
		}
		st.Generated = true
		if err := st.save(o.WorkDir); err != nil {
			return "", nil, err
		}
	}
	if st.Parts == 2 {
		if err := mergeParts(o.WorkDir, st); err != nil {
			return "", nil, fmt.Errorf("join the two parts: %w", err)
		}
	}
	st.Finished = true
	if err := st.save(o.WorkDir); err != nil {
		return "", nil, err
	}
	return world, set, nil
}

// prepareServer downloads the server of o.Version (if needed) and finds
// Java; it returns java and the server folder.
func prepareServer(o *UpgradeOptions) (string, string, error) {
	if a, err := filepath.Abs(o.DataDir); err == nil {
		o.DataDir = a // the server runs in its own folder
	}
	sdir := filepath.Join(o.DataDir, "server", o.Version)
	if err := os.MkdirAll(sdir, 0o755); err != nil {
		return "", "", err
	}
	v, err := loadServerVersion(o.Version, sdir)
	if err != nil {
		return "", "", err
	}
	jar := filepath.Join(sdir, "server.jar")
	if fileSHA1(jar) != v.Downloads.Server.SHA1 {
		o.logf("downloading the official Minecraft %s server (%.0f MB)", o.Version, float64(v.Downloads.Server.Size)/(1<<20))
		err := downloadChecked(v.Downloads.Server.URL, jar, v.Downloads.Server.SHA1, func(done int64) {
			o.progress("server", done, v.Downloads.Server.Size)
		})
		if err != nil {
			return "", "", fmt.Errorf("download the Minecraft server: %w", err)
		}
	}
	java, err := serverJava(o.DataDir, v.JavaVersion.Component, v.JavaVersion.MajorVersion, o)
	if err != nil {
		return "", "", err
	}
	o.logf("Java: %s", java)
	return java, sdir, nil
}

// removeForced removes the lists of chunks kept loaded with /forceload
// (they would be loaded, and partly generated anew, when the server starts).
func removeForced(world string) {
	filepath.WalkDir(world, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() == "chunks.dat" && filepath.Base(filepath.Dir(p)) == "data" {
			os.Remove(p)
		}
		return nil
	})
}

func removeAllRetry(dir string) error {
	var err error
	for i := 0; i < 20; i++ {
		if err = os.RemoveAll(dir); err == nil {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return err
}

// The data pack's functions count the loaded chunks of a rectangle of W x H
// chunks (mcconv:rect_W_H) whose north-west corner is the execution
// position. "execute if loaded" is true only for chunks the game has fully
// loaded (and so generated).
const genPack = "mcconv"

func (t genTile) size() (int, int) { return t.maxX - t.minX + 1, t.maxZ - t.minZ + 1 }

func writeGenPack(world string, tiles []genTile) error {
	dir := filepath.Join(world, "datapacks", genPack)
	fdir := filepath.Join(dir, "data", "mcconv", "function")
	os.RemoveAll(dir)
	if err := os.MkdirAll(fdir, 0o755); err != nil {
		return err
	}
	// pack_format for servers before 1.21.9, min/max_format after
	meta := `{"pack":{"description":"mcconv: finish generating the world","pack_format":121,"min_format":121,"max_format":1000}}`
	if err := os.WriteFile(filepath.Join(dir, "pack.mcmeta"), []byte(meta), 0o644); err != nil {
		return err
	}
	written := map[[2]int]bool{}
	for _, t := range tiles {
		w, h := t.size()
		if written[[2]int{w, h}] {
			continue
		}
		written[[2]int{w, h}] = true
		var b strings.Builder
		for x := 0; x < w; x++ {
			for z := 0; z < h; z++ {
				fmt.Fprintf(&b, "execute if loaded ~%d 0 ~%d run scoreboard players add #n mcconv 1\n", x*16, z*16)
			}
		}
		if err := os.WriteFile(filepath.Join(fdir, fmt.Sprintf("rect_%d_%d.mcfunction", w, h)), []byte(b.String()), 0o644); err != nil {
			return err
		}
	}
	return nil
}

var (
	reCount = regexp.MustCompile(`#n has (\d+) \[mcconv\]`)
	reSaved = regexp.MustCompile(`Saved the game`)
	reDone  = regexp.MustCompile(`Done \(`)
	rePacks = regexp.MustCompile(`data pack\(s\) enabled: (.*)`)
)

// genServer is a running server driven through its console.
type genServer struct {
	cmd   *exec.Cmd
	stdin io.Writer
	lines chan string
	mu    sync.Mutex
	tail  []string
	// notable lines (reNotable), the first few
	notable []string
}

func (s *genServer) send(c string) error {
	_, err := io.WriteString(s.stdin, c+"\n")
	return err
}

// expect waits for a console line matching re.
func (s *genServer) expect(re *regexp.Regexp, timeout time.Duration) ([]string, error) {
	t := time.NewTimer(timeout)
	defer t.Stop()
	for {
		select {
		case l, ok := <-s.lines:
			if !ok {
				return nil, errors.New("the Minecraft server stopped")
			}
			if m := re.FindStringSubmatch(l); m != nil {
				return m, nil
			}
		case <-t.C:
			return nil, fmt.Errorf("the Minecraft server did not answer in %v", timeout)
		}
	}
}

func (s *genServer) fail(err error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	lines := s.tail
	if len(s.notable) > 0 {
		// why it stopped, then how it ended
		lines = append(append(append([]string{}, s.notable...), "..."), s.tail[max(0, len(s.tail)-5):]...)
	}
	return fmt.Errorf("generation with the Minecraft server failed: %v\n%s", err, strings.Join(lines, "\n"))
}

// reNotable finds the console lines that tell why a server stopped (the last
// lines are only its shutdown).
var reNotable = regexp.MustCompile(`(?i)has not responded|stopped responding|OutOfMemoryError|Exception|Crash report|Encountered an unexpected|Stopping (the )?server|Failed to`)

// saveEvery is how often the progress is saved (MCCONV_GENERATE_SAVE_SECS
// changes it, for tests).
func saveEvery() time.Duration {
	if n, err := strconv.Atoi(os.Getenv("MCCONV_GENERATE_SAVE_SECS")); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	return 5 * time.Minute
}

// genServerSpec is the server that generates: the official one or Paper.
type genServerSpec struct {
	dir, jar, name string
	paper          bool
}

// errNotStarted: the server stopped or hung before it was ready (nothing
// was generated, so another server can take over).
type errNotStarted struct{ err error }

func (e errNotStarted) Error() string { return e.err.Error() }

var reANSI = regexp.MustCompile("\x1b\\[[0-9;]*[A-Za-z]")

// runGenerate runs the server on the part's world and generates its tiles
// (todo). It stops early, saving what is done, when quit is closed.
func runGenerate(java string, srv genServerSpec, pt genPart, todo []genTile, prog *genProgress, quit <-chan struct{}, o *GenerateOptions) error {
	sdir := srv.dir
	workDir := pt.dir
	world := filepath.Join(workDir, "world")
	if err := writeGenPack(world, todo); err != nil {
		return err
	}
	port, err := freePort()
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(sdir, "eula.txt"), []byte("eula=true\n"), 0o644); err != nil {
		return err
	}
	// pause-when-empty-seconds: the server would stop ticking (and loading
	// chunks) a minute after start without players.
	// sync-chunk-writes: progress is saved with save-all flush.
	props := fmt.Sprintf("level-name=world\nserver-ip=127.0.0.1\nserver-port=%d\nonline-mode=false\nenable-query=false\nenable-rcon=false\nmax-tick-time=-1\npause-when-empty-seconds=-1\nsync-chunk-writes=false\n", port)
	if err := os.WriteFile(filepath.Join(sdir, "server.properties"), []byte(props), 0o644); err != nil {
		return err
	}
	abs, err := filepath.Abs(workDir)
	if err != nil {
		return err
	}
	sock := filepath.Join(sdir, "tmp")
	if os.MkdirAll(sock, 0o755) != nil {
		sock = os.TempDir()
	}
	args := []string{"-Djdk.net.unixdomain.tmpdir=" + sock}
	if o.heapMB > 0 {
		args = append(args, fmt.Sprintf("-Xmx%dm", o.heapMB))
	}
	if srv.paper {
		if err := paperNoWatchdog(sdir); err != nil {
			return err
		}
		// no 30 s pause before Paper converts the world folder to its layout;
		// plain console output
		args = append(args, "-Dpaper.disableMigrationDelay=true", "-Dterminal.ansi=false", "-Dterminal.jline=false")
	}
	args = append(args, "-jar", srv.jar, "--nogui", "--universe", abs, "--world", "world")
	cmd := exec.Command(java, args...)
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
	var todoCh int64
	for _, t := range todo {
		todoCh += t.chunks()
	}
	mem := ""
	if o.heapMB > 0 {
		mem = fmt.Sprintf(", Java memory up to %s", FormatBytes(int64(o.heapMB)<<20))
	}
	o.logf("generating %d tiles (%d chunks) with %s, %d at a time%s%s", len(todo), todoCh, srv.name, o.Parallel, mem, pt.label)
	start := time.Now()
	if err := cmd.Start(); err != nil {
		return errNotStarted{fmt.Errorf("start %s: %w", srv.name, err)}
	}
	killWithParent(cmd.Process) // also stopped if mcconv is stopped
	s := &genServer{cmd: cmd, stdin: stdin, lines: make(chan string, 4096)}
	go func() {
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			l := reANSI.ReplaceAllString(sc.Text(), "")
			s.mu.Lock()
			s.tail = append(s.tail, l)
			if len(s.tail) > 15 {
				s.tail = s.tail[1:]
			}
			if len(s.notable) < 6 && reNotable.MatchString(l) {
				s.notable = append(s.notable, l)
			}
			s.mu.Unlock()
			s.lines <- l
		}
		close(s.lines)
	}()
	stopped := false
	defer func() {
		if !stopped {
			cmd.Process.Kill()
			cmd.Wait()
		}
	}()
	if _, err := s.expect(reDone, 30*time.Minute); err != nil {
		return errNotStarted{s.fail(err)}
	}
	s.send("datapack list enabled")
	m, err := s.expect(rePacks, time.Minute)
	if err != nil {
		return s.fail(err)
	}
	if !strings.Contains(m[1], "file/"+genPack) {
		return s.fail(fmt.Errorf("the server did not enable mcconv's data pack (%s)", m[1]))
	}
	s.send("scoreboard objectives add mcconv dummy")

	var (
		pending    = todo
		active     []genTile
		unsaved    []string // finished since the last save
		lastSave            = time.Now()
		lastChange          = time.Now()
		lastSum    int64    = -1
		doneCh     int64    // finished since the last save
		committed  int64    // saved during this run
		quitting   bool
	)
	save := func() error {
		if err := s.send("save-all flush"); err != nil {
			return err
		}
		if _, err := s.expect(reSaved, 30*time.Minute); err != nil {
			return err
		}
		if err := prog.commit(pt.id, unsaved, doneCh); err != nil {
			return err
		}
		committed += doneCh
		unsaved, doneCh = nil, 0
		lastSave = time.Now()
		return nil
	}
	for len(pending) > 0 || len(active) > 0 {
		select {
		case <-quit: // the other server failed
			quitting = true
		default:
		}
		if quitting {
			break
		}
		for len(pending) > 0 && len(active) < o.Parallel {
			t := pending[0]
			pending = pending[1:]
			s.send(fmt.Sprintf("execute in %s run forceload add %d %d %d %d", dimID(t.dim), t.minX*16, t.minZ*16, t.maxX*16+15, t.maxZ*16+15))
			active = append(active, t)
		}
		time.Sleep(time.Second)
		var still []genTile
		var partial int64
		for _, t := range active {
			s.send("scoreboard players set #n mcconv 0")
			w, h := t.size()
			s.send(fmt.Sprintf("execute in %s positioned %d 0 %d run function mcconv:rect_%d_%d", dimID(t.dim), t.minX*16, t.minZ*16, w, h))
			s.send("scoreboard players get #n mcconv")
			// the server answers only after loading the tiles: slow PCs take long
			m, err := s.expect(reCount, 30*time.Minute)
			if err != nil {
				return s.fail(err)
			}
			n, _ := strconv.ParseInt(m[1], 10, 64)
			if n >= t.chunks() {
				s.send(fmt.Sprintf("execute in %s run forceload remove %d %d %d %d", dimID(t.dim), t.minX*16, t.minZ*16, t.maxX*16+15, t.maxZ*16+15))
				doneCh += t.chunks()
				unsaved = append(unsaved, pt.key(t))
			} else {
				partial += n
				still = append(still, t)
			}
		}
		active = still
		prog.report(pt.id, doneCh+partial)
		if sum := committed + doneCh + partial; sum != lastSum {
			lastSum, lastChange = sum, time.Now()
		} else if time.Since(lastChange) > 15*time.Minute {
			return s.fail(errors.New("no chunk was generated for 15 minutes"))
		}
		if time.Since(lastSave) > saveEvery() && len(unsaved) > 0 {
			if err := save(); err != nil {
				return s.fail(err)
			}
		}
	}
	if !quitting {
		s.send("scoreboard objectives remove mcconv")
		s.send(`datapack disable "file/` + genPack + `"`)
	}
	if err := save(); err != nil {
		return s.fail(err)
	}
	s.send("stop")
	stopped = true
	for range s.lines {
	}
	if err := cmd.Wait(); err != nil {
		return s.fail(fmt.Errorf("the server did not stop normally (%v)", err))
	}
	if quitting {
		return errQuit
	}
	os.RemoveAll(filepath.Join(world, "datapacks", genPack))
	o.logf("generation finished in %v%s", time.Since(start).Round(time.Second), pt.label)
	return nil
}

// SampleUnfinished looks at up to n chunks spread over the region files of
// the Java world's dimensions and counts those the game has not finished
// generating (the ones mcconv skips). For the notice in the GUI.
func SampleUnfinished(src string, dims []world.Dimension, n int) (sampled, unfinished int) {
	w, err := java.Open(src)
	if err != nil {
		return 0, 0
	}
	var files []string
	for _, d := range dims {
		f, _ := anvil.ListRegions(w.RegionDir(d))
		files = append(files, f...)
	}
	if len(files) == 0 || n <= 0 {
		return 0, 0
	}
	sort.Strings(files)
	// n chunks evenly spread over all chunks of the world
	type fileChunks struct {
		path string
		idx  []int // header indexes of the stored chunks
	}
	var fcs []fileChunks
	total := 0
	for _, f := range files {
		hdr, err := readHeader(f)
		if err != nil {
			continue
		}
		fc := fileChunks{path: f}
		for i := 0; i < 1024; i++ {
			if binary.BigEndian.Uint32(hdr[i*4:]) != 0 {
				fc.idx = append(fc.idx, i)
			}
		}
		if len(fc.idx) > 0 {
			fcs = append(fcs, fc)
			total += len(fc.idx)
		}
	}
	n = min(n, total)
	skip := map[string]bool{"sections": true, "block_entities": true, "Heightmaps": true, "structures": true,
		"block_ticks": true, "fluid_ticks": true, "PostProcessing": true, "Lights": true, "CarvingMask": true}
	var dec anvil.Decompressor
	k, base := 0, 0 // next sample (k-th of n) and the first chunk index of the file
	for _, fc := range fcs {
		var r *anvil.Region
		for ; k < n; k++ {
			g := k * total / n // global chunk index of the sample
			if g >= base+len(fc.idx) {
				break
			}
			if r == nil {
				var err error
				if r, err = anvil.OpenRegion(fc.path); err != nil {
					break
				}
			}
			i := fc.idx[g-base]
			raw, err := dec.ReadChunk(r, i%32, i/32)
			if err != nil || raw == nil {
				continue
			}
			root, _, err := nbt.DecodeCompoundSkip(raw, nbt.BigEndian, skip)
			if err != nil {
				continue
			}
			sampled++
			if !chunkFinished(root) {
				unfinished++
			}
		}
		if r != nil {
			r.Close()
		}
		base += len(fc.idx)
	}
	return sampled, unfinished
}

// chunkFinished mirrors the converter's rule: fully generated ("full",
// "spawn" or no status), for upgraded pre-1.18 chunks the retrogen target.
func chunkFinished(root nbt.Compound) bool {
	s, _ := root.String("Status")
	if rg, ok := root.Compound("below_zero_retrogen"); ok {
		if t, ok := rg.String("target_status"); ok {
			s = t
		}
	}
	switch strings.TrimPrefix(s, "minecraft:") {
	case "", "full", "spawn":
		return true
	}
	return false
}

// GenerateDir is the folder next to a Java world where its generated copy
// is kept (see GenerateWorld).
func GenerateDir(src string) string {
	return strings.TrimRight(src, `/\`) + ".mcconv-generate"
}
