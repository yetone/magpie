package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// lmio07426558 on X: GPT-6.3 Astra's Persistent, Codex's way of working on
// one task for up to a day. Codex sends it to the Responses API as
// reasoning.effort "disabled" (codex-rs reasoning_effort.rs), so that is
// what OpenAI's API, a relay's and a custom URL's Responses are sent for
// it from every client (lmio07426558 again: a relay's Astra had no 持续):
// Codex's own "disabled" as it came, another agent's "persistent" (the
// word the model's list says), and Chat's or Messages' translated to
// Responses. An API that can't say it (Chat Completions upstream, a relay
// asked on Chat) gets the model's strongest level, max. Other models, and
// a Chat client's own "disabled", go as before.
func TestPersistentReachesTheResponsesAPI(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	levels := []string{"low", "medium", "high", "xhigh", "max"}
	save := func(p provider.Provider, api string) {
		t.Helper()
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		// the levels the vendor lists each with, as its /models says them
		var ms []catalog.Model
		for _, m := range p.Models {
			if err := provider.SetModelAPI(p.ID+"/"+m, api); err != nil {
				t.Fatal(err)
			}
			ms = append(ms, catalog.Model{ID: m, Efforts: levels})
		}
		if err := catalog.SaveLive(p.ID, p.Base(provider.Responses), ms); err != nil {
			t.Fatal(err)
		}
	}
	save(provider.Provider{ID: "oai", Name: "OpenAI", Key: "sk-k", Chat: "https://api.openai.com/v1",
		Responses: "https://api.openai.com/v1", Models: []string{"gpt-6.3-astra", "gpt-6.3-sol"}}, "responses")
	save(provider.Provider{ID: "oaichat", Name: "OpenAI on Chat", Key: "sk-k", Chat: "https://api.openai.com/v1",
		Responses: "https://api.openai.com/v1", Models: []string{"gpt-6.3-astra"}}, "chat")
	save(provider.Provider{ID: "relay", Name: "Relay", Key: "k",
		Responses: "https://relay.test/v1", Models: []string{"gpt-6.3-astra"}}, "responses")
	// the reporter's: a relay with Responses and Anthropic's Messages,
	// its Astra on Auto
	save(provider.Provider{ID: "both", Name: "Both", Key: "k", Responses: "https://both.test/v1",
		Anthropic: "https://both.test", Models: []string{"gpt-6.3-astra"}}, "")
	save(provider.Provider{ID: "relaychat", Name: "Relay on Chat", Key: "k", Chat: "https://chat.test/v1",
		Responses: "https://chat.test/v1", Models: []string{"gpt-6.3-astra"}}, "chat")

	for ref, want := range map[string]bool{"oai/gpt-6.3-astra": true, "oaichat/gpt-6.3-astra": false, "oai/gpt-6.3-sol": false, "relay/gpt-6.3-astra": true, "both/gpt-6.3-astra": true, "relaychat/gpt-6.3-astra": false} {
		id, model, _ := strings.Cut(ref, "/")
		p, err := provider.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		if got := p.HasPersistent(model); got != want {
			t.Errorf("%s has persistent: %v (%v)", ref, got, p.Efforts(model))
		}
	}

	// groups: a member asked on Responses has it through magpie's own
	// list (provider.withPersistent), which persistentFor counts
	for name, members := range map[string][]string{"Key First": {"oai/gpt-6.3-astra", "relaychat/gpt-6.3-astra"}, "Relay First": {"relay/gpt-6.3-astra", "oai/gpt-6.3-astra"}, "Chat First": {"relaychat/gpt-6.3-astra", "oai/gpt-6.3-astra"}} {
		if err := provider.SaveGroup(provider.Group{Name: name, Members: members, Routing: provider.Ordered}); err != nil {
			t.Fatal(err)
		}
	}

	up := &programsUpstream{}
	s := New()
	s.client = &http.Client{Transport: up}
	codex := http.Header{"User-Agent": {"codex_cli_rs/0.177.3 (Mac OS 26.2.0; arm64)"}, "Originator": {"codex_cli_rs"}}

	resp := func(model, effort string) string {
		return `{"model":"` + model + `","input":"Keep going.","stream":true,"reasoning":{"effort":"` + effort + `"}}`
	}
	chat := func(model, effort string) string {
		return `{"model":"` + model + `","messages":[{"role":"user","content":"Keep going."}],"stream":true,"reasoning_effort":"` + effort + `"}`
	}
	msgs := func(model, effort string) string {
		return `{"model":"` + model + `","max_tokens":1024,"stream":true,"thinking":{"type":"adaptive"},"output_config":{"effort":"` + effort + `"},"messages":[{"role":"user","content":"Keep going."}]}`
	}
	for _, c := range []struct {
		name, path, body string
		h                http.Header
		at, want         string // the path asked, and reasoning.effort or reasoning_effort sent
	}{
		{"codex's own", "/v1/responses", resp("oai/gpt-6.3-astra", "disabled"), codex, "/responses", "disabled"},
		{"another agent's, responses", "/v1/responses", resp("oai/gpt-6.3-astra", "persistent"), nil, "/responses", "disabled"},
		{"chat built as responses", "/v1/chat/completions", chat("oai/gpt-6.3-astra", "persistent"), nil, "/responses", "disabled"},
		{"messages built as responses", "/v1/messages", msgs("oai/gpt-6.3-astra", "persistent"), nil, "/responses", "disabled"},
		// no way to say it: the model's strongest
		{"chat upstream, chat", "/v1/chat/completions", chat("oaichat/gpt-6.3-astra", "persistent"), nil, "/chat/completions", "max"},
		{"chat upstream, from responses", "/v1/responses", resp("oaichat/gpt-6.3-astra", "persistent"), nil, "/chat/completions", "max"},
		{"chat upstream, codex's", "/v1/responses", resp("oaichat/gpt-6.3-astra", "disabled"), codex, "/chat/completions", "max"},
		{"relay, codex's", "/v1/responses", resp("relay/gpt-6.3-astra", "disabled"), codex, "relay.test/v1/responses", "disabled"},
		{"relay, another agent's", "/v1/responses", resp("relay/gpt-6.3-astra", "persistent"), nil, "relay.test/v1/responses", "disabled"},
		{"relay on auto, codex's", "/v1/responses", resp("both/gpt-6.3-astra", "disabled"), codex, "both.test/v1/responses", "disabled"},
		{"relay on auto, chat built as responses", "/v1/chat/completions", chat("both/gpt-6.3-astra", "persistent"), nil, "both.test/v1/responses", "disabled"},
		{"relay on chat, codex's", "/v1/responses", resp("relaychat/gpt-6.3-astra", "disabled"), codex, "chat.test/v1/chat/completions", "max"},
		{"group, the key's member first", "/v1/responses", resp("group/key-first", "disabled"), codex, "api.openai.com/v1/responses", "disabled"},
		{"group, the relay first", "/v1/responses", resp("group/relay-first", "disabled"), codex, "relay.test/v1/responses", "disabled"},
		{"group, the chat relay first", "/v1/responses", resp("group/chat-first", "disabled"), codex, "chat.test/v1/chat/completions", "max"},
		// as before
		{"another level", "/v1/responses", resp("oai/gpt-6.3-astra", "xhigh"), codex, "/responses", "xhigh"},
		{"another model", "/v1/responses", resp("oai/gpt-6.3-sol", "high"), codex, "/responses", "high"},
		{"another model, chat built as responses", "/v1/chat/completions", chat("oai/gpt-6.3-sol", "max"), nil, "/responses", "max"},
		{"chat's own disabled", "/v1/chat/completions", chat("oaichat/gpt-6.3-astra", "disabled"), nil, "/chat/completions", "disabled"},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", c.path, strings.NewReader(c.body))
		for k, vs := range c.h {
			req.Header[k] = vs
		}
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body.String())
			continue
		}
		u, sent := up.last(t)
		effort := gjson.GetBytes(sent, "reasoning.effort").String()
		if strings.HasSuffix(c.at, "/chat/completions") {
			effort = gjson.GetBytes(sent, "reasoning_effort").String()
		}
		if !strings.HasSuffix(u, c.at) || effort != c.want {
			t.Errorf("%s: %s sent effort %q, want %q at %s: %s", c.name, u, effort, c.want, c.at, sent)
		}
	}
}

// What persistent is fitted to, as fitEffort and the Responses reader see it.
func TestPersistentFits(t *testing.T) {
	astra := []string{"low", "medium", "high", "xhigh", "max", "ultra", "persistent"}
	for _, c := range []struct {
		want   string
		levels []string
		fit    string
	}{
		{"persistent", astra, "persistent"},
		{"persistent", astra[:6], "max"},
		{"persistent", []string{"low", "medium", "high"}, "high"},
		{"persistent", nil, "max"},
		{"max", astra, "max"},
		{"ultra", astra, "max"},
	} {
		if got := fitEffort(c.want, c.levels); got != c.fit {
			t.Errorf("fitEffort(%s, %v) = %q, want %q", c.want, c.levels, got, c.fit)
		}
	}
	for in, want := range map[string]string{"disabled": "persistent", "Disabled": "persistent", "persistent": "persistent", "high": "high", "none": "low", "": ""} {
		if got := responsesEffort(in); got != want {
			t.Errorf("responsesEffort(%q) = %q, want %q", in, got, want)
		}
	}
	// Chat's and Anthropic's "disabled" is no level, as before
	if got := effortOf("disabled"); got != "" {
		t.Errorf(`effortOf("disabled") = %q`, got)
	}
}

// AGI_on_the_way on X: Codex's Persistent on magpie's other models.
// magpie's catalog offers it on another vendor's model (codexcat's
// persistentHere), and Codex sends it as reasoning.effort "disabled",
// which no such model takes: each gets its own strongest level, on
// Anthropic's Messages, on Chat and on a relay's Responses, and a group
// its member's. Never "disabled", nor the request turned away.
func TestPersistentOnOtherVendorsModels(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	save := func(p provider.Provider, api string, levels []string) {
		t.Helper()
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		var ms []catalog.Model
		for _, m := range p.Models {
			if err := provider.SetModelAPI(p.ID+"/"+m, api); err != nil {
				t.Fatal(err)
			}
			ms = append(ms, catalog.Model{ID: m, Efforts: levels, Context: 200_000})
		}
		if err := catalog.SaveLive(p.ID, p.Base(provider.Responses), ms); err != nil {
			t.Fatal(err)
		}
	}
	upToMax := []string{"low", "medium", "high", "xhigh", "max"}
	save(provider.Provider{ID: "ant", Name: "Anthropic", Key: "k", Anthropic: "https://ant.test",
		Models: []string{"claude-opus-4-8"}}, "", upToMax)
	save(provider.Provider{ID: "zai", Name: "Z.ai", Key: "k", Chat: "https://zai.test/v1",
		Models: []string{"glm-5.3"}}, "chat", []string{"low", "high", "max"})
	save(provider.Provider{ID: "short", Name: "Short", Key: "k", Chat: "https://short.test/v1",
		Models: []string{"kimi-k3"}}, "chat", []string{"low", "medium", "high"})
	save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Responses: "https://relay.test/v1",
		Models: []string{"claude-opus-4-8"}}, "responses", upToMax)
	if err := provider.SaveGroup(provider.Group{Name: "Mixed", Members: []string{"zai/glm-5.3", "ant/claude-opus-4-8"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}

	up := &programsUpstream{}
	s := New()
	s.client = &http.Client{Transport: up}
	codex := http.Header{"User-Agent": {"codex_cli_rs/0.177.4 (Mac OS 26.2.0; arm64)"}, "Originator": {"codex_cli_rs"}}
	resp := func(model string) string {
		return `{"model":"` + model + `","input":"Keep going.","stream":true,"reasoning":{"effort":"disabled"}}`
	}
	for _, c := range []struct{ name, model, at, field, want string }{
		{"messages", "ant/claude-opus-4-8", "ant.test/v1/messages", "output_config.effort", "max"},
		{"chat", "zai/glm-5.3", "zai.test/v1/chat/completions", "reasoning_effort", "max"},
		{"chat, high at most", "short/kimi-k3", "short.test/v1/chat/completions", "reasoning_effort", "high"},
		{"a relay's responses", "relay/claude-opus-4-8", "relay.test/v1/responses", "reasoning.effort", "max"},
		{"group", "group/mixed", "zai.test/v1/chat/completions", "reasoning_effort", "max"},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(resp(c.model)))
		for k, vs := range codex {
			req.Header[k] = vs
		}
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body.String())
			continue
		}
		u, sent := up.last(t)
		if got := gjson.GetBytes(sent, c.field).String(); !strings.HasSuffix(u, c.at) || got != c.want || strings.Contains(string(sent), `"disabled"`) {
			t.Errorf("%s: %s sent %s %q, want %q at %s: %s", c.name, u, c.field, got, c.want, c.at, sent)
		}
	}
}

// MiPoNianYou on X: a custom provider's Astra under the relay's own name
// was sent max for Codex's Persistent. Given it by hand (Model settings,
// --reasoning-override), it is sent as Codex sends it on Responses; asked
// on Chat after, which has no word for it, its strongest level goes, and a
// model nobody gave it goes as before. A vendor that turns it away is
// asked again at the strongest level it names, and from then on.
func TestPersistentGivenByHandIsSent(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	levels := []string{"low", "medium", "high", "xhigh", "max"}
	var mu sync.Mutex
	var refused []string
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		e := gjson.GetBytes(b, "reasoning.effort").String()
		mu.Lock()
		refused = append(refused, e)
		mu.Unlock()
		if e == "disabled" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			io.WriteString(w, `{"error":{"message":"Invalid value: 'disabled'. Supported values are: 'low', 'medium', 'high', and 'xhigh'.","type":"invalid_request_error","param":"reasoning.effort","code":"invalid_value"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(`event: response.completed`+"\n"+`data: {"type":"response.completed","response":{"id":"r1","model":"m","status":"completed","output":[],"usage":{"input_tokens":2,"output_tokens":1}}}`))
	}))
	defer vendor.Close()
	for _, p := range []provider.Provider{
		{ID: "relay", Name: "Relay", Key: "k", Chat: "https://relay.test/v1", Responses: "https://relay.test/v1", Models: []string{"house-day", "house-other"}},
		{ID: "strict", Name: "Strict", Key: "k", Responses: vendor.URL + "/v1", Models: []string{"house-day"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		var ms []catalog.Model
		for _, m := range p.Models {
			ms = append(ms, catalog.Model{ID: m, Efforts: levels})
		}
		if err := catalog.SaveLive(p.ID, p.Base(p.Speaks()[0]), ms); err != nil {
			t.Fatal(err)
		}
		if err := provider.SetModelPrefs(p.ID, map[string]provider.ModelPref{"house-day": {Override: new(append(slices.Clone(levels), "persistent"))}}); err != nil {
			t.Fatal(err)
		}
	}
	up := &programsUpstream{}
	s := New()
	s.client = &http.Client{Transport: up}
	ask := func(s *Server, model string) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"`+model+`","input":"Keep going.","stream":true,"reasoning":{"effort":"disabled"}}`))
		req.Header.Set("User-Agent", "codex_cli_rs/0.177.3 (Mac OS 26.2.0; arm64)")
		req.Header.Set("Originator", "codex_cli_rs")
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", model, rec.Code, rec.Body)
		}
	}
	for _, c := range []struct{ model, api, path, field, want string }{
		{"relay/house-day", "", "/responses", "reasoning.effort", "disabled"},
		{"relay/house-other", "", "/responses", "reasoning.effort", "max"},
		{"relay/house-day", "chat", "/chat/completions", "reasoning_effort", "max"},
		{"relay/house-day", "responses", "/responses", "reasoning.effort", "disabled"},
	} {
		if err := provider.SetModelAPI(c.model, c.api); err != nil {
			t.Fatal(err)
		}
		ask(s, c.model)
		u, sent := up.last(t)
		if got := gjson.GetBytes(sent, c.field).String(); !strings.HasSuffix(u, c.path) || got != c.want {
			t.Errorf("%s on %q: %s sent %q, want %q at %s", c.model, c.api, u, got, c.want, c.path)
		}
	}
	real := New()
	ask(real, "strict/house-day")
	ask(real, "strict/house-day")
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(refused, []string{"disabled", "xhigh", "xhigh"}) {
		t.Errorf("a vendor that refuses it was asked %v", refused)
	}
}

// A model given Persistent by hand, its API on Auto at a provider with
// Chat and Responses addresses both, asked by a Chat client: it goes out
// on Chat, which has no word for Persistent, so neither of the words is
// ever sent, however the level got there (the model itself, a group, a
// name on the calling key), only the model's strongest level, or the
// strongest the group's named levels leave.
func TestPersistentGivenByHandNeverGoesOutOnChat(t *testing.T) {
	fresh(t)
	levels := []string{"low", "medium", "high", "xhigh", "max"}
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "https://relay.test/v1",
		Responses: "https://relay.test/v1", Models: []string{"house-day", "house-only"}}); err != nil {
		t.Fatal(err)
	}
	p, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("relay", p.Base(p.Speaks()[0]), []catalog.Model{{ID: "house-day", Efforts: levels}, {ID: "house-only", Efforts: levels}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelPrefs("relay", map[string]provider.ModelPref{
		"house-day":  {Override: new(append(slices.Clone(levels), "persistent"))},
		"house-only": {Override: new([]string{"persistent"})}, // no other ticked
	}); err != nil {
		t.Fatal(err)
	}
	if p, err = provider.Find("relay"); err != nil || !p.HasPersistent("house-day") || !p.HasPersistent("house-only") {
		t.Fatalf("not given: %v, %v", p.Efforts("house-day"), err)
	}
	for _, g := range []provider.Group{
		{Name: "Day", Members: []string{"relay/house-day"}, Routing: provider.Ordered},
		{Name: "Day Named", Members: []string{"relay/house-day"}, Routing: provider.Ordered, Levels: []string{"low", "high"}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	keys, secrets := newCaller(t, "Named")
	if _, err := access.Update("aliases-key", access.Change{Key: keys[0].ID, Aliases: map[string]string{"my-day": "relay/house-day", "my-group": "group/day"}}); err != nil {
		t.Fatal(err)
	}
	up := &programsUpstream{}
	s := New()
	s.client = &http.Client{Transport: up}
	h := s.Handler()
	for _, c := range []struct{ model, want string }{
		{"relay/house-day", "max"},
		{"relay/house-only", "max"},
		{"group/day", "max"},
		{"group/day-named", "high"},
		{"my-day", "max"},
		{"my-group", "max"},
	} {
		// as Chat says a level, and as OpenRouter does
		for _, effort := range []string{`"reasoning_effort":"persistent"`, `"reasoning":{"effort":"persistent"}`} {
			w := keyDo(h, secrets[0], "POST", "/v1/chat/completions", `{"model":"`+c.model+`","messages":[{"role":"user","content":"Keep going."}],"stream":true,`+effort+`}`)
			if w.Code != 200 {
				t.Errorf("%s %s: %d %s", c.model, effort, w.Code, w.Body)
				continue
			}
			u, sent := up.last(t)
			if got := bodyEffort(provider.Chat, sent); !strings.HasSuffix(u, "relay.test/v1/chat/completions") || got != c.want ||
				strings.Contains(string(sent), `"persistent"`) || strings.Contains(string(sent), `"disabled"`) {
				t.Errorf("%s %s: %s sent %q, want %q on Chat: %s", c.model, effort, u, got, c.want, sent)
			}
		}
	}
}
