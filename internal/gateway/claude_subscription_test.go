package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/wslrun"
)

// A new conversation's first turn goes to the run's Claude Code as Claude
// Code sends it itself: the user's words, not a transcript line. Labeled,
// a lone "你好" went out as "Human: 你好" (kitty123152 on X, where Opus 5.5
// fell back to Opus 5 on that turn alone). A conversation with a reply in
// it is still told with who said what.
func TestClaudeFirstTurnGoesAsSaid(t *testing.T) {
	said := func(text string) []Part { return []Part{{Kind: Text, Text: text}} }
	render := func(r *Request) string {
		t.Helper()
		blocks, err := renderClaudePrompt(r)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(blocks[len(blocks)-1]["text"].(string))
	}
	for _, system := range []string{"", "You are a helpful assistant."} {
		if got := render(&Request{System: system, Messages: []Message{{Role: "user", Parts: said("你好")}}}); got != "你好" {
			t.Errorf("system %q: the lone message went out as %q", system, got)
		}
	}
	// Claude Code 2.1.325 and later: its context, the user's words, then its
	// environment as a message of its own, which goes with the instructions
	// (callerContext), not after the user's words
	ccReq := &Request{Messages: []Message{
		{Role: "user", Parts: said("<system-reminder>\nctx\n</system-reminder>\n你好")},
		{Role: "system", Parts: said("# Environment\n - Primary working directory: /home/user/work/proj")},
	}}
	blocks, err := renderClaudePrompt(ccReq)
	if err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	for _, b := range blocks {
		all.WriteString(b["text"].(string))
	}
	whole := all.String()
	turn := whole[strings.Index(whole, "</external_system_instructions>")+len("</external_system_instructions>"):]
	if cc := strings.TrimSpace(turn); cc != "<system-reminder>\nctx\n</system-reminder>\n你好" || !strings.Contains(whole[:len(whole)-len(turn)], "# Environment\n - Primary working directory: /home/user/work/proj") {
		t.Errorf("Claude Code's first turn went out as %q", whole)
	}
	again := render(&Request{Messages: []Message{
		{Role: "user", Parts: said("你好")},
		{Role: "assistant", Parts: said("你好！")},
		{Role: "user", Parts: said("再见")},
	}})
	if !strings.Contains(again, "Human: 你好") || !strings.Contains(again, "Assistant: 你好！") || !strings.Contains(again, "Human: 再见") {
		t.Errorf("a conversation with a reply lost who said what: %q", again)
	}
}

func TestClaudeSubscriptionPromptKeepsForeignHarnessOutOfSystem(t *testing.T) {
	r := &Request{
		System:   "You are an expert coding assistant operating inside pi\nsee docs/custom-provider.md and docs/packages.md",
		Messages: []Message{{Role: "user", Parts: []Part{{Kind: Text, Text: "hello"}}}},
	}
	blocks, err := renderClaudePrompt(r)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(blocks)
	s := string(b)
	if !strings.Contains(s, "external_system_instructions") || !strings.Contains(s, "operating inside pi") || !strings.Contains(s, `"text":"hello`) {
		t.Fatalf("prompt lost content: %s", b)
	}
	// renderClaudePrompt is the user content passed to the genuine CLI. The
	// foreign harness is never supplied through --system-prompt, where
	// Anthropic's subscription classifier rejects it.
	args := strings.Join(claudeCLIArgs("claude-sonnet-5", `{}`, "medium", false, false), " ")
	if strings.Contains(args, "system-prompt") {
		t.Fatal("Claude bridge must retain the genuine Claude Code preset")
	}
	// A headless run registers no OS URL handler: --setting-sources "" keeps
	// the user's own disableDeepLinkRegistration from loading (#4928), so
	// the setting is passed as flag settings, which --setting-sources does
	// not control.
	for _, want := range []string{"--input-format stream-json", "--include-partial-messages", "--strict-mcp-config", "--effort medium",
		`--settings {"disableDeepLinkRegistration":"disable",`, `"showThinkingSummaries":true,"workflowKeywordTriggerEnabled":false}`} {
		if !strings.Contains(args, want) {
			t.Fatalf("missing CLI contract %q in %q", want, args)
		}
	}
}

// TestClaudeCLIEffortXHigh: xhigh is a level of Claude Code's own, sent as
// output_config.effort "xhigh"; turned into max it used more of the plan (#385).
func TestClaudeCLIEffortXHigh(t *testing.T) {
	for _, e := range []string{"low", "medium", "high", "xhigh", "max"} {
		args := strings.Join(claudeCLIArgs("claude-opus-5-5", `{}`, e, false, false), " ")
		if !strings.Contains(args, "--effort "+e+" ") {
			t.Fatalf("effort %s: %q", e, args)
		}
	}
}

func TestCleanClaudeEnvRemovesGatewayOverrides(t *testing.T) {
	got := cleanClaudeEnv([]string{
		"PATH=/bin", "ANTHROPIC_BASE_URL=http://127.0.0.1:3425",
		"ANTHROPIC_API_KEY=x", "ANTHROPIC_AUTH_TOKEN=y", "CLAUDECODE=1",
		"CLAUDE_CODE_ENTRYPOINT=cli", "CLAUDE_CODE_SSE_PORT=9999", "KEEP=yes",
	})
	joined := strings.Join(got, "\n")
	for _, forbidden := range []string{
		"ANTHROPIC_BASE_URL=", "ANTHROPIC_API_KEY=", "ANTHROPIC_AUTH_TOKEN=", "CLAUDECODE=",
		"CLAUDE_CODE_ENTRYPOINT=", "CLAUDE_CODE_SSE_PORT=",
	} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("kept %s in %q", forbidden, joined)
		}
	}
	for _, want := range []string{"PATH=/bin", "KEEP=yes", "ENABLE_CLAUDEAI_MCP_SERVERS=0", "DISABLE_AUTO_COMPACT=1", "CLAUDE_CODE_DISABLE_AUTO_MEMORY=1"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %s in %q", want, joined)
		}
	}
}

// A shell-level MCP_TOOL_TIMEOUT set for the user's own MCP servers must not
// carry into a bridge run, whose only MCP server (--strict-mcp-config) is
// magpie's internal callback helper for client tools, advisor, and search.
func TestCleanClaudeEnvRemovesMCPToolTimeout(t *testing.T) {
	in := []string{"PATH=/bin", "MCP_TOOL_TIMEOUT=30000", "KEEP=yes"}
	for name, got := range map[string][]string{
		"one-off": cleanClaudeEnv(in),
		"turn":    claudeRunEnv(in, "1h"),
	} {
		joined := strings.Join(got, "\n")
		if strings.Contains(joined, "MCP_TOOL_TIMEOUT=") {
			t.Fatalf("%s kept MCP_TOOL_TIMEOUT in %q", name, joined)
		}
		if !strings.Contains(joined, "KEEP=yes") {
			t.Fatalf("%s lost KEEP=yes in %q", name, joined)
		}
	}
}

// A run has no Artifact tool, but Claude Code's interactive mode can still
// name its scratchpad to the model unless Artifact is disabled (#8651).
func TestClaudeRunsDisableArtifact(t *testing.T) {
	for _, own := range [][]string{
		nil,
		{"CLAUDE_CODE_DISABLE_ARTIFACT="},
		{"CLAUDE_CODE_DISABLE_ARTIFACT=0"},
		{"CLAUDE_CODE_DISABLE_ARTIFACT=1"},
		{"CLAUDE_CODE_DISABLE_ARTIFACT=1", "CLAUDE_CODE_DISABLE_ARTIFACT=0"},
	} {
		for name, build := range map[string]func([]string) []string{
			"turn":    func(env []string) []string { return claudeRunEnv(env, "1h") },
			"one-off": cleanClaudeEnv,
		} {
			env := append([]string{"PATH=/bin", "KEEP=yes"}, own...)
			got := build(env)
			var values []string
			for _, e := range got {
				if v, ok := strings.CutPrefix(e, "CLAUDE_CODE_DISABLE_ARTIFACT="); ok {
					values = append(values, v)
				}
			}
			if !slices.Equal(values, []string{"1"}) {
				t.Errorf("%s, inherited %q: CLAUDE_CODE_DISABLE_ARTIFACT is %q, want 1 alone", name, own, values)
			}
			for _, keep := range []string{"PATH=/bin", "KEEP=yes"} {
				if !slices.Contains(got, keep) {
					t.Errorf("%s lost %q", name, keep)
				}
			}
		}
	}
}

func TestClaudeArtifactSettingReachesWSL(t *testing.T) {
	cli := claudeCLI{wsl: &wslrun.Tool{Distro: "Ubuntu"}}
	for name, env := range map[string][]string{
		"turn":    claudeRunEnv(nil, "1h"),
		"one-off": cleanClaudeEnv(nil),
	} {
		var names []string
		for _, e := range cli.env(env, "") {
			if v, ok := strings.CutPrefix(e, "WSLENV="); ok {
				names = strings.Split(v, ":")
			}
		}
		if !slices.Contains(names, "CLAUDE_CODE_DISABLE_ARTIFACT") {
			t.Errorf("%s: Artifact setting does not reach WSL: %q", name, names)
		}
	}
}

// fakeClaude answers each line it is given with the process it runs in and
// how many turns that process has had, as Claude Code's stream-json does.
// A test calls it before New(), for runsEndWithTest.
func fakeClaude(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for Claude Code")
	}
	dir := t.TempDir()
	script := `#!/bin/sh
n=0
while read -r line; do
  n=$((n+1))
  echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
  echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"pid '$$' turn '$n'"}}}'
  echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}}'
  echo '{"type":"stream_event","event":{"type":"message_stop"}}'
  echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
done
`
	testenv.Program(t, filepath.Join(dir, "claude"), script)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	runsEndWithTest(t, dir)
}

// runsEndWithTest fails the test, and ends the runs, when a Claude Code run
// of the fake in dir is still going after the test's cleanups. A run kept
// for the next turn waits idleLongest, so the test ends its server's runs
// with t.Cleanup(s.subscription.abortAll), registered after this call, as
// cleanups run last first.
func runsEndWithTest(t *testing.T, dir string) {
	t.Helper()
	dir = filepath.Clean(dir) // as exec.LookPath's filepath.Join gives it
	t.Cleanup(func() {
		t.Helper()
		var left []*subscriptionRun
		bridges.Range(func(key, _ any) bool {
			b := key.(*subscriptionBridge)
			b.mu.Lock()
			for _, run := range b.runs {
				if run.cmd == nil || filepath.Dir(run.cmd.Path) != dir {
					continue
				}
				// a run killed, or exited, may not have left b.runs yet
				run.mu.Lock()
				closed := run.closed
				run.mu.Unlock()
				if !closed {
					left = append(left, run)
				}
			}
			b.mu.Unlock()
			return true
		})
		if len(left) > 0 {
			t.Errorf("Claude Code runs the test started, still going after it: %d", len(left))
		}
		for _, run := range left {
			run.abort()
		}
	})
}

// A conversation's next turn goes to the Claude Code that had its last,
// told only what the user said since; another conversation, or the same one
// with its reply changed, gets a Claude Code of its own.
func TestClaudeRunKeptForTheNextTurn(t *testing.T) {
	fakeClaude(t)
	s := New()
	t.Cleanup(s.subscription.abortAll)
	p := provider.Provider{ID: "claude", Account: &provider.Account{Agent: "claude", User: "u"}}
	ask := func(msgs string) string {
		t.Helper()
		body := `{"model":"claude-sonnet-5","max_tokens":100,"system":"be brief","tools":[{"name":"read","input_schema":{"type":"object"}}],"messages":` + msgs + `}`
		rec := httptest.NewRecorder()
		var u Usage
		if code, msg := s.serveClaudeSubscription(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)), provider.Anthropic, p, "claude-sonnet-5", []byte(body), &u); code != 200 {
			t.Fatalf("%d %s", code, msg)
		}
		var res struct {
			Content []struct{ Text string } `json:"content"`
		}
		json.Unmarshal(rec.Body.Bytes(), &res)
		if len(res.Content) == 0 {
			t.Fatalf("no answer: %s", rec.Body)
		}
		return res.Content[0].Text
	}
	msg := func(role, text string) string { return `{"role":"` + role + `","content":` + strconv.Quote(text) + `}` }

	first := ask(`[` + msg("user", "hi") + `]`)
	pid, _, _ := strings.Cut(strings.TrimPrefix(first, "pid "), " ")
	if !strings.HasSuffix(first, "turn 1") {
		t.Fatalf("first: %q", first)
	}
	second := ask(`[` + msg("user", "hi") + `,` + msg("assistant", " "+first+"\n") + `,` + msg("user", "and?") + `]`)
	if second != "pid "+pid+" turn 2" {
		t.Fatalf("second: %q, first %q", second, first)
	}
	if other := ask(`[` + msg("user", "bye") + `,` + msg("assistant", second) + `,` + msg("user", "and?") + `]`); strings.Contains(other, "pid "+pid) {
		t.Fatalf("another conversation: %q", other)
	}
	third := ask(`[` + msg("user", "hi") + `,` + msg("assistant", first) + `,` + msg("user", "and?") + `,` + msg("assistant", "edited") + `,` + msg("user", "so?") + `]`)
	if strings.Contains(third, "pid "+pid) {
		t.Fatalf("an edited reply: %q", third)
	}
}

// A one-off ask — a lone message and no tools, as an agent's title or the
// router's classifier sends — leaves no Claude Code waiting for a next
// turn that won't come; a conversation already going on keeps its run.
func TestClaudeOneOffAskNotKept(t *testing.T) {
	fakeClaude(t)
	s := New()
	t.Cleanup(s.subscription.abortAll)
	p := provider.Provider{ID: "claude", Account: &provider.Account{Agent: "claude", User: "u"}}
	ask := func(msgs string) string {
		t.Helper()
		body := `{"model":"claude-sonnet-5","max_tokens":100,"messages":` + msgs + `}`
		rec := httptest.NewRecorder()
		var u Usage
		if code, msg := s.serveClaudeSubscription(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)), provider.Anthropic, p, "claude-sonnet-5", []byte(body), &u); code != 200 {
			t.Fatalf("%d %s", code, msg)
		}
		var res struct {
			Content []struct{ Text string } `json:"content"`
		}
		json.Unmarshal(rec.Body.Bytes(), &res)
		if len(res.Content) == 0 {
			t.Fatalf("no answer: %s", rec.Body)
		}
		return res.Content[0].Text
	}
	msg := func(role, text string) string { return `{"role":"` + role + `","content":` + strconv.Quote(text) + `}` }
	idle := func() int {
		s.subscription.mu.Lock()
		defer s.subscription.mu.Unlock()
		return len(s.subscription.idle)
	}

	first := ask(`[` + msg("user", "a title for this") + `]`)
	if n := idle(); n != 0 {
		t.Fatalf("a one-off ask left %d runs waiting", n)
	}
	second := ask(`[` + msg("user", "a title for this") + `,` + msg("assistant", first) + `,` + msg("user", "and?") + `]`)
	if n := idle(); n != 1 {
		t.Fatalf("a conversation going on: %d runs waiting, want 1", n)
	}
	pid, _, _ := strings.Cut(strings.TrimPrefix(second, "pid "), " ")
	if third := ask(`[` + msg("user", "a title for this") + `,` + msg("assistant", first) + `,` + msg("user", "and?") + `,` + msg("assistant", second) + `,` + msg("user", "so?") + `]`); third != "pid "+pid+" turn 2" {
		t.Fatalf("third: %q, second %q", third, second)
	}
}

// An agent's run that fails after it began answering ends the stream with
// the error alone, not with a stop that reads as a finished reply.
func TestSubscriptionStreamErrorIsTheEnd(t *testing.T) {
	s := New()
	for _, from := range []provider.Protocol{provider.Anthropic, provider.Chat, provider.Responses} {
		start := func(ctx context.Context, req *Request) (*subscriptionRun, <-chan Event, error) {
			ch := make(chan Event, 3)
			ch <- Event{Kind: KStart}
			ch <- Event{Kind: KText, Text: "half"}
			ch <- Event{Kind: KError, Text: "it died"}
			close(ch)
			return &subscriptionRun{bridge: s.subscription}, ch, nil
		}
		body := `{"model":"m","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}],"input":"hi"}`
		rec := httptest.NewRecorder()
		var u Usage
		code, failed := s.serveSubscription(rec, httptest.NewRequest("POST", "/", strings.NewReader(body)), from, "Agent", "m", "", []byte(body), &u, start)
		out := rec.Body.String()
		if code != 200 || failed != "it died" || !strings.Contains(out, "it died") {
			t.Fatalf("%s: %d %q\n%s", from, code, failed, out)
		}
		for _, end := range []string{"message_stop", "[DONE]", `"stop"`, "response.completed"} {
			if strings.Contains(out, end) {
				t.Fatalf("%s: %s after the error:\n%s", from, end, out)
			}
		}
	}
}

// Claude Code's own WebSearch runs inside the turn: the client hears one
// message, with no call it did not offer, and the args ask for WebSearch
// only when the client offered a web search.
func TestClaudeOwnWebSearchStaysInside(t *testing.T) {
	body := `{"model":"claude-sonnet-5","max_tokens":10,"messages":[{"role":"user","content":"hi"}],"tools":[{"type":"web_search_20250305","name":"web_search","max_uses":8}]}`
	req, err := parseAnthropic([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if !req.WebSearch || len(req.Tools) != 0 {
		t.Fatalf("web search not noted: %+v", req)
	}
	on := strings.Join(claudeCLIArgs("m", `{}`, "", true, false), "\x00")
	off := strings.Join(claudeCLIArgs("m", `{}`, "", false, false), "\x00")
	if !strings.Contains(on, "--tools\x00WebSearch\x00") || !strings.Contains(off, "--tools\x00\x00") {
		t.Fatalf("tools: %q / %q", on, off)
	}

	ev := func(e string) string { return `{"type":"stream_event","event":` + e + `}` }
	lines := []string{
		ev(`{"type":"message_start","message":{"id":"m1","model":"x","usage":{"input_tokens":10}}}`),
		ev(`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`),
		ev(`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Let me look. "}}`),
		ev(`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"t1","name":"WebSearch"}}`),
		ev(`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"query\":\"go\"}"}}`),
		ev(`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":5}}`),
		ev(`{"type":"message_stop"}`),
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"results"}]}}`,
		ev(`{"type":"message_start","message":{"id":"m2","model":"x","usage":{"input_tokens":30}}}`),
		ev(`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`),
		ev(`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Go 1.27.1"}}`),
		ev(`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7}}`),
		ev(`{"type":"message_stop"}`),
	}
	run := &subscriptionRun{}
	seg := run.attach()
	go run.readOutput(strings.NewReader(strings.Join(lines, "\n") + "\n"))
	var got []string
	var usage Usage
	for e := range seg {
		switch e.Kind {
		case KStart:
			got = append(got, "start:"+e.MsgID)
			usage.add(e.Usage)
		case KText:
			got = append(got, "text:"+e.Text)
		case KToolStart, KToolArgs:
			got = append(got, "tool:"+e.Name+e.Text)
		case KStop:
			got = append(got, "stop:"+e.Stop)
		case KUsage:
			usage.add(e.Usage)
		}
	}
	if s := strings.Join(got, "|"); s != "start:m1|text:Let me look. |text:Go 1.27.1|stop:stop" {
		t.Fatalf("events: %s", s)
	}
	// the prompt told is the answering message's, both billed
	if usage.Input != 30 || usage.Output != 12 || usage.billed().Input != 40 {
		t.Fatalf("usage: %+v", usage)
	}
}

func TestClaudeLimits(t *testing.T) {
	got := claudeLimits(json.RawMessage(`{"status":"allowed","resetsAt":1800000000,"rateLimitType":"five_hour","utilization":0.42,
		"unifiedWindows":{"five_hour":{"utilization":0.42,"resetsAt":1800000000},"seven_day":{"utilization":0.1,"resetsAt":1800500000}}}`))
	slices.SortFunc(got, func(a, b provider.ClaudeLimit) int { return strings.Compare(a.Kind, b.Kind) })
	// the status is the five hours', the window rateLimitType names; the week told none
	want := []provider.ClaudeLimit{{Kind: "five_hour", Used: 0.42, ResetsAt: 1800000000, Status: "allowed"}, {Kind: "seven_day", Used: 0.1, ResetsAt: 1800500000}}
	if !slices.Equal(got, want) {
		t.Fatalf("windows: %+v", got)
	}
	// without the windows: the one it is about, and one turned away is full
	if got := claudeLimits(json.RawMessage(`{"status":"allowed_warning","rateLimitType":"seven_day","utilization":0.9,"resetsAt":5}`)); !slices.Equal(got, []provider.ClaudeLimit{{Kind: "seven_day", Used: 0.9, ResetsAt: 5, Status: "allowed_warning"}}) {
		t.Fatalf("top level: %+v", got)
	}
	if got := claudeLimits(json.RawMessage(`{"status":"rejected","rateLimitType":"five_hour","resetsAt":7}`)); !slices.Equal(got, []provider.ClaudeLimit{{Kind: "five_hour", Used: 1, ResetsAt: 7, Status: "rejected"}}) {
		t.Fatalf("rejected: %+v", got)
	}
	if got := claudeLimits(json.RawMessage(`{"status":"allowed"}`)); len(got) != 0 {
		t.Fatalf("nothing said: %+v", got)
	}
	using := claudeUsingOverage(json.RawMessage(`{"isUsingOverage":true}`))
	if using == nil || !*using {
		t.Fatalf("using overage: %v", using)
	}
	using = claudeUsingOverage(json.RawMessage(`{"isUsingOverage":false}`))
	if using == nil || *using {
		t.Fatalf("overage ended: %v", using)
	}
	if using = claudeUsingOverage(json.RawMessage(`{"status":"allowed"}`)); using != nil {
		t.Fatalf("overage not said: %v", using)
	}
}

// A conversation switched to another model and back (KevinXC on Discord)
// has a new run carry it on: the one left waiting before the switch is
// let go then, not kept idleLongest for a turn that can't come back to it —
// a Claude Code process more with every switch.
func TestClaudeRunLetGoWhenTheConversationMovedOn(t *testing.T) {
	fakeClaude(t)
	s := New()
	t.Cleanup(s.subscription.abortAll)
	p := provider.Provider{ID: "claude", Account: &provider.Account{Agent: "claude", User: "u"}}
	ask := func(model, msgs string) string {
		t.Helper()
		body := `{"model":"` + model + `","max_tokens":100,"tools":[{"name":"read","input_schema":{"type":"object"}}],"messages":` + msgs + `}`
		rec := httptest.NewRecorder()
		var u Usage
		if code, msg := s.serveClaudeSubscription(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)), provider.Anthropic, p, model, []byte(body), &u); code != 200 {
			t.Fatalf("%d %s", code, msg)
		}
		var res struct {
			Content []struct{ Text string } `json:"content"`
		}
		json.Unmarshal(rec.Body.Bytes(), &res)
		if len(res.Content) == 0 {
			t.Fatalf("no answer: %s", rec.Body)
		}
		return res.Content[0].Text
	}
	msg := func(role, text string) string { return `{"role":"` + role + `","content":` + strconv.Quote(text) + `}` }
	waiting := func() []string {
		s.subscription.mu.Lock()
		defer s.subscription.mu.Unlock()
		var pids []string
		for _, run := range s.subscription.idle {
			pids = append(pids, strconv.Itoa(run.cmd.Process.Pid))
		}
		return pids
	}
	pidOf := func(said string) string { pid, _, _ := strings.Cut(strings.TrimPrefix(said, "pid "), " "); return pid }

	conv := msg("user", "one")
	first := ask("claude-sonnet-5", `[`+conv+`]`)
	conv += `,` + msg("assistant", first) + `,` + msg("user", "two")
	if w := waiting(); len(w) != 1 || w[0] != pidOf(first) {
		t.Fatalf("after the first turn: %v, ran %q", w, first)
	}
	// a turn answered elsewhere, then back on the subscription
	conv += `,` + msg("assistant", "an answer from another provider") + `,` + msg("user", "three")
	back := ask("claude-sonnet-5", `[`+conv+`]`)
	if pidOf(back) == pidOf(first) {
		t.Fatalf("the run before the switch answered after it: %q", back)
	}
	if w := waiting(); len(w) != 1 || w[0] != pidOf(back) {
		t.Fatalf("after switching back: %v waiting, want only %s", w, pidOf(back))
	}
	// and another Claude model of the same account, for the next turn
	conv += `,` + msg("assistant", back) + `,` + msg("user", "four")
	other := ask("claude-opus-5-5", `[`+conv+`]`)
	if w := waiting(); len(w) != 1 || w[0] != pidOf(other) {
		t.Fatalf("after another Claude model: %v waiting, want only %s", w, pidOf(other))
	}
	// a conversation of its own keeps its run beside it
	ask("claude-sonnet-5", `[`+msg("user", "elsewhere")+`,`+msg("assistant", "x")+`,`+msg("user", "y")+`]`)
	if w := waiting(); len(w) != 2 {
		t.Fatalf("two conversations: %v waiting", w)
	}
}

func TestClaudeBridgeKeepsNoSessionsOnDisk(t *testing.T) {
	args := claudeCLIArgs("m", `{}`, "", false, false)
	if !slices.Contains(args, "--no-session-persistence") || !slices.Contains(args, "-p") {
		t.Fatalf("bridge runs must not persist sessions: %q", args)
	}
}

func TestSweepBridgeProjectsTakesOnlyTheBridgesFolders(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real", "T")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	real = evalSymlinks(real) // what Claude Code names a folder after
	link := filepath.Join(base, "link")
	if err := os.Symlink(filepath.Join(base, "real"), link); err != nil {
		// Windows without the symlink privilege (SeCreateSymbolicLink):
		// the sweep itself is the same everywhere
		t.Skipf("symlinks aren't available on this machine: %v", err)
	}
	claudeDir := filepath.Join(base, "claude")
	projects := filepath.Join(claudeDir, "projects")
	gone := []string{
		claudeProjectName(filepath.Join(real, "claude-run-1097091858")),
		claudeProjectName(filepath.Join(link, "T", "claude-run-42")),
		claudeProjectName(filepath.Join(real, "magpie-claude-1097091858")),
		claudeProjectName(filepath.Join(link, "T", "magpie-claude-42")),
	}
	kept := []string{
		claudeProjectName(filepath.Join(real, "claude-run-")),
		claudeProjectName(filepath.Join(real, "claude-run-12-x")),
		claudeProjectName(filepath.Join(real, "magpie-claude-")),
		claudeProjectName(filepath.Join(real, "magpie-claude-12-x")),
		claudeProjectName(filepath.Join(real, "other")),
		claudeProjectName("/Users/me/code/claude-run-7"),
		claudeProjectName("/Users/me/code/magpie-claude-7"),
	}
	for _, d := range append(append([]string{}, gone...), kept...) {
		if err := os.MkdirAll(filepath.Join(projects, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sweepBridgeProjects(claudeDir, filepath.Join(link, "T"))
	for _, d := range gone {
		if _, err := os.Stat(filepath.Join(projects, d)); !os.IsNotExist(err) {
			t.Fatalf("%s should be swept", d)
		}
	}
	for _, d := range kept {
		if _, err := os.Stat(filepath.Join(projects, d)); err != nil {
			t.Fatalf("%s should be kept: %v", d, err)
		}
	}
	sweepBridgeProjects(filepath.Join(base, "missing"), real) // no projects folder: nothing to do
}

// A gateway quit for an update, or killed, leaves its runs' temp folders;
// the next one removes those untouched for long, and leaves a run's still
// in use (another gateway's), the shared work folder and anything else
// (#958).
func TestBridgeTempsSwept(t *testing.T) {
	tmp := t.TempDir()
	old := time.Now().Add(-tempLongest - time.Hour)
	mk := func(name string, stale bool) string {
		dir := filepath.Join(tmp, name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		f := filepath.Join(dir, "tools.json")
		if err := os.WriteFile(f, []byte("[]"), 0o600); err != nil {
			t.Fatal(err)
		}
		if stale {
			for _, p := range []string{f, dir} {
				if err := os.Chtimes(p, old, old); err != nil {
					t.Fatal(err)
				}
			}
		}
		return dir
	}
	gone := []string{
		mk("claude-run-1097091858", true),
		mk("claude-run-42", true),
		mk("magpie-claude-1097091858", true),
		mk("magpie-claude-42", true),
	}
	kept := []string{
		mk("claude-run-777", false), // a run still going
		mk("claude-work-501", true),
		mk("claude-run-", true),
		mk("claude-run-12-x", true),
		mk("magpie-claude-777", false), // legacy run still going
		mk("magpie-claude-work-501", true),
		mk("magpie-claude-", true),
		mk("magpie-claude-12-x", true),
		mk("other-1", true),
	}
	sweepBridgeTemps(tmp)
	for _, d := range gone {
		if _, err := os.Stat(d); !os.IsNotExist(err) {
			t.Fatalf("%s should be swept", d)
		}
	}
	for _, d := range kept {
		if _, err := os.Stat(d); err != nil {
			t.Fatalf("%s should be kept: %v", d, err)
		}
	}
	sweepBridgeTemps(filepath.Join(tmp, "missing")) // nothing to do
}

// Out of quota, Claude Code ends the turn with an error result and no
// message_stop, then waits on its next input: the reply is a 429 at once,
// streamed or not, so another account can take over (#177).
func TestClaudeQuotaResultEndsTheReply(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for Claude Code")
	}
	dir := t.TempDir()
	script := `#!/bin/sh
while read -r line; do
  echo '{"type":"result","subtype":"success","is_error":true,"result":"You'"'"'ve hit your limit · resets 3am"}'
done
`
	testenv.Program(t, filepath.Join(dir, "claude"), script)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	s := New()
	p := provider.Provider{ID: "claude", Account: &provider.Account{Agent: "claude", User: "u"}}
	for _, stream := range []string{"true", "false"} {
		body := `{"model":"claude-sonnet-5","max_tokens":100,"stream":` + stream + `,"messages":[{"role":"user","content":"ping"}]}`
		done := make(chan int, 1)
		go func() {
			var u Usage
			code, _ := s.serveClaudeSubscription(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)), provider.Anthropic, p, "claude-sonnet-5", []byte(body), &u)
			done <- code
		}()
		select {
		case code := <-done:
			if code != 429 {
				t.Fatalf("stream=%s: status %d", stream, code)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("stream=%s: the reply waited on the CLI", stream)
		}
	}
}

// A conversation's next turn at another effort — the router picked it
// (#502) — goes on in the same Claude Code, told the level by the control
// request its SDK's applyFlagSettings sends, before the turn: a Claude Code
// started anew is told the whole conversation in one message, and wrote all
// of it to the cache again (430k tokens a switch between high and low).
func TestClaudeRunKeptAcrossEffort(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for Claude Code")
	}
	dir := t.TempDir()
	stdin := filepath.Join(dir, "stdin.log")
	script := `#!/bin/sh
echo "args $*" >> ` + stdin + `
n=0
while read -r line; do
  printf '%s\n' "$line" >> ` + stdin + `
  case "$line" in *control_request*)
    echo '{"type":"control_response","response":{"subtype":"success","request_id":"x"}}'
    continue;;
  esac
  n=$((n+1))
  echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m","model":"claude-opus-5-5","usage":{"input_tokens":1}}}}'
  echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"pid '$$' turn '$n'"}}}'
  echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}}'
  echo '{"type":"stream_event","event":{"type":"message_stop"}}'
  echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
done
`
	testenv.Program(t, filepath.Join(dir, "claude"), script)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	runsEndWithTest(t, dir)
	s := New()
	t.Cleanup(s.subscription.abortAll)
	p := provider.Provider{ID: "claude", Account: &provider.Account{Agent: "claude", User: "u"}}
	ask := func(effort, msgs string) string {
		t.Helper()
		body := `{"model":"claude-opus-5-5","max_tokens":32000,"thinking":{"type":"adaptive"},"output_config":{"effort":"` + effort + `"},"system":"be brief","tools":[{"name":"read","input_schema":{"type":"object"}}],"messages":` + msgs + `}`
		rec := httptest.NewRecorder()
		var u Usage
		if code, msg := s.serveClaudeSubscription(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)), provider.Anthropic, p, "claude-opus-5-5", []byte(body), &u); code != 200 {
			t.Fatalf("%d %s", code, msg)
		}
		var res struct {
			Content []struct{ Text string } `json:"content"`
		}
		json.Unmarshal(rec.Body.Bytes(), &res)
		if len(res.Content) == 0 {
			t.Fatalf("no answer: %s", rec.Body)
		}
		return res.Content[0].Text
	}
	msg := func(role, text string) string { return `{"role":"` + role + `","content":` + strconv.Quote(text) + `}` }

	first := ask("high", `[`+msg("user", "hi")+`]`)
	pid, _, _ := strings.Cut(strings.TrimPrefix(first, "pid "), " ")
	conv := msg("user", "hi") + `,` + msg("assistant", first) + `,` + msg("user", "and?")
	second := ask("low", `[`+conv+`]`)
	if second != "pid "+pid+" turn 2" {
		t.Fatalf("at another effort: %q, first %q", second, first)
	}
	third := ask("low", `[`+conv+`,`+msg("assistant", second)+`,`+msg("user", "so?")+`]`)
	if third != "pid "+pid+" turn 3" {
		t.Fatalf("third: %q", third)
	}
	b, _ := os.ReadFile(stdin)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 5 || !strings.Contains(lines[0], "--effort high") {
		t.Fatalf("Claude Code was told:\n%s", b)
	}
	var ctl struct {
		Type    string
		Request struct {
			Subtype  string
			Settings map[string]any
		}
	}
	if json.Unmarshal([]byte(lines[2]), &ctl) != nil || ctl.Type != "control_request" || ctl.Request.Subtype != "apply_flag_settings" || ctl.Request.Settings["effortLevel"] != "low" {
		t.Fatalf("effort not set before the second turn: %s", lines[2])
	}
	if !strings.Contains(lines[3], `"type":"user"`) || !strings.Contains(lines[4], `"type":"user"`) {
		t.Fatalf("turns: %s", b)
	}
}

// A run's Claude Code has the caller's tools only as mcp__magpie__<Name>:
// its built-ins are off. A run started anew on a long conversation was told
// every past call by its bare name ([tool call Bash …]), so the model
// called Bash, Claude Code answered "Bash is disabled for this session, in
// subagents as well as here." and the turn ended with no call (#958). The
// past calls of the tools the caller offers are told under the run's names;
// a call of one it doesn't offer (its framework's own) keeps its name.
func TestClaudePromptTellsPastCallsByTheRunsNames(t *testing.T) {
	msgs := []Message{
		{Role: "user", Parts: []Part{{Kind: Text, Text: "run the tests"}}},
		{Role: "assistant", Parts: []Part{
			{Kind: ToolCall, ID: "toolu_1", Name: "Bash", Args: json.RawMessage(`{"command":"go test ./..."}`)},
			{Kind: ToolCall, ID: "toolu_2", Name: "team_sync", Args: json.RawMessage(`{}`)},
		}},
		{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: "toolu_1", Text: "ok"}, {Kind: ToolResult, CallID: "toolu_2", Text: "synced"}}},
		{Role: "assistant", Parts: []Part{{Kind: Text, Text: "All pass."}}},
		{Role: "user", Parts: []Part{{Kind: Text, Text: "and lint?"}}},
	}
	tools := []Tool{{Name: "Bash"}, {Name: "Read"}}
	text := func(blocks []map[string]any) string {
		var b strings.Builder
		for _, block := range blocks {
			s, _ := block["text"].(string)
			b.WriteString(s)
		}
		return b.String()
	}
	check := func(what, got string) {
		t.Helper()
		if !strings.Contains(got, "[tool call mcp__tools__Bash id=toolu_1 ") || strings.Contains(got, "[tool call Bash ") {
			t.Errorf("%s: a call of the caller's Bash isn't told as the run's mcp__tools__Bash: %q", what, got)
		}
		if !strings.Contains(got, "[tool call team_sync id=toolu_2 ") {
			t.Errorf("%s: a call of a tool the caller doesn't offer lost its name: %q", what, got)
		}
	}
	blocks, err := renderClaudePrompt(&Request{Messages: msgs, Tools: tools})
	if err != nil {
		t.Fatal(err)
	}
	check("started anew", text(blocks))
	check("next turn", text(renderClaudeTurn(msgs[1:], tools)))

	blocks, _ = renderClaudePrompt(&Request{Messages: msgs[:1], Tools: tools, ToolChoice: "name:Read"})
	if got := text(blocks); !strings.Contains(got, "You must call the mcp__tools__Read tool.") {
		t.Errorf("a forced tool is named as the caller has it, not as the run can call it: %q", got)
	}
}

func TestClaudeWebSearchUsesOwnUnlessSearchAll(t *testing.T) {
	fresh(t)
	tavily := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"query":"x","results":[{"title":"Go","url":"https://go.dev","content":"go","score":0.9}]}`)
	}))
	defer tavily.Close()

	setSearchAll := func(all bool, searcher string) {
		t.Helper()
		st := settings.Load()
		st.SearchAll = all
		st.Searcher = searcher
		if err := settings.Save(st); err != nil {
			t.Fatal(err)
		}
	}

	const body = `{"model":"claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search"}],"messages":[{"role":"user","content":"latest go?"}]}`
	// the same search asked on each API a client may speak to a Claude
	// subscription: each is told to the run the same way (bridgeRequest)
	inbound := []struct {
		from provider.Protocol
		path string
		body string
	}{
		{provider.Anthropic, "/v1/messages", body},
		{provider.Chat, "/v1/chat/completions", `{"model":"claude-sonnet-5","stream":false,"web_search_options":{},"messages":[{"role":"user","content":"latest go?"}]}`},
		{provider.Responses, "/v1/responses", `{"model":"claude-sonnet-5","stream":false,"tools":[{"type":"web_search"}],"input":"latest go?"}`},
		{provider.Gemini, "/v1beta/models/claude-sonnet-5:generateContent", `{"tools":[{"googleSearch":{}}],"contents":[{"role":"user","parts":[{"text":"latest go?"}]}]}`},
	}

	ask := func(ctx context.Context, from provider.Protocol, path, body string) (bool, []string) {
		t.Helper()
		s := New()
		var gotWeb bool
		var gotTools []string
		start := func(_ context.Context, req *Request) (*subscriptionRun, <-chan Event, error) {
			gotWeb = req.WebSearch
			for _, tl := range req.Tools {
				gotTools = append(gotTools, tl.Name)
			}
			ch := make(chan Event, 3)
			ch <- Event{Kind: KStart, MsgID: "m1", Model: "claude-sonnet-5"}
			ch <- Event{Kind: KText, Text: "ok"}
			ch <- Event{Kind: KStop, Stop: "stop"}
			close(ch)
			return &subscriptionRun{bridge: s.subscription}, ch, nil
		}
		rec := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)).WithContext(ctx)
		var u Usage
		if code, msg := s.serveSubscription(rec, r, from, "Claude Code", "claude-sonnet-5", "", []byte(body), &u, start); code != 200 {
			t.Fatalf("%s: %d %s", from, code, msg)
		}
		return gotWeb, gotTools
	}

	// SearchAll on, but magpie has no searcher or search API: Claude keeps its own WebSearch.
	forgetSearchKeys()
	setSearchAll(true, "off")
	for _, in := range inbound {
		if web, tools := ask(context.Background(), in.from, in.path, in.body); !web || len(tools) != 0 {
			t.Fatalf("%s, no magpie searcher: WebSearch=%v, tools=%v, want true and []", in.from, web, tools)
		}
	}

	if err := provider.SetSearchAPI(provider.SearchAPI{Vendor: "tavily", Key: "tvly-good-0001", URL: tavily.URL}); err != nil {
		t.Fatal(err)
	}

	for _, in := range inbound {
		// Default (SearchAll off): built-in WebSearch on, no duplicate magpie web_search tool.
		setSearchAll(false, "")
		if web, tools := ask(context.Background(), in.from, in.path, in.body); !web || len(tools) != 0 {
			t.Fatalf("%s, SearchAll off: WebSearch=%v, tools=%v, want true and []", in.from, web, tools)
		}

		// SearchAll on with a working search API: only magpie's web_search tool, built-in WebSearch off.
		setSearchAll(true, "off")
		if web, tools := ask(context.Background(), in.from, in.path, in.body); web || !slices.Equal(tools, []string{"web_search"}) {
			t.Fatalf("%s, SearchAll on: WebSearch=%v, tools=%v, want false and [web_search]", in.from, web, tools)
		}

		// Magpie's own searcher sub-request on behalf of another model: always built-in WebSearch.
		if web, tools := ask(context.WithValue(context.Background(), searchingKey{}, true), in.from, in.path, in.body); !web || len(tools) != 0 {
			t.Fatalf("%s, searcher request: WebSearch=%v, tools=%v, want true and []", in.from, web, tools)
		}
	}

	if runtime.GOOS == "windows" {
		return
	}
	dir := t.TempDir()
	ownOut := filepath.Join(dir, "got-own")
	mcpOut := filepath.Join(dir, "got-mcp")
	script := `#!/bin/sh
own=""
mcp=""
while [ $# -gt 0 ]; do
  case "$1" in
    --tools) own="$2"; shift 2 ;;
    --mcp-config) mcp="$2"; shift 2 ;;
    *) shift ;;
  esac
done
printf '%s' "$own" > "` + ownOut + `"
tfile=$(printf '%s' "$mcp" | sed -n 's/.*"claude-mcp-helper","[^"]*","\([^"]*\)".*/\1/p')
if [ -n "$tfile" ] && [ -f "$tfile" ]; then
  cp "$tfile" "` + mcpOut + `"
fi
read -r _
echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}}'
echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}}'
echo '{"type":"stream_event","event":{"type":"message_stop"}}'
echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
`
	testenv.Program(t, filepath.Join(dir, "claude"), script)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	runsEndWithTest(t, dir)
	srv := New()
	t.Cleanup(srv.subscription.abortAll)
	p := provider.Provider{ID: "claude", Account: &provider.Account{Agent: "claude", User: "u"}}

	runCLI := func(ctx context.Context, searchAll bool, searcher string) (string, string) {
		t.Helper()
		_ = os.Remove(ownOut)
		_ = os.Remove(mcpOut)
		setSearchAll(searchAll, searcher)
		rec := httptest.NewRecorder()
		var u Usage
		req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body)).WithContext(ctx)
		if code, msg := srv.serveClaudeSubscription(rec, req, provider.Anthropic, p, "claude-sonnet-5", []byte(body), &u); code != 200 {
			t.Fatalf("%d %s", code, msg)
		}
		gotOwn, _ := os.ReadFile(ownOut)
		gotMCP, _ := os.ReadFile(mcpOut)
		return string(gotOwn), strings.TrimSpace(string(gotMCP))
	}
	if own, mcp := runCLI(context.Background(), false, ""); own != "WebSearch" || mcp != "[]" {
		t.Fatalf("CLI with SearchAll off: --tools=%q tools.json=%s", own, mcp)
	}
	if own, mcp := runCLI(context.Background(), true, "off"); own != "" || !strings.Contains(mcp, `"name":"web_search"`) {
		t.Fatalf("CLI with SearchAll on: --tools=%q tools.json=%s", own, mcp)
	}
	if own, mcp := runCLI(context.WithValue(context.Background(), searchingKey{}, true), true, "off"); own != "WebSearch" || mcp != "[]" {
		t.Fatalf("CLI searcher sub-request: --tools=%q tools.json=%s", own, mcp)
	}
}
