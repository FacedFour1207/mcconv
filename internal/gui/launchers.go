package gui

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// launcherSaves is the saves folder of one instance of a third-party Java
// launcher (Prism, Modrinth, CurseForge, ATLauncher, GDLauncher).
type launcherSaves struct {
	Launcher string // "Prism Launcher", ...
	Instance string // the name shown in the launcher
	Dir      string // .../saves
}

// Label is how the folder is shown: "Prism Launcher · Fabric 1.21".
func (l launcherSaves) Label() string { return l.Launcher + " · " + l.Instance }

// sysPaths are the folders the launchers keep their data under.
type sysPaths struct {
	goos      string
	home      string
	appData   string // Windows %APPDATA%
	userProf  string // Windows %USERPROFILE%
	xdgData   string // Linux $XDG_DATA_HOME (or ~/.local/share)
	xdgConfig string // Linux $XDG_CONFIG_HOME (or ~/.config)
}

func currentSysPaths() sysPaths {
	h, _ := os.UserHomeDir()
	p := sysPaths{goos: runtime.GOOS, home: h, appData: os.Getenv("APPDATA"), userProf: os.Getenv("USERPROFILE")}
	p.xdgData = absOr(os.Getenv("XDG_DATA_HOME"), filepath.Join(h, ".local", "share"))
	p.xdgConfig = absOr(os.Getenv("XDG_CONFIG_HOME"), filepath.Join(h, ".config"))
	return p
}

func absOr(p, def string) string {
	if p == "" || !filepath.IsAbs(p) {
		return def
	}
	return p
}

// launcherSaveDirs lists the saves folders of the instances of the
// launchers installed in their usual places (the folder layouts are those
// of each launcher's source code, checked 2026-12). Only folders that
// exist are listed, sorted by launcher and instance.
func launcherSaveDirs() []launcherSaves { return launcherSaveDirsIn(currentSysPaths()) }

func launcherSaveDirsIn(p sysPaths) []launcherSaves {
	var out []launcherSaves
	add := func(launcher, name, saves string) {
		if st, err := os.Stat(saves); err == nil && st.IsDir() {
			out = append(out, launcherSaves{launcher, name, saves})
		}
	}
	win := p.goos == "windows"
	if p.goos != "windows" && p.goos != "linux" {
		return nil // macOS and others: not looked for yet
	}

	// Prism Launcher: instances/<dir>/{minecraft|.minecraft}/saves; the
	// folder can be moved in prismlauncher.cfg (InstanceDir)
	var prism []string
	if win {
		prism = []string{filepath.Join(p.appData, "PrismLauncher")}
	} else {
		prism = []string{filepath.Join(p.xdgData, "PrismLauncher"),
			filepath.Join(p.home, ".var", "app", "org.prismlauncher.PrismLauncher", "data", "PrismLauncher")}
	}
	for _, root := range prism {
		cfg := readINI(filepath.Join(root, "prismlauncher.cfg"))
		dir := cfg["InstanceDir"]
		if dir == "" {
			dir = "instances"
		}
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(root, dir)
		}
		for _, inst := range subdirs(dir) {
			name := readINI(filepath.Join(inst, "instance.cfg"))["name"]
			game := filepath.Join(inst, "minecraft")
			if !isDir(game) && isDir(filepath.Join(inst, ".minecraft")) {
				game = filepath.Join(inst, ".minecraft")
			}
			add("Prism Launcher", orBase(name, inst), filepath.Join(game, "saves"))
		}
	}

	// Modrinth App: profiles/<dir>/saves (the names are in its database:
	// the folder name is shown)
	var modrinth []string
	if win {
		modrinth = []string{filepath.Join(p.appData, "ModrinthApp"), filepath.Join(p.appData, "com.modrinth.theseus")}
	} else {
		modrinth = []string{filepath.Join(p.xdgData, "ModrinthApp"), filepath.Join(p.xdgConfig, "com.modrinth.theseus")}
	}
	for _, root := range modrinth {
		for _, inst := range subdirs(filepath.Join(root, "profiles")) {
			add("Modrinth", filepath.Base(inst), filepath.Join(inst, "saves"))
		}
	}

	// CurseForge: Instances/<dir>/saves, name in minecraftinstance.json
	var curse []string
	if win {
		curse = []string{filepath.Join(p.userProf, "curseforge", "minecraft"), filepath.Join(p.userProf, "Documents", "curseforge", "minecraft")}
	} else {
		curse = []string{filepath.Join(p.home, "Documents", "curseforge", "minecraft")}
	}
	for _, root := range curse {
		for _, inst := range subdirs(filepath.Join(root, "Instances")) {
			add("CurseForge", orBase(jsonString(filepath.Join(inst, "minecraftinstance.json"), "name"), inst), filepath.Join(inst, "saves"))
		}
	}

	// ATLauncher: instances/<dir>/saves, name in instance.json launcher.name
	var atl []string
	if win {
		atl = []string{filepath.Join(p.appData, "ATLauncher")}
	} else {
		atl = []string{filepath.Join(p.xdgData, "atlauncher"), filepath.Join(p.home, ".var", "app", "com.atlauncher.ATLauncher", "data")}
	}
	for _, root := range atl {
		for _, inst := range subdirs(filepath.Join(root, "instances")) {
			add("ATLauncher", orBase(jsonString(filepath.Join(inst, "instance.json"), "launcher", "name"), inst), filepath.Join(inst, "saves"))
		}
	}

	// GDLauncher (Carbon): <runtime>/instances/<dir>/instance/saves, the
	// runtime folder may be moved (runtime_path_override); the older
	// GDLauncher: instances/<dir>/saves, named by the folder
	carbon, legacy := filepath.Join(p.appData, "gdlauncher_carbon"), filepath.Join(p.appData, "gdlauncher_next")
	if !win {
		carbon, legacy = filepath.Join(p.xdgData, "gdlauncher_carbon"), filepath.Join(p.xdgConfig, "gdlauncher_next")
	}
	rt := filepath.Join(carbon, "data")
	if b, err := os.ReadFile(filepath.Join(carbon, "runtime_path_override")); err == nil {
		if s := strings.TrimSpace(string(b)); filepath.IsAbs(s) {
			rt = s
		}
	}
	for _, inst := range subdirs(filepath.Join(rt, "instances")) {
		add("GDLauncher", orBase(jsonString(filepath.Join(inst, "instance.json"), "name"), inst), filepath.Join(inst, "instance", "saves"))
	}
	if b, err := os.ReadFile(filepath.Join(legacy, "override.data")); err == nil {
		if s := strings.TrimSpace(string(b)); filepath.IsAbs(s) {
			legacy = s
		}
	}
	for _, inst := range subdirs(filepath.Join(legacy, "instances")) {
		add("GDLauncher", filepath.Base(inst), filepath.Join(inst, "saves"))
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Launcher != out[j].Launcher {
			return out[i].Launcher < out[j].Launcher
		}
		return strings.ToLower(out[i].Instance) < strings.ToLower(out[j].Instance)
	})
	return out
}

func isDir(p string) bool { st, err := os.Stat(p); return err == nil && st.IsDir() }

func subdirs(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

func orBase(name, dir string) string {
	if name = strings.TrimSpace(name); name != "" {
		return name
	}
	return filepath.Base(dir)
}

// readINI reads the key=value lines of a small settings file.
func readINI(p string) map[string]string {
	m := map[string]string{}
	f, err := os.Open(p)
	if err != nil {
		return m
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if k, v, ok := strings.Cut(sc.Text(), "="); ok {
			m[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return m
}

// jsonString reads a string at keys in a small JSON file ("" if missing).
func jsonString(p string, keys ...string) string {
	b, err := os.ReadFile(p)
	if err != nil || len(b) > 8<<20 {
		return ""
	}
	var v any
	if json.Unmarshal(b, &v) != nil {
		return ""
	}
	for _, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			return ""
		}
		v = m[k]
	}
	s, _ := v.(string)
	return s
}
