package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// grokUpstream is a SuperGrok-like Responses upstream that can decrypt
// only what it sealed itself, in reasoning and in a compaction alike, and
// says so in the stream as xAI does.
type grokUpstream struct {
	mu  sync.Mutex
	got [][]string // the sealed content each request carried, by type
}

func (g *grokUpstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var q struct {
		Input []sealedItem `json:"input"`
	}
	json.Unmarshal(b, &q)
	var got []string
	foreign := false
	for _, it := range q.Input {
		if it.Enc != "" {
			got = append(got, it.Type+":"+it.Enc)
			foreign = foreign || it.Enc != "sealed-by-grok"
		}
	}
	g.mu.Lock()
	g.got = append(g.got, got)
	g.mu.Unlock()
	w.Header().Set("Content-Type", "text/event-stream")
	if foreign {
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r0","model":"grok-4"}}`,
			`data: {"type":"response.failed","response":{"id":"r0","error":{"code":"invalid_request_error","message":"`+xaiUndecryptable+`"}}}`))
		return
	}
	io.WriteString(w, sse(
		`data: {"type":"response.created","response":{"id":"r1","model":"grok-4"}}`,
		`data: {"type":"response.output_item.done","output_index":0,"item":{"type":"reasoning","id":"rs_g","summary":[],"encrypted_content":"sealed-by-grok"}}`,
		`data: {"type":"response.output_text.delta","delta":"from grok"}`,
		`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":7,"output_tokens":1}}}`))
}

func (g *grokUpstream) sent() [][]string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := g.got
	g.got = nil
	return out
}

// A Codex conversation OpenAI compacted, switched to a Grok model (waroy:
// Grok (SuperGrok): Could not decrypt the provided encrypted_content):
// the compaction OpenAI sealed stays in the input as well as its
// reasoning, and Grok can read neither. With the reasoning taken out it
// still refused the compaction, and that refusal went to Codex. Now the
// compaction goes too once it is still refused, and later turns leave out
// both up front while Grok's own reasoning goes along.
func TestForeignCompactionToGrok(t *testing.T) {
	fresh(t)
	refusedSeals.Lock()
	refusedSeals.m = map[string]sealsRefused{}
	refusedSeals.Unlock()
	g := &grokUpstream{}
	up := httptest.NewServer(g)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "grok1", Name: "Grok (SuperGrok)", Key: "k", Models: []string{"grok-4"}, Responses: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	s := New()
	user := func(text string) string {
		return `{"type":"message","role":"user","content":[{"type":"input_text","text":"` + text + `"}]}`
	}
	turn := func(items ...string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(`{"model":"grok1/grok-4","stream":true,"input":[`+strings.Join(items, ",")+`]}`))
		req.Header.Set("session_id", "thread-compacted")
		s.Handler().ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	compaction := `{"type":"compaction","id":"cmp_1","encrypted_content":"sealed-by-openai-compaction"}`
	reasoning := func(by string) string {
		return `{"type":"reasoning","id":"rs_` + by + `","summary":[],"encrypted_content":"sealed-by-` + by + `"}`
	}
	call := func(id string) string {
		return `{"type":"function_call","call_id":"` + id + `","name":"shell","arguments":"{}"},{"type":"function_call_output","call_id":"` + id + `","output":"ok"}`
	}

	history := []string{user("start"), compaction, user("go on"), reasoning("openai"), call("c1")}
	code, body := turn(history...)
	if code != 200 || !strings.Contains(body, "from grok") || strings.Contains(body, "decrypt") {
		t.Fatalf("after the switch: %d %s", code, body)
	}
	got := g.sent()
	if len(got) != 3 || len(got[0]) != 2 || strings.Join(got[1], ",") != "compaction:sealed-by-openai-compaction" || len(got[2]) != 0 {
		t.Fatalf("grok was sent %q", got)
	}

	// the next turn: neither of OpenAI's is sent to be refused again, Grok's
	// own reasoning goes along
	code, body = turn(append(history, reasoning("grok"), call("c2"))...)
	if code != 200 || !strings.Contains(body, "from grok") {
		t.Fatalf("next turn: %d %s", code, body)
	}
	if got := g.sent(); len(got) != 1 || strings.Join(got[0], ",") != "reasoning:sealed-by-grok" {
		t.Fatalf("grok was then sent %q", got)
	}
}

// The same with the compaction a context_compaction, the other kind Codex
// keeps a seal on (keepsSeal): withoutSeals leaves it, as a compaction,
// for withoutCompaction, which took only compaction and
// compaction_summary, so Grok refused the conversation to the end (#3934).
// Now it goes as a compaction does, and later turns leave it out up front.
func TestForeignContextCompactionToGrok(t *testing.T) {
	fresh(t)
	refusedSeals.Lock()
	refusedSeals.m = map[string]sealsRefused{}
	refusedSeals.Unlock()
	g := &grokUpstream{}
	up := httptest.NewServer(g)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "grok1", Name: "Grok (SuperGrok)", Key: "k", Models: []string{"grok-4"}, Responses: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	s := New()
	user := func(text string) string {
		return `{"type":"message","role":"user","content":[{"type":"input_text","text":"` + text + `"}]}`
	}
	turn := func(items ...string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(`{"model":"grok1/grok-4","stream":true,"input":[`+strings.Join(items, ",")+`]}`))
		req.Header.Set("session_id", "thread-context-compacted")
		s.Handler().ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	compaction := `{"type":"context_compaction","id":"cc_1","encrypted_content":"sealed-by-openai-compaction"}`
	reasoning := func(by string) string {
		return `{"type":"reasoning","id":"rs_` + by + `","summary":[],"encrypted_content":"sealed-by-` + by + `"}`
	}
	call := func(id string) string {
		return `{"type":"function_call","call_id":"` + id + `","name":"shell","arguments":"{}"},{"type":"function_call_output","call_id":"` + id + `","output":"ok"}`
	}

	history := []string{user("start"), compaction, user("go on"), reasoning("openai"), call("c1")}
	code, body := turn(history...)
	if code != 200 || !strings.Contains(body, "from grok") || strings.Contains(body, "decrypt") {
		t.Fatalf("after the switch: %d %s", code, body)
	}
	got := g.sent()
	if len(got) != 3 || len(got[0]) != 2 || strings.Join(got[1], ",") != "context_compaction:sealed-by-openai-compaction" || len(got[2]) != 0 {
		t.Fatalf("grok was sent %q", got)
	}

	code, body = turn(append(history, reasoning("grok"), call("c2"))...)
	if code != 200 || !strings.Contains(body, "from grok") {
		t.Fatalf("next turn: %d %s", code, body)
	}
	if got := g.sent(); len(got) != 1 || strings.Join(got[0], ",") != "reasoning:sealed-by-grok" {
		t.Fatalf("grok was then sent %q", got)
	}
}

// A Codex conversation holding a context_compaction one ChatGPT account
// sealed moves to another as the first is used up: the second is asked
// without the first's reasoning and copies, refuses the compaction still,
// and is asked once more without it. Its next turn goes so up front.
// Before, the compaction was never taken out and every try was refused
// (#3934).
func TestForeignContextCompactionMovesToAnotherAccount(t *testing.T) {
	for _, on := range codexAccountRoutes {
		for _, refusal := range sealRefusals {
			t.Run(on.name+", refused "+refusal.name, func(t *testing.T) {
				codexSignedIn(t, "spare@example.com")
				if err := provider.SetRouting("codex", provider.Ordered); err != nil {
					t.Fatal(err)
				}
				up := &accountSealer{stream: refusal.stream}
				up.on(t)
				if on.model == "group/g" {
					refusalGroup(t, "codex/gpt-5.5")
				}
				s := New()
				compaction := `{"type":"context_compaction","id":"cc_1","encrypted_content":"gAAAA-acct-1-x1"}`
				turn := []string{codexUser("上海天气怎么样"), compaction, replayedTurn("acct-1", "1"), codexUser("明天呢")}
				if code, body := askThread(s, on.path, on.model, "acct-1", turn...); code != 200 || !strings.Contains(body, "from acct-1") {
					t.Fatalf("first: %d %s", code, body)
				}
				up.took()

				up.setOut("acct-1", codexSpent[0].refuse)
				code, body := askThread(s, on.path, on.model, "acct-1", turn...)
				if code != 200 || !strings.Contains(body, "from acct-2") {
					t.Fatalf("moved on: %d %s", code, body)
				}
				sealed := "message user, context_compaction gAAAA-acct-1-x1, " + replayedHeld("acct-1", "1", true) + ", message user"
				kept := "message user, context_compaction gAAAA-acct-1-x1, " + replayedHeld("acct-1", "1", false) + ", message user"
				bare := "message user, " + replayedHeld("acct-1", "1", false) + ", message user"
				if got := up.took(); len(got) != 4 || got[0].acct != "acct-1" || got[1] != (sealedAsk{"acct-2", sealed}) ||
					got[2] != (sealedAsk{"acct-2", kept}) || got[3] != (sealedAsk{"acct-2", bare}) {
					t.Fatalf("asked %q", got)
				}

				turn = append(turn, replayedTurn("acct-2", "2"), codexUser("谢谢"))
				if code, body := askThread(s, on.path, on.model, "acct-1", turn...); code != 200 || !strings.Contains(body, "from acct-2") {
					t.Fatalf("next turn: %d %s", code, body)
				}
				if got := up.took(); len(got) != 1 || got[0] != (sealedAsk{"acct-2", bare + ", " + replayedHeld("acct-2", "2", true) + ", message user"}) {
					t.Fatalf("then asked %q", got)
				}
			})
		}
	}
}
