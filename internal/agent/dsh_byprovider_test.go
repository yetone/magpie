package agent

import (
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// Kanade_01022 on X: 所以dsh…什么时候适配？ With Provider before model
// names, dsh's picker gets a heading per provider: dsh heads its models by
// route (its desktop app's model menu and /model), so magpie writes a
// route per provider and protocol, named by the provider, in its list's
// order. The ids stay, the start moves to its model's route and back when
// the mode is turned off, and the user's own route stays put.
func TestDshRouteAProviderWithProviderFirst(t *testing.T) {
	home, dir, web := dshProtocolHome(t)
	dshKeyFixture(dir)
	os.WriteFile(web, []byte("# Your patch layer for this dsh profile.\n"+dshMineRow), 0o644)
	if err := provider.SetSuffixMode(provider.SuffixFirst); err != nil {
		t.Fatal(err)
	}
	a := dsh(home)
	f := a.Field("model")
	if err := f.Set("magpie/resp/gpt-5.5"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(web)
	s := string(b)
	ps := dshPiProviders(t, web)
	for key, want := range map[string]struct {
		api, name string
		models    []string
	}{
		"magpie-by-deepseek":        {"openai-completions", "DeepSeek", []string{"deepseek/pro", "deepseek/flash"}},
		"magpie-by-resp--responses": {"openai-responses", "Resp", []string{"resp/gpt-5.5"}},
		"magpie-by-anth--anthropic": {"anthropic-messages", "Anth", []string{"anth/claude-sonnet-5"}},
	} {
		r, ok := ps[key]
		if !ok {
			t.Fatalf("no route %s:\n%s", key, s)
		}
		if r.API != want.api || r.DisplayName != want.name || r.APIKeyEnv != dshKeyRef {
			t.Errorf("%s: %+v", key, r)
		}
		if got := dshRouteModelIDs(r); strings.Join(got, ",") != strings.Join(want.models, ",") {
			t.Errorf("%s lists %v, want %v", key, got, want.models)
		}
	}
	for _, k := range dshKinds {
		if _, ok := ps[k.key]; ok {
			t.Errorf("magpie's route by protocol %s is still there:\n%s", k.key, s)
		}
	}
	if _, ok := ps["mine"]; !ok {
		t.Fatalf("the user's own route went:\n%s", s)
	}
	// dsh lists the routes in the order its config has them: magpie's in
	// its list's order, one after another
	at := func(k string) int { return strings.Index(s, "\n      "+k+":\n") }
	if !(at("magpie-by-deepseek") < at("magpie-by-resp--responses") && at("magpie-by-resp--responses") < at("magpie-by-anth--anthropic")) {
		t.Errorf("routes out of the list's order:\n%s", s)
	}
	if !strings.Contains(s, "    provider: magpie-by-resp--responses\n") || f.Get() != "magpie/resp/gpt-5.5" || a.Check() != "" {
		t.Fatalf("start: get %q, check %q\n%s", f.Get(), a.Check(), s)
	}
	if err := a.Field("effort").Set("high"); err != nil {
		t.Fatal(err)
	}
	if a.Field("effort").Get() != "high" || a.Check() != "" {
		b, _ = os.ReadFile(web)
		t.Fatalf("effort on a provider's route: %q, check %q\n%s", a.Field("effort").Get(), a.Check(), b)
	}
	// turned off: magpie's routes by protocol again, the start with its
	// model, the provider's routes gone
	if err := provider.SetSuffixMode(provider.SuffixOn); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(web)
	s = string(b)
	if strings.Contains(s, dshByPrefix) || !strings.Contains(s, "      magpie-responses:\n") || !strings.Contains(s, "    provider: magpie-responses\n") || f.Get() != "magpie/resp/gpt-5.5" || a.Check() != "" {
		t.Fatalf("turned off: get %q, check %q\n%s", f.Get(), a.Check(), s)
	}
	// and on again, by Sync alone
	if err := provider.SetSuffixMode(provider.SuffixFirst); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(web)
	s = string(b)
	if !strings.Contains(s, "    provider: magpie-by-resp--responses\n") || strings.Contains(s, "      magpie-responses:\n") || a.Check() != "" {
		t.Fatalf("turned on again: check %q\n%s", a.Check(), s)
	}
	// Disconnect takes every route of magpie's out, the user's stays
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(web)
	if s := string(b); strings.Contains(s, "magpie") || !strings.Contains(s, "      mine:\n") {
		t.Fatalf("disconnect:\n%s", s)
	}
}

// A provider whose models are best on two protocols gets one route, on
// the one every model takes; a provider's id is put in a key dsh can't
// misread.
func TestDshRouteKindsByProvider(t *testing.T) {
	if got := dshSlug("Office/Codex.v2"); got != "office-codex-v2" {
		t.Errorf("slug %q", got)
	}
	for key, api := range map[string]string{
		"magpie-by-x":              "openai-completions",
		"magpie-by-x--responses":   "openai-responses",
		"magpie-by-x-y--anthropic": "anthropic-messages",
		"magpie-by-routing-groups": "openai-completions",
	} {
		if k := dshKindOf(key); k == nil || k.api != api || k.key != key {
			t.Errorf("%s: %+v", key, k)
		}
	}
	for _, key := range []string{"magpie-by-", "magpie-mine", "mine"} {
		if isDshRoute(key) {
			t.Errorf("%s taken for magpie's", key)
		}
	}
	ms := dshModelsHeaded([][3]string{
		{"o/a", "O", "o"}, {"o/b", "O", "o"}, {"g/1", dshGroupsHeading, ""},
	})
	ms[0].Endpoints = []string{"/v1/chat/completions", "/v1/responses"}
	ms[1].APIs, ms[1].Endpoints = []string{string(provider.Responses)}, []string{"/v1/chat/completions", "/v1/responses"}
	ks := dshRouteKinds(dshAskedAll(ms, false))
	var names []string
	for _, k := range ks {
		names = append(names, k.key+"="+k.name)
	}
	if got := strings.Join(names, " "); got != "magpie-by-o--responses=O magpie-by-routing-groups=Routing groups" {
		t.Errorf("kinds: %s", got)
	}
}

// The API a heading's one route speaks (dshHeadingAPIs): one every model
// takes as it is, the one most are best on, else Chat.
func TestDshHeadingAPIs(t *testing.T) {
	chat, resp, msgs := "/v1/chat/completions", "/v1/responses", "/v1/messages"
	m := func(best string, relayed ...string) catalog.Model {
		var apis []string
		if best != "" {
			apis = []string{best}
		}
		return catalog.Model{APIs: apis, Endpoints: relayed}
	}
	for name, c := range map[string]struct {
		ms   []catalog.Model
		want string
	}{
		"each relayed on every API, most best on Messages":              {[]catalog.Model{m("responses", chat, resp, msgs), m("anthropic", chat, resp, msgs), m("anthropic", chat, resp, msgs), m("chat", chat, resp, msgs)}, "anthropic"},
		"a tie goes to Responses before Messages and Chat":              {[]catalog.Model{m("responses", chat, resp, msgs), m("anthropic", chat, resp, msgs), m("chat", chat, resp, msgs)}, "responses"},
		"Chat-only and Messages-only share nothing":                     {[]catalog.Model{m("chat", chat), m("anthropic", msgs)}, ""},
		"a Responses-only sign-in over Chat models that take Responses": {[]catalog.Model{m("responses", resp), m("chat", chat, resp), m("chat", chat, resp)}, "responses"},
		"one translated anyway has no say":                              {[]catalog.Model{m("anthropic", msgs), m("")}, "anthropic"},
		"Gemini's where every model is on it":                           {[]catalog.Model{{APIs: []string{"gemini", "anthropic"}}, {APIs: []string{"gemini"}}}, "gemini"},
		"Gemini's beside a Chat model goes on Chat":                     {[]catalog.Model{{APIs: []string{"gemini"}}, m("chat", chat)}, ""},
		"all translated anyway go on Chat":                              {[]catalog.Model{m(""), m("")}, ""},
	} {
		if got := strings.Join(dshHeadingAPIs(c.ms), ","); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// dshModelsHeaded are models of id, heading and heading key.
func dshModelsHeaded(rows [][3]string) []catalog.Model {
	out := make([]catalog.Model, len(rows))
	for i, r := range rows {
		out[i] = catalog.Model{ID: r[0], Heading: r[1], HeadingKey: r[2]}
	}
	return out
}

// Kanade_01022 on X, after v0.1.5626: a provider that speaks several
// protocols still showed as several headings in dsh's picker, "Relay",
// "Relay · Responses" and "Relay · Anthropic", and a vendor added to magpie
// twice, once by its OpenAI-compatible URL and once by its Anthropic one,
// as two "DeepSeek" headings. One provider is one heading: every model of
// the name the prefix says goes on one route, whatever protocol each is
// best on (llm-pi-ai has no api of a model's own), and the gateway asks
// each upstream on its own. The ids, the start and its effort stay.
func TestDshOneHeadingPerProvider(t *testing.T) {
	home, dir, web := dshRouteHome(t)
	for _, p := range []provider.Provider{
		// one relay on all three of OpenAI's and Anthropic's protocols:
		// its GPT is best on Responses, its Claude on Messages
		{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Responses: "http://127.0.0.1:1/v1", Anthropic: "http://127.0.0.1:1", Models: []string{"gpt-5.5", "claude-sonnet-5", "glm-5.3"}},
		// DeepSeek again, by its Anthropic-compatible URL
		{ID: "deepseek-anthropic", Name: "DeepSeek", Key: "k", Anthropic: "http://127.0.0.1:1/anthropic", Models: []string{"deepseek-v4"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := catalog.SaveLive("relay", "http://127.0.0.1:1/v1", []catalog.Model{{ID: "gpt-5.5"}, {ID: "claude-sonnet-5", Efforts: []string{"low", "high", "max"}}, {ID: "glm-5.3"}}); err != nil {
		t.Fatal(err)
	}
	dshKeyFixture(dir)
	os.WriteFile(web, []byte("# Your patch layer for this dsh profile.\n"+dshMineRow), 0o644)
	if err := provider.SetSuffixMode(provider.SuffixFirst); err != nil {
		t.Fatal(err)
	}
	a := dsh(home)
	f := a.Field("model")
	if err := f.Set("magpie/relay/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(web)
	s := string(b)
	ps := dshPiProviders(t, web)
	byName := map[string]string{}
	for key, r := range ps {
		if !isDshRoute(key) {
			continue
		}
		if was, ok := byName[r.DisplayName]; ok {
			t.Errorf("two routes headed %q: %s and %s", r.DisplayName, was, key)
		}
		byName[r.DisplayName] = key
	}
	for name, want := range map[string][]string{
		"DeepSeek": {"deepseek/pro", "deepseek/flash", "deepseek-anthropic/deepseek-v4"},
		"Relay":    {"relay/gpt-5.5", "relay/claude-sonnet-5", "relay/glm-5.3"},
	} {
		key, ok := byName[name]
		if !ok {
			t.Fatalf("no route headed %q: %v\n%s", name, byName, s)
		}
		if got := dshRouteModelIDs(ps[key]); strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s (%s) lists %v, want %v", name, key, got, want)
		}
	}
	if len(byName) != 2 {
		t.Errorf("headings %v, want DeepSeek and Relay alone\n%s", byName, s)
	}
	if !strings.Contains(s, "    provider: "+byName["Relay"]+"\n") || f.Get() != "magpie/relay/claude-sonnet-5" || a.Check() != "" {
		t.Fatalf("start: get %q, check %q\n%s", f.Get(), a.Check(), s)
	}
	if err := a.Field("effort").Set("high"); err != nil {
		t.Fatal(err)
	}
	if a.Field("effort").Get() != "high" || a.Check() != "" {
		b, _ = os.ReadFile(web)
		t.Fatalf("effort: %q, check %q\n%s", a.Field("effort").Get(), a.Check(), b)
	}
}

// #9102 (ManTouMT), as the reporter met it: a maxTokens typed into
// cordis.patch.yml on one of magpie's models stays through a sync that
// turns Provider before model names on, and back off.
func TestDshProviderFirstKeepsATypedMaxTokens(t *testing.T) {
	home, dir, web := dshRouteHome(t)
	dshKeyFixture(dir)
	os.WriteFile(web, []byte("# Your patch layer for this dsh profile.\n"+dshMineRow), 0o644)
	a := dsh(home)
	if err := a.Field("model").Set("magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(web)
	at := "          - id: deepseek/pro\n"
	if !strings.Contains(string(b), at) {
		t.Fatalf("no deepseek/pro to type into:\n%s", b)
	}
	os.WriteFile(web, []byte(strings.Replace(string(b), at, at+"            maxTokens: 12000\n", 1)), 0o644)
	typed := func(route, when string) {
		t.Helper()
		b, _ := os.ReadFile(web)
		r, ok := dshPiProviders(t, web)[route]
		if !ok {
			t.Fatalf("%s: no route %s:\n%s", when, route, b)
		}
		for _, m := range r.Models {
			if m.ID == "deepseek/pro" {
				if m.MaxTokens != 12000 {
					t.Fatalf("%s: deepseek/pro maxTokens %d on %s, want the 12000 typed:\n%s", when, m.MaxTokens, route, b)
				}
				return
			}
		}
		t.Fatalf("%s: deepseek/pro isn't on %s:\n%s", when, route, b)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	typed(dshRoute, "a sync")
	if err := provider.SetSuffixMode(provider.SuffixFirst); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	typed("magpie-by-deepseek", "Provider before model names on")
	if err := provider.SetSuffixMode(provider.SuffixOn); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	typed(dshRoute, "Provider before model names off")
}
