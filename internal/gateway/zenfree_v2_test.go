package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// #3491 (laomao04_65777 on Discord): Zen's free models answered 429 "Free
// usage limit reached. Free models work in OpenCode" to magpie while real
// OpenCode on the same machine was served. A free model is now asked as
// OpenCode 2.4.4 asked it (../provider/testdata/opencode-2.4.4-chat.json),
// on every protocol: at its v2 path, with only the headers it sends (none
// of the agent's own), its body gzipped and its twelve tools offered
// (CorrectRoad on X: one free request served, then 429 while OpenCode on
// the same computer was served), its environment block for the folder the agent says
// it works in, and that folder's project id.
func TestZenFreeAsOpenCode244(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	var capture struct {
		Headers [][2]string `json:"headers"`
		Tools   []struct {
			Function struct{ Name string } `json:"function"`
		} `json:"tools"`
		StreamOptions map[string]any `json:"stream_options"`
		BodyKeys      []string       `json:"bodyKeys"`
	}
	b, err := os.ReadFile("../provider/testdata/opencode-2.4.4-chat.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &capture); err != nil {
		t.Fatal(err)
	}
	transport := map[string]bool{"host": true, "content-length": true, "accept-encoding": true, "connection": true}
	var want []string
	for _, kv := range capture.Headers {
		if !transport[strings.ToLower(kv[0])] {
			want = append(want, strings.ToLower(kv[0]))
		}
	}
	slices.Sort(want)
	var tools []string
	for _, tl := range capture.Tools {
		tools = append(tools, tl.Function.Name)
	}
	// as the real gateway sends them, not as the other tests' fakes read them
	t.Cleanup(provider.OpenCodeGzipForTests(true))

	if err := provider.Save(provider.Provider{ID: "zen", Name: "Zen", Key: "public",
		Chat: "https://opencode.ai/zen/v1", Responses: "https://opencode.ai/zen/v1", Anthropic: "https://opencode.ai/zen",
		Models: []string{"mimo-v2.6-flash-free"}}); err != nil {
		t.Fatal(err)
	}
	type seen struct {
		path string
		h    http.Header
		body map[string]any
		raw  []byte
	}
	var got []seen
	s := New()
	s.client = &http.Client{Transport: countTransport(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		r.Body.Close()
		var m map[string]any
		_ = json.Unmarshal(provider.OpenCodePlain(r.Header, raw), &m)
		got = append(got, seen{r.URL.Host + r.URL.Path, r.Header.Clone(), m, raw})
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}},
			Body: io.NopCloser(strings.NewReader(chatSSE("hi", "", "")))}, nil
	})}
	dir := filepath.Join(t.TempDir(), "proj")
	os.MkdirAll(dir, 0o755)
	dir, _ = filepath.EvalSymlinks(dir)
	// as Claude Code says it, on its own line
	dirJSON, _ := json.Marshal("\n - Primary working directory: " + dir + "\n")
	dirOnly, _ := json.Marshal(dir)
	claudeCode := func(r *http.Request) {
		r.Header.Set("User-Agent", "claude-cli/2.1.0 (external, cli)")
		r.Header.Set("anthropic-version", "2023-06-01")
		r.Header.Set("x-app", "cli")
		r.Header.Set("X-Stainless-Lang", "js")
	}
	codex := func(r *http.Request) {
		r.Header.Set("User-Agent", "codex_cli_rs/0.200.0")
		r.Header.Set("originator", "codex_cli_rs")
		r.Header.Set("x-codex-turn-metadata", "{}")
	}
	for _, c := range []struct {
		name, path, body string
		as               func(*http.Request)
	}{
		{"chat", "/v1/chat/completions", `{"model":"zen/mimo-v2.6-flash-free","messages":[{"role":"system","content":"You help. ` + strings.Trim(string(dirJSON), `"`) + `"},{"role":"user","content":"hi"}]}`, nil},
		{"messages", "/v1/messages", `{"model":"zen/mimo-v2.6-flash-free","max_tokens":10,"system":"You are Claude Code. ` + strings.Trim(string(dirJSON), `"`) + `","messages":[{"role":"user","content":"hi"}]}`, claudeCode},
		{"responses", "/v1/responses", `{"model":"zen/mimo-v2.6-flash-free","instructions":"You are Codex.","input":[{"role":"user","content":"<environment_context><cwd>` + strings.Trim(string(dirOnly), `"`) + `</cwd></environment_context>"}]}`, codex},
	} {
		got = nil
		req := httptest.NewRequest("POST", c.path, strings.NewReader(c.body))
		req.RemoteAddr = "127.0.0.1:51000" // an agent here
		req.Header.Set("Content-Type", "application/json")
		if c.as != nil {
			c.as(req)
		}
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 || len(got) != 1 {
			t.Fatalf("%s: %d %s (%d sent)", c.name, rec.Code, rec.Body, len(got))
		}
		r := got[0]
		// the zen provider here is Chat-first; whatever protocol the
		// agent spoke, the free request goes at OpenCode 2's path
		if !strings.HasPrefix(r.path, "opencode.ai/inference/openai/v1/") && !strings.HasPrefix(r.path, "opencode.ai/inference/anthropic/v1/") {
			t.Errorf("%s: asked at %s", c.name, r.path)
		}
		var names []string
		for k := range r.h {
			names = append(names, strings.ToLower(k))
		}
		slices.Sort(names)
		// Messages carries anthropic-version and x-api-key besides, as
		// OpenCode's Anthropic requests do
		names = slices.DeleteFunc(names, func(k string) bool { return k == "anthropic-version" || k == "x-api-key" })
		if !slices.Equal(names, want) {
			t.Errorf("%s: headers\n got %v\nwant %v", c.name, names, want)
		}
		if r.h.Get("User-Agent") != provider.OpenCodeUserAgent() || r.h.Get("Accept") != "*/*" {
			t.Errorf("%s: User-Agent %q Accept %q", c.name, r.h.Get("User-Agent"), r.h.Get("Accept"))
		}
		if p := r.h.Get("x-opencode-project"); p != provider.OpenCodeProject(dir) {
			t.Errorf("%s: project %q, want %q (%s's)", c.name, p, provider.OpenCodeProject(dir), dir)
		}
		sys := systemText(r.body)
		if !strings.Contains(sys, provider.OpenCodeEnvironment(dir)) || strings.Count(sys, "<env>") != 1 {
			t.Errorf("%s: system prompt %q", c.name, sys)
		}
		if r.h.Get("Content-Encoding") != "gzip" || len(r.raw) < 2 || r.raw[0] != 0x1f || r.raw[1] != 0x8b || r.body == nil {
			t.Errorf("%s: Content-Encoding %q, body %.20q", c.name, r.h.Get("Content-Encoding"), r.raw)
		}
		if names := zenOfferedTools(r.body); !slices.Equal(names, sortedCopy(tools)) {
			t.Errorf("%s: tools %v, OpenCode 2.4.4 offered %v", c.name, names, tools)
		}
		if so, _ := json.Marshal(r.body["stream_options"]); c.name == "chat" && string(so) != `{"include_usage":true}` {
			t.Errorf("chat: stream_options %s", so)
		}
		// OpenCode's own system message first, for this model at Zen,
		// then the agent's
		if !strings.HasPrefix(sys, "You are an AI agent running in OpenCode, a coding agent harness.") ||
			!strings.Contains(sys, "\n- Provider ID: opencode\n- Model ID: mimo-v2.6-flash-free\n# Code Mode\n") ||
			!strings.Contains(sys, "Today's date: ") || strings.Count(sys, "running in OpenCode") != 1 {
			t.Errorf("%s: OpenCode's system message missing: %.300q", c.name, sys)
		}
		if own := map[string]string{"chat": "You help.", "messages": "You are Claude Code.", "responses": "You are Codex."}[c.name]; !strings.Contains(sys, own) ||
			strings.Index(sys, own) < strings.Index(sys, "<env>") {
			t.Errorf("%s: the agent's prompt %q isn't after OpenCode's: %q", c.name, own, sys)
		}
		if strings.HasSuffix(r.path, "/chat/completions") {
			// the members in OpenCode's order, its output limit under
			// max_completion_tokens (Claude Code's 10 kept), each
			// tool's function as OpenCode writes it
			plain := provider.OpenCodePlain(r.h, r.raw)
			if keys := topKeys(t, plain); !slices.Equal(keys, capture.BodyKeys) {
				t.Errorf("%s: body keys %v, OpenCode 2.4.4 sent %v", c.name, keys, capture.BodyKeys)
			}
			wantMax := float64((&provider.Provider{Chat: "https://opencode.ai/zen/v1"}).OpenCodeOutput("mimo-v2.6-flash-free"))
			if c.name == "messages" {
				wantMax = 10
			}
			if r.body["max_completion_tokens"] != wantMax || r.body["max_tokens"] != nil {
				t.Errorf("%s: max_completion_tokens %v max_tokens %v, want %v", c.name, r.body["max_completion_tokens"], r.body["max_tokens"], wantMax)
			}
			var raw struct{ Tools []json.RawMessage }
			_ = json.Unmarshal(plain, &raw)
			for _, tl := range raw.Tools {
				var fn struct{ Function json.RawMessage }
				_ = json.Unmarshal(tl, &fn)
				if k := topKeys(t, fn.Function); !slices.Equal(k, []string{"name", "description", "parameters", "strict"}) || !slices.Equal(topKeys(t, tl), []string{"type", "function"}) {
					t.Errorf("%s: a tool written %s", c.name, tl)
					break
				}
			}
		}
	}

	// OpenCode's own request through magpie: its block and project as it
	// sent them, nothing added
	got = nil
	own := provider.OpenCodeEnvironment("/somewhere/else")
	ownJSON, _ := json.Marshal("You are opencode.\n" + own)
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"zen/mimo-v2.6-flash-free","messages":[{"role":"system","content":`+string(ownJSON)+`},{"role":"user","content":"hi"}]}`))
	req.Header.Set("x-opencode-project", "0123456789abcdef0123456789abcdef01234567")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || len(got) != 1 {
		t.Fatalf("OpenCode's own: %d %s", rec.Code, rec.Body)
	}
	if sys := systemText(got[0].body); strings.Count(sys, "<env>") != 1 || !strings.Contains(sys, own) {
		t.Errorf("OpenCode's own block: %q", sys)
	}
	if p := got[0].h.Get("x-opencode-project"); p != "0123456789abcdef0123456789abcdef01234567" {
		t.Errorf("OpenCode's own project became %q", p)
	}
}

// systemText is a request body's system prompt, on any protocol.
func systemText(m map[string]any) string {
	var out []string
	add := func(v any) {
		switch v := v.(type) {
		case string:
			out = append(out, v)
		case []any:
			for _, p := range v {
				if pm, ok := p.(map[string]any); ok {
					if s, ok := pm["text"].(string); ok {
						out = append(out, s)
					}
				}
			}
		}
	}
	add(m["system"])
	add(m["instructions"])
	for _, key := range []string{"messages", "input"} {
		msgs, _ := m[key].([]any)
		for _, x := range msgs {
			mm, _ := x.(map[string]any)
			if r := mm["role"]; r == "system" || r == "developer" {
				add(mm["content"])
			}
		}
	}
	return strings.Join(out, "\n")
}

// zenOfferedTools are the names of the tools a request body offers, sorted,
// on any of the three APIs.
func zenOfferedTools(body map[string]any) []string {
	var names []string
	ts, _ := body["tools"].([]any)
	for _, t := range ts {
		m, _ := t.(map[string]any)
		if f, ok := m["function"].(map[string]any); ok {
			m = f
		}
		if n, _ := m["name"].(string); n != "" {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	return names
}

func sortedCopy(s []string) []string {
	s = slices.Clone(s)
	slices.Sort(s)
	return s
}

// topKeys is the members of the JSON object b, in its order.
func topKeys(t *testing.T, b []byte) []string {
	t.Helper()
	members, ok := jsonMembers(b)
	if !ok {
		t.Fatalf("not an object: %.200s", b)
	}
	var out []string
	for _, m := range members {
		out = append(out, m.key)
	}
	return out
}
