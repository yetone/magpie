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
// 2: Chat Completions as before, Responses or Messages, each a package of
// the AI SDK's that asks the gateway on that API. On Messages a level is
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
	if !slices.Equal(values, []string{"", "openai-responses", "anthropic-messages"}) || f.Get() != "" {
		t.Fatalf("offered %q, at %q", values, f.Get())
	}
	if err := oc.Apply("model", "magpie/pr/claude-opus-5"); err != nil {
		t.Fatal(err)
	}
	pkg, vs := openCodeVariantsIn(t, oc.Path)
	if pkg != "aisdk:@ai-sdk/openai-compatible" || vs["pr/gpt-6.1"]["high"] != `{"reasoningEffort":"high"}` {
		t.Fatalf("unpicked isn't Chat as before: %s %v", pkg, vs)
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
	if err := oc.Apply("protocol", ""); err != nil {
		t.Fatal(err)
	}
	if pkg, _ = openCodeVariantsIn(t, oc.Path); pkg != "aisdk:@ai-sdk/openai-compatible" {
		t.Fatalf("back on Chat: %s", pkg)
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
	if src := openCodePluginFor(magpieProviderJSONAt("opencode", "opencode", "http://127.0.0.1:1")); !strings.Contains(src, `"api":""`) {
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
	if e := find(gateway.OpenCodeModels(true, "anthropic-messages"), "pr/gpt-6.1"); !strings.Contains(e, `"thinking":{"type":"disabled"}`) || strings.Contains(e, "fast") {
		t.Fatalf("Messages' gpt-6.1: %s", e)
	}
	if e := find(gateway.OpenCodeModels(true, "nonsense"), "pr/gpt-6.1"); !strings.Contains(e, `"reasoningEffort":"high"`) {
		t.Fatalf("an unknown api isn't Chat's: %s", e)
	}
}
