package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// loopRig is this process playing one magpie of several, its Self
// named, with its own provider "own" serving m1 and a Remote magpie
// "rem" whose list is peerList. What the vendor and the peer were sent
// is kept.
type loopRig struct {
	t   *testing.T
	srv *httptest.Server
	rem string

	mu       sync.Mutex
	vendor   int      // requests the vendor answered
	leaked   []string // a SelvesHeader the vendor was sent
	peerAsks []string // the SelvesHeader of each request the peer got
	peerList []string // the SelvesHeader of each list the peer was asked
	peerCode int      // what the peer answers a request
}

func newLoopRig(t *testing.T, self, peerList string, groups ...provider.Group) *loopRig {
	t.Helper()
	t.Cleanup(catalog.SetSelfForTest(self))
	g := &loopRig{t: t, peerCode: http.StatusOK}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		if r.Method == http.MethodPost {
			g.vendor++
		}
		if v := r.Header.Get(provider.SelvesHeader); v != "" {
			g.leaked = append(g.leaked, v)
		}
		g.mu.Unlock()
		if r.Method == http.MethodGet {
			io.WriteString(w, `{"object":"list","data":[]}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"own"}}]}`)
	}))
	t.Cleanup(up.Close)
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		g.mu.Lock()
		defer g.mu.Unlock()
		if r.Method == http.MethodGet {
			g.peerList = append(g.peerList, r.Header.Get(provider.SelvesHeader))
			io.WriteString(w, peerList)
			return
		}
		g.peerAsks = append(g.peerAsks, r.Header.Get(provider.SelvesHeader))
		if g.peerCode != http.StatusOK {
			w.WriteHeader(g.peerCode)
			io.WriteString(w, `{"error":{"message":"`+cameBackError+`"}}`)
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"peer"}}]}`)
	}))
	t.Cleanup(peer.Close)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "own", Name: "Own", Key: "k", Models: []string{"m1"}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("own", up.URL+"/v1", []catalog.Model{{ID: "m1"}}); err != nil {
		t.Fatal(err)
	}
	id, err := provider.Add(provider.Provider{ID: "rem", Name: "Rem", Preset: provider.RemoteMagpiePreset, Chat: strings.TrimPrefix(peer.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	g.rem = id
	rem, _ := provider.Find(id)
	if _, err := rem.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, gr := range groups {
		for i, m := range gr.Members {
			gr.Members[i] = strings.Replace(m, "rem/", id+"/", 1)
		}
		if err := provider.SaveGroup(gr); err != nil {
			t.Fatal(err)
		}
	}
	g.srv = httptest.NewServer(New().Handler())
	t.Cleanup(g.srv.Close)
	return g
}

// ask sends a chat request for model, as ua, with the SelvesHeader
// selves when it isn't "", and says the status and the reply's text.
func (g *loopRig) ask(model, ua, selves string) (int, string) {
	g.t.Helper()
	req, _ := http.NewRequest(http.MethodPost, g.srv.URL+"/v1/chat/completions", strings.NewReader(`{"model":"`+model+`","messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", ua)
	if selves != "" {
		req.Header.Set(provider.SelvesHeader, selves)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		g.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	json.Unmarshal(b, &out)
	if len(out.Choices) > 0 {
		return resp.StatusCode, out.Choices[0].Message.Content
	}
	return resp.StatusCode, string(b)
}

// listed is the ids of this magpie's model list as a magpie asks for it,
// that magpie named by selves when it isn't "".
func (g *loopRig) listed(selves string) map[string]bool {
	g.t.Helper()
	req, _ := http.NewRequest(http.MethodGet, g.srv.URL+"/v1/models", nil)
	req.Header.Set("User-Agent", "magpie")
	req.Header.Set(provider.DrawersHeader, "1")
	if selves != "" {
		req.Header.Set(provider.SelvesHeader, selves)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		g.t.Fatal(err)
	}
	defer resp.Body.Close()
	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		g.t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, m := range list.Data {
		ids[m.ID] = true
	}
	return ids
}

func (g *loopRig) counts() (vendor, peer int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.vendor, len(g.peerAsks)
}

// Two magpies, A and B, each the other's Remote magpie, each with a
// model m1 (@eachg0 on X): B's group of m1 has A's m1 in it, through B's
// Remote magpie for A. A request A passed on to B's group was sent back
// to A, the way it came. Here this process is B, and its remote is A.
func TestRemoteMagpieGroupNotBackToAsker(t *testing.T) {
	g := newLoopRig(t, "B", `{"object":"list","data":[{"id":"up/m1","object":"model","magpie_via":["A"]}]}`,
		provider.Group{ID: "x", Name: "X", Routing: provider.Ordered, Members: []string{"rem/up/m1", "own/m1"}},
		provider.Group{ID: "back", Name: "Back", Routing: provider.Ordered, Members: []string{"rem/up/m1"}},
	)
	if code, text := g.ask("group/x", "magpie/test", "A"); code != http.StatusOK || text != "own" {
		t.Fatalf("A's request to B's group/x: %d %q; want 200 from B's own m1", code, text)
	}
	if _, peer := g.counts(); peer != 0 {
		t.Errorf("A's request to B's group was passed back to A %d times", peer)
	}
	// an agent's own request on B goes to A first (the group's order),
	// telling A it came through B
	if code, text := g.ask("group/x", "curl/8", ""); code != http.StatusOK || text != "peer" {
		t.Fatalf("an agent's request on B: %d %q; want 200 from A", code, text)
	}
	// a request through Z first goes on naming both
	g.ask("rem/up/m1", "magpie/test", "Z")
	g.mu.Lock()
	asks := append([]string(nil), g.peerAsks...)
	lists := append([]string(nil), g.peerList...)
	g.mu.Unlock()
	if len(asks) != 2 || asks[0] != "B" || asks[1] != "Z,B" {
		t.Errorf("A was told the request came through %q; want [B Z,B]", asks)
	}
	if len(lists) == 0 || lists[0] != "B" {
		t.Errorf("A's list was asked as %q; want B named", lists)
	}
	// a group every member of which goes back to A has nothing for it
	if code, _ := g.ask("group/back", "magpie/test", "A"); code != http.StatusLoopDetected {
		t.Errorf("A's request to a group of A's own model alone: %d, want 508", code)
	}
	// B's list to A leaves out what goes back to A; to another, not
	for _, c := range []struct {
		asker string
		want  map[string]bool
	}{
		{"A", map[string]bool{"group/x": true, "group/back": false, g.rem + "/up/m1": false, "own/m1": true}},
		{"Z", map[string]bool{"group/x": true, "group/back": true, g.rem + "/up/m1": true, "own/m1": true}},
		{"", map[string]bool{"group/x": true, "group/back": true, g.rem + "/up/m1": true, "own/m1": true}},
	} {
		got := g.listed(c.asker)
		for id, want := range c.want {
			if got[id] != want {
				t.Errorf("B's list for %q: %s listed %v, want %v", c.asker, id, got[id], want)
			}
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.leaked) > 0 {
		t.Errorf("the vendor was sent %s: %q", provider.SelvesHeader, g.leaked)
	}
}

// A request that comes back to a magpie it was passed on through is
// answered 508, the vendor not asked, even where that magpie's list came
// from a magpie too old to name its way, or this one restarted since
// (its old name is no longer Self). The one that passed it on takes the
// 508 as that way closed, rests nobody, and asks its next.
func TestRemoteMagpieCameBackAnswered508(t *testing.T) {
	g := newLoopRig(t, "B", `{"object":"list","data":[{"id":"up/m1","object":"model"}]}`,
		provider.Group{ID: "x", Name: "X", Routing: provider.Ordered, Members: []string{"rem/up/m1", "own/m1"}},
	)
	for _, c := range []struct {
		selves string
		want   int
	}{
		{"B,A", http.StatusLoopDetected},   // B passed it to A, A back to B
		{"A,B,C", http.StatusLoopDetected}, // round three
		{"A,C,A", http.StatusLoopDetected}, // A twice: A restarted, or B did
		{"A", http.StatusOK},
		{"A,B", http.StatusOK}, // B's Remote magpie is B itself: asked once
	} {
		before, _ := g.counts()
		code, _ := g.ask("own/m1", "magpie/test", c.selves)
		if code != c.want {
			t.Errorf("a request that came through %s: %d, want %d", c.selves, code, c.want)
		}
		if after, _ := g.counts(); c.want != http.StatusOK && after != before {
			t.Errorf("the vendor was asked a request that came back (%s)", c.selves)
		}
	}
	// only a magpie's header is read: an agent can't stop its own request
	if code, _ := g.ask("own/m1", "curl/8", "B,A"); code != http.StatusOK {
		t.Errorf("an agent's request with %s of its own: %d, want 200", provider.SelvesHeader, code)
	}

	// A, its list from a magpie from before, answers 508: B asks its own
	// m1, and A isn't rested for it
	g.mu.Lock()
	g.peerCode = http.StatusLoopDetected
	g.mu.Unlock()
	for i := range 2 {
		if code, text := g.ask("group/x", "curl/8", ""); code != http.StatusOK || text != "own" {
			t.Fatalf("try %d: a request A answered 508: %d %q; want 200 from B's own m1", i, code, text)
		}
	}
	if _, peer := g.counts(); peer != 2 {
		t.Errorf("A was asked %d of 2 requests; a 508 rested it", peer)
	}
}

// Three magpies in a ring, A → B → C → A: C's Remote magpie is B, whose
// list has B's own m1 and A's (through B's Remote magpie for A). A
// request from A through B reaches C's group, which holds both: neither
// goes back, and C's own answers.
func TestRemoteMagpieRingOfThreeNotBack(t *testing.T) {
	g := newLoopRig(t, "C", `{"object":"list","data":[
	  {"id":"up/m1","object":"model","magpie_via":["B"]},
	  {"id":"ra/up/m1","object":"model","magpie_via":["A","B"]}]}`,
		provider.Group{ID: "x", Name: "X", Routing: provider.Ordered, Members: []string{"rem/ra/up/m1", "rem/up/m1", "own/m1"}},
	)
	if code, text := g.ask("group/x", "magpie/test", "A,B"); code != http.StatusOK || text != "own" {
		t.Fatalf("A's request through B to C's group: %d %q; want 200 from C's own m1", code, text)
	}
	if _, peer := g.counts(); peer != 0 {
		t.Errorf("C passed a request from A through B back to B %d times", peer)
	}
	// from elsewhere, B is asked as before
	if code, text := g.ask("group/x", "magpie/test", "D"); code != http.StatusOK || text != "peer" {
		t.Errorf("D's request to C's group: %d %q; want 200 from B", code, text)
	}
	// C's list for A leaves out B's way back to A, keeps B's own
	got := g.listed("A")
	if got[g.rem+"/ra/up/m1"] || !got[g.rem+"/up/m1"] || !got["group/x"] {
		t.Errorf("C's list for A: %v; want %s/up/m1 and group/x, not %s/ra/up/m1", got, g.rem, g.rem)
	}
}
