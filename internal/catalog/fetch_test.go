package catalog

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/lastgood"
)

const v2Good = `{"openai":{"name":"OpenAI","models":{"text-embedding-9":{"type":"embedding"}}}}`

// servedFiles is a models.dev that names what it serves by an ETag.
type servedFiles struct {
	mu    sync.Mutex
	body  map[string]string // by path; none is a 404
	tag   map[string]string // the ETag of each
	bare  bool              // gives no ETag
	stuck bool              // answers 304 whatever it is asked
	whole map[string]int    // files sent
	same  map[string]int    // 304s
}

const (
	apiAt  = "/api.json"
	labsAt = "/models.json"
	v2At   = "/experimental/v2.0/api.json"
)

func serveFiles(t *testing.T) *servedFiles {
	t.Helper()
	s := &servedFiles{body: map[string]string{}, tag: map[string]string{}}
	s.serve(apiAt, lastGood)
	s.serve(labsAt, labsGood)
	s.serve(v2At, v2Good)
	s.reset()
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	freshCache(t)
	pointAt(t, srv.URL+apiAt)
	return s
}

func (s *servedFiles) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.whole, s.same = map[string]int{}, map[string]int{}
}

func (s *servedFiles) serve(path, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.body[path] = body
	s.tag[path] = fmt.Sprintf(`W/"%x"`, sha256.Sum256([]byte(body)))
}

func (s *servedFiles) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.body[r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	tag := s.tag[r.URL.Path]
	if !s.bare {
		w.Header().Set("ETag", tag)
	}
	if s.stuck || r.Header.Get("If-None-Match") == tag {
		s.same[r.URL.Path]++
		w.WriteHeader(http.StatusNotModified)
		return
	}
	s.whole[r.URL.Path]++
	io.WriteString(w, b) // not held once more: TestCatalogFetchedInPieces counts it
}

// sent is how often each file came whole, and how often it was told to be
// the same: api, labs, v2.
func (s *servedFiles) sent() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fmt.Sprintf("whole %d %d %d, same %d %d %d", s.whole[apiAt], s.whole[labsAt], s.whole[v2At],
		s.same[apiAt], s.same[labsAt], s.same[v2At])
}

func syncOnce(t *testing.T) {
	t.Helper()
	if err := Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// filesAre checks that each file and its copy hold what is served.
func (s *servedFiles) filesAre(t *testing.T) {
	t.Helper()
	for at, p := range map[string]string{apiAt: CachePath(), labsAt: LabsPath(), v2At: V2Path()} {
		for _, p := range []string{p, lastgood.Bak(p)} {
			if b, err := os.ReadFile(p); err != nil || string(b) != s.body[at] {
				t.Errorf("%s: %v, %d bytes; %d are served", filepath.Base(p), err, len(b), len(s.body[at]))
			}
		}
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(CachePath()), ".*-*"))
	if len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

// A file that is still what models.dev serves isn't sent again: it is only
// dated, and nothing read from it is forgotten.
func TestUnchangedCatalogIsNotSentAgain(t *testing.T) {
	s := serveFiles(t)
	syncOnce(t)
	if got := s.sent(); got != "whole 1 1 1, same 0 0 0" {
		t.Fatalf("first fetch: %s", got)
	}
	s.filesAre(t)
	for i := range 2 {
		s.reset()
		old := time.Now().Add(-2 * staleAfter)
		for _, p := range []string{CachePath(), LabsPath(), V2Path()} {
			if err := os.Chtimes(p, old, old); err != nil {
				t.Fatal(err)
			}
		}
		if !Stale() {
			t.Fatal("a catalog of two days ago isn't stale")
		}
		told := 0
		was := Changed
		Changed = func() { told++ }
		syncOnce(t)
		Changed = was
		if got := s.sent(); got != "whole 0 0 0, same 1 1 1" {
			t.Errorf("fetch %d of the same files: %s", i+2, got)
		}
		for _, p := range []string{CachePath(), LabsPath(), V2Path()} {
			if st, err := os.Stat(p); err != nil || time.Since(st.ModTime()) > time.Hour {
				t.Errorf("%s isn't dated now: %v", filepath.Base(p), err)
			}
		}
		if Stale() || told != 0 {
			t.Errorf("after it: stale %v, %d times told of a change", Stale(), told)
		}
		s.filesAre(t)
	}
}

// One of the files changed comes whole, and its new ETag is asked with next.
func TestChangedCatalogComesWhole(t *testing.T) {
	s := serveFiles(t)
	syncOnce(t)
	for _, at := range []string{apiAt, labsAt, v2At} {
		s.serve(at, strings.Replace(s.body[at], "}", " }", 1))
		s.reset()
		told := 0
		was := Changed
		Changed = func() { told++ }
		syncOnce(t)
		Changed = was
		want := map[string]string{apiAt: "whole 1 0 0, same 0 1 1", labsAt: "whole 0 1 0, same 1 0 1", v2At: "whole 0 0 1, same 1 1 0"}[at]
		if got := s.sent(); got != want || told != 1 {
			t.Errorf("%s changed: %s, want %s; told of it %d times", at, got, want, told)
		}
		s.filesAre(t)
		s.reset()
		syncOnce(t)
		if got := s.sent(); got != "whole 0 0 0, same 1 1 1" {
			t.Errorf("%s asked again: %s", at, got)
		}
	}
}

// What a whole answer would put right has the file come whole: magpie asks
// with an ETag only for bytes it has, twice, with all made of them there.
func TestCatalogComesWholeWhenSomethingIsAmiss(t *testing.T) {
	write := func(p, b string) func(*testing.T) {
		return func(t *testing.T) {
			if err := os.WriteFile(p, []byte(b), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	const all = "whole 0 0 0, same 1 1 1"
	for _, c := range []struct {
		how  string
		do   func() func(*testing.T)
		want string
	}{
		{"nothing", func() func(*testing.T) { return func(*testing.T) {} }, all},
		{"file cut", func() func(*testing.T) { return write(CachePath(), lastGood[:20]) }, "whole 1 0 0, same 0 1 1"},
		{"file edited", func() func(*testing.T) { return write(LabsPath(), labsGood+" ") }, "whole 0 1 0, same 1 0 1"},
		{"copy edited", func() func(*testing.T) { return write(lastgood.Bak(V2Path()), v2Good+" ") }, "whole 0 0 1, same 1 1 0"},
		{"embeddings of an older magpie", func() func(*testing.T) { return write(embeddingsPath(), v2Good) }, "whole 0 0 1, same 1 1 0"},
		{"kept prices broken", func() func(*testing.T) {
			return func(t *testing.T) {
				write(KeptPath(), "")(t)
				os.Remove(lastgood.Bak(KeptPath()))
			}
		}, "whole 1 0 0, same 0 1 1"},
		{"tag cut", func() func(*testing.T) { return write(LabsPath()+".tag", tagHead+"\n") }, "whole 0 1 0, same 1 0 1"},
		{"tag of another address", func() func(*testing.T) {
			return func(t *testing.T) {
				b, err := os.ReadFile(V2Path() + ".tag")
				if err != nil {
					t.Fatal(err)
				}
				write(V2Path()+".tag", strings.Replace(string(b), "?type=", "?type=other,", 1))(t)
			}
		}, "whole 0 0 1, same 1 1 0"},
		{"tag no header can carry", func() func(*testing.T) {
			return func(t *testing.T) {
				b, err := os.ReadFile(CachePath() + ".tag")
				if err != nil {
					t.Fatal(err)
				}
				write(CachePath()+".tag", strings.Replace(string(b), `W/"`, "W/\"\x01", 1))(t)
			}
		}, "whole 1 0 0, same 0 1 1"},
	} {
		t.Run(c.how, func(t *testing.T) {
			s := serveFiles(t)
			syncOnce(t)
			c.do()(t)
			s.reset()
			syncOnce(t)
			if got := s.sent(); got != c.want {
				t.Errorf("%s, want %s", got, c.want)
			}
			s.filesAre(t)
			if _, ok := readKept(); !ok || there(embeddingsPath()) {
				t.Errorf("kept prices read %v, embeddings.json there %v", ok, there(embeddingsPath()))
			}
			s.reset()
			syncOnce(t)
			if got := s.sent(); got != all {
				t.Errorf("asked again: %s, want %s", got, all)
			}
		})
	}
	for _, gone := range []func() string{CachePath, LabsPath, V2Path} {
		for _, bak := range []bool{false, true} {
			s := serveFiles(t)
			syncOnce(t)
			p := gone()
			if bak {
				p = lastgood.Bak(p)
			}
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			s.reset()
			syncOnce(t)
			if got := s.sent(); !strings.Contains(got, "1") || got == all {
				t.Errorf("%s gone: %s", filepath.Base(p), got)
			}
			s.filesAre(t)
		}
	}
}

// A server that gives no ETag is asked as before, and one's that is gone
// isn't asked with again.
func TestCatalogWithoutETag(t *testing.T) {
	s := serveFiles(t)
	syncOnce(t)
	s.bare = true
	s.serve(apiAt, lastGood+" ")
	for range 2 {
		s.reset()
		syncOnce(t)
		if got := s.sent(); got != "whole 1 0 0, same 0 1 1" {
			t.Errorf("no ETag for api.json: %s", got)
		}
		if there(CachePath() + ".tag") {
			t.Error("the ETag of other bytes is still there")
		}
		s.filesAre(t)
	}
}

// 304 is an answer only to an ask with an ETag.
func TestNotModifiedUnaskedIsAnError(t *testing.T) {
	s := serveFiles(t)
	s.stuck = true
	if err := Sync(context.Background()); err == nil || !strings.Contains(err.Error(), "models.dev: 304") {
		t.Errorf("304 with nothing kept: %v", err)
	}
	if there(CachePath()) || there(LabsPath()) || there(V2Path()) {
		t.Error("a file was made of a 304")
	}
}

// An answer that is no catalog leaves the file, its copy and its ETag.
func TestBadCatalogAnswerKeepsTheETag(t *testing.T) {
	s := serveFiles(t)
	syncOnce(t)
	tag, err := os.ReadFile(CachePath() + ".tag")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "{}", "<html>", lastGood[:len(lastGood)-3], "[1]"} {
		s.serve(apiAt, bad)
		if err := Sync(context.Background()); err == nil || err.Error() != "models.dev: unexpected payload" {
			t.Errorf("%.10q: %v", bad, err)
		}
		if b, _ := os.ReadFile(CachePath() + ".tag"); string(b) != string(tag) {
			t.Errorf("%.10q: the ETag became %q", bad, b)
		}
	}
	s.serve(apiAt, lastGood)
	s.reset()
	syncOnce(t)
	if got := s.sent(); got != "whole 0 0 0, same 1 1 1" {
		t.Errorf("served right again: %s", got)
	}
	s.filesAre(t)
}

func allocated(do func()) uint64 {
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	do()
	runtime.ReadMemStats(&b)
	return b.TotalAlloc - a.TotalAlloc
}

// A catalog is never held whole to be fetched, compared or copied: what
// models.dev adds to it that magpie doesn't read costs no memory.
func TestCatalogFetchedInPieces(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates too")
	}
	pad := `,"zz_pad":[` + strings.Repeat(`"0123456789abcdef",`, 400_000) + `0]}`
	big := func(s string) string { return strings.TrimSuffix(strings.TrimSpace(s), "}") + pad }
	s := serveFiles(t)
	s.serve(apiAt, strings.Replace(big(lastGood), `"zz_pad":`, `"zz_pad":{"zz":`, 1)+"}")
	size := uint64(len(s.body[apiAt]))
	syncOnce(t)
	s.filesAre(t)
	most := size / 4
	s.serve(apiAt, s.body[apiAt]+" ")
	if n := allocated(func() { syncOnce(t) }); n > most {
		t.Errorf("another catalog of %d bytes: %d allocated, want %d at most", size, n, most)
	}
	s.filesAre(t)
	s.bare = true
	if n := allocated(func() { syncOnce(t) }); n > most {
		t.Errorf("the same %d bytes again: %d allocated, want %d at most", size, n, most)
	}
	if err := os.Remove(lastgood.Bak(CachePath())); err != nil {
		t.Fatal(err)
	}
	if n := allocated(keepCopies); n > most {
		t.Errorf("a copy of %d bytes: %d allocated, want %d at most", size, n, most)
	}
	s.filesAre(t)
}

func TestIsTag(t *testing.T) {
	for s, want := range map[string]bool{
		`"a"`: true, `W/"87741e34"`: true, `""`: true,
		``: false, `"`: false, `a`: false, `W/a`: false, `"a`: false, `"a" "b"`: false, "\"a\nb\"": false,
		"\"\x7f\"": false, `"` + strings.Repeat("a", 300) + `"`: false,
	} {
		if isTag(s) != want {
			t.Errorf("isTag(%.20q) = %v", s, !want)
		}
	}
}
