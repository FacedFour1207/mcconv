// Command mcconv converts Minecraft worlds between Java Edition and Bedrock Edition.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"runtime/pprof"
	"runtime/trace"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mcconv/internal/archive"
	"mcconv/internal/config"
	"mcconv/internal/convert"
	"mcconv/internal/gui"
	"mcconv/internal/java"
	"mcconv/internal/sysinfo"
	"mcconv/internal/translate"
	"mcconv/internal/update"
	"mcconv/internal/world"
)

func main() {
	if len(os.Args) == 1 || (len(os.Args) == 2 && os.Args[1] == "gui") {
		// double-clicked (or "mcconv gui"): open the GUI
		if len(os.Args) == 1 {
			hideOwnConsole()
		}
		if err := gui.Run(len(os.Args) == 2); err != nil {
			fatal(err)
		}
		return
	}
	attachConsole()
	if len(os.Args) > 1 && os.Args[1] == "update-data" {
		updateData(os.Args[2:])
		return
	}
	var (
		to         = flag.String("to", "", "target edition: bedrock | java (default: the opposite of the input)")
		dims       = flag.String("dims", "overworld,nether,end", "dimensions to convert")
		workers    = flag.Int("workers", sysinfo.DefaultWorkers(), "number of parallel workers (default: the CPU threads without low-power E-cores)")
		level      = flag.Int("compression", 1, "compression level -2..9 (0 = none, -2 = Huffman only; default 1)")
		unfinished = flag.Bool("all-chunks", false, "also convert chunks that are not fully generated")
		quiet      = flag.Bool("q", false, "no progress output")
		dataDir    = flag.String("data", config.DefaultDir(), "data directory with updated tables/versions (see update-data)")
		cpuProf    = flag.String("cpuprofile", "", "write a CPU profile (for development)")
		verbose    = flag.Bool("v", false, "show timing of each phase")
		traceFile  = flag.String("trace", "", "write an execution trace (for development)")
		name       = flag.String("name", "", "name of the output world (default: the input world's name)")
		jsonOut    = flag.Bool("progress-json", false, "report progress as JSON lines on stdout (used by the GUI)")
		memMB      = flag.Int("mem", 0, "memory limit in MB (0 = none; lower uses less RAM but converts slower)")
		javaVer    = flag.String("java-version", "", "Java version to write, 1.21.1 or newer (default: versions.json, else the tables' version)")
		upgradeOld = flag.Bool("upgrade-old", false, "Java worlds older than 1.21.1: first upgrade a copy with the official Minecraft server (--forceUpgrade; downloads the server, and Java if none is found). Needs -accept-eula")
		acceptEULA = flag.Bool("accept-eula", false, "accept the Minecraft EULA (https://aka.ms/MinecraftEULA), needed to run the official server for -upgrade-old and -generate")
		generate   = flag.Bool("generate", false, "Java worlds with unfinished chunks (maps that leave caves, ores and trees to the game): first let the official Minecraft server finish generating a copy. Needs -accept-eula. A stopped run continues where it left off")
		genPar     = flag.Int("generate-parallel", 0, "tiles of 16 x 16 chunks the server generates at the same time (-generate; 0 = automatic from the memory and CPU, at most 8)")
		genServer  = flag.String("generate-server", "paper", "server for -generate: paper (faster; the official server is used when Paper is not available) or official")
		genServers = flag.Int("generate-servers", 0, "servers that generate at the same time for -generate: 1 or 2 (about twice as fast; the world is split in two with an overlap, so there is no seam). 0 = 2 for worlds at least 8 region files wide")
		keepGen    = flag.Bool("keep-generated", false, "keep the generated Java copy (next to the input: <input>.mcconv-generate) after converting (-generate)")
		noSpace    = flag.Bool("no-space-check", false, "do not check the free disk space before starting")
		replace    = flag.String("replace", "", "replace blocks: from=to,from=to (source edition id = target edition id, e.g. barrier=invisible_bedrock; add-on / mod ids may have states: stone=addon:custom_block[stage=1]), or @file.json saved by the GUI")
	)
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: mcconv [options] <input world> <output world>\n")
		fmt.Fprintf(os.Stderr, "       mcconv update-data [-data DIR] [-java DIR] [-bedrock DIR]   (refresh data after a game update)\n\n")
		fmt.Fprintf(os.Stderr, "Converts a Java Edition world to Bedrock Edition or vice versa.\n")
		fmt.Fprintf(os.Stderr, "The input edition is detected automatically.\n\noptions:\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	jsonMode = *jsonOut
	if flag.NArg() != 2 {
		flag.Usage()
		os.Exit(2)
	}
	in, out := flag.Arg(0), flag.Arg(1)
	// A .mcworld / .zip input is unpacked next to it (after the checks); a
	// .mcworld / .zip output is written to a folder and packed at the end.
	arc := ""
	if archive.IsArchive(in) {
		arc = in
	}
	packOut := ""
	if e := strings.ToLower(filepath.Ext(out)); e == ".mcworld" || e == ".zip" {
		if st, err := os.Stat(out); err != nil || !st.IsDir() {
			packOut, out = out, out+".mcconv-pack"
		}
	}
	var from string
	var err error
	if arc != "" {
		var w archive.World
		w, err = archive.Find(arc)
		from = w.Edition
	} else {
		from, err = convert.Detect(in)
	}
	if err != nil {
		fatal(err)
	}
	target := *to
	if target == "" {
		if from == "java" {
			target = "bedrock"
		} else {
			target = "java"
		}
	}
	if target == from {
		fatal(fmt.Errorf("input is already a %s world", from))
	}
	if *cpuProf != "" {
		f, err := os.Create(*cpuProf)
		if err != nil {
			fatal(err)
		}
		pprof.StartCPUProfile(f)
		defer pprof.StopCPUProfile()
		// MCCONV_PROFILE_SECS=N profiles only the first N seconds (long runs)
		if secs, err := time.ParseDuration(os.Getenv("MCCONV_PROFILE_SECS") + "s"); err == nil && secs > 0 {
			time.AfterFunc(secs, func() { pprof.StopCPUProfile(); f.Close() })
		}
	}
	if *traceFile != "" {
		f, err := os.Create(*traceFile)
		if err != nil {
			fatal(err)
		}
		trace.Start(f)
		defer trace.Stop()
	}
	// conversion allocates many short-lived objects; trade memory for less GC
	debug.SetGCPercent(400)
	if *memMB > 0 {
		// the garbage collector works harder to stay below the limit
		debug.SetMemoryLimit(int64(*memMB) << 20)
	}
	cfg, err := config.Load(*dataDir)
	if err != nil {
		fatal(err)
	}
	if *javaVer != "" {
		if p, ok := cfg.File("tables.json.gz"); ok {
			translate.SetDataFile(p)
		}
		t, err := translate.Load()
		if err != nil {
			fatal(err)
		}
		r, ok := t.JavaReleaseByName(*javaVer)
		if !ok {
			var names []string
			for _, r := range t.JavaReleases() {
				names = append(names, r.Name)
			}
			fatal(fmt.Errorf("unknown Java version %q (choose one of: %s)", *javaVer, strings.Join(names, ", ")))
		}
		cfg.Versions.JavaName, cfg.Versions.JavaDataVersion = r.Name, r.DataVersion
	}
	opts := convert.Options{
		Config:            cfg,
		Verbose:           *verbose,
		Workers:           *workers,
		CompressionLevel:  *level,
		IncludeUnfinished: *unfinished,
		LevelName:         *name,
	}
	spec := *replace
	if file, ok := strings.CutPrefix(spec, "@"); ok {
		// a file saved from the GUI's block replacement
		if spec, err = convert.ReadReplaceFile(file, target); err != nil {
			fatal(err)
		}
	}
	if opts.Replace, err = convert.ParseReplace(spec); err != nil {
		fatal(err)
	}
	for _, d := range strings.Split(*dims, ",") {
		switch strings.TrimSpace(strings.ToLower(d)) {
		case "overworld", "0":
			opts.Dimensions = append(opts.Dimensions, world.Overworld)
		case "nether", "the_nether", "-1", "1":
			opts.Dimensions = append(opts.Dimensions, world.Nether)
		case "end", "the_end", "2":
			opts.Dimensions = append(opts.Dimensions, world.End)
		case "":
		default:
			fatal(fmt.Errorf("unknown dimension %q", d))
		}
	}
	genWork := ""
	listenCancel(*jsonOut)
	if arc == "" && update.WorldInUse(in) {
		err := fmt.Errorf("the world is open in the game (or a server): close it, then convert")
		if *jsonOut {
			jsonFatal(err)
		}
		fatal(err)
	}
	if !*noSpace {
		old := false
		if from == "java" && arc == "" {
			if w, err := java.Open(in); err == nil {
				old = w.ReadDataVersion() < translate.MinJavaDataVersion
			}
		}
		job := update.SpaceJob{Source: in, Output: out, ToJava: target == "java", Generate: *generate && from == "java", Upgrade: old && *upgradeOld && !*generate, PackOutput: packOut != ""}
		if err := update.CheckSpace(job); err != nil {
			err = fmt.Errorf("%w (use -no-space-check to start anyway)", err)
			if *jsonOut {
				jsonFatal(err)
			}
			fatal(err)
		}
	}
	if *generate && from != "java" {
		fatal(fmt.Errorf("-generate works on Java worlds only"))
	}
	if arc != "" {
		unpacked, err := unpackInput(arc, *keepGen, *jsonOut, *quiet)
		if err != nil {
			if *jsonOut {
				jsonFatal(err)
			}
			fatal(err)
		}
		in = unpacked
	}
	if from == "java" {
		var upErr error
		if *generate {
			var set *update.ChunkSet
			in, set, genWork, upErr = generateFirst(in, *upgradeOld, *acceptEULA, cfg.Dir, opts.Dimensions, *genPar, *genServer, *genServers, *jsonOut, *quiet)
			if set != nil {
				opts.OnlyChunks = set.Has
			}
		} else {
			in, upErr = upgradeIfOld(in, out, *upgradeOld, *acceptEULA, cfg.Dir, *jsonOut, *quiet)
		}
		if upErr != nil {
			if *jsonOut {
				jsonFatal(upErr)
			}
			fatal(upErr)
		}
	}
	// the generated copy is kept for the next run until the conversion succeeds
	finishGenerated := func() {
		if genWork != "" && !*keepGen {
			removeAllRetry(genWork)
		}
	}
	if *jsonOut {
		runJSON(in, out, from, opts)
		if err := packOutput(out, packOut, target, true, *quiet); err != nil {
			jsonFatal(err)
		}
		finishGenerated()
		cleanup()
		return
	}
	var mu sync.Mutex
	lastPrint := time.Time{}
	progressLine := false
	opts.Logf = func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		if progressLine {
			fmt.Fprint(os.Stderr, "\n")
			progressLine = false
		}
		fmt.Fprintf(os.Stderr, format+"\n", args...)
	}
	if !*quiet {
		opts.Progress = func(done, total int64) {
			mu.Lock()
			defer mu.Unlock()
			if time.Since(lastPrint) < 200*time.Millisecond && done != total {
				return
			}
			lastPrint = time.Now()
			if total > 0 {
				fmt.Fprintf(os.Stderr, "\r%d / %d chunks (%.0f%%)   ", done, total, float64(done)*100/float64(total))
			} else {
				fmt.Fprintf(os.Stderr, "\r%d chunks   ", done)
			}
			progressLine = true
		}
	}
	fmt.Fprintf(os.Stderr, "%s -> %s: %s -> %s\n", from, target, in, out)
	var st *convert.Stats
	if from == "java" {
		st, err = convert.JavaToBedrock(in, out, opts)
	} else {
		st, err = convert.BedrockToJava(in, out, opts)
	}
	if progressLine {
		fmt.Fprint(os.Stderr, "\n")
	}
	if err != nil {
		fatal(err)
	}
	if err := noChunks(st, from); err != nil {
		removeAllRetry(out) // it holds nothing of the input
		fatal(err)
	}
	if err := packOutput(out, packOut, target, false, *quiet); err != nil {
		fatal(err)
	}
	finishGenerated()
	cleanup()
	fmt.Fprintf(os.Stderr, "done in %v: %d chunks converted, %d skipped, %d failed, %d block entities, %d entities\n",
		st.Duration.Round(time.Millisecond), st.Chunks, st.Skipped, st.Failed, st.BlockEntities, st.Entities)
	if st.TranslateErrs > 0 {
		fmt.Fprintf(os.Stderr, "%d block translation warnings (see above)\n", st.TranslateErrs)
	}
}

// noChunks is the error when every chunk was skipped: the converted world
// would hold nothing of the input (the game fills it with its own terrain),
// so it does not count as converted. An input without chunks is fine.
func noChunks(st *convert.Stats, from string) error {
	if st.Chunks > 0 || st.Skipped == 0 {
		return nil
	}
	if from == "java" {
		return fmt.Errorf("no chunks were converted: all %d chunks are not fully generated (maps that leave caves, ores and trees to the game, such as Earth maps). Convert again with -generate -accept-eula", st.Skipped)
	}
	return fmt.Errorf("no chunks were converted: all %d chunks were skipped", st.Skipped)
}

// jsonMode is -progress-json: errors go to the GUI as an "error" event, so
// it shows the reason instead of "exit status 1".
var jsonMode bool

func fatal(err error) {
	if jsonMode {
		jsonFatal(err)
	}
	cleanup()
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

// cleanups run before mcconv exits (the upgraded copy of an old world).
var cleanups []func()

func cleanup() {
	for _, f := range cleanups {
		f()
	}
	cleanups = nil
}

func updateData(args []string) {
	fs := flag.NewFlagSet("update-data", flag.ExitOnError)
	dataDir := fs.String("data", config.DefaultDir(), "data directory to write")
	javaDir := fs.String("java", "", `.minecraft folder (default: %APPDATA%\.minecraft)`)
	bedrockDir := fs.String("bedrock", "", "Bedrock install Content folder (default: auto-detect)")
	offline := fs.Bool("offline", false, "do not download new block tables")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: mcconv update-data [options]\n\n")
		fmt.Fprintf(os.Stderr, "Reads the installed Java/Bedrock games, downloads the newest block mappings\n")
		fmt.Fprintf(os.Stderr, "(GeyserMC) and writes versions.json, bedrock_entities.json and tables.json.gz.\n\n")
		fs.PrintDefaults()
	}
	fs.Parse(args)
	if err := update.Run(update.Options{DataDir: *dataDir, MinecraftDir: *javaDir, BedrockDir: *bedrockDir, Offline: *offline, Log: os.Stderr}); err != nil {
		fatal(err)
	}
}

// runJSON converts with machine readable output: one JSON object per line
// ({"t":"log"|"p"|"done"|"error", ...}).
func runJSON(in, out, from string, opts convert.Options) {
	var mu sync.Mutex
	enc := json.NewEncoder(os.Stdout)
	emit := func(v map[string]any) {
		mu.Lock()
		defer mu.Unlock()
		enc.Encode(v)
	}
	opts.Logf = func(format string, args ...any) {
		emit(map[string]any{"t": "log", "m": fmt.Sprintf(format, args...)})
	}
	var last time.Time
	opts.Progress = func(done, total int64) {
		mu.Lock()
		skip := time.Since(last) < 100*time.Millisecond && done != total
		if !skip {
			last = time.Now()
		}
		mu.Unlock()
		if !skip {
			emit(map[string]any{"t": "p", "d": done, "n": total})
		}
	}
	var st *convert.Stats
	var err error
	if from == "java" {
		st, err = convert.JavaToBedrock(in, out, opts)
	} else {
		st, err = convert.BedrockToJava(in, out, opts)
	}
	if err != nil {
		emit(map[string]any{"t": "error", "m": err.Error()})
		cleanup()
		os.Exit(1)
	}
	if err := noChunks(st, from); err != nil {
		// a failure: the empty world goes (the GUI removes it too)
		removeAllRetry(out)
		emit(map[string]any{"t": "error", "m": err.Error(), "code": "nochunks", "skipped": st.Skipped, "from": from})
		cleanup()
		os.Exit(1)
	}
	emit(map[string]any{"t": "done", "chunks": st.Chunks, "skipped": st.Skipped, "failed": st.Failed,
		"blockEntities": st.BlockEntities, "entities": st.Entities, "ms": st.Duration.Milliseconds(), "replaced": st.Replaced})
}

// jsonEmit writes one JSON event line (-progress-json).
var jsonMu sync.Mutex

func jsonEmit(v map[string]any) {
	jsonMu.Lock()
	defer jsonMu.Unlock()
	json.NewEncoder(os.Stdout).Encode(v)
}

func jsonFatal(err error) {
	jsonEmit(map[string]any{"t": "error", "m": err.Error()})
	cleanup()
	os.Exit(1)
}

// upgradeIfOld returns the world to convert: in itself, or for a Java world
// older than the oldest format mcconv reads (1.21.1), a copy upgraded by the
// official Minecraft server next to the output (removed by cleanup).
func upgradeIfOld(in, out string, allowed, eula bool, dataDir string, jsonOut, quiet bool) (string, error) {
	w, err := java.Open(in)
	if err != nil {
		return in, nil // reported by the conversion
	}
	dv := w.ReadDataVersion() // 0: before 1.9 (no DataVersion)
	if dv >= translate.MinJavaDataVersion {
		return in, nil
	}
	ver := "before 1.9"
	if dv > 0 {
		ver = fmt.Sprintf("DataVersion %d", dv)
	}
	if !allowed {
		return "", fmt.Errorf("this world was saved by an old Java Edition (%s); mcconv reads 1.21.1 and newer directly. Add -upgrade-old -accept-eula to upgrade a copy with the official Minecraft server first (the original world is not changed)", ver)
	}
	if !eula {
		return "", fmt.Errorf("upgrading the world runs the official Minecraft server, which needs the Minecraft EULA (https://aka.ms/MinecraftEULA): add -accept-eula if you accept it")
	}
	if dataDir == "" {
		dataDir = config.DefaultDir()
	}
	work := strings.TrimRight(out, `/\`) + ".mcconv-upgrade"
	os.RemoveAll(work) // left by a canceled run
	cleanups = append(cleanups, func() { removeAllRetry(work) })
	logf := func(format string, args ...any) {
		if jsonOut {
			jsonEmit(map[string]any{"t": "log", "m": fmt.Sprintf(format, args...)})
		} else {
			fmt.Fprintf(os.Stderr, format+"\n", args...)
		}
	}
	logf("this world was saved by an old Java Edition (%s): upgrading a copy with the official Minecraft %s server first", ver, java.ReadFormatName)
	progress := stepProgress(jsonOut, quiet)
	dir, err := update.UpgradeWorld(in, update.UpgradeOptions{
		DataDir: dataDir, Version: java.ReadFormatName, WorkDir: work, Logf: logf, Progress: progress,
	})
	if err != nil {
		return "", err
	}
	return dir, nil
}

// generateFirst lets the official server finish generating a copy of the
// Java world in (upgrading it first when it is older than mcconv reads).
// It returns the copy, the chunks of the source (only these are converted)
// and the work folder.
func generateFirst(in string, upgradeAllowed, eula bool, dataDir string, dims []world.Dimension, parallel int, server string, servers int, jsonOut, quiet bool) (string, *update.ChunkSet, string, error) {
	if servers < 0 || servers > 2 {
		return "", nil, "", fmt.Errorf("-generate-servers must be 0, 1 or 2, not %d", servers)
	}
	if server != "paper" && server != "official" {
		return "", nil, "", fmt.Errorf("-generate-server must be paper or official, not %q", server)
	}
	w, err := java.Open(in)
	if err != nil {
		return "", nil, "", err
	}
	dv := w.ReadDataVersion()
	old := dv < translate.MinJavaDataVersion
	if old && !upgradeAllowed {
		return "", nil, "", fmt.Errorf("this world was saved by an old Java Edition (DataVersion %d); add -upgrade-old as well to upgrade it before generating", dv)
	}
	if !eula {
		return "", nil, "", fmt.Errorf("generating the world runs the official Minecraft server, which needs the Minecraft EULA (https://aka.ms/MinecraftEULA): add -accept-eula if you accept it")
	}
	if dataDir == "" {
		dataDir = config.DefaultDir()
	}
	work := update.GenerateDir(in)
	logf := func(format string, args ...any) {
		if jsonOut {
			jsonEmit(map[string]any{"t": "log", "m": fmt.Sprintf(format, args...)})
		} else {
			fmt.Fprintf(os.Stderr, format+"\n", args...)
		}
	}
	finished := false
	cleanups = append(cleanups, func() {
		if !finished {
			logf("the partly generated copy is kept in %s: run the same conversion again to continue (delete the folder to start over)", work)
		}
	})
	progress := stepProgress(jsonOut, quiet)
	generating.Store(true)
	defer generating.Store(false)
	dir, set, err := update.GenerateWorld(in, update.GenerateOptions{
		UpgradeOptions: update.UpgradeOptions{DataDir: dataDir, Version: java.ReadFormatName, WorkDir: work, Logf: logf, Progress: progress},
		Upgrade:        old,
		Parallel:       parallel,
		Server:         server,
		Servers:        servers,
		Cancel:         genCancel,
		Dimensions:     dims,
	})
	if err != nil {
		return "", nil, "", err
	}
	finished = true
	return dir, set, work, nil
}

// stepProgress reports the steps before a conversion (downloads, copy,
// upgrade, generation). Some run at the same time (the downloads while the
// world is copied), so each step is throttled on its own and the terminal
// line shows every step that is still running.
func stepProgress(jsonOut, quiet bool) func(step string, done, total int64) {
	var mu sync.Mutex
	last := map[string]time.Time{}
	type state struct{ done, total int64 }
	running := map[string]state{}
	var order []string
	return func(step string, done, total int64) {
		mu.Lock()
		defer mu.Unlock()
		if time.Since(last[step]) < 150*time.Millisecond && done != total {
			return
		}
		last[step] = time.Now()
		if jsonOut {
			jsonEmit(map[string]any{"t": "step", "s": step, "d": done, "n": total})
			return
		}
		if quiet {
			return
		}
		if _, ok := running[step]; !ok {
			order = append(order, step)
		}
		running[step] = state{done, total}
		var parts []string
		for _, s := range order {
			st := running[s]
			if s == "upgrade" || s == "generate" {
				parts = append(parts, fmt.Sprintf("%s: %d / %d chunks", s, st.done, st.total))
			} else {
				parts = append(parts, fmt.Sprintf("%s: %.0f / %.0f MB", s, float64(st.done)/(1<<20), float64(st.total)/(1<<20)))
			}
		}
		fmt.Fprintf(os.Stderr, "\r%s   ", strings.Join(parts, "   "))
		if done == total {
			fmt.Fprint(os.Stderr, "\n")
			delete(running, step)
			for i, s := range order {
				if s == step {
					order = append(order[:i], order[i+1:]...)
					break
				}
			}
		}
	}
}

// say prints a log line (a JSON event for the GUI).
func say(jsonOut bool, format string, args ...any) {
	if jsonOut {
		jsonEmit(map[string]any{"t": "log", "m": fmt.Sprintf(format, args...)})
	} else {
		fmt.Fprintf(os.Stderr, format+"\n", args...)
	}
}

// unpackInput unpacks a .mcworld / .zip input next to it and returns the
// world folder. The unpacked copy is removed when mcconv ends, unless a
// generation of it can still be continued.
func unpackInput(arc string, keepGen, jsonOut, quiet bool) (string, error) {
	work := archive.WorkDir(arc)
	cleanups = append(cleanups, func() {
		if keepGen {
			return
		}
		if st := update.ReadGenerateState(update.GenerateDir(archive.WorldDir(arc))); st != nil && !st.Finished {
			return // a paused generation continues from it
		}
		removeAllRetry(work)
	})
	if archive.Unpacked(arc) {
		say(jsonOut, "using the world unpacked earlier in %s", work)
		return archive.WorldDir(arc), nil
	}
	say(jsonOut, "unpacking %s to %s", filepath.Base(arc), work)
	progress := stepProgress(jsonOut, quiet)
	return archive.Unpack(arc, nil, func(done, total int64) { progress("unzip", done, total) })
}

// packOutput packs the converted folder into the .mcworld / .zip the
// output named (a Java world inside a folder named like the file).
func packOutput(dir, dst, target string, jsonOut, quiet bool) error {
	if dst == "" {
		return nil
	}
	inner := ""
	if target == "java" {
		inner = strings.TrimSuffix(filepath.Base(dst), filepath.Ext(dst)) + "/"
	}
	say(jsonOut, "packing the world into %s", dst)
	progress := stepProgress(jsonOut, quiet)
	if err := archive.Pack(dir, dst, inner, nil, func(done, total int64) { progress("pack", done, total) }); err != nil {
		return fmt.Errorf("pack %s: %w", dst, err)
	}
	removeAllRetry(dir)
	return nil
}

// A cancel (a "cancel" line on stdin from the GUI, or Ctrl+C) during a
// generation lets the servers save and stop, so the next run continues
// cleanly; at any other time mcconv stops at once.
var (
	genCancel  = make(chan struct{})
	cancelOnce sync.Once
	generating atomic.Bool
)

func listenCancel(fromStdin bool) {
	cancel := func() {
		if !generating.Load() {
			cleanup()
			os.Exit(1)
		}
		cancelOnce.Do(func() { close(genCancel) })
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	go func() {
		for range sig {
			cancel()
		}
	}()
	if fromStdin {
		go func() {
			sc := bufio.NewScanner(os.Stdin)
			for sc.Scan() {
				if strings.TrimSpace(sc.Text()) == "cancel" {
					cancel()
				}
			}
		}()
	}
}

// removeAllRetry removes a folder; files may still be held for a moment by
// the server process that just exited.
func removeAllRetry(dir string) {
	for i := 0; i < 20; i++ {
		if err := os.RemoveAll(dir); err == nil {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
}
