package gui

import (
	"bytes"
	"log"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// slowAfter is how long a page's read may take before the log says where
// it waits: an answer of the settings takes some 30ms.
var slowAfter = 2 * time.Second

// slowPages are the reads the window's pages are drawn from. They read this
// computer alone: one that asks a vendor is slow for the vendor's reasons and
// isn't among them.
var slowPages = map[string]bool{
	"state": true, "settings": true, "providers": true, "upstream": true, "groups": true,
	"library": true, "plugins": true, "artifacts": true, "usage": true,
	"sessions/manage": true, "sessions/overview": true,
}

// slowAgain is how long a page read named in the log isn't named again: a
// page reads every few seconds while it is open.
const slowAgain = 10 * time.Minute

// slowOthers is how much of what else magpie is at is said with a slow read.
const slowOthers = 12

var slowSaid struct {
	sync.Mutex
	at map[string]time.Time
}

// slowReads notes each of the pages' reads that is slow (noteSlow).
func slowReads(h http.Handler, after time.Duration) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if what, ok := strings.CutPrefix(r.URL.Path, "/api/"); ok && r.Method == http.MethodGet && slowPages[what] {
			defer noteSlow(what, after)()
		}
		h.ServeHTTP(rw, r)
	})
}

// noteSlow says in magpie's log (Settings › About › Log) where the calling
// goroutine waits when it is still at it after the given time, what else
// magpie is at just then, and how long it took in the end, which the returned
// func writes. A page is drawn from one read, so a slow one leaves it empty
// and nothing said what held it (AXmake110 on X: every page, for some 13
// seconds after a restart). The lines name functions of the program, never
// what they were called with.
func noteSlow(what string, after time.Duration) (done func()) {
	start, id := time.Now(), goroutineID()
	said := make(chan bool, 1)
	t := time.AfterFunc(after, func() {
		slowSaid.Lock()
		again := time.Since(slowSaid.at[what]) < slowAgain
		if !again {
			if slowSaid.at == nil {
				slowSaid.at = map[string]time.Time{}
			}
			slowSaid.at[what] = time.Now()
		}
		slowSaid.Unlock()
		said <- !again
		if again {
			return
		}
		in, others := waitsIn(id)
		log.Printf("slow: %s: still at it after %s: %s", what, after, in)
		for _, o := range others[:min(len(others), slowOthers)] {
			log.Printf("slow: %s: meanwhile: %s", what, o)
		}
	})
	return func() {
		if !t.Stop() && <-said {
			log.Printf("slow: %s: took %s", what, time.Since(start).Round(time.Millisecond))
		}
	}
}

// goroutineID is the calling goroutine's "goroutine 7 ", as a stack heads it.
func goroutineID() string {
	b := make([]byte, 64)
	b = b[:runtime.Stack(b, false)]
	head, _, _ := bytes.Cut(b, []byte("["))
	return string(head)
}

// ownCode is how a stack names magpie's own functions.
const ownCode = "github.com/yetone/magpie/"

// waitsIn is where the goroutine id is: what it waits on, then the functions
// it is in, the innermost first, up to the server that called the handler.
// A read that waits for a lock doesn't say who has it, so what magpie's other
// goroutines are in comes with it, the busiest first.
func waitsIn(id string) (in string, others []string) {
	b := make([]byte, 4<<20)
	b = b[:runtime.Stack(b, true)]
	in = "not found"
	type at struct {
		rank int
		in   string
	}
	var busy []at
	for g := range strings.SplitSeq(string(b), "\n\n") {
		heading, calls, _ := strings.Cut(g, "]:\n")
		who, head, ok := strings.Cut(heading, "[")
		if !ok {
			continue
		}
		var names []string
		own := false
		for line := range strings.Lines(calls) {
			i := strings.LastIndexByte(line, '(')
			if i <= 0 || line[0] == '\t' || strings.HasPrefix(line, "created by ") {
				continue // a file, or who started it
			}
			if strings.HasPrefix(line, "net/http.") && (own || who == id) || len(names) > 30 {
				break
			}
			name, mine := strings.CutPrefix(line[:i], ownCode)
			own = own || mine
			names = append(names, name)
		}
		said := strings.Join(append([]string{head}, names...), " < ")
		if who == id {
			in = said
		} else if own {
			busy = append(busy, at{waitRank(head), said})
		}
	}
	slices.SortStableFunc(busy, func(a, b at) int { return a.rank - b.rank })
	for _, o := range busy {
		if !slices.Contains(others, o.in) {
			others = append(others, o.in)
		}
	}
	return in, others
}

// waitRank puts what runs before what waits for a file or a program, then
// what waits for a lock, then the rest; what has sat there for minutes, as a
// loop that waits for its next turn does, comes after all of them.
func waitRank(head string) int {
	n := 3
	switch state, _, _ := strings.Cut(head, ","); state {
	case "running", "runnable":
		n = 0
	case "syscall", "IO wait":
		n = 1
	case "sync.Mutex.Lock", "sync.RWMutex.RLock", "sync.RWMutex.Lock", "semacquire", "sync.WaitGroup.Wait":
		n = 2
	}
	if strings.Contains(head, " minutes") {
		n += 4
	}
	return n
}
