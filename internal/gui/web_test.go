package gui

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCallBinding(t *testing.T) {
	type pair struct{ A, B int }
	cases := []struct {
		f    any
		args string
		want any
		err  string
	}{
		{func(a, b int) int { return a + b }, `[2,3]`, 5, ""},
		{func(p pair) (string, error) { return strings.Repeat("x", p.A+p.B), nil }, `[{"A":1,"B":2}]`, "xxx", ""},
		{func() error { return errors.New("boom") }, `[]`, nil, "boom"},
		{func() {}, ``, nil, ""},
		{func(s string) string { return s }, `[1]`, nil, "argument 1"},
		{func(s string) string { return s }, `[]`, nil, "0 arguments, want 1"},
	}
	for i, c := range cases {
		got, err := callBinding(c.f, json.RawMessage(c.args))
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%d: error %v, want %q", i, err, c.err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%d: %v, %v; want %v", i, got, err, c.want)
		}
	}
}

// startWeb runs a server with a test binding and returns its address and
// a client that has opened the page with the key.
func startWeb(t *testing.T) (*webServer, string, *http.Client, chan struct{}) {
	t.Helper()
	store := openUIStore(filepath.Join(t.TempDir(), "settings.json"))
	s := newWebServer(store, "mcconv <test>", map[string]any{"dialog": false}, func(*App) map[string]any {
		return map[string]any{"mcAdd": func(a, b int) int { return a + b }}
	})
	l, url, err := s.listen()
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { s.serveUntilIdle(l, stop, time.Hour, time.Hour); close(done) }()
	t.Cleanup(func() { close(stop); <-done })
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	r, err := c.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != 200 || r.Request.URL.RawQuery != "" {
		t.Fatalf("opening %s: %d %s", url, r.StatusCode, r.Request.URL)
	}
	return s, "http://" + s.addr, c, done
}

// Two mcconv running at once in the same browser: cookies are shared
// between the ports of 127.0.0.1 (as in browsers and cookiejar), and the
// second one's key must not lock the first one's page out.
func TestWebTwoAtOnce(t *testing.T) {
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	var bases []string
	for i := 0; i < 2; i++ {
		store := openUIStore(filepath.Join(t.TempDir(), "settings.json"))
		s := newWebServer(store, "t", nil, func(*App) map[string]any {
			return map[string]any{"mcAdd": func(a, b int) int { return a + b }}
		})
		l, url, err := s.listen()
		if err != nil {
			t.Fatal(err)
		}
		stop, done := make(chan struct{}), make(chan struct{})
		go func() { s.serveUntilIdle(l, stop, time.Hour, time.Hour); close(done) }()
		t.Cleanup(func() { close(stop); <-done })
		r, err := c.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		bases = append(bases, "http://"+s.addr)
	}
	for _, base := range bases {
		req, _ := http.NewRequest("POST", base+"/call/mcAdd", strings.NewReader("[1,2]"))
		req.Header.Set("X-Mcconv", "1")
		r, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if r.StatusCode != 200 {
			t.Errorf("%s after a second mcconv opened: %d", base, r.StatusCode)
		}
	}
}

func TestWebPage(t *testing.T) {
	_, base, c, _ := startWeb(t)
	r, err := c.Get(base + "/")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	page := string(b)
	for _, want := range []string{"<title>mcconv &lt;test&gt;</title>", `"mcAdd"`, `"mcStart"`, `"dialog":false`, "window.__mcUpload"} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %s", want)
		}
	}
	if strings.Contains(page, webPlaceholder) || strings.Contains(page, storePlaceholder) {
		t.Error("placeholders left in the page")
	}
}

func TestWebRefusesStrangers(t *testing.T) {
	s, base, _, _ := startWeb(t)
	get := func(c *http.Client, req *http.Request) int {
		r, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r.StatusCode
	}
	// no key
	req, _ := http.NewRequest("GET", base+"/", nil)
	if code := get(http.DefaultClient, req); code != 403 {
		t.Errorf("without the key: %d", code)
	}
	// wrong key
	req, _ = http.NewRequest("GET", base+"/?k=nope", nil)
	if code := get(http.DefaultClient, req); code != 403 {
		t.Errorf("with a wrong key: %d", code)
	}
	// another host name (DNS rebinding), even with the right key
	req, _ = http.NewRequest("GET", base+"/?k="+s.key, nil)
	req.Host = "evil.example:80"
	if code := get(http.DefaultClient, req); code != 403 {
		t.Errorf("another host: %d", code)
	}
	// a call without the key
	req, _ = http.NewRequest("POST", base+"/call/mcAdd", strings.NewReader("[1,2]"))
	req.Header.Set("X-Mcconv", "1")
	if code := get(http.DefaultClient, req); code != 403 {
		t.Errorf("call without the key: %d", code)
	}
}

func call(t *testing.T, c *http.Client, base, name, args string, header bool) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest("POST", base+"/call/"+name, strings.NewReader(args))
	if header {
		req.Header.Set("X-Mcconv", "1")
	}
	r, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	var out map[string]any
	json.NewDecoder(r.Body).Decode(&out)
	return r.StatusCode, out
}

func TestWebCall(t *testing.T) {
	_, base, c, _ := startWeb(t)
	if code, out := call(t, c, base, "mcAdd", "[2,40]", true); code != 200 || out["r"] != 42.0 {
		t.Errorf("mcAdd: %d %v", code, out)
	}
	if code, out := call(t, c, base, "mcAdd", `["x",1]`, true); code != 200 || out["e"] == nil {
		t.Errorf("bad argument: %d %v", code, out)
	}
	if code, _ := call(t, c, base, "mcNothing", "[]", true); code != 404 {
		t.Errorf("unknown name: %d", code)
	}
	// a form on another site cannot set the header
	if code, _ := call(t, c, base, "mcAdd", "[1,1]", false); code != 404 {
		t.Errorf("without the header: %d", code)
	}
	// settings are saved through the shared bindings
	if code, out := call(t, c, base, "mcStoreSet", `["mcconv.theme","dark"]`, true); code != 200 || out["e"] != nil {
		t.Errorf("mcStoreSet: %d %v", code, out)
	}
}

func TestWebEvents(t *testing.T) {
	s, base, c, _ := startWeb(t)
	r, err := c.Get(base + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	br := bufio.NewReader(r.Body)
	if l, _ := br.ReadString('\n'); !strings.HasPrefix(l, ": hello") {
		t.Fatalf("first line %q", l)
	}
	if d, was := s.idle(); d != 0 || !was {
		t.Errorf("idle with a page open: %v %v", d, was)
	}
	s.broadcast(map[string]any{"t": "log", "m": "hi"})
	for {
		l, err := br.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(l, "data: ") {
			if strings.TrimSpace(l) != `data: {"m":"hi","t":"log"}` {
				t.Errorf("event %q", l)
			}
			break
		}
	}
}

func TestWebUpload(t *testing.T) {
	s, base, c, _ := startWeb(t)
	up := func(name, body string) (int, string) {
		req, _ := http.NewRequest("POST", base+"/upload?name="+name, strings.NewReader(body))
		req.Header.Set("X-Mcconv", "1")
		r, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		var out struct{ Path string }
		json.NewDecoder(r.Body).Decode(&out)
		return r.StatusCode, out.Path
	}
	code, p := up("My%20World.mcworld", "PK-data")
	if code != 200 || filepath.Base(p) != "My World.mcworld" {
		t.Fatalf("upload: %d %q", code, p)
	}
	if b, err := os.ReadFile(p); err != nil || string(b) != "PK-data" {
		t.Errorf("saved file: %q %v", b, err)
	}
	// the same name again goes to its own folder
	if code, p2 := up("My%20World.mcworld", "2"); code != 200 || p2 == p {
		t.Errorf("second upload: %d %q", code, p2)
	}
	// a path in the name stays inside the folder
	if code, p3 := up("..%2F..%2Fx.zip", "z"); code != 200 || filepath.Dir(filepath.Dir(p3)) != s.uploads {
		t.Errorf("name with a path: %d %q (folder %s)", code, p3, s.uploads)
	}
	if code, _ := up("notes.txt", "x"); code != 400 {
		t.Errorf("a .txt: %d", code)
	}
	root := s.uploads
	s.cleanup()
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Errorf("uploads not removed: %v", err)
	}
}

// A dropped file that would not fit in the temporary folder (with its
// unpacked world) is refused before anything is written.
func TestWebUploadRoom(t *testing.T) {
	s, base, c, _ := startWeb(t)
	var free int64
	old := tempFree
	tempFree = func(string) (int64, bool) { return free, true }
	t.Cleanup(func() { tempFree = old })

	// a zip holding 100 MB of zeros: small to send, large unpacked
	var zb bytes.Buffer
	zw := zip.NewWriter(&zb)
	fw, _ := zw.Create("world/db/big")
	fw.Write(make([]byte, 100<<20))
	zw.Close()
	b := zb.Bytes()
	at := bytes.LastIndex(b, []byte{0x50, 0x4b, 0x01, 0x02}) // the only file: its directory entry
	if at < 0 {
		t.Fatal("no central directory")
	}
	post := func(url string, body []byte) (int, string) {
		req, _ := http.NewRequest("POST", base+url, bytes.NewReader(body))
		req.Header.Set("X-Mcconv", "1")
		r, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		msg, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(msg)
	}
	check := func() (int, string) {
		return post(fmt.Sprintf("/upload-check?size=%d&at=%d", len(b), at), b[at:])
	}
	need := int64(len(b)) + 100<<20 + dropMargin

	free = need - 1
	if code, msg := check(); code != 507 || !strings.Contains(msg, "TMPDIR") {
		t.Errorf("check with too little room: %d %q", code, msg)
	}
	free = need
	if code, msg := check(); code != 204 {
		t.Errorf("check with room: %d %q", code, msg)
	}
	// the upload itself refuses a file larger than the free space
	free = int64(len(b)) + dropMargin - 1
	if code, _ := post("/upload?name=w.zip", b); code != 507 || s.uploads != "" {
		t.Errorf("upload with too little room: %d, folder %q", code, s.uploads)
	}
	free = need
	code, msg := post("/upload?name=w.zip", b)
	if code != 200 {
		t.Errorf("upload with room: %d", code)
	}
	var first struct{ Path string }
	json.Unmarshal([]byte(msg), &first)
	// the file dropped before counts as free (it goes when the next comes),
	// but a refused file leaves it in place
	free = need - int64(len(b))
	if code, msg := check(); code != 204 {
		t.Errorf("check counting the earlier drop: %d %q", code, msg)
	}
	free = need - int64(len(b)) - 1
	if code, _ := check(); code != 507 {
		t.Errorf("check with too little room beside the earlier drop: %d", code)
	}
	free = dropMargin - 1
	if code, _ := post("/upload?name=w2.zip", b); code != 507 {
		t.Errorf("upload with too little room beside the earlier drop: %d", code)
	}
	if _, err := os.Stat(first.Path); err != nil {
		t.Errorf("a refused drop removed the earlier one: %v", err)
	}
	// a body without a size (chunked) cannot be checked: refused
	pr, pw := io.Pipe()
	go func() { pw.Write(b); pw.Close() }()
	req, _ := http.NewRequest("POST", base+"/upload?name=w3.zip", pr)
	req.Header.Set("X-Mcconv", "1")
	if r, err := c.Do(req); err != nil || r.StatusCode != http.StatusLengthRequired {
		t.Errorf("upload without a size: %v %v", r, err)
	} else {
		r.Body.Close()
	}
	// broken requests
	if code, _ := post("/upload-check?size=10&at=20", nil); code != 400 {
		t.Errorf("at past the end: %d", code)
	}
	if code, _ := post(fmt.Sprintf("/upload-check?size=%d&at=0", len(b)), []byte("not a zip")); code != 400 {
		t.Errorf("short body: %d", code)
	}
	s.cleanup()
}

// A new drop removes the files dropped before (and what was unpacked from
// them); only files in mcconv-drop-* folders count as dropped.
func TestWebDropOld(t *testing.T) {
	s, base, c, _ := startWeb(t)
	up := func(name string) string {
		req, _ := http.NewRequest("POST", base+"/upload?name="+name, strings.NewReader("PK"))
		req.Header.Set("X-Mcconv", "1")
		r, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		var out struct{ Path string }
		json.NewDecoder(r.Body).Decode(&out)
		return out.Path
	}
	first := up("a.zip")
	os.MkdirAll(first+".mcconv-unzip/world", 0o755) // unpacked by a conversion
	if !isDropped(first) {
		t.Errorf("isDropped(%s) = false", first)
	}
	second := up("b.zip")
	if _, err := os.Stat(filepath.Dir(first)); !os.IsNotExist(err) {
		t.Errorf("the first drop was kept: %v", err)
	}
	if _, err := os.Stat(second); err != nil {
		t.Errorf("the new drop: %v", err)
	}
	for _, p := range []string{filepath.Join(t.TempDir(), "w.zip"), filepath.Join(os.TempDir(), "w.zip"), filepath.Join(os.TempDir(), "other", "mcconv-drop-1", "w.zip")} {
		if isDropped(p) {
			t.Errorf("isDropped(%s) = true", p)
		}
	}
	s.cleanup()
}

func TestWebQuitsWhenIdle(t *testing.T) {
	store := openUIStore(filepath.Join(t.TempDir(), "settings.json"))
	s := newWebServer(store, "t", nil, func(*App) map[string]any { return nil })
	l, _, err := s.listen()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { s.serveUntilIdle(l, make(chan struct{}), time.Hour, 500*time.Millisecond); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("still serving with no page open")
	}
}
