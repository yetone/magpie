package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
)

// toldChildEnv carries, to this test binary started again as a magpie
// beside the serving one, the account it reads and whether it tells the
// owner: "<agent>|<user>|on" or "…|off".
const toldChildEnv = "MAGPIE_TEST_TOLD_CHILD"

// mayne_wong on X (0.1.5998): an agy plan upgraded, the window's Usage
// refresh read the new room, and `magpie serve` beside it answered the
// refusal from before the upgrade till it was restarted. The reading and
// the rest are in two processes: this one serves the gateway and holds the
// rests; the test binary started again reads the account, Gemini's week
// 90% then 5% and Opus's 99% throughout, as the window would. Told to the
// owner, Gemini is asked again there; Opus, its window still full, stays
// held. Not told (the relay off), both stay held, as before the fix.
func TestReadingBesideServeAsksItsRestAgain(t *testing.T) {
	if spec := os.Getenv(toldChildEnv); spec != "" {
		toldChild(t, spec)
		return
	}
	fresh(t)
	t.Setenv("MAGPIE_ADDR", freeAddr(t))
	stop, done := listening(t, New())
	defer func() {
		stop()
		<-done
	}()
	agent := fmt.Sprintf("plugin:agy-told-%d", easedRuns.Add(1))
	const user, opus, gemini = "me@example.com", "claude-opus-4-6", "gemini-3-pro"
	far := time.Now().Add(115 * time.Hour).Truncate(time.Second)
	rest := func(model string) candidate {
		c := candidate{p: provider.Provider{ID: "agy-cli", Account: &provider.Account{Agent: agent, User: user}}, model: model, rest: "agy-cli@" + user}
		id := c.restID()
		restingUntil.Lock()
		restingUntil.m[id], restingUntil.note[id] = far, Rest{
			Why: failQuota, Status: http.StatusTooManyRequests, Until: far, By: "resets", Key: id, Model: model,
			agent: agent, user: user,
		}
		restingUntil.Unlock()
		t.Cleanup(func() { clearRest(id) })
		return c
	}
	o, g := rest(opus), rest(gemini)
	held := func(c *candidate) bool {
		_, _, ok := timedHeld([]candidate{*c})
		return ok
	}
	child := func(mode string) {
		t.Helper()
		cmd := proc.CommandContext(t.Context(), os.Args[0], "-test.run=^TestReadingBesideServeAsksItsRestAgain$", "-test.timeout=2m")
		cmd.Env = append(os.Environ(), toldChildEnv+"="+strings.Join([]string{agent, user, mode}, "|"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("the magpie beside this one, relay %s: %v\n%s", mode, err, out)
		}
	}

	child("off")
	if !held(&g) || !held(&o) {
		t.Fatal("a reading not told to this magpie let a hold go")
	}
	child("on")
	if held(&g) {
		t.Fatal("Gemini's week read roomier beside this magpie, and it is still held here till the vendor's time: the serving magpie is never told (mayne_wong)")
	}
	if _, ok := restOf(g.restID()); !ok {
		t.Fatal("the told reading lifted the rest itself; only the hold is let go (#2718)")
	}
	if !held(&o) {
		t.Fatal("Opus's window still read full, and the told reading let its hold go")
	}
}

// toldChild is the magpie the test above started: it serves no gateway,
// reads agent's account twice, and ends once what it told has reached the
// serving magpie at MAGPIE_ADDR.
func toldChild(t *testing.T, spec string) {
	parts := strings.Split(spec, "|")
	if len(parts) != 3 {
		t.Fatalf("bad spec %q", spec)
	}
	agent, user := parts[0], parts[1]
	addr := os.Getenv("MAGPIE_ADDR")
	fresh(t)
	t.Setenv("MAGPIE_ADDR", addr)
	// TellOwner turns nothing on in a test binary (the user's own magpie
	// listens at the default address); this one tells its parent
	tellOwner.Store(parts[2] == "on")
	far := time.Now().Add(115 * time.Hour).Truncate(time.Second)
	var mu sync.Mutex
	geminiUsed := 90.0
	provider.LoginUsageVia(func(_ context.Context, ag string) map[string]provider.SubscriptionQuota {
		if ag != agent {
			return map[string]provider.SubscriptionQuota{}
		}
		mu.Lock()
		defer mu.Unlock()
		r := far
		return map[string]provider.SubscriptionQuota{user: {Provider: ag, Windows: []provider.QuotaWindow{
			{Name: "Claude Opus 4.6", Model: "claude-opus-4-6", Used: 99, Span: 7 * 24 * time.Hour, ResetsAt: &r},
			{Name: "Gemini 3 Pro", Model: "gemini-3-pro", Used: geminiUsed, Span: 7 * 24 * time.Hour, ResetsAt: &r},
		}}}
	})
	t.Cleanup(func() { provider.LoginUsageVia(nil) })
	for _, u := range []float64{90, 5} {
		mu.Lock()
		geminiUsed = u
		mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		ok := provider.ReadUsageNow(ctx, agent, user)
		cancel()
		if !ok {
			t.Fatalf("the reading of Gemini at %v%% never came back", u)
		}
	}
	if !ToldOwner(10 * time.Second) {
		t.Fatal("what the reading told never reached the serving magpie in 10s")
	}
}

// What a reading tells but room (renewed, started, credits) reaches the
// serving magpie too, each lifting what it lifts there: a window read
// full no more, one started again, a plugin's account going on on credits.
func TestReadingsWordsReachTheServingMagpie(t *testing.T) {
	fresh(t)
	srv := httptest.NewServer(New().Handler())
	defer srv.Close()
	t.Setenv("MAGPIE_ADDR", strings.TrimPrefix(srv.URL, "http://"))
	tellOwner.Store(true)
	t.Cleanup(func() { tellOwner.Store(false) })
	far := time.Now().Add(5 * time.Hour).Truncate(time.Second)
	for _, tc := range []struct{ told, by string }{
		{"renewed", "window"},
		{"started", "resets"},
		{"credits", "resets"},
		{"moved", "resets"},
	} {
		t.Run(tc.told, func(t *testing.T) {
			agent := fmt.Sprintf("plugin:told-%s-%d", tc.told, easedRuns.Add(1))
			const user = "me@example.com"
			c := candidate{p: provider.Provider{ID: "told", Account: &provider.Account{Agent: agent, User: user}}, model: "m-1", rest: "told@" + user}
			id := c.restID()
			restingUntil.Lock()
			restingUntil.m[id], restingUntil.note[id] = far, Rest{
				Why: failQuota, Status: http.StatusTooManyRequests, Until: far, By: tc.by, Key: id, Model: "m-1",
				agent: agent, user: user,
			}
			restingUntil.Unlock()
			t.Cleanup(func() { clearRest(id) })
			if tc.told == "moved" {
				relayWord(map[string]any{"told": tc.told, "agent": agent, "user": user, "was": []time.Time{far}})
			} else {
				relayTold(tc.told, agent, user)
			}
			if !ToldOwner(10 * time.Second) {
				t.Fatal("never told in 10s")
			}
			if _, ok := restOf(id); ok {
				t.Fatalf("told %s, the serving magpie kept the rest", tc.told)
			}
		})
	}
}

// Nothing is relayed by a magpie that serves the gateway itself (its own
// hooks were told), nor by one not asked to (a test binary, a library
// use); and only a program on this computer is heard.
func TestReadingRelayedOnlyBesideTheGateway(t *testing.T) {
	fresh(t)
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.Write([]byte(`{"models":["m-1"]}`))
	}))
	defer srv.Close()
	t.Setenv("MAGPIE_ADDR", strings.TrimPrefix(srv.URL, "http://"))
	t.Cleanup(func() { tellOwner.Store(false) })
	tell := func() []string {
		t.Helper()
		mu.Lock()
		got = nil
		mu.Unlock()
		relayTold("renewed", "plugin:x", "me@example.com")
		relayEased("plugin:x", "me@example.com", func(string) bool { return true })
		if !ToldOwner(10 * time.Second) {
			t.Fatal("never told in 10s")
		}
		mu.Lock()
		defer mu.Unlock()
		return got
	}
	tellOwner.Store(false)
	if g := tell(); len(g) != 0 {
		t.Fatalf("not asked to, relayed %v", g)
	}
	tellOwner.Store(true)
	servingHere.Add(1)
	g := tell()
	servingHere.Add(-1)
	if len(g) != 0 {
		t.Fatalf("serving the gateway itself, relayed %v", g)
	}
	if g := tell(); len(g) != 3 {
		t.Fatalf("beside the gateway, relayed %v; want renewed, then eased's GET and POST", g)
	}
	t.Setenv(testSandbox, "set")
	tellOwner.Store(false)
	TellOwner()
	if tellOwner.Load() {
		t.Fatal("TellOwner turned the relay on in a test binary, at the user's own magpie's address")
	}

	h := New().Handler()
	for _, m := range []string{"GET", "POST"} {
		r := httptest.NewRequest(m, ToldPath+"?agent=a&user=u", strings.NewReader(`{"told":"renewed","agent":"a","user":"u"}`))
		r.RemoteAddr = "192.0.2.7:4000"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code == http.StatusOK {
			t.Errorf("%s %s from another computer: %d %s", m, ToldPath, w.Code, w.Body)
		}
	}
}

// #9848: ToldOwner waits while readings start relays beside it, as a
// command's last readings do, and a wait that gave up leaves nothing
// behind for the next one. A sync.WaitGroup took a relay started from
// none during a Wait, which -race reported on CI.
func TestToldOwnerWaitsBesideRelaysStarting(t *testing.T) {
	fresh(t)
	hold := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var v struct{ User string }
		json.NewDecoder(r.Body).Decode(&v)
		if v.User == "held@example.com" {
			<-hold
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	t.Setenv("MAGPIE_ADDR", strings.TrimPrefix(srv.URL, "http://"))
	tellOwner.Store(true)
	t.Cleanup(func() { tellOwner.Store(false) })

	if !ToldOwner(time.Second) {
		t.Fatal("nothing on its way, ToldOwner didn't end at once")
	}
	relayTold("renewed", "plugin:x", "held@example.com")
	if ToldOwner(20 * time.Millisecond) {
		t.Fatal("a relay held by the owner, ToldOwner said every relay ended")
	}
	close(hold)
	if !ToldOwner(10 * time.Second) {
		t.Fatal("the held relay let go, never told in 10s")
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			relayTold("renewed", "plugin:x", fmt.Sprintf("u%d@example.com", i))
		}
	}()
	waited := true
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			waited = ToldOwner(10*time.Second) && waited
		}
	}()
	wg.Wait()
	if !waited || !ToldOwner(10*time.Second) {
		t.Fatal("relays starting beside it, ToldOwner never saw them end in 10s")
	}
}
