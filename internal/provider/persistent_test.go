package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
)

// lmio07426558 on X: GPT-6.3 Astra's Persistent, which Codex offers, wasn't
// in magpie, and then (after v0.1.6375) wasn't at a relay's Astra either.
// Codex's catalog lists it on gpt-6.3-astra alone, and Codex offers it on
// every provider it asks on Responses but Bedrock and Vertex; magpie offers
// it the same: at OpenAI's own API and a relay or custom URL asking it on
// Responses (a ChatGPT account's list says it already), and in no other
// provider's own levels:
// not GPT-6.2 Astra, a Sol or Terra, a relay asking it on Chat or
// Anthropic's Messages only, Copilot, Bedrock or Vertex.
func TestPersistentOnAstraOnly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))

	for id, want := range map[string]bool{
		"gpt-6.3-astra": true, "openai/gpt-6.3-astra": true, "GPT-6.3-Astra": true, "gpt-6.3-astra-2026-12-10": true,
		"gpt-6.4-astra": true, "gpt-7-astra": true,
		"gpt-6.2-astra": false, "gpt-6-astra": false, "gpt-6.3-sol": false, "gpt-6.3-terra": false,
		"gpt-6.3-luna": false, "gpt-6.3-astra-mini": false, "claude-opus-5-5": false, "": false,
	} {
		if OffersPersistent(id) != want {
			t.Errorf("OffersPersistent(%q) = %v", id, !want)
		}
	}

	levels := []string{"low", "medium", "high", "xhigh", "max"}
	withUltra := append(slices.Clone(levels), "ultra")
	s := settings.Load()
	openai := Provider{ID: "openai", Responses: "https://api.openai.com/v1", Chat: "https://api.openai.com/v1"}
	if e := entryFor(openai, catalog.Model{ID: "gpt-6.3-astra", Efforts: levels}, &s); !slices.Equal(e.Efforts, append(slices.Clone(withUltra), "persistent")) {
		t.Fatalf("openai/gpt-6.3-astra: %v", e.Efforts)
	}
	// the reporter's: a relay asked on Responses and Anthropic's Messages,
	// with Auto as its API; and one on Responses alone
	relay := Provider{ID: "relay", Responses: "https://relay.example/v1", Anthropic: "https://relay.example"}
	for _, p := range []Provider{relay, {ID: "custom", Responses: "https://llm.example.com/v1"}} {
		if e := entryFor(p, catalog.Model{ID: "gpt-6.3-astra", Efforts: levels}, &s); !slices.Equal(e.Efforts, append(slices.Clone(withUltra), "persistent")) {
			t.Errorf("%s/gpt-6.3-astra: %v", p.ID, e.Efforts)
		}
		// the levels the provider editor offers to keep, and the
		// gateway's
		m := catalog.Model{ID: "gpt-6.3-astra", Efforts: levels}
		if got := p.ListedEfforts(m); !slices.Equal(got, append(slices.Clone(levels), "persistent")) {
			t.Errorf("%s: the editor's levels %v", p.ID, got)
		}
	}
	// the rest as they were: another model at OpenAI, the same model at a
	// relay asked on Chat or Anthropic's Messages only, Copilot, Bedrock
	// and Vertex
	for _, c := range []struct {
		p  Provider
		id string
	}{
		{openai, "gpt-6.2-astra"}, {openai, "gpt-6.3-sol"}, {relay, "gpt-6.3-sol"},
		{Provider{ID: "chatrelay", Chat: "https://relay.example/v1"}, "gpt-6.3-astra"},
		{Provider{ID: "msgrelay", Anthropic: "https://relay.example"}, "gpt-6.3-astra"},
		{Provider{ID: "copilot", Account: &Account{Agent: "copilot"}}, "gpt-6.3-astra"},
		{Provider{ID: "bedrock", Preset: "bedrock-mantle", Responses: "https://bedrock-mantle.us-east-1.api.aws/v1"}, "gpt-6.3-astra"},
		{Provider{ID: "vertex", Preset: VertexPreset, Chat: "https://aiplatform.googleapis.com/v1"}, "gpt-6.3-astra"},
	} {
		if e := entryFor(c.p, catalog.Model{ID: c.id, Efforts: levels}, &s); !slices.Equal(e.Efforts, withUltra) {
			t.Errorf("%s/%s: %v", c.p.ID, c.id, e.Efforts)
		}
	}
	// the user set the relay's Astra to be asked on Anthropic's Messages,
	// which can't say it
	set := settings.Load()
	set.ModelAPIs = map[string]string{"relay/gpt-6.3-astra": "anthropic"}
	if err := settings.Save(set); err != nil {
		t.Fatal(err)
	}
	if e := entryFor(relay, catalog.Model{ID: "gpt-6.3-astra", Efforts: levels}, &set); !slices.Equal(e.Efforts, withUltra) {
		t.Errorf("relay/gpt-6.3-astra on Messages: %v", e.Efforts)
	}
	if e := entryFor(openai, catalog.Model{ID: "gpt-6.3-astra"}, &s); len(e.Efforts) != 0 {
		t.Errorf("openai/gpt-6.3-astra with no levels: %v", e.Efforts)
	}
	// a ChatGPT account's: as the backend lists it, once
	codex := Provider{ID: "codex", Account: &Account{Agent: "codex"}}
	own := append(slices.Clone(withUltra), "persistent")
	if e := entryFor(codex, catalog.Model{ID: "gpt-6.3-astra", Efforts: own}, &s); !slices.Equal(e.Efforts, own) {
		t.Fatalf("codex/gpt-6.3-astra: %v", e.Efforts)
	}
}

// yuushabu_buyinn on X: DeepSeek had Persistent in Codex and Copilot's and
// Devin's GPT-6.3 Astra didn't. Codex is offered it (PersistentToo, which
// codexcat turns into the level) on an Astra from 6.3 on at an account that
// isn't ChatGPT's or at a plugin, and on a group of such; its levels stay as
// its list has them, so no other agent sees it and the gateway sends its
// strongest. Not another model there, one whose levels aren't known, a
// ChatGPT account's, a key's provider's (its own levels say) or another
// magpie's.
func TestPersistentStandIn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))

	levels := []string{"low", "medium", "high", "xhigh", "max"}
	copilot := Provider{ID: "copilot", Responses: "https://api.githubcopilot.example", Account: &Account{Agent: "copilot"}}
	devin := PluginForTest("devin", "devin")
	// a plugin's list comes with its sign-in, not from the lists fetched
	devin.Account.models = func() []catalog.Model {
		return []catalog.Model{{ID: "gpt-6-3-astra", Efforts: levels}, {ID: "gpt-6-astra", Efforts: levels}}
	}
	codex := Provider{ID: "codex", Responses: "https://chatgpt.example", Account: &Account{Agent: "codex"}}
	relay := Provider{ID: "relay", Chat: "https://relay.example/v1"}
	magpie := Provider{ID: "home", Preset: RemoteMagpiePreset, Responses: "https://home.example/v1"}
	for _, p := range []Provider{copilot, codex, relay, magpie} {
		if err := catalog.SaveLive(p.ID, p.Base(Responses), []catalog.Model{
			{ID: "gpt-6.3-astra", Efforts: levels}, {ID: "gpt-6.2-astra", Efforts: levels}, {ID: "gpt-6.3-sol", Efforts: levels}, {ID: "gpt-6.4-astra"},
		}); err != nil {
			t.Fatal(err)
		}
	}
	none := func(string) []Member { return nil }
	for _, c := range []struct {
		p     Provider
		model string
		want  bool
	}{
		{copilot, "gpt-6.3-astra", true}, {devin, "gpt-6-3-astra", true}, {devin, "gpt-6-astra", false},
		{copilot, "gpt-6.2-astra", false}, {copilot, "gpt-6.3-sol", false}, {copilot, "gpt-6.4-astra", false},
		{codex, "gpt-6.3-astra", false}, {relay, "gpt-6.3-astra", false}, {magpie, "gpt-6.3-astra", false},
	} {
		var m catalog.Model
		CodexTiers(&m, Entry{ID: c.p.ID + "/" + c.model, Provider: &c.p, Model: c.model}, none)
		if m.PersistentToo != c.want {
			t.Errorf("%s/%s: PersistentToo %v, efforts %v", c.p.ID, c.model, m.PersistentToo, c.p.Efforts(c.model))
		}
	}
	if copilot.HasPersistent("gpt-6.3-astra") {
		t.Error("Copilot's Astra lists persistent itself: it would be sent as Codex sends it")
	}
	for _, c := range []struct {
		members []Member
		want    bool
	}{
		{[]Member{{Provider: copilot, Model: "gpt-6.3-astra"}, {Provider: devin, Model: "gpt-6-3-astra"}}, true},
		{[]Member{{Provider: relay, Model: "gpt-6.3-astra"}, {Provider: copilot, Model: "gpt-6.3-sol"}}, false},
	} {
		var m catalog.Model
		CodexTiers(&m, Entry{ID: "group/g", Group: "g"}, func(string) []Member { return c.members })
		if m.PersistentToo != c.want {
			t.Errorf("a group of %s and %s: PersistentToo %v", c.members[0].Provider.ID, c.members[1].Provider.ID, m.PersistentToo)
		}
	}
}

// Codex sends Persistent to the ChatGPT backend as reasoning.effort
// "disabled"; another agent that read "persistent" in the account's list
// sends it as listed, which the backend doesn't take.
func TestCodexBodyPersistentIsDisabled(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	os.WriteFile(filepath.Join(dir, "models_cache.json"), []byte(`{"models":[{"slug":"gpt-6.3-astra","model_messages":{"instructions_template":"You are Codex."}}]}`), 0o644)

	for in, want := range map[string]string{"persistent": "disabled", "disabled": "disabled", "max": "max", "ultra": "max", "high": "high"} {
		out := codexBody([]byte(`{"model":"gpt-6.3-astra","reasoning":{"effort":"` + in + `"},"input":"hi"}`))
		var m struct {
			Reasoning map[string]any `json:"reasoning"`
		}
		if err := json.Unmarshal(out, &m); err != nil {
			t.Fatal(err)
		}
		if m.Reasoning["effort"] != want {
			t.Errorf("%s: sent %v, want %s (%s)", in, m.Reasoning["effort"], want, out)
		}
	}
}

// MiPoNianYou on X: a custom provider's Astra had no Persistent though the
// provider serves it, and magpie lowered it to max. The cases that leave it
// out: a relay's own name for it, a list with no levels or "none" alone,
// an API set to Chat, a list saying Chat alone, a provider typed with a
// Chat address alone. The user gives it by hand where the model is asked
// on Responses, whatever it is called; elsewhere it is refused, saying
// why, and one given before the API was changed is dropped by every reader.
func TestPersistentGivenByHand(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))

	levels := []string{"low", "medium", "high", "xhigh", "max"}
	given := append(slices.Clone(levels), "persistent")
	for _, c := range []struct {
		p  Provider
		ms []catalog.Model
	}{
		{Provider{ID: "relay", Name: "Relay", Key: "k", Responses: "https://relay.invalid/v1", Chat: "https://relay.invalid/v1"}, []catalog.Model{
			{ID: "house-day", Efforts: levels}, {ID: "gpt-6.3-astra"}, {ID: "[A] gpt-6.3-astra", Efforts: []string{"none"}},
			{ID: "chat-listed", Efforts: levels, APIs: []string{"chat"}}, {ID: "house-other", Efforts: levels},
		}},
		{Provider{ID: "chatonly", Name: "Chat only", Key: "k", Chat: "https://chat.invalid/v1"}, []catalog.Model{{ID: "gpt-6.3-astra", Efforts: levels}}},
	} {
		for _, m := range c.ms {
			c.p.Models = append(c.p.Models, m.ID)
		}
		if err := Save(c.p); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(c.p.ID, c.p.Base(c.p.Speaks()[0]), c.ms); err != nil {
			t.Fatal(err)
		}
	}
	at := func(ref string) (Provider, string) {
		t.Helper()
		id, model, _ := strings.Cut(ref, "/")
		p, err := Find(id)
		if err != nil {
			t.Fatal(err)
		}
		return *p, model
	}
	has := func(ref string) bool { p, model := at(ref); return p.HasPersistent(model) }

	// nobody ticked it: not one of them has it
	for _, ref := range []string{"relay/house-day", "relay/chat-listed", "relay/house-other", "chatonly/gpt-6.3-astra"} {
		if has(ref) {
			t.Errorf("%s has Persistent with nobody's word", ref)
		}
	}
	// the CLI's words: in place of the list's levels, and to a model whose
	// levels aren't known
	word := "low-persistent"
	for _, ref := range []string{"relay/house-day", "relay/[A] gpt-6.3-astra", "relay/gpt-6.3-astra"} {
		if _, err := ChangeModelSpec(ref, SpecChange{ReasoningOverride: &word}); err != nil {
			t.Fatalf("%s: %v", ref, err)
		}
		p, model := at(ref)
		if got := p.Efforts(model); !slices.Equal(got, given) || !has(ref) {
			t.Errorf("%s given by hand: %v", ref, got)
		}
		if got := p.Known(model); !slices.Equal(got, given) {
			t.Errorf("%s: Known %v", ref, got)
		}
		if e := entryFor(p, catalog.Model{ID: model, Efforts: levels}, settings.Ref()); !slices.Equal(e.Efforts, given) {
			t.Errorf("%s in the agents' lists: %v", ref, e.Efforts)
		}
	}
	if has("relay/house-other") {
		t.Error("another model of the provider has it too")
	}
	// where the model isn't asked on Responses: refused, in words
	for _, ref := range []string{"relay/chat-listed", "chatonly/gpt-6.3-astra"} {
		_, err := ChangeModelSpec(ref, SpecChange{ReasoningOverride: &word})
		if err == nil || !strings.Contains(err.Error(), "Responses API only") {
			t.Errorf("%s: %v", ref, err)
		}
		if has(ref) {
			t.Errorf("%s has it after the refusal", ref)
		}
	}
	// set to Chat after: gone from every reader, back with Responses
	for api, want := range map[string]bool{"chat": false, "responses": true} {
		if err := SetModelAPI("relay/house-day", api); err != nil {
			t.Fatal(err)
		}
		if p, model := at("relay/house-day"); has("relay/house-day") != want || slices.Contains(p.Known(model), "persistent") != want {
			t.Errorf("asked on %s: %v", api, p.Efforts(model))
		}
	}
	// the provider editor's Save: the tick with the API that can say it,
	// and with one that can't, which drops the tick and keeps the rest
	for _, c := range []struct {
		api  string
		want []string
	}{{"responses", given}, {"chat", levels}} {
		if err := SetModelPrefs("relay", map[string]ModelPref{"chat-listed": {API: new(c.api), Override: new(slices.Clone(given))}}); err != nil {
			t.Fatalf("saved with %s: %v", c.api, err)
		}
		if p, model := at("relay/chat-listed"); !slices.Equal(p.Efforts(model), c.want) {
			t.Errorf("saved with %s: %v, want %v", c.api, p.Efforts(model), c.want)
		}
	}
	// an account's list is its vendor's: not given by hand, and kept where
	// the list says it
	codex := Provider{ID: "codex", Account: &Account{Agent: "codex"}}
	if slices.Contains(codex.HandLevels("gpt-6.3-sol"), "persistent") {
		t.Error("an account's model can be given it by hand")
	}
	s := settings.Load()
	s.ModelEfforts = map[string][]string{"codex/gpt-6.3-astra": {"high", "persistent"}}
	if e := entryFor(codex, catalog.Model{ID: "gpt-6.3-astra", Efforts: given}, &s); !slices.Equal(e.Efforts, []string{"high", "persistent"}) {
		t.Errorf("a ChatGPT account's Astra kept at high and Persistent: %v", e.Efforts)
	}
}
