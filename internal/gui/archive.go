package gui

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"mcconv/internal/archive"
	"mcconv/internal/update"
	"mcconv/internal/world"
)

// A world in a .mcworld / .zip is shown without unpacking it: the few files
// the list needs (level.dat, the name, the icon) are read into a temporary
// folder and inspected like a world folder.
func inspectArchive(p string) (*WorldInfo, error) {
	w, err := archive.Find(p)
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("", "mcconv-peek")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	for _, name := range []string{"level.dat", "levelname.txt", "icon.png", "world_icon.jpeg"} {
		if b, err := archive.ReadFile(p, w, name); err == nil {
			os.WriteFile(filepath.Join(tmp, name), b, 0o644)
		}
	}
	if w.Edition == "bedrock" {
		os.Mkdir(filepath.Join(tmp, "db"), 0o755)
	}
	info, err := inspectWorld(tmp)
	if err != nil {
		return nil, err
	}
	base := filepath.Base(p)
	if info.Name == filepath.Base(tmp) {
		info.Name = strings.TrimSuffix(base, filepath.Ext(base))
	}
	info.Path, info.Folder, info.Archive = p, base, true
	if st, err := os.Stat(p); err == nil && info.LastPlayed == 0 {
		info.LastPlayed = st.ModTime().UnixMilli()
	}
	return info, nil
}

// genSource is the world folder a generation works on: an archive is
// unpacked next to it first.
func genSource(p string) string {
	if archive.IsArchive(p) {
		return archive.WorldDir(p)
	}
	return p
}

var regionName = regexp.MustCompile(`(^|/)region/r\.-?\d+\.-?\d+\.mca$`)

// sampleArchive looks for unfinished chunks in a world that is still packed:
// a few region files spread over the world are unpacked into a temporary
// world and sampled there.
func sampleArchive(p string, dims []world.Dimension) (sampled, unfinished int) {
	w, err := archive.Find(p)
	if err != nil || w.Edition != "java" {
		return 0, 0
	}
	names, err := archive.List(p, w)
	if err != nil {
		return 0, 0
	}
	var regions []string
	for _, n := range names {
		if regionName.MatchString(n) && !strings.Contains(n, "the_nether") && !strings.Contains(n, "the_end") && !strings.Contains(n, "DIM") {
			regions = append(regions, n)
		}
	}
	if len(regions) == 0 {
		return 0, 0
	}
	sort.Strings(regions)
	tmp, err := os.MkdirTemp("", "mcconv-sample")
	if err != nil {
		return 0, 0
	}
	defer os.RemoveAll(tmp)
	pick := append([]string{"level.dat"}, regions[0])
	for i := 1; i < 8 && i < len(regions); i++ {
		pick = append(pick, regions[i*len(regions)/min(8, len(regions))])
	}
	for _, n := range pick {
		// a crafted archive ("../") must not write outside tmp
		clean, ok := archive.SafePath(n)
		if !ok {
			continue
		}
		b, err := archive.ReadFile(p, w, n)
		if err != nil {
			continue
		}
		out := filepath.Join(tmp, filepath.FromSlash(clean))
		os.MkdirAll(filepath.Dir(out), 0o755)
		os.WriteFile(out, b, 0o644)
	}
	return update.SampleUnfinished(tmp, []world.Dimension{world.Overworld}, 256)
}
