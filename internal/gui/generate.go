package gui

import (
	"errors"
	"os"
	"path/filepath"

	"mcconv/internal/archive"
	"mcconv/internal/java"
	"mcconv/internal/update"
	"mcconv/internal/world"
)

// GenInfo tells the page whether a Java world has unfinished chunks (maps
// that leave caves, ores and trees to the game) and whether a generated copy
// from an earlier run is kept next to it.
type GenInfo struct {
	Sampled    int    `json:"sampled"`    // chunks looked at
	Unfinished int    `json:"unfinished"` // of them not fully generated
	Kept       bool   `json:"kept"`       // a generated copy is kept
	Matches    bool   `json:"matches"`    // ...for the world as it is now (else it starts again)
	Finished   bool   `json:"finished"`   // ...and fully generated
	DoneChunks int64  `json:"doneChunks"`
	Chunks     int64  `json:"chunks"`
	Size       int64  `json:"size"` // bytes of the kept copy
	Dir        string `json:"dir"`
}

func dimsOf(names []string) []world.Dimension {
	var out []world.Dimension
	for _, n := range names {
		switch n {
		case "overworld":
			out = append(out, world.Overworld)
		case "nether":
			out = append(out, world.Nether)
		case "end":
			out = append(out, world.End)
		}
	}
	return out
}

// GenInfo looks at a Java world for the generation notice.
func (a *App) GenInfo(path string, dims []string) GenInfo {
	d := dimsOf(dims)
	src := genSource(path)
	g := GenInfo{Dir: update.GenerateDir(src)}
	if archive.IsArchive(path) && !archive.Unpacked(path) {
		g.Sampled, g.Unfinished = sampleArchive(path, d)
	} else {
		g.Sampled, g.Unfinished = update.SampleUnfinished(src, d, 256)
	}
	if st := update.ReadGenerateState(g.Dir); st != nil {
		g.Kept = true
		g.Matches = st.Matches(src, d, java.ReadFormatName)
		g.Finished = st.Finished
		g.DoneChunks, g.Chunks = st.DoneCh, st.Chunks
		g.Size = dirSize(g.Dir)
	}
	return g
}

// DeleteGenerated removes the generated copy kept next to a Java world.
func (a *App) DeleteGenerated(path string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.job != nil {
		return errors.New(tr("変換中は消せません", "It cannot be deleted while converting"))
	}
	dir := update.GenerateDir(genSource(path))
	if !fileExists(filepath.Join(dir, update.GenerateStateFile)) {
		return errors.New(tr("生成したコピーが見つかりません", "The generated copy was not found"))
	}
	if archive.IsArchive(path) {
		dir = archive.WorkDir(path) // the unpacked world goes too
	}
	if err := os.RemoveAll(dir); err != nil {
		return errors.New(tr("生成したコピーを消せませんでした: ", "The generated copy could not be deleted: ") + err.Error())
	}
	return nil
}
