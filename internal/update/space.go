package update

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"runtime"
	"sort"

	"mcconv/internal/archive"
	"mcconv/internal/sysinfo"
)

// Space is checked before a job starts, so a conversion does not stop
// half-way with a full disk. The needs are rough, generous estimates from
// the size of the source world (with Earth24k the Bedrock output, 5.4 GB,
// was smaller than the 7.3 GB source).
const (
	genFactor     = 3.0 // generated copy next to the source
	upgradeFactor = 1.2 // upgraded copy of an old world next to the output
	bedrockFactor = 1.0 // Java -> Bedrock output
	javaFactor    = 1.5 // Bedrock -> Java output
	spaceMargin   = 512 << 20
)

// SpaceJob describes a job for CheckSpace.
type SpaceJob struct {
	Source   string // world to convert
	Output   string // output folder (need not exist)
	ToJava   bool   // Bedrock -> Java
	Generate bool   // -generate (copy next to the source)
	Upgrade  bool   // -upgrade-old without -generate (copy next to the output)
	// the output is packed into a .mcworld / .zip next to the folder
	PackOutput bool
}

// SpaceError tells which drive is too full.
type SpaceError struct {
	Drive      string // "C:" (or the folder on other systems)
	Need, Free int64
}

func (e *SpaceError) Error() string {
	return fmt.Sprintf("not enough free space on %s: about %s is needed, %s is free", e.Drive, FormatBytes(e.Need), FormatBytes(e.Free))
}

// FormatBytes writes a size like "12.3 GB".
func FormatBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.0f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%d KB", n>>10)
}

// DirSize adds up the files below dir.
func DirSize(dir string) int64 {
	var n int64
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

// CheckSpace estimates the space the job needs on each drive and returns a
// *SpaceError if a drive has less free space.
func CheckSpace(j SpaceJob) error {
	src := DirSize(j.Source)
	genSrc := j.Source
	need := map[string]int64{}
	where := map[string]string{}
	add := func(path string, n int64) {
		if n <= 0 {
			return
		}
		v := sysinfo.Volume(path)
		need[v] += n
		if where[v] == "" {
			where[v] = path
		}
	}
	out := bedrockFactor
	if j.ToJava {
		out = javaFactor
	}
	if archive.IsArchive(j.Source) {
		// unpacked next to the archive first
		src, genSrc = archive.Size(j.Source), archive.WorldDir(j.Source)
		if !archive.Unpacked(j.Source) {
			add(archive.WorkDir(j.Source), src)
		}
	}
	add(j.Output, int64(float64(src)*out))
	if j.PackOutput {
		add(j.Output, int64(float64(src)*out)) // the archive beside the folder
	}
	switch {
	case j.Generate:
		work := GenerateDir(genSrc)
		if st := ReadGenerateState(work); st == nil || !st.Finished {
			// a copy left by an earlier run already holds part of it
			add(work, int64(float64(src)*genFactor)-DirSize(work))
		}
	case j.Upgrade:
		add(j.Output, int64(float64(src)*upgradeFactor))
	}
	vols := make([]string, 0, len(need))
	for v := range need {
		vols = append(vols, v)
	}
	sort.Strings(vols)
	for _, v := range vols {
		free, ok := freeBytes(where[v])
		if !ok {
			continue // unknown: do not stop the job
		}
		if n := need[v] + spaceMargin; free < n {
			drive := v
			if runtime.GOOS != "windows" {
				// v is a device number there: name the folder instead
				drive = filepath.Dir(where[v])
			}
			return &SpaceError{Drive: drive, Need: n, Free: free}
		}
	}
	return nil
}

// replaced in tests
var (
	totalMemoryMB = sysinfo.TotalMemoryMB
	freeBytes     = sysinfo.FreeBytes
	numCPU        = runtime.NumCPU
)

// twoServersFit reports whether the PC can run two servers at once: each
// server takes up to a quarter of the memory by default, and each needs
// several CPU threads.
func twoServersFit() bool {
	return totalMemoryMB() >= 16*1024 && numCPU() >= 8
}
