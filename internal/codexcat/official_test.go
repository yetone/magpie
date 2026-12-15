package codexcat

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// codexDir holds the files of openai/codex rust-v0.172.0 that say what Codex
// sends as a model's instructions, as they are in that release:
// models-manager/models.json (its bundled catalog) and
// models-manager/prompt.md (its prompt for a model it doesn't know).
const codexDir = "testdata/codex-rust-v0.172.0/"

// codexOwn is each bundled model's instructions as Codex reads them from
// its models.json: model_messages.instructions_template, else the legacy
// base_instructions (codex-rs protocol openai_models.rs,
// deserialize_model_infos_with_legacy_base).
func codexOwn(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile(codexDir + "models.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Models []struct {
			Slug     string `json:"slug"`
			Base     string `json:"base_instructions"`
			Messages struct {
				Template string `json:"instructions_template"`
			} `json:"model_messages"`
		} `json:"models"`
	}
	if err := json.Unmarshal(b, &file); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, m := range file.Models {
		if m.Messages.Template != "" {
			out[m.Slug] = m.Messages.Template
		} else if m.Base != "" {
			out[m.Slug] = m.Base
		}
	}
	if len(out) == 0 {
		t.Fatal("no instructions in Codex's models.json")
	}
	return out
}

// The embedded copies are Codex's own text, word for word: Prompt is
// prompt.md, and bundled is every model's instructions in models.json.
// When Codex is updated, copy its two files into testdata and rebuild
// codex_instructions.json from models.json.
func TestBundledIsCodexOwn(t *testing.T) {
	p, err := os.ReadFile(codexDir + "prompt.md")
	if err != nil {
		t.Fatal(err)
	}
	if Prompt != string(p) {
		t.Error("Prompt is not Codex's prompt.md")
	}
	if want := codexOwn(t); !reflect.DeepEqual(bundled(), want) {
		t.Errorf("bundled has %d models' instructions, Codex's models.json %d, or a text differs", len(bundled()), len(want))
	}
	// bundledToolMode matches Codex's bundled models.json entry for entry (#10188).
	b, err := os.ReadFile(codexDir + "models.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Models []struct {
			Slug     string `json:"slug"`
			ToolMode string `json:"tool_mode"`
		} `json:"models"`
	}
	if err := json.Unmarshal(b, &file); err != nil {
		t.Fatal(err)
	}
	for _, m := range file.Models {
		if got := bundledToolMode(m.Slug); got != m.ToolMode {
			t.Errorf("bundledToolMode(%q) = %q, want %q", m.Slug, got, m.ToolMode)
		}
	}
}

// Models whose official Codex entry sets tool_mode (such as GPT-6.3-Astra's
// code_mode_only) keep it even when built through madeEntry (no local
// models_cache.json, or served by a plugin/relay); GPT-5.5, non-OpenAI
// models, and mixed routing groups leave tool_mode unset (#10188).
func TestOfficialToolModeInherited(t *testing.T) {
	v1Home(t, `{"models":[]}`)
	got := entryBySlug(t, []catalog.Model{
		{ID: "codex/gpt-6.3-astra", Name: "GPT-6.3-Astra"},
		{ID: "codex-pure/gpt-6.3-astra", Name: "GPT-6.3-Astra"},
		{ID: "relay/gpt-5.5", Name: "GPT-5.5"},
		{ID: "anthropic/claude-opus-5", Name: "Claude Opus 5"},
		{ID: "group/astra", Name: "Astra", Members: []string{"codex/gpt-6.3-astra", "codex-pure/gpt-6.3-astra"}},
		{ID: "group/mixed", Name: "Mixed", Members: []string{"codex/gpt-6.3-astra", "anthropic/claude-opus-5"}},
	})
	for _, slug := range []string{"codex/gpt-6.3-astra", "codex-pure/gpt-6.3-astra", "group/astra"} {
		if got[slug]["tool_mode"] != "code_mode_only" {
			t.Errorf("%s: tool_mode = %v, want code_mode_only", slug, got[slug]["tool_mode"])
		}
	}
	for _, slug := range []string{"relay/gpt-5.5", "anthropic/claude-opus-5", "group/mixed"} {
		if v, ok := got[slug]["tool_mode"]; ok {
			t.Errorf("%s: unexpected tool_mode = %v", slug, v)
		}
	}
	// When models_cache.json names a tool_mode for a model, non-codex providers inherit it too.
	v1Home(t, `{"models":[{"slug":"gpt-6.3-astra","base_instructions":"cached","tool_mode":"code_mode_only"}]}`)
	cached := entryBySlug(t, []catalog.Model{{ID: "codex-pure/gpt-6.3-astra", Name: "GPT-6.3-Astra"}})
	if cached["codex-pure/gpt-6.3-astra"]["tool_mode"] != "code_mode_only" {
		t.Errorf("cached plugin model: tool_mode = %v, want code_mode_only", cached["codex-pure/gpt-6.3-astra"]["tool_mode"])
	}
}

func entryBySlug(t *testing.T, ms []catalog.Model) map[string]map[string]any {
	t.Helper()
	var got struct {
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(Catalog(ms), &got); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]any{}
	for _, e := range got.Models {
		out[e["slug"].(string)] = e
	}
	return out
}

// A magpie model serving one of OpenAI's (#3759: mycpa/gpt-6-astra; #4008:
// the auto group's auto/gpt-6.1-sol) carries the instructions official
// Codex sends that model, matched as Codex matches a slug; any other model
// carries those Codex sends a model it doesn't know (#4783), and so does a
// routing group whose members aren't given (another magpie's list). With
// no ChatGPT sign-in they come from Codex's bundled catalog.
func TestThirdPartyModelsTakeCodexOwnInstructions(t *testing.T) {
	v1Home(t, `{"models":[]}`)
	own := codexOwn(t)
	unknown, _ := os.ReadFile(codexDir + "prompt.md")
	got := entryBySlug(t, []catalog.Model{
		{ID: "mycpa/gpt-6-astra", Name: "GPT-6-Astra"},
		{ID: "auto/gpt-6.1-sol", Name: "GPT-6.1-Sol"},
		{ID: "s2a/openai/gpt-6-luna-2026-09-14", Name: "GPT-6-Luna"},
		{ID: "relay/GPT-5.5", Name: "GPT-5.5"},
		// #7471 (okbexx): GPT-6.2 on a relay, with no ChatGPT sign-in
		// whose list has it, was given the prompt for a model Codex
		// doesn't know
		{ID: "load/gpt-6.2-astra", Name: "GPT-6.2-Astra"},
		{ID: "workbuddy-ai/gpt-6.2-sol", Name: "GPT-6.2-Sol"},
		{ID: "deepseek/deepseek-v4-pro", Name: "DeepSeek V4 Pro"},
		{ID: "anthropic/claude-opus-5", Name: "Claude Opus 5"},
		{ID: "group/gpt-6.1-sol", Name: "a group"},
	})
	for slug, want := range map[string]string{
		"mycpa/gpt-6-astra":                own["gpt-6-astra"],
		"auto/gpt-6.1-sol":                 own["gpt-6.1-sol"],
		"s2a/openai/gpt-6-luna-2026-09-14": own["gpt-6-luna"],
		"relay/GPT-5.5":                    own["gpt-5.5"],
		"load/gpt-6.2-astra":               own["gpt-6.2-astra"],
		"workbuddy-ai/gpt-6.2-sol":         own["gpt-6.2-sol"],
		"deepseek/deepseek-v4-pro":         string(unknown),
		"anthropic/claude-opus-5":          string(unknown),
		// members not given: officialFor keeps prompt.md (TestGroupTakesItsMembersInstructions)
		"group/gpt-6.1-sol": string(unknown),
	} {
		e := got[slug]
		if e == nil {
			t.Fatalf("%s: no entry", slug)
		}
		if e["base_instructions"] != want {
			s, _ := e["base_instructions"].(string)
			t.Errorf("%s: base_instructions are not Codex's own for it (starts %.60q)", slug, s)
		}
		if _, ok := e["model_messages"]; ok {
			t.Errorf("%s: model_messages from the bundled catalog, which an older Codex may not read", slug)
		}
	}
}

// With a ChatGPT sign-in, the entry Codex itself was handed for the model
// (models_cache.json, this Codex version's) gives its instructions and its
// model_messages, both as sent; a model the account doesn't list still
// takes the bundled catalog's.
func TestThirdPartyModelsTakeCachedEntry(t *testing.T) {
	msgs := map[string]any{"instructions_template": "sol from the account", "persistent_instructions": "keep going", "approvals": map[string]any{"on_request": nil}}
	m, _ := json.Marshal(msgs)
	v1Home(t, `{"etag":"W/\"a\"","models":[{"slug":"gpt-6.1-sol","base_instructions":"sol from the account","model_messages":`+string(m)+`}]}`)
	got := entryBySlug(t, []catalog.Model{
		{ID: "mycpa/gpt-6.1-sol", Name: "GPT-6.1-Sol"},
		{ID: "mycpa/gpt-6-astra", Name: "GPT-6-Astra"},
	})
	sol := got["mycpa/gpt-6.1-sol"]
	if sol["base_instructions"] != "sol from the account" || !reflect.DeepEqual(sol["model_messages"], msgs) {
		t.Errorf("cached entry not taken as sent: %v %v", sol["base_instructions"], sol["model_messages"])
	}
	astra := got["mycpa/gpt-6-astra"]
	if astra["base_instructions"] != codexOwn(t)["gpt-6-astra"] {
		t.Error("a model the account doesn't list lost the bundled catalog's instructions")
	}
}

// An entry Codex was handed with model_messages alone keeps its own
// instructions; one with none takes those official Codex sends its model.
func TestOwnEntryInstructions(t *testing.T) {
	e := ownEntry(map[string]any{"slug": "gpt-6-astra", "model_messages": map[string]any{"instructions_template": "theirs"}}, "codex/gpt-6-astra", "x", 1)
	if e["base_instructions"] != "theirs" {
		t.Errorf("model_messages' instructions: %v", e["base_instructions"])
	}
	e = ownEntry(map[string]any{"slug": "gpt-6-astra"}, "codex/gpt-6-astra", "x", 1)
	if e["base_instructions"] != codexOwn(t)["gpt-6-astra"] {
		t.Error("an entry with none didn't take Codex's own for its model")
	}
}

// wyp on Discord (Codex 0.177.3): custom/gpt-6.3-astra, newer than every
// model in Codex's catalog, took the prompt Codex sends a model it doesn't
// know, written for GPT-5, where gpt-6.2-astra takes GPT-6's own; copying
// 6.2's text by hand brought back parallel tool calls. A GPT model past
// every entry Codex has takes the newest of Codex's own texts of its
// generation before it, of its variant first; never one of another
// generation or a later version, and never a text magpie wrote.
func TestNewerGPTTakesItsGenerationsText(t *testing.T) {
	v1Home(t, `{"models":[]}`)
	own := codexOwn(t)
	unknown, _ := os.ReadFile(codexDir + "prompt.md")
	got := entryBySlug(t, []catalog.Model{
		{ID: "custom/gpt-6.3-astra", Name: "GPT-6.3-Astra"},
		{ID: "relay/gpt-6.3-astra-2026-12-01", Name: "GPT-6.3-Astra"},
		{ID: "relay/gpt-6.4-sol", Name: "GPT-6.4-Sol"},
		{ID: "relay/gpt-6.1-astra", Name: "GPT-6.1-Astra"},
		{ID: "relay/gpt-6.3-nova", Name: "GPT-6.3-Nova"},
		{ID: "relay/gpt-5.7-sol", Name: "GPT-5.7-Sol"},
		{ID: "relay/gpt-7-astra", Name: "GPT-7-Astra"},
		{ID: "relay/gpt-6.3", Name: "GPT-6.3"},
	})
	for slug, want := range map[string]string{
		"custom/gpt-6.3-astra":           own["gpt-6.2-astra"],
		"relay/gpt-6.3-astra-2026-12-01": own["gpt-6.2-astra"],
		"relay/gpt-6.4-sol":              own["gpt-6.2-sol"],
		// a minor before the newest: the newest of its variant not after it
		"relay/gpt-6.1-astra": own["gpt-6-astra"],
		// a variant Codex has none of: the newest of the generation
		"relay/gpt-6.3-nova": own["gpt-6.2-astra"],
		"relay/gpt-5.7-sol":  own["gpt-5.6-sol"],
		"relay/gpt-7-astra":  string(unknown),
		"relay/gpt-6.3":      string(unknown),
	} {
		e := got[slug]
		if e == nil {
			t.Fatalf("%s: no entry", slug)
		}
		if e["base_instructions"] != want {
			s, _ := e["base_instructions"].(string)
			t.Errorf("%s: base_instructions start %.60q", slug, s)
		}
	}
	if own["gpt-6.2-astra"] == string(unknown) || own["gpt-6.2-astra"] == "" {
		t.Fatal("gpt-6.2-astra's text is not GPT-6's own")
	}
}

// With a ChatGPT sign-in whose list has a model of the generation, its
// entry as the account sent it is taken, with its model_messages, over the
// bundled catalog's older one.
func TestNewerGPTTakesTheAccountsEntry(t *testing.T) {
	msgs := map[string]any{"instructions_template": "astra 6.2 from the account"}
	m, _ := json.Marshal(msgs)
	v1Home(t, `{"etag":"W/\"a\"","models":[{"slug":"gpt-6.2-astra","base_instructions":"astra 6.2 from the account","model_messages":`+string(m)+`}]}`)
	e := entryBySlug(t, []catalog.Model{{ID: "custom/gpt-6.3-astra", Name: "GPT-6.3-Astra"}})["custom/gpt-6.3-astra"]
	if e["base_instructions"] != "astra 6.2 from the account" || !reflect.DeepEqual(e["model_messages"], msgs) {
		t.Errorf("got %v %v", e["base_instructions"], e["model_messages"])
	}
}

// #10198: a routing group whose members all resolve to the same official
// instructions takes them, as the same model picked directly does: a
// group of one model on two providers runs on that model's text, not
// prompt.md. A group whose members resolve differently, or one with no
// member ids (another magpie's), keeps prompt.md.
func TestGroupTakesItsMembersInstructions(t *testing.T) {
	v1Home(t, `{"models":[]}`)
	own := codexOwn(t)
	unknown, _ := os.ReadFile(codexDir + "prompt.md")
	got := entryBySlug(t, []catalog.Model{
		{ID: "custom/gpt-6.3-astra", Name: "GPT-6.3-Astra"},
		{ID: "group/astra", Name: "Astra", Members: []string{"providerA/gpt-6.3-astra", "providerB/gpt-6.3-astra"}},
		{ID: "group/sol", Name: "Sol", Members: []string{"providerA/gpt-6.1-sol", "providerB/gpt-6.1-sol"}},
		{ID: "group/mixed", Name: "Mixed", Members: []string{"providerA/gpt-6.3-astra", "anthropic/claude-opus-5"}},
		{ID: "group/nomembers", Name: "No members"},
		{ID: "group/unknown", Name: "Unknown", Members: []string{"deepseek/deepseek-v4-pro", "anthropic/claude-opus-5"}},
	})
	if got["custom/gpt-6.3-astra"]["base_instructions"] != own["gpt-6.2-astra"] {
		t.Fatal("setup: a direct gpt-6.3-astra didn't take its generation's text")
	}
	for slug, want := range map[string]string{
		"group/astra":     own["gpt-6.2-astra"],
		"group/sol":       own["gpt-6.1-sol"],
		"group/mixed":     string(unknown),
		"group/nomembers": string(unknown),
		"group/unknown":   string(unknown),
	} {
		e := got[slug]
		if e == nil {
			t.Fatalf("%s: no entry", slug)
		}
		if e["base_instructions"] != want {
			s, _ := e["base_instructions"].(string)
			t.Errorf("%s: base_instructions start %.60q", slug, s)
		}
		if _, ok := e["model_messages"]; ok {
			t.Errorf("%s: model_messages from the bundled catalog, which an older Codex may not read", slug)
		}
	}
}

// With a ChatGPT sign-in, a group whose members all resolve to one entry
// of the account's list takes its instructions and model_messages;
// members that resolve to the same text but different model_messages,
// or to entries of different texts, keep prompt.md.
func TestGroupTakesItsMembersCachedEntry(t *testing.T) {
	msgs := map[string]any{"instructions_template": "astra 6.2 from the account", "persistent_instructions": "keep going"}
	m, _ := json.Marshal(msgs)
	other := map[string]any{"instructions_template": "astra 6.2 from the account", "approvals": map[string]any{"on_request": nil}}
	o, _ := json.Marshal(other)
	v1Home(t, `{"etag":"W/\"a\"","models":[`+
		`{"slug":"gpt-6.2-astra","base_instructions":"astra 6.2 from the account","model_messages":`+string(m)+`},`+
		`{"slug":"gpt-6.2-sol","base_instructions":"astra 6.2 from the account","model_messages":`+string(o)+`},`+
		`{"slug":"gpt-6.1-sol","base_instructions":"sol from the account"}`+
		`]}`)
	got := entryBySlug(t, []catalog.Model{
		{ID: "group/astra", Name: "Astra", Members: []string{"providerA/gpt-6.3-astra", "providerB/gpt-6.3-astra"}},
		{ID: "group/blended", Name: "Blended", Members: []string{"providerA/gpt-6.2-astra", "providerB/gpt-6.2-sol"}},
		{ID: "group/mixed", Name: "Mixed", Members: []string{"providerA/gpt-6.3-astra", "providerB/gpt-6.1-sol"}},
		{ID: "group/sol", Name: "Sol", Members: []string{"providerA/gpt-6.1-sol", "providerB/gpt-6.1-sol"}},
	})
	astra := got["group/astra"]
	if astra["base_instructions"] != "astra 6.2 from the account" {
		s, _ := astra["base_instructions"].(string)
		t.Errorf("group/astra: base_instructions start %.60q", s)
	}
	if !reflect.DeepEqual(astra["model_messages"], msgs) {
		t.Errorf("group/astra: model_messages %v", astra["model_messages"])
	}
	if sol := got["group/sol"]; sol["base_instructions"] != "sol from the account" {
		t.Errorf("group/sol: base_instructions %v", sol["base_instructions"])
	}
	unknown, _ := os.ReadFile(codexDir + "prompt.md")
	for _, slug := range []string{"group/blended", "group/mixed"} {
		e := got[slug]
		if e == nil {
			t.Fatalf("%s: no entry", slug)
		}
		if e["base_instructions"] != string(unknown) {
			s, _ := e["base_instructions"].(string)
			t.Errorf("%s: base_instructions start %.60q", slug, s)
		}
		if _, ok := e["model_messages"]; ok {
			t.Errorf("%s: model_messages kept for members that differ", slug)
		}
	}
}

// What magpie's own requests send the ChatGPT backend for a model no list
// of the account's carries stays what Codex itself sends it: the prompt
// for a model it doesn't know, not a generation's text.
func TestOfficialStaysCodexs(t *testing.T) {
	unknown, _ := os.ReadFile(codexDir + "prompt.md")
	if Official("gpt-6.3-astra") != string(unknown) {
		t.Error("Official gave gpt-6.3-astra another text than Codex's prompt for an unknown model")
	}
	if Official("gpt-6.2-astra") != codexOwn(t)["gpt-6.2-astra"] {
		t.Error("Official lost gpt-6.2-astra's own text")
	}
}
