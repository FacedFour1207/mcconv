package update

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	retryWait = func(int) time.Duration { return time.Millisecond } // no waiting in tests
	os.Exit(m.Run())
}

// flakyServer serves data, but the first breaks requests stop after half
// of it with a broken connection. ranges: whether it answers Range requests.
func flakyServer(t *testing.T, data []byte, breaks int32, ranges bool) (*httptest.Server, *atomic.Int32, *[]string) {
	var n atomic.Int32
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("Range"))
		if n.Add(1) <= breaks {
			start := 0
			if ranges {
				var s int
				if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &s); err == nil {
					start = s
				}
			}
			half := start + (len(data)-start)/2
			hj, _ := w.(http.Hijacker)
			conn, buf, _ := hj.Hijack()
			code := "200 OK"
			if start > 0 {
				code = "206 Partial Content"
			}
			buf.WriteString("HTTP/1.1 " + code + "\r\nContent-Length: " + strconv.Itoa(len(data)-start) + "\r\n\r\n")
			buf.Write(data[start:half])
			buf.Flush()
			conn.Close() // the connection breaks
			return
		}
		if ranges {
			http.ServeContent(w, r, "f", time.Time{}, bytes.NewReader(data))
			return
		}
		w.Write(data) // ignores Range
	}))
	t.Cleanup(srv.Close)
	return srv, &n, &seen
}

func TestDownloadRetries(t *testing.T) {
	data := bytes.Repeat([]byte("mcconv "), 200000) // 1.4 MB
	s := sha256.Sum256(data)
	sum := hex.EncodeToString(s[:])
	for _, c := range []struct {
		name   string
		breaks int32
		ranges bool
	}{{"continues from the break", 2, true}, {"starts over without ranges", 2, false}} {
		t.Run(c.name, func(t *testing.T) {
			srv, n, seen := flakyServer(t, data, c.breaks, c.ranges)
			dst := filepath.Join(t.TempDir(), "x", "f.jar")
			var last int64
			if err := downloadHashed(srv.URL, dst, sum, sha256.New, func(d int64) { last = d }); err != nil {
				t.Fatalf("download: %v (%d requests)", err, n.Load())
			}
			if b, _ := os.ReadFile(dst); !bytes.Equal(b, data) {
				t.Errorf("wrong content (%d bytes)", len(b))
			}
			if last != int64(len(data)) {
				t.Errorf("progress ended at %d of %d", last, len(data))
			}
			if _, err := os.Stat(dst + ".part"); !os.IsNotExist(err) {
				t.Errorf("the part is left: %v", err)
			}
			if n.Load() != c.breaks+1 {
				t.Errorf("%d requests, want %d", n.Load(), c.breaks+1)
			}
			if c.ranges && !strings.HasPrefix((*seen)[1], "bytes=") {
				t.Errorf("the retry did not continue: Range %q", (*seen)[1])
			}
		})
	}

	// a missing file is not asked for again; nothing is left behind
	var asked atomic.Int32
	nf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked.Add(1); http.NotFound(w, r) }))
	defer nf.Close()
	dst := filepath.Join(t.TempDir(), "g.jar")
	if err := downloadHashed(nf.URL, dst, sum, sha256.New, nil); err == nil || asked.Load() != 1 {
		t.Errorf("404: %v after %d requests", err, asked.Load())
	}

	// a connection that keeps breaking gives up, keeping what came for the
	// next run, which continues it
	srv, _, _ := flakyServer(t, data, downloadAttempts, true)
	dst = filepath.Join(t.TempDir(), "h.jar")
	if err := downloadHashed(srv.URL, dst, sum, sha256.New, nil); err == nil {
		t.Fatal("no error although every attempt broke")
	}
	if fi, err := os.Stat(dst + ".part"); err != nil || fi.Size() == 0 {
		t.Fatalf("the part was not kept: %v", err)
	}
	if err := downloadHashed(srv.URL, dst, sum, sha256.New, nil); err != nil {
		t.Fatalf("the next run: %v", err)
	}
	if b, _ := os.ReadFile(dst); !bytes.Equal(b, data) {
		t.Errorf("wrong content after continuing (%d bytes)", len(b))
	}
}

// A server that stops sending without closing the connection: the attempt
// ends after stallTimeout and the next one continues the part.
func TestDownloadStall(t *testing.T) {
	old := stallTimeout
	stallTimeout = 300 * time.Millisecond
	defer func() { stallTimeout = old }()
	data := bytes.Repeat([]byte("stall "), 100000)
	s := sha256.Sum256(data)
	sum := hex.EncodeToString(s[:])
	hang := make(chan struct{})
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.Write(data[:len(data)/2])
			w.(http.Flusher).Flush()
			<-hang // sends nothing more, keeps the connection
			return
		}
		http.ServeContent(w, r, "f", time.Time{}, bytes.NewReader(data))
	}))
	// the hanging handler is let go before the server waits for it
	defer srv.Close()
	defer close(hang)
	dst := filepath.Join(t.TempDir(), "s.jar")
	start := time.Now()
	if err := downloadHashed(srv.URL, dst, sum, sha256.New, nil); err != nil {
		t.Fatalf("download: %v", err)
	}
	if b, _ := os.ReadFile(dst); !bytes.Equal(b, data) {
		t.Errorf("wrong content (%d bytes)", len(b))
	}
	if n.Load() != 2 || time.Since(start) > 10*time.Second {
		t.Errorf("%d requests in %v", n.Load(), time.Since(start))
	}
}
