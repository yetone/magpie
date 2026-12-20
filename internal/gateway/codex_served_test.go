package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// servedBackend stands in for the ChatGPT backend, which names the model
// that ran each turn in its openai-model header: ran(sent) for a turn
// sent on model sent.
func servedBackend(t *testing.T, ran func(sent string) string) {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if !strings.HasSuffix(r.URL.Path, "/responses") {
			w.WriteHeader(404)
			return
		}
		if m := ran(modelOf(b)); m != "" {
			w.Header().Set("OpenAI-Model", m)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1","model":"`+modelOf(b)+`"}}`,
			`data: {"type":"response.output_text.delta","delta":"pong"}`,
			`data: {"type":"response.completed","response":{"id":"r1","model":"`+modelOf(b)+`","usage":{"input_tokens":7,"output_tokens":1}}}`))
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
}

// codexTurnAs is a Codex turn on model, as Codex sends it, and its reply.
func codexTurnAs(t *testing.T, s *Server, model string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(`{"model":"`+model+`","stream":true,"input":[`+userPing+`]}`))
	req.Header.Set("Authorization", "Bearer chatgpt-token")
	req.Header.Set("chatgpt-account-id", "acct-1")
	req.Header.Set("User-Agent", "codex_cli_rs/0.179.0 (Mac OS 26.2.0; arm64) Apple_Terminal/455")
	req.Header.Set("originator", "codex_cli_rs")
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "pong") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	return rec
}

// ZiziBuilding and haoshen dong: the same ChatGPT plan through magpie
// answered like a lesser model, and nothing said so. A turn the backend
// moved to another model on one of magpie's ChatGPT accounts reached
// Codex without the backend's openai-model header, so Codex never told
// its user the turn was moved, as it does on its own sign-in. Codex is
// told now; a turn that ran as asked tells it nothing, and neither does
// another agent's request, which no such header is for.
func TestCodexToldOfATurnTheBackendMoved(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	moved := false
	servedBackend(t, func(sent string) string {
		if moved {
			return "gpt-5.2"
		}
		return sent
	})
	s := New()
	moved = true
	rec := codexTurnAs(t, s, "gpt-5.5")
	if rec.Header().Get("X-Magpie-Provider") != "codex" {
		t.Fatalf("not served on magpie's account: %v", rec.Header())
	}
	if got := rec.Header().Get("OpenAI-Model"); got != "gpt-5.2" {
		t.Fatalf("Codex told openai-model %q, want the backend's gpt-5.2: %v", got, rec.Header())
	}
	moved = false
	if got := codexTurnAs(t, s, "gpt-5.5").Header().Get("OpenAI-Model"); got != "" {
		t.Fatalf("a turn run as asked told openai-model %q", got)
	}
	moved = true
	other := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"codex/gpt-5.5","stream":true,"input":[`+userPing+`]}`))
	req.Header.Set("User-Agent", "opencode/1.0")
	s.Handler().ServeHTTP(other, req)
	if other.Code != 200 {
		t.Fatalf("%d %s", other.Code, other.Body.String())
	}
	if got := other.Header().Get("OpenAI-Model"); got != "" {
		t.Fatalf("another agent told openai-model %q", got)
	}
}

// On Codex's own sign-in the backend's header went to Codex as it came.
// A turn magpie put on another model (a subagent on its lead's) went on
// with the header naming the model magpie sent, and Codex, comparing it
// with the one it asked for, told its user the account was flagged for
// cyber activity and moved. Only a model the backend moved the turn to
// is said now.
func TestCodexNotToldOfAMoveOfMagpies(t *testing.T) {
	codexSignedIn(t)
	moved := false
	servedBackend(t, func(sent string) string {
		if moved {
			return "gpt-5.2"
		}
		return sent
	})
	if err := provider.SetCodexSubagentModel(provider.CodexSubagentLead); err != nil {
		t.Fatal(err)
	}
	s := New()
	if rec := codexSubTurn(s, "gpt-5.5", "lead-1", "", leadAsk); rec.Code != 200 {
		t.Fatalf("lead: %d %s", rec.Code, rec.Body.String())
	}
	rec := codexAsksIn(s, "worker-2", "gpt-6-astra", "collab_spawn", plainTask)
	if rec.Code != 200 {
		t.Fatalf("subagent: %d %s", rec.Code, rec.Body.String())
	}
	if r := lastRoute(s); r.Subagent == nil || r.Subagent.To != "gpt-5.5" {
		t.Fatalf("subagent not put on its lead's model: %+v", r.Subagent)
	}
	if got := rec.Header().Get("OpenAI-Model"); got != "" {
		t.Fatalf("a subagent magpie put on its lead's model told openai-model %q", got)
	}
	moved = true
	if got := codexTurnAs(t, s, "gpt-5.5").Header().Get("OpenAI-Model"); got != "gpt-5.2" {
		t.Fatalf("a turn the backend moved told openai-model %q, want gpt-5.2", got)
	}
}
