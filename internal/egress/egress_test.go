package egress

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// fakeTrace points the lookup at a server of the test's, answering loc
// (or failing with status when it is not 200), and counts what it was
// asked.
func fakeTrace(t *testing.T, loc *atomic.Value, status *atomic.Int32) *atomic.Int32 {
	t.Helper()
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if s := status.Load(); s != 0 && s != 200 {
			w.WriteHeader(int(s))
			return
		}
		fmt.Fprintf(w, "fl=1407f152\nh=api.anthropic.com\nip=203.0.113.9\nts=1\nvisit_scheme=https\nloc=%s\ntls=TLSv1.3\n", loc.Load())
	}))
	t.Cleanup(srv.Close)
	was, wasClient := TraceURL, Client
	TraceURL, Client = srv.URL, srv.Client()
	t.Cleanup(func() { TraceURL, Client = was, wasClient })
	mu.Lock()
	results = map[string]Result{}
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		results = map[string]Result{}
		mu.Unlock()
	})
	return &asked
}

// sandbox starts the test with no settings, and leaves none.
func sandbox(t *testing.T) {
	t.Helper()
	if err := settings.Save(settings.Settings{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settings.Save(settings.Settings{}) })
}

func holdOn(t *testing.T) {
	t.Helper()
	if err := settings.Save(settings.Settings{ClaudeRegionHold: true}); err != nil {
		t.Fatal(err)
	}
}

func TestSupportedIsThePolicysList(t *testing.T) {
	b, err := os.ReadFile("testdata/supported-regions.txt")
	if err != nil {
		t.Fatal(err)
	}
	var page []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		page = append(page, strings.TrimSpace(l))
	}
	var ours []string
	for code, name := range Supported {
		if len(code) != 2 || strings.ToUpper(code) != code {
			t.Errorf("code %q is not an ISO 3166-1 alpha-2 code", code)
		}
		ours = append(ours, name)
	}
	slices.Sort(page)
	slices.Sort(ours)
	if !slices.Equal(page, ours) {
		for _, n := range page {
			if !slices.Contains(ours, n) {
				t.Errorf("the policy lists %q; Supported doesn't", n)
			}
		}
		for _, n := range ours {
			if !slices.Contains(page, n) {
				t.Errorf("Supported has %q; the policy doesn't list it", n)
			}
		}
	}
	for terr, of := range territories {
		if _, ok := Supported[of]; !ok {
			t.Errorf("territory %s belongs to %s, which isn't listed", terr, of)
		}
		if _, ok := Supported[terr]; ok {
			t.Errorf("territory %s is listed itself", terr)
		}
	}
}

func TestJudge(t *testing.T) {
	now := time.Now()
	for loc, want := range map[string]string{
		"US": OK, "JP": OK, "PR": OK, "GB": OK, "TW": OK, "SG": OK,
		"CN": Unsupported, "HK": Unsupported, "MO": Unsupported, "RU": Unsupported, "IR": Unsupported, "KP": Unsupported,
		"": Unknown, "XX": Unknown, "T1": Unknown, "usa": Unknown, "1A": Unknown,
	} {
		if got := judge(loc, "", now).State; got != want {
			t.Errorf("loc %q: %s, want %s", loc, got, want)
		}
	}
}

func TestCheckReadsTheTrace(t *testing.T) {
	sandbox(t)
	var loc atomic.Value
	var status atomic.Int32
	loc.Store("cn")
	fakeTrace(t, &loc, &status)
	r := Check(context.Background(), "direct")
	if r.State != Unsupported || r.Loc != "CN" || r.Via != "direct" {
		t.Fatalf("got %+v", r)
	}
	if got := Of("direct"); got.State != Unsupported {
		t.Fatalf("Of kept %+v", got)
	}
	loc.Store("JP")
	if r := Check(context.Background(), "direct"); r.State != OK || r.Loc != "JP" {
		t.Fatalf("got %+v", r)
	}
}

// A lookup that fails says nothing of the region: Unknown, never OK and
// never Unsupported, and it holds nothing.
func TestFailedLookupIsUnknown(t *testing.T) {
	sandbox(t)
	holdOn(t)
	var loc atomic.Value
	var status atomic.Int32
	loc.Store("CN")
	fakeTrace(t, &loc, &status)
	if r := Check(context.Background(), ""); r.State != Unsupported {
		t.Fatalf("got %+v", r)
	}
	status.Store(503)
	if r := Check(context.Background(), ""); r.State != Unknown || r.Error == "" {
		t.Fatalf("a 503 read as %+v", r)
	}
	if err := Hold(context.Background(), ""); err != nil {
		t.Fatalf("an unknown way out held: %v", err)
	}
	// and one that can't be reached at all
	TraceURL = "http://127.0.0.1:1/cdn-cgi/trace"
	if r := Check(context.Background(), ""); r.State != Unknown {
		t.Fatalf("an unreachable trace read as %+v", r)
	}
}

func TestHoldOnlyWhenTurnedOnAndUnsupported(t *testing.T) {
	sandbox(t)
	var loc atomic.Value
	var status atomic.Int32
	loc.Store("CN")
	asked := fakeTrace(t, &loc, &status)
	Check(context.Background(), "")
	if err := Hold(context.Background(), ""); err != nil {
		t.Fatalf("held with the hold off: %v", err)
	}
	holdOn(t)
	err := Hold(context.Background(), "")
	var he *HeldError
	if !errors.As(err, &he) || !strings.HasPrefix(err.Error(), HeldWords) || !strings.Contains(err.Error(), "CN") {
		t.Fatalf("not held: %v", err)
	}
	for _, w := range []string{"ban", "Ban", "safe"} {
		if strings.Contains(err.Error(), w) {
			t.Errorf("the hold's text says %q: %s", w, err)
		}
	}
	// a stale Unsupported is looked up again first: the proxy back on,
	// the request goes
	before := asked.Load()
	mu.Lock()
	r := results[""]
	r.At = time.Now().Add(-time.Minute)
	results[""] = r
	mu.Unlock()
	loc.Store("US")
	if err := Hold(context.Background(), ""); err != nil {
		t.Fatalf("held after the proxy came back: %v", err)
	}
	if asked.Load() != before+1 {
		t.Fatalf("looked up %d times, want 1", asked.Load()-before)
	}
	// a choice never looked up goes, and is looked up for the next one
	if err := Hold(context.Background(), "socks5://127.0.0.1:9"); err != nil {
		t.Fatalf("a choice not looked up yet held: %v", err)
	}
	select {
	case <-kick:
	default:
		t.Fatal("a choice not looked up yet wasn't asked for")
	}
}

// Keep looks up at the start, again when the network or a proxy changes,
// and not on every poll.
func TestKeepLooksUpOnChange(t *testing.T) {
	sandbox(t)
	var loc atomic.Value
	var status atomic.Int32
	loc.Store("US")
	asked := fakeTrace(t, &loc, &status)
	wasPoll, wasFP := Poll, fingerprint
	t.Cleanup(func() { Poll, fingerprint = wasPoll, wasFP })
	Poll = 5 * time.Millisecond
	var net atomic.Value
	net.Store("wifi-a")
	fingerprint = func(cs []string) string { return net.Load().(string) + strings.Join(cs, ",") }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); Keep(ctx, func() []string { return []string{"", "direct"} }) }()
	t.Cleanup(func() { cancel(); <-done })
	waitFor(t, func() bool { return asked.Load() == 2 })
	// polls with nothing changed ask nothing
	time.Sleep(50 * time.Millisecond)
	if n := asked.Load(); n != 2 {
		t.Fatalf("asked %d times with nothing changed, want 2", n)
	}
	loc.Store("CN")
	net.Store("wifi-b")
	waitFor(t, func() bool { return Of("direct").State == Unsupported && Of("").State == Unsupported })
	if n := asked.Load(); n != 4 {
		t.Fatalf("asked %d times after one change, want 4", n)
	}
	Again()
	waitFor(t, func() bool { return asked.Load() == 6 })
}

// The gateway's Keep and the window's run one at a time: one lookup per
// change, not two, and the second takes over when the first ends.
func TestKeepOneAtATime(t *testing.T) {
	sandbox(t)
	var loc atomic.Value
	var status atomic.Int32
	loc.Store("US")
	asked := fakeTrace(t, &loc, &status)
	wasPoll, wasFP := Poll, fingerprint
	t.Cleanup(func() { Poll, fingerprint = wasPoll, wasFP })
	Poll = 5 * time.Millisecond
	fingerprint = func(cs []string) string { return strings.Join(cs, ",") }
	var polled [2]atomic.Int32
	ctx := [2]context.Context{}
	cancel := [2]context.CancelFunc{}
	done := [2]chan struct{}{}
	for i := range 2 {
		ctx[i], cancel[i] = context.WithCancel(context.Background())
		done[i] = make(chan struct{})
		go func() {
			defer close(done[i])
			Keep(ctx[i], func() []string { polled[i].Add(1); return []string{"direct"} })
		}()
		t.Cleanup(func() { cancel[i](); <-done[i] })
	}
	waitFor(t, func() bool { return polled[0].Load()+polled[1].Load() >= 10 })
	if n := asked.Load(); n != 1 {
		t.Fatalf("two Keeps looked up %d times, want 1", n)
	}
	first := 0
	if polled[1].Load() > 0 {
		first = 1
	}
	if polled[1-first].Load() != 0 {
		t.Fatal("both Keeps polled at once")
	}
	// the first ends: the other looks up from its own start
	cancel[first]()
	<-done[first]
	waitFor(t, func() bool { return asked.Load() == 2 && polled[1-first].Load() > 0 })
}

// No Claude account, no lookup.
func TestKeepAsksNothingWithoutChoices(t *testing.T) {
	sandbox(t)
	var loc atomic.Value
	var status atomic.Int32
	loc.Store("US")
	asked := fakeTrace(t, &loc, &status)
	wasPoll, wasFP := Poll, fingerprint
	t.Cleanup(func() { Poll, fingerprint = wasPoll, wasFP })
	Poll = time.Millisecond
	// nor is the network looked at: the system proxy in it is a scutil
	// run on macOS, every Poll
	var looked atomic.Int32
	fingerprint = func(cs []string) string { looked.Add(1); return strings.Join(cs, ",") }
	var polled atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		Keep(ctx, func() []string { polled.Add(1); return nil })
	}()
	waitFor(t, func() bool { return polled.Load() >= 5 })
	cancel()
	<-done
	if n := asked.Load(); n != 0 {
		t.Fatalf("looked up %d times with no Claude account", n)
	}
	if n := looked.Load(); n != 0 {
		t.Fatalf("took the network's fingerprint %d times with no Claude account", n)
	}
}

func TestWorst(t *testing.T) {
	sandbox(t)
	var loc atomic.Value
	var status atomic.Int32
	loc.Store("US")
	fakeTrace(t, &loc, &status)
	Check(context.Background(), "")
	if r := Worst([]string{"", "direct"}); r.State != Unknown {
		t.Fatalf("one not looked up: %+v", r)
	}
	Check(context.Background(), "direct")
	if r := Worst([]string{"", "direct"}); r.State != OK {
		t.Fatalf("both fine: %+v", r)
	}
	loc.Store("RU")
	Check(context.Background(), "direct")
	if r := Worst([]string{"", "direct"}); r.State != Unsupported || r.Via != "direct" {
		t.Fatalf("one unsupported: %+v", r)
	}
}

func TestRedactErr(t *testing.T) {
	got := redactErr(`proxyconnect tcp: dial http://bob:hunter2@10.0.0.1:8080: refused`, "")
	if strings.Contains(got, "hunter2") {
		t.Fatalf("the password is in %q", got)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// The lookup asks for the host Claude subscription requests go to, so a
// rule-based proxy (Clash, Surge) that sends only Anthropic's domains
// through a node sends the lookup through it too, rather than direct
// (1nuYasha_cck on X). A fake proxy sees the CONNECT and refuses it: the
// test never reaches the network.
func TestLookupAsksClaudesHost(t *testing.T) {
	sandbox(t)
	var mu sync.Mutex
	var asked []string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if r.Method == http.MethodConnect {
			asked = append(asked, r.Host)
		} else {
			asked = append(asked, r.Method+" "+r.URL.String())
		}
		mu.Unlock()
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(proxy.Close)
	pu, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	tr := &http.Transport{Proxy: http.ProxyURL(pu)}
	t.Cleanup(tr.CloseIdleConnections)
	was := Client
	Client = &http.Client{Transport: tr}
	t.Cleanup(func() { Client = was; Forget() })
	if r := Check(context.Background(), "direct"); r.State != Unknown {
		t.Fatalf("a refused lookup read %+v", r)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(asked, []string{"api.anthropic.com:443"}) {
		t.Fatalf("the lookup asked the proxy for %q, want Claude's API host, api.anthropic.com:443", asked)
	}
}
