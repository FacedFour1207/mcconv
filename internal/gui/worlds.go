package gui

import (
	"encoding/base64"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"mcconv/internal/bedrock"
	"mcconv/internal/convert"
	"mcconv/internal/java"
)

// WorldInfo describes a world for the world list.
type WorldInfo struct {
	Path        string `json:"path"`
	Folder      string `json:"folder"`
	Name        string `json:"name"`
	Edition     string `json:"edition"` // "java" | "bedrock"
	Version     string `json:"version"`
	DataVersion int    `json:"dataVersion"` // Java worlds (0 if unknown)
	Mode        string `json:"mode"`
	Icon        string `json:"icon"`             // data URL or ""
	LastPlayed  int64  `json:"lastPlayed"`       // unix ms
	Archive     bool   `json:"archive"`          // a .mcworld / .zip file
	Source      string `json:"source,omitempty"` // a third-party launcher's instance ("Prism Launcher · Fabric")
}

// listWorlds returns the worlds found in the game folders, newest first.
func listWorlds() (javaWorlds, bedrockWorlds []WorldInfo) {
	scan := func(root string) []WorldInfo {
		var out []WorldInfo
		entries, _ := os.ReadDir(root)
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			if w, err := inspectWorld(filepath.Join(root, e.Name())); err == nil {
				out = append(out, *w)
			}
		}
		return out
	}
	javaWorlds = scan(javaSavesDir())
	for _, l := range launcherSaveDirs() {
		for _, w := range scan(l.Dir) {
			w.Source = l.Label()
			javaWorlds = append(javaWorlds, w)
		}
	}
	for _, d := range bedrockWorldDirs() {
		bedrockWorlds = append(bedrockWorlds, scan(d)...)
	}
	for _, l := range [][]WorldInfo{javaWorlds, bedrockWorlds} {
		sort.SliceStable(l, func(i, j int) bool { return l[i].LastPlayed > l[j].LastPlayed })
	}
	if javaWorlds == nil {
		javaWorlds = []WorldInfo{}
	}
	if bedrockWorlds == nil {
		bedrockWorlds = []WorldInfo{}
	}
	return
}

var gameModes = map[int64][2]string{0: {"サバイバル", "Survival"}, 1: {"クリエイティブ", "Creative"}, 2: {"アドベンチャー", "Adventure"}, 3: {"スペクテイター", "Spectator"}, 6: {"スペクテイター", "Spectator"}}

func gameMode(gt int64) string {
	m, ok := gameModes[gt]
	if !ok {
		return ""
	}
	return tr(m[0], m[1])
}

// inspectWorld reads the summary of a world folder.
func inspectWorld(dir string) (*WorldInfo, error) {
	edition, err := convert.Detect(dir)
	if err != nil {
		return nil, err
	}
	w := &WorldInfo{Path: dir, Folder: filepath.Base(dir), Edition: edition, Name: filepath.Base(dir)}
	if st, err := os.Stat(filepath.Join(dir, "level.dat")); err == nil {
		w.LastPlayed = st.ModTime().UnixMilli()
	}
	if edition == "java" {
		root, err := java.ReadNBTFile(filepath.Join(dir, "level.dat"))
		if err != nil {
			return nil, err
		}
		data, _ := root.Compound("Data")
		if n, ok := data.String("LevelName"); ok && n != "" {
			w.Name = n
		}
		if v, ok := data.Compound("Version"); ok {
			w.Version, _ = v.String("Name")
		}
		if dv, ok := data.Number("DataVersion"); ok {
			w.DataVersion = int(dv)
		}
		if t, ok := data.Number("LastPlayed"); ok && t > 0 {
			w.LastPlayed = t
		}
		gt, _ := data.Number("GameType")
		w.Mode = gameMode(gt)
		if h, ok := data.Number("hardcore"); ok && h != 0 {
			w.Mode = tr("ハードコア", "Hardcore")
		}
		w.Icon = dataURL(filepath.Join(dir, "icon.png"), "image/png")
	} else {
		if b, err := os.ReadFile(filepath.Join(dir, "levelname.txt")); err == nil && strings.TrimSpace(string(b)) != "" {
			w.Name = strings.TrimSpace(string(b))
		}
		if root, err := bedrock.ReadLevelDat(filepath.Join(dir, "level.dat")); err == nil {
			if t, ok := root.Number("LastPlayed"); ok && t > 0 {
				w.LastPlayed = t * 1000
			}
			gt, _ := root.Number("GameType")
			w.Mode = gameMode(gt)
			if l, ok := root.List("lastOpenedWithVersion"); ok {
				var parts []string
				for i, v := range l.Items {
					if i >= 3 {
						break
					}
					parts = append(parts, fmt.Sprint(v))
				}
				w.Version = strings.Join(parts, ".")
			}
		}
		w.Icon = dataURL(filepath.Join(dir, "world_icon.jpeg"), "image/jpeg")
	}
	return w, nil
}

func dataURL(path, mime string) string {
	b, err := os.ReadFile(path)
	if err != nil || len(b) > 2<<20 {
		return ""
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b)
}

// dirSize sums the file sizes below dir.
func dirSize(dir string) int64 {
	var n int64
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

// Destination is a folder the converted world can be saved in.
type Destination struct {
	Path  string `json:"path"`
	Label string `json:"label"`
	Game  bool   `json:"game"` // the game's own worlds folder
	// Launcher: a third-party launcher's instance, whose Minecraft version
	// the Java version to write should match
	Launcher bool `json:"launcher,omitempty"`
}

// destinations lists the game folders for the target edition; the first
// one is the default.
func destinations(target string) []Destination {
	out := []Destination{}
	if target == "java" {
		if st, err := os.Stat(javaSavesDir()); err == nil && st.IsDir() {
			out = append(out, Destination{Path: javaSavesDir(), Label: tr("Java版 のワールド ("+savesLabel+")", "Java worlds ("+savesLabel+")"), Game: true})
		}
		for _, l := range launcherSaveDirs() {
			out = append(out, Destination{Path: l.Dir, Label: l.Label(), Game: true, Launcher: true})
		}
		return out
	}
	type cand struct {
		d      Destination
		newest time.Time
		n      int
	}
	var cs []cand
	for _, dir := range bedrockWorldDirs() {
		entries, _ := os.ReadDir(dir)
		var newest time.Time
		recent := ""
		n := 0
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			n++
			if fi, err := e.Info(); err == nil && fi.ModTime().After(newest) {
				newest = fi.ModTime()
				recent = e.Name()
				if b, err := os.ReadFile(filepath.Join(dir, e.Name(), "levelname.txt")); err == nil && strings.TrimSpace(string(b)) != "" {
					recent = strings.TrimSpace(string(b))
				}
			}
		}
		// The account name (gamertag) is not stored on the PC, so profiles
		// are told apart by their most recent world.
		label := tr("統合版", "Bedrock")
		if strings.Contains(dir, "Packages") {
			label += tr(" (旧 UWP 版)", " (old UWP version)")
		}
		if n > 0 {
			label += fmt.Sprintf(tr(" — 最近のワールド「%s」(%d/%d) ほか、全 %d 個", " — recent world \"%s\" (%d/%d), %d in all"), recent, newest.Month(), newest.Day(), n)
		} else {
			label += tr(" — ワールドなし", " — no worlds")
		}
		cs = append(cs, cand{Destination{Path: dir, Label: label, Game: true}, newest, n})
	}
	// profiles without worlds are hidden (other accounts that signed in once)
	// unless no profile has any
	all := cs
	cs = cs[:0:0]
	for _, c := range all {
		if c.n > 0 {
			cs = append(cs, c)
		}
	}
	if len(cs) == 0 {
		cs = all
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].newest.After(cs[j].newest) })
	for _, c := range cs {
		out = append(out, c.d)
	}
	return out
}
