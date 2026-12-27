package gateway

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// setupBench is a magpie shared with another computer, its providers' fakes
// saying which of them was asked for which model.
type setupBench struct {
	h     http.Handler
	mu    sync.Mutex
	asked []string // "provider model", since the last ask
}

func newSetupBench(t *testing.T) *setupBench {
	t.Helper()
	fresh(t)
	return setupBenchHere(t)
}

// setupBenchHere is newSetupBench over the providers the test has saved.
func setupBenchHere(t *testing.T) *setupBench {
	t.Helper()
	t.Setenv("MAGPIE_ADDR", "")
	budget.Forget()
	was := StandIn
	t.Cleanup(func() { StandIn = was })
	StandIn = nil
	// as the agents package names these User-Agents, which isn't in this
	// test's binary
	agents := usage.PluginAgents
	t.Cleanup(func() { usage.PluginAgents = agents })
	usage.PluginAgents = func() []usage.Known {
		return []usage.Known{
			{ID: "claude", Name: "Claude Code", Names: []string{"claude"}, UA: []string{"claude-cli", "claude-code"}},
			{ID: "codex", Name: "Codex", Names: []string{"codex"}, UA: []string{"codex"}},
		}
	}
	return &setupBench{h: lanGuard(New().Handler())}
}

func (b *setupBench) provider(t *testing.T, id string, models ...string) {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		b.mu.Lock()
		b.asked = append(b.asked, id+" "+body.Model)
		b.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "upstream-secret", Chat: up.URL + "/v1", Models: models}); err != nil {
		t.Fatal(err)
	}
}

// from sends a request from another computer with the key.
func (b *setupBench) from(secret, method, path, ua, body string) *httptest.ResponseRecorder {
	b.mu.Lock()
	b.asked = nil
	b.mu.Unlock()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = "192.0.2.9:5000"
	r.Header.Set("Authorization", "Bearer "+secret)
	r.Header.Set("Content-Type", "application/json")
	if ua != "" {
		r.Header.Set("User-Agent", ua)
	}
	w := httptest.NewRecorder()
	b.h.ServeHTTP(w, r)
	return w
}

// ask asks for the model as the setup's client does, and gives the status
// and "provider model" of who answered.
func (b *setupBench) ask(secret, client, model string) (int, string, string) {
	q, _ := json.Marshal(model)
	var w *httptest.ResponseRecorder
	switch client {
	case "claude":
		w = b.from(secret, "POST", "/v1/messages", "claude-cli/2.1.310 (external, cli)", `{"model":`+string(q)+`,"max_tokens":64,"messages":[{"role":"user","content":"Say hi"}]}`)
	case "codex":
		w = b.from(secret, "POST", "/v1/responses", "codex_cli_rs/0.169.0 (Mac OS 26.2.0; arm64)", `{"model":`+string(q)+`,"input":"Say hi"}`)
	default:
		w = b.from(secret, "POST", "/v1/chat/completions", "curl/8.7.1", `{"model":`+string(q)+`,"messages":[{"role":"user","content":"Say hi"}]}`)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return w.Code, strings.Join(b.asked, ", "), w.Body.String()
}

type setupPage struct {
	Models []keyPageChoice   `json:"models"`
	Tiers  map[string]string `json:"tiers"`
}

func (b *setupBench) page(t *testing.T, secret string) setupPage {
	t.Helper()
	w := b.from(secret, "GET", keyPageData, "", "")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var p setupPage
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// written is the name the page's setup for client writes for the model.
func (p setupPage) written(client, id string) string {
	for _, m := range p.Models {
		if m.ID != id {
			continue
		}
		return cmp.Or(map[string]string{"claude": m.Claude, "codex": m.Codex, "curl": m.Plain}[client], m.ID)
	}
	return "not listed"
}

var setupClients = []string{"claude", "codex", "curl"}

// answered checks that every name the page writes, for every model it lists
// and in every client's setup, is answered to this key by that model.
func (b *setupBench) answered(t *testing.T, secret string, p setupPage, modelOf func(id string) string) {
	t.Helper()
	for _, m := range p.Models {
		for _, client := range setupClients {
			name := p.written(client, m.ID)
			code, by, body := b.ask(secret, client, name)
			if _, model, _ := strings.Cut(by, " "); code != 200 || model != modelOf(m.ID) {
				t.Errorf("%s's setup for %s writes %q: %d by %q, want %s: %s", client, m.ID, name, code, by, modelOf(m.ID), body)
			}
		}
	}
}

// theirModel is the provider's own model of a listed "provider/model" or of
// the group found for it.
func theirModel(id string) string {
	_, m, _ := strings.Cut(id, "/")
	return m
}

func (b *setupBench) wantWritten(t *testing.T, p setupPage, id, want string) {
	t.Helper()
	for _, client := range setupClients {
		if got := p.written(client, id); got != want {
			t.Errorf("%s's setup for %s writes %q, want %q (all %+v)", client, id, got, want, p.Models)
		}
	}
}

// A setup copied from the key page goes on answering once the admin puts
// another provider in the place of the one that served its model: it names
// the model by its plain name. The provider's own "company/…" is a choice,
// and never another provider's.
func TestKeyPageSetupOutlivesItsProvider(t *testing.T) {
	for name, gone := range map[string]func() error{
		"switched off": func() error { return provider.SetOff("company", true) },
		"removed":      func() error { return provider.Delete("company") },
	} {
		t.Run(name, func(t *testing.T) {
			b := newSetupBench(t)
			b.provider(t, "company", "claude-sonnet-5", "gpt-6")
			_, secrets := newCaller(t, "Alice")
			p := b.page(t, secrets[0])
			b.wantWritten(t, p, "company/claude-sonnet-5", "claude-sonnet-5")
			b.wantWritten(t, p, "company/gpt-6", "gpt-6")
			if p.Tiers["sonnet"] != "claude-sonnet-5" {
				t.Errorf("tiers %v, want sonnet claude-sonnet-5", p.Tiers)
			}
			b.answered(t, secrets[0], p, theirModel)

			if err := gone(); err != nil {
				t.Fatal(err)
			}
			b.provider(t, "newplan", "claude-sonnet-5", "gpt-6")
			for _, client := range setupClients {
				for _, model := range []string{"claude-sonnet-5", "gpt-6"} {
					if code, by, body := b.ask(secrets[0], client, model); code != 200 || by != "newplan "+model {
						t.Errorf("%s copied %q before: %d by %q, want newplan: %s", client, model, code, by, body)
					}
					if code, by, _ := b.ask(secrets[0], client, "company/"+model); code != 404 || by != "" {
						t.Errorf("%s asking company/%s: %d by %q, want 404 by none", client, model, code, by)
					}
				}
			}
			b.wantWritten(t, b.page(t, secrets[0]), "newplan/claude-sonnet-5", "claude-sonnet-5")
		})
	}
}

// Two providers of one model: its first row's setup names the model alone,
// which either may serve; picking the other's row is choosing that provider.
func TestKeyPageSetupTwoProviders(t *testing.T) {
	b := newSetupBench(t)
	b.provider(t, "company", "claude-sonnet-5")
	b.provider(t, "newplan", "claude-sonnet-5")
	_, secrets := newCaller(t, "Alice")
	p := b.page(t, secrets[0])
	b.wantWritten(t, p, "company/claude-sonnet-5", "claude-sonnet-5")
	b.wantWritten(t, p, "newplan/claude-sonnet-5", "newplan/claude-sonnet-5")
	b.answered(t, secrets[0], p, func(string) string { return "claude-sonnet-5" })
	for _, client := range setupClients {
		if code, by, _ := b.ask(secrets[0], client, p.written(client, "newplan/claude-sonnet-5")); code != 200 || by != "newplan claude-sonnet-5" {
			t.Errorf("%s on newplan's row: %d by %q, want newplan", client, code, by)
		}
	}

	// with found groups off some agents are refused such a name (OffSpread)
	if err := provider.SetAutoGroups(false); err != nil {
		t.Fatal(err)
	}
	p = b.page(t, secrets[0])
	b.wantWritten(t, p, "company/claude-sonnet-5", "company/claude-sonnet-5")
	b.answered(t, secrets[0], p, theirModel)
}

// The page's order isn't the gateway's: where a request for the model's
// name goes to another provider first than the row's, the row keeps the
// provider it shows.
func TestKeyPageSetupAnotherProviderFirst(t *testing.T) {
	const listed, second = "company/claude-sonnet-5", "newplan/claude-sonnet-5"
	b := newSetupBench(t)
	b.provider(t, "company", "claude-sonnet-5")
	b.provider(t, "newplan", "claude-sonnet-5")
	keys, secrets := newCaller(t, "Alice", "Bob")
	first := func(t *testing.T, secret, provider string) {
		t.Helper()
		p := b.page(t, secret)
		at := map[string]int{}
		for i, m := range p.Models {
			at[m.ID] = i + 1
		}
		if at[listed] == 0 || at[second] == 0 || at[listed] > at[second] {
			t.Fatalf("the page lists %+v, want %s before %s", p.Models, listed, second)
		}
		for _, client := range setupClients {
			if code, by, body := b.ask(secret, client, "claude-sonnet-5"); code != 200 || by != provider+" claude-sonnet-5" {
				t.Fatalf("%s asking the plain name: %d by %q, want %s first: %s", client, code, by, provider, body)
			}
		}
		want := listed
		if provider == "company" {
			want = "claude-sonnet-5"
		}
		b.wantWritten(t, p, listed, want)
		b.wantWritten(t, p, second, second)
		if p.Tiers["sonnet"] != want {
			t.Errorf("tiers %v, want sonnet %s", p.Tiers, want)
		}
		for id, by := range map[string]string{listed: "company", second: "newplan"} {
			for _, client := range setupClients {
				if code, got, _ := b.ask(secret, client, p.written(client, id)); code != 200 || got != by+" claude-sonnet-5" {
					t.Errorf("%s's setup for %s: %d by %q, want %s", client, id, code, got, by)
				}
			}
		}
	}
	first(t, secrets[0], "company")

	g, _, ok := provider.FindGroup("group/auto-claude-sonnet-5")
	if !ok {
		t.Fatal("no group found for claude-sonnet-5")
	}
	g.Members, g.Routing = []string{second, listed}, provider.Ordered
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	first(t, secrets[0], "newplan")

	// first in the group's own order, but kept for its rules: an ordinary
	// request goes past it
	g.Members, g.RuleOnly = []string{listed, second}, []string{listed}
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	first(t, secrets[0], "newplan")
	g.RuleOnly = nil
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	first(t, secrets[0], "company")

	// a key held to the listed provider's alone goes there whatever the order
	g.Members = []string{second, listed}
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	if _, err := access.Update("models-key", access.Change{Key: keys[1].ID, Models: []string{listed}}); err != nil {
		t.Fatal(err)
	}
	p := b.page(t, secrets[1])
	b.wantWritten(t, p, listed, "claude-sonnet-5")
	b.answered(t, secrets[1], p, func(string) string { return "claude-sonnet-5" })
}

// A key held to certain models is given the plain name only where a request
// for it goes to one of them.
func TestKeyPageSetupHeldKey(t *testing.T) {
	b := newSetupBench(t)
	b.provider(t, "company", "claude-sonnet-5", "gpt-6")
	b.provider(t, "newplan", "claude-sonnet-5")
	keys, secrets := newCaller(t, "First", "Second", "Both")
	for i, models := range [][]string{{"company/claude-sonnet-5"}, {"newplan/claude-sonnet-5"}, {"company/claude-sonnet-5", "newplan/claude-sonnet-5"}} {
		if _, err := access.Update("models-key", access.Change{Key: keys[i].ID, Models: models}); err != nil {
			t.Fatal(err)
		}
	}
	for i, want := range []struct{ id, name string }{
		{"company/claude-sonnet-5", "claude-sonnet-5"},
		{"newplan/claude-sonnet-5", "newplan/claude-sonnet-5"},
		{"company/claude-sonnet-5", "claude-sonnet-5"},
	} {
		t.Run(keys[i].Name, func(t *testing.T) {
			p := b.page(t, secrets[i])
			b.wantWritten(t, p, want.id, want.name)
			if got := p.written("codex", "company/gpt-6"); got != "not listed" {
				t.Errorf("company/gpt-6 is written %q", got)
			}
			b.answered(t, secrets[i], p, func(string) string { return "claude-sonnet-5" })
		})
	}
	// why the second one's isn't the plain name
	if code, by, _ := b.ask(secrets[1], "curl", "claude-sonnet-5"); code == 200 {
		t.Errorf("the plain name is served to the second key by %q: write it", by)
	}
}

// A key kept out of the first provider's account is given the second's row
// alone, and the plain name goes there for it.
func TestKeyPageSetupKeptOutOfAnAccount(t *testing.T) {
	b := newSetupBench(t)
	b.provider(t, "company", "claude-sonnet-5")
	b.provider(t, "newplan", "claude-sonnet-5")
	keys, secrets := newCaller(t, "Alice", "Bob")
	if _, err := access.Update("accounts-key", access.Change{Key: keys[1].ID, Accounts: []string{"company/!" + provider.KeyID("upstream-secret")}}); err != nil {
		t.Fatal(err)
	}
	p := b.page(t, secrets[0])
	b.wantWritten(t, p, "company/claude-sonnet-5", "claude-sonnet-5")
	b.wantWritten(t, p, "newplan/claude-sonnet-5", "newplan/claude-sonnet-5")
	p = b.page(t, secrets[1])
	b.wantWritten(t, p, "company/claude-sonnet-5", "not listed")
	b.wantWritten(t, p, "newplan/claude-sonnet-5", "claude-sonnet-5")
	for _, client := range setupClients {
		if code, by, _ := b.ask(secrets[1], client, "claude-sonnet-5"); code != 200 || by != "newplan claude-sonnet-5" {
			t.Errorf("%s: %d by %q, want newplan", client, code, by)
		}
	}
}

// A spent limit of a key's comes back, so the page writes the same setup
// while it is spent as before: the plain name goes on to another provider of
// the model meanwhile, which the provider's own id doesn't.
func TestKeyPageSetupSpentLimit(t *testing.T) {
	b := newSetupBench(t)
	b.provider(t, "company", "claude-sonnet-5")
	b.provider(t, "newplan", "claude-sonnet-5")
	keys, secrets := newCaller(t, "Alice")
	setLimit(t, keys[0].ID, &access.Limit{Period: "day", Tokens: 1, Models: []string{"company/*"}})
	b.wantWritten(t, b.page(t, secrets[0]), "company/claude-sonnet-5", "claude-sonnet-5")
	if code, by, _ := b.ask(secrets[0], "curl", "claude-sonnet-5"); code != 200 || by != "company claude-sonnet-5" {
		t.Fatalf("within the limit: %d by %q, want company", code, by)
	}
	b.wantWritten(t, b.page(t, secrets[0]), "company/claude-sonnet-5", "claude-sonnet-5")
	if code, by, _ := b.ask(secrets[0], "curl", "claude-sonnet-5"); code != 200 || by != "newplan claude-sonnet-5" {
		t.Errorf("past it: %d by %q, want newplan", code, by)
	}
	if code, by, _ := b.ask(secrets[0], "curl", "company/claude-sonnet-5"); code != 429 || by != "" {
		t.Errorf("past it, company's own: %d by %q, want 429", code, by)
	}
}

// A model whose own id has a slash is named by it only while that id names
// no provider of the user's.
func TestKeyPageSetupSlashedModel(t *testing.T) {
	b := newSetupBench(t)
	b.provider(t, "router", "anthropic/claude-sonnet-5")
	_, secrets := newCaller(t, "Alice")
	const id, own = "router/anthropic/claude-sonnet-5", "anthropic/claude-sonnet-5"
	p := b.page(t, secrets[0])
	b.wantWritten(t, p, id, own)
	b.answered(t, secrets[0], p, theirModel)

	b.provider(t, "anthropic", "claude-sonnet-5", "claude-opus-5")
	p = b.page(t, secrets[0])
	b.wantWritten(t, p, id, id)
	for _, client := range setupClients {
		if code, by, _ := b.ask(secrets[0], client, p.written(client, id)); code != 200 || by != "router "+own {
			t.Errorf("%s: %d by %q, want router", client, code, by)
		}
		if code, by, _ := b.ask(secrets[0], client, own); code != 200 || by != "anthropic claude-sonnet-5" {
			t.Errorf("%s asking %s: %d by %q, want the provider of that name", client, own, code, by)
		}
	}
}

// A routing group of the user's own named as the model is may hold any
// model: a provider's row keeps its id there, as a group's row does its own.
func TestKeyPageSetupGroupOfTheName(t *testing.T) {
	b := newSetupBench(t)
	b.provider(t, "company", "claude-sonnet-5", "gpt-6")
	if err := provider.SaveGroup(provider.Group{ID: "claude-sonnet-5", Name: "claude-sonnet-5", Members: []string{"company/gpt-6"}}); err != nil {
		t.Fatal(err)
	}
	_, secrets := newCaller(t, "Alice")
	p := b.page(t, secrets[0])
	b.wantWritten(t, p, "company/claude-sonnet-5", "company/claude-sonnet-5")
	b.wantWritten(t, p, "group/claude-sonnet-5", "group/claude-sonnet-5")
	b.wantWritten(t, p, "company/gpt-6", "gpt-6")
	b.answered(t, secrets[0], p, func(id string) string {
		if id == "group/claude-sonnet-5" {
			return "gpt-6"
		}
		return theirModel(id)
	})
	if code, by, _ := b.ask(secrets[0], "curl", "claude-sonnet-5"); code != 200 || by != "company gpt-6" {
		t.Errorf("the group's name: %d by %q, want its member", code, by)
	}

	// so is a found group the user put another model in
	b = newSetupBench(t)
	b.provider(t, "company", "glm-5.3", "gpt-6")
	b.provider(t, "newplan", "glm-5.3")
	g, _, ok := provider.FindGroup("group/auto-glm-5-3")
	if !ok {
		t.Fatal("no group found for glm-5.3")
	}
	g.Members = []string{"company/gpt-6", "company/glm-5.3", "newplan/glm-5.3"}
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	_, secrets = newCaller(t, "Alice")
	b.wantWritten(t, b.page(t, secrets[0]), "company/glm-5.3", "company/glm-5.3")
}

// The gateway takes a plain Claude name from any Claude Code to the model
// set for its tier in this computer's own (claudeTierStandIn), so Claude
// Code's setup keeps the id there; the others' go to the model by its name.
func TestKeyPageSetupClaudeTierOfThisComputer(t *testing.T) {
	b := newSetupBench(t)
	b.provider(t, "company", "claude-sonnet-5", "gpt-6")
	StandIn = func(agent, model string) string {
		if agent == "claude" {
			return "company/gpt-6"
		}
		return ""
	}
	_, secrets := newCaller(t, "Alice")
	p := b.page(t, secrets[0])
	const id = "company/claude-sonnet-5"
	for client, want := range map[string]string{"claude": id, "codex": "claude-sonnet-5", "curl": "claude-sonnet-5"} {
		if got := p.written(client, id); got != want {
			t.Errorf("%s's setup writes %q, want %q", client, got, want)
		}
	}
	if p.Tiers["sonnet"] != id {
		t.Errorf("tiers %v, want sonnet %s", p.Tiers, id)
	}
	b.answered(t, secrets[0], p, theirModel)
	if code, by, _ := b.ask(secrets[0], "claude", "claude-sonnet-5"); code != 200 || by != "company gpt-6" {
		t.Errorf("Claude Code asking the plain name: %d by %q, want this computer's tier", code, by)
	}
}

// Codex's request for a plain name its own ChatGPT subscription here serves
// goes there (ownFirst), past the provider the page's row shows, so Codex's
// setup keeps that provider's id; the others' go to the row's provider by
// the name. A key held to the row's model has no such step.
func TestKeyPageSetupCodexsOwnSubscription(t *testing.T) {
	codexTried, relayHits := ownFirstHome(t) // relay first, then Codex's own
	b := setupBenchHere(t)
	const id, name = "relay/gpt-6-luna", "gpt-6-luna"
	keys, secrets := newCaller(t, "Alice", "Bob")
	if _, err := access.Update("models-key", access.Change{Key: keys[1].ID, Models: []string{id}}); err != nil {
		t.Fatal(err)
	}
	asked := func(secret, client, model string) string {
		codexTried()
		relayHits()
		b.ask(secret, client, model)
		return fmt.Sprintf("relay %d, codex %v", relayHits(), len(codexTried()) > 0)
	}
	for i, codex := range []string{id, name} {
		p := b.page(t, secrets[i])
		for client, want := range map[string]string{"claude": name, "codex": codex, "curl": name} {
			got := p.written(client, id)
			if got != want {
				t.Errorf("key %d: %s's setup writes %q, want %q", i, client, got, want)
			}
			if by := asked(secrets[i], client, got); by != "relay 1, codex false" {
				t.Errorf("key %d: %s asking %q went to %s, want the relay", i, client, got, by)
			}
		}
	}
	if by := asked(secrets[0], "codex", name); by != "relay 0, codex true" {
		t.Errorf("Codex asking the plain name went to %s, want its own subscription", by)
	}
}

// A provider or routing group that is switched off is said so with where to
// switch it on to who can do that: this computer. A caller on another
// computer can't open Magpie, and is told what it can do instead, with
// nothing of the provider or the group it didn't ask for by name.
func TestSwitchedOffToldToAnotherComputer(t *testing.T) {
	b := newSetupBench(t)
	b.provider(t, "company", "claude-sonnet-5", "gpt-6")
	b.provider(t, "newplan", "claude-sonnet-5")
	p, err := provider.Find("company")
	if err != nil {
		t.Fatal(err)
	}
	p.Name = "Jade Plan"
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "daily", Name: "Quartz", Members: []string{"newplan/claude-sonnet-5"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SwitchGroup("daily", false); err != nil {
		t.Fatal(err)
	}
	_, secrets := newCaller(t, "Alice")
	if err := provider.SetOff("company", true); err != nil {
		t.Fatal(err)
	}
	here := New().Handler()
	for _, c := range []struct{ model, name string }{
		{"company/claude-sonnet-5", "Jade Plan"}, {"gpt-6", "Jade Plan"}, {"group/daily", "Quartz"},
	} {
		for _, client := range setupClients {
			code, by, body := b.ask(secrets[0], client, c.model)
			if code != 404 || by != "" || !strings.Contains(body, "ask whoever runs this magpie") || !strings.Contains(body, c.model) {
				t.Errorf("%s asking %s from another computer: %d by %q %s", client, c.model, code, by, body)
			}
			for _, not := range []string{c.name, "switch it on", "Magpie's", "newplan", "Alice", "192.0.2"} {
				if strings.Contains(body, not) {
					t.Errorf("%s asking %s from another computer is told %q: %s", client, c.model, not, body)
				}
			}
		}
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"`+c.model+`","messages":[{"role":"user","content":"Say hi"}]}`))
		r.RemoteAddr = "127.0.0.1:5000"
		here.ServeHTTP(w, r)
		if w.Code != 404 || !strings.Contains(w.Body.String(), c.name+" is switched off in Magpie") || !strings.Contains(w.Body.String(), "switch it on again") {
			t.Errorf("asking %s on this computer: %d %s", c.model, w.Code, w.Body)
		}
	}
}
