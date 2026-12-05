package update

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"mcconv/internal/translate/gen"
)

// Sources of the translation tables (all freely licensed).
const (
	geyserRaw   = "https://raw.githubusercontent.com/GeyserMC/mappings/master/"
	pmmpRaw     = "https://raw.githubusercontent.com/pmmp/BedrockData/master/"
	schemaAPI   = "https://api.github.com/repos/opencollab-incubator/BedrockBlockUpgradeSchema/contents/"
	schemaRaw   = "https://raw.githubusercontent.com/opencollab-incubator/BedrockBlockUpgradeSchema/master/"
	paletteRaw  = "https://raw.githubusercontent.com/GeyserMC/Geyser/master/core/src/main/resources/bedrock/"
	httpTimeout = 60 * time.Second
)

var client = &http.Client{Timeout: httpTimeout}

func download(url, dst string) error {
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", url, resp.Status)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// TablesResult describes freshly built tables.
type TablesResult struct {
	JavaVersion     string
	JavaDataVersion int
	BedrockVersion  string
	Path            string
}

// UpdateTables downloads the newest GeyserMC mappings (and the pmmp /
// BedrockBlockUpgradeSchema data), reads the matching Java block states from
// the installed game with its data generator, and writes tables.json.gz.
func UpdateTables(dataDir, minecraftDir string, logf func(string, ...any)) (*TablesResult, error) {
	if minecraftDir == "" {
		minecraftDir = DefaultMinecraftDir()
	}
	tmp, err := os.MkdirTemp("", "mcconv-tables-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	geyser, pmmp, schemas := filepath.Join(tmp, "geyser"), filepath.Join(tmp, "pmmp"), filepath.Join(tmp, "schemas")
	for _, d := range []string{geyser, pmmp, schemas} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	logf("Downloading GeyserMC mappings...")
	for _, f := range []string{"README.md", "blocks.nbt", "items.json", "biomes.json"} {
		if err := download(geyserRaw+f, filepath.Join(geyser, f)); err != nil {
			return nil, err
		}
	}
	readme, _ := os.ReadFile(filepath.Join(geyser, "README.md"))
	m := regexp.MustCompile(`Java Edition ([0-9]+(?:\.[0-9]+)*) and Minecraft: Bedrock Edition ([0-9]+(?:\.[0-9]+)*)`).FindSubmatch(readme)
	if m == nil {
		return nil, fmt.Errorf("cannot read the versions from the GeyserMC mappings README")
	}
	javaVer, bedrockVer := string(m[1]), string(m[2])
	logf("  mappings for Java %s / Bedrock %s", javaVer, bedrockVer)
	for _, f := range []string{"biome_id_map.json", "banner_patterns.json", "entity_id_map.json"} {
		if err := download(pmmpRaw+f, filepath.Join(pmmp, f)); err != nil {
			return nil, err
		}
	}
	logf("Downloading Bedrock block upgrade schemas...")
	if err := downloadSchemas(schemas); err != nil {
		return nil, err
	}

	palette := downloadPalette(bedrockVer, tmp, logf)

	logf("Reading Java %s block states with the game's data generator...", javaVer)
	report, dv, err := runDataGenerator(minecraftDir, javaVer, filepath.Join(tmp, "gen"))
	if err != nil {
		return nil, err
	}
	data, err := gen.Build(gen.Options{Report: report, JavaVersion: javaVer, JavaDataVersion: dv,
		GeyserDir: geyser, PmmpDir: pmmp, UpgradeDir: schemas, BedrockPalette: palette})
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	out := filepath.Join(dataDir, "tables.json.gz")
	if err := os.WriteFile(out+".tmp", data, 0o644); err != nil {
		return nil, err
	}
	if err := os.Rename(out+".tmp", out); err != nil {
		return nil, err
	}
	return &TablesResult{JavaVersion: javaVer, JavaDataVersion: dv, BedrockVersion: bedrockVer, Path: out}, nil
}

// downloadPalette fetches GeyserMC's list of every Bedrock block state for
// the Bedrock version (block_palette.26_60.nbt for 1.26.60). It is optional:
// without it the built-in list is used. Returns "" if it is not available.
func downloadPalette(bedrockVer, dir string, logf func(string, ...any)) string {
	parts := strings.Split(bedrockVer, ".")
	if len(parts) >= 3 && parts[0] == "1" {
		parts = parts[1:3]
	}
	name := "block_palette." + strings.Join(parts, "_") + ".nbt"
	logf("Downloading the Bedrock block list (%s)...", name)
	dst := filepath.Join(dir, name)
	if err := download(paletteRaw+name, dst); err != nil {
		logf("  not available (%v); the built-in list is used", err)
		return ""
	}
	return dst
}

func downloadSchemas(dst string) error {
	var files []string
	for _, dir := range []string{"nbt_upgrade_schema", ""} {
		resp, err := client.Get(schemaAPI + dir)
		if err != nil {
			return err
		}
		var list []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		}
		err = json.NewDecoder(resp.Body).Decode(&list)
		resp.Body.Close()
		if err != nil {
			return fmt.Errorf("upgrade schema list: %w", err)
		}
		for _, e := range list {
			if e.Type == "file" && regexp.MustCompile(`^\d{4}_.*\.json$`).MatchString(e.Name) {
				p := e.Name
				if dir != "" {
					p = dir + "/" + e.Name
				}
				files = append(files, p)
			}
		}
	}
	if len(files) == 0 {
		return fmt.Errorf("no upgrade schemas found")
	}
	for _, f := range files {
		if err := download(schemaRaw+f, filepath.Join(dst, filepath.Base(f))); err != nil {
			return err
		}
	}
	return nil
}

type versionJSON struct {
	JavaVersion struct {
		Component    string `json:"component"`
		MajorVersion int    `json:"majorVersion"`
	} `json:"javaVersion"`
	Libraries []struct {
		Downloads struct {
			Artifact struct {
				Path string `json:"path"`
			} `json:"artifact"`
		} `json:"downloads"`
		Rules []struct {
			Action string `json:"action"`
			OS     struct {
				Name string `json:"name"`
			} `json:"os"`
		} `json:"rules"`
	} `json:"libraries"`
}

// runDataGenerator runs net.minecraft.data.Main --reports from an installed
// client and returns reports/blocks.json and the version's DataVersion.
func runDataGenerator(minecraftDir, version, out string) (string, int, error) {
	vdir := filepath.Join(minecraftDir, "versions", version)
	jar := filepath.Join(vdir, version+".jar")
	raw, err := os.ReadFile(filepath.Join(vdir, version+".json"))
	if err != nil {
		return "", 0, fmt.Errorf("Java Edition %s is not installed: start it once in the Minecraft launcher, then try again", version)
	}
	var vj versionJSON
	if err := json.Unmarshal(raw, &vj); err != nil {
		return "", 0, err
	}
	jv, err := readJarVersion(jar)
	if err != nil {
		return "", 0, fmt.Errorf("Java Edition %s: %v (start it once in the launcher)", version, err)
	}
	cp := []string{jar}
	// Missing libraries are skipped: the data generator needs only some of
	// them, and other launchers may not have downloaded the rest (natives,
	// networking). They are named if the generator fails.
	var missing []string
	for _, l := range vj.Libraries {
		if !allowedOnThisOS(l.Rules) || l.Downloads.Artifact.Path == "" {
			continue
		}
		p := filepath.Join(minecraftDir, "libraries", filepath.FromSlash(l.Downloads.Artifact.Path))
		if _, err := os.Stat(p); err != nil {
			if !strings.Contains(filepath.Base(p), "-natives-") {
				missing = append(missing, filepath.Base(p))
			}
			continue
		}
		cp = append(cp, p)
	}
	java, err := findJavaRuntime(vj.JavaVersion.Component, vj.JavaVersion.MajorVersion)
	if err != nil {
		return "", 0, err
	}
	cmd := exec.Command(java, "-cp", strings.Join(cp, string(os.PathListSeparator)), "net.minecraft.data.Main", "--reports", "--output", out)
	hideWindow(cmd)
	var log bytes.Buffer
	cmd.Stdout, cmd.Stderr = &log, &log
	if err := cmd.Run(); err != nil {
		if len(missing) > 0 {
			return "", 0, fmt.Errorf("data generator failed: %v (missing %s: start Java Edition %s once in the official launcher)\n%s",
				err, strings.Join(missing, ", "), version, lastLines(log.String(), 8))
		}
		return "", 0, fmt.Errorf("data generator failed: %v\n%s", err, lastLines(log.String(), 8))
	}
	report := filepath.Join(out, "reports", "blocks.json")
	if _, err := os.Stat(report); err != nil {
		return "", 0, fmt.Errorf("data generator did not write %s", report)
	}
	return report, jv.WorldVersion, nil
}

func allowedOnThisOS(rules []struct {
	Action string `json:"action"`
	OS     struct {
		Name string `json:"name"`
	} `json:"os"`
}) bool {
	if len(rules) == 0 {
		return true
	}
	osName := map[string]string{"windows": "windows", "darwin": "osx", "linux": "linux"}[runtime.GOOS]
	allowed := false
	for _, r := range rules {
		if r.OS.Name == "" || r.OS.Name == osName {
			allowed = r.Action == "allow"
		}
	}
	return allowed
}

// findJavaRuntime looks for a Java runtime of at least the given major
// version: the launchers' bundled runtimes first, then JAVA_HOME and PATH.
func findJavaRuntime(component string, major int) (string, error) {
	exe := "java"
	if runtime.GOOS == "windows" {
		exe = "javaw.exe"
	}
	var cands []string
	add := func(globs ...string) {
		for _, g := range globs {
			// a folder variable that is not set (APPDATA outside Windows)
			// leaves a relative pattern: never look in the current folder
			if !filepath.IsAbs(g) {
				continue
			}
			m, _ := filepath.Glob(g)
			sort.Sort(sort.Reverse(sort.StringSlice(m)))
			cands = append(cands, m...)
		}
	}
	appdata, local, home := os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA"), os.Getenv("USERPROFILE")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	mc := DefaultMinecraftDir() // ~/.minecraft outside Windows
	if component != "" {
		add(filepath.Join(mc, "runtime", component, "*", component, "bin", exe),
			filepath.Join(local, "Packages", "Microsoft.4297127D64EC6_8wekyb3d8bbwe", "LocalCache", "Local", "runtime", component, "*", component, "bin", exe),
			filepath.Join(os.Getenv("ProgramFiles(x86)"), "Minecraft Launcher", "runtime", component, "*", component, "bin", exe))
	}
	add(filepath.Join(mc, "runtime", "*", "*", "*", "bin", exe),
		filepath.Join(home, ".lunarclient", "jre", "*", "*", "bin", exe),
		filepath.Join(appdata, "PrismLauncher", "java", "*", "bin", exe),
		filepath.Join(home, ".local", "share", "PrismLauncher", "java", "*", "bin", exe),
		filepath.Join(os.Getenv("JAVA_HOME"), "bin", exe),
		filepath.Join(os.Getenv("ProgramFiles"), "Java", "*", "bin", exe),
		filepath.Join(os.Getenv("ProgramFiles"), "Eclipse Adoptium", "*", "bin", exe),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "jdk-*", "bin", exe))
	if p, err := exec.LookPath("java"); err == nil {
		cands = append(cands, p)
	}
	for _, c := range cands {
		if javaMajor(c) >= major {
			return c, nil
		}
	}
	return "", fmt.Errorf("no Java %d runtime found: start Minecraft Java Edition once with the official launcher (it installs one) or install Java %d", major, major)
}

// javaMajor reads JAVA_VERSION from the runtime's release file. A runtime
// built for another CPU (OS_ARCH) counts as none: on a Raspberry Pi an x64
// runtime cannot start. Links such as /usr/bin/java are followed first.
func javaMajor(exe string) int {
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(exe)), "release"))
	if err != nil {
		return 0
	}
	if m := regexp.MustCompile(`(?m)^OS_ARCH="([^"]*)"`).FindSubmatch(b); m != nil && !archMatches(string(m[1])) {
		return 0
	}
	m := regexp.MustCompile(`JAVA_VERSION="(\d+)`).FindSubmatch(b)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(string(m[1]))
	return n
}

// archMatches reports whether a Java OS_ARCH names this program's CPU
// (unknown names are accepted).
func archMatches(a string) bool {
	names := map[string][]string{
		"amd64": {"amd64", "x86_64", "x64"},
		"arm64": {"aarch64", "arm64"},
		"386":   {"x86", "i386", "i586", "i686"},
		"arm":   {"arm", "aarch32"},
	}
	a = strings.ToLower(a)
	known := false
	for goarch, l := range names {
		for _, n := range l {
			if n == a {
				if goarch == runtime.GOARCH {
					return true
				}
				known = true
			}
		}
	}
	return !known
}
