package library

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"
)

// ---- a skill's download, watched and stopped from the page --------------
//
// Installing a skill fetches its repository first (fetchPart). On a slow or
// broken line that was a button saying "Adding…" with nothing to show for
// it, and no way out but to wait (NiroD721 on X). The page names each
// install it starts (its job), asks how far the download has come
// (Download), and can stop it (CancelDownload). What a download stopped or
// failed partway leaves is its temporary folder, removed before the error
// comes back: the library's folder and the agents never see any of it.

// ErrCancelled is a download stopped by the reader.
var ErrCancelled = errors.New("download cancelled")

// DownloadState is how far a job's download has come. Total is -1 while
// the size isn't known (a tarball GitHub streams as it makes it, a git
// fetch): the page then shows a bar that doesn't fill.
type DownloadState struct {
	Got   int64  `json:"got"`
	Total int64  `json:"total"`
	Phase string `json:"phase"` // "", "download", "install"
}

type dlJob struct {
	got, total atomic.Int64
	phase      atomic.Value // string
	cancel     context.CancelFunc
}

var dls = struct {
	sync.Mutex
	m map[string]*dlJob
	// stopped are jobs cancelled before their request arrived, by when:
	// the page's Cancel can beat its own install to the server
	stopped map[string]time.Time
}{m: map[string]*dlJob{}, stopped: map[string]time.Time{}}

type dlKey struct{}

// WithDownload is ctx for the job the page named, which Download reports
// and CancelDownload stops, until done is called. An empty id is a
// download no one watches.
func WithDownload(ctx context.Context, id string) (context.Context, func()) {
	if id == "" {
		return ctx, func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	j := &dlJob{cancel: cancel}
	j.total.Store(-1)
	j.phase.Store("")
	dls.Lock()
	for k, at := range dls.stopped {
		if time.Since(at) > time.Minute {
			delete(dls.stopped, k)
		}
	}
	if _, ok := dls.stopped[id]; ok {
		delete(dls.stopped, id)
		cancel()
	}
	dls.m[id] = j
	dls.Unlock()
	return context.WithValue(ctx, dlKey{}, j), func() {
		dls.Lock()
		if dls.m[id] == j {
			delete(dls.m, id)
		}
		dls.Unlock()
		cancel()
	}
}

// Download is how far the job's download has come; false once it is over
// or for a job never started.
func Download(id string) (DownloadState, bool) {
	dls.Lock()
	j := dls.m[id]
	dls.Unlock()
	if j == nil {
		return DownloadState{}, false
	}
	return DownloadState{Got: j.got.Load(), Total: j.total.Load(), Phase: j.phase.Load().(string)}, true
}

// CancelDownload stops the job's download. One already installing goes
// on: the library's change isn't stopped halfway.
func CancelDownload(id string) {
	if id == "" {
		return
	}
	dls.Lock()
	defer dls.Unlock()
	j := dls.m[id]
	if j == nil {
		dls.stopped[id] = time.Now()
		return
	}
	if j.phase.Load().(string) != "install" {
		j.cancel()
	}
}

func jobOf(ctx context.Context) *dlJob {
	j, _ := ctx.Value(dlKey{}).(*dlJob)
	return j
}

// dlStart says a download of total bytes (-1: not known) has begun.
func dlStart(ctx context.Context, total int64) {
	if j := jobOf(ctx); j != nil {
		j.got.Store(0)
		j.total.Store(total)
		j.phase.Store("download")
	}
}

// dlAdd counts n more bytes downloaded.
func dlAdd(ctx context.Context, n int64) {
	if j := jobOf(ctx); j != nil {
		j.got.Add(n)
	}
}

// dlInstalling says the download is over and the library's change has
// begun: it can't be cancelled from here on. false when it was cancelled
// first.
func dlInstalling(ctx context.Context) bool {
	j := jobOf(ctx)
	if j == nil {
		return ctx.Err() == nil
	}
	dls.Lock() // against CancelDownload reading the phase
	defer dls.Unlock()
	if ctx.Err() != nil {
		return false
	}
	j.phase.Store("install")
	j.got.Store(j.total.Load())
	return true
}

// counted counts what is read through it into ctx's job.
type counted struct {
	ctx context.Context
	r   io.Reader
}

func (c counted) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	dlAdd(c.ctx, int64(n))
	return n, err
}

// stopped is err, or ErrCancelled when ctx was cancelled: a download the
// reader stopped says so, not the read it broke.
func stopped(ctx context.Context, err error) error {
	if err != nil && errors.Is(ctx.Err(), context.Canceled) {
		return ErrCancelled
	}
	return err
}

// PartwayError is a download whose line broke, or that GitHub stopped
// sending, said plainly: nothing of it is kept, and trying again is what
// helps. PartwaySaid is its words for the page (an i18n.js key), Err's
// beside them as {detail}.
type PartwayError struct{ Err error }

const PartwaySaid = "The download from GitHub stopped partway ({detail}): check the network and try again"

func (e *PartwayError) Error() string {
	return fmt.Sprintf("the download from GitHub stopped partway (%v): check the network and try again", e.Err)
}

func (e *PartwayError) Unwrap() error { return e.Err }

func partway(err error) error { return &PartwayError{Err: err} }
