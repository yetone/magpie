package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// windowVendor answers by the key it was asked with, "from <key>", noting
// each request; fail is the status a key's requests are refused with.
type windowVendor struct {
	mu   sync.Mutex
	keys []string
	path []string
	fail map[string]int
}

func (v *windowVendor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.Copy(io.Discard, r.Body)
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if k := r.Header.Get("x-api-key"); k != "" {
		key = k
	}
	v.mu.Lock()
	v.keys, v.path = append(v.keys, key), append(v.path, r.URL.Path)
	code := v.fail[key]
	v.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch {
	case code != 0:
		w.WriteHeader(code)
		io.WriteString(w, `{"error":{"message":"no such luck"}}`)
	case strings.HasSuffix(r.URL.Path, "/count_tokens"):
		io.WriteString(w, `{"input_tokens":7}`)
	case strings.HasSuffix(r.URL.Path, "/embeddings"):
		io.WriteString(w, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.1]}],"model":"`+key+`","usage":{"prompt_tokens":1,"total_tokens":1}}`)
	default:
		io.WriteString(w, `{"id":"x","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"from `+key+`"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3000,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":2500}}}`)
	}
}

// asked is the keys asked since the last call, in order.
func (v *windowVendor) asked() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	ks := v.keys
	v.keys, v.path = nil, nil
	return ks
}

// windowRig is a gateway on a held clock with a provider "rw" of keys, tried
// in their order, each held to n requests in 5 hours; with changes what is
// saved.
type windowRig struct {
	*testing.T
	s   *Server
	gw  string
	v   *windowVendor
	clk *minuteClock
}

func newWindowRig(t *testing.T, n int, with func(p *provider.Provider), keys ...string) *windowRig {
	t.Helper()
	fresh(t)
	clk := holdMinute(t)
	v := &windowVendor{fail: map[string]int{}}
	up := httptest.NewServer(v)
	t.Cleanup(up.Close)
	p := provider.Provider{ID: "rw", Name: "Windowed", Key: keys[0], Models: []string{"m"}, Chat: up.URL + "/v1", Anthropic: up.URL,
		Routing: provider.Ordered, WindowRequests: n, WindowMinutes: 300}
	for _, k := range keys[1:] {
		p.Keys = append(p.Keys, provider.KeyAccount{Key: k})
	}
	if with != nil {
		with(&p)
	}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	s := New()
	gw := httptest.NewServer(lanGuard(s.Handler()))
	t.Cleanup(gw.Close)
	t.Cleanup(clk.release)
	return &windowRig{t, s, gw.URL, v, clk}
}

// says asks model for a new conversation that opens with text, which goes
// without a wait.
func (g *windowRig) says(model, text string) rpmReply {
	g.Helper()
	r := g.clk.atOnce(g.T, text, askRPM(context.Background(), g.gw, rlPath, fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":%q}]}`, model, text)))
	if r.err != nil {
		g.Fatalf("%s: %v", text, r.err)
	}
	return r
}

// from asks the provider's model and wants key's answer.
func (g *windowRig) from(key, text string) {
	g.Helper()
	if r := g.says("rw/m", text); r.code != 200 || !strings.Contains(r.body, "from "+key) {
		g.Fatalf("%s: %d %s, want it from %s", text, r.code, r.body, key)
	}
}

// route is the last route, once it is done.
func (g *windowRig) route() Route {
	g.Helper()
	var r Route
	rpmEventually(g.T, "the route's end", func() bool {
		g.s.trace.mu.Lock()
		defer g.s.trace.mu.Unlock()
		r = *g.s.trace.routes[len(g.s.trace.routes)-1]
		r.Tries, r.Order = slices.Clone(r.Tries), slices.Clone(r.Order)
		return r.Done
	})
	return r
}

func (g *windowRig) nobodyRests() {
	g.Helper()
	if r := restingNow(g.T); len(r) != 0 {
		g.Fatalf("%v rest for a limit of the user's", r)
	}
}

// CryptoSarom on X: "when an account has sent more than its number of
// requests, switch to the next account; the window should go from minutes
// to hours". With 2 in 5 hours, the third goes to the next key at once and
// the first is asked no more until its window has room, with nothing held
// against it; the route says why it was passed over.
func TestWindowHandsOverToTheNextKey(t *testing.T) {
	g := newWindowRig(t, 2, nil, "k1", "k2")
	g.from("k1", "one")
	g.clk.advance(time.Hour)
	g.from("k1", "two")
	g.from("k2", "three")
	r := g.route()
	if len(r.Tries) != 1 || r.Tries[0].Queued != 0 || len(r.Order) != 2 {
		t.Fatalf("the third's route: tries %+v, order %+v; want one try, k2's, that never queued", r.Tries, r.Order)
	}
	last := r.Order[1]
	// one of two is free once the first is 5 hours old, and a second for the slack
	if want := g.clk.Now().Add(4*time.Hour + time.Second); r.Order[0].WindowFull != 0 || last.WindowFull != 2 || last.WindowMinutes != 300 || last.WindowFree == nil || !last.WindowFree.Equal(want) {
		t.Fatalf("the third's order: %+v then %+v; want the key with its window used up last, saying so until %s", r.Order[0], last, want)
	}
	g.nobodyRests()
	g.clk.advance(3 * time.Hour)
	g.from("k2", "four, an hour before the first is 5 hours old")
	g.clk.advance(time.Hour + 2*time.Second)
	g.from("k1", "five, once it is")
	if got := g.v.asked(); !slices.Equal(got, []string{"k1", "k1", "k2", "k2", "k1"}) {
		t.Fatalf("asked %v", got)
	}
}

// A minute and a window both hold: with 2 a minute and 3 in 5 hours the
// third waits for the minute, as MaxRPM has it, and the fourth, which no
// wait helps, is told at once.
func TestWindowAndMinuteBothHold(t *testing.T) {
	g := newWindowRig(t, 3, func(p *provider.Provider) { p.MaxRPM = 2 }, "k1")
	t0 := g.clk.Now()
	g.from("k1", "one")
	g.from("k1", "two")
	third := askRPM(context.Background(), g.gw, rlPath, `{"model":"rw/m","messages":[{"role":"user","content":"three"}]}`)
	// the window is counted without the clock's monotonic part
	until := g.clk.waitsUntil(t, "the third")
	if want := t0.Add(rpmSpan()); !until.Round(0).Equal(want.Round(0)) {
		t.Fatalf("the third waits %s, want its minute, %s", until.Sub(t0), rpmSpan())
	}
	g.clk.advance(until.Sub(g.clk.Now()))
	if r := rpmAnswered(t, "the third", third); r.code != 200 {
		t.Fatalf("the third: %v %d %s", r.err, r.code, r.body)
	}
	g.clk.advance(2 * time.Minute) // the minute is empty again
	r := g.says("rw/m", "four")
	if r.code != 429 || !strings.Contains(r.body, "3 requests in 5 hours is its limit") {
		t.Fatalf("the fourth: %d %s, want a 429 for the window", r.code, r.body)
	}
	if n := len(g.v.asked()); n != 3 {
		t.Fatalf("the vendor saw %d, want 3", n)
	}
}

// With every key's window used up the agent is told so at once: a 429 with
// the limit, the key that has room first and when, and the same in
// Retry-After. Nobody is asked, and nobody rests.
func TestWindowsAllUsedUpIs429(t *testing.T) {
	g := newWindowRig(t, 1, func(p *provider.Provider) {
		p.KeyName, p.Keys[0].Name = "first", "second"
	}, "k1", "k2")
	g.from("k1", "one")
	g.clk.advance(30 * time.Minute)
	g.from("k2", "two")
	g.clk.advance(time.Hour)
	g.v.asked()
	r := g.says("rw/m", "three")
	want := "1 requests in 5 hours is its limit, and the next could go in 3 hours 30 minutes"
	if r.code != 429 || !strings.Contains(r.body, want) || !strings.Contains(r.body, "first") || strings.Contains(r.body, "second") {
		t.Fatalf("the third: %d %s, want a 429 saying %q of the first key", r.code, r.body, want)
	}
	if got := r.header.Get("Retry-After"); got != "12601" { // 3.5 hours and the slack
		t.Fatalf("Retry-After %q, want 12601", got)
	}
	if got := g.v.asked(); len(got) != 0 {
		t.Fatalf("%v asked with no room", got)
	}
	g.nobodyRests()
	if rt := g.route(); rt.Status != 429 {
		t.Fatalf("the route ended %d %s", rt.Status, rt.Error)
	}
	g.clk.advance(3*time.Hour + 30*time.Minute + time.Second)
	g.from("k1", "four")
}

// A conversation kept strictly stays with its key whatever becomes of it:
// its window used up, the agent is told, and the second key isn't asked
// until a new conversation is.
func TestWindowStrictStays(t *testing.T) {
	g := newWindowRig(t, 1, func(p *provider.Provider) { p.Affinity = provider.AffinityStrict }, "k1", "k2")
	const msgs = `{"model":"rw/m","messages":[{"role":"user","content":"hi"}%s]}`
	if code, body := postAs(t, g.s, "sess-s", fmt.Sprintf(msgs, "")); code != 200 || !strings.Contains(body, "from k1") {
		t.Fatalf("%d %s", code, body)
	}
	more := fmt.Sprintf(msgs, `,{"role":"assistant","content":"from k1"},{"role":"user","content":"and then?"}`)
	if code, body := postAs(t, g.s, "sess-s", more); code != 429 || !strings.Contains(body, "1 requests in 5 hours is its limit") {
		t.Fatalf("the kept conversation's second: %d %s, want a 429 for its key's window", code, body)
	}
	if got := g.v.asked(); !slices.Equal(got, []string{"k1"}) {
		t.Fatalf("asked %v", got)
	}
	g.from("k2", "another conversation")
}

// A group that waits for a full member doesn't wait hours for one: the
// next member is asked at once.
func TestWindowGroupThatWaitsHandsOver(t *testing.T) {
	g := newWindowRig(t, 1, nil, "k1")
	other := &windowVendor{}
	up := httptest.NewServer(other)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "ot", Name: "Other", Key: "o1", Models: []string{"m"}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "Duo", Routing: provider.Ordered, WaitFull: true, Members: []string{"rw/m", "ot/m"}}); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"k1", "o1", "o1"} {
		if r := g.says("group/duo", fmt.Sprint("turn ", i)); r.code != 200 || !strings.Contains(r.body, "from "+want) {
			t.Fatalf("turn %d: %d %s, want %s", i, r.code, r.body, want)
		}
	}
	g.nobodyRests()
}

// The same for one that waited for a slot there when the one before it took
// the window's last request: it goes on while that one is still answered,
// not into a slot whose request would be turned away.
func TestWindowUsedUpWhileQueuedHandsOver(t *testing.T) {
	fresh(t)
	clk := holdMinute(t)
	t.Cleanup(clk.release)
	first, up := slowUp(t)
	other, otherUp := slowUp(t)
	one := 1
	for _, p := range []provider.Provider{
		{ID: "rw", Name: "Windowed", Key: "k1", Models: []string{"m"}, Chat: up + "/v1", MaxConcurrency: &one, WindowRequests: 2, WindowMinutes: 300},
		{ID: "ot", Name: "Other", Key: "o1", Models: []string{"m"}, Chat: otherUp + "/v1"},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{Name: "Duo", Routing: provider.Ordered, WaitFull: true, Members: []string{"rw/m", "ot/m"}}); err != nil {
		t.Fatal(err)
	}
	g := newLaneRig(t)
	waiting := func() int { return g.s.Lanes()["rw#"+provider.KeyID("k1")].Waiting }
	g.send(context.Background(), rlPath, "group/duo", "a")
	within(t, "a at the vendor", func() bool { return len(first.seen()) == 1 })
	g.send(context.Background(), rlPath, "group/duo", "b")
	within(t, "b queued", func() bool { return waiting() == 1 })
	g.send(context.Background(), rlPath, "group/duo", "c")
	within(t, "c queued", func() bool { return waiting() == 2 })
	close(first.gate("a"))
	if r := g.reply(); r.tag != "a" || r.status != 200 {
		t.Fatalf("a = %+v", r)
	}
	// what moves c is b's going, well before laneRecheck
	within(t, "b at the first, c at the other", func() bool {
		return slices.Equal(first.seen(), []string{"a", "b"}) && slices.Equal(other.seen(), []string{"c"})
	})
	close(first.gate("b"))
	close(other.gate("c"))
	for range 2 {
		if r := g.reply(); r.status != 200 {
			t.Fatalf("%s = %+v", r.tag, r)
		}
	}
	if r := restingNow(t); len(r) != 0 {
		t.Fatalf("%v rest for a limit of the user's", r)
	}
}

// A member that really failed is what the agent is told of, not the
// window behind it: it is back sooner.
func TestWindowBehindAFailureTellsTheFailure(t *testing.T) {
	// a 400 ends there; past a 500 the key whose window is used up is come
	// to, and turned away
	for _, code := range []int{400, 500} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			g := newWindowRig(t, 1, nil, "k1", "k2")
			g.from("k1", "one")
			g.v.mu.Lock()
			g.v.fail["k2"] = code
			g.v.mu.Unlock()
			if r := g.says("rw/m", "two"); r.code != code || r.header.Get("Retry-After") != "" || !strings.Contains(r.body, "no such luck") {
				t.Fatalf("k2 refused it, k1's window used up: %d Retry-After %q %s, want k2's %d", r.code, r.header.Get("Retry-After"), r.body, code)
			}
			if got := g.v.asked(); slices.Contains(got[1:], "k1") {
				t.Fatalf("asked %v, k1 past its window", got)
			}
		})
	}
}

// What isn't a chat is held to the window as it is to MaxRPM: a count is
// asked of the next key, then estimated; an embedding goes to the next
// key, then answers 429; and so does a call on the vendor's own API.
func TestWindowHoldsTheOtherRoutes(t *testing.T) {
	g := newWindowRig(t, 1, func(p *provider.Provider) { p.Models = []string{"m", "text-embedding-3-small"} }, "k1", "k2")
	ask := func(path, body string) rpmReply {
		t.Helper()
		r := g.clk.atOnce(t, path, askRPM(context.Background(), g.gw, path, body))
		if r.err != nil {
			t.Fatal(r.err)
		}
		return r
	}
	count := func() (n int) {
		t.Helper()
		r := ask("/v1/messages/count_tokens", `{"model":"rw/m","messages":[{"role":"user","content":"hi"}]}`)
		var got struct {
			InputTokens int `json:"input_tokens"`
		}
		if err := json.Unmarshal([]byte(r.body), &got); err != nil || r.code != 200 {
			t.Fatalf("a count: %d %s", r.code, r.body)
		}
		return got.InputTokens
	}
	if a, b := count(), count(); a != 7 || b != 7 {
		t.Fatalf("counts %d and %d, want the vendor's 7 of each key", a, b)
	}
	if got := g.v.asked(); !slices.Equal(got, []string{"k1", "k2"}) {
		t.Fatalf("the counts asked %v", got)
	}
	count()
	if got := g.v.asked(); len(got) != 0 {
		t.Fatalf("a count with no window left asked %v", got)
	}
	g.clk.advance(6 * time.Hour)
	const embed = `{"model":"rw/text-embedding-3-small","input":"hi"}`
	for i, k := range []string{"k1", "k2"} {
		if r := ask("/v1/embeddings", embed); r.code != 200 {
			t.Fatalf("embedding %d: %d %s", i+1, r.code, r.body)
		}
		if got := g.v.asked(); !slices.Equal(got, []string{k}) {
			t.Fatalf("embedding %d asked %v, want %s", i+1, got, k)
		}
	}
	refused := func(what string, r rpmReply) {
		t.Helper()
		if r.code != 429 || r.header.Get("Retry-After") != "18001" || !strings.Contains(r.body, "1 requests in 5 hours is its limit") {
			t.Fatalf("%s: %d Retry-After %q %s, want a 429 for the window", what, r.code, r.header.Get("Retry-After"), r.body)
		}
		if got := g.v.asked(); len(got) != 0 {
			t.Fatalf("%s asked %v", what, got)
		}
	}
	refused("an embedding", ask("/v1/embeddings", embed))
	refused("an image", ask("/v1/images/generations", `{"model":"rw/m","prompt":"a bird"}`))
	refused("the vendor's own API", ask(NativePath+"rw/v1/moderations", `{"model":"m","input":"hi"}`))
	g.nobodyRests()
}

// restarted is g's magpie started again over what it kept, its windows'
// counts read from the file.
func (g *windowRig) restarted(path string) {
	g.Helper()
	flushWindows()
	g.s.rpms.letGo()
	windowsOut.mu.Lock()
	windowsOut.m = nil
	windowsOut.n.Store(0)
	windowsOut.mu.Unlock()
	g.s = New()
	g.s.rpms.keepAt(path)
	s := g.s
	gw := httptest.NewServer(lanGuard(s.Handler()))
	g.Cleanup(gw.Close)
	g.Cleanup(g.clk.release)
	g.Cleanup(s.rpms.letGo)
	g.gw = gw.URL
}

// A magpie updated in the middle of a window goes on counting it: what is
// kept has the key's id, not the key, and no request is sent over again.
func TestWindowCountsSurviveARestart(t *testing.T) {
	g := newWindowRig(t, 4, nil, "sk-first-secret", "sk-second-secret")
	path := windowsPath()
	g.s.rpms.keepAt(path)
	t.Cleanup(g.s.rpms.letGo)
	for i := range 3 {
		g.from("sk-first-secret", fmt.Sprint("turn ", i))
		g.clk.advance(time.Hour)
	}
	g.restarted(path)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "secret") || !strings.Contains(string(b), provider.KeyID("sk-first-secret")) {
		t.Fatalf("the file names the key by more or less than its id: %s", b)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatalf("the file is open to others: %v %v", fi.Mode(), err)
	}
	g.from("sk-first-secret", "the fourth")
	g.from("sk-second-secret", "the fifth")
	// its window used up is kept too, with its place after the other until
	// a quarter of it, one of four, is free
	g.restarted(path)
	g.from("sk-second-secret", "the sixth")
	// each counted at its own time still: the first is 5 hours old first
	g.clk.advance(2*time.Hour + 2*time.Second)
	g.from("sk-first-secret", "the seventh")
	g.from("sk-second-secret", "the eighth")
}

// Once the port was handed to another magpie the counts are its to write.
func TestWindowCountsLetGoAreWrittenNoMore(t *testing.T) {
	g := newWindowRig(t, 5, nil, "k1")
	path := windowsPath()
	g.s.rpms.keepAt(path)
	g.from("k1", "one")
	flushWindows()
	was, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	g.s.rpms.letGo()
	g.from("k1", "two")
	flushWindows()
	g.s.rpms.saveWindows() // its timer's
	if b, _ := os.ReadFile(path); string(b) != string(was) {
		t.Fatalf("written after the port was let go: %s, was %s", b, was)
	}
}

// Times no window can have are left out as the file is read: older than
// it, and ahead of now, the clock having been set back; so are windows
// past the limits.
func TestWindowFileTimesOutOfTheWindow(t *testing.T) {
	fresh(t)
	clk := holdMinute(t)
	now := clk.Now().Unix()
	path := windowsPath()
	five := 5 * int64(time.Hour/time.Second)
	b, _ := json.Marshal(map[string]savedWindow{
		"old":    {Requests: 2, Minutes: 300, From: now - 3*five, Sent: []int64{0, 60}},
		"part":   {Requests: 2, Minutes: 300, From: now - five - 60, Sent: []int64{0, 120, five * 9}},
		"future": {Requests: 2, Minutes: 300, From: now + 3600, Sent: []int64{0, 1}},
		"huge":   {Requests: 2, Minutes: provider.MaxWindowMinutes + 1, From: now - 60, Sent: []int64{0}},
		"none":   {Requests: 0, Minutes: 300, From: now - 60, Sent: []int64{0}},
	})
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	var l rpms
	l.keepAt(path)
	t.Cleanup(l.letGo)
	if len(l.m) != 1 || len(l.m["part"]) != 1 || !l.m["part"][0].Equal(time.Unix(now-five+60, 0)) {
		t.Fatalf("read %v, want one request, 4 hours 59 minutes old", l.m)
	}
}

// A file that can't be read is unknown, not empty: the counts start from
// none, the gateway serves, and the file is there still, put aside once
// there is something to write.
func TestWindowFileBroken(t *testing.T) {
	g := newWindowRig(t, 2, nil, "k1", "k2")
	path := windowsPath()
	if err := os.WriteFile(path, []byte(`{"rw#1": {"requ`), 0o600); err != nil {
		t.Fatal(err)
	}
	g.s.rpms.keepAt(path)
	t.Cleanup(g.s.rpms.letGo)
	flushWindows()
	if b, _ := os.ReadFile(path); string(b) != `{"rw#1": {"requ` {
		t.Fatalf("the broken file was written over with nothing counted: %s", b)
	}
	g.from("k1", "one")
	flushWindows()
	if b, err := os.ReadFile(path + ".bad"); err != nil || string(b) != `{"rw#1": {"requ` {
		t.Fatalf("the broken file isn't kept aside: %v %s", err, b)
	}
	saved, err := readWindows(path)
	if err != nil || len(saved) != 1 {
		t.Fatalf("written after it: %v %v", saved, err)
	}
}

// A conversation whose key has its window used up goes on with the next one
// at once and stays there by its cache, not going back and forth. Once the
// first has room again it goes back at a new turn where keys are tried in
// order, as after a rest, and stays where its session is kept.
func TestWindowConversationMovesOnce(t *testing.T) {
	for _, c := range []struct{ stays, kept, key, why string }{
		{"", "cache", "k1", "order"},
		{provider.AffinitySession, "session", "k2", "session"},
	} {
		t.Run("stays "+c.stays, func(t *testing.T) {
			g := newWindowRig(t, 2, func(p *provider.Provider) { p.Affinity = c.stays }, "k1", "k2")
			msgs := `{"role":"user","content":"hi"}`
			turn := func(want, why string) {
				t.Helper()
				code, body := postAs(t, g.s, "sess-w", `{"model":"rw/m","messages":[`+msgs+`]}`)
				if code != 200 || !strings.Contains(body, "from "+want) {
					t.Fatalf("%d %s, want %s", code, body, want)
				}
				if a := g.route().Affinity; a == nil || a.Why != why {
					t.Fatalf("affinity %+v, want %q", a, why)
				}
				msgs += `,{"role":"assistant","content":"from ` + want + `"},{"role":"user","content":"and then?"}`
			}
			turn("k1", "first")
			turn("k1", c.kept)
			turn("k2", "window")
			turn("k2", c.kept)
			g.clk.advance(5*time.Hour + 2*time.Second) // both have room, k1 all of it
			turn(c.key, c.why)
			turn(c.key, c.kept)
		})
	}
}

// With one key at once, a key whose window is used up gives its seat to the
// next in the list, as a resting one does, and has it again once it is back.
func TestWindowSeatGoesToTheReserve(t *testing.T) {
	g := newWindowRig(t, 2, func(p *provider.Provider) { p.MaxAccounts = new(int); *p.MaxAccounts = 1 }, "k1", "k2", "k3")
	msgs := `{"role":"user","content":"hi"}`
	turn := func(want, why string) {
		t.Helper()
		code, body := postAs(t, g.s, "sess-r", `{"model":"rw/m","messages":[`+msgs+`]}`)
		if code != 200 || !strings.Contains(body, "from "+want) {
			t.Fatalf("%d %s, want %s", code, body, want)
		}
		r := g.route()
		if r.Order[0].Reserve != 0 || r.Order[1].Reserve == 0 || r.Order[2].Reserve == 0 {
			t.Fatalf("%s answered, held back: %+v", want, r.Order)
		}
		if r.Affinity == nil || r.Affinity.Why != why {
			t.Fatalf("affinity %+v, want %q", r.Affinity, why)
		}
		msgs += `,{"role":"assistant","content":"from ` + want + `"},{"role":"user","content":"and then?"}`
	}
	turn("k1", "first")
	turn("k1", "cache")
	turn("k2", "window")
	turn("k2", "cache")
	g.clk.advance(5*time.Hour + 2*time.Second)
	turn("k1", "reserve")
	g.nobodyRests()
}

// A key back from a used up window takes its place again once a quarter of
// it is free, not one request at a time, a restart meanwhile or not.
func TestWindowBackAtAQuarter(t *testing.T) {
	g := newWindowRig(t, 8, nil, "k1", "k2")
	path := windowsPath()
	g.s.rpms.keepAt(path)
	t.Cleanup(g.s.rpms.letGo)
	for i := range 8 { // one each half hour
		g.from("k1", fmt.Sprint("turn ", i))
		g.clk.advance(30 * time.Minute)
	}
	g.from("k2", "with none free")
	g.clk.advance(time.Hour + 2*time.Second) // the first is 5 hours old
	if !g.s.rpms.free(meterWho(provider.Provider{ID: "rw", Key: "k1"}), reqLimits{window: 8, per: 5 * time.Hour}) {
		t.Fatal("k1 has no room 5 hours after its first")
	}
	g.from("k2", "with one of eight free")
	g.restarted(path)
	g.from("k2", "and after a restart")
	g.clk.advance(30 * time.Minute)
	g.from("k1", "with two")
}

// The window's arithmetic: rolling, on the wall clock; what a try makes on
// the way is counted and never held back.
func TestWindowRolls(t *testing.T) {
	shortMinute(t, time.Minute, 2*time.Minute)
	noRests()
	t.Cleanup(noRests)
	var l rpms
	t0 := time.Now().Round(0)
	lim := reqLimits{window: 3, per: 5 * time.Hour}
	at := func(d, longest time.Duration) (time.Duration, error) {
		got, err := l.reserve("x", lim, longest, t0.Add(d))
		return got.Sub(t0), err
	}
	for _, c := range []struct{ now, longest, want time.Duration }{
		{0, 2 * time.Minute, 0},
		{time.Hour, 2 * time.Minute, time.Hour},
		{2 * time.Hour, 0, 2 * time.Hour},
		{3 * time.Hour, 0, 3 * time.Hour},                              // a try's own, over the window
		{5*time.Hour + 59*time.Minute, 2 * time.Minute, 6 * time.Hour}, // room within the wait, once the second is out
	} {
		if got, err := at(c.now, c.longest); err != nil || got != c.want {
			t.Fatalf("at %s: %s %v, want %s", c.now, got, err, c.want)
		}
	}
	_, err := at(6*time.Hour, 2*time.Minute)
	var e *errRPM
	if !errors.As(err, &e) || e.per != 5*time.Hour || e.limit != 3 || e.after != time.Hour {
		t.Fatalf("with the window full: %v, want to go an hour on", err)
	}
}

func TestSpanSaid(t *testing.T) {
	for d, want := range map[time.Duration]string{
		time.Millisecond:                 "1 second",
		45 * time.Second:                 "45 seconds",
		2*time.Minute + time.Second:      "3 minutes",
		time.Hour:                        "1 hour",
		3*time.Hour + 11*time.Minute + 1: "3 hours 12 minutes",
		24 * time.Hour:                   "1 day",
		53 * time.Hour:                   "2 days 5 hours",
		7 * 24 * time.Hour:               "7 days",
	} {
		if got := spanSaid(d); got != want {
			t.Errorf("%s: %q, want %q", d, got, want)
		}
	}
}
