package gui

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type slowLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *slowLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *slowLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func slowLogTo(t *testing.T, l *slowLog) {
	was := log.Writer()
	log.SetOutput(l)
	forget := func() { slowSaid.Lock(); slowSaid.at = nil; slowSaid.Unlock() }
	forget()
	t.Cleanup(func() { log.SetOutput(was); forget() })
}

func (l *slowLog) waitFor(t *testing.T, want string) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); !strings.Contains(l.String(), want); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("no %q in %q", want, l.String())
		}
	}
}

func heldReadOfSettings(secret string, let chan struct{}) int {
	<-let
	return len(secret)
}

// A page's read that hangs is named in the log with the function it waits
// in, never with what that was called with, and one that is quick is not.
func TestSlowReadSaysWhereItWaits(t *testing.T) {
	var l slowLog
	slowLogTo(t, &l)

	noteSlow("quick", time.Hour)()

	let, over := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(over)
		defer noteSlow("settings", time.Millisecond)()
		heldReadOfSettings("sk-not-for-the-log", let)
	}()
	for end := time.Now().Add(30 * time.Second); !strings.Contains(l.String(), "still at it"); {
		if time.Now().After(end) {
			close(let)
			t.Fatalf("nothing said while the read hung: %q", l.String())
		}
		time.Sleep(time.Millisecond)
	}
	close(let)
	<-over
	got := l.String()
	for _, want := range []string{"slow: settings: still at it after 1ms: ", "chan receive", "gui.heldReadOfSettings < ", "slow: settings: took "} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
	for _, no := range []string{"quick", "sk-not", "0x", ".go:"} {
		if strings.Contains(got, no) {
			t.Errorf("%q in %q", no, got)
		}
	}
}

// Each page's read is noted, at the one place they all pass: a page's own
// read by its name, what isn't a page's read and what is written never.
func TestEveryPagesSlowReadIsNoted(t *testing.T) {
	var l slowLog
	slowLogTo(t, &l)
	// what is no page's read comes first and ends, as a name is said once
	slow := slowReads(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { time.Sleep(50 * time.Millisecond) }), time.Millisecond)
	for _, no := range [][2]string{{"POST", "/api/settings"}, {"PUT", "/api/library"}, {"GET", "/api/usage/quotas"}, {"GET", "/settings"}, {"GET", "/"}} {
		slow.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(no[0], no[1], nil))
		if got := l.String(); got != "" {
			t.Fatalf("%s %s is noted:\n%s", no[0], no[1], got)
		}
	}
	let := make(chan struct{})
	h := slowReads(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { heldReadOfSettings("x", let) }), time.Millisecond)
	var wg sync.WaitGroup
	for what := range slowPages {
		wg.Go(func() {
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/"+what+"?limit=3", nil))
		})
	}
	for what := range slowPages {
		l.waitFor(t, "slow: "+what+": still at it")
	}
	close(let)
	wg.Wait()
	got := l.String()
	if n := strings.Count(got, "still at it"); n != len(slowPages) {
		t.Errorf("%d reads noted, want %d:\n%s", n, len(slowPages), got)
	}
	if n := strings.Count(got, ": took "); n != len(slowPages) {
		t.Errorf("%d ends noted, want %d:\n%s", n, len(slowPages), got)
	}

	// and each is a read the window is served
	files, _ := filepath.Glob("*.go")
	var src strings.Builder
	for _, f := range files {
		if b, err := os.ReadFile(f); err == nil && !strings.HasSuffix(f, "_test.go") {
			src.Write(b)
		}
	}
	for what := range slowPages {
		if !strings.Contains(src.String(), `HandleFunc("GET /api/`+what+`"`) {
			t.Errorf("no GET /api/%s is served: a page reads something else now", what)
		}
	}
}

// The window's handler is the one that notes them.
func TestHandlerNotesItsSlowReads(t *testing.T) {
	sandboxHome(t)
	was := slowAfter
	slowAfter = 0 // every read is slow
	t.Cleanup(func() { slowAfter = was })
	var l slowLog
	slowLogTo(t, &l)
	h := Handler(nil, nil)
	// a read may still end before the timer's goroutine runs: ask again
	for end := time.Now().Add(30 * time.Second); !strings.Contains(l.String(), "slow: settings: took "); {
		if time.Now().After(end) {
			t.Fatalf("no slow read of the settings noted:\n%s", l.String())
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/settings", nil))
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	}
}

func holdsTheLock(mu *sync.Mutex, has, let chan struct{}) {
	mu.Lock()
	defer mu.Unlock()
	close(has)
	<-let
}

func waitsForTheLock(mu *sync.Mutex) { mu.Lock(); mu.Unlock() }

// A read that waits for a lock is said with who has it, and a page that goes
// on reading isn't said again and again.
func TestSlowReadSaysWhoHoldsIt(t *testing.T) {
	var l slowLog
	slowLogTo(t, &l)
	var mu sync.Mutex
	has, let, over, id := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan string, 1)
	go holdsTheLock(&mu, has, let)
	<-has
	go func() {
		defer close(over)
		defer noteSlow("library", time.Millisecond)()
		id <- goroutineID()
		waitsForTheLock(&mu)
	}()
	l.waitFor(t, "slow: library: still at it")
	l.waitFor(t, "slow: library: meanwhile: ")
	who := <-id
	in, others := waitsIn(who)
	for end := time.Now().Add(30 * time.Second); !strings.HasPrefix(in, "sync.Mutex.Lock") && time.Now().Before(end); in, others = waitsIn(who) {
		time.Sleep(time.Millisecond)
	}
	close(let)
	<-over
	got := l.String()
	if !strings.Contains(in, "internal/gui.waitsForTheLock") || strings.Contains(in, "holdsTheLock") {
		t.Errorf("the read is in %q", in)
	}
	if !slices.ContainsFunc(others, func(o string) bool { return strings.HasPrefix(o, "chan receive < internal/gui.holdsTheLock") }) {
		t.Errorf("who has the lock isn't among %q", others)
	}
	if n := strings.Count(got, "meanwhile: "); n > slowOthers {
		t.Errorf("%d lines of what else goes on:\n%s", n, got)
	}
	if !strings.Contains(got, "slow: library: took ") {
		t.Errorf("its end isn't said: %q", got)
	}

	wait := make(chan struct{})
	time.AfterFunc(50*time.Millisecond, func() { close(wait) })
	func() { defer noteSlow("library", time.Millisecond)(); <-wait }()
	if again := l.String(); again != got {
		t.Errorf("said again: %q", strings.TrimPrefix(again, got))
	}
}

func TestSlowReadOrdersWhatIsBusy(t *testing.T) {
	heads := []string{"running", "syscall", "sync.Mutex.Lock", "chan receive", "runnable, 3 minutes", "IO wait, 12 minutes, locked to thread", "select, 5 minutes"}
	for i := 1; i < len(heads); i++ {
		if waitRank(heads[i-1]) >= waitRank(heads[i]) {
			t.Errorf("%q doesn't come before %q", heads[i-1], heads[i])
		}
	}
}
