package plugin

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// forgetMarketRead forgets the list held, once any read under way has
// ended: a test's read never outlives it.
func forgetMarketRead(t *testing.T) {
	t.Helper()
	forget := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		MarketWait(ctx)
		marketMu.Lock()
		marketList, marketAt, marketErr = nil, time.Time{}, nil
		marketMu.Unlock()
	}
	forget()
	t.Cleanup(forget)
}

func listOf(n int) string {
	s := `{"version":1,"plugins":[`
	for i := range n {
		if i > 0 {
			s += ","
		}
		s += fmt.Sprintf(`{"package":"opencode-p%d-auth","name":"P%d","community":true}`, i, i)
	}
	return s + "]}"
}

// A plugin added to registry.json shows on the page within marketKeep's
// ten minutes, not six hours (NG_shiyu on X): the list held answers at
// once once it is older, while a newer one is read in the background,
// and MarketWait gives that newer one.
func TestMarketReadAgainInTheBackground(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	var plugins atomic.Int32
	plugins.Store(1)
	hold := make(chan struct{})
	var held atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if held.Load() {
			<-hold
		}
		w.Write([]byte(listOf(int(plugins.Load()))))
	}))
	defer srv.Close()
	t.Setenv("MAGPIE_PLUGIN_MARKET", srv.URL)
	forgetMarketRead(t)
	ctx := context.Background()
	if l := Market(ctx); len(l) != 1 {
		t.Fatalf("first read: %d listed", len(l))
	}
	// a plugin added, and GitHub slow to answer
	plugins.Store(2)
	held.Store(true)
	defer func() {
		if held.Swap(false) {
			close(hold)
		}
	}()
	// within the ten minutes: the list held, nothing read
	marketMu.Lock()
	marketAt = time.Now().Add(-marketKeep + time.Minute)
	marketMu.Unlock()
	if l := Market(ctx); len(l) != 1 || MarketReading() {
		t.Fatalf("within %v: %d listed, reading %v", marketKeep, len(l), MarketReading())
	}
	// eleven minutes on: the list held, at once, while the next is read
	marketMu.Lock()
	marketAt = time.Now().Add(-11 * time.Minute)
	marketMu.Unlock()
	got := make(chan int, 1)
	go func() { got <- len(Market(ctx)) }()
	select {
	case n := <-got:
		if n != 1 {
			t.Fatalf("held list: %d listed", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Market waited on GitHub with a list held")
	}
	if !MarketReading() {
		t.Fatal("eleven minutes on: no read under way")
	}
	held.Store(false)
	close(hold)
	if l := MarketWait(ctx); len(l) != 2 {
		t.Fatalf("after the read: %d listed, want the plugin added", len(l))
	}
	if MarketReading() {
		t.Fatal("still reading after MarketWait")
	}
}

// With 「国内镜像」 on, jsDelivr's copy may be the list as it was up to 12
// hours before: GitHub's own is asked beside it and is the answer when it
// comes, the copy's only when GitHub doesn't answer within marketGrace of
// it or fails.
func TestMarketMirrorBehindGitHub(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	var mode atomic.Value
	mode.Store("up")
	hang := make(chan struct{})
	defer close(hang)
	official := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode.Load() {
		case "hang":
			select {
			case <-hang:
			case <-r.Context().Done():
			}
			return
		case "down":
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		// after the copy, within marketGrace of it
		time.Sleep(50 * time.Millisecond)
		w.Write([]byte(listOf(3)))
	}))
	defer official.Close()
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(listOf(2))) // the edge's copy, a plugin behind
	}))
	defer mirror.Close()
	t.Setenv("MAGPIE_PLUGIN_MARKET", official.URL+"/registry.json")
	was, grace := marketMirror, marketGrace
	marketMirror = func(string) string { return mirror.URL + "/registry.json" }
	marketGrace = 200 * time.Millisecond
	t.Cleanup(func() { marketMirror, marketGrace = was, grace })
	forgetMarketRead(t)
	ctx := context.Background()
	for _, c := range []struct {
		mode string
		want int
	}{{"up", 3}, {"hang", 2}, {"down", 2}} {
		mode.Store(c.mode)
		RefreshMarket()
		start := time.Now()
		if l := Market(ctx); len(l) != c.want {
			t.Errorf("GitHub %s: %d listed, want %d", c.mode, len(l), c.want)
		}
		if c.mode == "hang" && time.Since(start) > 3*time.Second {
			t.Errorf("GitHub hanging: waited %v for it", time.Since(start))
		}
	}
}

// A version published since npm was asked reaches the page within
// npmKeep's ten minutes, on the look itself: what npm said last is given
// at once, marked as being asked again, and the page's ask with wait
// gets npm's newer answer (NG_shiyu on X: an update published that
// morning still not on the page; npm was asked at most hourly, and its
// answer shown only on the look after). Two asks at once ask npm once,
// and the download counts, which only order the page, stay hourly.
func TestNPMVersionWithinTenMinutes(t *testing.T) {
	release := make(chan struct{})
	var version atomic.Value
	version.Store("1.2.3")
	var latest, weekly atomic.Int32
	fakeNPM(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/downloads/") {
			weekly.Add(1)
			w.Write([]byte(`{"downloads":77}`))
			return
		}
		latest.Add(1)
		if version.Load() != "1.2.3" {
			<-release
		}
		w.Write([]byte(`{"version":"` + version.Load().(string) + `"}`))
	})
	let := sync.OnceFunc(func() { close(release) })
	t.Cleanup(let)
	const pkg = "opencode-x-auth"
	ctx := context.Background()
	if got, asking := InfoPage(ctx, []string{pkg}, false); got[pkg].Version != "1.2.3" || got[pkg].Weekly != 77 || asking {
		t.Fatalf("first ask: %+v, asking %v", got[pkg], asking)
	}
	age := func(d time.Duration, weeklyToo bool) {
		npmMu.Lock()
		e := npmCached()[pkg]
		e.At = time.Now().Add(-d)
		if weeklyToo {
			e.WeeklyAt = e.At
		}
		npmCache[pkg] = e
		npmMu.Unlock()
	}
	// published, eleven minutes after npm was asked
	version.Store("1.2.4")
	age(11*time.Minute, false)
	latest.Store(0)
	weekly.Store(0)
	got, asking := InfoPage(ctx, []string{pkg}, false)
	if got[pkg].Version != "1.2.3" || !asking {
		t.Fatalf("eleven minutes on: %+v, asking %v; want what npm said last, at once, and npm asked again", got[pkg], asking)
	}
	// the page's look and its return on focus at once: npm asked once
	if got, asking := InfoPage(ctx, []string{pkg}, false); got[pkg].Version != "1.2.3" || !asking {
		t.Fatalf("a second look while npm is asked: %+v, asking %v", got[pkg], asking)
	}
	waited := make(chan map[string]NPM, 1)
	go func() {
		got, _ := InfoPage(ctx, []string{pkg}, true)
		waited <- got
	}()
	let()
	select {
	case got := <-waited:
		if got[pkg].Version != "1.2.4" || got[pkg].Weekly != 77 {
			t.Fatalf("asked with wait: %+v, want npm's newer 1.2.4, its counts kept", got[pkg])
		}
	case <-time.After(time.Minute):
		t.Fatal("the ask with wait didn't come back")
	}
	if n := latest.Load(); n != 1 {
		t.Errorf("npm asked %d times for the version, want once", n)
	}
	if n := weekly.Load(); n != 0 {
		t.Errorf("download counts asked %d times within their hour, want none", n)
	}
	// an hour on, the counts are asked too
	age(61*time.Minute, true)
	InfoPage(ctx, []string{pkg}, true)
	if n := weekly.Load(); n != 1 {
		t.Errorf("download counts an hour on: asked %d times, want once", n)
	}
}
