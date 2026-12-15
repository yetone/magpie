package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
)

// DD on Discord: a setup-token account's Claude Code could run
// claude-mythos-5-2 at Anthropic, but its catalog, ten days old, didn't
// list it, and magpie answered 404 "unknown model" itself. A bare claude-*
// id no list has now runs on the Claude subscription, on that model;
// another vendor's id no list has is still magpie's 404.
func TestClaudeUnlistedModelRunsOnTheSubscription(t *testing.T) {
	script := `#!/bin/sh
if [ "$1" = auth ]; then echo '{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty","email":"sf@example.com","subscriptionType":"max"}'; exit 0; fi
printf '%s\n' "$@" > "$TEST_ARGS_FILE"
read -r _
echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1","model":"claude-mythos-5-2","usage":{"input_tokens":1}}}}'
echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}}'
echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"mythos here"}}}'
echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}}'
echo '{"type":"stream_event","event":{"type":"message_stop"}}'
echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
`
	_, srv, dir := startFakeClaudeBridge(t, script)
	args := filepath.Join(dir, "args.txt")
	t.Setenv("TEST_ARGS_FILE", args)
	ask := func(model string) (int, string) {
		t.Helper()
		body := `{"model":"` + model + `","max_tokens":100,"stream":false,"messages":[{"role":"user","content":"hi"}]}`
		resp, err := http.Post(srv.URL+"/v1/messages", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp.StatusCode, string(b)
	}
	if code, body := ask("claude-mythos-5-2"); code != 200 || !strings.Contains(body, "mythos here") {
		t.Fatalf("claude-mythos-5-2: %d %s", code, body)
	}
	if b, _ := os.ReadFile(args); !strings.Contains(string(b), "claude-mythos-5-2") {
		t.Errorf("Claude Code ran without the asked model: %s", b)
	}
	os.Remove(args)
	if code, body := ask("gpt-9-unlisted"); code != 404 || !strings.Contains(body, "not_found_error") {
		t.Errorf("gpt-9-unlisted: %d %s, want magpie's 404", code, body)
	}
	if _, err := os.Stat(args); err == nil {
		t.Error("an unlisted non-Claude id ran Claude Code")
	}
}

// A gateway key held to some models (#882) is refused an unlisted claude-*
// id, on messages and count_tokens alike, as it is "claude/<id>": the
// fallback is checked against the key's models, never around them, and
// Claude Code isn't run for it.
func TestClaudeUnlistedModelHeldKeyRefused(t *testing.T) {
	script := `#!/bin/sh
if [ "$1" = auth ]; then echo '{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty","email":"sf@example.com","subscriptionType":"max"}'; exit 0; fi
printf '%s\n' "$@" > "$TEST_ARGS_FILE"
read -r _
echo '{"type":"result","subtype":"success","is_error":false,"result":"ran"}'
`
	_, srv, dir := startFakeClaudeBridge(t, script)
	args := filepath.Join(dir, "args.txt")
	t.Setenv("TEST_ARGS_FILE", args)
	keys, secrets := newCaller(t, "Held")
	if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: []string{"claude/claude-sonnet-5"}}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/v1/messages", "/v1/messages/count_tokens"} {
		r, _ := http.NewRequest("POST", srv.URL+path, strings.NewReader(`{"model":"claude-mythos-5-2","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+secrets[0])
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		var e struct {
			Error struct{ Message, Type string }
		}
		json.Unmarshal(b, &e)
		if resp.StatusCode != 403 || e.Error.Type != "permission_error" || !strings.Contains(e.Error.Message, `"Held"`) {
			t.Errorf("%s by a held key: %d %s", path, resp.StatusCode, b)
		}
	}
	if _, err := os.Stat(args); err == nil {
		t.Error("a held key's unlisted claude-* id ran Claude Code")
	}
}
