package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// A real Claude Code in its interactive mode, run by magpie's helper as a
// turn of the bridge runs it, against a stand-in for Anthropic on this
// computer: every reply that stops on tool_use has a tool_use block, each
// call is told the client once, and the turn ends with its answer (#9441,
// Claude Code 2.1.339 writing a message only after its calls' results).
// Run only when asked: MAGPIE_REAL_CLAUDE is the Claude Code binary and
// MAGPIE_REAL_HELPER a magpie built from this tree. No account is used:
// the stand-in takes any key.
func TestClaudeTUIRealClaudeCode(t *testing.T) {
	real, helper := os.Getenv("MAGPIE_REAL_CLAUDE"), os.Getenv("MAGPIE_REAL_HELPER")
	if real == "" || helper == "" {
		t.Skip("MAGPIE_REAL_CLAUDE and MAGPIE_REAL_HELPER name a real Claude Code and magpie")
	}
	for _, shape := range []string{"one by one", "side by side"} {
		t.Run(shape, func(t *testing.T) { realTurn(t, real, helper, shape == "side by side") })
	}
}

func realTurn(t *testing.T, real, helper string, sideBySide bool) {
	logs := keepLog(t)
	h := newScriptHarness(t, "ok", "")
	claudeTUIRuns = true
	t.Cleanup(func() { claudeTUIRuns = false })
	claudeTUIHelper = helper
	t.Cleanup(func() { claudeTUIHelper = "" })

	const calls = 4
	var mu sync.Mutex
	var asked []string
	var leaks []string
	// each message's prompt is its own, by the call it makes ("" for the
	// answer), so a reply told another message's usage shows
	prompts := map[string]int{}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream bool                    `json:"stream"`
			Tools  []struct{ Name string } `json:"tools"`
		}
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(strings.ToLower(r.URL.String()), "magpie") {
			mu.Lock()
			leaks = append(leaks, "url: "+r.URL.String())
			mu.Unlock()
		}
		for k, vs := range r.Header {
			for _, v := range vs {
				if strings.Contains(strings.ToLower(k+":"+v), "magpie") {
					mu.Lock()
					leaks = append(leaks, "header "+k+": "+v)
					mu.Unlock()
				}
			}
		}
		if strings.Contains(strings.ToLower(string(raw)), "magpie") {
			mu.Lock()
			leaks = append(leaks, "body: "+regexp.MustCompile(`(?i).{0,50}magpie.{0,50}`).FindString(string(raw)))
			mu.Unlock()
		}
		_ = json.Unmarshal(raw, &req)
		if strings.Contains(r.URL.Path, "count_tokens") {
			fmt.Fprint(w, `{"input_tokens":10}`)
			return
		}
		ours := false
		for _, tl := range req.Tools {
			if tl.Name == "mcp__tools__Read" {
				ours = true
			}
		}
		// the results it has, however Claude Code carries its history:
		// each is the text the client answered its call with
		got := map[string]bool{}
		for _, m := range regexp.MustCompile(`part toolu_real\d+`).FindAllString(string(raw), -1) {
			got[m] = true
		}
		results := len(got)
		type block = map[string]any
		var content []block
		stop := "end_turn"
		switch {
		case !ours:
			content = []block{{"type": "text", "text": "ok"}}
		case results >= calls:
			content = []block{{"type": "text", "text": "done"}}
		case sideBySide && results == 0:
			stop = "tool_use"
			content = []block{{"type": "text", "text": "reading two"}}
			for _, n := range []int{1, 2} {
				content = append(content, block{"type": "tool_use", "id": fmt.Sprintf("toolu_real%d", n), "name": "mcp__tools__Read", "input": block{"p": n}})
			}
		default:
			stop = "tool_use"
			n := results + 1
			content = []block{{"type": "tool_use", "id": fmt.Sprintf("toolu_real%d", n), "name": "mcp__tools__Read", "input": block{"p": n}}}
			if n%2 == 0 { // a message with text before its call, and one with none
				content = append([]block{{"type": "text", "text": fmt.Sprintf("reading %d", n)}}, content...)
			}
		}
		mu.Lock()
		asked = append(asked, fmt.Sprintf("ours=%v results=%d stop=%s", ours, results, stop))
		mu.Unlock()
		id := fmt.Sprintf("msg_real%d", time.Now().UnixNano())
		in := 5
		if ours {
			in = 100 * (results + 1)
			first := ""
			for _, c := range content {
				if c["type"] == "tool_use" && first == "" {
					first, _ = c["id"].(string)
				}
			}
			mu.Lock()
			prompts[first] = in
			mu.Unlock()
		}
		usage := block{"input_tokens": in, "cache_read_input_tokens": 1000 * in, "cache_creation_input_tokens": 10 * in, "output_tokens": 3}
		if !req.Stream {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(block{"id": id, "type": "message", "role": "assistant", "model": "claude-sonnet-5",
				"content": content, "stop_reason": stop, "usage": usage})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		pace := time.Duration(0)
		if v, err := time.ParseDuration(os.Getenv("MAGPIE_REAL_PACE")); err == nil {
			pace = v // as slowly as Anthropic streams
		}
		ev := func(name string, d any) {
			b, _ := json.Marshal(d)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			time.Sleep(pace)
		}
		ev("message_start", block{"type": "message_start", "message": block{"id": id, "type": "message", "role": "assistant", "model": "claude-sonnet-5",
			"content": []any{}, "stop_reason": nil, "usage": block{"input_tokens": in, "cache_read_input_tokens": 1000 * in, "cache_creation_input_tokens": 10 * in, "output_tokens": 0}}})
		for i, c := range content {
			if c["type"] == "text" {
				ev("content_block_start", block{"type": "content_block_start", "index": i, "content_block": block{"type": "text", "text": ""}})
				ev("content_block_delta", block{"type": "content_block_delta", "index": i, "delta": block{"type": "text_delta", "text": c["text"]}})
			} else {
				in, _ := json.Marshal(c["input"])
				ev("content_block_start", block{"type": "content_block_start", "index": i, "content_block": block{"type": "tool_use", "id": c["id"], "name": c["name"], "input": block{}}})
				ev("content_block_delta", block{"type": "content_block_delta", "index": i, "delta": block{"type": "input_json_delta", "partial_json": string(in)}})
			}
			ev("content_block_stop", block{"type": "content_block_stop", "index": i})
		}
		ev("message_delta", block{"type": "message_delta", "delta": block{"stop_reason": stop}, "usage": block{"output_tokens": 3}})
		ev("message_stop", block{"type": "message_stop"})
	}))
	t.Cleanup(fake.Close)

	// the MCP helper hands each call back to this gateway, as it does to
	// magpie's own: the call waits there for the client's result
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+claudeMCPPath+"{token}", h.s.subscription.mcpCall)
	back := httptest.NewServer(mux)
	t.Cleanup(back.Close)
	t.Setenv("MAGPIE_ADDR", strings.TrimPrefix(back.URL, "http://"))

	// Claude Code, as the bridge starts it, sent to the stand-in: the
	// bridge clears ANTHROPIC_BASE_URL and the key from what it hands down
	const key = "sk-ant-api03-fake-0123456789abcdefghijklmnop"
	bin := t.TempDir()
	// magpie's tool server is this test binary as the bridge names it
	// (claudeCLI.exe): the real magpie is put in its place
	exe, _ := os.Executable()
	testenv.Program(t, filepath.Join(bin, "claude"), `#!/usr/bin/env python3
import os, sys
exe, mag, real = `+strconv.Quote(exe)+`, `+strconv.Quote(helper)+`, `+strconv.Quote(real)+`
args = [a.replace(exe, mag) for a in sys.argv[1:]]
env = dict(os.environ)
env.pop("CLAUDE_CODE_OAUTH_TOKEN", None)
env.update(ANTHROPIC_BASE_URL=`+strconv.Quote(fake.URL)+`, ANTHROPIC_API_KEY=`+strconv.Quote(key)+`, DISABLE_AUTOUPDATER="1")
os.execve(real, [real] + args, env)
`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	state, _ := json.Marshal(map[string]any{"hasCompletedOnboarding": true, "theme": "dark",
		"customApiKeyResponses": map[string]any{"approved": []string{key[len(key)-20:]}, "rejected": []string{}}})
	if err := os.MkdirAll(h.config, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.config, ".claude.json"), state, 0o600); err != nil {
		t.Fatal(err)
	}

	type msg = map[string]any
	msgs := []msg{{"role": "user", "content": "read the four parts"}}
	seen := map[string]int{}
	var text string
	output := 0 // billed over the replies
	for turn := 1; ; turn++ {
		if turn > 12 {
			t.Fatalf("no answer after %d replies", turn-1)
		}
		body, _ := json.Marshal(msg{"model": "claude-sonnet-5", "max_tokens": 1000, "system": "rules",
			"tools":    []msg{{"name": "Read", "input_schema": msg{"type": "object", "properties": msg{"p": msg{"type": "integer"}}}}},
			"messages": msgs})
		rec := httptest.NewRecorder()
		var u Usage
		began := time.Now()
		code, why := h.s.serveClaudeSubscription(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(string(body))), provider.Anthropic, h.p, "claude-sonnet-5", body, &u)
		if code != 200 {
			t.Fatalf("reply %d: %d %s\n%s", turn, code, why, logs.String())
		}
		var reply struct {
			Content    []msg  `json:"content"`
			StopReason string `json:"stop_reason"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil {
			t.Fatalf("reply %d: %v: %s", turn, err, rec.Body.String())
		}
		var uses []msg
		for _, c := range reply.Content {
			switch c["type"] {
			case "tool_use":
				uses = append(uses, c)
			case "text":
				text, _ = c["text"].(string)
			}
		}
		t.Logf("reply %d in %v: stop %s, %d calls, %s", turn, time.Since(began).Round(time.Millisecond), reply.StopReason, len(uses), rec.Body.String())
		// the reply tells its own message's usage, nothing deferred (#9445
		// with #9441: a call told by itself went with none, ZoeCats)
		first := ""
		if len(uses) > 0 {
			first, _ = uses[0]["id"].(string)
		}
		mu.Lock()
		want := prompts[first]
		mu.Unlock()
		b := u.billed()
		output += b.Output
		t.Logf("reply %d recorded input %d, cache read %d, write %d, output %d, deferred %v; its message's input %d", turn, b.Input, b.CacheRead, b.CacheWrite, b.Output, u.Deferred != nil, want)
		if !sideBySide && (b.Input != want || b.CacheRead != 1000*want || b.CacheWrite != 10*want || u.Deferred != nil) {
			t.Errorf("reply %d told input %d, cache read %d, write %d (deferred %v); its message's are %d, %d, %d", turn, b.Input, b.CacheRead, b.CacheWrite, u.Deferred != nil, want, 1000*want, 10*want)
		}
		if reply.StopReason != "tool_use" {
			break
		}
		if len(uses) == 0 {
			t.Fatalf("reply %d stopped on tool_use with no tool_use block: %s\n%s", turn, rec.Body.String(), logs.String())
		}
		var results []msg
		for _, c := range uses {
			id, _ := c["id"].(string)
			if j, ok := seen[id]; ok {
				t.Fatalf("%s told in reply %d and again in reply %d", id, j, turn)
			}
			seen[id] = turn
			results = append(results, msg{"type": "tool_result", "tool_use_id": id, "content": "part " + id})
		}
		time.Sleep(3 * time.Second) // the client runs its tool, as long as #9441's
		msgs = append(msgs, msg{"role": "assistant", "content": reply.Content}, msg{"role": "user", "content": results})
	}
	if !strings.Contains(text, "done") || len(seen) != calls {
		t.Fatalf("ended with %q after %d calls\n%s", text, len(seen), logs.String())
	}
	mu.Lock()
	t.Logf("asked Anthropic: %v", asked)
	if len(leaks) > 0 {
		t.Errorf("real Claude Code sent 'magpie' upstream to Anthropic:\n%s", strings.Join(leaks, "\n"))
	}
	ours := 0
	for _, a := range asked {
		if strings.HasPrefix(a, "ours=true ") {
			ours++
		}
	}
	mu.Unlock()
	// every message's output is billed once, side by side too, where the
	// first call is told before its message's output is known
	if output != 3*ours {
		t.Errorf("output billed %d over the replies; the %d messages wrote %d", output, ours, 3*ours)
	}
	for _, l := range strings.Split(logs.String(), "\n") {
		if strings.Contains(l, "claude:") && !strings.Contains(l, "screen|") {
			t.Log(l)
		}
	}
	t.Logf("calls told by themselves: %d; given up on: %d", strings.Count(logs.String(), "before writing its message"),
		strings.Count(logs.String(), notInMessage))
}

// A real Claude Code in the interactive mode, run as a turn of the bridge
// runs it, for a client in auto mode that asks Anthropic to review its
// actions: the turn's safeguards reach the stand-in for Anthropic, and the
// review's safeguard_results come back to the client in the reply, where
// Claude Code reads them ("Auto mode server: Disabled (no result came
// back)" when they don't, 時壹 on Discord). Run only when asked, as
// TestClaudeTUIRealClaudeCode is.
func TestClaudeTUIRealSafeguardResults(t *testing.T) {
	real, helper := os.Getenv("MAGPIE_REAL_CLAUDE"), os.Getenv("MAGPIE_REAL_HELPER")
	if real == "" || helper == "" {
		t.Skip("MAGPIE_REAL_CLAUDE and MAGPIE_REAL_HELPER name a real Claude Code and magpie")
	}
	logs := keepLog(t)
	h := newScriptHarness(t, "ok", "")
	claudeTUIRuns = true
	t.Cleanup(func() { claudeTUIRuns = false })
	claudeTUIHelper = helper
	t.Cleanup(func() { claudeTUIHelper = "" })

	var mu sync.Mutex
	var sent []string // what each request to the stand-in carried
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(r.URL.Path, "count_tokens") {
			fmt.Fprint(w, `{"input_tokens":10}`)
			return
		}
		var req struct {
			Stream     bool            `json:"stream"`
			Safeguards json.RawMessage `json:"safeguards"`
		}
		_ = json.Unmarshal(raw, &req)
		asked := len(req.Safeguards) > 0 && string(req.Safeguards) != "[]"
		mu.Lock()
		sent = append(sent, fmt.Sprintf("class=%s stream=%v safeguards=%v beta=%v", r.Header.Get("x-claude-code-request-class"), req.Stream, asked, strings.Contains(r.Header.Get("anthropic-beta"), "dangerous-tool-use-")))
		mu.Unlock()
		delta := map[string]any{"stop_reason": "end_turn"}
		if asked {
			delta["safeguard_results"] = json.RawMessage(reviewed)
		}
		id := fmt.Sprintf("msg_sg%d", time.Now().UnixNano())
		if !req.Stream {
			reply := map[string]any{"id": id, "type": "message", "role": "assistant", "model": "claude-sonnet-5",
				"content": []any{map[string]any{"type": "text", "text": "ok"}}, "stop_reason": "end_turn", "usage": map[string]any{"input_tokens": 5, "output_tokens": 1}}
			if asked {
				reply["safeguard_results"] = json.RawMessage(reviewed)
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(reply)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		ev := func(name string, d any) {
			b, _ := json.Marshal(d)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		}
		ev("message_start", map[string]any{"type": "message_start", "message": map[string]any{"id": id, "type": "message", "role": "assistant", "model": "claude-sonnet-5",
			"content": []any{}, "stop_reason": nil, "usage": map[string]any{"input_tokens": 5, "output_tokens": 0}}})
		ev("content_block_start", map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
		ev("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": "ok"}})
		ev("content_block_stop", map[string]any{"type": "content_block_stop", "index": 0})
		ev("message_delta", map[string]any{"type": "message_delta", "delta": delta, "usage": map[string]any{"output_tokens": 1}})
		ev("message_stop", map[string]any{"type": "message_stop"})
	}))
	t.Cleanup(fake.Close)

	mux := http.NewServeMux()
	mux.HandleFunc("POST "+claudeMCPPath+"{token}", h.s.subscription.mcpCall)
	back := httptest.NewServer(mux)
	t.Cleanup(back.Close)
	t.Setenv("MAGPIE_ADDR", strings.TrimPrefix(back.URL, "http://"))

	const key = "sk-ant-api03-fake-0123456789abcdefghijklmnop"
	bin := t.TempDir()
	exe, _ := os.Executable()
	testenv.Program(t, filepath.Join(bin, "claude"), `#!/usr/bin/env python3
import os, sys
exe, mag, real = `+strconv.Quote(exe)+`, `+strconv.Quote(helper)+`, `+strconv.Quote(real)+`
args = [a.replace(exe, mag) for a in sys.argv[1:]]
env = dict(os.environ)
env.pop("CLAUDE_CODE_OAUTH_TOKEN", None)
env.update(ANTHROPIC_BASE_URL=`+strconv.Quote(fake.URL)+`, ANTHROPIC_API_KEY=`+strconv.Quote(key)+`, DISABLE_AUTOUPDATER="1", CLAUDE_CODE_GATEWAY_HINT_HEADERS="1")
os.execve(real, [real] + args, env)
`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	state, _ := json.Marshal(map[string]any{"hasCompletedOnboarding": true, "theme": "dark",
		"customApiKeyResponses": map[string]any{"approved": []string{key[len(key)-20:]}, "rejected": []string{}}})
	if err := os.MkdirAll(h.config, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.config, ".claude.json"), state, 0o600); err != nil {
		t.Fatal(err)
	}

	body := `{"model":"claude-sonnet-5","max_tokens":1000,"system":"rules","safeguards":` + reviewAsked + `,
	  "tools":[{"name":"Bash","input_schema":{"type":"object","properties":{"command":{"type":"string"}}}}],
	  "messages":[{"role":"user","content":"say ok"}]}`
	r := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
	r.Header.Set("anthropic-beta", reviewBetas)
	rec := httptest.NewRecorder()
	var u Usage
	code, why := h.s.serveClaudeSubscription(rec, r, provider.Anthropic, h.p, "claude-sonnet-5", []byte(body), &u)
	mu.Lock()
	t.Logf("asked Anthropic: %v", sent)
	mu.Unlock()
	if code != 200 {
		t.Fatalf("%d %s\n%s", code, why, logs.String())
	}
	var reply struct {
		SafeguardResults json.RawMessage `json:"safeguard_results"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil {
		t.Fatalf("%v: %s", err, rec.Body.String())
	}
	if !sameReview(reply.SafeguardResults, []byte(reviewed)) {
		t.Errorf("the reply carries no safeguard_results (Claude Code: \"no result came back\"): %s", rec.Body.String())
		for _, l := range strings.Split(logs.String(), "\n") {
			if !strings.Contains(l, "screen|") {
				t.Log(l)
			}
		}
	}
}
