package gateway

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// badGateway stands in for the ChatGPT backend: it answers the next fails
// subagent requests (collab_spawn) acct-1 is sent with a 502 gateway
// page, every other request with a reply naming the account, a cache read
// with it.
type badGateway struct {
	mu    sync.Mutex
	fails int
	asked []string // account, as each request came
}

func (b *badGateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.Copy(io.Discard, r.Body)
	acct := r.Header.Get("chatgpt-account-id")
	b.mu.Lock()
	b.asked = append(b.asked, acct)
	fail := b.fails > 0 && acct == "acct-1" && r.Header.Get("x-openai-subagent") == "collab_spawn"
	if fail {
		b.fails--
	}
	b.mu.Unlock()
	if fail {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusBadGateway)
		io.WriteString(w, "<html><body><h1>502 Bad Gateway</h1></body></html>")
		return
	}
	io.WriteString(w, sse(
		`data: {"type":"response.created","response":{"id":"r1","model":"gpt-5.5"}}`,
		fmt.Sprintf(`data: {"type":"response.output_text.delta","delta":"from %s"}`, acct),
		`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":60000,"input_tokens_details":{"cached_tokens":50000},"output_tokens":10}}}`))
}

func (b *badGateway) failNext(n int) {
	b.mu.Lock()
	b.fails = n
	b.mu.Unlock()
}

func (b *badGateway) take() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.asked
	b.asked = nil
	return out
}

// codexAgentTurn sends a turn of Codex's thread session on its own model,
// a subagent's (collab_spawn, its lead parent) when parent is set.
func codexAgentTurn(s *Server, session, parent, input string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	body := `{"model":"gpt-5.5","stream":true,"input":[` + input + `]}`
	req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer chatgpt-token")
	req.Header.Set("chatgpt-account-id", "acct-1")
	req.Header.Set("session_id", session)
	if parent != "" {
		req.Header.Set("x-openai-subagent", "collab_spawn")
		req.Header.Set("x-codex-parent-thread-id", parent)
	}
	s.Handler().ServeHTTP(rec, req)
	return rec
}

// NiroD721 on X (v0.1.5222, Linux): Codex with two ChatGPT accounts and
// accounts at once 1, so the second is a reserve. A subagent's request
// (collab_spawn) on the first was answered 502 once and went on to the
// reserve, which is right for that request; but afterwards the subagents
// stayed on the reserve (affinity "reserve") and spent its allowance. A
// reserve keeps no conversation: once the first is back, the subagent's
// next turn, a new subagent and the lead all go to the first.
func TestReserveKeepsNoSubagentAfterOneBadGateway(t *testing.T) {
	s, b, turn := reserveBehind(t)
	turn("lead", "lead-1", "", leadAsk, "acct-1")
	// the first answers 502: the reserve takes the request
	b.failNext(1)
	turn("subagent, the first failing", "worker-1", "lead-1", workerTask, "acct-2")
	if r := lastRoute(s); len(r.Tries) == 0 || r.Tries[0].Rest == nil || r.Tries[0].Rest.By != "once" {
		t.Fatalf("the first's 502: tries %+v, want it counted and not rested (once)", r.Tries)
	}
	turn("the subagent's next turn", "worker-1", "lead-1", workerTask+replyOf("acct-2"), "acct-1")
	turn("a new subagent", "worker-2", "lead-1", workerTask, "acct-1")
	turn("the lead's next turn", "lead-1", "", leadAsk+replyOf("acct-1"), "acct-1")
	turn("the subagent's turn after", "worker-1", "lead-1", workerTask+replyOf("acct-2")+replyOf("acct-1"), "acct-1")
}

// A second 502 in a row is no longer once: the first rests, a minute, and
// the reserve takes its seat meanwhile. The lead, which the first
// answered, goes to the reserve then, and its affinity reads "resting",
// its own account's, not "reserve", which read as the reserve keeping it.
func TestReserveTakesTheSeatOfAFirstFailingAgain(t *testing.T) {
	s, b, turn := reserveBehind(t)
	turn("lead", "lead-1", "", leadAsk, "acct-1")
	b.failNext(2)
	turn("a subagent, the first failing once", "worker-1", "lead-1", workerTask, "acct-2")
	turn("a second subagent, the first failing again", "worker-2", "lead-1", workerTask, "acct-2")
	r := lastRoute(s)
	if len(r.Tries) == 0 || r.Tries[0].Rest == nil || r.Tries[0].Rest.By != "backoff" || r.Tries[0].Rest.Failures != 2 || r.Tries[0].Rest.Until.Sub(r.Time) > time.Minute+5*time.Second {
		t.Fatalf("the first's second 502 in a row: tries %+v, want it rested a minute (backoff, 2 failures)", r.Tries)
	}
	turn("the lead's next turn, the first resting", "lead-1", "", leadAsk+replyOf("acct-1"), "acct-2")
	if a := lastRoute(s).Affinity; a == nil || a.Why != "resting" {
		t.Fatalf("the lead's affinity %+v, want resting: its account rests", a)
	}
}

const workerTask = `{"type":"message","role":"user","content":[{"type":"input_text","text":"look into the tests"}]}`

// replyOf is acct's reply to the turn before, and the user's next.
func replyOf(acct string) string {
	return `,{"type":"message","role":"assistant","content":[{"type":"output_text","text":"from ` + acct + `"}]},{"type":"message","role":"user","content":[{"type":"input_text","text":"go on"}]}`
}

// reserveBehind is Codex signed in to acct-1, with acct-2 its reserve
// (accounts at once 1), on the backend b, and turn: a turn sent, which
// acct want must answer.
func reserveBehind(t *testing.T) (*Server, *badGateway, func(what, session, parent, input, want string)) {
	t.Helper()
	codexSignedIn(t, "spare@example.com")
	b := &badGateway{}
	up := httptest.NewServer(b)
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	one := 1
	if err := provider.SetAtOnce("codex", &one); err != nil {
		t.Fatal(err)
	}
	s := New()
	return s, b, func(what, session, parent, input, want string) {
		t.Helper()
		rec := codexAgentTurn(s, session, parent, input)
		asked := b.take()
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "from "+want) {
			var why string
			if a := lastRoute(s).Affinity; a != nil {
				why = a.Why
			}
			t.Fatalf("%s: %d, accounts asked %v, affinity %q; want answered by %s: %s", what, rec.Code, asked, why, want, rec.Body.String())
		}
	}
}
