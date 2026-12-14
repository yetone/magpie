package gateway

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// advisorLoadTurns are two turns of Claude Code 2.1.327 with its advisor
// on (advisor_20260301, deferred, loaded by a tool_addition in a system
// message, as claude-code-advisor-turn.json has it), before and after
// ToolSearch loaded WebFetch (claude-code-2.1.327-toolsearch.json): the
// second turn adds WebFetch to the tools with defer_loading, ToolSearch's
// call and its tool_reference answer to the conversation.
func advisorLoadTurns(t *testing.T, model, advisor string) (before, after string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/claude-code-2.1.327-toolsearch.json")
	if err != nil {
		t.Fatal(err)
	}
	adv, err := os.ReadFile("testdata/claude-code-advisor-turn.json")
	if err != nil {
		t.Fatal(err)
	}
	sysMsg := gjson.GetBytes(adv, `messages.#(role=="system")`).Raw
	if sysMsg == "" {
		t.Fatal("no system message in claude-code-advisor-turn.json")
	}
	advTool := strings.Replace(gjson.GetBytes(adv, `tools.#(type=="advisor_20260301")`).Raw, "ADVISOR", advisor, 1)
	var body map[string]json.RawMessage
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	body["model"], _ = json.Marshal(model)
	var tools []json.RawMessage
	if err := json.Unmarshal(body["tools"], &tools); err != nil {
		t.Fatal(err)
	}
	tools = append(tools, json.RawMessage(advTool))
	var msgs []json.RawMessage // user, assistant ToolSearch, user tool_result
	if err := json.Unmarshal(body["messages"], &msgs); err != nil {
		t.Fatal(err)
	}
	turn := func(tools, msgs []json.RawMessage) string {
		t.Helper()
		b := make(map[string]json.RawMessage, len(body))
		for k, v := range body {
			b[k] = v
		}
		b["tools"], _ = json.Marshal(tools)
		b["messages"], _ = json.Marshal(msgs)
		out, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	after = turn(tools, []json.RawMessage{msgs[0], json.RawMessage(sysMsg), msgs[1], msgs[2]})
	// before the load: no WebFetch, the conversation up to the advisor's
	// system message, the mark Claude Code moves on its last block
	var unloaded []json.RawMessage
	for _, tl := range tools {
		if gjson.GetBytes(tl, "name").String() != "WebFetch" {
			unloaded = append(unloaded, tl)
		}
	}
	before = turn(unloaded, []json.RawMessage{msgs[0], json.RawMessage(sysMsg)})
	return before, after
}

// unmarked is a JSON value without any cache_control, which Claude Code
// moves to the last block each turn and is no part of the prompt.
func unmarked(t *testing.T, raw string) string {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	var strip func(v any) any
	strip = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			delete(x, "cache_control")
			for k, e := range x {
				x[k] = strip(e)
			}
		case []any:
			for i, e := range x {
				x[i] = strip(e)
			}
		}
		return v
	}
	b, _ := json.Marshal(strip(v))
	return string(b)
}

// renderedTools are the tools of a body the prompt starts with: a deferred
// one is no part of it until loaded.
func renderedTools(body string) string {
	var out []string
	for _, tl := range gjson.Get(body, "tools").Array() {
		if !tl.Get("defer_loading").Bool() {
			out = append(out, tl.Raw)
		}
	}
	return "[" + strings.Join(out, ",") + "]"
}

// A turn magpie rebuilds to run Claude Code's advisor itself (advisor on
// another provider, the upstream still Messages) lost Claude Code's
// deferred tools: a tool ToolSearch loaded went as a regular tool, so the
// tools the prompt starts with changed at every load; its tool_reference
// went as a sentence, the DeferredToolPlaceholder and the tool_addition
// were left out, and the system went as one block, the billing line run
// into the identity line. The upstream's cache read nothing of the turn
// before and wrote the whole prompt again (#9906, kars on Discord). The
// turns before and after a load now start the same, byte for byte, and
// carry Claude Code's markup as it sent it.
func TestAdvisorRunHereKeepsDeferredTools(t *testing.T) {
	fresh(t)
	u, url := newBillingUpstream(t)
	for _, p := range []provider.Provider{
		{ID: "relay", Name: "Relay", Key: "k", Anthropic: url, Models: []string{"claude-opus-5-5", "claude-sonnet-5-5"}},
		{ID: "other", Name: "Other", Key: "k", Anthropic: url, Models: []string{"claude-opus-5-5"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	before, after := advisorLoadTurns(t, "relay/claude-sonnet-5-5", "other/claude-opus-5-5")
	claudeCodeSends(t, before)
	b1 := u.last(t)
	claudeCodeSends(t, after)
	b2 := u.last(t)

	// run by magpie: its own advisor tool, none of Anthropic's
	for _, b := range []string{b1, b2} {
		for _, tl := range gjson.Get(b, "tools").Array() {
			if strings.HasPrefix(tl.Get("type").String(), "advisor_") {
				t.Fatalf("the advisor went to Anthropic, not run by magpie; the test doesn't reach #9906's path: %s", tl.Raw)
			}
		}
		if !gjson.Get(b, `tools.#(name=="advisor")`).Exists() {
			t.Fatalf("no advisor tool of magpie's: %s", gjson.Get(b, "tools").Raw)
		}
	}

	// the prompt's start: the tools rendered, then the system, the same
	// on both turns
	if r1, r2 := renderedTools(b1), renderedTools(b2); unmarked(t, r1) != unmarked(t, r2) {
		t.Errorf("the rendered tools changed with the load:\nbefore %s\nafter  %s", r1, r2)
	}
	if s1, s2 := gjson.Get(b1, "system").Raw, gjson.Get(b2, "system").Raw; s1 != s2 {
		t.Errorf("the system changed between turns:\nbefore %s\nafter  %s", s1, s2)
	}
	// in Claude Code's blocks, its marks where it put them
	if got, want := withoutSpace(gjson.Get(b2, "system").Raw), withoutSpace(gjson.Get(after, "system").Raw); got != want {
		t.Errorf("system not as Claude Code sent it:\n got %s\nwant %s", got, want)
	}
	// the conversation before the load, the same at the start of the one
	// after it
	m1, m2 := gjson.Get(b1, "messages").Array(), gjson.Get(b2, "messages").Array()
	if len(m2) < len(m1) {
		t.Fatalf("the later turn has fewer messages: %d < %d", len(m2), len(m1))
	}
	for i := range m1 {
		if a, b := unmarked(t, m1[i].Raw), unmarked(t, m2[i].Raw); a != b {
			t.Errorf("message %d changed between turns:\nbefore %s\nafter  %s", i, a, b)
		}
	}
	// and every message as Claude Code sent it, but for its marks
	sent := gjson.Get(after, "messages").Array()
	if len(m2) != len(sent) {
		t.Fatalf("%d messages went, Claude Code sent %d: %s", len(m2), len(sent), gjson.Get(b2, "messages").Raw)
	}
	for i := range sent {
		if got, want := unmarked(t, `{"role":`+m2[i].Get("role").Raw+`,"content":`+m2[i].Get("content").Raw+`}`), unmarked(t, `{"role":`+sent[i].Get("role").Raw+`,"content":`+sent[i].Get("content").Raw+`}`); got != want {
			t.Errorf("message %d not as sent:\n got %s\nwant %s", i, got, want)
		}
	}

	// the markup itself
	for _, c := range []struct{ what, path string }{
		{"WebFetch deferred", `tools.#(name=="WebFetch").defer_loading`},
		{"the DeferredToolPlaceholder", `tools.#(name=="DeferredToolPlaceholder").defer_loading`},
		{"magpie's advisor tool deferred, as Claude Code's was", `tools.#(name=="advisor").defer_loading`},
	} {
		if !gjson.Get(b2, c.path).Bool() {
			t.Errorf("%s: missing from %s", c.what, gjson.Get(b2, "tools").Raw)
		}
	}
	if !strings.Contains(b2, `{"type":"tool_reference","tool_name":"WebFetch"}`) || strings.Contains(b2, toolLoadedText("WebFetch")) {
		t.Errorf("ToolSearch's tool_reference not as sent: %s", gjson.Get(b2, "messages").Raw)
	}
	// within Anthropic's four marks
	for i, b := range []string{b1, b2} {
		if n := strings.Count(b, `"cache_control"`); n > 4 {
			t.Errorf("turn %d: %d cache marks, Anthropic takes 4", i+1, n)
		}
	}
}

func withoutSpace(raw string) string {
	var v any
	if json.Unmarshal([]byte(raw), &v) != nil {
		return raw
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// Rebuilt for any other API, Claude Code's deferred-tool markup is
// flattened as before (#9906 keeps it for Messages only): no defer_loading,
// no placeholder, the tool_reference told in words.
func TestDeferredToolsFlattenedForOtherAPIs(t *testing.T) {
	_, after := advisorLoadTurns(t, "claude-sonnet-5-5", "claude-opus-5-5")
	for _, to := range []provider.Protocol{provider.Chat, provider.Responses} {
		r, err := parseTranslated(provider.Provider{ID: "x"}, provider.Anthropic, to, []byte(after), true)
		if err != nil {
			t.Fatal(err)
		}
		if r.asSent {
			t.Errorf("%s: read as sent for a Messages upstream", to)
		}
		b, err := build(to, r, "claude-sonnet-5-5", "", false)
		if err != nil {
			t.Fatal(err)
		}
		for _, no := range []string{"defer_loading", placeholderTool, `"tool_reference"`, `"tool_addition"`} {
			if strings.Contains(string(b), no) {
				t.Errorf("%s: %s went: %s", to, no, b)
			}
		}
		if !strings.Contains(string(b), "WebFetch") {
			t.Errorf("%s: the loaded tool is missing: %s", to, b)
		}
	}
}

// A request rebuilt for Messages whose advisor magpie doesn't run leaves
// out Anthropic's advisor tool (not served there), and with it the
// tool_addition that names it: Messages refuses a reference to a tool it
// wasn't given. The rest of Claude Code's markup goes as sent.
func TestDeferredMarkupForAToolLeftOut(t *testing.T) {
	_, after := advisorLoadTurns(t, "claude-sonnet-5-5", "claude-opus-5-5")
	// no advisor run here, and none for Anthropic either: the tool is gone
	adv := gjson.Get(after, `tools.#(type=="advisor_20260301")`).Raw
	body := strings.Replace(after, ","+adv, "", 1)
	if adv == "" || gjson.Get(body, `tools.#(type=="advisor_20260301")`).Exists() || !gjson.Valid(body) {
		t.Fatalf("advisor tool not taken out: %s", gjson.Get(body, "tools").Raw)
	}
	r, err := parseTranslated(provider.Provider{ID: "x"}, provider.Anthropic, provider.Anthropic, []byte(body), false)
	if err != nil {
		t.Fatal(err)
	}
	if !r.asSent {
		t.Fatal("a Messages request for a Messages upstream not read as sent")
	}
	b := string(anthropicBody(r, "claude-sonnet-5-5", "", false))
	if strings.Contains(b, `"tool_addition"`) {
		t.Errorf("a tool_addition for a tool not offered went: %s", gjson.Get(b, "messages").Raw)
	}
	if !strings.Contains(b, `{"type":"tool_reference","tool_name":"WebFetch"}`) || !gjson.Get(b, `tools.#(name=="WebFetch").defer_loading`).Bool() {
		t.Errorf("WebFetch's load not as sent: %s", b)
	}
	if gjson.Get(b, `messages.1.role`).String() != "system" {
		t.Errorf("Claude Code's system message not kept: %s", gjson.Get(b, "messages").Raw)
	}
}

// A tool Claude Code defines inline, in a tool_addition or in ToolSearch's
// answer, reaches an API that has no deferred tools as one of the
// request's tools: dropped with its block, the model was never offered
// it. A definition the tools list has already wins.
func TestInlineDefinitionsReachOtherAPIs(t *testing.T) {
	body := `{"model":"m","max_tokens":32,"tools":[{"name":"Read","description":"top","input_schema":{"type":"object"}}],"messages":[` +
		`{"role":"user","content":"hi"},` +
		`{"role":"assistant","content":[{"type":"tool_use","id":"toolu_01","name":"ToolSearch","input":{"query":"select:Fetch2"}}]},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_01","content":[{"type":"tool_definition","definition":{"name":"Fetch2","description":"fetch","input_schema":{"type":"object"}}}]}]},` +
		`{"role":"system","content":[{"type":"text","text":"use Lookup"},` +
		`{"type":"tool_addition","tool":{"type":"tool_definition","definition":{"name":"Lookup","description":"look up","input_schema":{"type":"object","properties":{"q":{"type":"string"}}}}}},` +
		`{"type":"tool_addition","tool":{"type":"tool_definition","definition":{"name":"Read","description":"inline","input_schema":{"type":"object"}}}}]},` +
		`{"role":"user","content":"go"}]}`
	for _, c := range []struct {
		to      provider.Protocol
		advised bool
	}{{provider.Chat, false}, {provider.Responses, false}, {provider.Gemini, false}, {provider.Chat, true}, {provider.Responses, true}, {provider.Gemini, true}} {
		to := c.to
		r, err := parseTranslated(provider.Provider{ID: "x"}, provider.Anthropic, to, []byte(body), c.advised)
		if err != nil {
			t.Fatal(err)
		}
		b, err := build(to, r, "m", "", false)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		offered := map[string]string{}
		for _, tool := range r.Tools {
			offered[tool.Name] = tool.Description
		}
		if offered["Lookup"] != "look up" || offered["Fetch2"] != "fetch" || offered["Read"] != "top" {
			t.Errorf("%s advised=%v: tools offered %v, want Lookup, Fetch2 and the top Read", to, c.advised, offered)
		}
		for _, want := range []string{`"look up"`, `"fetch"`, "use Lookup"} {
			if !strings.Contains(s, want) {
				t.Errorf("%s advised=%v: %s is missing: %s", to, c.advised, want, s)
			}
		}
		for _, no := range []string{`"tool_addition"`, `"tool_definition"`, `"inline"`} {
			if strings.Contains(s, no) {
				t.Errorf("%s advised=%v: %s went: %s", to, c.advised, no, s)
			}
		}
		if n := strings.Count(s, `"top"`); n != 1 {
			t.Errorf("%s advised=%v: Read is offered %d times: %s", to, c.advised, n, s)
		}
	}
}
