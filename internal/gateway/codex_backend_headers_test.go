package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

// backendSays is what the ChatGPT backend says on a reply besides the
// model: the usage counts the reasoning, and the turn may be held back
// for a safety check, with the faster model Codex may offer meanwhile.
var backendSays = http.Header{
	"X-Reasoning-Included":                  {"true"},
	"X-Codex-Safety-Buffering-Enabled":      {"true"},
	"X-Codex-Safety-Buffering-Faster-Model": {"gpt-5.4-mini"},
}

// Mashiro77777777 and Archivemylife on X: on Codex's own sign-in these
// went to Codex as the backend wrote them; on one of magpie's ChatGPT
// accounts they were dropped, so Codex counted the reasoning twice in
// its context use and never showed the safety hold. They go to Codex
// now, and to no other agent, which reads none of them.
func TestCodexPoolTurnToldWhatTheBackendSays(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	heardBackend(t, backendSays)
	s := New()
	rec := codexPoolTurn(t, s)
	if rec.Header().Get("X-Magpie-Provider") != "codex" {
		t.Fatalf("not served on magpie's account: %v", rec.Header())
	}
	for k, vs := range backendSays {
		if got := rec.Header().Get(k); got != vs[0] {
			t.Errorf("Codex told %s %q, want the backend's %q", k, got, vs[0])
		}
	}
	other := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"codex/gpt-5.5","stream":true,"input":[`+userPing+`]}`))
	req.Header.Set("User-Agent", "opencode/1.0")
	s.Handler().ServeHTTP(other, req)
	if other.Code != 200 {
		t.Fatalf("%d %s", other.Code, other.Body.String())
	}
	for k := range backendSays {
		if got := other.Header().Get(k); got != "" {
			t.Errorf("another agent told %s %q", k, got)
		}
	}
}

// Over its socket Codex reads x-reasoning-included on the upgrade's reply
// alone. A thread whose turns ran on magpie's ChatGPT account, whose
// backend said it, is told it on the thread's next upgrade, as a relay's
// model that says it is; the socket that said otherwise ends after the
// turn that heard it, for Codex to open one that says it as it is.
func TestCodexPoolReasoningIncludedOnSocketUpgrade(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	heardBackend(t, http.Header{"X-Reasoning-Included": {"true"}})
	_, ts := sockServer(t)
	h := http.Header{
		"Authorization": {"Bearer chatgpt-token"}, "Chatgpt-Account-Id": {"acct-1"},
		"User-Agent": {"codex_cli_rs/0.179.0"}, "Originator": {"codex_cli_rs"},
		"Openai-Beta": {"responses_websockets=2026-02-06"}, "Thread-Id": {"thread-p"}, "X-Client-Request-Id": {"thread-p"}}
	turn := `{"type":"response.create","model":"gpt-5.5","stream":true,"store":false,"input":[` + userPing + `]}`
	c, resp, err := dialSock(t, ts, CodexPath+"/responses", h)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Header.Get("X-Reasoning-Included") != "" {
		t.Fatal("a new thread's upgrade said x-reasoning-included")
	}
	if got := c.turn(turn); last(got).Get("type").String() != "response.completed" {
		t.Fatalf("%v", got)
	}
	closedAfterTurn(t, c, "the socket stayed open with its upgrade's word wrong")
	c, resp, err = dialSock(t, ts, CodexPath+"/responses", h)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Header.Get("X-Reasoning-Included") == "" {
		t.Fatal("the thread's next upgrade didn't say what the backend said")
	}
	if got := c.turn(turn); last(got).Get("type").String() != "response.completed" {
		t.Fatalf("%v", got)
	}
	if got := c.turn(turn); last(got).Get("type").String() != "response.completed" {
		t.Fatalf("a socket whose upgrade said it as it is didn't go on: %v", got)
	}
}

// Over its socket Codex reads the safety buffering pair off any event's
// headers: a turn on magpie's ChatGPT account says them in its
// response.metadata frame, as the HTTP route says them in its headers.
func TestCodexPoolSafetyBufferingOnSocket(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	heardBackend(t, backendSays)
	_, ts := sockServer(t)
	h := http.Header{
		"Authorization": {"Bearer chatgpt-token"}, "Chatgpt-Account-Id": {"acct-1"},
		"User-Agent": {"codex_cli_rs/0.179.0"}, "Originator": {"codex_cli_rs"},
		"Openai-Beta": {"responses_websockets=2026-02-06"}, "Thread-Id": {"thread-b"}, "X-Client-Request-Id": {"thread-b"}}
	c, _, err := dialSock(t, ts, CodexPath+"/responses", h)
	if err != nil {
		t.Fatal(err)
	}
	got := c.turn(`{"type":"response.create","model":"gpt-5.5","stream":true,"store":false,"input":[` + userPing + `]}`)
	said := map[string]string{}
	for _, f := range got {
		if f.Get("type").String() == "response.metadata" {
			f.Get("headers").ForEach(func(k, v gjson.Result) bool {
				said[strings.ToLower(k.String())] = v.String()
				return true
			})
		}
	}
	for _, k := range []string{"X-Codex-Safety-Buffering-Enabled", "X-Codex-Safety-Buffering-Faster-Model"} {
		if got, want := said[strings.ToLower(k)], backendSays.Get(k); got != want {
			t.Errorf("response.metadata said %s %q, want the backend's %q (frames %v)", k, got, want, said)
		}
	}
}
