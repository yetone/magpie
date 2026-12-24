package claudecode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// freshNewer has no second download asked for yet, before the test and
// after it.
func freshNewer(t *testing.T) {
	t.Helper()
	reset := func() {
		newerFetch.Lock()
		newerFetch.done, newerFetch.ended, newerFetch.err, newerFetch.got = nil, time.Time{}, nil, ""
		newerFetch.Unlock()
		newerPassed = ""
	}
	reset()
	t.Cleanup(reset)
}

func rootBuild(v string) string  { return filepath.Join(Root(), v, exeName(runtime.GOOS)) }
func newerBuild(v string) string { return filepath.Join(newerRoot(), v, exeName(runtime.GOOS)) }

func TestNeedMet(t *testing.T) {
	for _, c := range []struct {
		n    Need
		v    string
		want bool
	}{
		{Need{}, "", true},
		{Need{Min: "2.1.360"}, "2.1.359", false},
		{Need{Min: "2.1.360"}, "2.1.360", true},
		{Need{Min: "2.1.360"}, "2.2.0", true},
		{Need{Min: "2.1.360"}, "", false},
		{Need{Not: "2.1.337"}, "2.1.337", false},
		{Need{Not: "2.1.337"}, "2.1.338", true},
		{Need{Min: "2.1.100", Not: "2.1.337"}, "2.1.200", false},
	} {
		if got := c.n.Met(c.v); got != c.want {
			t.Errorf("%+v.Met(%q) = %v", c.n, c.v, got)
		}
	}
	if n := (Need{Min: "2.1.360"}).With(Need{Min: "2.1.99", Not: "2.1.337"}); n != (Need{Min: "2.1.360", Not: "2.1.337"}) {
		t.Errorf("With = %+v", n)
	}
	for n, want := range map[Need]string{
		{Min: "2.1.360", Not: "2.1.337"}: "2.1.360 or later",
		{Min: "2.1.100", Not: "2.1.337"}: "a version after 2.1.337",
	} {
		if got := n.String(); got != want {
			t.Errorf("%#v is said %q, want %q", n, got, want)
		}
	}
}

// The runs stay on magpie's download, which loads the tap; a model that
// needs a newer Claude Code gets the user's own, and nothing is downloaded.
func TestNewerIsTheUsersOwnWhenThatIsNewEnough(t *testing.T) {
	freshNewer(t)
	downloads := builds(t, "2.1.360", map[string]string{"2.1.360": ignoringBuild("2.1.360")})
	mine := ownBuild(t, "2.1.357", ignoringBuild("2.1.357"))
	downloadedBuild(t, "2.1.337", loadingBuild("2.1.337"))

	if p := ForNeed(Need{}); p != rootBuild("2.1.337") {
		t.Errorf("with nothing asked for, ForNeed = %q; want the runs' own", p)
	}
	if p := ForNeed(Need{Min: "2.1.300"}); p != rootBuild("2.1.337") {
		t.Errorf("for 2.1.300, ForNeed = %q; want the runs' own, which is new enough", p)
	}
	got, err := FetchNewer(context.Background(), Need{Min: "2.1.350"})
	if err != nil || got != mine {
		t.Fatalf("FetchNewer = %q, %v; want the user's own %q", got, err, mine)
	}
	if downloads("2.1.360") != 0 {
		t.Errorf("downloaded %d times with the user's own new enough", downloads("2.1.360"))
	}
}

// Neither the user's own nor magpie's download is new enough: the newest
// release is downloaded beside the one the runs stay on, once for however
// many ask, although it doesn't load the tap.
func TestNewerIsDownloadedBesideTheOther(t *testing.T) {
	freshNewer(t)
	downloads := builds(t, "2.1.360", map[string]string{"2.1.360": ignoringBuild("2.1.360"), "2.1.337": loadingBuild("2.1.337")})
	ownBuild(t, "2.1.345", ignoringBuild("2.1.345"))
	downloadedBuild(t, "2.1.337", loadingBuild("2.1.337"))
	runs := ForRuns()

	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if p, err := FetchNewer(context.Background(), Need{Min: "2.1.350"}); err != nil || p != newerBuild("2.1.360") {
				t.Errorf("FetchNewer = %q, %v; want %q", p, err, newerBuild("2.1.360"))
			}
		}()
	}
	wg.Wait()
	if n := downloads("2.1.360"); n != 1 {
		t.Errorf("downloaded %d times, want once", n)
	}
	if got := ForRuns(); got != runs || got != rootBuild("2.1.337") {
		t.Errorf("ForRuns() = %q; want the old one kept, %q", got, runs)
	}
	if p, v := Downloaded(); v != "2.1.337" || p != runs {
		t.Errorf("Downloaded() = %q, %q; want the old one", p, v)
	}
	if v := RunVersion(newerBuild("2.1.360")); v != "2.1.360" {
		t.Errorf("RunVersion = %q", v)
	}
	// gone from the disk, it is had again, with no wait
	if err := os.RemoveAll(newerRoot()); err != nil {
		t.Fatal(err)
	}
	if p, err := FetchNewer(context.Background(), Need{Min: "2.1.350"}); err != nil || p != newerBuild("2.1.360") {
		t.Errorf("after its removal, FetchNewer = %q, %v", p, err)
	}
}

// The newest release was refused too, or can't be had: said, and not asked
// for again at each request.
func TestNewerSaysWhenThereIsNone(t *testing.T) {
	freshNewer(t)
	downloads := builds(t, "2.1.360", map[string]string{"2.1.360": ignoringBuild("2.1.360")})
	ownBuild(t, "2.1.345", ignoringBuild("2.1.345"))
	need := Need{Min: "2.1.400"}
	for range 3 {
		p, err := FetchNewer(context.Background(), need)
		if err == nil || p != "" || !strings.Contains(err.Error(), "2.1.360") || !strings.Contains(err.Error(), "2.1.400 or later") {
			t.Fatalf("FetchNewer = %q, %v; want both versions named", p, err)
		}
	}
	if n := downloads("2.1.360"); n != 1 {
		t.Errorf("downloaded %d times, want once", n)
	}
	if n := downloads("latest"); n != 1 {
		t.Errorf("asked which release is the newest %d times, want once", n)
	}

	freshNewer(t)
	Base += "/nowhere"
	_ = os.RemoveAll(newerRoot())
	if p, err := FetchNewer(context.Background(), need); err == nil || p != "" {
		t.Errorf("with no release to read, FetchNewer = %q, %v", p, err)
	}
	was := newerRetry
	newerRetry = 0
	t.Cleanup(func() { newerRetry = was })
	Base = strings.TrimSuffix(Base, "/nowhere")
	if p, err := FetchNewer(context.Background(), Need{Not: "2.1.345"}); err != nil || p != newerBuild("2.1.360") {
		t.Errorf("tried again, FetchNewer = %q, %v", p, err)
	}
}

// "Download Claude Code automatically" off: nothing is downloaded, and a
// second download made before isn't run; the user's own still is.
func TestNewerDownloadsNothingWhileOff(t *testing.T) {
	freshNewer(t)
	downloads := builds(t, "2.1.360", map[string]string{"2.1.360": ignoringBuild("2.1.360")})
	mine := ownBuild(t, "2.1.345", ignoringBuild("2.1.345"))
	if err := os.MkdirAll(filepath.Dir(newerBuild("2.1.355")), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newerBuild("2.1.355"), []byte(ignoringBuild("2.1.355")), 0o755); err != nil {
		t.Fatal(err)
	}
	downloadOff(t)
	if p, err := FetchNewer(context.Background(), Need{Min: "2.1.350"}); !errors.Is(err, ErrDownloadOff) || p != "" {
		t.Errorf("FetchNewer while off = %q, %v; want ErrDownloadOff", p, err)
	}
	if p, err := FetchNewer(context.Background(), Need{Min: "2.1.341"}); err != nil || p != mine {
		t.Errorf("FetchNewer while off = %q, %v; want the user's own %q", p, err, mine)
	}
	if downloads("2.1.360") != 0 || downloads("latest") != 0 {
		t.Error("downloaded, or asked for the newest release, while off")
	}
}

// A request that stops waiting leaves the download going for the next one.
func TestNewerGoesOnWithoutTheRequest(t *testing.T) {
	freshNewer(t)
	builds(t, "2.1.360", map[string]string{"2.1.360": ignoringBuild("2.1.360")})
	ownBuild(t, "2.1.345", ignoringBuild("2.1.345"))
	// held as another install holds it, until the first request is gone
	installing.Lock()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p, err := FetchNewer(ctx, Need{Min: "2.1.350"})
	installing.Unlock()
	if !errors.Is(err, ErrNewerDownloading) || p != "" {
		t.Fatalf("FetchNewer given up on = %q, %v; want ErrNewerDownloading", p, err)
	}
	if p, err := FetchNewer(context.Background(), Need{Min: "2.1.350"}); err != nil || p != newerBuild("2.1.360") {
		t.Errorf("the next request's FetchNewer = %q, %v", p, err)
	}
}

// The second download goes once the user's own is as new, at the second
// look that finds it so.
func TestNewerIsRemovedOnceNothingNeedsIt(t *testing.T) {
	freshNewer(t)
	builds(t, "2.1.360", map[string]string{"2.1.360": ignoringBuild("2.1.360")})
	ownBuild(t, "2.1.345", ignoringBuild("2.1.345"))
	t.Setenv("DISABLE_AUTOUPDATER", "1") // holds a version, keeps no leftover
	for _, v := range []string{"2.1.350", "2.1.360"} {
		if err := os.MkdirAll(filepath.Dir(newerBuild(v)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(newerBuild(v), []byte(ignoringBuild(v)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	look := func() bool {
		t.Helper()
		if _, err := keepOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
		_, err := os.Stat(newerBuild("2.1.360"))
		return err == nil
	}
	if !look() || !look() {
		t.Fatal("removed while it is the only one new enough")
	}
	if _, err := os.Stat(newerBuild("2.1.350")); err == nil {
		t.Error("the older second download is still there")
	}
	ownBuild(t, "2.1.361", ignoringBuild("2.1.361"))
	if !look() {
		t.Error("removed at the first look: a run being started may hold its path")
	}
	if look() {
		t.Error("still there with the user's own newer")
	}
}
