package update

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
)

// Generation runs on Paper by default: it generates chunks about twice as
// fast as the official server (it uses more CPU threads), with the same
// terrain. When there is no Paper build for the version, or Paper cannot be
// downloaded or started, the official server is used.

const paperBuilds = "https://fill.papermc.io/v3/projects/paper/versions/%s/builds"

// userAgent identifies mcconv to the download APIs (PaperMC asks for one).
const userAgent = "mcconv-world-converter"

type paperBuild struct {
	ID        int    `json:"id"`
	Channel   string `json:"channel"`
	Downloads map[string]struct {
		Name      string `json:"name"`
		Size      int64  `json:"size"`
		URL       string `json:"url"`
		Checksums struct {
			SHA256 string `json:"sha256"`
		} `json:"checksums"`
	} `json:"downloads"`
}

// paperInfo is kept next to the jar (used when there is no connection).
type paperInfo struct {
	Build  int    `json:"build"`
	SHA256 string `json:"sha256"`
}

func getUA(url string) ([]byte, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

// preparePaper downloads the newest stable Paper build of o.Version (once)
// and returns its folder (the server runs there; paper.jar).
func preparePaper(o *UpgradeOptions) (string, error) {
	dir := filepath.Join(o.DataDir, "server", "paper-"+o.Version)
	jar := filepath.Join(dir, "paper.jar")
	infoPath := filepath.Join(dir, "paper.json")
	var have paperInfo
	if b, err := os.ReadFile(infoPath); err == nil {
		json.Unmarshal(b, &have)
	}
	raw, err := getUA(fmt.Sprintf(paperBuilds, o.Version))
	if err != nil {
		// offline: use the jar downloaded before
		if have.SHA256 != "" && fileSHA256(jar) == have.SHA256 {
			return dir, nil
		}
		return "", err
	}
	var builds []paperBuild
	if err := json.Unmarshal(raw, &builds); err != nil {
		return "", err
	}
	var best *paperBuild
	for i := range builds {
		b := &builds[i]
		if b.Channel == "STABLE" && (best == nil || b.ID > best.ID) {
			best = b
		}
	}
	if best == nil {
		return "", fmt.Errorf("there is no stable Paper build for Minecraft %s yet", o.Version)
	}
	d, ok := best.Downloads["server:default"]
	if !ok || d.URL == "" || d.Checksums.SHA256 == "" {
		return "", fmt.Errorf("Paper build %d has no server download", best.ID)
	}
	if have.SHA256 == d.Checksums.SHA256 && fileSHA256(jar) == have.SHA256 {
		return dir, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	o.logf("downloading Paper %s build %d (%.0f MB)", o.Version, best.ID, float64(d.Size)/(1<<20))
	err = downloadHashed(d.URL, jar, d.Checksums.SHA256, sha256.New, func(done int64) {
		o.progress("server", done, d.Size)
	})
	if err != nil {
		return "", fmt.Errorf("download Paper: %w", err)
	}
	b, _ := json.Marshal(paperInfo{Build: best.ID, SHA256: d.Checksums.SHA256})
	os.WriteFile(infoPath, b, 0o644)
	return dir, nil
}

func fileSHA256(p string) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// paperWatchdogSecs replaces Spigot's timeout-time (60 s): loading a tile
// with forceload holds the server until its chunks are generated, which
// takes minutes on a slow PC (a Raspberry Pi). Paper would treat that as a
// crash and stop. mcconv watches for a stall itself (no chunk for 15 min).
const paperWatchdogSecs = 3600

var reTimeout = regexp.MustCompile(`(?m)^(\s+timeout-time:[ \t]*)-?\d+`)

// paperNoWatchdog sets timeout-time in dir/spigot.yml (Paper fills in the
// other settings when it starts).
func paperNoWatchdog(dir string) error {
	p := filepath.Join(dir, "spigot.yml")
	b, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return os.WriteFile(p, []byte(fmt.Sprintf("settings:\n  timeout-time: %d\n", paperWatchdogSecs)), 0o644)
	}
	if err != nil {
		return err
	}
	var out []byte
	switch {
	case reTimeout.Match(b):
		out = reTimeout.ReplaceAll(b, []byte(fmt.Sprintf("${1}%d", paperWatchdogSecs)))
	case regexp.MustCompile(`(?m)^settings:[ \t]*\r?$`).Match(b):
		out = regexp.MustCompile(`(?m)^settings:[ \t]*\r?$`).ReplaceAll(b, []byte(fmt.Sprintf("settings:\n  timeout-time: %d", paperWatchdogSecs)))
	default:
		out = append(b, []byte(fmt.Sprintf("\nsettings:\n  timeout-time: %d\n", paperWatchdogSecs))...)
	}
	if string(out) == string(b) {
		return nil
	}
	return os.WriteFile(p, out, 0o644)
}
