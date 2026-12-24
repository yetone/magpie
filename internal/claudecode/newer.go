package claudecode

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/libc"
)

// Anthropic serves some models to newer Claude Codes only: an older one is
// refused with claude_code_version_too_old. ForRuns holds the Claude
// subscription's runs at a release that loads the helper's tap
// (preload.go), so such a model needs another: the user's own when that is
// new enough, else a second download, kept in Root/newer beside the one the
// other models' runs stay on.

// Need is the Claude Code a refusal asked for: version Min or later, and,
// for a refusal that named none, one after Not, the version refused. The
// zero Need asks for nothing.
type Need struct{ Min, Not string }

// Set is whether n asks for anything.
func (n Need) Set() bool { return n.Min != "" || n.Not != "" }

// Met is whether Claude Code version v is what n asks for. A version that
// couldn't be read ("") meets no Need but the zero one.
func (n Need) Met(v string) bool {
	if !n.Set() {
		return true
	}
	return v != "" && (n.Min == "" || !newer(n.Min, v)) && (n.Not == "" || newer(v, n.Not))
}

// With is what n and o ask for together.
func (n Need) With(o Need) Need {
	if o.Min != "" && (n.Min == "" || newer(o.Min, n.Min)) {
		n.Min = o.Min
	}
	if o.Not != "" && (n.Not == "" || newer(o.Not, n.Not)) {
		n.Not = o.Not
	}
	return n
}

// String is n in an error's words: "2.1.360 or later".
func (n Need) String() string {
	switch {
	case n.Min != "" && (n.Not == "" || newer(n.Min, n.Not)):
		return n.Min + " or later"
	case n.Not != "":
		return "a version after " + n.Not
	}
	return "any version"
}

// newerRoot is the folder of the second download, one folder per version
// as Root's own are; Downloaded and prune take only version-named folders,
// so neither sees it.
func newerRoot() string { return filepath.Join(Root(), "newer") }

// newerDownloaded is the newest Claude Code in newerRoot and its version,
// "" when there is none.
func newerDownloaded() (path, version string) {
	ents, err := os.ReadDir(newerRoot())
	if err != nil {
		return "", ""
	}
	for _, e := range ents {
		v := e.Name()
		if !e.IsDir() || !versionRe.MatchString(v) || version != "" && !newer(v, version) {
			continue
		}
		p := filepath.Join(newerRoot(), v, exeName(runtime.GOOS))
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			path, version = p, v
		}
	}
	return path, version
}

// RunVersion is the version of the Claude Code at path: its folder's name
// for one magpie downloaded, else as it is installed, and only when that
// says none is it asked (VersionOf). "" when it can't be read.
func RunVersion(path string) string {
	if path == "" {
		return ""
	}
	dir := filepath.Dir(path)
	if up := filepath.Dir(dir); (up == Root() || up == newerRoot()) && versionRe.MatchString(filepath.Base(dir)) {
		return filepath.Base(dir)
	}
	if v := semverOf(own.read(path)); v != "" {
		return v
	}
	return VersionOf(path)
}

// ForNeed is the Claude Code on this computer that n asks for, "" when none
// is: the one the runs start (ForRuns) while it is new enough, else the
// user's own, else one magpie downloaded. With magpie's download turned
// off only the user's own is run, as in Find.
func ForNeed(n Need) string {
	if p := ForRuns(); p != "" && n.Met(RunVersion(p)) {
		return p
	}
	if p := Own(); p != "" && n.Met(RunVersion(p)) {
		return p
	}
	if DownloadOff() {
		return ""
	}
	if p, v := Downloaded(); p != "" && n.Met(v) {
		return p
	}
	if p, v := newerDownloaded(); p != "" && n.Met(v) {
		return p
	}
	return ""
}

// LoadsTap is whether the Claude Code at path loads the helper's tap, which
// a reply's stream and auto mode's check come through in the interactive
// mode; one that couldn't be found out is taken for one that does.
func LoadsTap(path string) bool {
	loads, known := loadsPreload(path)
	return loads || !known
}

// ErrNewerDownloading is FetchNewer given up on while its download is still
// under way: it goes on, for a later request.
var ErrNewerDownloading = errors.New("magpie is downloading a newer Claude Code")

// newerRetry holds a second download back after the last one ended without
// what was asked for: Anthropic's newest release is asked for again only
// then, not for each request refused.
var newerRetry = 10 * time.Minute

// newerFetch is the one second download under way, or the last one.
var newerFetch newerDownload

type newerDownload struct {
	sync.Mutex
	done  chan struct{} // closed as it ends; nil when none ever ran
	ended time.Time
	err   error
	got   string // the newest release's version, as it was found out
}

// FetchNewer is the Claude Code n asks for, downloaded when none on this
// computer is new enough: Anthropic's newest release, whether or not it
// loads the helper's tap, beside the download ForRuns keeps, which stays as
// it is. One download runs at a time, whoever asks, and goes on when ctx
// ends first (ErrNewerDownloading). It fails with ErrDownloadOff when the
// user turned magpie's download off, and says so when even the newest
// release isn't what n asks for.
func FetchNewer(ctx context.Context, n Need) (string, error) {
	for range 2 {
		if p := ForNeed(n); p != "" {
			return p, nil
		}
		if DownloadOff() {
			return "", ErrDownloadOff
		}
		f := &newerFetch
		f.Lock()
		running := f.done != nil && f.ended.IsZero()
		// one that was had and is gone from here (Remove) is had again
		if !running && f.done != nil && time.Since(f.ended) < newerRetry && (f.err != nil || !n.Met(f.got)) {
			defer f.Unlock()
			return "", f.failed(n)
		}
		if !running {
			f.done, f.ended, f.err, f.got = make(chan struct{}), time.Time{}, nil, ""
			go fetchNewer(f.done)
		}
		done := f.done
		f.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
			return "", ErrNewerDownloading
		}
	}
	if p := ForNeed(n); p != "" {
		return p, nil
	}
	newerFetch.Lock()
	defer newerFetch.Unlock()
	return "", newerFetch.failed(n)
}

// failed is why the download that ended is not what n asks for.
func (f *newerDownload) failed(n Need) error {
	if f.err != nil {
		return f.err
	}
	return &NewestTooOld{Newest: f.got, Need: n}
}

// NewestTooOld is FetchNewer's error when even Anthropic's newest release
// isn't what was asked for.
type NewestTooOld struct {
	Newest string
	Need   Need
}

func (e *NewestTooOld) Error() string {
	return fmt.Sprintf("the newest Claude Code is %s, and %s is needed", e.Newest, e.Need)
}

// fetchNewer downloads Anthropic's newest release into newerRoot, unless it
// is on this computer already, and closes done.
func fetchNewer(done chan struct{}) {
	// no bound on the whole, as for the other download: one that stops
	// sending is ended by downloadStall
	ctx := context.Background()
	lctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	r, err := newestRelease(lctx)
	cancel()
	if err == nil {
		// ForNeed has looked at what is here: the newest release may be the
		// very one that was refused
		if ForNeed(Need{Min: r.Version}) == "" {
			if _, err = installIn(ctx, newerRoot(), r, nil); err != nil {
				err = fmt.Errorf("Claude Code %s: %w", r.Version, err)
			} else {
				log.Printf("Claude Code: magpie downloaded %s for the models Anthropic serves to newer versions only; the others stay on theirs", r.Version)
			}
		}
	}
	newerFetch.Lock()
	newerFetch.ended, newerFetch.err, newerFetch.got = time.Now(), err, r.Version
	newerFetch.Unlock()
	close(done)
}

// newestRelease is Latest without the one before it taken in place of a
// release that doesn't load the helper's tap.
func newestRelease(ctx context.Context) (Release, error) {
	return newest(ctx, runtime.GOOS, runtime.GOARCH, libc.Musl())
}

// newerPassed is the second download an earlier look of KeepCurrent's found
// nothing needs any more.
var newerPassed string

// tidyNewer removes what newerRoot holds that ForNeed no longer hands out:
// every version but the newest, and that one too once the user's own or
// magpie's other download is as new, at the second look that finds it so (a
// run being started now may have been handed its path).
func tidyNewer(mine, downloaded string) {
	p, v := newerDownloaded()
	if v == "" {
		return
	}
	pruneIn(newerRoot(), v)
	n := Need{Min: v}
	if (mine == "" || !n.Met(RunVersion(mine))) && (downloaded == "" || !n.Met(downloaded)) {
		newerPassed = ""
		return
	}
	if newerPassed != p {
		newerPassed = p
		return
	}
	newerPassed = ""
	if !downloading(filepath.Dir(p)) {
		_ = os.RemoveAll(newerRoot())
	}
}
