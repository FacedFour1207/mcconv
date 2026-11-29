package gui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"mcconv/internal/archive"
)

// A converted world can be saved as a file: a Bedrock world as .mcworld
// (opened by the game to import it), a Java world as .zip (the world folder
// inside). Packing runs in the background and reports "pack" events.

var exporting sync.Mutex

// Export asks where to save the world in dir and packs it there. pick shows
// the save dialog (default name, extension) and returns "" if canceled.
// It returns the chosen file ("" if canceled) at once; the end is reported
// as a "packed" or "packerr" event.
func (a *App) Export(dir, target, name string, pick func(defName, ext string) string) (string, error) {
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return "", errors.New(tr("変換したワールドが見つかりません", "The converted world was not found"))
	}
	if !exporting.TryLock() {
		return "", errors.New(tr("ほかのワールドを保存しています", "Another world is being saved"))
	}
	ext, inner := "mcworld", ""
	base := sanitize(strings.TrimSpace(name))
	if target == "java" {
		ext, inner = "zip", base+"/"
	}
	dst := pick(base+"."+ext, ext)
	if dst == "" {
		exporting.Unlock()
		return "", nil
	}
	go func() {
		defer exporting.Unlock()
		var last time.Time
		err := archive.Pack(dir, dst, inner, nil, func(done, total int64) {
			if time.Since(last) < 150*time.Millisecond && done != total {
				return
			}
			last = time.Now()
			a.emit(map[string]any{"t": "pack", "d": done, "n": total})
		})
		if err != nil {
			a.emit(map[string]any{"t": "packerr", "m": tr("保存できませんでした: ", "Could not save: ") + err.Error()})
			return
		}
		a.emit(map[string]any{"t": "packed", "path": dst, "dir": filepath.Dir(dst)})
	}()
	return dst, nil
}
