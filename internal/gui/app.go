// Package gui is the graphical front end: a WebView2 window whose page
// (ui/index.html) calls the methods of App. Conversions run in a child
// process of the same executable (mcconv -progress-json ...), so every run
// starts with fresh settings and can be stopped at once.
package gui

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"mcconv/internal/archive"
	"mcconv/internal/config"
	"mcconv/internal/sysinfo"
	"mcconv/internal/translate"
	"mcconv/internal/update"
)

// App holds the state behind the window.
type App struct {
	exe     string
	dataDir string
	emit    func(ev map[string]any) // delivers an event to the page (any goroutine)

	mu  sync.Mutex
	job *job
}

type job struct {
	cmd      *exec.Cmd
	stdin    io.WriteCloser // "cancel": a generation saves its progress before stopping
	out      string         // output world ("" for update-data)
	gen      string         // folder of the generated copy (-generate), else ""
	unzip    string         // where a .mcworld / .zip input is unpacked, else ""
	dropped  bool           // the input was dropped on the browser page (temporary folder)
	canceled bool
	paused   bool // canceled with Pause: the generated copy is kept
}

func newApp(emit func(map[string]any)) *App {
	exe, _ := os.Executable()
	return &App{exe: exe, dataDir: config.DefaultDir(), emit: emit}
}

// State is what the page needs at start-up.
type State struct {
	Workers  int      `json:"workers"`        // all logical processors
	DefaultW int      `json:"defaultWorkers"` // without low-power E-cores
	MemoryMB int      `json:"memoryMB"`       // installed RAM
	DataDir  string   `json:"dataDir"`
	Settings Versions `json:"settings"`
}

// Versions are the editable target versions.
type Versions struct {
	JavaDataVersion int    `json:"javaDataVersion"`
	JavaName        string `json:"javaName"`
	BedrockVersion  string `json:"bedrockVersion"`
}

// State returns the initial state and starts loading the table summary.
func (a *App) State() State {
	go a.tablesSummary()
	go a.versionLists()
	return State{Workers: runtime.NumCPU(), DefaultW: sysinfo.DefaultWorkers(), MemoryMB: totalMemoryMB(), DataDir: a.dataDir, Settings: a.versions()}
}

func (a *App) versions() Versions {
	cfg, err := config.Load(a.dataDir)
	if err != nil {
		cfg = &config.Config{Versions: config.DefaultVersions()}
	}
	v := cfg.Versions
	parts := make([]string, len(v.BedrockVersion))
	for i, n := range v.BedrockVersion {
		parts[i] = strconv.Itoa(int(n))
	}
	return Versions{JavaDataVersion: v.JavaDataVersion, JavaName: v.JavaName, BedrockVersion: strings.Join(parts, ".")}
}

// tablesSummary reports which translation tables conversions will use.
func (a *App) tablesSummary() {
	src, name := translate.BuiltinTables(), tr("内蔵データ", "built in")
	if p := filepath.Join(a.dataDir, "tables.json.gz"); fileExists(p) {
		if b, err := os.ReadFile(p); err == nil {
			src, name = b, "mcconv-data\tables.json.gz"
		}
	}
	t, err := translate.Parse(src)
	if err != nil {
		a.emit(map[string]any{"t": "tables", "error": err.Error()})
		return
	}
	a.emit(map[string]any{"t": "tables", "source": name, "java": t.JavaVersion, "bedrock": t.BedrockVersion})
}

// SaveVersions writes versions.json in the data directory.
func (a *App) SaveVersions(v Versions) error {
	cfg, err := config.Load(a.dataDir)
	if err != nil {
		return err
	}
	if v.JavaDataVersion <= 0 || strings.TrimSpace(v.JavaName) == "" {
		return errors.New(tr("Java のバージョンを入力してください", "Enter the Java version"))
	}
	var bv []int32
	for _, p := range strings.Split(strings.TrimSpace(v.BedrockVersion), ".") {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || n < 0 {
			return fmt.Errorf(tr("統合版のバージョン %q は 1.26.52.3 の形式で入力してください", "Enter the Bedrock version %q like 1.26.52.3"), v.BedrockVersion)
		}
		bv = append(bv, int32(n))
	}
	for len(bv) < 4 {
		bv = append(bv, 0)
	}
	cfg.Versions.JavaDataVersion = v.JavaDataVersion
	cfg.Versions.JavaName = strings.TrimSpace(v.JavaName)
	cfg.Versions.BedrockVersion = bv[:4]
	if err := os.MkdirAll(a.dataDir, 0o755); err != nil {
		return err
	}
	return config.WriteJSON(filepath.Join(a.dataDir, "versions.json"), cfg.Versions)
}

// Worlds lists the worlds of both editions and measures their sizes in the
// background ("size" events).
func (a *App) Worlds() map[string][]WorldInfo {
	j, b := listWorlds()
	go func() {
		for _, l := range [][]WorldInfo{j, b} {
			for _, w := range l {
				a.emit(map[string]any{"t": "size", "path": w.Path, "size": dirSize(w.Path)})
			}
		}
	}()
	return map[string][]WorldInfo{"java": j, "bedrock": b}
}

// Inspect reads a world chosen with the folder dialog.
func (a *App) Inspect(dir string) (*WorldInfo, error) {
	if archive.IsArchive(dir) {
		w, err := inspectArchive(dir)
		if err != nil {
			return nil, errors.New(tr("このファイルには Minecraft のワールドがありません (level.dat が見つかりません)", "This file has no Minecraft world (no level.dat was found)"))
		}
		go func() { a.emit(map[string]any{"t": "size", "path": w.Path, "size": dirSize(w.Path)}) }()
		return w, nil
	}
	w, err := inspectWorld(dir)
	if err != nil {
		return nil, errors.New(tr("このフォルダは Minecraft のワールドではありません (level.dat がありません)", "This folder is not a Minecraft world (there is no level.dat)"))
	}
	go func() { a.emit(map[string]any{"t": "size", "path": w.Path, "size": dirSize(w.Path)}) }()
	return w, nil
}

// Destinations lists where a converted world can be saved.
func (a *App) Destinations(target string) []Destination { return destinations(target) }

// StartRequest is a conversion started from the page.
type StartRequest struct {
	Source      string       `json:"source"`
	Target      string       `json:"target"` // "java" | "bedrock"
	Name        string       `json:"name"`
	DestRoot    string       `json:"destRoot"`
	Dims        []string     `json:"dims"`
	Workers     int          `json:"workers"`
	Compression int          `json:"compression"`
	AllChunks   bool         `json:"allChunks"`
	MemoryMB    int          `json:"memoryMB"`    // 0 = no limit
	JavaVersion string       `json:"javaVersion"` // Java release to write (Bedrock -> Java)
	Replace     []ReplaceRow `json:"replace"`     // block replacements
	// Java worlds older than 1.21.1: upgrade a copy with the official
	// server first (the user accepted the Minecraft EULA on the page)
	UpgradeOld bool `json:"upgradeOld"`
	AcceptEULA bool `json:"acceptEula"`
	// let the official server finish generating a copy first (kept next to
	// the source until a conversion succeeds)
	Generate bool `json:"generate"`
	// GenOfficial generates with the official server instead of Paper
	GenOfficial bool `json:"genOfficial"`
	GenServers  int  `json:"genServers"` // 0 = automatic, 1 or 2
	// IgnoreSpace starts although CheckSpace warned (the person chose to)
	IgnoreSpace bool `json:"ignoreSpace"`
}

// SpaceInfo is the result of CheckSpace for the page.
type SpaceInfo struct {
	OK    bool   `json:"ok"`
	Drive string `json:"drive"`
	Need  string `json:"need"`
	Free  string `json:"free"`
}

// CheckSpace estimates whether the drives have room for the job.
func (a *App) CheckSpace(r StartRequest) SpaceInfo {
	err := update.CheckSpace(update.SpaceJob{Source: r.Source, Output: filepath.Join(r.DestRoot, "x"), ToJava: r.Target == "java",
		Generate: r.Generate, Upgrade: r.UpgradeOld && !r.Generate})
	var se *update.SpaceError
	if errors.As(err, &se) {
		return SpaceInfo{Drive: se.Drive, Need: update.FormatBytes(se.Need), Free: update.FormatBytes(se.Free)}
	}
	return SpaceInfo{OK: true}
}

// eulaURL is the Minecraft EULA, shown before the official server runs.
const eulaURL = "https://aka.ms/MinecraftEULA"

// Start begins a conversion and returns the output folder. Progress arrives
// as events: log, p (progress), done / error, and finally exit.
func (a *App) Start(r StartRequest) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.job != nil {
		return "", errors.New(tr("別の処理を実行中です", "Something else is running"))
	}
	if r.Source == "" {
		return "", errors.New(tr("変換するワールドを選んでください", "Choose a world to convert"))
	}
	if r.DestRoot == "" {
		return "", errors.New(tr("保存先を選んでください", "Choose where to save"))
	}
	if len(r.Dims) == 0 {
		return "", errors.New(tr("ディメンションを 1 つ以上選んでください", "Choose at least one dimension"))
	}
	name := strings.TrimSpace(r.Name)
	if name == "" {
		name = "Converted World"
	}
	out, err := outputDir(r.DestRoot, r.Target, name)
	if err != nil {
		return "", err
	}
	if abs, _ := filepath.Abs(r.Source); strings.EqualFold(abs, out) {
		return "", errors.New(tr("入力と出力が同じフォルダです", "The input and output are the same folder"))
	}
	args := []string{"-progress-json", "-v", "-to", r.Target, "-dims", strings.Join(r.Dims, ","),
		"-compression", strconv.Itoa(r.Compression), "-name", name, "-data", a.dataDir}
	if r.Workers > 0 {
		args = append(args, "-workers", strconv.Itoa(r.Workers))
	}
	if r.MemoryMB > 0 {
		args = append(args, "-mem", strconv.Itoa(r.MemoryMB))
	}
	if r.AllChunks {
		args = append(args, "-all-chunks")
	}
	if r.Target == "java" && r.JavaVersion != "" {
		args = append(args, "-java-version", r.JavaVersion)
	}
	repl, err := a.replaceArg(r.Target, r.Replace)
	if err != nil {
		return "", err
	}
	if repl != "" {
		args = append(args, "-replace", repl)
	}
	if r.UpgradeOld || r.Generate {
		if !r.AcceptEULA {
			return "", errors.New(tr("公式サーバーを使うには、Minecraft の利用規約 (EULA) への同意が必要です", "Running the server needs your acceptance of the Minecraft EULA"))
		}
		if r.UpgradeOld {
			args = append(args, "-upgrade-old")
		}
		if r.Generate {
			args = append(args, "-generate")
			if r.GenOfficial {
				args = append(args, "-generate-server", "official")
			}
			if r.GenServers == 1 || r.GenServers == 2 {
				args = append(args, "-generate-servers", strconv.Itoa(r.GenServers))
			}
		}
		args = append(args, "-accept-eula")
	}
	if update.WorldInUse(r.Source) {
		return "", errors.New(tr("このワールドはゲームで開かれています。ゲームでワールドを閉じてから変換してください。", "This world is open in the game. Close it in the game, then convert."))
	}
	// enough free space? (checked here so the page can say so at once)
	if err := update.CheckSpace(update.SpaceJob{Source: r.Source, Output: out, ToJava: r.Target == "java",
		Generate: r.Generate, Upgrade: r.UpgradeOld && !r.Generate}); err != nil && !r.IgnoreSpace {
		var se *update.SpaceError
		if errors.As(err, &se) {
			return "", fmt.Errorf(tr("空き容量が不足しています (予想必要容量：%s　空き容量：%s)", "Not enough free space (estimated need: %s, free: %s)"),
				update.FormatBytes(se.Need), update.FormatBytes(se.Free))
		}
		return "", err
	}
	args = append(args, "-no-space-check", r.Source, out)
	j := &job{out: out}
	if r.Generate {
		j.gen = update.GenerateDir(genSource(r.Source))
	}
	if archive.IsArchive(r.Source) {
		j.unzip = archive.WorkDir(r.Source)
		j.dropped = isDropped(r.Source)
	}
	return out, a.run(j, args, false)
}

// UpdateData runs "mcconv update-data" (refresh tables after a game update).
func (a *App) UpdateData() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.job != nil {
		return errors.New(tr("別の処理を実行中です", "Something else is running"))
	}
	return a.run(&job{}, []string{"update-data", "-data", a.dataDir}, true)
}

// run starts a child process; must be called with a.mu held.
func (a *App) run(j *job, args []string, update bool) error {
	cmd := exec.Command(a.exe, args...)
	hideWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	j.stdin = stdin
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		if j.out != "" {
			os.RemoveAll(j.out)
		}
		return err
	}
	j.cmd = cmd
	a.job = j
	logType := "log"
	if update {
		logType = "ulog"
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { // JSON events (conversion) or plain text (update-data)
		defer wg.Done()
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		for sc.Scan() {
			var ev map[string]any
			if !update && json.Unmarshal(sc.Bytes(), &ev) == nil {
				a.emit(ev)
			} else {
				a.emit(map[string]any{"t": logType, "m": sc.Text()})
			}
		}
	}()
	go func() {
		defer wg.Done()
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			a.emit(map[string]any{"t": logType, "m": sc.Text()})
		}
	}()
	go func() {
		wg.Wait()
		err := cmd.Wait()
		a.mu.Lock()
		canceled, paused := j.canceled, j.paused
		a.job = nil
		a.mu.Unlock()
		ok := err == nil && !canceled
		if !ok && j.out != "" {
			os.RemoveAll(j.out) // never leave a half-written world behind
			// the upgraded copy of an old world (the server holding its
			// files is stopped with the child process)
			removeAllRetry(j.out + upgradeSuffix)
		}
		if canceled && !paused && j.gen != "" {
			// 中止: the generated copy too. The servers are ended with the
			// child process but may hold their files for a moment.
			if err := removeAllPatient(j.gen, 2*time.Minute); err != nil {
				a.emit(map[string]any{"t": "log", "m": "error: could not delete " + j.gen + ": " + err.Error()})
			}
		}
		// 中止: the unpacked world too. A dropped file is unpacked in the
		// temporary folder: after an error that goes as well (with the
		// generated copy inside it), so a full disk is not kept full
		cleaned := false
		if j.unzip != "" && ((canceled && !paused) || (!ok && !canceled && j.dropped)) {
			cleaned = removeAllPatient(j.unzip, 2*time.Minute) == nil
		}
		ev := map[string]any{"t": "exit", "ok": ok, "canceled": canceled, "paused": paused, "update": update, "cleaned": cleaned && j.dropped}
		if err != nil && !canceled {
			ev["m"] = err.Error()
		}
		a.emit(ev)
		if update && ok {
			a.tablesSummary()
		}
	}()
	return nil
}

// Cancel stops the running job at once and removes everything it made,
// the generated copy of a generation included.
func (a *App) Cancel() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.job != nil && a.job.cmd.Process != nil {
		a.job.canceled = true
		a.job.paused = false
		a.job.cmd.Process.Kill() // the servers are stopped with it
	}
}

// Pause stops a generation after the servers saved their work; the
// generated copy is kept, so converting the same world again continues.
// Other jobs are canceled.
func (a *App) Pause() {
	a.mu.Lock()
	j := a.job
	a.mu.Unlock()
	if j == nil || j.cmd.Process == nil {
		return
	}
	if j.gen == "" {
		a.Cancel()
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	j.canceled, j.paused = true, true
	if _, err := io.WriteString(j.stdin, "cancel\n"); err != nil {
		j.cmd.Process.Kill()
		return
	}
	p := j.cmd.Process
	time.AfterFunc(2*time.Minute, func() { p.Kill() }) // stopped anyway after a while
}

// shutdown stops a running job when the window closes and waits until its
// partial output is removed.
func (a *App) shutdown() {
	a.mu.Lock()
	j := a.job
	a.mu.Unlock()
	if j == nil {
		return
	}
	a.Pause() // a generation keeps its progress
	j.cmd.Process.Wait()
	if j.out != "" {
		os.RemoveAll(j.out)
		removeAllRetry(j.out + upgradeSuffix)
	}
}

// outputDir picks a new, not yet existing folder below root.
func outputDir(root, target, name string) (string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return "", fmt.Errorf(tr("保存先 %s が見つかりません", "The folder %s was not found"), root)
	}
	if target == "bedrock" && filepath.Base(root) == "minecraftWorlds" {
		// the game names world folders with random ids
		for {
			var b [8]byte
			rand.Read(b[:])
			p := filepath.Join(root, base64.URLEncoding.EncodeToString(b[:])[:11]+"=")
			if !fileExists(p) {
				return p, nil
			}
		}
	}
	base := sanitize(name)
	p := filepath.Join(root, base)
	for i := 2; fileExists(p); i++ {
		p = filepath.Join(root, fmt.Sprintf("%s (%d)", base, i))
	}
	return p, nil
}

func sanitize(name string) string {
	s := strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name)
	s = strings.TrimRight(strings.TrimSpace(s), ". ")
	if s == "" {
		s = "world"
	}
	return s
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// upgradeSuffix names the folder next to the output where mcconv keeps the
// upgraded copy of an old Java world (see cmd/mcconv).
const upgradeSuffix = ".mcconv-upgrade"

// removeAllPatient removes a large folder, retrying while files are still
// held by processes that are ending.
func removeAllPatient(dir string, limit time.Duration) error {
	end := time.Now().Add(limit)
	for {
		err := os.RemoveAll(dir)
		if err == nil || time.Now().After(end) {
			return err
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// removeAllRetry removes a folder whose files may be held for a moment by a
// process that was just stopped.
func removeAllRetry(dir string) {
	for i := 0; i < 20; i++ {
		if err := os.RemoveAll(dir); err == nil {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
}
