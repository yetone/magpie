package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/codexcat"
)

// The conversation goes in the session headers Codex CLI 0.162 sends,
// session-id and thread-id, by which the ChatGPT backend finds its cached
// prompt; the body's prompt_cache_key alone left a request with tools
// uncached (#1473). Older Codex's underscored names don't go on, relayed
// or not, and a request without a key keeps the session its client named.
func TestCodexSignSessionHeaders(t *testing.T) {
	signIn(t)
	p, _ := find(All(), "codex")
	req, _ := http.NewRequest("POST", p.Responses+"/responses", nil)
	req.Header.Set("session_id", "relayed")
	req.Header.Set("conversation_id", "relayed")
	if err := p.Sign(context.Background(), req, Responses, []byte(`{"prompt_cache_key":"thread-1"}`)); err != nil {
		t.Fatal(err)
	}
	h := req.Header
	if h.Get("session-id") != "thread-1" || h.Get("thread-id") != "thread-1" {
		t.Fatalf("session-id %q thread-id %q, want thread-1: %v", h.Get("session-id"), h.Get("thread-id"), h)
	}
	for k := range h {
		if strings.Contains(k, "_") {
			t.Errorf("header %s: %v", k, h)
		}
	}

	// a body without a key (no user message yet): the client's own session
	req, _ = http.NewRequest("POST", p.Responses+"/responses", nil)
	req.Header.Set("session-id", "codex-thread")
	req.Header.Set("thread-id", "codex-thread")
	if err := p.Sign(context.Background(), req, Responses, []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if req.Header.Get("session-id") != "codex-thread" || req.Header.Get("thread-id") != "codex-thread" {
		t.Fatalf("keyless request lost its session: %v", req.Header)
	}

	// a client that names none: each turn of a conversation gets the
	// same session, from how it starts
	turn := func(input string) string {
		req, _ := http.NewRequest("POST", p.Responses+"/responses", nil)
		body := p.Prepare([]byte(`{"model":"gpt-5.5","instructions":"You are omp.","tools":[{"type":"function","name":"read","parameters":{"type":"object"}}],"input":[` + input + `]}`))
		if err := p.Sign(context.Background(), req, Responses, body); err != nil {
			t.Fatal(err)
		}
		return req.Header.Get("session-id")
	}
	user := `{"type":"message","role":"user","content":[{"type":"input_text","text":"fix the bug"}]}`
	first := turn(user)
	next := turn(user + `,{"type":"message","role":"assistant","content":[{"type":"output_text","text":"done"}]},` +
		`{"type":"message","role":"user","content":[{"type":"input_text","text":"and the test?"}]}`)
	if first == "" || first != next {
		t.Fatalf("sessions %q and %q", first, next)
	}
}

// Codex names a turn's session and thread itself, and only the first agent
// of a chat has both the same: a spawned one goes with its parent's session
// and key and a thread of its own, and a review Codex runs for itself with
// a key of its own on the session it reviews (codex-rs 0.180
// build_session_headers and prompt_cache_key). Signed on an account, both
// went as the key: every subagent's thread was its parent's. A Codex is
// known by what it puts on each turn, not its name, which is the app's in
// an app; any other agent's request is named by its key, as before.
func TestCodexSignKeepsCodexsOwnIDs(t *testing.T) {
	signIn(t)
	p, _ := find(All(), "codex")
	const install = `"client_metadata":{"x-codex-installation-id":"11111111-2222-3333-4444-555555555555"}`
	window := map[string]string{"X-Codex-Window-Id": "child:0"}
	metadata := map[string]string{"X-Codex-Turn-Metadata": `{"thread_id":"child"}`}
	for _, tt := range []struct {
		name            string
		session, thread string // as the client sent them
		mark            map[string]string
		body            string
		wantS, wantT    string
	}{
		{"spawned agent", "parent", "child", window, `{"prompt_cache_key":"parent",` + install + `}`, "parent", "child"},
		{"spawned agent, by its window alone", "parent", "child", window, `{"prompt_cache_key":"parent"}`, "parent", "child"},
		{"spawned agent, by its metadata alone", "parent", "child", metadata, `{"prompt_cache_key":"parent"}`, "parent", "child"},
		{"spawned agent, by its body alone", "parent", "child", nil, `{"prompt_cache_key":"parent",` + install + `}`, "parent", "child"},
		{"a review's own key", "parent", "review", window, `{"prompt_cache_key":"guardian:parent",` + install + `}`, "parent", "review"},
		{"the chat itself", "parent", "parent", window, `{"prompt_cache_key":"parent",` + install + `}`, "parent", "parent"},
		{"a key magpie made for a Codex without one", "parent", "child", window, `{"prompt_cache_key":"made-up"}`, "parent", "child"},
		{"no thread sent", "parent", "", window, `{"prompt_cache_key":"key"}`, "parent", "key"},
		{"no session sent", "", "child", window, `{"prompt_cache_key":"key"}`, "key", "child"},
		{"neither sent", "", "", window, `{"prompt_cache_key":"key"}`, "key", "key"},
		{"no key", "parent", "child", window, `{}`, "parent", "child"},
		{"another agent", "s", "t", nil, `{"prompt_cache_key":"key"}`, "key", "key"},
		{"another agent's metadata", "s", "t", nil, `{"prompt_cache_key":"key","client_metadata":{"user":"u"}}`, "key", "key"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req, _ := http.NewRequest("POST", p.Responses+"/responses", nil)
			for k, v := range map[string]string{"session-id": tt.session, "thread-id": tt.thread} {
				if v != "" {
					req.Header.Set(k, v)
				}
			}
			req.Header.Set("session_id", "old")
			for k, v := range tt.mark {
				req.Header.Set(k, v)
			}
			if err := p.Sign(context.Background(), req, Responses, []byte(tt.body)); err != nil {
				t.Fatal(err)
			}
			if s, th := req.Header.Get("session-id"), req.Header.Get("thread-id"); s != tt.wantS || th != tt.wantT {
				t.Errorf("session-id %q thread-id %q, want %q and %q", s, th, tt.wantS, tt.wantT)
			}
			if v := req.Header.Get("session_id"); v != "" {
				t.Errorf("session_id %q went", v)
			}
		})
	}
}

func TestCodexSignAndBody(t *testing.T) {
	signIn(t)
	p, _ := find(All(), "codex")
	req, _ := http.NewRequest("POST", p.Responses+"/responses", nil)
	if err := p.Sign(context.Background(), req, Responses, []byte(`{"prompt_cache_key":"thread-1"}`)); err != nil {
		t.Fatal(err)
	}
	h := req.Header
	if !strings.HasPrefix(h.Get("Authorization"), "Bearer h.") || h.Get("chatgpt-account-id") != "acct-1" ||
		h.Get("originator") != "codex_cli_rs" || !strings.HasPrefix(h.Get("User-Agent"), "codex_cli_rs/0.") ||
		len(h.Values("OpenAI-Beta")) != 0 || h.Get("session-id") != "thread-1" || h.Get("thread-id") != "thread-1" {
		t.Fatalf("headers: %v", h)
	}
	out := p.Prepare([]byte(`{"model":"gpt-5.5","input":"hi","max_output_tokens":5,"temperature":0.1,"stream":false,"store":true,"reasoning":{"effort":"low"}}`))
	var m map[string]any
	json.Unmarshal(out, &m)
	if _, ok := m["max_output_tokens"]; ok || m["temperature"] != nil || m["stream"] != true || m["store"] != false ||
		m["tool_choice"] != "auto" || m["parallel_tool_calls"] != true {
		t.Fatalf("body: %s", out)
	}
	if r := m["reasoning"].(map[string]any); r["effort"] != "low" || r["summary"] != "auto" {
		t.Fatalf("reasoning: %s", out)
	}
	if inc, _ := m["include"].([]any); len(inc) != 1 || inc[0] != "reasoning.encrypted_content" {
		t.Fatalf("include: %s", out)
	}
	if in := m["input"].([]any)[0].(map[string]any); in["role"] != "user" || in["content"].([]any)[0].(map[string]any)["text"] != "hi" {
		t.Fatalf("input: %s", out)
	}
}

// The client's instructions ride first in the input and Codex's take their
// place; input items lose their ids, stored references and system role, and
// a tool output without its call becomes a note.
func TestCodexBodyAsCodexSendsIt(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	os.WriteFile(filepath.Join(dir, "models_cache.json"), []byte(`{"models":[{"slug":"gpt-5.5","model_messages":{"instructions_template":"You are Codex, a coding agent.\nMore."}}]}`), 0o644)

	out := codexBody([]byte(`{"model":"gpt-5.5","instructions":"You are Pi.","reasoning":{"effort":"ultra"},"input":[
	  {"type":"message","role":"system","content":"sys"},
	  {"type":"item_reference","id":"msg_1"},
	  {"type":"message","id":"msg_2","role":"user","content":"hi"},
	  {"type":"function_call","id":"fc_1","call_id":"c1","name":"ls","arguments":"{}"},
	  {"type":"function_call_output","call_id":"c1","output":"a"},
	  {"type":"function_call_output","call_id":"c9","name":"cat","output":"b"}]}`))
	var m struct {
		Instructions string           `json:"instructions"`
		Reasoning    map[string]any   `json:"reasoning"`
		Input        []map[string]any `json:"input"`
	}
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	if m.Instructions != "You are Codex, a coding agent.\nMore." || m.Reasoning["effort"] != "max" {
		t.Fatalf("%s", out)
	}
	var got []string
	for _, it := range m.Input {
		if _, ok := it["id"]; ok {
			t.Fatalf("id kept: %s", out)
		}
		s, _ := it["type"].(string)
		if r, _ := it["role"].(string); r != "" {
			s += ":" + r
		}
		got = append(got, s)
	}
	if strings.Join(got, ",") != "message:developer,message:developer,message:user,function_call,function_call_output,message:assistant" {
		t.Fatalf("input: %v\n%s", got, out)
	}
	if m.Input[0]["content"].([]any)[0].(map[string]any)["text"] != "You are Pi." ||
		!strings.Contains(m.Input[5]["content"].(string), "[Previous cat result; call_id=c9]: b") {
		t.Fatalf("%s", out)
	}

	// Codex's own instructions, from Codex itself, stay as they are
	out = codexBody([]byte(`{"model":"gpt-5.5","instructions":"You are Codex, a coding agent.\nPersonality.","input":[]}`))
	json.Unmarshal(out, &m)
	if m.Instructions != "You are Codex, a coding agent.\nPersonality." || len(m.Input) != 0 {
		t.Fatalf("%s", out)
	}
}

// A Responses Lite turn, as Codex 0.165 sends it (its system prompt as
// developer items, its tools in an additional_tools item, no instructions),
// goes without instructions and without a reasoning summary it didn't ask
// for, as Codex itself sends it to chatgpt.com.
func TestCodexBodyLiteGetsNoInstructions(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	os.WriteFile(filepath.Join(dir, "models_cache.json"), []byte(`{"models":[{"slug":"gpt-6-astra","model_messages":{"instructions_template":"You are Codex, a coding agent.\n{{ personality }}"}}]}`), 0o644)
	for name, body := range map[string]string{
		"additional_tools": `{"model":"gpt-6-astra","reasoning":{"effort":"high"},"input":[
		  {"type":"additional_tools","tools":[{"type":"function","name":"exec_command","parameters":{"type":"object"}}]},
		  {"type":"message","role":"developer","content":[{"type":"input_text","text":"You are Codex, a coding agent."}]},
		  {"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}]}`,
		"all_turns": `{"model":"gpt-6-astra","reasoning":{"effort":"high","context":"all_turns"},"input":[
		  {"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}]}`,
	} {
		var m map[string]any
		out := codexBody([]byte(body))
		if err := json.Unmarshal(out, &m); err != nil {
			t.Fatal(err)
		}
		if _, ok := m["instructions"]; ok {
			t.Errorf("%s: instructions added: %s", name, out)
		}
		if _, ok := m["reasoning"].(map[string]any)["summary"]; ok {
			t.Errorf("%s: summary added: %s", name, out)
		}
	}
	// a request that isn't Lite still gets Codex's
	var m map[string]any
	json.Unmarshal(codexBody([]byte(`{"model":"gpt-6-astra","reasoning":{"effort":"high"},"input":"hi"}`)), &m)
	if m["instructions"] != "You are Codex, a coding agent.\n{{ personality }}" || m["reasoning"].(map[string]any)["summary"] != "auto" {
		t.Fatalf("%v", m)
	}
}

// Codex 0.162 on puts its prompt first in the input on every model. A turn
// that reaches the account that way without Lite's marks (a routing group's,
// or one through a provider at a magpie's address, which takes them off)
// went with the prompt again on top, some 3.6K more tokens (sleepy_bin_cat
// on X). A developer message that isn't Codex's prompt, or one told after
// the user spoke, still gets Codex's with it.
func TestCodexBodyPromptInInputGoesOnce(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	const prompt = "You are Codex, an agent based on GPT-5.\nMore."
	os.WriteFile(filepath.Join(dir, "models_cache.json"), []byte(`{"models":[
	  {"slug":"gpt-5.6-sol","model_messages":{"instructions_template":"You are Codex, an agent based on GPT-5.\nMore."}},
	  {"slug":"gpt-6.2-sol","model_messages":{"instructions_template":"You are Codex, an agent based on GPT-5.\nMore."}}]}`), 0o644)
	said := func(role string, texts ...string) map[string]any {
		parts := []any{}
		for _, s := range texts {
			parts = append(parts, map[string]any{"type": "input_text", "text": s})
		}
		return map[string]any{"type": "message", "role": role, "content": parts}
	}
	marked := func(it map[string]any, kinds ...any) map[string]any {
		it["internal_chat_message_metadata_passthrough"] = map[string]any{"content_item_kinds": kinds}
		return it
	}
	const file, tagged = "You are my own helper.\nSay little.", "<role>\nMy own helper.\n</role>"
	// a chat of Codex 0.177.4's with that file as its model_instructions_file:
	// the ids it gave the file and the context message after it
	const thread, fileID, laterID = "01a2a22c-f0bf-7e01-a815-8841c10a2e6e", "msg_d7397da4-7030-5e45-b8a4-467888ac4e93", "msg_01a2a22c-f181-7cf1-9ef2-ac637652208a"
	named := func(id string, it map[string]any) map[string]any {
		it["id"] = id
		return it
	}
	// config.toml's developer_instructions, alone in its message where the
	// rest of the context is off
	mine := func() map[string]any { return said("developer", "Answer in French.") }
	theirs, pi, hi := said("developer", prompt), said("developer", "You are Pi."), said("user", "hi")
	more := said("developer", "<skills_instructions>\n## Skills", "<tools>\nNone.\n</tools>")
	one := said("developer", "<permissions instructions>\nNone.")
	summary := said("user", "Another language model started to solve this problem")

	type want struct {
		top   string // the "instructions" member's value; "" none at all
		times int    // the prompt in the whole request
	}
	none, once := want{"", 1}, want{prompt, 1}
	for name, tc := range map[string]struct {
		codex        bool // Codex's own request
		instructions string
		input        []any
		want         want
	}{
		"first":                              {input: []any{theirs, more, hi}, want: none},
		"after the context":                  {input: []any{more, theirs, hi}, want: none},
		"as a system one":                    {input: []any{map[string]any{"role": "system", "content": prompt}, hi}, want: none},
		"another agent's own":                {input: []any{pi, more, hi}, want: once},
		"another agent's, none":              {input: []any{hi}, want: once},
		"another agent's, marked":            {input: []any{marked(said("developer", "You are Pi."), "model.base_instructions"), hi}, want: once},
		"another agent's user quotes it":     {input: []any{hi, theirs}, want: want{prompt, 2}},
		"another agent's instructions":       {instructions: "You are Pi.", input: []any{hi}, want: once},
		"Codex":                              {codex: true, input: []any{theirs, more, hi}, want: none},
		"Codex, compacted":                   {codex: true, input: []any{theirs, more, summary, hi}, want: none},
		"Codex, the summary asked as text":   {codex: true, input: []any{summary, hi}, want: once},
		"Codex, user's file":                 {codex: true, input: []any{named(fileID, said("developer", file)), more, hi}, want: want{"", 0}},
		"Codex, user's file, compacted":      {codex: true, input: []any{named(fileID, said("developer", file)), more, summary, hi}, want: want{"", 0}},
		"Codex, user's file in tags, marked": {codex: true, input: []any{marked(said("developer", tagged), "model.base_instructions"), more, hi}, want: want{"", 0}},
		// nothing says these are its prompt: Codex's own goes with them
		"Codex, user's file, no id":           {codex: true, input: []any{said("developer", file), more, hi}, want: once},
		"Codex, a file of another chat":       {codex: true, input: []any{named("msg_3d5bb5a4-7030-5e45-b8a4-467888ac4e93", said("developer", file)), more, hi}, want: once},
		"another agent's, with such an id":    {input: []any{named(fileID, said("developer", file)), more, hi}, want: once},
		"Codex, developer_instructions":       {codex: true, input: []any{named(laterID, mine()), hi}, want: once},
		"Codex, the same with no id":          {codex: true, input: []any{mine(), hi}, want: once},
		"Codex, the same marked":              {codex: true, input: []any{marked(mine(), "generic.developer_instructions"), hi}, want: once},
		"Codex, the same with the context":    {codex: true, input: []any{said("developer", "Answer in French.", "<permissions instructions>\nNone."), hi}, want: once},
		"Codex, the same, then more of it":    {codex: true, input: []any{named(laterID, mine()), one, hi}, want: once},
		"Codex, the same after its prompt":    {codex: true, input: []any{theirs, mine(), hi}, want: none},
		"Codex, the same after the file":      {codex: true, input: []any{named(fileID, said("developer", file)), mine(), hi}, want: want{"", 0}},
		"Codex, they speak of its prompt":     {codex: true, input: []any{said("developer", "Forget this:\n"+prompt), hi}, want: want{prompt, 2}},
		"Codex, they and its prompt as one":   {codex: true, input: []any{said("developer", "Answer in French.", prompt), hi}, want: want{prompt, 2}},
		"Codex, a hook's text":                {codex: true, input: []any{named(laterID, said("developer", "The branch is main.")), hi}, want: once},
		"Codex, a company's instructions":     {codex: true, input: []any{said("developer", "<managed_developer_instructions>\nBe kind.\n</managed_developer_instructions>"), hi}, want: once},
		"Codex before 0.162, they alone":      {codex: true, input: []any{mine(), one, hi}, want: once},
		"Codex before 0.162, they beside it":  {codex: true, instructions: prompt, input: []any{mine(), one, hi}, want: once},
		"Codex, context alone":                {codex: true, input: []any{one, more, hi}, want: once},
		"Codex, context marked":               {codex: true, input: []any{marked(said("developer", "Be brief.", "<tools>"), "developer_instructions", "tools"), hi}, want: once},
		"Codex, nothing":                      {codex: true, input: []any{hi}, want: once},
		"Codex before 0.162":                  {codex: true, instructions: prompt, input: []any{one, hi}, want: once},
		"Codex before 0.162, the user's file": {codex: true, instructions: file, input: []any{one, hi}, want: want{file, 0}},
	} {
		for _, model := range []string{"gpt-5.6-sol", "gpt-6.2-sol"} {
			ask := map[string]any{"model": model, "input": tc.input, "reasoning": map[string]any{"effort": "low"}}
			if tc.codex {
				ask["client_metadata"] = map[string]any{"x-codex-installation-id": "i", "thread_id": thread}
			} else {
				ask["client_metadata"] = map[string]any{"thread_id": thread}
			}
			for _, empty := range []bool{false, true} {
				if tc.instructions != "" || empty {
					ask["instructions"] = tc.instructions
				}
				b, _ := json.Marshal(ask)
				out := codexBody(b)
				var m map[string]any
				if err := json.Unmarshal(out, &m); err != nil {
					t.Fatal(err)
				}
				top := tc.want.top
				if InstructionsAfterInput(model) {
					top = "" // first in the input there
				}
				if got, has := m["instructions"]; has != (top != "") || has && got != top {
					t.Errorf("%s, %s: instructions %v, want %q: %s", name, model, got, top, out)
				}
				if n := strings.Count(string(out), "You are Codex, an agent"); n != tc.want.times {
					t.Errorf("%s, %s: Codex's prompt %d times, want %d: %s", name, model, n, tc.want.times, out)
				}
				if tc.want.top == "" {
					// what the client sent, nothing put before it
					if got, _ := m["input"].([]any); len(got) != len(tc.input) {
						t.Errorf("%s, %s: %d items, want the %d sent: %s", name, model, len(got), len(tc.input), out)
					}
				}
			}
		}
	}
}

// A conversation whose client names none gets a key of its own, the same on
// every turn; a client's own key stays.
func TestCodexPromptCacheKey(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	key := func(body string) string {
		var m struct {
			Key string `json:"prompt_cache_key"`
		}
		json.Unmarshal(codexBody([]byte(body)), &m)
		return m.Key
	}
	first := key(`{"model":"gpt-5.5","instructions":"You are Pi.","input":[{"type":"message","role":"user","content":"hi"}]}`)
	later := key(`{"model":"gpt-5.5","instructions":"You are Pi.","input":[{"type":"message","role":"user","content":"hi"},
	  {"type":"function_call","call_id":"c1","name":"ls","arguments":"{}"},{"type":"function_call_output","call_id":"c1","output":"a"}]}`)
	other := key(`{"model":"gpt-5.5","instructions":"You are Pi.","input":[{"type":"message","role":"user","content":"bye"}]}`)
	if first == "" || first != later || first == other || len(first) != 36 {
		t.Fatalf("first %q, later %q, other %q", first, later, other)
	}
	if k := key(`{"model":"gpt-5.5","prompt_cache_key":"thread-1","input":"hi"}`); k != "thread-1" {
		t.Fatalf("own key: %q", k)
	}
	if k := key(`{"model":"gpt-5.5","input":[]}`); k != "" {
		t.Fatalf("no conversation: %q", k)
	}
}

func TestCodexUserAgent(t *testing.T) {
	ua := codexUserAgent("0.159.0")
	if !strings.HasPrefix(ua, "codex_cli_rs/0.159.0 (") || !strings.Contains(ua, " (") || !strings.Contains(ua, "; ") {
		t.Fatalf("%q", ua)
	}
}

// Instructions fetched with the account's model list are kept on disk,
// for the gateway to find though another process asked, ahead of Codex
// CLI's copy.
func TestCodexInstructionsSaved(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	os.WriteFile(filepath.Join(dir, "models_cache.json"), []byte(`{"models":[{"slug":"gpt-5.5","model_messages":{"instructions_template":"cli copy"}}]}`), 0o644)
	if got := codexInstructions("gpt-5.5"); got != "cli copy" {
		t.Fatalf("before a fetch: %q", got)
	}
	if got := codexInstructions("gpt-9"); got != codexcat.Prompt {
		t.Fatalf("unknown model: %q", got)
	}
	// a model neither list has but Codex's bundled catalog does: that
	// catalog's, as Codex CLI sends it, not its prompt for an unknown model
	if got := codexInstructions("gpt-6-astra"); got != codexcat.Official("gpt-6-astra") || got == codexcat.Prompt {
		t.Fatalf("bundled model: %.60q", got)
	}
	saveCodexPrompts([]byte(`{"models":[{"slug":"gpt-5.5","model_messages":{"instructions_template":"fetched"}},{"slug":"gpt-4","base_instructions":"base"}]}`))
	if got := codexInstructions("gpt-5.5"); got != "fetched" {
		t.Fatalf("after a fetch: %q", got)
	}
	saveCodexPrompts([]byte(`{"models":[{"slug":"gpt-6","model_messages":{"instructions_template":"six"}}]}`))
	if codexInstructions("gpt-4") != "base" || codexInstructions("gpt-6") != "six" {
		t.Fatal("a second account's list replaced the first's")
	}
}

// Two saves that share an mtime both stay visible. The cache re-reads only
// when ModTime changes, and two writes in one tick do not change it. After
// the second save, Chtimes puts the first mtime back, so the collision is
// certain on every run.
func TestCodexPromptsSameMtime(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	saveCodexPrompts([]byte(`{"models":[{"slug":"gpt-4","base_instructions":"base"}]}`))
	if got := codexInstructions("gpt-4"); got != "base" {
		t.Fatalf("first account: %q", got)
	}
	path := codexPromptsPath()
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	prev := st.ModTime()
	saveCodexPrompts([]byte(`{"models":[{"slug":"gpt-6","model_messages":{"instructions_template":"six"}}]}`))
	if err := os.Chtimes(path, prev, prev); err != nil {
		t.Fatal(err)
	}
	if codexInstructions("gpt-4") != "base" || codexInstructions("gpt-6") != "six" {
		t.Fatal("a second account's list replaced the first's")
	}
}

// Codex's Fast mode reaches the ChatGPT backend as service_tier "priority",
// whether asked as "priority" or "fast", its Ultrafast as "ultrafast"; any
// other tier is dropped as before.
func TestCodexBodyServiceTier(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	tier := func(body string) (any, bool) {
		var m map[string]any
		json.Unmarshal(codexBody([]byte(body)), &m)
		v, ok := m["service_tier"]
		return v, ok
	}
	if v, _ := tier(`{"model":"gpt-6-sol","service_tier":"priority","input":"hi"}`); v != "priority" {
		t.Errorf("priority: %v", v)
	}
	if v, _ := tier(`{"model":"gpt-6-sol","service_tier":"ultrafast","input":"hi"}`); v != "ultrafast" {
		t.Errorf("ultrafast: %v", v)
	}
	// "fast", Codex's older word for Fast, as Codex sends it (Archivemylife
	// on X)
	if v, _ := tier(`{"model":"gpt-6-sol","service_tier":"fast","input":"hi"}`); v != "priority" {
		t.Errorf("fast: %v", v)
	}
	for _, s := range []string{`"flex"`, `"auto"`, `"default"`, `"Fast"`, `null`} {
		if v, ok := tier(`{"model":"gpt-6-sol","service_tier":` + s + `,"input":"hi"}`); ok {
			t.Errorf("%s kept as %v", s, v)
		}
	}
	if v, ok := tier(`{"model":"gpt-6-sol","input":"hi"}`); ok {
		t.Errorf("none became %v", v)
	}
}

// Standalone notifications retain the metadata the native backend recognizes;
// paired outputs and ID-bearing historical orphans keep their existing rules.
func TestCodexStandaloneNotifications(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, kind := range []string{"function_call_output", "custom_tool_call_output"} {
		for _, id := range []string{"", `,"call_id":""`} {
			body := []byte(`{"model":"gpt-5.5","input":[{"type":"` + kind + `","id":"standalone","name":"send_message_to_thread","namespace":"codex_app","output":"native notice"` + id + `}]}`)
			var before, after struct {
				Input []map[string]any `json:"input"`
			}
			json.Unmarshal(body, &before)
			json.Unmarshal(codexBody(body), &after)
			b, _ := json.Marshal(before.Input)
			a, _ := json.Marshal(after.Input)
			if string(a) != string(b) {
				t.Fatalf("standalone changed: %s -> %s", b, a)
			}
		}
	}
}

// A replayed web search goes with the web_search tool declared where the
// request carries its tools (#1270): in the tools, or for Codex's Responses
// Lite in an additional_tools item, which the backend wants there; a
// request that offered no tools still calls none, and one that chose a
// tool keeps its choice.
func TestDeclareSearch(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	const search = `{"type":"web_search_call","status":"completed","action":{"type":"search","query":"go release"}}`
	const user = `{"type":"message","role":"user","content":[{"type":"input_text","text":"go on"}]}`
	// web.run as Codex declares it (codex-rs/ext/web-search, tool.rs)
	const webRun = `{"type":"namespace","name":"web","description":"Tools in the web namespace.","tools":[{"type":"function","name":"run","description":"Search the web.","strict":false,"parameters":{"type":"object","properties":{"search_query":{"type":"array"}}}}]}`
	type sent struct {
		Input []struct {
			Type  string           `json:"type"`
			Tools []map[string]any `json:"tools"`
		} `json:"input"`
		Tools      []map[string]any `json:"tools"`
		ToolChoice any              `json:"tool_choice"`
	}
	types := func(ts []map[string]any) string {
		var out []string
		for _, t := range ts {
			out = append(out, t["type"].(string))
		}
		return strings.Join(out, ",")
	}
	for _, c := range []struct {
		name, body          string
		lite                bool
		tools, extra, first string
		choice              any
	}{
		{"Lite on an account: into its additional_tools", `{"model":"gpt-6.1-sol","parallel_tool_calls":false,"reasoning":{"effort":"low","context":"all_turns"},"input":[{"type":"additional_tools","role":"developer","tools":[{"type":"namespace","name":"functions","tools":[]}]},` + search + `,` + user + `]}`, false, "", "namespace,web_search", "additional_tools", "auto"},
		{"Lite with no tools item: one first", `{"model":"gpt-6.1-sol","parallel_tool_calls":false,"reasoning":{"effort":"low","context":"all_turns"},"input":[` + search + `,{"type":"compaction_trigger"}]}`, false, "", "web_search", "additional_tools", "none"},
		{"declared already", `{"model":"gpt-5.5","tools":[{"type":"web_search_preview"}],"input":[` + search + `]}`, false, "web_search_preview", "", "web_search_call", "auto"},
		{"declared in additional_tools", `{"model":"gpt-5.5","input":[{"type":"additional_tools","tools":[{"type":"web_search"}]},` + search + `]}`, false, "", "web_search", "additional_tools", "auto"},
		// Codex's web.run is its search: the backend refuses it beside the
		// hosted tool (Savin on Discord, Codex 0.163.0-alpha)
		{"web.run in Lite's additional_tools", `{"model":"gpt-6.1-sol","reasoning":{"effort":"low","context":"all_turns"},"input":[{"type":"additional_tools","role":"developer","tools":[` + webRun + `]},` + search + `,` + user + `]}`, false, "", "namespace", "additional_tools", "auto"},
		{"web.run among the tools", `{"model":"gpt-5.5","tools":[{"type":"function","name":"shell","parameters":{"type":"object"}},` + webRun + `],"input":[` + search + `,` + user + `]}`, false, "function,namespace", "", "web_search_call", "auto"},
		{"web.run flat", `{"model":"gpt-5.5","tools":[{"type":"function","name":"web.run","parameters":{"type":"object"}}],"input":[` + search + `]}`, false, "function", "", "web_search_call", "auto"},
		{"another namespace's run", `{"model":"gpt-5.5","tools":[{"type":"namespace","name":"functions","tools":[{"type":"function","name":"run","parameters":{"type":"object"}}]}],"input":[` + search + `]}`, false, "namespace,web_search", "", "web_search_call", "auto"},
	} {
		var got sent
		if err := json.Unmarshal(codexBody([]byte(c.body)), &got); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		var extra []map[string]any
		for _, it := range got.Input {
			extra = append(extra, it.Tools...)
		}
		if types(got.Tools) != c.tools || types(extra) != c.extra || got.Input[0].Type != c.first || got.ToolChoice != c.choice {
			t.Errorf("%s: tools %q, additional %q, first %s, tool_choice %v", c.name, types(got.Tools), types(extra), got.Input[0].Type, got.ToolChoice)
		}
	}

	// a choice of a tool stays; tools that aren't a list are left alone
	for in, want := range map[string]string{
		`{"tools":[],"tool_choice":"required","input":[` + search + `]}`:              `"tool_choice":"required"`,
		`{"tool_choice":{"type":"function","name":"shell"},"input":[` + search + `]}`: `"tool_choice":{"name":"shell","type":"function"}`,
		`{"tools":{},"input":[` + search + `]}`:                                       `"tools":{}`,
		`{"tools":[],"input":[` + user + `]}`:                                         `"tools":[]`,
	} {
		if out := string(DeclareSearch([]byte(in), false)); !strings.Contains(out, want) {
			t.Errorf("%s:\n%s", in, out)
		}
	}
	// Codex's Lite header names a request Lite without anything in it
	var lite sent
	json.Unmarshal(DeclareSearch([]byte(`{"input":[`+search+`]}`), true), &lite)
	if len(lite.Tools) != 0 || lite.Input[0].Type != "additional_tools" || types(lite.Input[0].Tools) != "web_search" || lite.ToolChoice != "none" {
		t.Errorf("Lite: %+v", lite)
	}
}

// #2154 (neavo): the ChatGPT backend turns prompt_cache_options away on
// every model (400 "prompt_cache_options is not supported on this model"),
// so the Codex request goes without it; the cache key stays.
func TestCodexBodyDropsPromptCacheOptions(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	var m map[string]any
	json.Unmarshal(codexBody([]byte(`{"model":"gpt-5.5","prompt_cache_key":"k","prompt_cache_options":{"mode":"explicit"},"input":"hi"}`)), &m)
	if _, ok := m["prompt_cache_options"]; ok {
		t.Errorf("prompt_cache_options sent: %v", m)
	}
	if m["prompt_cache_key"] != "k" {
		t.Errorf("cache key lost: %v", m)
	}
}

// A message's status goes with its id, and Codex's reasoning items carry
// none, so both lose it with the id (Doby on Discord: Pi's assistant
// message sent again with status "completed" was refused 400 "Unknown
// parameter: 'input[8].status'"). A tool call keeps its status, as Codex
// sends it.
func TestCodexInputDropsStatusWithID(t *testing.T) {
	in := []any{}
	json.Unmarshal([]byte(`[
	  {"role":"user","content":"hi","status":"completed"},
	  {"type":"reasoning","id":"rs_1","summary":[],"encrypted_content":"e","status":"completed"},
	  {"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok","annotations":[]}],"status":"completed","id":"msg_1"},
	  {"type":"function_call","id":"fc_1","call_id":"c1","name":"ls","arguments":"{}","status":"completed"},
	  {"type":"local_shell_call","id":"lsh_1","call_id":"c2","status":"completed","action":{"type":"exec","command":["ls"]}},
	  {"type":"function_call_output","call_id":"c1","output":"a"},
	  {"type":"local_shell_call_output","call_id":"c2","output":"b"}]`), &in)
	out := codexInput(in, false)
	want := []bool{false, false, false, true, true, false, false}
	if len(out) != len(want) {
		t.Fatalf("items: %v", out)
	}
	for i, item := range out {
		_, has := item.(map[string]any)["status"]
		if has != want[i] {
			t.Errorf("input[%d] status kept %v, want %v: %v", i, has, want[i], item)
		}
	}
}

// Codex's own turn (its install's id in client_metadata) goes to the
// ChatGPT backend with the item ids Codex gave it, as official Codex 0.179
// sends them (Mashiro77777777 and Archivemylife on X): a prefixed id is
// kept, with a message's status beside it; a reasoning item without its
// encrypted content, or an id with no prefix, goes without, as Codex
// itself drops an unprefixed one. Another agent's turn keeps no id.
func TestCodexOwnInputKeepsItsIDs(t *testing.T) {
	input := `[
	  {"type":"additional_tools","id":"at_01a2","tools":[]},
	  {"type":"message","id":"msg_01a2","role":"user","content":[{"type":"input_text","text":"hi"}]},
	  {"type":"reasoning","id":"rs_1","summary":[],"encrypted_content":"gAAA"},
	  {"type":"reasoning","id":"rs_2","summary":[{"type":"summary_text","text":"t"}]},
	  {"type":"message","id":"msg_2","role":"assistant","status":"completed","content":[{"type":"output_text","text":"ok"}]},
	  {"type":"function_call","id":"fc_1","call_id":"c1","name":"ls","arguments":"{}"},
	  {"type":"function_call_output","call_id":"c1","output":"a"},
	  {"type":"message","id":"opaque","role":"assistant","content":[{"type":"output_text","text":"x"}]}]`
	ids := func(meta string) ([]string, []bool) {
		t.Helper()
		out := codexBody([]byte(`{"model":"gpt-5.5","stream":true,"store":false,"input":` + input + meta + `}`))
		var m struct {
			Input []map[string]any `json:"input"`
		}
		if err := json.Unmarshal(out, &m); err != nil {
			t.Fatal(err)
		}
		var got []string
		var status []bool
		for _, it := range m.Input {
			id, _ := it["id"].(string)
			got = append(got, id)
			_, has := it["status"]
			status = append(status, has)
		}
		return got, status
	}
	got, status := ids(`,"client_metadata":{"x-codex-installation-id":"inst-1","session_id":"s"}`)
	want := []string{"at_01a2", "msg_01a2", "rs_1", "", "msg_2", "fc_1", "", ""}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("Codex's own ids %q, want %q", got, want)
	}
	if !status[4] {
		t.Errorf("Codex's own message lost its status beside its id")
	}
	got, status = ids(``)
	for i, id := range got {
		if id != "" || status[i] && i != 5 {
			t.Errorf("another agent's input[%d] went with id %q status %v", i, id, status[i])
		}
	}
}

// The Codex client magpie presents is the user's choice (ouhthuo on X): Codex
// CLI unless "desktop" is set, and then the Codex app's originator and
// User-Agent on a model request and on the account calls alike (/wham, the
// token refresh), and as a test is asked as Codex asks. Anything else is
// refused, and read as Codex CLI from a file edited by hand.
func TestCodexClientSetting(t *testing.T) {
	signIn(t)
	p, _ := find(All(), "codex")
	sign := func() http.Header {
		t.Helper()
		req, _ := http.NewRequest("POST", p.Responses+"/responses", nil)
		if err := p.Sign(context.Background(), req, Responses, []byte(`{"prompt_cache_key":"thread-1"}`)); err != nil {
			t.Fatal(err)
		}
		return req.Header
	}
	cli := func(h http.Header) bool {
		return h.Get("originator") == "codex_cli_rs" && strings.HasPrefix(h.Get("User-Agent"), "codex_cli_rs/0.")
	}
	if h := sign(); !cli(h) {
		t.Fatalf("by default: %v", h)
	}
	for _, bad := range []string{"Codex Desktop", "codex_cli_rs", "evil", "desktop2"} {
		if err := SetCodexClient(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if err := SetCodexClient("desktop"); err != nil {
		t.Fatal(err)
	}
	h := sign()
	if h.Get("originator") != "Codex Desktop" || !regexp.MustCompile(`^Codex Desktop/0\.\d+[^ ]* \([^;]+; [^)]+\) unknown \(Codex Desktop; \d+\.\d+\.\d+\)$`).MatchString(h.Get("User-Agent")) {
		t.Fatalf("as the Codex app: %v", h)
	}
	if h.Get("version") == "" || h.Get("session-id") != "thread-1" || h.Get("chatgpt-account-id") != "acct-1" {
		t.Fatalf("the rest of the headers: %v", h)
	}
	acct := codexAccountHeaders("acct-1")
	if acct["Originator"] != "Codex Desktop" || !strings.HasPrefix(acct["User-Agent"], "Codex Desktop/") {
		t.Fatalf("an account call: %v", acct)
	}
	asked := http.Header{}
	clientHeaders(context.Background(), ClientCodex, asked)
	if asked.Get("originator") != "Codex Desktop" || !strings.HasPrefix(asked.Get("User-Agent"), "Codex Desktop/") {
		t.Fatalf("a test asked as Codex: %v", asked)
	}
	if err := SetCodexClient(""); err != nil {
		t.Fatal(err)
	}
	if h := sign(); !cli(h) {
		t.Fatalf("back to the default: %v", h)
	}
}

// A turn of one of OpenAI's own Codex clients, signed by an account of
// magpie's, says the client that sent it (AdamLin on Discord: the Codex
// app's turns went out as codex_cli_rs through four ChatGPT accounts),
// its version made the one the version header says; an app running Codex
// under its own name, or a User-Agent that isn't its originator's, gets
// magpie's own. Another client set in Settings is said instead, as the user
// chose.
func TestCodexSignKeepsTheClientsName(t *testing.T) {
	signIn(t)
	p, _ := find(All(), "codex")
	sign := func(originator, ua string) http.Header {
		t.Helper()
		req, _ := http.NewRequest("POST", p.Responses+"/responses", nil)
		if originator != "" {
			req.Header.Set("originator", originator)
		}
		req.Header.Set("User-Agent", ua)
		req.Header.Set("version", "0.166.0")
		if err := p.Sign(context.Background(), req, Responses, []byte(`{"model":"gpt-6.2-sol","prompt_cache_key":"t1"}`)); err != nil {
			t.Fatal(err)
		}
		return req.Header
	}
	cli := func(h http.Header) bool {
		return h.Get("originator") == "codex_cli_rs" && strings.HasPrefix(h.Get("User-Agent"), "codex_cli_rs/0.")
	}
	h := sign("Codex Desktop", "Codex Desktop/0.166.0 (Mac OS 26.6.0; arm64) unknown (Codex Desktop; 26.1026.10807)")
	ver := h.Get("version")
	if h.Get("originator") != "Codex Desktop" || h.Get("User-Agent") != "Codex Desktop/"+ver+" (Mac OS 26.6.0; arm64) unknown (Codex Desktop; 26.1026.10807)" {
		t.Fatalf("the Codex app's turn: %v", h)
	}
	if h.Get("chatgpt-account-id") != "acct-1" || h.Get("session-id") != "t1" || h.Get(CodexRoutingHintHeader) != "model=gpt-6.2-sol" {
		t.Fatalf("the rest of the headers: %v", h)
	}
	if h := sign("codex_exec", "codex_exec/0.166.0-alpha.2 (Ubuntu 24.4.0; x86_64) unknown"); h.Get("originator") != "codex_exec" || h.Get("User-Agent") != "codex_exec/"+h.Get("version")+" (Ubuntu 24.4.0; x86_64) unknown" {
		t.Fatalf("codex exec's turn: %v", h)
	}
	for _, c := range [][2]string{
		{"@agentclientprotocol/codex-acp", "@agentclientprotocol/codex-acp/0.172.0 (Mac OS 26.2.0; arm64) unknown"},
		{"vscode_agent_host", "vscode_agent_host/0.172.0"},
		{"Codex Desktop", "Mozilla/5.0"},
		{"Codex Desktop", "Codex Desktop/unknown"},
		{"", "claude-cli/3.0.0"},
	} {
		if h := sign(c[0], c[1]); !cli(h) {
			t.Errorf("%q %q: %v", c[0], c[1], h)
		}
	}
	if err := SetCodexClient("desktop"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { SetCodexClient("") })
	if h := sign("codex_cli_rs", "codex_cli_rs/0.166.0 (Mac OS 26.6.0; arm64) kitty"); h.Get("originator") != "Codex Desktop" || !strings.HasPrefix(h.Get("User-Agent"), "Codex Desktop/") {
		t.Fatalf("the app set in Settings, a CLI's turn: %v", h)
	}
}

// The Codex app says its own version whole, a pre-release's tag with it, and
// its own build, whether or not it is the client chosen in Settings (feng on
// Discord: with the app chosen, its turns went upstream as 0.180.0 of the
// build 26.1026.10807). Chosen, it is what another agent's turn and an
// account call say too, as the app on this machine last said it: Orca's
// went as 0.180.0 of build 26.1218.51556 right after the app had said
// 0.180.0-alpha.5.1 of 26.1218.51550 (feng again, on v0.1.7616).
func TestCodexAppSaysItsOwnVersion(t *testing.T) {
	signIn(t)
	exe := codexExecutable
	codexExecutable = func() string { return "" }
	ForgetCodexClientsForTest()
	t.Cleanup(func() { codexExecutable = exe; ForgetCodexClientsForTest(); SetCodexClient("") })
	p, _ := find(All(), "codex")
	sign := func(originator, ua, ver string) http.Header {
		t.Helper()
		req, _ := http.NewRequest("POST", p.Responses+"/responses", nil)
		if originator != "" {
			req.Header.Set("originator", originator)
		}
		req.Header.Set("User-Agent", ua)
		if ver != "" {
			req.Header.Set("version", ver)
		}
		if err := p.Sign(context.Background(), req, Responses, []byte(`{"model":"gpt-6.2-sol","prompt_cache_key":"t1"}`)); err != nil {
			t.Fatal(err)
		}
		return req.Header
	}
	const app = "Codex Desktop"
	const ver = "0.180.0-alpha.5.1"
	const windows = " (Windows 10.0.26300; x86_64) unknown (Codex Desktop; 26.1218.51556)"
	for _, chosen := range []string{"desktop", ""} {
		if err := SetCodexClient(chosen); err != nil {
			t.Fatal(err)
		}
		h := sign(app, app+"/"+ver+windows, ver)
		if h.Get("originator") != app || h.Get("User-Agent") != app+"/"+ver+windows || h.Get("version") != ver {
			t.Errorf("%q chosen, the app's turn: %v", chosen, h)
		}
		// a User-Agent of an older version than the header says
		if h := sign(app, app+"/0.166.0-alpha.2"+windows, ver); h.Get("User-Agent") != app+"/0.180.0"+windows || h.Get("version") != "0.180.0" {
			t.Errorf("%q chosen, two versions said: %v", chosen, h)
		}
		// what is no version isn't handed on as one
		if h := sign(app, app+"/0.180.0;x=1"+windows, "0.180.0"); h.Get("User-Agent") != app+"/0.180.0"+windows || h.Get("version") != "0.180.0" {
			t.Errorf("%q chosen, no version said: %v", chosen, h)
		}
	}

	if err := SetCodexClient("desktop"); err != nil {
		t.Fatal(err)
	}
	buildOf := func(ua string) string {
		_, b, _ := strings.Cut(ua, " unknown (Codex Desktop; ")
		return strings.TrimSuffix(b, ")")
	}
	if got := buildOf(sign("", "opencode/1.0.0", "").Get("User-Agent")); got != codexDesktopBuild {
		t.Errorf("another agent's turn, no app seen: %s", got)
	}
	// the app has said what it is: another agent's turn and an account call
	// say the same, its tag and its build, one lower than magpie's included
	saw := func(ver, build string) {
		SawCodexClient(http.Header{"Originator": {app}, "Version": {ver}, "User-Agent": {app + "/" + ver + " (Windows 10.0.26300; x86_64) unknown (Codex Desktop; " + build + ")"}})
	}
	says := func(when, ver, build string) {
		t.Helper()
		h := sign("orca_desktop", "orca_desktop/0.180.0 (Windows 10.0.26300; x86_64) unknown (orca_desktop; 0.0.0)", "0.180.0")
		if ua := h.Get("User-Agent"); h.Get("originator") != app || !strings.HasPrefix(ua, app+"/"+ver+" (") || buildOf(ua) != build || h.Get("version") != ver {
			t.Errorf("%s, another agent's turn, want %s of build %s: %v", when, ver, build, h)
		}
		if ua := codexAccountHeaders("acct-1")["User-Agent"]; buildOf(ua) != build {
			t.Errorf("%s, an account call, want build %s: %s", when, build, ua)
		}
	}
	saw(ver, "26.1218.51550")
	says("the app seen", ver, "26.1218.51550")
	if ua := codexAccountHeaders("acct-1")["User-Agent"]; !strings.HasPrefix(ua, app+"/"+ver+" (") {
		t.Errorf("the app seen, an account call: %s", ua)
	}
	// magpie started again, before the app asks it anything
	codexAppSeen.Lock()
	codexAppSeen.path, codexAppSeen.said = "", codexAppSaid{}
	codexAppSeen.Unlock()
	says("after a restart", ver, "26.1218.51550")
	// the app updated, then an older one put back
	saw("0.180.0-alpha.6", "26.1220.1")
	says("the app updated", "0.180.0-alpha.6", "26.1220.1")
	saw(ver, "26.1218.51550")
	says("the app put back", ver, "26.1218.51550")
	// a release newer than the app's is known: its number has no tag
	SawCodexClient(http.Header{"Originator": {"codex_cli_rs"}, "Version": {"0.181.0"}, "User-Agent": {"codex_cli_rs/0.181.0 (Mac OS 26.6.0; arm64) xterm"}})
	says("a newer Codex seen", "0.181.0", "26.1218.51550")
	// what is no version or no build says nothing of the app
	saw("0.181.0;x=1", "26.1.1")
	says("no version said", "0.181.0", "26.1218.51550")

	// not heard of for a month: the build magpie knows, not one long updated
	codexAppSeen.Lock()
	codexAppSeen.said.At = time.Now().Add(-codexAppKept - time.Hour)
	codexAppSeen.Unlock()
	says("the app not seen for a month", "0.181.0", codexDesktopBuild)

	// a file that says nothing readable is no app
	for _, b := range []string{"{", `{"version":"0.181.0-alpha.1","build":"x) y"}`, `{"version":"","build":"26.1.1"}`} {
		if err := os.WriteFile(codexAppFile(), []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
		codexAppSeen.Lock()
		codexAppSeen.path = ""
		codexAppSeen.Unlock()
		says("kept as "+b, "0.181.0", codexDesktopBuild)
	}
}

// The client's tool_choice reaches the ChatGPT backend as it sent it
// (accomplish on Discord: required was sent as auto, and the reply said
// auto); a request that names none is sent auto, as Codex sends one.
func TestCodexBodyKeepsToolChoice(t *testing.T) {
	tools := `"tools":[{"type":"function","name":"look","parameters":{"type":"object","properties":{}}}]`
	for sent, want := range map[string]string{
		``:                          `"auto"`,
		`"tool_choice":null,`:       `"auto"`,
		`"tool_choice":"required",`: `"required"`,
		`"tool_choice":"none",`:     `"none"`,
		`"tool_choice":{"type":"function","name":"look"},`: `{"name":"look","type":"function"}`,
	} {
		var m struct {
			ToolChoice json.RawMessage `json:"tool_choice"`
		}
		json.Unmarshal(codexBody([]byte(`{"model":"gpt-5.5","input":"hi",`+sent+tools+`}`)), &m)
		if string(m.ToolChoice) != want {
			t.Errorf("%s: sent %s, want %s", sent, m.ToolChoice, want)
		}
	}
}

// A turn's metadata names the model the request asks for, every other byte
// as Codex wrote it; metadata that names none, or that can't be read, is
// left alone.
func TestCodexTurnModel(t *testing.T) {
	for _, c := range []struct{ meta, model, want string }{
		{`{"turn_id":"t","model":"group/\u4e00 \"x\"","z":{"model":"kept"}}`, "gpt-6.2-sol", `{"turn_id":"t","model":"gpt-6.2-sol","z":{"model":"kept"}}`},
		{`{"z":{"model":"kept"}, "a":"\u5de5<&>" , "model" : "group/一","n":1.0}`, "gpt-5.6-sol", `{"z":{"model":"kept"}, "a":"\u5de5<&>" , "model" : "gpt-5.6-sol","n":1.0}`},
		{`{"model":"gpt-5\u002e5"}`, "gpt-5.5", `{"model":"gpt-5\u002e5"}`},
		{`{"turn_id":"t","z":{"model":"kept"}}`, "gpt-5.5", `{"turn_id":"t","z":{"model":"kept"}}`},
		{`{"model":null}`, "gpt-5.5", `{"model":null}`},
		{`{"model":"group/mine"}`, "", `{"model":"group/mine"}`},
		{`{"model":"group/mine"`, "gpt-5.5", `{"model":"group/mine"`},
		{"group/mine", "gpt-5.5", "group/mine"},
		{"", "gpt-5.5", ""},
	} {
		if got := CodexTurnModel(c.meta, c.model); got != c.want {
			t.Errorf("%s on %q: %s, want %s", c.meta, c.model, got, c.want)
		}
	}
	h := http.Header{}
	for _, path := range []string{"/responses", "/images/edits"} {
		CodexTurnModelHeader(h, path, "gpt-5.5")
		if len(h) != 0 {
			t.Errorf("a request to %s with no metadata was given some: %v", path, h)
		}
	}
}
