package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"os"
	"path/filepath"
	"slices"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/codexcat"
	"github.com/yetone/magpie/internal/provider"
)

// terraEntry is one model as a relay built for Codex (sub2api) lists it
// when asked with Codex's client_version: Codex's own catalog shape
// (codex-rs ModelInfo), with values magpie never writes itself, so an
// entry made up by magpie can't pass for it.
const terraEntry = `{"slug":"gpt-6.1-terra","display_name":"GPT-6.1 Terra","description":"Frontier agentic coding model.",` +
	`"default_reasoning_level":"medium","supported_reasoning_levels":[` +
	`{"effort":"low","description":"Fast responses with lighter reasoning"},` +
	`{"effort":"medium","description":"Balances speed and reasoning depth for everyday tasks"},` +
	`{"effort":"high","description":"Greater reasoning depth for complex problems"},` +
	`{"effort":"xhigh","description":"Extra high reasoning depth for complex problems"}],` +
	`"shell_type":"shell_command","visibility":"list","supported_in_api":true,"priority":3,` +
	`"availability_nux":null,"upgrade":null,` +
	`"base_instructions":"You are Codex, based on GPT-6.1 Terra. You are running as a coding agent in the Codex CLI on a user's computer.",` +
	`"model_messages":{"instructions_template":"You are Codex, a coding agent based on GPT-6.1 Terra.\n\n{{ personality }}","instructions_variables":{"personality_default":"","personality_friendly":"You optimize for team morale.","personality_pragmatic":"You are a deeply pragmatic engineer."}},` +
	`"supports_reasoning_summaries":true,"default_reasoning_summary":"none","support_verbosity":true,"default_verbosity":"low",` +
	`"apply_patch_tool_type":"freeform","web_search_tool_type":"text_and_image","truncation_policy":{"mode":"tokens","limit":12000},` +
	`"supports_parallel_tool_calls":true,"supports_image_detail_original":true,"context_window":272000,"max_context_window":1000000,` +
	`"auto_compact_token_limit":null,"effective_context_window_percent":95,"experimental_supported_tools":[],` +
	`"input_modalities":["text","image"],"prefer_websockets":true,"supports_search_tool":true,` +
	`"service_tiers":[{"id":"priority","name":"Fast","description":"1.5x faster, more usage"}]}`

// relayList is a fake sub2api: /v1/models lists plainly (id, owner,
// display name), and in Codex's shape when asked with client_version, as
// sub2api's modelsHandler does. manifest is what the second answers.
type relayList struct {
	manifest atomic.Value // string; "" answers 404
	plain    atomic.Value // string
	asked    atomic.Int32 // client_version asks
}

func newRelay(t *testing.T) (*relayList, string) {
	r := &relayList{}
	r.manifest.Store(`{"models":[` + terraEntry + `]}`)
	r.plain.Store(`{"object":"list","data":[` +
		`{"id":"gpt-6.1-terra","object":"model","created":1798761600,"owned_by":"openai","display_name":"GPT-6.1 Terra"},` +
		`{"id":"glm-5","object":"model","created":1798761600,"owned_by":"zhipu","display_name":"GLM-5"}]}`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/v1/models" {
			http.NotFound(w, req)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if req.URL.Query().Get("client_version") != "" {
			r.asked.Add(1)
			m, _ := r.manifest.Load().(string)
			if m == "" {
				w.WriteHeader(http.StatusNotFound)
				io.WriteString(w, `{"error":{"message":"not found"}}`)
				return
			}
			io.WriteString(w, m)
			return
		}
		io.WriteString(w, r.plain.Load().(string))
	}))
	t.Cleanup(srv.Close)
	return r, srv.URL + "/v1"
}

// codexEntry is the entry of id in the catalog a Codex naming magpie its
// model_provider reads (/v1/codex/models).
func codexEntry(t *testing.T, id string) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, httptest.NewRequest("GET", CodexCatalogPath+"?client_version=0.164.0", nil))
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var list struct {
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	for _, e := range list.Models {
		if e["slug"] == id {
			return e
		}
	}
	t.Fatalf("no %s in %s", id, rec.Body)
	return nil
}

func fetchRelay(t *testing.T) {
	t.Helper()
	p, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// A provider the user added by its address, a relay that lists its models
// in Codex's own shape when asked as Codex asks (sub2api, ctopsc on
// Discord), has each model's entry handed to Codex as the relay gave it —
// its instructions, window, levels, tools and tiers — and not one magpie
// made up from models.dev's guess for the id. The user's own window and
// levels still win, a model the shaped list leaves out is made as before,
// and a shaped list that can't be read keeps what the last one said.
func TestCodexListedEntry(t *testing.T) {
	fresh(t)
	relay, base := newRelay(t)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Models: []string{"gpt-6.1-terra", "glm-5"}, Responses: base}); err != nil {
		t.Fatal(err)
	}
	fetchRelay(t)
	if n := relay.asked.Load(); n != 1 {
		t.Fatalf("asked with client_version %d times on one fetch, want 1", n)
	}
	var upstream map[string]any
	json.Unmarshal([]byte(terraEntry), &upstream)
	verbatim := func(t *testing.T, e map[string]any, except ...string) {
		t.Helper()
		for k, v := range upstream {
			switch k {
			case "slug", "display_name", "priority", "description", "availability_nux", "upgrade":
				continue // magpie's id, name and place; the notices name slugs it doesn't have
			}
			if strings.Contains(strings.Join(except, ","), k) {
				continue
			}
			if !reflect.DeepEqual(e[k], v) {
				t.Errorf("%s = %v, the relay said %v", k, e[k], v)
			}
		}
	}

	t.Run("the relay's entry", func(t *testing.T) {
		e := codexEntry(t, "relay/gpt-6.1-terra")
		verbatim(t, e)
		if d, _ := e["description"].(string); d != "Frontier agentic coding model. via magpie" {
			t.Errorf("description %q, want the relay's with via magpie", d)
		}
		// the one it doesn't list in Codex's shape is made as before
		g := codexEntry(t, "relay/glm-5")
		if g["base_instructions"] != codexcat.Prompt {
			t.Errorf("glm-5's instructions aren't magpie's own: %.80v", g["base_instructions"])
		}
	})

	t.Run("a shaped list that can't be read keeps the last", func(t *testing.T) {
		relay.manifest.Store("")
		fetchRelay(t)
		verbatim(t, codexEntry(t, "relay/gpt-6.1-terra"))
		// nor does one with no model in it (an odd shape)
		relay.manifest.Store(`{"models":"none"}`)
		fetchRelay(t)
		verbatim(t, codexEntry(t, "relay/gpt-6.1-terra"))
		// one that answers plainly (a relay that ignores client_version)
		// says it has none in Codex's shape
		relay.manifest.Store(relay.plain.Load())
		fetchRelay(t)
		if e := codexEntry(t, "relay/gpt-6.1-terra"); e["base_instructions"] != codexcat.Official("gpt-6.1-terra") {
			t.Errorf("an entry Codex can't read was kept: %.80v", e["base_instructions"])
		}
		relay.manifest.Store(`{"models":[` + terraEntry + `]}`)
		fetchRelay(t)
	})

	t.Run("the user's window and levels win", func(t *testing.T) {
		p, _ := provider.Find("relay")
		p.Contexts = map[string]int{"gpt-6.1-terra": 400000}
		if err := provider.Save(*p); err != nil {
			t.Fatal(err)
		}
		if err := provider.SetModelEfforts("relay/gpt-6.1-terra", []string{"low", "high"}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { provider.SetModelEfforts("relay/gpt-6.1-terra", nil) })
		e := codexEntry(t, "relay/gpt-6.1-terra")
		verbatim(t, e, "context_window", "supported_reasoning_levels", "default_reasoning_level")
		if w, _ := e["context_window"].(float64); w != 400000 {
			t.Errorf("context_window %v, want the user's 400000", e["context_window"])
		}
		levels, _ := json.Marshal(e["supported_reasoning_levels"])
		if want := `[{"description":"Fast responses with lighter reasoning","effort":"low"},{"description":"Greater reasoning depth for complex problems","effort":"high"}]`; string(levels) != want {
			t.Errorf("levels %s, want %s", levels, want)
		}
		if d, _ := e["default_reasoning_level"].(string); d != "low" && d != "high" {
			t.Errorf("default_reasoning_level %q, not one of the user's levels", d)
		}
	})
}

// A relay whose plain list is already in Codex's shape is asked once.
func TestCodexListedEntryInPlainList(t *testing.T) {
	fresh(t)
	relay, base := newRelay(t)
	relay.plain.Store(`{"models":[` + terraEntry + `]}`)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Models: []string{"gpt-6.1-terra"}, Responses: base}); err != nil {
		t.Fatal(err)
	}
	fetchRelay(t)
	if n := relay.asked.Load(); n != 0 {
		t.Errorf("asked again with client_version %d times, want none", n)
	}
	e := codexEntry(t, "relay/gpt-6.1-terra")
	if e["base_instructions"] != "You are Codex, based on GPT-6.1 Terra. You are running as a coding agent in the Codex CLI on a user's computer." {
		t.Errorf("instructions %.80v, want the relay's", e["base_instructions"])
	}
	if w, _ := e["context_window"].(float64); w != 272000 {
		t.Errorf("context_window %v, want the relay's 272000", e["context_window"])
	}
}

// #10966: a custom OpenAI-compatible LiteLLM proxy whose /v1/models names
// max_input_tokens (and max_output_tokens) without context_length or
// context_window still carries its window into /v1/models and Codex's catalog
// so Codex auto-compaction fires.
func TestLiteLLMMaxInputTokensInModelsAndCodexCatalog(t *testing.T) {
	fresh(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"object":"list","data":[{"id":"litellm-private-chat","object":"model","created":1677610602,"owned_by":"openai","mode":"chat","max_input_tokens":600000,"max_output_tokens":65536}]}`)
	}))
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{
		ID:     "litellm",
		Name:   "LiteLLM",
		Key:    "k",
		Chat:   srv.URL + "/v1",
		Models: []string{"litellm-private-chat"},
	}); err != nil {
		t.Fatal(err)
	}
	p, err := provider.Find("litellm")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}

	// Gateway /v1/models exposes the window and reply limit.
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/v1/models", nil))
	if rec.Code != 200 {
		t.Fatalf("/v1/models %d %s", rec.Code, rec.Body)
	}
	var list struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	var found map[string]any
	for _, m := range list.Data {
		if m["id"] == "litellm/litellm-private-chat" {
			found = m
			break
		}
	}
	if found == nil {
		t.Fatalf("litellm/litellm-private-chat missing from /v1/models: %s", rec.Body)
	}
	for _, field := range []string{"context_window", "context_length", "max_input_tokens"} {
		if v, _ := found[field].(float64); v != 600000 {
			t.Errorf("/v1/models %s = %v, want 600000", field, found[field])
		}
	}
	if v, _ := found["max_output_tokens"].(float64); v != 65536 {
		t.Errorf("/v1/models max_output_tokens = %v, want 65536", found["max_output_tokens"])
	}

	// Codex catalog (/v1/codex/models, same codexcat.Entries as magpie-models.json)
	// receives context_window and a non-null auto_compact_token_limit.
	e := codexEntry(t, "litellm/litellm-private-chat")
	if w, _ := e["context_window"].(float64); w != 600000 {
		t.Errorf("codex context_window = %v, want 600000", e["context_window"])
	}
	if ac, _ := e["auto_compact_token_limit"].(float64); ac <= 0 || ac >= 600000 {
		t.Errorf("codex auto_compact_token_limit = %v, want (0, 600000)", e["auto_compact_token_limit"])
	}
}

// #10989 / #8230: a custom OpenAI-compatible relay (such as LiteLLM) whose
// ?client_version Codex catalog entry returns empty supported_reasoning_levels: []
// must not wipe known levels from models.dev (or Ultra / unknown-model defaults)
// across /v1/models, /v1/models?format=antigravity, and /v1/codex/models, while
// keeping known non-reasoning models empty, respecting user Reasonless, and
// still letting a non-empty relay list or a Remote magpie's empty list win.
func TestRelayEmptyCodexLevelsKeepsKnownEfforts(t *testing.T) {
	fresh(t)
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), []byte(`{
	  "deepseek": {"id":"deepseek","name":"DeepSeek","models":{
	    "deepseek-v4.1-flash-1214": {"id":"deepseek-v4.1-flash-1214","name":"DeepSeek V4.1 Flash","reasoning":true,
	      "reasoning_options":[{"type":"toggle"},{"type":"effort","values":["low","high","max"]}],"limit":{"context":1000000,"output":65536}}
	  }},
	  "openai": {"id":"openai","name":"OpenAI","models":{
	    "gpt-6.1-sol": {"id":"gpt-6.1-sol","name":"GPT-6.1 Sol","reasoning":true,
	      "reasoning_options":[{"type":"effort","values":["low","medium","high","xhigh","max"]}],"limit":{"context":400000,"output":128000}}
	  }},
	  "plaincat": {"id":"plaincat","name":"Plain","models":{
	    "plain-chat": {"id":"plain-chat","name":"Plain Chat","limit":{"context":128000,"output":8192}}
	  }}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)

	relay, base := newRelay(t)
	relay.plain.Store(`{"object":"list","data":[` +
		`{"id":"deepseek-v4.1-flash-1214","object":"model","owned_by":"deepseek"},` +
		`{"id":"gpt-6.1-sol","object":"model","owned_by":"openai"},` +
		`{"id":"plain-chat","object":"model","owned_by":"plaincat"},` +
		`{"id":"my-unknown-model","object":"model","owned_by":"custom"}]}`)
	relay.manifest.Store(`{"models":[` +
		`{"slug":"deepseek-v4.1-flash-1214","shell_type":"unified_exec","base_instructions":"Relay prompt","supported_reasoning_levels":[],"supports_reasoning_summaries":false},` +
		`{"slug":"gpt-6.1-sol","shell_type":"unified_exec","base_instructions":"Relay sol","supported_reasoning_levels":[],"supports_reasoning_summaries":false},` +
		`{"slug":"plain-chat","shell_type":"unified_exec","base_instructions":"Relay plain","supported_reasoning_levels":[],"supports_reasoning_summaries":false},` +
		`{"slug":"my-unknown-model","shell_type":"unified_exec","base_instructions":"Relay unknown","supported_reasoning_levels":[],"supports_reasoning_summaries":false}]}`)
	if err := provider.Save(provider.Provider{
		ID:        "relay",
		Name:      "Relay",
		Key:       "k",
		Chat:      base,
		Responses: base,
		Models:    []string{"deepseek-v4.1-flash-1214", "gpt-6.1-sol", "plain-chat", "my-unknown-model"},
	}); err != nil {
		t.Fatal(err)
	}
	fetchRelay(t)

	effortsOf := func(e map[string]any) []string {
		var out []string
		for _, item := range e["supported_reasoning_levels"].([]any) {
			o, _ := item.(map[string]any)
			if ef, _ := o["effort"].(string); ef != "" {
				out = append(out, ef)
			}
		}
		return out
	}

	// 1. /v1/models keeps known levels for deepseek and gpt-6.1-sol, empty for plain-chat.
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/v1/models", nil))
	if rec.Code != 200 {
		t.Fatalf("/v1/models %d %s", rec.Code, rec.Body)
	}
	var openList struct {
		Data []struct {
			ID     string   `json:"id"`
			Levels []string `json:"reasoning_levels"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &openList); err != nil {
		t.Fatal(err)
	}
	byID := map[string][]string{}
	for _, m := range openList.Data {
		byID[m.ID] = m.Levels
	}
	if want := []string{"low", "high", "max"}; !slices.Equal(byID["relay/deepseek-v4.1-flash-1214"], want) {
		t.Errorf("/v1/models deepseek levels = %v, want %v", byID["relay/deepseek-v4.1-flash-1214"], want)
	}
	if want := []string{"low", "medium", "high", "xhigh", "max"}; !slices.Equal(byID["relay/gpt-6.1-sol"], want) {
		t.Errorf("/v1/models gpt-6.1-sol levels = %v, want %v", byID["relay/gpt-6.1-sol"], want)
	}
	if len(byID["relay/plain-chat"]) != 0 {
		t.Errorf("/v1/models plain-chat levels = %v, want empty", byID["relay/plain-chat"])
	}

	// 2. /v1/models?format=antigravity expands effort variants (#8230).
	agRec := httptest.NewRecorder()
	New().Handler().ServeHTTP(agRec, httptest.NewRequest("GET", "/v1/models?format=antigravity", nil))
	if agRec.Code != 200 {
		t.Fatalf("/v1/models?format=antigravity %d %s", agRec.Code, agRec.Body)
	}
	if !strings.Contains(agRec.Body.String(), "relay/deepseek-v4.1-flash-1214:high") {
		t.Errorf("/v1/models?format=antigravity missing effort variants: %s", agRec.Body)
	}

	// 3. /v1/codex/models preserves the relay's base_instructions while restoring levels, default, and summaries.
	ds := codexEntry(t, "relay/deepseek-v4.1-flash-1214")
	if ds["base_instructions"] != "Relay prompt" {
		t.Errorf("deepseek base_instructions = %v, want Relay prompt", ds["base_instructions"])
	}
	if got, want := effortsOf(ds), []string{"low", "high", "max"}; !slices.Equal(got, want) {
		t.Errorf("codex deepseek levels = %v, want %v", got, want)
	}
	if d, _ := ds["default_reasoning_level"].(string); !slices.Contains([]string{"low", "high", "max"}, d) {
		t.Errorf("codex deepseek default_reasoning_level = %v, want one of low/high/max", ds["default_reasoning_level"])
	}
	if s, _ := ds["supports_reasoning_summaries"].(bool); !s {
		t.Errorf("codex deepseek supports_reasoning_summaries = %v, want true", ds["supports_reasoning_summaries"])
	}

	sol := codexEntry(t, "relay/gpt-6.1-sol")
	if got, want := effortsOf(sol), []string{"low", "medium", "high", "xhigh", "max", "ultra"}; !slices.Equal(got, want) {
		t.Errorf("codex gpt-6.1-sol levels = %v, want %v", got, want)
	}

	plain := codexEntry(t, "relay/plain-chat")
	if got := effortsOf(plain); len(got) != 0 || plain["default_reasoning_level"] != nil {
		t.Errorf("codex plain-chat levels = %v default = %v, want empty / nil", got, plain["default_reasoning_level"])
	}
	if s, _ := plain["supports_reasoning_summaries"].(bool); s {
		t.Errorf("codex plain-chat supports_reasoning_summaries = %v, want false", plain["supports_reasoning_summaries"])
	}

	unk := codexEntry(t, "relay/my-unknown-model")
	if got, want := effortsOf(unk), []string{"low", "medium", "high"}; !slices.Equal(got, want) {
		t.Errorf("codex my-unknown-model levels = %v, want %v", got, want)
	}
	if s, _ := unk["supports_reasoning_summaries"].(bool); !s {
		t.Errorf("codex my-unknown-model supports_reasoning_summaries = %v, want true", unk["supports_reasoning_summaries"])
	}

	// 4. User Reasonless still turns reasoning off.
	if err := provider.SetModelReasonless("relay/deepseek-v4.1-flash-1214", true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { provider.SetModelReasonless("relay/deepseek-v4.1-flash-1214", false) })
	off := codexEntry(t, "relay/deepseek-v4.1-flash-1214")
	if got := effortsOf(off); len(got) != 0 || off["default_reasoning_level"] != nil {
		t.Errorf("reasonless deepseek levels = %v default = %v, want empty / nil", got, off["default_reasoning_level"])
	}

	// 5. A Remote magpie's empty supported_reasoning_levels: [] is still respected.
	remoteSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			io.WriteString(w, `{"data":[{"id":"r/deepseek-v4.1-flash-1214","object":"model","reasoning":false,"supported_reasoning_levels":[]}]}`)
		case "/v1/codex/models":
			io.WriteString(w, `{"models":[{"slug":"r/deepseek-v4.1-flash-1214","display_name":"DeepSeek V4.1 Flash","shell_type":"unified_exec","base_instructions":"p","supported_reasoning_levels":[],"supports_reasoning_summaries":false}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(remoteSrv.Close)
	if err := provider.Save(provider.Provider{
		ID:     "office",
		Name:   "Office",
		Preset: provider.RemoteMagpiePreset,
		Key:    "sk-magpie",
		Chat:   remoteSrv.URL + "/v1",
		Models: []string{"r/deepseek-v4.1-flash-1214"},
	}); err != nil {
		t.Fatal(err)
	}
	op, err := provider.Find("office")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := op.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	rem := codexEntry(t, "office/r/deepseek-v4.1-flash-1214")
	if got := effortsOf(rem); len(got) != 0 {
		t.Errorf("remote magpie empty levels = %v, want empty", got)
	}
}
