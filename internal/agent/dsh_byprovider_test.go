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

// A provider on two protocols gets a route for each, the protocol said
// after its name; a provider's id is put in a key dsh can't misread.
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
	ms[1].APIs = []string{string(provider.Responses)}
	ks := dshRouteKinds(ms)
	var names []string
	for _, k := range ks {
		names = append(names, k.key+"="+k.name)
	}
	if got := strings.Join(names, " "); got != "magpie-by-o=O magpie-by-o--responses=O · Responses magpie-by-routing-groups=Routing groups" {
		t.Errorf("kinds: %s", got)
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
