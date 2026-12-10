package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// knowClaudeCode has Claude Code's User-Agent read as the claude agent's:
// package agent lists the agents (usage.Agents), and isn't linked here.
func knowClaudeCode(t *testing.T) {
	was := usage.PluginAgents
	usage.PluginAgents = func() []usage.Known {
		return []usage.Known{{ID: "claude", Names: []string{"claude"}, UA: []string{"claude-cli"}}}
	}
	t.Cleanup(func() { usage.PluginAgents = was })
}

// FremontDango on Discord: Claude Code in several config folders
// (CLAUDE_CONFIG_DIR=~/.claude-<name>), each a row of its own and set to an
// account of its own in the provider's Accounts by agent. Every folder
// sent the plain token and was held as the claude row, so the setting
// never held a request. A folder's Claude Code sends the key naming its
// row (agent.claudeKey): it is held to the folder's account on every
// route, the claude row to its own, a folder set to none as the claude
// row is; every request is counted as Claude Code's.
func TestClaudeFolderHeldToItsOwnAccount(t *testing.T) {
	got, _ := agentRelay(t)
	knowClaudeCode(t)
	if err := provider.SetAgentAccount("relay", "claude#work", provider.KeyID("sk-A")); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAgentAccount("relay", "claude", provider.KeyID("sk-B")); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	ask := func(key, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("User-Agent", "claude-cli/2.1.336 (external, cli)")
		r.Header.Set("Authorization", "Bearer "+key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	n := 0
	for _, rt := range agentRoutes {
		for key, want := range map[string]string{
			TokenFor("claude#work"): "sk-A", // the folder's own
			Token:                   "sk-B", // the claude row's
			TokenFor("claude#2"):    "sk-B", // a folder set to none: as the claude row
		} {
			w := ask(key, rt.path, rt.body)
			if w.Code != 200 || !strings.Contains(w.Body.String(), rt.want) {
				t.Fatalf("%s with %s: %d %s", rt.name, key, w.Code, w.Body.String())
			}
			if keys := got(); !slices.Equal(keys, []string{want}) {
				t.Fatalf("%s with %s went on %v, want %s", rt.name, key, keys, want)
			}
			if rt.name != "count_tokens" {
				n++
			}
		}
	}

	// counted as Claude Code's, as with the plain token
	var recs []usage.Record
	for range 200 {
		if recs = usage.Load(time.Time{}); len(recs) >= n {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(recs) < n {
		t.Fatalf("%d calls recorded, want %d", len(recs), n)
	}
	for _, rec := range recs {
		if rec.Agent != "claude" {
			t.Fatalf("recorded as %q, want claude: %+v", rec.Agent, rec)
		}
	}
}

// The hold reads which folder a request is from by its key alone: the
// plain token and other agents' keys are held as before, and a request
// a folder's Claude Code didn't send itself (a hook's script) is read as
// with the plain token.
func TestClaudeFolderOfKey(t *testing.T) {
	knowClaudeCode(t)
	const cc = "claude-cli/2.1.336 (external, cli)"
	for _, c := range []struct {
		key, ua, folder, agent, held string
	}{
		{TokenFor("claude#work"), cc, "claude#work", "claude", "claude#work"},
		{Token, cc, "", "claude", "claude"},
		{TokenFor("claude"), cc, "", "claude", "claude"},
		{TokenFor("claude#"), cc, "", "claude#", "claude#"},
		{TokenFor("claude#launch"), cc, "", "claude#launch", "claude#launch"},
		{TokenFor("codex"), cc, "", "codex", "codex"},
		// a script a folder's Claude Code started, with its env
		{TokenFor("claude#work"), "curl/8.7.1", "claude#work", "curl", "curl"},
	} {
		r := httptest.NewRequest("POST", "/v1/messages", nil)
		r.Header.Set("Authorization", "Bearer "+c.key)
		r.Header.Set("User-Agent", c.ua)
		if got := claudeFolderOf(r); got != c.folder {
			t.Errorf("%s: folder %q, want %q", c.key, got, c.folder)
		}
		if got := agentOf(r); got != c.agent {
			t.Errorf("%s (%s): agent %q, want %q", c.key, c.ua, got, c.agent)
		}
		if got := heldAs(r); got != c.held {
			t.Errorf("%s (%s): held as %q, want %q", c.key, c.ua, got, c.held)
		}
		// no gateway key: it neither gains nor skips a key's limits, as
		// the plain token doesn't
		if managedKey(r) {
			t.Errorf("%s is read as a gateway key", c.key)
		}
	}
}

// The Claude subscription's bridge (serveClaudeSubscription), where the
// account picked is the Claude Code magpie runs for it: a folder set to
// b@example.com is answered on b's sign-in, the claude row, set to a, on
// a's.
func TestClaudeFolderHeldOnTheClaudeSubscription(t *testing.T) {
	claudeMadeFirst(t, false)
	knowClaudeCode(t)
	p, err := provider.Find("claude")
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, a := range p.AccountIDs() {
		ids[a.User] = a.ID
	}
	if ids["a@example.com"] == "" || ids["b@example.com"] == "" {
		t.Fatalf("accounts %v", ids)
	}
	if err := provider.SetAgentAccount("claude", "claude#work", ids["b@example.com"]); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAgentAccount("claude", "claude", ids["a@example.com"]); err != nil {
		t.Fatal(err)
	}
	s := New()
	t.Cleanup(s.subscription.abortAll)
	h := s.Handler()
	send := func(key, text string) (int, string) {
		t.Helper()
		body := `{"model":"claude/claude-sonnet-5","max_tokens":100,"tools":[{"name":"read","input_schema":{"type":"object"}}],"messages":[{"role":"user","content":` + strconv.Quote(text) + `}]}`
		r := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("User-Agent", "claude-cli/2.1.336 (external, cli)")
		r.Header.Set("Authorization", "Bearer "+key)
		done := make(chan struct{})
		rec := httptest.NewRecorder()
		go func() {
			defer close(done)
			h.ServeHTTP(rec, r)
		}()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Fatal("no answer")
		}
		var res struct {
			Content []struct{ Text string } `json:"content"`
		}
		json.Unmarshal(rec.Body.Bytes(), &res)
		if len(res.Content) == 0 {
			return rec.Code, rec.Body.String()
		}
		return rec.Code, res.Content[0].Text
	}
	if code, got := send(TokenFor("claude#work"), "from work"); code != 200 || !strings.HasPrefix(got, "tok-b ") {
		t.Fatalf("the folder set to b: %d %q", code, got)
	}
	if code, got := send(Token, "from the claude row"); code != 200 || !strings.HasPrefix(got, "tok-a ") {
		t.Fatalf("the claude row set to a: %d %q", code, got)
	}
}
