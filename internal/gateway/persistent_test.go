package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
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
