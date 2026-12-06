package agent

import (
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
	"gopkg.in/yaml.v3"
)

// A maxTokens typed by hand into a model on any of magpie's dsh routes
// stays, not only on the last route written; and a sync that changes
// nothing writes no stash (each write drops every cache built on the
// files read). One record serves every route: written a route at a time,
// each write dropped the models of the routes before it.
func TestDshKeepsMaxTokensOnEveryRoute(t *testing.T) {
	syncHome(t)
	models := []catalog.Model{
		{ID: "relay/chat-model", Name: "Chat", Context: 1000000, Output: 16384},
		{ID: "relay/messages-model", Name: "Messages", Context: 1000000, Output: 16384, APIs: []string{"anthropic"}},
	}
	providers := &yaml.Node{Kind: yaml.MappingNode}
	put := func() {
		t.Helper()
		if err := dshPutProviders(providers, true, models, "http://127.0.0.1:1"); err != nil {
			t.Fatal(err)
		}
	}
	maxTokens := func(route, id string) *yaml.Node {
		t.Helper()
		ms := yamlKey(yamlKey(providers, route), "models")
		if ms == nil {
			t.Fatalf("no models on route %s", route)
		}
		for _, m := range ms.Content {
			if v := yamlKey(m, "id"); v != nil && v.Value == id {
				if mt := yamlKey(m, "maxTokens"); mt != nil {
					return mt
				}
			}
		}
		t.Fatalf("no maxTokens for %s on route %s", id, route)
		return nil
	}
	put()
	chat, msgs := dshRoute, dshRoute+"-anthropic"
	wantChat, wantMsgs := maxTokens(chat, "relay/chat-model").Value, maxTokens(msgs, "relay/messages-model").Value

	gen := filememo.Gen()
	put()
	if filememo.Gen() != gen {
		t.Error("a sync that changed nothing wrote the stash")
	}

	// typed by hand on each route: both stay
	maxTokens(chat, "relay/chat-model").Value = "1234"
	maxTokens(msgs, "relay/messages-model").Value = "5678"
	put()
	if got := maxTokens(chat, "relay/chat-model").Value; got != "1234" {
		t.Errorf("maxTokens typed on the Chat route = %s after a sync, want 1234 kept (magpie's %s)", got, wantChat)
	}
	if got := maxTokens(msgs, "relay/messages-model").Value; got != "5678" {
		t.Errorf("maxTokens typed on the Messages route = %s after a sync, want 5678 kept (magpie's %s)", got, wantMsgs)
	}
}

// A model magpie lists with no maxTokens (dshRouteMaxTokens) loses the one
// magpie wrote for it before, on every route, so dsh stops reserving it;
// one the user typed stays, as does a defaultMaxTokens set on the route.
func TestDshDropsItsOwnMaxTokensOnly(t *testing.T) {
	syncHome(t)
	models := []catalog.Model{
		{ID: "relay/chat-model", Name: "Chat", Context: 200000, Output: 100000},
		{ID: "relay/typed-model", Name: "Typed", Context: 200000, Output: 100000},
		{ID: "relay/messages-model", Name: "Messages", Context: 256000, Output: 128000, APIs: []string{"anthropic"}},
	}
	// what magpie wanted for them before, the half-a-window rule's
	outputsKept("dsh:routes", map[string]int{"relay/chat-model": 50000, "relay/typed-model": 50000, "relay/messages-model": 64000}, nil)
	chat, msgs := dshRoute, dshRoute+"-anthropic"
	providers := &yaml.Node{Kind: yaml.MappingNode}
	put := func() {
		t.Helper()
		if err := dshPutProviders(providers, true, models, "http://127.0.0.1:1"); err != nil {
			t.Fatal(err)
		}
	}
	model := func(route, id string) *yaml.Node {
		t.Helper()
		for _, m := range yamlKey(yamlKey(providers, route), "models").Content {
			if v := yamlKey(m, "id"); v != nil && v.Value == id {
				return m
			}
		}
		t.Fatalf("no %s on route %s", id, route)
		return nil
	}
	put()
	// the file as magpie wrote it before, with one typed by hand and a
	// route default the user set
	yamlSetKey(model(chat, "relay/chat-model"), "maxTokens", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "50000"})
	yamlSetKey(model(chat, "relay/typed-model"), "maxTokens", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "20000"})
	yamlSetKey(model(msgs, "relay/messages-model"), "maxTokens", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "64000"})
	yamlSetKey(yamlKey(providers, msgs), "defaultMaxTokens", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "8192"})
	put()
	for _, c := range []struct{ route, id, want string }{
		{chat, "relay/chat-model", ""},
		{chat, "relay/typed-model", "20000"},
		{msgs, "relay/messages-model", ""},
	} {
		got := ""
		if v := yamlKey(model(c.route, c.id), "maxTokens"); v != nil {
			got = v.Value
		}
		if got != c.want {
			t.Errorf("%s on %s: maxTokens %q after a sync, want %q", c.id, c.route, got, c.want)
		}
	}
	// a limit typed on a model magpie lists without one, after magpie has
	// written the file that way, is the user's too
	yamlSetKey(model(chat, "relay/chat-model"), "maxTokens", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "16000"})
	put()
	if v := yamlKey(model(chat, "relay/chat-model"), "maxTokens"); v == nil || v.Value != "16000" {
		t.Errorf("relay/chat-model: maxTokens %v typed after magpie listed none, want 16000 kept", v)
	}
	for route, want := range map[string]string{chat: "32768", msgs: "8192"} {
		if v := yamlKey(yamlKey(providers, route), "defaultMaxTokens"); v == nil || v.Value != want {
			t.Errorf("route %s: defaultMaxTokens %v, want %s", route, v, want)
		}
	}
}
