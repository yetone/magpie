package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// Claude Code's two metadata.user_id forms, as its bundles build them:
// 2.x's JSON string (this one as testdata's captured compact fork has it)
// and 1.0.100's user_<hash>_account_<uuid>_session_<uuid>.
const (
	claudeJSONUserID   = `{"device_id":"0000000000000000000000000000000000000000000000000000000000000000","account_uuid":"","session_id":"790b2fef-7571-49e7-8619-e5bf3806b7ca"}`
	claudeLegacyUserID = `user_9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08_account_6f1c2a4e-3b5d-4c7e-8f90-1a2b3c4d5e6f_session_3e2d1c0b-9a8f-4e7d-a6c5-b4a392817f60`
)

func claudeBody(userID string) string {
	md, _ := json.Marshal(map[string]string{"user_id": userID})
	return `{"model":"m1","max_tokens":5,"metadata":` + string(md) + `,"messages":[{"role":"user","content":"hi"}]}`
}

func TestClaudeUserSession(t *testing.T) {
	for name, c := range map[string]struct{ user, want string }{
		"json":                {claudeJSONUserID, "790b2fef-7571-49e7-8619-e5bf3806b7ca"},
		"json with parent":    {`{"device_id":"d","account_uuid":"a","session_id":"child-1","parent_session_id":"parent-1","team":"x"}`, "child-1"},
		"legacy":              {claudeLegacyUserID, "3e2d1c0b-9a8f-4e7d-a6c5-b4a392817f60"},
		"legacy, no account":  {"user_abc_account__session_123", "123"},
		"json, no session":    {`{"device_id":"d","account_uuid":"a"}`, ""},
		"json, empty session": {`{"device_id":"d","session_id":""}`, ""},
		"json, number":        {`{"session_id":42}`, ""},
		"plain id":            {"u_1", ""},
		"no account part":     {"user_abc_session_123", ""},
		"not a user":          {"x_account__session_1", ""},
		"empty":               {"", ""},
		"too long":            {"user_a_account__session_" + strings.Repeat("s", 129), ""},
		"control":             {"user_a_account__session_a\nb", ""},
	} {
		t.Run(name, func(t *testing.T) {
			if got := claudeUserSession([]byte(claudeBody(c.user))); got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
	for _, body := range []string{
		`{"model":"m1","messages":[]}`,
		`{"metadata":{"user_id":{"session_id":"x"}}}`,
		`{"metadata":"x"}`,
		`{"metadata":{"user_id":"user_a_account__session_x"`,
		`not json`,
	} {
		if got := claudeUserSession([]byte(body)); got != "" {
			t.Errorf("%s: got %q", body, got)
		}
	}
}

// A Messages request naming its session only in metadata.user_id is
// recorded in that session, everywhere a session header's would be: the
// reply, the route, usage's session and native session. A header still
// wins, the vendor gets the body and headers as they came, and another
// protocol's body is not read for it.
func TestClaudeUserSessionThroughGateway(t *testing.T) {
	fresh(t)
	var mu sync.Mutex
	var seenHead []http.Header
	var seenBody []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		seenHead = append(seenHead, r.Header.Clone())
		seenBody = append(seenBody, string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"m1","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":1}}`)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "cc", Name: "CC", Key: "k", Models: []string{"m1"}, Anthropic: up.URL}); err != nil {
		t.Fatal(err)
	}
	s := New()
	handler := lanGuard(s.Handler())
	send := func(userID string, head map[string]string) (*httptest.ResponseRecorder, Route) {
		t.Helper()
		body := claudeBody(userID)
		body = strings.Replace(body, `"m1"`, `"cc/m1"`, 1)
		req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:5000"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "claude-cli/1.0.100 (external, cli)")
		req.Header.Set("Authorization", "Bearer "+TokenFor("claude"))
		for k, v := range head {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
		rows := s.Trace(context.Background(), 0, 0).Routes
		return rec, rows[len(rows)-1]
	}

	for _, c := range []struct{ name, user, want string }{
		{"json", claudeJSONUserID, "790b2fef-7571-49e7-8619-e5bf3806b7ca"},
		{"legacy", claudeLegacyUserID, "3e2d1c0b-9a8f-4e7d-a6c5-b4a392817f60"},
	} {
		rec, route := send(c.user, nil)
		if got := rec.Header().Get(SessionHeader); got != c.want {
			t.Errorf("%s: reply session %q, want %q", c.name, got, c.want)
		}
		if route.Session != c.want {
			t.Errorf("%s: route session %q, want %q", c.name, route.Session, c.want)
		}
		mu.Lock()
		head, body := seenHead[len(seenHead)-1], seenBody[len(seenBody)-1]
		mu.Unlock()
		if head.Get(claudeSessionHeader) != "" || head.Get("X-Claude-Code-Session-Id") != "" {
			t.Errorf("%s: a session header went upstream: %v", c.name, head)
		}
		md, _ := json.Marshal(c.user)
		if !strings.Contains(body, `"user_id":`+string(md)) {
			t.Errorf("%s: metadata changed upstream: %s", c.name, body)
		}
	}
	found := map[string]bool{}
	for _, r := range usage.Load(time.Time{}) {
		if r.Agent == "claude" {
			if r.NativeSession != r.Session {
				t.Errorf("usage native session %q, session %q", r.NativeSession, r.Session)
			}
			found[r.Session] = true
		}
	}
	if !found["790b2fef-7571-49e7-8619-e5bf3806b7ca"] || !found["3e2d1c0b-9a8f-4e7d-a6c5-b4a392817f60"] {
		t.Errorf("usage sessions %v", found)
	}

	// Claude Code's header names the session: it wins over the body's
	rec, route := send(claudeJSONUserID, map[string]string{"X-Claude-Code-Session-Id": "header-ses"})
	if rec.Header().Get(SessionHeader) != "header-ses" || route.Session != "header-ses" {
		t.Errorf("header lost to the body: reply %q route %q", rec.Header().Get(SessionHeader), route.Session)
	}
	// magpie's override still overrides the body's session
	rec, route = send(claudeJSONUserID, map[string]string{SessionHeader: "override"})
	if rec.Header().Get(SessionHeader) != "override" || route.Session != "override" {
		t.Errorf("override lost: reply %q route %q", rec.Header().Get(SessionHeader), route.Session)
	}
	// a caller can't name magpie's header for itself past an agent's
	if got := sessionOf(http.Header{"X-Session-Id": {"a"}, "X-Magpie-Claude-Session": {"b"}}); got != "a" {
		t.Errorf("agent header lost to magpie's: %q", got)
	}
}

// Only a Messages body is read for it, and never when a header names a
// session already; the request r came as is left alone.
func TestClaudeBodySessionScope(t *testing.T) {
	body := []byte(claudeBody(claudeJSONUserID))
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	if got := claudeBodySession(r, provider.Chat, body); got.Header.Get(claudeSessionHeader) != "" {
		t.Error("a Chat body was read for Claude Code's session")
	}
	r = httptest.NewRequest("POST", "/v1/messages", nil)
	r.Header.Set("Session_id", "kept")
	if got := claudeBodySession(r, provider.Anthropic, body); got.Header.Get(claudeSessionHeader) != "" {
		t.Error("the body's session was set beside a header's")
	}
	r = httptest.NewRequest("POST", "/v1/messages", nil)
	r = r.WithContext(context.WithValue(r.Context(), callerCtx{}, caller{agent: "claude"}))
	got := claudeBodySession(r, provider.Anthropic, body)
	if got.Header.Get(claudeSessionHeader) != "790b2fef-7571-49e7-8619-e5bf3806b7ca" || r.Header.Get(claudeSessionHeader) != "" {
		t.Errorf("named %q, the original has %q", got.Header.Get(claudeSessionHeader), r.Header.Get(claudeSessionHeader))
	}
	if c := callerOf(got); c.native != [2]string{claudeSessionHeader, "790b2fef-7571-49e7-8619-e5bf3806b7ca"} {
		t.Errorf("caller native %v", c.native)
	}
	if c := callerOf(r); c.native[0] != "" {
		t.Errorf("the original caller changed: %v", c.native)
	}
}
