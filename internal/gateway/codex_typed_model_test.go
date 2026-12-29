package gateway

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// chatgptPool is a ChatGPT backend and the accounts signed in to it.
type chatgptPool struct {
	mu     sync.Mutex
	sent   []string                    // account:model of each turn
	lists  map[string][]string         // plan → the models its list has
	hides  []string                    // the slugs every list has besides, marked hidden (codexHiddenEntry)
	serves map[string]map[string]bool  // account → models it answers beyond its list
	refuse func(model string) []string // the refusal: status, body
	own    map[string][]string         // account → its own list, when it isn't its plan's
	spent  map[string]bool             // accounts at their usage limit
}

func (f *chatgptPool) tried() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	got := strings.Join(f.sent, ",")
	f.sent = nil
	return got
}

func (f *chatgptPool) set(do func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	do()
}

// codexHiddenEntry is an entry ChatGPT's list marks hidden, with the fields
// the real one had for gpt-5.6-sol on 2026-12-23, the day it retired, as
// Codex 0.179.0 was handed it: its long texts cut short.
func codexHiddenEntry(slug string, priority int) map[string]any {
	e := map[string]any{"slug": slug, "display_name": strings.ToUpper(slug), "description": "Legacy model for coding and everyday work.",
		"visibility": "hide", "priority": priority, "supported_in_api": true, "shell_type": "unified_exec",
		"supported_reasoning_levels": []map[string]any{{"effort": "low", "description": "Fast responses with lighter reasoning"},
			{"effort": "medium", "description": "Balances speed and reasoning depth for everyday tasks"}, {"effort": "high", "description": "Greater reasoning depth for complex problems"}},
		"default_reasoning_level": "low", "default_reasoning_summary": "none", "support_verbosity": true, "default_verbosity": "low",
		"base_instructions":     "You are Codex, an agent based on GPT-5. (" + slug + ")",
		"model_messages":        map[string]any{"instructions_template": "You are Codex, an agent based on GPT-5. (" + slug + ")"},
		"apply_patch_tool_type": "freeform", "web_search_tool_type": "text_and_image", "truncation_policy": map[string]any{"mode": "tokens", "limit": 10000},
		"supports_parallel_tool_calls": true, "supports_image_detail_original": true, "context_window": 272000, "max_context_window": 872000,
		"effective_context_window_percent": 95, "experimental_supported_tools": []string{}, "input_modalities": []string{"text", "image"},
		"supports_search_tool": true, "use_responses_lite": true, "tool_mode": "code_mode_only", "multi_agent_version": "v2",
		"service_tiers": []map[string]any{{"id": "priority", "name": "Fast", "description": "1.5x speed, increased usage"}},
		"upgrade":       nil}
	if slug != "codex-auto-review" {
		e["upgrade"] = map[string]any{"model": "gpt-6-sol",
			"migration_markdown": strings.ToUpper(slug) + " retires on December 23, 2026.\n\nSwitch to GPT-6-SOL to continue working in Codex.",
			"retirement_at":      "2026-12-23T20:00:00Z"}
	}
	return e
}

// The two ways the ChatGPT backend says it doesn't serve a model.
func notWithChatGPT(model string) []string {
	return []string{"400", `{"detail":"The '` + model + `' model is not supported when using Codex with a ChatGPT account."}`}
}

func modelNotFound(model string) []string {
	return []string{"400", `{"error":{"message":"The requested model '` + model + `' does not exist.","type":"invalid_request_error","param":"model","code":"model_not_found"}}`}
}

// codexPool signs Codex in to the ChatGPT accounts given as "name plan",
// used in that order, on a fake backend that lists gpt-6-sol and
// gpt-6-luna to every plan.
func codexPool(t *testing.T, accounts ...string) *chatgptPool {
	t.Helper()
	return codexPoolOwn(t, nil, accounts...)
}

// codexPoolOwn is codexPool with a list of its own for the accounts in own.
func codexPoolOwn(t *testing.T, own map[string][]string, accounts ...string) *chatgptPool {
	t.Helper()
	fresh(t)
	home := os.Getenv("HOME")
	lacking.Lock()
	lacking.m, lacking.has = nil, nil
	lacking.Unlock()
	claims := func(m map[string]any) string {
		b, _ := json.Marshal(m)
		return "h." + base64.RawURLEncoding.EncodeToString(b) + ".s"
	}
	f := &chatgptPool{lists: map[string][]string{}, own: own, serves: map[string]map[string]bool{}, refuse: notWithChatGPT}
	plans := map[string]string{}
	var logins []map[string]any
	for i, a := range accounts {
		name, plan, _ := strings.Cut(a, " ")
		email := name + "@example.com"
		plans[name], f.lists[plan], f.serves[name] = plan, []string{"gpt-6-sol", "gpt-6-luna"}, map[string]bool{}
		auth := map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
			"id_token": claims(map[string]any{"email": email,
				"https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": plan}}),
			"access_token":  claims(map[string]any{"exp": time.Now().Add(time.Hour).Unix(), "who": name}),
			"refresh_token": "r-" + name, "account_id": name}}
		if i == 0 {
			os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
			os.WriteFile(filepath.Join(home, ".codex", "auth.json"), mustJSON(auth), 0o600)
			continue
		}
		logins = append(logins, map[string]any{"agent": "codex", "user": email, "plan": plan, "on": true, "seen": time.Now(), "auth": auth})
	}
	os.MkdirAll(filepath.Dir(provider.Path()), 0o755)
	os.WriteFile(filepath.Join(filepath.Dir(provider.Path()), "logins.json"), mustJSON(logins), 0o600)

	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		acct := r.Header.Get("chatgpt-account-id")
		f.mu.Lock()
		defer f.mu.Unlock()
		listed := f.lists[plans[acct]]
		if own, ok := f.own[acct]; ok {
			listed = own
		}
		if strings.HasSuffix(r.URL.Path, "/models") {
			var ms []map[string]any
			for i, id := range listed {
				ms = append(ms, map[string]any{"slug": id, "display_name": strings.ToUpper(id), "visibility": "list", "priority": i + 1,
					"supported_reasoning_levels": []map[string]any{{"effort": "low"}, {"effort": "high"}}, "default_reasoning_level": "low",
					"input_modalities": []string{"text"}, "context_window": 272000, "supported_in_api": true})
			}
			for i, id := range f.hides {
				ms = append(ms, codexHiddenEntry(id, len(listed)+i+1))
			}
			w.Header().Set("ETag", `"v1"`)
			w.Write(mustJSON(map[string]any{"models": ms}))
			return
		}
		var q struct {
			Model string `json:"model"`
		}
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &q)
		f.sent = append(f.sent, acct+":"+q.Model)
		if f.spent[acct] {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(429)
			io.WriteString(w, `{"error":{"type":"usage_limit_reached","message":"The usage limit has been reached","plan_type":"`+plans[acct]+`","resets_in_seconds":7200}}`)
			return
		}
		if !slices.Contains(listed, q.Model) && !f.serves[acct][q.Model] {
			no := f.refuse(q.Model)
			code, _ := strconv.Atoi(no[0])
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			io.WriteString(w, no[1])
			return
		}
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1","model":"`+q.Model+`"}}`,
			`data: {"type":"response.output_text.delta","delta":"pong"}`,
			`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":7,"output_tokens":1}}}`))
	}))
	t.Cleanup(up.Close)
	old := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = old })
	p, err := provider.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	p.Routing = provider.Ordered
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}
	return f
}

// typeCodexModels saves ids beside the picks as the editor does, typed.
func typeCodexModels(t *testing.T, ids ...string) {
	t.Helper()
	p, err := provider.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	p.Models = append([]string{"gpt-6-sol", "gpt-6-luna"}, ids...)
	p.ByHand = ids
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
}

func askCodex(s *Server, model string, header ...string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"`+model+`","input":"ping"}`))
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	s.Handler().ServeHTTP(rec, req)
	return rec
}

// sleepy_bin_cat on X: gpt-5.6-sol left ChatGPT's list while its backend
// still answered it, and magpie wouldn't take it on the Codex
// subscription; they reached it by adding magpie to itself as a provider.
// Typed in the subscription's own editor it is now in /v1/models and in
// Codex's list, and a request for it is served.
func TestCodexTypedModelListedAndServed(t *testing.T) {
	f := codexPool(t, "one plus")
	f.set(func() { f.serves["one"]["gpt-5.6-sol"] = true })
	typeCodexModels(t, "gpt-5.6-sol")
	s := New()

	get := func(path string) string {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec.Body.String()
	}
	if got := get("/v1/models"); !strings.Contains(got, `"codex/gpt-5.6-sol"`) {
		t.Errorf("/v1/models lacks codex/gpt-5.6-sol: %s", got)
	}
	if got := get(CodexPath + "/models"); !strings.Contains(got, "gpt-5.6-sol") {
		t.Errorf("Codex's own list lacks gpt-5.6-sol: %s", got)
	}
	f.tried()
	rec := askCodex(s, "codex/gpt-5.6-sol")
	if got := f.tried(); rec.Code != 200 || !strings.Contains(rec.Body.String(), "pong") || got != "one:gpt-5.6-sol" {
		t.Fatalf("status %d, tried %q: %s", rec.Code, got, rec.Body)
	}
}

// A model typed in that ChatGPT refuses is answered with ChatGPT's reason,
// stays in the list, and rests alone: the account's other models are
// served as before. Both wordings the backend has for it.
func TestCodexTypedModelRefusedRestsItAlone(t *testing.T) {
	for name, tc := range map[string]struct {
		refuse func(string) []string
		says   string
	}{
		"not with a ChatGPT account": {notWithChatGPT, "not supported when using Codex with a ChatGPT account"},
		"model_not_found":            {modelNotFound, "does not exist"},
	} {
		t.Run(name, func(t *testing.T) {
			f := codexPool(t, "one plus")
			f.set(func() { f.refuse = tc.refuse })
			typeCodexModels(t, "gpt-5.5")
			s := New()
			for i := range 4 {
				rec := askCodex(s, "codex/gpt-5.5")
				if rec.Code == 200 || !strings.Contains(rec.Body.String(), tc.says) {
					t.Fatalf("ask %d: status %d, want ChatGPT's reason: %s", i+1, rec.Code, rec.Body)
				}
			}
			if got := f.tried(); got != "one:gpt-5.5,one:gpt-5.5" {
				t.Errorf("four asks reached ChatGPT as %q, want the first and one to confirm it", got)
			}
			if rec := askCodex(s, "codex/gpt-6-sol"); rec.Code != 200 {
				t.Errorf("gpt-6-sol after it: status %d, the account rests: %s", rec.Code, rec.Body)
			}
			if got := f.tried(); got != "one:gpt-6-sol" {
				t.Errorf("gpt-6-sol went to %q", got)
			}
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/v1/models", nil))
			if !strings.Contains(rec.Body.String(), `"codex/gpt-5.5"`) {
				t.Errorf("the typed model left the list once refused: %s", rec.Body)
			}
		})
	}
}

// With several ChatGPT accounts, a refusal of a model none of them lists
// goes for the others on its plan: they aren't each asked it, in one
// request or over several. One on another plan is.
func TestCodexTypedModelRefusalSpeaksForThePlan(t *testing.T) {
	f := codexPool(t, "one plus", "two plus", "three plus", "four pro")
	typeCodexModels(t, "gpt-5.5")
	s := New()
	rec := askCodex(s, "codex/gpt-5.5")
	if got := f.tried(); got != "one:gpt-5.5,four:gpt-5.5" {
		t.Errorf("the first request asked %q, want one Plus account and the Pro one", got)
	}
	if body := rec.Body.String(); rec.Code == 200 || !strings.Contains(body, "not supported when using Codex") {
		t.Errorf("status %d: %s", rec.Code, body)
	}
	for range 5 {
		askCodex(s, "codex/gpt-5.5")
	}
	if got := f.tried(); strings.Contains(got, "two") || strings.Contains(got, "three") {
		t.Errorf("later requests asked %q: the Plus accounts are walked through one refusal", got)
	}
	// its other models go on, on the first account
	if rec := askCodex(s, "codex/gpt-6-sol"); rec.Code != 200 || f.tried() != "one:gpt-6-sol" {
		t.Errorf("gpt-6-sol: status %d: %s", rec.Code, rec.Body)
	}
	// and an account named is asked, whatever a mate was told
	askCodex(s, "codex/gpt-5.5", AccountHeader, "two@example.com")
	if got := f.tried(); got != "two:gpt-5.5" {
		t.Errorf("pinned to two@example.com it asked %q", got)
	}
}

// The Pro account serves what the Plus ones refuse: it answers, and is
// asked first from then on, with no Plus account asked again.
func TestCodexTypedModelGoesToThePlanThatServesIt(t *testing.T) {
	f := codexPool(t, "one plus", "two plus", "four pro")
	f.set(func() { f.serves["four"]["gpt-5.6-sol"] = true })
	typeCodexModels(t, "gpt-5.6-sol")
	s := New()
	if rec := askCodex(s, "codex/gpt-5.6-sol"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "pong") {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if got := f.tried(); got != "one:gpt-5.6-sol,four:gpt-5.6-sol" {
		t.Errorf("the first request asked %q", got)
	}
	for range 3 {
		if rec := askCodex(s, "codex/gpt-5.6-sol"); rec.Code != 200 {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
	}
	if got := f.tried(); got != "four:gpt-5.6-sol,four:gpt-5.6-sol,four:gpt-5.6-sol" {
		t.Errorf("later requests asked %q, want the Pro account alone", got)
	}
}

// An account that has itself answered the model isn't left out by a mate's
// refusal, and one whose list has it is asked as ever.
func TestCodexRefusalDoesNotSpeakForOneThatServedIt(t *testing.T) {
	f := codexPool(t, "one plus", "two plus")
	f.set(func() { f.serves["two"]["gpt-5.6-sol"] = true })
	typeCodexModels(t, "gpt-5.6-sol")
	s := New()
	if rec := askCodex(s, "codex/gpt-5.6-sol", AccountHeader, "two@example.com"); rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	f.tried()
	for range 2 {
		if rec := askCodex(s, "codex/gpt-5.6-sol"); rec.Code != 200 {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
	}
	if got := f.tried(); !strings.HasSuffix(got, "two:gpt-5.6-sol") || strings.Count(got, "one:") > 1 {
		t.Errorf("asked %q, want the account that answers it", got)
	}
}
