package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
)

// quentin_hsu on X: Routing named OpenCode's requests by their session's
// title and Dim's (arcships/dim) not at all. Dim sends no session id, and
// before the user's words it sends its runtime's <dim-state> messages as
// the user's, the same in every session of a folder and day. The requests
// here are the ones real dim 0.1.0-alpha.30 sent to a local endpoint, one
// session on chat-completions and one on Responses (the system prompt cut
// to its first line, the tools left out, the home folder renamed): each
// is keyed by the first prompt typed in it, as Dim keeps it.
var dimRequests = map[string]string{
	"dim_chat.json":      "Please fix the flaky login test",
	"dim_responses.json": "修一下 \"login\" 测试\nsecond line\ttab",
}

func dimRequest(t *testing.T, name string) (ua string, body []byte) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var captured struct {
		UserAgent string          `json:"user_agent"`
		Body      json.RawMessage `json:"body"`
	}
	if err := json.Unmarshal(b, &captured); err != nil {
		t.Fatal(err)
	}
	return captured.UserAgent, captured.Body
}

func TestDimRequestsAreKeyedByTheirFirstPrompt(t *testing.T) {
	for name, prompt := range dimRequests {
		ua, body := dimRequest(t, name)
		h := http.Header{"User-Agent": {ua}}
		want := sessions.DimConv(prompt)
		if got := convOf(h, "dim", body, body); got != want {
			t.Errorf("%s: conv %q, want %q (the first prompt's)", name, got, want)
		}
		// another agent's request with the same body is keyed as before
		if got, was := convOf(h, "opencode", body, body), conversationID(h, body); got != was {
			t.Errorf("%s: another agent's conv %q, want %q", name, got, was)
		}
		// a session id the request names comes first
		h.Set(SessionHeader, "s1")
		if got := convOf(h, "dim", body, body); got != "" {
			t.Errorf("%s: a request naming its session got conv %q", name, got)
		}
	}
}

// Dim's runtime state is no words of the user's: the opening that keeps
// an account (conversationID) and the prompt's first words reach the
// prompt typed, so two Dim sessions of one folder are two conversations.
func TestDimStateIsNotTheUsersWords(t *testing.T) {
	for _, s := range []string{
		`<dim-state source="dim/environment/clients">No client connection is attached.</dim-state>`,
		"<dim-state source=\"dim/environment/date\">2026-12-01</dim-state>",
		"<dim-state source=\"dim/skills/list\">\n- plugin-authoring: Write a TypeScript Dim plugin\n</dim-state>",
	} {
		if got := userWords(s); got != "" {
			t.Errorf("userWords(%q) = %q", s, got)
		}
	}
	// a user who types a tag of their own is still heard
	if got := userWords("<dimension> is wrong"); got == "" {
		t.Error("userWords left out a prompt that begins <dim…")
	}
	_, body := dimRequest(t, "dim_chat.json")
	other := bytes.Replace(body, []byte("Please fix the flaky login test"), []byte("Add a dark mode"), 1)
	if bytes.Equal(body, other) {
		t.Fatal("the prompt is not in the fixture")
	}
	if a, b := conversationID(http.Header{}, body), conversationID(http.Header{}, other); a == b {
		t.Errorf("two Dim sessions with different prompts share conversation %s", a)
	}
}

// The same requests sent through the gateway are traced under those ids:
// the route is Dim's (call.Agent), and its key is read from the body Dim
// sent (plain), not one rewritten on the way.
func TestDimRoutesCarryTheirFirstPrompt(t *testing.T) {
	fresh(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/responses") {
			io.WriteString(w, `{"id":"resp_1","object":"response","status":"completed","model":"m1","output":[{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"ok","annotations":[]}]}],"usage":{"input_tokens":9,"output_tokens":1,"total_tokens":10}}`)
			return
		}
		io.WriteString(w, `{"id":"c1","object":"chat.completion","model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":9,"completion_tokens":1}}`)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "FAKE", Key: "k", Models: []string{"m1"}, Chat: up.URL + "/v1", Responses: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	s := New()
	for name, prompt := range dimRequests {
		ua, body := dimRequest(t, name)
		// only the model is changed, to one this gateway has, and the
		// stream turned off
		var m map[string]any
		if err := json.Unmarshal(body, &m); err != nil {
			t.Fatal(err)
		}
		m["model"], m["stream"] = "fake/m1", false
		body, _ = json.Marshal(m)
		path := "/v1/chat/completions"
		if name == "dim_responses.json" {
			path = "/v1/responses"
		}
		r := httptest.NewRequest("POST", path, bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("User-Agent", ua)
		// package agent names Dim by its User-Agent, which this package's
		// tests don't register: its token says the same
		r.Header.Set("Authorization", "Bearer "+TokenFor("dim"))
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body)
		}
		var last Route
		for _, x := range s.Trace(context.Background(), 0, 0).Routes {
			if x.ID > last.ID {
				last = x
			}
		}
		if want := sessions.DimConv(prompt); last.Agent != "dim" || last.Session != "" || last.Conv != want {
			t.Errorf("%s: route agent %q session %q conv %q, want dim, none, %q", name, last.Agent, last.Session, last.Conv, want)
		}
	}
}
