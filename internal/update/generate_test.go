package update

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"mcconv/internal/world"
)

// writeRegion writes a region file whose header lists the given chunks
// (local coordinates); the chunk data itself is not needed.
func writeRegion(t *testing.T, path string, chunks [][2]int) {
	t.Helper()
	hdr := make([]byte, 8192)
	for i, c := range chunks {
		binary.BigEndian.PutUint32(hdr[(c[1]*32+c[0])*4:], uint32(2+i)<<8|1)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, hdr, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSourceChunksAndTiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "level.dat"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	reg := filepath.Join(dir, "dimensions", "minecraft", "overworld", "region")
	// r.0.0: a full 16 x 16 tile (chunks 0..15) and a partial one (16..18, 0..1)
	var full [][2]int
	for x := 0; x < 16; x++ {
		for z := 0; z < 16; z++ {
			full = append(full, [2]int{x, z})
		}
	}
	full = append(full, [2]int{16, 0}, [2]int{18, 1})
	writeRegion(t, filepath.Join(reg, "r.0.0.mca"), full)
	// r.-1.-1: one chunk at (-1, -1)
	writeRegion(t, filepath.Join(reg, "r.-1.-1.mca"), [][2]int{{31, 31}})
	os.MkdirAll(filepath.Join(dir, "dimensions", "minecraft", "overworld", "data"), 0o755)

	set, err := SourceChunks(dir, []world.Dimension{world.Overworld})
	if err != nil {
		t.Fatal(err)
	}
	if set.Len() != 256+2+1 {
		t.Fatalf("chunks: %d", set.Len())
	}
	for _, c := range [][2]int{{0, 0}, {15, 15}, {16, 0}, {18, 1}, {-1, -1}} {
		if !set.Has(world.Overworld, c[0], c[1]) {
			t.Errorf("missing %v", c)
		}
	}
	for _, c := range [][2]int{{17, 0}, {16, 1}, {-1, 0}, {0, -1}, {-32, -32}} {
		if set.Has(world.Overworld, c[0], c[1]) {
			t.Errorf("unexpected %v", c)
		}
	}
	if set.Has(world.Nether, 0, 0) {
		t.Error("nether chunk")
	}
	tiles := set.tiles()
	if len(tiles) != 3 {
		t.Fatalf("tiles: %+v", tiles)
	}
	// sorted by z, then x
	want := []genTile{
		{dim: world.Overworld, tx: -1, tz: -1, minX: -1, minZ: -1, maxX: -1, maxZ: -1},
		{dim: world.Overworld, tx: 0, tz: 0, minX: 0, minZ: 0, maxX: 15, maxZ: 15},
		{dim: world.Overworld, tx: 1, tz: 0, minX: 16, minZ: 0, maxX: 18, maxZ: 1},
	}
	for i, w := range want {
		if tiles[i] != w {
			t.Errorf("tile %d: %+v, want %+v", i, tiles[i], w)
		}
	}
	if tiles[2].chunks() != 6 {
		t.Errorf("partial tile chunks: %d", tiles[2].chunks())
	}

	// the data pack has one counting function per rectangle size
	wdir := filepath.Join(t.TempDir(), "world")
	if err := writeGenPack(wdir, tiles); err != nil {
		t.Fatal(err)
	}
	fdir := filepath.Join(wdir, "datapacks", genPack, "data", "mcconv", "function")
	for name, lines := range map[string]int{"rect_1_1.mcfunction": 1, "rect_16_16.mcfunction": 256, "rect_3_2.mcfunction": 6} {
		b, err := os.ReadFile(filepath.Join(fdir, name))
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(b), "\n"); n != lines {
			t.Errorf("%s: %d lines, want %d", name, n, lines)
		}
	}
	b, _ := os.ReadFile(filepath.Join(fdir, "rect_3_2.mcfunction"))
	if !strings.Contains(string(b), "execute if loaded ~32 0 ~16 run scoreboard players add #n mcconv 1\n") {
		t.Errorf("rect_3_2:\n%s", b)
	}
}

func TestGenerateStateMatches(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	writeRegion(t, filepath.Join(src, "dimensions", "minecraft", "overworld", "region", "r.0.0.mca"), [][2]int{{0, 0}})
	if err := os.WriteFile(filepath.Join(src, "level.dat"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	dims := []world.Dimension{world.Overworld}
	abs, _ := filepath.Abs(src)
	work := filepath.Join(dir, "work")
	os.MkdirAll(work, 0o755)
	st := &GenerateState{Source: abs, Stamp: sourceStamp(src, dims), Version: "26.3", Done: []string{"0:0:0"}}
	if err := st.save(work); err != nil {
		t.Fatal(err)
	}
	got := ReadGenerateState(work)
	if got == nil || len(got.Done) != 1 || !got.Matches(src, dims, "26.3") {
		t.Fatalf("state: %+v", got)
	}
	if got.Matches(src, dims, "26.4") {
		t.Error("matches another server version")
	}
	if got.Matches(src, []world.Dimension{world.Overworld, world.Nether}, "26.3") {
		t.Error("matches other dimensions")
	}
	// a changed source world starts again
	writeRegion(t, filepath.Join(src, "dimensions", "minecraft", "overworld", "region", "r.1.0.mca"), [][2]int{{0, 0}})
	if got.Matches(src, dims, "26.3") {
		t.Error("matches a changed world")
	}
	if ReadGenerateState(filepath.Join(dir, "none")) != nil {
		t.Error("state in a missing folder")
	}
}

func TestPartsForAndSplitMerge(t *testing.T) {
	// 8 region columns (-4..3), one tile row
	var tiles []genTile
	for tx := -8; tx < 8; tx++ {
		tiles = append(tiles, genTile{dim: world.Overworld, tx: tx, minX: tx * 16, maxX: tx*16 + 15, maxZ: 15})
	}
	if n, _ := partsFor(tiles, 1); n != 1 {
		t.Errorf("servers 1: %d", n)
	}
	// the PC is pretended (CI machines have few CPU threads)
	defer func(m, c func() int) { totalMemoryMB, numCPU = m, c }(totalMemoryMB, numCPU)
	numCPU = func() int { return 16 }
	totalMemoryMB = func() int { return 8 * 1024 }
	if n, _ := partsFor(tiles, 0); n != 1 {
		t.Errorf("auto with 8 GB of memory: %d servers", n)
	}
	totalMemoryMB = func() int { return 32 * 1024 }
	n, split := partsFor(tiles, 0)
	if n != 2 || split != 0 {
		t.Errorf("auto: %d servers, split %d", n, split)
	}
	numCPU = func() int { return 4 }
	if n, _ := partsFor(tiles, 0); n != 1 {
		t.Errorf("auto with 4 CPU threads: %d servers", n)
	}
	numCPU = func() int { return 16 }
	if n, _ := partsFor(tiles[:4], 0); n != 1 {
		t.Errorf("auto, 2 columns: %d servers", n)
	}
	if n, split := partsFor(tiles[:4], 2); n != 2 || split != -3 {
		t.Errorf("2 servers, 2 columns: %d, split %d", n, split)
	}

	work := t.TempDir()
	w := filepath.Join(work, "world")
	reg := filepath.Join(w, "dimensions", "minecraft", "overworld", "region")
	ent := filepath.Join(w, "dimensions", "minecraft", "overworld", "entities")
	for _, rx := range []int{-2, -1, 0, 1} {
		writeRegion(t, filepath.Join(reg, fmt.Sprintf("r.%d.0.mca", rx)), [][2]int{{0, 0}})
		writeRegion(t, filepath.Join(ent, fmt.Sprintf("r.%d.0.mca", rx)), [][2]int{{0, 0}})
	}
	os.WriteFile(filepath.Join(w, "level.dat"), []byte("L"), 0o644)
	if err := splitWorld(work, 0); err != nil {
		t.Fatal(err)
	}
	has := func(p string) bool { _, err := os.Stat(p); return err == nil }
	r := func(part, rx int) string {
		return filepath.Join(work, fmt.Sprintf("part%d", part), "world", "dimensions", "minecraft", "overworld", "region", fmt.Sprintf("r.%d.0.mca", rx))
	}
	// part 1: columns -2, -1 (own) and 0 (overlap); part 2: -1 (overlap), 0, 1
	for _, c := range []struct {
		part, rx int
		want     bool
	}{{1, -2, true}, {1, -1, true}, {1, 0, true}, {1, 1, false}, {2, -2, false}, {2, -1, true}, {2, 0, true}, {2, 1, true}} {
		if has(r(c.part, c.rx)) != c.want {
			t.Errorf("part %d region %d: %v", c.part, c.rx, !c.want)
		}
	}
	if has(w) || !has(filepath.Join(work, "part2", "world", "level.dat")) {
		t.Error("world not moved / level.dat not copied")
	}
	// the servers generate (mark the files to see which copy is kept) ...
	for _, part := range []int{1, 2} {
		for _, rx := range []int{-2, -1, 0, 1, 2} {
			if p := r(part, rx); has(p) || rx == 2 {
				os.WriteFile(p, []byte(fmt.Sprintf("part%d", part)), 0o644)
			}
		}
	}
	os.MkdirAll(work, 0o755)
	st := &GenerateState{Parts: 2, Split: 0}
	if err := mergeParts(work, st); err != nil {
		t.Fatal(err)
	}
	for rx, want := range map[int]string{-2: "part1", -1: "part1", 0: "part2", 1: "part2", 2: "part2"} {
		b, err := os.ReadFile(filepath.Join(reg, fmt.Sprintf("r.%d.0.mca", rx)))
		if err != nil || string(b) != want {
			t.Errorf("merged region %d: %q %v, want %s", rx, b, err, want)
		}
	}
	if !has(filepath.Join(ent, "r.1.0.mca")) || !has(filepath.Join(ent, "r.-2.0.mca")) {
		t.Error("entities not merged")
	}
	if has(filepath.Join(work, "part1")) || has(filepath.Join(work, "part2")) || st.Merge != 2 {
		t.Errorf("parts left, merge %d", st.Merge)
	}
}

func TestCheckSpace(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	os.MkdirAll(src, 0o755)
	if err := os.WriteFile(filepath.Join(src, "level.dat"), make([]byte, 4096), 0o644); err != nil {
		t.Fatal(err)
	}
	// free space is faked: the test machine's own disk (a small /tmp, say) must not matter
	defer func(f func(string) (int64, bool)) { freeBytes = f }(freeBytes)
	// a tiny world fits
	freeBytes = func(string) (int64, bool) { return 100 << 30, true }
	if err := CheckSpace(SpaceJob{Source: src, Output: filepath.Join(dir, "out"), Generate: true}); err != nil {
		t.Fatal(err)
	}
	// a drive with 1 MB free is too small for a 4 KB world plus the margin
	freeBytes = func(string) (int64, bool) { return 1 << 20, true }
	err := CheckSpace(SpaceJob{Source: src, Output: filepath.Join(dir, "out"), Generate: true})
	var se *SpaceError
	if !errors.As(err, &se) || se.Free != 1<<20 || se.Need < 512<<20 {
		t.Errorf("full drive: %v", err)
	}
	// the message names a drive ("C:") on Windows, a folder elsewhere (not a device number)
	if runtime.GOOS != "windows" && se != nil && !strings.HasPrefix(se.Drive, dir) {
		t.Errorf("drive %q is not a folder under %s", se.Drive, dir)
	}
	if s := FormatBytes(3 << 30); s != "3.0 GB" {
		t.Errorf("FormatBytes: %s", s)
	}
	e := &SpaceError{Drive: "C:", Need: 5 << 30, Free: 1 << 30}
	if !strings.Contains(e.Error(), "5.0 GB") || !strings.Contains(e.Error(), "C:") {
		t.Errorf("message: %s", e)
	}
}

func TestCopyTreeResume(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	for i := 0; i < 20; i++ {
		p := filepath.Join(src, "region", fmt.Sprintf("r.%d.0.mca", i))
		os.MkdirAll(filepath.Dir(p), 0o755)
		b := make([]byte, 1000+i*37)
		for k := range b {
			b[k] = byte(i + k)
		}
		os.WriteFile(p, b, 0o644)
	}
	os.WriteFile(filepath.Join(src, "level.dat"), []byte("level"), 0o644)
	os.WriteFile(filepath.Join(src, "session.lock"), []byte("lock"), 0o644)

	// stopped after a few files
	cancel := make(chan struct{})
	n := 0
	err := copyTree(src, dst, false, cancel, func(done, total int64) {
		if n++; n == 5 {
			close(cancel)
		}
	})
	if !errors.Is(err, ErrGenerateCanceled) {
		t.Fatalf("canceled copy: %v", err)
	}
	// a file the stopped run had only begun to write
	part := filepath.Join(dst, "region", "r.19.0.mca")
	os.MkdirAll(filepath.Dir(part), 0o755)
	os.WriteFile(part, []byte("half"), 0o644)

	if err := copyTree(src, dst, true, nil, func(int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		got, gerr := os.ReadFile(filepath.Join(dst, rel))
		if d.Name() == "session.lock" {
			if gerr == nil {
				t.Error("session.lock was copied")
			}
			return nil
		}
		want, _ := os.ReadFile(p)
		if gerr != nil || !bytes.Equal(got, want) {
			t.Errorf("%s differs after the resumed copy", rel)
		}
		return nil
	})
}

// Small PCs get a memory limit and fewer tiles at once (a Raspberry Pi 4
// stalled with 8 and Paper stopped it).
func TestGenMemoryAndParallel(t *testing.T) {
	defer func(m, c func() int) { totalMemoryMB, numCPU = m, c }(totalMemoryMB, numCPU)
	for _, c := range []struct {
		mem, cpu, servers int
		heap, par         int
	}{
		{3790, 4, 1, 1895, 4},         // Raspberry Pi 4, 4 GB
		{1850, 4, 1, 925, 3},          // Raspberry Pi, 2 GB
		{10240, 8, 1, 5120, 8},        // the Ryzen VM that worked
		{65536, 16, 2, 8192, 8},       // this PC, two servers
		{0, 8, 1, 0, DefaultParallel}, // memory unknown: Java's default
	} {
		totalMemoryMB = func() int { return c.mem }
		numCPU = func() int { return c.cpu }
		h := genHeapMB(c.servers)
		if p := autoParallel(h); h != c.heap || p != c.par {
			t.Errorf("%d MB, %d CPUs, %d servers: heap %d parallel %d, want %d %d", c.mem, c.cpu, c.servers, h, p, c.heap, c.par)
		}
	}
}

func TestPaperNoWatchdog(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "spigot.yml")
	read := func() string { b, _ := os.ReadFile(p); return string(b) }
	// before Paper's first start
	if err := paperNoWatchdog(dir); err != nil || !strings.Contains(read(), "timeout-time: 3600") {
		t.Fatalf("new file: %v %q", err, read())
	}
	// the file Paper wrote
	os.WriteFile(p, []byte("config-version: 12\nsettings:\n  debug: false\n  timeout-time: 60\n  restart-on-crash: true\nworld-settings:\n  default:\n    verbose: false\n"), 0o644)
	paperNoWatchdog(dir)
	if s := read(); !strings.Contains(s, "  timeout-time: 3600\n") || strings.Contains(s, "timeout-time: 60\n") || !strings.Contains(s, "restart-on-crash: true") {
		t.Errorf("Paper's file: %q", s)
	}
	// settings without the key
	os.WriteFile(p, []byte("settings:\n  debug: false\n"), 0o644)
	paperNoWatchdog(dir)
	if s := read(); s != "settings:\n  timeout-time: 3600\n  debug: false\n" {
		t.Errorf("no key: %q", s)
	}
}

// The error names why the server stopped, not only its shutdown lines.
func TestGenServerFailNotable(t *testing.T) {
	s := &genServer{notable: []string{"[Paper Watchdog Thread/ERROR]: The server has not responded for 10 seconds! Creating thread dump"}}
	for i := range 15 {
		s.tail = append(s.tail, fmt.Sprintf("[ChunkHolderManager] Saving %d", i))
	}
	msg := s.fail(errors.New("the Minecraft server stopped")).Error()
	if !strings.Contains(msg, "has not responded") || !strings.Contains(msg, "Saving 14") || strings.Contains(msg, "Saving 9\n") {
		t.Errorf("error: %q", msg)
	}
}
