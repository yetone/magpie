package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// chamberSaved is magpie's provider as OpenChamber 2.11's provider form
// saves it (custom-provider-form.ts buildCustomProviderConfig): under
// providers, the package of the protocol picked in its API protocol menu,
// its name, the baseURL, and the models with no package of their own.
func chamberSaved(t *testing.T, path, pkg string, models ...string) {
	t.Helper()
	ms := map[string]any{}
	for _, m := range models {
		ms[m] = map[string]any{"modelID": m, "name": m}
	}
	if err := edit.SetJSON(path, edit.KV{Path: openCodeNativeKey, Value: map[string]any{
		"package": pkg, "name": "magpie", "settings": map[string]any{"baseURL": gatewayV1()}, "models": ms,
	}}); err != nil {
		t.Fatal(err)
	}
}

// ocJSONAt is the string at key of the JSON file at path.
func ocJSONAt(path, key string) string {
	v, _ := edit.GetJSON(path, key)
	return v
}

// addModel is `magpie provider set pr models=…` with one more model: the
// catalog changes, and every agent's file syncs.
func addModel(t *testing.T, id string) {
	t.Helper()
	p, err := provider.Find("pr")
	if err != nil {
		t.Fatal(err)
	}
	p.Models = append(p.Models, id)
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	live, _, _ := catalog.Live("pr")
	live = append(live, catalog.Model{ID: id, Context: 100000, Output: 8192})
	if err := catalog.SaveLive("pr", "https://example.test/v1", live); err != nil {
		t.Fatal(err)
	}
}

// 7up6666 on X, ati121 (#10762): OpenChamber 2.11, its OpenCode 2 bundled,
// set to OpenAI Responses for magpie's provider, saved
// providers.magpie.package "aisdk:@ai-sdk/openai"; the next model sync
// (`magpie provider set testvendor models=demo-one,demo-two`) wrote
// "aisdk:@ai-sdk/openai-compatible" over it, and a provider.magpie with
// npm "@ai-sdk/openai-compatible" beside it, so requests went back to
// /v1/chat/completions. The client's protocol stays through a model sync,
// a default model switched and a restart, for the OpenCode magpie can't
// tell the version of (the bundled one, as the reporter's) and an OpenCode
// 2 alike, and what magpie writes beside it follows it.
func TestOpenCodeKeepsTheClientsProtocol(t *testing.T) {
	for _, v := range []string{"", "2.0.4"} {
		t.Run("v="+v, func(t *testing.T) {
			home, _ := codexHome(t, "", "")
			protoCatalog(t)
			openCodeAt(t, v)
			cfg := filepath.Join(home, ".config")
			oc := opencode(home, cfg)
			if err := oc.Apply("model", "magpie/pr/gpt-6.1"); err != nil {
				t.Fatal(err)
			}
			chamberSaved(t, oc.Path, "aisdk:@ai-sdk/openai", "pr/gpt-6.1", "pr/claude-opus-5")
			edit.DelJSON(oc.Path, "provider.magpie")
			check := func(step string) {
				t.Helper()
				if p := ocJSONAt(oc.Path, openCodeNativeKey+".package"); p != "aisdk:@ai-sdk/openai" {
					t.Fatalf("%s: providers.magpie.package = %q\n%s", step, p, readFile(oc.Path))
				}
				if npm := ocJSONAt(oc.Path, "provider.magpie.npm"); edit.HasJSON(oc.Path, "provider.magpie") && npm != "@ai-sdk/openai" {
					t.Fatalf("%s: provider.magpie.npm = %q", step, npm)
				}
				if strings.Contains(readFile(oc.Path), "openai-compatible") {
					t.Fatalf("%s: Chat written back:\n%s", step, readFile(oc.Path))
				}
			}
			addModel(t, "demo-one")
			if err := oc.Sync(); err != nil {
				t.Fatal(err)
			}
			check("model sync")
			if !strings.Contains(readFile(oc.Path), "pr/demo-one") {
				t.Fatalf("the model synced isn't listed:\n%s", readFile(oc.Path))
			}
			writeFile(t, filepath.Join(cfg, "openchamber", "settings.json"), `{}`)
			if err := openChamber(home, cfg).Sync(); err != nil {
				t.Fatal(err)
			}
			check("OpenChamber's sync")
			if err := oc.Apply("model", "magpie/pr/claude-opus-5"); err != nil {
				t.Fatal(err)
			}
			check("default model switched")
			for range 2 { // restarted
				if err := opencode(home, cfg).Sync(); err != nil {
					t.Fatal(err)
				}
			}
			check("restart")
		})
	}
}

// Messages set in the client: the variants are in Anthropic's words, as
// they are when Messages is picked in magpie; Chat set in the client over
// magpie's each model's own: every model on Chat, none with a package of
// its own; a package of OpenCode 2's own stays as written; one the
// gateway doesn't serve goes back to magpie's.
func TestOpenCodeFollowsEachProtocol(t *testing.T) {
	home, _ := codexHome(t, "", "")
	protoCatalog(t)
	eachCatalog(t)
	openCodeAt(t, "2.0.4")
	oc := opencode(home, filepath.Join(home, ".config"))
	if err := oc.Apply("model", "magpie/pr/claude-opus-5"); err != nil {
		t.Fatal(err)
	}
	_, own := openCodePackagesIn(t, oc.Path)
	if own["anth/claude-opus-5"] != "aisdk:@ai-sdk/anthropic" {
		t.Fatalf("unpicked isn't each model's own: %v", own)
	}

	// Messages
	edit.SetJSON(oc.Path, edit.KV{Path: openCodeNativeKey + ".package", Value: "aisdk:@ai-sdk/anthropic"})
	if err := oc.Sync(); err != nil {
		t.Fatal(err)
	}
	pkg, vs := openCodeVariantsIn(t, oc.Path)
	if pkg != "aisdk:@ai-sdk/anthropic" ||
		vs["pr/claude-opus-5"]["max"] != `{"output_config":{"effort":"max"},"thinking":{"display":"summarized","type":"adaptive"}}` {
		t.Fatalf("Messages set in the client: %s %v", pkg, vs)
	}
	if _, own = openCodePackagesIn(t, oc.Path); own["anth/claude-opus-5"] != "" || own["resp/gpt-6.1"] != "" {
		t.Fatalf("a model on its own package beside the client's: %v", own)
	}

	// Chat, as OpenChamber saves it: no model with a package of its own
	chamberSaved(t, oc.Path, "aisdk:@ai-sdk/openai-compatible", "pr/claude-opus-5", "anth/claude-opus-5")
	if err := oc.Sync(); err != nil {
		t.Fatal(err)
	}
	pkg, own = openCodePackagesIn(t, oc.Path)
	if pkg != "aisdk:@ai-sdk/openai-compatible" || own["anth/claude-opus-5"] != "" || own["resp/gpt-6.1"] != "" {
		t.Fatalf("Chat set in the client: %s %v", pkg, own)
	}
	if _, vs = openCodeVariantsIn(t, oc.Path); vs["pr/claude-opus-5"]["max"] != `{"reasoningEffort":"max"}` {
		t.Fatalf("Chat's variants: %v", vs)
	}

	// OpenCode 2's own package for Responses, as written
	edit.SetJSON(oc.Path, edit.KV{Path: openCodeNativeKey + ".package", Value: "@opencode/ai/providers/openai"})
	if err := oc.Sync(); err != nil {
		t.Fatal(err)
	}
	if pkg, _ = openCodePackagesIn(t, oc.Path); pkg != "@opencode/ai/providers/openai" {
		t.Fatalf("OpenCode 2's own package: %s", pkg)
	}

	// one the gateway doesn't serve at /v1
	edit.SetJSON(oc.Path, edit.KV{Path: openCodeNativeKey + ".package", Value: "aisdk:@ai-sdk/google"})
	if err := oc.Sync(); err != nil {
		t.Fatal(err)
	}
	if pkg, own = openCodePackagesIn(t, oc.Path); pkg != "aisdk:@ai-sdk/openai-compatible" || own["anth/claude-opus-5"] != "aisdk:@ai-sdk/anthropic" {
		t.Fatalf("Google's package: %s %v", pkg, own)
	}
}

// A protocol picked in OpenCode's row is the user's word in magpie, over
// the client's: the file goes on it. Unpicked again, the package magpie
// wrote on the pick is magpie's, not the client's, and goes back to
// magpie's own.
func TestOpenCodeRowPickOverTheClient(t *testing.T) {
	home, _ := codexHome(t, "", "")
	protoCatalog(t)
	openCodeAt(t, "2.0.4")
	oc := opencode(home, filepath.Join(home, ".config"))
	if err := oc.Apply("model", "magpie/pr/gpt-6.1"); err != nil {
		t.Fatal(err)
	}
	chamberSaved(t, oc.Path, "aisdk:@ai-sdk/openai", "pr/gpt-6.1")
	if err := oc.Apply("protocol", "anthropic-messages"); err != nil {
		t.Fatal(err)
	}
	if pkg, _ := openCodePackagesIn(t, oc.Path); pkg != "aisdk:@ai-sdk/anthropic" {
		t.Fatalf("picked Messages over the client's Responses: %s", pkg)
	}
	if err := oc.Sync(); err != nil {
		t.Fatal(err)
	}
	if pkg, _ := openCodePackagesIn(t, oc.Path); pkg != "aisdk:@ai-sdk/anthropic" {
		t.Fatalf("picked, a sync: %s", pkg)
	}
	if err := oc.Apply("protocol", ""); err != nil {
		t.Fatal(err)
	}
	if pkg, _ := openCodePackagesIn(t, oc.Path); pkg != "aisdk:@ai-sdk/openai-compatible" {
		t.Fatalf("unpicked, magpie's Messages read as the client's: %s", pkg)
	}
}

// Where OpenCode finds magpie's models through its plugin, the plugin asks
// for the list in the words of the protocol the client set.
func TestOpenCodePluginFollowsTheClient(t *testing.T) {
	home, _ := codexHome(t, "", "")
	protoCatalog(t)
	openCodeAt(t, "2.0.5")
	oc := opencode(home, filepath.Join(home, ".config"))
	if err := oc.Apply("model", "magpie/pr/gpt-6.1"); err != nil {
		t.Fatal(err)
	}
	edit.SetJSON(oc.Path, edit.KV{Path: openCodeNativeKey + ".package", Value: "aisdk:@ai-sdk/anthropic"})
	if err := oc.Sync(); err != nil {
		t.Fatal(err)
	}
	if pkg, _ := openCodePackagesIn(t, oc.Path); pkg != "aisdk:@ai-sdk/anthropic" {
		t.Fatalf("Messages set in the client: %s", pkg)
	}
	src, _ := os.ReadFile(openCodePluginPath(oc.Path))
	if !strings.Contains(string(src), `"api":"anthropic-messages"`) {
		t.Fatalf("the plugin asks on another protocol: %.400s", src)
	}
}

// The forks keep the npm their user set for magpie's provider too: MiMo
// Code and DevEco Code.
func TestOpenCodeForksKeepTheirProtocol(t *testing.T) {
	home, _ := codexHome(t, "", "")
	protoCatalog(t)
	openCodeAt(t, "")
	cfg := filepath.Join(home, ".config")
	for _, a := range []*Agent{mimocode(home, cfg), deveco(home, cfg)} {
		if err := a.Apply("model", "magpie/pr/gpt-6.1"); err != nil {
			t.Fatal(a.ID, err)
		}
		edit.SetJSON(a.Path, edit.KV{Path: "provider.magpie.npm", Value: "@ai-sdk/openai"})
		addModel(t, "more-"+a.ID)
		if err := a.Sync(); err != nil {
			t.Fatal(a.ID, err)
		}
		if npm := ocJSONAt(a.Path, "provider.magpie.npm"); npm != "@ai-sdk/openai" || !strings.Contains(readFile(a.Path), "more-"+a.ID) {
			t.Fatalf("%s: npm %q\n%s", a.ID, npm, readFile(a.Path))
		}
	}
}

// Air's config of magpie's (magpie-opencode.json) keeps the npm its user
// set for magpie's provider.
func TestAirKeepsTheProtocolSet(t *testing.T) {
	home, dir := airHome(t, "/opt/bin/opencode")
	protoCatalog(t)
	a := air(home, filepath.Join(home, ".config"))
	if err := a.Apply("model", "magpie/pr/gpt-6.1"); err != nil {
		t.Fatal(err)
	}
	ocPath := filepath.Join(dir, "magpie-opencode.json")
	edit.SetJSON(ocPath, edit.KV{Path: "provider.magpie.npm", Value: "@ai-sdk/openai"})
	addModel(t, "more-air")
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if npm := ocJSONAt(ocPath, "provider.magpie.npm"); npm != "@ai-sdk/openai" || !strings.Contains(readFile(ocPath), "more-air") {
		t.Fatalf("Air: npm %q\n%s", npm, readFile(ocPath))
	}
}
