package gateway

import (
	"context"
	"sync"
)

// artifactWork is what a page's request leaves going once it has answered:
// a comment's run, a session's turn, the shared link's update.
var artifactWork pageWork

// pageWork is work under way, by what it is. It isn't a WaitGroup, which
// can't take more while the last of it is waited for.
type pageWork struct {
	mu    sync.Mutex
	going map[*string]bool
	none  chan struct{} // closed once none is going
}

// Go does do on its own; what names it.
func (w *pageWork) Go(what string, do func()) {
	w.mu.Lock()
	if len(w.going) == 0 {
		w.going, w.none = map[*string]bool{}, make(chan struct{})
	}
	w.going[&what] = true
	w.mu.Unlock()
	go func() {
		defer func() {
			w.mu.Lock()
			defer w.mu.Unlock()
			if delete(w.going, &what); len(w.going) == 0 {
				close(w.none)
			}
		}()
		defer contained(what)
		do()
	}()
}

// wait is until none is going, or ctx ends: it returns what still is then.
func (w *pageWork) wait(ctx context.Context) (still []string) {
	w.mu.Lock()
	n, none := len(w.going), w.none
	w.mu.Unlock()
	if n == 0 {
		return nil
	}
	select {
	case <-none:
		return nil
	case <-ctx.Done():
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for what := range w.going {
		still = append(still, *what)
	}
	return still
}

// stopArtifactWork stops every run and turn, for why, which the thread then
// says; nil is as the viewer's Stop does. A run still waiting for its turn
// says it at the next look (artifact's atwork.go).
func stopArtifactWork(why error) {
	sends.Lock()
	clear(sends.queue)
	for _, cancel := range sends.cancel {
		cancel(why)
	}
	sends.Unlock()
	stopVisitorRuns(why, func(*visitorRun) bool { return true })
	sessionRunsMu.Lock()
	for _, run := range sessionRuns {
		run.cancel()
	}
	sessionRunsMu.Unlock()
}
