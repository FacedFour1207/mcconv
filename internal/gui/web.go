package gui

import (
	"archive/zip"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"mcconv/internal/archive"
	"mcconv/internal/sysinfo"
	"mcconv/internal/update"
)

// The browser front end (Linux): mcconv serves the same page on
// 127.0.0.1 and the browser shows it. web.js turns the page's calls into
// POST /call/<name> and its events come through /events.
//
// Only this user's browser may use it: the address it opens carries a
// random key that becomes a cookie (SameSite=Strict), every request must
// name 127.0.0.1 / localhost as the host (no DNS rebinding), and calls need
// a custom header that other sites cannot send without asking first.

//go:embed ui/index.html
var indexHTML string

//go:embed ui/web.js
var webJS string

const webPlaceholder = "/*MCCONV_WEB*/{}"

// cookieName is the cookie holding the key. Browsers share cookies between
// the ports of 127.0.0.1, so each mcconv names its own: with one name, a
// second mcconv replaced the first one's key and its open page got 403.
func (s *webServer) cookieName() string {
	_, port, _ := net.SplitHostPort(s.addr)
	return "mcconv_" + port
}

type webServer struct {
	key      string
	addr     string // host:port it listens on
	store    *uiStore
	title    string
	cfg      map[string]any // given to web.js
	app      *App
	bindings map[string]any

	mu        sync.Mutex
	clients   map[chan []byte]struct{}
	connected bool      // a page has been open
	idleSince time.Time // when the last page went away (or the start)
	uploads   string    // temporary folder for dropped files ("" until one)
	unlock    func()    // releases the lock that marks uploads as in use
}

// newWebServer makes the server; extra adds the bindings that depend on
// the system (dialogs, opening folders). cfg goes to web.js (dialog: bool,
// example: a sample path).
func newWebServer(store *uiStore, title string, cfg map[string]any, extra func(*App) map[string]any) *webServer {
	b := make([]byte, 24)
	rand.Read(b)
	s := &webServer{key: hex.EncodeToString(b), store: store, title: title, cfg: cfg,
		clients: map[chan []byte]struct{}{}, idleSince: time.Now()}
	s.app = newApp(s.broadcast)
	s.bindings = commonBindings(s.app, store)
	for k, f := range extra(s.app) {
		s.bindings[k] = f
	}
	return s
}

// listen opens a port on 127.0.0.1 (a free one, or MCCONV_GUI_PORT, e.g.
// to forward it over SSH) and returns the address to open.
func (s *webServer) listen() (net.Listener, string, error) {
	port := "0"
	if p, err := strconv.Atoi(os.Getenv("MCCONV_GUI_PORT")); err == nil && p > 0 && p < 65536 {
		port = strconv.Itoa(p)
	}
	l, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		return nil, "", err
	}
	s.addr = l.Addr().String()
	return l, "http://" + s.addr + "/?k=" + s.key, nil
}

func (s *webServer) broadcast(ev map[string]any) {
	b, err := json.Marshal(ev)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.clients {
		select {
		case c <- b:
		default: // a page that stopped reading misses the event
		}
	}
}

// idle reports how long no page has been open (0 while one is).
func (s *webServer) idle() (time.Duration, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.clients) > 0 {
		return 0, s.connected
	}
	return time.Since(s.idleSince), s.connected
}

func (s *webServer) cleanup() {
	s.mu.Lock()
	d, unlock := s.uploads, s.unlock
	s.uploads, s.unlock = "", nil
	s.mu.Unlock()
	if d != "" {
		os.RemoveAll(d)
	}
	if unlock != nil {
		unlock()
	}
}

func (s *webServer) hostOK(r *http.Request) bool {
	_, port, _ := net.SplitHostPort(s.addr)
	switch r.Host {
	case "127.0.0.1:" + port, "localhost:" + port:
		return true
	}
	return false
}

func (s *webServer) keyOK(r *http.Request) bool {
	c, err := r.Cookie(s.cookieName())
	return err == nil && subtle.ConstantTimeCompare([]byte(c.Value), []byte(s.key)) == 1
}

func (s *webServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !s.hostOK(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if r.URL.Path == "/" && r.Method == http.MethodGet {
		if k := r.URL.Query().Get("k"); k != "" && subtle.ConstantTimeCompare([]byte(k), []byte(s.key)) == 1 {
			http.SetCookie(w, &http.Cookie{Name: s.cookieName(), Value: s.key, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", http.StatusSeeOther) // the key leaves the address bar
			return
		}
	}
	if !s.keyOK(r) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `<!doctype html><meta charset="utf-8"><title>mcconv</title><p style="font:16px system-ui;margin:40px">`+
			`このページを開くには、mcconv を起動してください。<br>Start mcconv to open this page.`)
		return
	}
	switch {
	case r.URL.Path == "/" && r.Method == http.MethodGet:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		io.WriteString(w, s.page())
	case r.URL.Path == "/events" && r.Method == http.MethodGet:
		s.events(w, r)
	case strings.HasPrefix(r.URL.Path, "/call/") && r.Method == http.MethodPost && r.Header.Get("X-Mcconv") == "1":
		s.call(w, r, strings.TrimPrefix(r.URL.Path, "/call/"))
	case r.URL.Path == "/find-drop" && r.Method == http.MethodPost && r.Header.Get("X-Mcconv") == "1":
		s.findDrop(w, r)
	case r.URL.Path == "/upload-check" && r.Method == http.MethodPost && r.Header.Get("X-Mcconv") == "1":
		s.uploadCheck(w, r)
	case r.URL.Path == "/upload" && r.Method == http.MethodPost && r.Header.Get("X-Mcconv") == "1":
		s.upload(w, r)
	default:
		http.NotFound(w, r)
	}
}

// page is index.html with the saved settings, the title and web.js.
func (s *webServer) page() string {
	cfg := map[string]any{}
	for k, v := range s.cfg {
		cfg[k] = v
	}
	names := make([]string, 0, len(s.bindings))
	for k := range s.bindings {
		names = append(names, k)
	}
	sort.Strings(names)
	cfg["names"] = names
	b, _ := json.Marshal(cfg) // escapes < and >, safe inside <script>
	js := strings.Replace(webJS, webPlaceholder, string(b), 1)
	head := "<title>" + html.EscapeString(s.title) + "</title>\n<script>\n" + js + "</script>"
	return strings.Replace(s.store.inject(indexHTML), "<title>mcconv</title>", head, 1)
}

func (s *webServer) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming is not supported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	c := make(chan []byte, 4096)
	s.mu.Lock()
	s.clients[c] = struct{}{}
	s.connected = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.clients, c)
		if len(s.clients) == 0 {
			s.idleSince = time.Now()
		}
		s.mu.Unlock()
	}()
	io.WriteString(w, ": hello\n\n")
	fl.Flush()
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case b := <-c:
			w.Write([]byte("data: "))
			w.Write(b)
			w.Write([]byte("\n\n"))
			fl.Flush()
		case <-ping.C:
			io.WriteString(w, ": ping\n\n")
			fl.Flush()
		}
	}
}

func (s *webServer) call(w http.ResponseWriter, r *http.Request, name string) {
	f, ok := s.bindings[name]
	if !ok {
		http.NotFound(w, r)
		return
	}
	args, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	res, err := callBinding(f, args)
	out := map[string]any{"r": res}
	if err != nil {
		out = map[string]any{"e": err.Error()}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

// upload keeps a dropped .mcworld / .zip in a temporary folder (removed
// when mcconv quits) and returns its path.
func (s *webServer) upload(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(strings.ReplaceAll(r.URL.Query().Get("name"), "\\", "/"))
	ext := strings.ToLower(filepath.Ext(name))
	if name == "" || name == "." || name == ".." || (ext != ".mcworld" && ext != ".zip") {
		http.Error(w, tr(".mcworld か .zip のファイルを落としてください", "Drop a .mcworld or .zip file"), http.StatusBadRequest)
		return
	}
	// the page always says the size (a request without one could not be
	// checked against the free space)
	if r.ContentLength < 0 {
		http.Error(w, "the file size is missing", http.StatusLengthRequired)
		return
	}
	// a file that does not fit is refused before any of it is written (and
	// before the earlier ones go)
	if err := dropRoom(r.ContentLength, s.oldDropsSize()); err != nil {
		http.Error(w, err.Error(), http.StatusInsufficientStorage)
		return
	}
	// the new file replaces the ones dropped before (the page forgets them)
	s.dropOld()
	s.mu.Lock()
	if s.uploads == "" {
		d, err := os.MkdirTemp("", "mcconv-drop-")
		if err != nil {
			s.mu.Unlock()
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		s.uploads = d
		// marks it as in use, so a later mcconv does not take it for one
		// left behind (removeStaleDrops)
		s.unlock = lockDropDir(d)
	}
	root := s.uploads
	s.mu.Unlock()
	dir, err := os.MkdirTemp(root, "w")
	if err == nil {
		err = saveUpload(filepath.Join(dir, name), r.Body)
	}
	if err != nil {
		if dir != "" {
			os.RemoveAll(dir)
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"path": filepath.Join(dir, name)})
}

// Dropped files are kept in the temporary folder and unpacked next to it,
// so before the browser sends one it asks whether both fit there. It sends
// the end of the zip (the list of files) and mcconv adds up their sizes.
const (
	dropMargin  = 512 << 20 // left free, as for conversions
	maxZipIndex = 64 << 20  // largest list of files accepted
)

// replaced in tests
var tempFree = sysinfo.FreeBytes

// dropRoom returns an error to show when n bytes (plus a margin) do not fit
// in the temporary folder, counting freeable bytes (files dropped earlier,
// removed when the new one comes) as free.
func dropRoom(n, freeable int64) error {
	if n <= 0 {
		return nil
	}
	free, ok := tempFree(os.TempDir())
	free += freeable
	if !ok || free >= n+dropMargin {
		return nil
	}
	need, have := update.FormatBytes(n+dropMargin), update.FormatBytes(free)
	return errors.New(tr(
		"一時フォルダ ("+os.TempDir()+") の空きが足りないので、ファイルを受け取りませんでした。\n必要: 約 "+need+"　空き: "+have+"\n\nターミナルで解凍してから「フォルダから開く」で選ぶか、空きの多い場所を TMPDIR に指定して mcconv を起動してください (例: TMPDIR=~/mcconv-tmp ./mcconv)。",
		"There is not enough free space in the temporary folder ("+os.TempDir()+"), so the file was not received.\nNeeded: about "+need+"   Free: "+have+"\n\nUnpack it in a terminal and use \"Open a folder\", or start mcconv with TMPDIR set to a place with more room (e.g. TMPDIR=~/mcconv-tmp ./mcconv)."))
}

// uploadCheck answers 507 with the message when a dropped zip of ?size=
// bytes, whose list of files starts at ?at= (the body is the rest of the
// file from there), would not fit unpacked in the temporary folder.
func (s *webServer) uploadCheck(w http.ResponseWriter, r *http.Request) {
	size, err1 := strconv.ParseInt(r.URL.Query().Get("size"), 10, 64)
	at, err2 := strconv.ParseInt(r.URL.Query().Get("at"), 10, 64)
	if err1 != nil || err2 != nil || at < 0 || size <= at || size-at > maxZipIndex {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, size-at+1))
	if err != nil || int64(len(b)) != size-at {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	n, err := unzippedSize(tailReader{at, b}, size)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// nothing is removed yet: a refused file leaves the earlier one open
	if err := dropRoom(size+n, s.oldDropsSize()); err != nil {
		http.Error(w, err.Error(), http.StatusInsufficientStorage)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// unzippedSize adds up the sizes of the files in a zip.
func unzippedSize(ra io.ReaderAt, size int64) (int64, error) {
	z, err := zip.NewReader(ra, size)
	if err != nil {
		return 0, err
	}
	var n int64
	for _, f := range z.File {
		n = archive.AddSize(n, f.UncompressedSize64)
	}
	return n, nil
}

// tailReader holds only the part of a file from off to the end. The bytes
// before it read as zeros: archive/zip reads a little before the list of
// files while it looks for the end record, which zeros never match.
type tailReader struct {
	off int64
	b   []byte
}

func (t tailReader) ReadAt(p []byte, o int64) (int, error) {
	n := 0
	for ; o < t.off && n < len(p); o, n = o+1, n+1 {
		p[n] = 0
	}
	if o-t.off >= int64(len(t.b)) {
		return n, io.EOF
	}
	m := copy(p[n:], t.b[o-t.off:])
	if n += m; n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

// dropOld removes the files dropped earlier, with what was unpacked or
// generated from them, when a new file comes (so they do not count against
// its room either). Nothing runs while the page takes a new file.
func (s *webServer) dropOld() {
	s.mu.Lock()
	root := s.uploads
	s.mu.Unlock()
	if root == "" || s.app.busy() {
		return
	}
	old, _ := os.ReadDir(root)
	for _, e := range old {
		if e.Name() != dropLockName {
			os.RemoveAll(filepath.Join(root, e.Name()))
		}
	}
}

// oldDropsSize is how much dropOld would free (0 while something runs).
func (s *webServer) oldDropsSize() int64 {
	s.mu.Lock()
	root := s.uploads
	s.mu.Unlock()
	if root == "" || s.app.busy() {
		return 0
	}
	var n int64
	filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

// dropLockName is the file in a mcconv-drop-* folder that its mcconv keeps
// locked while it runs.
const dropLockName = ".mcconv-lock"

// isDropped reports whether p is a file dropped on the browser page, kept in
// a mcconv-drop-* folder in the temporary folder.
func isDropped(p string) bool {
	rel, err := filepath.Rel(os.TempDir(), p)
	return err == nil && filepath.IsLocal(rel) && strings.HasPrefix(rel, "mcconv-drop-")
}

func saveUpload(path string, body io.Reader) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path)
		return errors.New(tr("ファイルを受け取れませんでした: ", "Could not receive the file: ") + err.Error())
	}
	return nil
}

// busy reports whether a conversion (or update) is running.
func (a *App) busy() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.job != nil
}

// serveUntilIdle serves until stop is closed, or no page has been open for
// a while and nothing runs (the browser tab was closed).
func (s *webServer) serveUntilIdle(l net.Listener, stop <-chan struct{}, after, before time.Duration) {
	srv := &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(l)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
loop:
	for {
		select {
		case <-stop:
			break loop
		case <-tick.C:
			d, was := s.idle()
			limit := before // nobody opened the page yet
			if was {
				limit = after
			}
			if d > limit && !s.app.busy() {
				break loop
			}
		}
	}
	s.app.shutdown()
	srv.Close()
	s.cleanup()
}
