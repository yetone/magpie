package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

// fastClaude puts a fake Claude Code's -p on PATH: it logs its arguments
// and every line it is told, answers a control request, and says its pid
// and turn. It returns the log's path.
func fastClaude(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for Claude Code")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "claude.log")
	script := `#!/bin/sh
if [ "$1" = auth ]; then echo '{"loggedIn":true,"authMethod":"oauth_token","apiProvider":"firstParty"}'; exit 0; fi
echo "args $*" >> ` + log + `
n=0
while read -r line; do
  printf '%s\n' "$line" >> ` + log + `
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
	return log
}

// fastTurn sends a Claude account's model the conversation msgs as an
// Anthropic client does, speed "fast" when fast, and returns the answer.
func fastTurn(t *testing.T, s *Server, model, msgs string, fast bool) string {
	t.Helper()
	speed := ""
	if fast {
		speed = `"speed":"fast",`
	}
	body := `{"model":"` + model + `",` + speed + `"max_tokens":32000,"system":"be brief","tools":[{"name":"read","input_schema":{"type":"object"}}],"messages":[` + msgs + `]}`
	return claudeSubTurn(t, s, provider.Anthropic, model, body)
}

func claudeSubTurn(t *testing.T, s *Server, from provider.Protocol, model, body string) string {
	t.Helper()
	p := provider.Provider{ID: "claude", Account: &provider.Account{Agent: "claude", User: "u@example.com"}}
	rec := httptest.NewRecorder()
	var u Usage
	if code, msg := s.serveClaudeSubscription(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)), from, p, model, []byte(body), &u); code != 200 {
		t.Fatalf("%d %s", code, msg)
	}
	return rec.Body.String()
}

// fastStarts are the fake's starts in the log, and whether each was in
// Claude Code's fast mode (fastMode in its --settings).
func fastStarts(t *testing.T, log string) (fast []bool, lines []string) {
	t.Helper()
	b, _ := os.ReadFile(log)
	lines = strings.Split(strings.TrimSpace(string(b)), "\n")
	for _, l := range lines {
		if strings.HasPrefix(l, "args ") {
			fast = append(fast, strings.Contains(l, `"fastMode":true`))
		}
	}
	return fast, lines
}

// k0255947 on X: a Claude subscription had no fast mode in magpie. A
// turn asked fast (an Anthropic client's speed "fast") of a model Claude
// Code has fast mode on starts its Claude Code in it (fastMode in its
// settings); one asking the usual speed next goes on in the same run,
// told so as Claude Code's SDK tells it (apply_flag_settings), and one
// asking fast again turns it back on.
func TestClaudeRunGoesFast(t *testing.T) {
	log := fastClaude(t)
	s := New()
	t.Cleanup(s.subscription.abortAll)
	text := func(reply string) string {
		var res struct {
			Content []struct{ Text string } `json:"content"`
		}
		json.Unmarshal([]byte(reply), &res)
		if len(res.Content) == 0 {
			t.Fatalf("no answer: %s", reply)
		}
		return res.Content[0].Text
	}
	conv := rmsg("user", "hi")
	first := text(fastTurn(t, s, "claude-opus-5-5", conv, true))
	conv += "," + rmsg("assistant", first) + "," + rmsg("user", "and?")
	second := text(fastTurn(t, s, "claude-opus-5-5", conv, false))
	conv += "," + rmsg("assistant", second) + "," + rmsg("user", "so?")
	third := text(fastTurn(t, s, "claude-opus-5-5", conv, true))
	pid := pidOf(t, first)
	if second != "pid "+pid+" turn 2" || third != "pid "+pid+" turn 3" {
		t.Fatalf("not one run: %q %q %q", first, second, third)
	}
	fast, lines := fastStarts(t, log)
	if len(fast) != 1 || !fast[0] {
		t.Fatalf("not started in fast mode:\n%s", strings.Join(lines, "\n"))
	}
	var told []any
	for _, l := range lines[1:] {
		var ctl struct {
			Type    string
			Request struct {
				Subtype  string
				Settings map[string]any
			}
		}
		if json.Unmarshal([]byte(l), &ctl) == nil && ctl.Type == "control_request" && ctl.Request.Subtype == "apply_flag_settings" {
			if v, ok := ctl.Request.Settings["fastMode"]; ok {
				told = append(told, v)
			}
		}
	}
	if len(told) != 2 || told[0] != false || told[1] != true {
		t.Fatalf("told fastMode %v between the turns, want false then true:\n%s", told, strings.Join(lines, "\n"))
	}
}

// What isn't sent fast: a model Claude Code has no fast mode on (Sonnet,
// Opus 4.8, whose fast mode Anthropic took away on 11-30), a turn that
// didn't ask, and any turn while magpie spends no extra usage, which is
// what Anthropic bills fast mode to on a subscription. An OpenAI client's
// service_tier "priority" (Codex's Fast) is asked fast as speed "fast" is.
func TestClaudeRunFastOnlyWhereItCan(t *testing.T) {
	cases := []struct {
		name, model   string
		fast, noExtra bool
		body          string
		want          bool
	}{
		{name: "asked", model: "claude-opus-5-5", fast: true, want: true},
		{name: "fable", model: "claude-fable-5-2", fast: true, want: true},
		{name: "opus 5", model: "claude-opus-5", fast: true, want: true},
		{name: "not asked", model: "claude-opus-5-5"},
		{name: "sonnet", model: "claude-sonnet-5-5", fast: true},
		{name: "opus 4.8", model: "claude-opus-4-8", fast: true},
		{name: "no extra usage", model: "claude-opus-5-5", fast: true, noExtra: true},
		{name: "chat priority", model: "claude-opus-5-5", body: `{"model":"claude-opus-5-5","service_tier":"priority","messages":[{"role":"user","content":"hi"}]}`, want: true},
		{name: "chat default", model: "claude-opus-5-5", body: `{"model":"claude-opus-5-5","service_tier":"default","messages":[{"role":"user","content":"hi"}]}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			if c.noExtra {
				if err := settings.Save(settings.Settings{ClaudeNoExtraUsage: true}); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = settings.Save(settings.Settings{}) })
			}
			log := fastClaude(t)
			s := New()
			t.Cleanup(s.subscription.abortAll)
			if c.body != "" {
				claudeSubTurn(t, s, provider.Chat, c.model, c.body)
			} else {
				fastTurn(t, s, c.model, rmsg("user", "hi "+strconv.Quote(c.name)), c.fast)
			}
			fast, lines := fastStarts(t, log)
			if len(fast) != 1 || fast[0] != c.want {
				t.Fatalf("fast mode %v, want %v:\n%s", fast, c.want, strings.Join(lines, "\n"))
			}
		})
	}
}

// The interactive mode reads fastMode as it starts alone: a turn asking
// fast after one that didn't lets its run go, and the next starts in
// fast mode.
func TestClaudeTUIRunGoesFast(t *testing.T) {
	log := guardClaude(t)
	s := guardServer(t)
	turn := func(conv string, fast bool) string {
		t.Helper()
		_, text := lastContent(t, []byte(fastTurn(t, s, "claude-opus-5-5", conv, fast)))
		return text
	}
	conv := rmsg("user", "hi")
	first := turn(conv, false)
	conv += "," + rmsg("assistant", first) + "," + rmsg("user", "faster")
	turn(conv, true)
	starts, _ := claudeLog(t, log)
	if len(starts) != 2 || strings.Contains(starts[0], `"fastMode":true`) || !strings.Contains(starts[1], `"fastMode":true`) {
		t.Fatalf("started %d runs, want one at the usual speed then one in fast mode:\n%s", len(starts), strings.Join(starts, "\n"))
	}
}

// A Claude account's model switched fast in Claude Code's picker (the
// bolt) is sent in Claude Code's fast mode on Claude Code's requests, and
// the trace and the log say it went fast; switched back, it goes at the
// usual speed.
func TestClaudeFastPick(t *testing.T) {
	claudeSubscriptionFirstSays(t, "")
	log := fastClaude(t)
	s := New()
	t.Cleanup(s.subscription.abortAll)
	if err := provider.SetFastPick("claude", "claude/claude-opus-5-5", true); err != nil {
		t.Fatal(err)
	}
	ask := `{"model":"claude/claude-opus-5-5","max_tokens":50,"messages":[{"role":"user","content":"ping"}]}`
	r := postFrom(t, s, "claude", "/v1/messages", ask)
	fast, lines := fastStarts(t, log)
	if len(fast) != 1 || !fast[0] {
		t.Fatalf("picked fast, Claude Code not started in fast mode:\n%s", strings.Join(lines, "\n"))
	}
	if len(r.Tries) != 1 || !r.Tries[0].Fast || r.Tries[0].Tier != "fast" {
		t.Fatalf("traced %+v", r.Tries)
	}
	if err := provider.SetFastPick("claude", "claude/claude-opus-5-5", false); err != nil {
		t.Fatal(err)
	}
	r = postFrom(t, s, "claude", "/v1/messages", strings.Replace(ask, "ping", "pong", 1))
	if fast, lines = fastStarts(t, log); len(fast) != 2 || fast[1] {
		t.Fatalf("switched back, started in fast mode:\n%s", strings.Join(lines, "\n"))
	}
	if len(r.Tries) != 1 || r.Tries[0].Fast || r.Tries[0].Tier != "" {
		t.Fatalf("switched back, traced %+v", r.Tries)
	}
}
