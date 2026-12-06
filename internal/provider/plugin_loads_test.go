package provider

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// loadsAcme is a plugin provider acme with three accounts, one, two and
// three (switched off), shown by their keys, each listing its own models, for the load tests.
func loadsAcme(t *testing.T) {
	t.Helper()
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", "")
	spec := "@example/opencode-acme-auth"
	write := func(name string, v any) {
		t.Helper()
		b, _ := json.Marshal(v)
		os.MkdirAll(settings.Dir(), 0o700)
		if err := os.WriteFile(filepath.Join(settings.Dir(), name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("plugins.json", map[string]any{"plugins": []map[string]any{{"spec": spec}}})
	write("plugin-auth.json", map[string]map[string]any{
		"acme":   {"type": "api", "key": "sk-acme-0001"},
		"acme#2": {"type": "api", "key": "sk-acme-0002"},
		"acme#3": {"type": "api", "key": "sk-acme-0003"},
	})
	plugin.UseCached([]plugin.Provider{{ID: "acme", Spec: spec, Name: "Acme",
		Methods: []plugin.Method{{Type: "api", Label: "API key"}},
		Accounts: []plugin.Account{
			{Key: "acme", Type: "api", Models: []string{"a", "b"}},
			{Key: "acme#2", Type: "api", Models: []string{"a"}},
			{Key: "acme#3", Type: "api", Models: []string{"a", "b"}},
		},
		Models: listedModels(t, `[{"id": "a", "name": "A"}, {"id": "b", "name": "B"}]`),
	}})
	t.Cleanup(func() { plugin.UseCached(nil) })
	saveLogins(t,
		savedLogin{Agent: "plugin:acme", User: "one", Home: "acme", On: true},
		savedLogin{Agent: "plugin:acme", User: "two", Home: "acme#2", On: true},
		savedLogin{Agent: "plugin:acme", User: "three", Home: "acme#3"},
	)
	plugin.ForgetLoads()
	t.Cleanup(plugin.ForgetLoads)
}

// acmeUser is who acme's account key is shown as.
func acmeUser(t *testing.T, key string) string {
	t.Helper()
	for _, l := range pluginLogins(mustCached(t, "acme")) {
		if l.acct.Key == key {
			return l.User
		}
	}
	t.Fatalf("no account %s", key)
	return ""
}

// A model's load over a plugin provider's accounts (Axel Burks on
// Discord: each account's own, not the last one's report for all): the
// editor's span runs from the least busy account on that serves the
// model to the busiest, each account named; an account the plugin said
// nothing of goes by the provider's figure; one switched off, or one
// that doesn't list the model, isn't in it. Accounts that agree give one
// figure, as before accounts had their own.
func TestModelLoadSpansOverAccounts(t *testing.T) {
	loadsAcme(t)
	now := time.Now()
	plugin.NoteLoadsForTest("acme", map[string]float64{"a": 50, "b": 70}, now)
	plugin.NoteAccountLoadsForTest("acme", "acme#2", map[string]float64{"a": 10}, now)
	plugin.NoteAccountLoadsForTest("acme", "acme#3", map[string]float64{"a": 99, "b": 99}, now)
	p, err := Find("acme")
	if err != nil {
		t.Fatal(err)
	}
	span := p.ModelLoadSpans(now)
	if span == nil {
		t.Fatal("no spans with loads reported")
	}
	one, two := acmeUser(t, "acme"), acmeUser(t, "acme#2")
	s, ok := span("a")
	if !ok || s.Lo != 10 || s.Hi != 50 || len(s.Each) != 2 || s.Each[0].User != one || s.Each[0].Load != 50 || s.Each[1].User != two || s.Each[1].Load != 10 {
		t.Fatalf("a: %+v %v; want 10 to 50, %s 50 and %s 10", s, ok, one, two)
	}
	if s, ok := span("b"); !ok || s.Lo != 70 || s.Hi != 70 || len(s.Each) != 1 {
		t.Fatalf("b: %+v %v; want one's 70 alone", s, ok)
	}
	if _, ok := span("c"); ok {
		t.Fatal("a model with no load has a span")
	}

	got := ModelLoads(now)
	if v, ok := got["acme/a"].([2]float64); !ok || v != [2]float64{10, 50} {
		t.Fatalf("/api/model-loads acme/a = %#v; want [10 50]", got["acme/a"])
	}
	if v, ok := got["acme/b"].(float64); !ok || v != 70 {
		t.Fatalf("/api/model-loads acme/b = %#v; want 70", got["acme/b"])
	}
	// each account's by the same refs, for the Agents page's and the
	// picker's title (Axel Burks on Discord), a lone account's too
	each, _ := got["@each"].(map[string][]AccountLoad)
	if !slices.Equal(each["acme/a"], []AccountLoad{{User: one, Load: 50}, {User: two, Load: 10}}) || !slices.Equal(each["acme/b"], []AccountLoad{{User: one, Load: 70}}) {
		t.Fatalf("/api/model-loads @each = %#v; want acme/a %s 50 and %s 10, acme/b %s 70", got["@each"], one, two, one)
	}
	if _, ok := got["@held"]; ok {
		t.Fatalf("@held with no agent held: %#v", got["@held"])
	}
}

// A model one account alone serves names that account under its load,
// as two do (Axel Burks on Discord: account1: 28%), with no time in it
// for a poll to see change; a provider whose accounts aren't listed
// names none.
func TestModelLoadNamesALoneAccount(t *testing.T) {
	loadsAcme(t)
	now := time.Now()
	plugin.NoteAccountLoadsForTest("acme", "acme", map[string]float64{"b": 28}, now)
	p, err := Find("acme")
	if err != nil {
		t.Fatal(err)
	}
	s, ok := p.ModelLoadSpans(now)("b")
	if !ok {
		t.Fatal("b has no load")
	}
	named := s.Named()
	if one := acmeUser(t, "acme"); len(named) != 1 || named[0].User != one || named[0].Load != 28 {
		t.Fatalf("b names %+v; want %s's 28 alone", named, one)
	}
	if b, _ := json.Marshal(named); strings.Contains(string(b), `"at"`) {
		t.Fatalf("named loads carry a time: %s", b)
	}
	if got := (LoadSpan{Lo: 5, Hi: 5, Each: []AccountLoad{{Load: 5, At: now}}}).Named(); got != nil {
		t.Fatalf("an unnamed provider's figure names %+v", got)
	}
}

// An agent set to one account of the provider (Provider.AgentAccounts)
// sees that account's figure in its picker, not the span over all.
func TestModelLoadsHeldAgent(t *testing.T) {
	loadsAcme(t)
	now := time.Now()
	plugin.NoteLoadsForTest("acme", map[string]float64{"a": 50}, now)
	plugin.NoteAccountLoadsForTest("acme", "acme#2", map[string]float64{"a": 10}, now)
	if err := SetAgentAccount("acme", "claude", acmeUser(t, "acme#2")); err != nil {
		t.Fatal(err)
	}
	got := ModelLoads(now)
	held, ok := got["@held"].(map[string]map[string]map[string]any)
	if !ok {
		t.Fatalf("@held = %#v", got["@held"])
	}
	if v, ok := held["claude"]["acme"]["acme/a"].(float64); !ok || v != 10 {
		t.Fatalf("claude's acme/a = %#v; want two's 10", held["claude"]["acme"])
	}
	// its title names the account it is held to, that one alone
	two := acmeUser(t, "acme#2")
	if each, _ := held["claude"]["acme"]["@each"].(map[string][]AccountLoad); !slices.Equal(each["acme/a"], []AccountLoad{{User: two, Load: 10}}) {
		t.Fatalf("claude's acme @each = %#v; want %s's 10 alone", held["claude"]["acme"]["@each"], two)
	}
	if _, ok := held["codex"]; ok {
		t.Fatal("an agent not held has a figure of its own")
	}
	if v, ok := got["acme/a"].([2]float64); !ok || v != [2]float64{10, 50} {
		t.Fatalf("acme/a = %#v; want [10 50]", got["acme/a"])
	}
}

// A tag a plugin gave a model while it runs (magpie.tag) reaches the
// pages by the model's ref with no load reported at all, by the id the
// user lists it by too, and the editor reads it by either (Axel Burks on
// Discord); one not listed yet is kept by its own id for when it is.
func TestModelLoadsCarryTags(t *testing.T) {
	loadsAcme(t)
	plugin.ForgetTags()
	t.Cleanup(plugin.ForgetTags)
	fast, none := "fast", ""
	plugin.NoteTagsForTest("acme", map[string]*string{"a": &fast, "B": &none, "soon": &fast})
	setID(t, "acme/a", "alpha")
	got, _ := ModelLoads(time.Now())["@tags"].(map[string]string)
	if want := map[string]string{"acme/a": "fast", "acme/alpha": "fast", "acme/b": "", "acme/soon": "fast"}; !maps.Equal(got, want) {
		t.Fatalf("@tags = %#v; want %#v", got, want)
	}
	p, err := Find("acme")
	if err != nil {
		t.Fatal(err)
	}
	if tag, ok := p.PluginTag("alpha"); !ok || tag != "fast" {
		t.Fatalf("PluginTag(alpha) = %q, %v; want its own a's fast", tag, ok)
	}
	if tag, ok := p.PluginTag("b"); !ok || tag != "" {
		t.Fatalf("PluginTag(b) = %q, %v; want none, given", tag, ok)
	}
	if _, ok := p.PluginTag("c"); ok {
		t.Fatal("a model given no tag has one")
	}
	plugin.ForgetTags()
	if _, ok := ModelLoads(time.Now())["@tags"]; ok {
		t.Fatal("@tags with none given")
	}
}
