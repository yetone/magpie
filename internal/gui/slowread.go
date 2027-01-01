package gui

import (
	"bytes"
	"log"
	"runtime"
	"strings"
	"time"
)

// slowAfter is how long a page's read may take before the log says where
// it waits: an answer of the settings takes some 30ms.
const slowAfter = 2 * time.Second

// noteSlow says in magpie's log (Settings › About › Log) where the calling
// goroutine waits when it is still at it after the given time, and how long
// it took in the end, which the returned func writes. Every page of Settings
// is drawn from one read, so a slow one leaves them empty and nothing said
// what held it (AXmake110 on X: About, long after a restart). The line names
// functions of the program, never what they were called with.
func noteSlow(what string, after time.Duration) (done func()) {
	start, id := time.Now(), goroutineID()
	t := time.AfterFunc(after, func() {
		log.Printf("slow: %s: still at it after %s: %s", what, after, waitsIn(id))
	})
	return func() {
		if !t.Stop() {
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

// waitsIn is where the goroutine id is: what it waits on, then the functions
// it is in, the innermost first, up to the server that called the handler.
func waitsIn(id string) string {
	b := make([]byte, 4<<20)
	b = b[:runtime.Stack(b, true)]
	for g := range strings.SplitSeq(string(b), "\n\n") {
		rest, ok := strings.CutPrefix(g, id+"[")
		if !ok {
			continue
		}
		head, calls, _ := strings.Cut(rest, "]:\n")
		names := []string{head}
		for line := range strings.Lines(calls) {
			i := strings.LastIndexByte(line, '(')
			if i <= 0 || line[0] == '\t' || strings.HasPrefix(line, "created by ") {
				continue // a file, or who started it
			}
			if strings.HasPrefix(line, "net/http.") || len(names) > 30 {
				break
			}
			names = append(names, line[:i])
		}
		return strings.Join(names, " < ")
	}
	return "not found"
}
