package gateway

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// missdeerme on X: another model chosen for a routing group did nothing
// for the conversation that was open, which stayed on the old one by its
// cache until every model but the wanted one was deleted. An edit that
// puts a member ahead of the one a conversation is on counts at its next
// turn, as a change of the group's routing does (#6708); one that changes
// nothing ahead of it keeps its cache, and Stays: Session or Strict keep it
// where it is.
func TestEditedMembersTakeTheConversationAtItsNextTurn(t *testing.T) {
	const pa, pb, pc = "pa/m1", "pb/m1", "pc/m1"
	set := func(ms ...string) func(*provider.Group) {
		return func(g *provider.Group) { g.Members = ms }
	}
	for _, c := range []struct {
		name string
		g    provider.Group
		edit func(*provider.Group)
		want string
	}{
		{"in order, another moved first", provider.Group{Members: []string{pa, pb}, Routing: provider.Ordered}, set(pb, pa), "a a b b"},
		{"in order, the first replaced", provider.Group{Members: []string{pa, pb}, Routing: provider.Ordered}, set(pc, pb), "a a c c"},
		{"in order, one added first", provider.Group{Members: []string{pa, pb}, Routing: provider.Ordered}, set(pc, pa, pb), "a a c c"},
		{"smart, another moved first", provider.Group{Members: []string{pa, pb}}, set(pb, pa), "a a b b"},
		{"smart, one added first", provider.Group{Members: []string{pa, pb}}, set(pc, pa, pb), "a a c c"},
		{"smart, its own replaced", provider.Group{Members: []string{pa, pb}}, set(pc, pb), "a a c c"},
		{"smart, one switched on ahead", provider.Group{Members: []string{pa, pb}, Off: []string{pa}}, func(g *provider.Group) { g.Off = nil }, "b b a a"},
		{"another picked", provider.Group{Members: []string{pa, pb}, Routing: provider.Manual, Pick: pa}, func(g *provider.Group) { g.Pick = pb }, "a a b b"},

		{"smart, one added last", provider.Group{Members: []string{pa, pb}}, set(pa, pb, pc), "a a a a"},
		{"smart, one after it replaced", provider.Group{Members: []string{pa, pb}}, set(pa, pc), "a a a a"},
		{"smart, renamed with a note", provider.Group{Members: []string{pa, pb}}, func(g *provider.Group) { g.Name, g.Note = "Other", "work" }, "a a a a"},
		{"smart, an off one ahead taken out", provider.Group{Members: []string{pa, pb}, Off: []string{pa}}, func(g *provider.Group) { g.Members, g.Off = []string{pb}, nil }, "b b b b"},
		{"session keeps it", provider.Group{Members: []string{pa, pb}, Affinity: provider.AffinitySession}, set(pb, pa), "a a a a"},
		{"strict keeps it", provider.Group{Members: []string{pa, pb}, Affinity: provider.AffinityStrict}, set(pb, pa), "a a a a"},
	} {
		t.Run(c.name, func(t *testing.T) {
			talk := talkOn(t)
			c.g.ID, c.g.Name = "ed", "ED"
			saveG(t, c.g)
			talk.turn(t, "group/ed")
			talk.turn(t, "group/ed")
			c.edit(&c.g)
			saveG(t, c.g)
			talk.turn(t, "group/ed")
			talk.turn(t, "group/ed")
			talk.want(t, c.want)
		})
	}

	// a member pinned first on the Routing page goes first until the user
	// puts another there in the group itself: the newest one holds
	for _, c := range []struct {
		name string
		edit func(*provider.Group)
		want string
	}{
		{"pinned, then another put first", set(pb, pa, pc), "a a b b"},
		{"pinned, then the order behind it changed", set(pa, pc, pb), "a a a a"},
		{"pinned, then its own taken out", set(pb, pc), "a a b b"},
	} {
		t.Run(c.name, func(t *testing.T) {
			talk := talkOn(t)
			g := provider.Group{ID: "ed", Name: "ED", Members: []string{pa, pb, pc}, Routing: provider.Ordered}
			saveG(t, g)
			if err := provider.FirstInGroup("ed", provider.FirstMemberPrefix+pa); err != nil {
				t.Fatal(err)
			}
			talk.turn(t, "group/ed")
			talk.turn(t, "group/ed")
			c.edit(&g)
			saveG(t, g)
			talk.turn(t, "group/ed")
			talk.turn(t, "group/ed")
			talk.want(t, c.want)
		})
	}

	// the edit is kept with the group and the turn's time with the
	// conversation, so a restart of magpie in between loses neither
	t.Run("after a restart", func(t *testing.T) {
		talk := talkOn(t)
		g := provider.Group{ID: "ed", Name: "ED", Members: []string{pa, pb}}
		saveG(t, g)
		talk.turn(t, "group/ed")
		talk.turn(t, "group/ed")
		g.Members = []string{pb, pa}
		saveG(t, g)
		talk.restart(t)
		talk.turn(t, "group/ed")
		talk.turn(t, "group/ed")
		talk.want(t, "a a b b")
	})

	t.Run("kept after a restart unedited", func(t *testing.T) {
		talk := talkOn(t)
		saveG(t, provider.Group{ID: "ed", Name: "ED", Members: []string{pa, pb}})
		talk.turn(t, "group/ed")
		talk.restart(t)
		talk.turn(t, "group/ed")
		talk.want(t, "a a")
	})

	// a turn is never split between two models: the edit waits for the
	// next, however many requests of the old turn come after it
	t.Run("in the middle of a turn", func(t *testing.T) {
		talk := talkOn(t)
		g := provider.Group{ID: "ed", Name: "ED", Members: []string{pa, pb}}
		saveG(t, g)
		talk.turn(t, "group/ed")
		talk.turn(t, "group/ed")
		g.Members = []string{pb, pa}
		saveG(t, g)
		talk.tool(t, "group/ed")
		talk.tool(t, "group/ed")
		talk.turn(t, "group/ed")
		talk.turn(t, "group/ed")
		talk.want(t, "a a a a b b")
	})

	// a turn cut short is over: what the user says next, sent in one
	// message with the tool's result, goes by the edit
	for _, c := range []struct{ name, beside string }{
		{"stopped with Esc", `{"type":"text","text":"[Request interrupted by user for tool use]"},{"type":"text","text":"go on"}`},
		{"broken off by a restart", `{"type":"text","text":"continue"}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			talk := talkOn(t)
			g := provider.Group{ID: "ed", Name: "ED", Members: []string{pa, pb}, Routing: provider.Ordered}
			saveG(t, g)
			talk.turn(t, "group/ed")
			talk.tool(t, "group/ed")
			g.Members = []string{pb, pa}
			saveG(t, g)
			talk.restart(t)
			talk.tool(t, "group/ed", c.beside)
			talk.tool(t, "group/ed")
			talk.want(t, "a a b b")
		})
	}

	// the first member rests: the conversation is answered by the next one
	// and goes to the first at the turn it is back
	t.Run("in order, the new first one rests", func(t *testing.T) {
		talk := talkOn(t)
		g := provider.Group{ID: "ed", Name: "ED", Members: []string{pa, pb}, Routing: provider.Ordered}
		saveG(t, g)
		talk.turn(t, "group/ed")
		g.Members = []string{pc, pa, pb}
		saveG(t, g)
		talk.up.refuse("c")
		talk.turn(t, "group/ed")
		talk.turn(t, "group/ed")
		talk.up.refuse("")
		restingUntil.Lock()
		restingUntil.m = map[string]time.Time{}
		restingUntil.Unlock()
		talk.turn(t, "group/ed")
		talk.want(t, "a a a c")
	})

	for _, c := range []struct {
		name string
		edit func(in, out *provider.Group)
		want string
	}{
		{"a group in it, reordered", func(in, _ *provider.Group) { in.Members = []string{pb, pa} }, "a a b b"},
		{"a group in it, one added last", func(in, _ *provider.Group) { in.Members = append(in.Members, pc) }, "a a a a"},
		{"a group in it, one put ahead of it", func(_, out *provider.Group) { out.Members = []string{pc, "group/in"} }, "a a c c"},
	} {
		t.Run(c.name, func(t *testing.T) {
			talk := talkOn(t)
			in := provider.Group{ID: "in", Name: "In", Members: []string{pa, pb}}
			out := provider.Group{ID: "ed", Name: "ED", Members: []string{"group/in"}}
			saveG(t, in)
			saveG(t, out)
			talk.turn(t, "group/ed")
			talk.turn(t, "group/ed")
			c.edit(&in, &out)
			saveG(t, in)
			saveG(t, out)
			talk.turn(t, "group/ed")
			talk.turn(t, "group/ed")
			talk.want(t, c.want)
		})
	}

	// a group magpie found by itself is stored by its first edit, which
	// counts as any other does
	t.Run("a found group's first edit", func(t *testing.T) {
		talk := talkOn(t)
		i := slices.IndexFunc(provider.Groups(), func(g provider.Group) bool { return g.Auto })
		if i < 0 {
			t.Fatalf("no group found: %v", provider.Groups())
		}
		g := provider.Groups()[i]
		if len(g.Members) != 3 || g.Members[0] != pa {
			t.Fatalf("found group: %v", g.Members)
		}
		talk.turn(t, provider.GroupPrefix+g.ID)
		talk.turn(t, provider.GroupPrefix+g.ID)
		g.Members = []string{pb, pa, pc}
		g.Auto = false
		saveG(t, g)
		talk.turn(t, provider.GroupPrefix+g.ID)
		talk.turn(t, provider.GroupPrefix+g.ID)
		talk.want(t, "a a b b")
	})
}

// #6718: a provider's own accounts routed another way take the
// conversation at its next turn too, by the way chosen now; a save that
// leaves the routing as it was doesn't.
func TestReroutedAccountsTakeTheConversationAtItsNextTurn(t *testing.T) {
	for _, c := range []struct {
		name string
		edit func(*provider.Provider)
		want string
	}{
		{"rerouted", func(p *provider.Provider) { p.Routing = provider.LeastUsed }, "a a b b"},
		{"renamed keeps its cache", func(p *provider.Provider) { p.Name = "Two" }, "a a a a"},
	} {
		t.Run(c.name, func(t *testing.T) {
			talk := talkOn(t)
			p := provider.Provider{ID: "two", Name: "2", Key: "a", Keys: []provider.KeyAccount{{Key: "b"}}, Models: []string{"m1"},
				Routing: provider.Ordered, Anthropic: talk.url + "/v1"}
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			talk.turn(t, "two/m1")
			talk.turn(t, "two/m1")
			c.edit(&p)
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			talk.turn(t, "two/m1")
			talk.turn(t, "two/m1")
			talk.want(t, c.want)
		})
	}
}

func saveG(t *testing.T, g provider.Group) {
	t.Helper()
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
}

// talk is one Claude Code conversation with a gateway in front of three
// providers, pa, pb and pc, each of one model and answering as itself.
type talk struct {
	s    *Server
	up   *talkUp
	url  string
	conv string
	got  []string
	n    int
}

func talkOn(t *testing.T) *talk {
	t.Helper()
	fresh(t)
	up := &talkUp{cacheWriter: cacheWriter{wrote: 2800}}
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	for _, k := range []string{"a", "b", "c"} {
		if err := provider.Save(provider.Provider{ID: "p" + k, Name: "P" + strings.ToUpper(k), Key: k, Models: []string{"m1"}, Anthropic: srv.URL + "/v1"}); err != nil {
			t.Fatal(err)
		}
	}
	forgetRouting()
	k := &talk{s: New(), up: up, url: srv.URL}
	t.Cleanup(func() { k.s.subscription.abortAll() })
	return k
}

// turn is the user saying the next thing, tool the agent going on with
// the turn it is in, beside what else is in the message of its result.
func (k *talk) turn(t *testing.T, model string) {
	t.Helper()
	k.ask(t, model, `{"role":"user","content":"and more"}`, `{"role":"assistant","content":"done"}`)
}

func (k *talk) tool(t *testing.T, model string, beside ...string) {
	t.Helper()
	id := fmt.Sprintf("toolu_%d", k.n)
	parts := append([]string{`{"type":"tool_result","tool_use_id":"` + id + `","content":"ok"}`}, beside...)
	k.ask(t, model, `{"role":"user","content":[`+strings.Join(parts, ",")+`]}`,
		`{"role":"assistant","content":[{"type":"tool_use","id":"`+id+`","name":"Bash","input":{"command":"ls"}}]}`)
}

func (k *talk) ask(t *testing.T, model, says, answered string) {
	t.Helper()
	if k.conv != "" {
		k.conv += "," + answered + ","
	}
	k.conv += says
	k.n++
	body := `{"model":"` + model + `","max_tokens":100,"tools":[{"name":"Bash","input_schema":{"type":"object"}}],"messages":[` + k.conv + `]}`
	r := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
	r.Header.Set("x-claude-code-session-id", "s-talk")
	rec := httptest.NewRecorder()
	k.s.Handler().ServeHTTP(rec, r)
	if rec.Code != 200 {
		t.Fatalf("request %d: %d %s", k.n, rec.Code, rec.Body)
	}
	for _, who := range []string{"a", "b", "c"} {
		if strings.Contains(rec.Body.String(), "from "+who+`"`) {
			k.got = append(k.got, who)
			return
		}
	}
	t.Fatalf("request %d answered by nobody known: %s", k.n, rec.Body)
}

func (k *talk) want(t *testing.T, want string) {
	t.Helper()
	if got := strings.Join(k.got, " "); got != want {
		t.Fatalf("answered by %s, want %s", got, want)
	}
}

// restart is magpie quitting and starting again: what it holds in memory
// is gone, what it wrote is read back.
func (k *talk) restart(t *testing.T) {
	t.Helper()
	k.s.subscription.abortAll()
	flushSticks()
	sticks.Lock()
	sticks.m, sticks.from, sticks.mod = map[string]stick{}, "", time.Time{}
	sticks.Unlock()
	forgetRouting()
	k.s = New()
}

// talkUp is cacheWriter, but for the key it is told to refuse for now.
type talkUp struct {
	cacheWriter
	no string
}

func (u *talkUp) refuse(key string) { u.mu.Lock(); u.no = key; u.mu.Unlock() }

func (u *talkUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	u.mu.Lock()
	no := u.no
	u.mu.Unlock()
	if key := r.Header.Get("x-api-key"); no != "" && (key == no || r.Header.Get("Authorization") == "Bearer "+no) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("retry-after", "600")
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, `{"type":"error","error":{"type":"rate_limit_error","message":"slow down"}}`)
		return
	}
	u.cacheWriter.ServeHTTP(w, r)
}
