package agent

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// protoCatalog gives the sandbox an adaptive Claude, an older Claude
// that thinks on a budget, one whose output is under the budget of its
// top level, and a GPT with none.
func protoCatalog(t *testing.T) {
	t.Helper()
	if err := provider.Save(provider.Provider{ID: "pr", Name: "Pr", Chat: "https://example.test/v1", Key: "key",
		Models: []string{"claude-opus-5", "claude-sonnet-4-5", "small", "gpt-6.1"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("pr", "https://example.test/v1", []catalog.Model{
		{ID: "claude-opus-5", Efforts: []string{"low", "medium", "high", "xhigh", "max"}, Context: 200000, Output: 64000},
		{ID: "claude-sonnet-4-5", Efforts: []string{"low", "medium", "high"}, Context: 200000, Output: 64000},
		{ID: "small", Efforts: []string{"low", "high"}, Context: 100000, Output: 8192},
		{ID: "gpt-6.1", Efforts: []string{"none", "low", "high"}, Context: 400000, Output: 128000},
	}); err != nil {
		t.Fatal(err)
	}
}

// openCodeVariantsIn is each of magpie's models' variants under
// providers in the OpenCode config at path, by model, as OpenCode 2 reads
// them: id and the settings and body merged.
func openCodeVariantsIn(t *testing.T, path string) (pkg string, out map[string]map[string]string) {
	t.Helper()
	raw, ok := edit.GetJSON(path, openCodeNativeKey)
	if !ok {
		t.Fatalf("no %s", openCodeNativeKey)
	}
	var got struct {
		Package string `json:"package"`
		Models  map[string]struct {
			Variants []struct {
				ID       string         `json:"id"`
				Settings map[string]any `json:"settings"`
				Body     map[string]any `json:"body"`
			} `json:"variants"`
		} `json:"models"`
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	out = map[string]map[string]string{}
	for id, m := range got.Models {
		out[id] = map[string]string{}
		for _, v := range m.Variants {
			all := map[string]any{}
			for k, x := range v.Settings {
				all[k] = x
			}
			for k, x := range v.Body {
				all[k] = x
			}
			b, _ := json.Marshal(all)
			out[id][v.ID] = string(b)
		}
	}
	return got.Package, out
}

// gakiclin1 on X: "能不能设置 Agent 默认的请求协议" (can I set the
// protocol an agent asks on). OpenCode's row has a Protocol for OpenCode
// 2: each model's own (unpicked; a Chat provider's models are on Chat),
// Chat Completions, Responses or Messages, each a package of the AI SDK's
// that asks the gateway on that API. On Messages a level is
// asked in Anthropic's words, which OpenCode 2 sends as they are: an
// adaptive Claude adaptively at the level, any other on the level's
// budget under the output OpenCode asks for, none as thinking off, and no
// fast variant. A variant of the user's own stays through each pick, and
// magpie's of the protocol before go.
func TestOpenCodeProtocolPicked(t *testing.T) {
	home, _ := codexHome(t, "", "")
	protoCatalog(t)
	openCodeAt(t, "2.0.4") // the list in the file (openCodeDiscovers)
	oc := opencode(home, filepath.Join(home, ".config"))
	f := oc.Field("protocol")
	if f == nil || !f.Quiet {
		t.Fatalf("OpenCode's protocol field: %+v", f)
	}
	var values []string
	for _, o := range f.Options(nil) {
		values = append(values, o.Value)
	}
	if !slices.Equal(values, []string{"", "openai-completions", "openai-responses", "anthropic-messages"}) || f.Get() != "" {
		t.Fatalf("offered %q, at %q", values, f.Get())
	}
	if err := oc.Apply("model", "magpie/pr/claude-opus-5"); err != nil {
		t.Fatal(err)
	}
	pkg, vs := openCodeVariantsIn(t, oc.Path)
	if pkg != "aisdk:@ai-sdk/openai-compatible" || vs["pr/gpt-6.1"]["high"] != `{"reasoningEffort":"high"}` {
		t.Fatalf("unpicked, a Chat provider's models aren't on Chat: %s %v", pkg, vs)
	}

	// the user's own: a variant of theirs, one of magpie's levels raised
	mine := `{"id":"mine","body":{"thinking":{"type":"enabled","budget_tokens":2000}}}`
	raised := `{"id":"high","body":{"thinking":{"type":"enabled","budget_tokens":30000}}}`
	if err := edit.SetJSON(oc.Path, edit.KV{Path: openCodeNativeKey + ".models.pr/small.variants", Value: json.RawMessage(`[` + mine + `]`)},
		edit.KV{Path: openCodeNativeKey + ".models.pr/claude-sonnet-4-5.variants", Value: json.RawMessage(`[` + raised + `]`)}); err != nil {
		t.Fatal(err)
	}

	if err := oc.Apply("protocol", "anthropic-messages"); err != nil {
		t.Fatal(err)
	}
	if f.Get() != "anthropic-messages" {
		t.Fatalf("picked, reads %q", f.Get())
	}
	pkg, vs = openCodeVariantsIn(t, oc.Path)
	want := map[string]map[string]string{
		"pr/claude-opus-5": {
			"low":   `{"output_config":{"effort":"low"},"thinking":{"display":"summarized","type":"adaptive"}}`,
			"xhigh": `{"output_config":{"effort":"xhigh"},"thinking":{"display":"summarized","type":"adaptive"}}`,
			"max":   `{"output_config":{"effort":"max"},"thinking":{"display":"summarized","type":"adaptive"}}`,
		},
		"pr/claude-sonnet-4-5": {
			"low":    `{"thinking":{"budget_tokens":4096,"type":"enabled"}}`,
			"medium": `{"thinking":{"budget_tokens":10000,"type":"enabled"}}`,
			"high":   `{"thinking":{"budget_tokens":30000,"type":"enabled"}}`, // theirs
		},
		"pr/small": {
			"low":  `{"thinking":{"budget_tokens":4096,"type":"enabled"}}`,
			"high": `{"thinking":{"budget_tokens":8191,"type":"enabled"}}`,
			"mine": `{"thinking":{"budget_tokens":2000,"type":"enabled"}}`,
		},
		"pr/gpt-6.1": {
			"none": `{"thinking":{"type":"disabled"}}`,
			"low":  `{"thinking":{"budget_tokens":4096,"type":"enabled"}}`,
			"high": `{"thinking":{"budget_tokens":24000,"type":"enabled"}}`,
		},
	}
	if pkg != "aisdk:@ai-sdk/anthropic" {
		t.Fatalf("Messages' package: %s", pkg)
	}
	for id, w := range want {
		for v, body := range w {
			if vs[id][v] != body {
				t.Errorf("%s#%s: %s, want %s", id, v, vs[id][v], body)
			}
		}
	}
	for id, m := range vs {
		for v := range m {
			if strings.Contains(m[v], "reasoningEffort") {
				t.Errorf("%s#%s on Messages: %s", id, v, m[v])
			}
		}
	}
	// a model Codex's /fast is asked of has no fast variant on Messages
	// (service_tier is OpenAI's), and keeps them on Responses
	fast := catalog.Model{ID: "gpt-6.1", Efforts: []string{"low", "high"}, CodexFast: true}
	if b, _ := json.Marshal(openCodeModelVariants(fast, openCodeMessages)); strings.Contains(string(b), "fast") || strings.Contains(string(b), "service_tier") {
		t.Errorf("fast on Messages: %s", b)
	}
	if b, _ := json.Marshal(openCodeModelVariants(fast, openCodeResponses)); !strings.Contains(string(b), `"high-fast"`) {
		t.Errorf("no fast on Responses: %s", b)
	}
	if got := oc.Picks(*oc.Field("effort"), map[string]string{"model": "magpie/pr/gpt-6.1"}); len(got) != 3 {
		t.Errorf("gpt-6.1's levels on Messages: %+v", got)
	}

	// settled: syncs write nothing, OpenChamber's included
	writeFile(t, filepath.Join(home, ".config", "openchamber", "settings.json"), `{}`)
	ch := openChamber(home, filepath.Join(home, ".config"))
	var wrote []string
	if err := edit.Filtered(func(p string, b []byte) []byte { wrote = append(wrote, p); return b }, func() error {
		for range 2 {
			if err := oc.Sync(); err != nil {
				return err
			}
			if err := ch.Sync(); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(wrote) > 0 {
		t.Fatalf("syncs wrote %v", wrote)
	}

	// Responses: magpie's Messages variants go, the user's stay
	if err := oc.Apply("protocol", "openai-responses"); err != nil {
		t.Fatal(err)
	}
	pkg, vs = openCodeVariantsIn(t, oc.Path)
	if pkg != "aisdk:@ai-sdk/openai" || vs["pr/gpt-6.1"]["high"] != `{"reasoningEffort":"high"}` ||
		vs["pr/claude-opus-5"]["max"] != `{"reasoningEffort":"max"}` || vs["pr/small"]["mine"] == "" ||
		vs["pr/claude-sonnet-4-5"]["high"] != `{"thinking":{"budget_tokens":30000,"type":"enabled"}}` {
		t.Fatalf("on Responses: %s %v", pkg, vs)
	}
	for _, back := range []string{"openai-completions", ""} {
		if err := oc.Apply("protocol", back); err != nil {
			t.Fatal(err)
		}
		if pkg, vs = openCodeVariantsIn(t, oc.Path); pkg != "aisdk:@ai-sdk/openai-compatible" || vs["pr/claude-opus-5"]["max"] != `{"reasoningEffort":"max"}` {
			t.Fatalf("back on %q: %s %v", back, pkg, vs)
		}
		if f.Get() != back {
			t.Fatalf("picked %q, reads %q", back, f.Get())
		}
	}
	if err := oc.Apply("protocol", "google-generative-ai"); err == nil {
		t.Fatal("a protocol OpenCode isn't offered was taken")
	}
}

// OpenCode 1, or one not known, isn't offered a protocol, and a pick made
// for an OpenCode 2 before doesn't reach its file: OpenCode 1 reads a
// variant's options in other words, and it stays on Chat.
func TestOpenCode1HasNoProtocol(t *testing.T) {
	home, _ := codexHome(t, "", "")
	protoCatalog(t)
	stash(map[string]string{"opencode.protocol": "anthropic-messages"})
	for _, v := range []string{"1.18.0", ""} {
		openCodeAt(t, v)
		oc := opencode(home, filepath.Join(home, ".config"))
		f := oc.Field("protocol")
		if opts := f.Options(nil); opts != nil || f.Get() != "" {
			t.Fatalf("OpenCode %q offered %+v at %q", v, opts, f.Get())
		}
		if err := oc.Apply("model", "magpie/pr/claude-opus-5"); err != nil {
			t.Fatal(err)
		}
		if npm, _ := edit.GetJSON(oc.Path, "provider.magpie.npm"); npm != "@ai-sdk/openai-compatible" {
			t.Fatalf("OpenCode %q's provider: %s", v, npm)
		}
	}
}

// Where OpenCode finds magpie's models itself, its plugin asks for them on
// the protocol picked, and the gateway's list has that protocol's
// variants.
func TestOpenCodePluginAsksOnTheProtocol(t *testing.T) {
	codexHome(t, "", "")
	protoCatalog(t)
	block := magpieProviderJSONOn("opencode", "opencode", "http://127.0.0.1:1", "anthropic-messages")
	if src := openCodePluginFor(block); !strings.Contains(src, `"api":"anthropic-messages"`) {
		t.Fatalf("the plugin doesn't say its protocol: %.300s", src)
	}
	if src := openCodePluginFor(magpieProviderJSONOn("opencode", "opencode", "http://127.0.0.1:1", "")); !strings.Contains(src, `"api":""`) {
		t.Fatalf("Chat's plugin: %.300s", src)
	}
	// the plugin, as OpenCode 2 runs it, asks for Messages' list
	if node, err := exec.LookPath("node"); err == nil {
		plugin := filepath.Join(t.TempDir(), "magpie-models.mjs")
		if err := os.WriteFile(plugin, []byte(openCodePluginFor(block)), 0o644); err != nil {
			t.Fatal(err)
		}
		served, _ := json.Marshal(map[string]any{
			"opencode2":                    map[string]any{"models": []any{map[string]any{"id": "live/chat", "entry": map[string]any{"name": "Chat's"}}}},
			"opencode2@anthropic-messages": map[string]any{"models": []any{map[string]any{"id": "live/msg", "entry": map[string]any{"name": "Messages'"}}}},
		})
		abs, _ := filepath.Abs(filepath.Join("testdata", "opencode", "drive-plugin.mjs"))
		cmd := exec.Command(node, abs, plugin, "v2-up")
		cmd.Env = append(os.Environ(), "MAGPIE_SERVED="+string(served))
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), `"live/msg"`) || strings.Contains(string(out), "live/chat") {
			t.Fatalf("the plugin on Messages: %v\n%s", err, out)
		}
	}
	find := func(list []gateway.OpenCodeModel, id string) string {
		for _, m := range list {
			if m.ID == id {
				b, _ := json.Marshal(m.Entry)
				return string(b)
			}
		}
		t.Fatalf("no %s", id)
		return ""
	}
	if e := find(openCodeServed(true, "anthropic-messages"), "pr/gpt-6.1"); !strings.Contains(e, `"thinking":{"type":"disabled"}`) || strings.Contains(e, "fast") {
		t.Fatalf("Messages' gpt-6.1: %s", e)
	}
	if e := find(openCodeServed(true, "nonsense"), "pr/gpt-6.1"); !strings.Contains(e, `"reasoningEffort":"high"`) {
		t.Fatalf("an unknown api isn't Chat's: %s", e)
	}
}

// eachCatalog gives the sandbox a model on each API: GPT on a provider
// serving Responses alone, a Claude on one serving Messages alone, a
// Gemini on Gemini's API and a model on Chat.
func eachCatalog(t *testing.T) {
	t.Helper()
	for _, p := range []provider.Provider{
		{ID: "resp", Name: "Resp", Key: "k", Responses: "http://127.0.0.1:1/v1", Models: []string{"gpt-6.1"}},
		{ID: "anth", Name: "Anth", Key: "k", Anthropic: "http://127.0.0.1:1", Models: []string{"claude-opus-5"}},
		{ID: "gem", Name: "Gem", Key: "k", Gemini: "http://127.0.0.1:1/v1beta", Models: []string{"gemini-3-flash"}},
		{ID: "chat", Name: "Chat", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"glm-5"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	for id, m := range map[string]catalog.Model{
		"resp": {ID: "gpt-6.1", Efforts: []string{"none", "low", "high"}, Context: 400000, Output: 128000},
		"anth": {ID: "claude-opus-5", Efforts: []string{"low", "high", "max"}, Context: 200000, Output: 64000},
		"gem":  {ID: "gemini-3-flash", Efforts: []string{"low", "high"}, Context: 1000000, Output: 65536},
		"chat": {ID: "glm-5", Efforts: []string{"low", "high"}, Context: 200000, Output: 64000},
	} {
		base := map[string]string{"resp": "http://127.0.0.1:1/v1", "anth": "http://127.0.0.1:1", "gem": "http://127.0.0.1:1/v1beta", "chat": "http://127.0.0.1:1/v1"}[id]
		if err := catalog.SaveLive(id, base, []catalog.Model{m}); err != nil {
			t.Fatal(err)
		}
	}
}

// openCodePackagesIn is magpie's provider's package under providers in
// the OpenCode config at path, and each model's own where it has one.
func openCodePackagesIn(t *testing.T, path string) (string, map[string]string) {
	t.Helper()
	raw, _ := edit.GetJSON(path, openCodeNativeKey)
	var got struct {
		Package string `json:"package"`
		Models  map[string]struct {
			Package string `json:"package"`
		} `json:"models"`
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for id, m := range got.Models {
		out[id] = m.Package
	}
	return got.Package, out
}

// lcy257 on X: OpenCode on magpie asked every model on the one protocol
// picked, so the gateway translated most of them. Unpicked, OpenCode 2
// asks each model on the API its provider serves it on, as Pi does: the
// provider stays on Chat, a model served on Responses names @ai-sdk/openai
// and one on Messages @ai-sdk/anthropic, each with its variants in that
// package's words; a Gemini, and a Chat model, stay on the provider's. A
// pick of one protocol, Chat's included, asks every model on it.
func TestOpenCodeEachModelOnItsOwnAPI(t *testing.T) {
	home, _ := codexHome(t, "", "")
	eachCatalog(t)
	openCodeAt(t, "2.0.4") // the list in the file
	oc := opencode(home, filepath.Join(home, ".config"))
	if err := oc.Apply("model", "magpie/anth/claude-opus-5"); err != nil {
		t.Fatal(err)
	}
	if got := oc.Field("protocol").Get(); got != "" {
		t.Fatalf("unpicked reads %q", got)
	}
	pkg, own := openCodePackagesIn(t, oc.Path)
	want := map[string]string{
		"resp/gpt-6.1":       "aisdk:@ai-sdk/openai",
		"anth/claude-opus-5": "aisdk:@ai-sdk/anthropic",
		"gem/gemini-3-flash": "",
		"chat/glm-5":         "",
	}
	if pkg != "aisdk:@ai-sdk/openai-compatible" {
		t.Fatalf("the provider's package: %s", pkg)
	}
	for id, w := range want {
		if own[id] != w {
			t.Errorf("%s's package: %q, want %q", id, own[id], w)
		}
	}
	_, vs := openCodeVariantsIn(t, oc.Path)
	if vs["anth/claude-opus-5"]["high"] != `{"output_config":{"effort":"high"},"thinking":{"display":"summarized","type":"adaptive"}}` ||
		vs["resp/gpt-6.1"]["high"] != `{"reasoningEffort":"high"}` || vs["chat/glm-5"]["high"] != `{"reasoningEffort":"high"}` ||
		vs["gem/gemini-3-flash"]["high"] != `{"reasoningEffort":"high"}` {
		t.Fatalf("variants in each model's package's words: %v", vs)
	}
	// the levels the effort row offers are the model's package's
	if got := oc.Picks(*oc.Field("effort"), map[string]string{"model": "magpie/anth/claude-opus-5"}); len(got) != 3 {
		t.Errorf("claude-opus-5's levels: %+v", got)
	}

	// one protocol picked: every model on it, none naming its own
	for _, p := range []struct{ pick, pkg string }{
		{"openai-completions", "aisdk:@ai-sdk/openai-compatible"},
		{"anthropic-messages", "aisdk:@ai-sdk/anthropic"},
		{"openai-responses", "aisdk:@ai-sdk/openai"},
	} {
		if err := oc.Apply("protocol", p.pick); err != nil {
			t.Fatal(err)
		}
		pkg, own := openCodePackagesIn(t, oc.Path)
		if pkg != p.pkg {
			t.Errorf("%s: the provider's package %s", p.pick, pkg)
		}
		for id, o := range own {
			if o != "" {
				t.Errorf("%s: %s names %s", p.pick, id, o)
			}
		}
	}

	// found by OpenCode itself: the plugin asks for each model's own,
	// and the gateway's list has each model's package; OpenCode 1's stays
	// on Chat
	block := magpieProviderJSONOn("opencode", "opencode", "http://127.0.0.1:1", openCodeEach)
	if src := openCodePluginFor(block); !strings.Contains(src, `"api":"each"`) {
		t.Fatalf("the plugin doesn't ask for each model's own: %.300s", src)
	}
	entry := func(two bool, id string) string {
		for _, m := range openCodeServed(two, "each") {
			if m.ID == id {
				b, _ := json.Marshal(m.Entry)
				return string(b)
			}
		}
		t.Fatalf("no %s", id)
		return ""
	}
	if e := entry(true, "anth/claude-opus-5"); !strings.Contains(e, `"package":"aisdk:@ai-sdk/anthropic"`) || !strings.Contains(e, `"adaptive"`) {
		t.Errorf("OpenCode 2's claude-opus-5: %s", e)
	}
	if e := entry(true, "chat/glm-5"); strings.Contains(e, `"package"`) {
		t.Errorf("OpenCode 2's glm-5: %s", e)
	}
	if e := entry(false, "anth/claude-opus-5"); strings.Contains(e, "@ai-sdk/anthropic") || !strings.Contains(e, `"reasoningEffort":"high"`) {
		t.Errorf("OpenCode 1's claude-opus-5: %s", e)
	}
	// the plugin, as OpenCode 2 runs it, gives each model its package
	if node, err := exec.LookPath("node"); err == nil {
		plugin := filepath.Join(t.TempDir(), "magpie-models.mjs")
		if err := os.WriteFile(plugin, []byte(openCodePluginFor(block)), 0o644); err != nil {
			t.Fatal(err)
		}
		served, _ := json.Marshal(map[string]any{
			"opencode2@each": map[string]any{"models": []any{
				map[string]any{"id": "live/msg", "entry": map[string]any{"name": "Messages'", "package": "aisdk:@ai-sdk/anthropic"}},
				map[string]any{"id": "live/chat", "entry": map[string]any{"name": "Chat's"}},
			}},
		})
		abs, _ := filepath.Abs(filepath.Join("testdata", "opencode", "drive-plugin.mjs"))
		cmd := exec.Command(node, abs, plugin, "v2-up")
		cmd.Env = append(os.Environ(), "MAGPIE_SERVED="+string(served))
		out, err := cmd.CombinedOutput()
		var got map[string]struct {
			Package string `json:"package"`
		}
		if err != nil || json.Unmarshal(out, &got) != nil || got["live/msg"].Package != "aisdk:@ai-sdk/anthropic" || got["live/chat"].Package != "" {
			t.Fatalf("the plugin on each model's own: %v\n%s", err, out)
		}
	}
}

// A protocol picked before each model's own came stays picked: Messages
// and Responses as they were, and OpenCode 1 on Chat whatever is picked.
func TestOpenCodePickedProtocolKept(t *testing.T) {
	home, _ := codexHome(t, "", "")
	eachCatalog(t)
	openCodeAt(t, "2.0.4")
	stash(map[string]string{"opencode.protocol": "openai-responses"})
	oc := opencode(home, filepath.Join(home, ".config"))
	if err := oc.Apply("model", "magpie/anth/claude-opus-5"); err != nil {
		t.Fatal(err)
	}
	pkg, own := openCodePackagesIn(t, oc.Path)
	if pkg != "aisdk:@ai-sdk/openai" || own["anth/claude-opus-5"] != "" || oc.Field("protocol").Get() != "openai-responses" {
		t.Fatalf("Responses picked before: %s %v", pkg, own)
	}
}

// openCodeServed is the gateway's OpenCode list for a plugin that doesn't
// say which app started its OpenCode.
func openCodeServed(two bool, api string) []gateway.OpenCodeModel {
	_, l := gateway.OpenCodeModels("", two, api)
	return l
}
