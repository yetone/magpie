package plugin

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/filelock"
)

// bunZipServer serves a zip of Bun and keeps what was asked of it.
type bunZipServer struct {
	bun, zip []byte
	target   string

	mu     sync.Mutex
	ranges []string
	sent   int
	cut    int  // each answer breaks off after this many bytes; 0 for never
	whole  bool // Range is passed over
}

func (s *bunZipServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.ranges = append(s.ranges, r.Header.Get("Range"))
	cut, whole := s.cut, s.whole
	s.mu.Unlock()
	from := 0
	if v := r.Header.Get("Range"); v != "" && !whole {
		fmt.Sscanf(v, "bytes=%d-", &from)
		if from >= len(s.zip) {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", len(s.zip)))
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, len(s.zip)-1, len(s.zip)))
	}
	body := s.zip[from:]
	w.Header().Set("Content-Length", fmt.Sprint(len(body)))
	if from > 0 {
		w.WriteHeader(http.StatusPartialContent)
	}
	broken := cut > 0 && cut < len(body)
	if broken {
		body = body[:cut]
	}
	n, _ := w.Write(body)
	s.mu.Lock()
	s.sent += n
	s.mu.Unlock()
	if broken {
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}
}

// asked is the Range of each request since the last call, and set changes
// how the next are answered.
func (s *bunZipServer) asked() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.ranges
	s.ranges, s.sent = nil, 0
	return r
}

func (s *bunZipServer) set(cut int, whole bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cut, s.whole = cut, whole
}

// servedBun has downloads of Bun come from a bunZipServer, a zip of size
// bytes and a little more.
func servedBun(t *testing.T, size int) *bunZipServer {
	t.Helper()
	target, err := bunTarget()
	if err != nil {
		t.Skip(err)
	}
	s := &bunZipServer{bun: make([]byte, size), target: target}
	rand.New(rand.NewSource(1)).Read(s.bun)
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	h := &zip.FileHeader{Name: target + "/" + bunExe(), Method: zip.Store}
	h.SetMode(0o755)
	w, err := zw.CreateHeader(h)
	if err != nil {
		t.Fatal(err)
	}
	w.Write(s.bun)
	zw.Close()
	s.zip = b.Bytes()
	sum := sha256.Sum256(s.zip)
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	oldRelease := bunRelease
	bunRelease = srv.URL
	oldSum, had := bunSums[target+".zip"]
	bunSums[target+".zip"] = hex.EncodeToString(sum[:])
	t.Cleanup(func() {
		bunRelease = oldRelease
		if had {
			bunSums[target+".zip"] = oldSum
		} else {
			delete(bunSums, target+".zip")
		}
	})
	return s
}

// holds fails unless dir holds exactly names.
func holds(t *testing.T, dir string, names ...string) {
	t.Helper()
	es, _ := os.ReadDir(dir)
	var have []string
	for _, e := range es {
		have = append(have, e.Name())
	}
	if fmt.Sprint(have) != fmt.Sprint(names) {
		t.Fatalf("the folder holds %q, want %q", have, names)
	}
}

func (s *bunZipServer) unpacked(t *testing.T, exe string) {
	t.Helper()
	if b, err := os.ReadFile(exe); err != nil || !bytes.Equal(b, s.bun) {
		t.Fatalf("bun is %d bytes (%v), want the %d served", len(b), err, len(s.bun))
	}
	holds(t, filepath.Dir(exe), filepath.Base(exe))
}

// A download that breaks off is gone on with where it broke, at once while
// it gets on.
func TestBunDownloadGoesOnWhereItBrokeOff(t *testing.T) {
	s := servedBun(t, 4<<20)
	s.set(3<<19, false)
	exe := filepath.Join(t.TempDir(), "1.2.3", bunExe())
	if err := downloadBun(context.Background(), BunVersion, exe); err != nil {
		t.Fatalf("a download whose answers break off after 1.5 MB: %v", err)
	}
	s.unpacked(t, exe)
	s.mu.Lock()
	sent := s.sent
	s.mu.Unlock()
	if sent > len(s.zip)+3<<19 {
		t.Errorf("%d bytes were sent for a zip of %d", sent, len(s.zip))
	}
	got := s.asked()
	if len(got) < 3 || got[0] != "" {
		t.Fatalf("asked with Range %q, want a whole one and then its rest", got)
	}
	for _, r := range got[1:] {
		if !strings.HasPrefix(r, "bytes=") || r == "bytes=0-" {
			t.Errorf("asked with Range %q, want each after the first for the rest", got)
		}
	}
}

// What a failed download brought is where the next one begins, another
// magpie's too: over a slow line it began from nothing each time
// (wangrognjie, #11615).
func TestBunDownloadBeginsWhereTheLastEnded(t *testing.T) {
	s := servedBun(t, 1<<20)
	part := "." + s.target + ".zip"
	s.set(100<<10, false)
	exe := filepath.Join(t.TempDir(), "1.2.3", bunExe())
	if err := downloadBun(context.Background(), BunVersion, exe); err == nil {
		t.Fatal("a download cut at 100 KB each time ended well")
	}
	holds(t, filepath.Dir(exe), part)
	fi, err := os.Stat(filepath.Join(filepath.Dir(exe), part))
	if err != nil || fi.Size() < 100<<10 {
		t.Fatalf("kept %v (%v), want what came", fi, err)
	}
	s.asked()
	s.set(0, false)
	if err := downloadBun(context.Background(), BunVersion, exe); err != nil {
		t.Fatal(err)
	}
	s.unpacked(t, exe)
	if got, want := s.asked(), fmt.Sprintf("[bytes=%d-]", fi.Size()); fmt.Sprint(got) != want {
		t.Errorf("the next download asked with Range %q, want %s", got, want)
	}
}

// What is kept is only used when the whole comes out as the release's zip.
func TestBunDownloadOverWhatIsKept(t *testing.T) {
	s := servedBun(t, 1<<20)
	for _, c := range []struct {
		name  string
		kept  []byte
		whole bool
		asked string
	}{
		{"a server that passes over Range", s.zip[:5000], true, "[bytes=5000-]"},
		{"another file's start", bytes.Repeat([]byte("x"), 5000), false, "[bytes=5000- ]"},
		{"longer than the file", append(bytes.Clone(s.zip), "more"...), false, fmt.Sprintf("[bytes=%d- ]", len(s.zip)+4)},
		{"all of it", s.zip, false, "[]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s.set(0, c.whole)
			s.asked()
			dir := filepath.Join(t.TempDir(), "1.2.3")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "."+s.target+".zip"), c.kept, 0o600); err != nil {
				t.Fatal(err)
			}
			exe := filepath.Join(dir, bunExe())
			if err := downloadBun(context.Background(), BunVersion, exe); err != nil {
				t.Fatal(err)
			}
			s.unpacked(t, exe)
			if got := fmt.Sprint(s.asked()); got != c.asked {
				t.Errorf("asked with Range %s, want %s", got, c.asked)
			}
		})
	}
}

// Two magpies fetching one Bun don't write into one file.
func TestBunDownloadBesideAnothers(t *testing.T) {
	s := servedBun(t, 1<<20)
	dir := filepath.Join(t.TempDir(), "1.2.3")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	part := filepath.Join(dir, "."+s.target+".zip")
	f, err := os.Create(part)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.Write(s.zip[:5000])
	if ok, err := filelock.TryLock(f); err != nil || !ok {
		t.Skipf("no file locks here: %v %v", ok, err)
	}
	exe := filepath.Join(dir, bunExe())
	if err := downloadBun(context.Background(), BunVersion, exe); err != nil {
		t.Fatal(err)
	}
	if got := s.asked(); len(got) != 1 || got[0] != "" {
		t.Errorf("asked with Range %q, want the whole once", got)
	}
	if fi, err := os.Stat(part); err != nil || fi.Size() != 5000 {
		t.Errorf("the other's file is %v (%v), want it as it was", fi, err)
	}
	holds(t, dir, filepath.Base(part), bunExe())
}

// What killed magpies left of their downloads goes; what one fetches now,
// or may go on from, stays.
func TestBunDownloadsLeftBehindAreSweptUp(t *testing.T) {
	dir := bunDirOf("0.0.7")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	for name, age := range map[string]time.Duration{
		".bun-1234.zip":           2 * time.Hour,
		".bun-5678.zip":           time.Minute,
		".bun-darwin-aarch64.zip": 6 * 24 * time.Hour,
		".bun-linux-x64.zip":      8 * 24 * time.Hour,
		"magpie-bun":              90 * 24 * time.Hour,
		"magpie-bun.part":         2 * time.Hour,
	} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	sweepBunZips()
	holds(t, dir, ".bun-5678.zip", ".bun-darwin-aarch64.zip", "magpie-bun")
}
