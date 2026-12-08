package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// thinkingAPI is Command Code's Anthropic endpoint over a top-level thinking
// field it doesn't read: every such request is "Invalid input at thinking".
// What it turns away is the display value, or the whole field.
type thinkingAPI struct {
	mu     sync.Mutex
	bodies []map[string]any
	whole  bool // the field itself is refused, not just a display
}

func (v *thinkingAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var m map[string]any
	json.Unmarshal(b, &m)
	v.mu.Lock()
	v.bodies = append(v.bodies, m)
	v.mu.Unlock()
	th, _ := m["thinking"].(map[string]any)
	bad := th != nil && v.whole
	if d, ok := th["display"]; ok && d != "summarized" && d != "omitted" {
		bad = true
	}
	if bad {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"Invalid input at thinking"}}`)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"claude-sonnet-5-5","content":[{"type":"text","text":"OK."}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":2}}`)
}

func (v *thinkingAPI) all() []map[string]any {
	v.mu.Lock()
	defer v.mu.Unlock()
	return slices.Clone(v.bodies)
}

func thinkingGateway(t *testing.T, whole bool) (*thinkingAPI, func(string) (int, string)) {
	t.Helper()
	fresh(t)
	up := &thinkingAPI{whole: whole}
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "commandcode", Name: "Command Code", Key: "k", Anthropic: srv.URL,
		Models: []string{"claude-sonnet-5-5"}}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler() // one gateway, which learns
	return up, func(body string) (int, string) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}
}

func ccThinkingOf(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	th, _ := m["thinking"].(map[string]any)
	return th
}

// Command Code's Anthropic endpoint answers Claude Code's
// thinking.display "updates" with 400 "Invalid input at thinking", naming
// no field. magpie reads it as the display, asked once without it, and
// sends no display there from then on.
func TestCommandCodeThinkingDisplayRefusedGoesWithout(t *testing.T) {
	up, post := thinkingGateway(t, false)
	body := `{"model":"commandcode/claude-sonnet-5-5","max_tokens":32,` +
		`"thinking":{"type":"adaptive","display":"updates"},` +
		`"messages":[{"role":"user","content":"Say OK."}]}`
	if code, out := post(body); code != 200 {
		t.Fatalf("status %d: %s", code, out)
	}
	sent := up.all()
	if len(sent) != 2 {
		t.Fatalf("Command Code asked %d times, want once more without the display", len(sent))
	}
	if d := ccThinkingOf(t, sent[0])["display"]; d != "updates" {
		t.Errorf("first ask's display = %v, want updates", d)
	}
	if th := ccThinkingOf(t, sent[1]); th["type"] != "adaptive" || th["display"] != nil {
		t.Errorf("second ask's thinking = %v, want adaptive with no display", th)
	}

	// learned: the next turn goes without a display the first time
	if code, out := post(body); code != 200 {
		t.Fatalf("status %d: %s", code, out)
	}
	if sent = up.all(); len(sent) != 3 || ccThinkingOf(t, sent[2])["display"] != nil {
		t.Fatalf("Command Code asked %d times in all, want once more with no display: %v", len(sent), ccThinkingOf(t, sent[len(sent)-1]))
	}
}

func TestCommandCodeThinkingRefusalNamesOnlyTheWholeField(t *testing.T) {
	body := []byte(`{"model":"claude-sonnet-5-5","thinking":{"type":"adaptive","display":"updates"},"messages":[{"role":"user","content":"hi"}]}`)
	p := provider.Provider{ID: "commandcode"}
	for _, message := range []string{
		"Invalid input at thinking.display",
		"Invalid input at thinking.budget_tokens",
		"Invalid input at thinking[0]",
		"Invalid input at thinking_extra",
	} {
		s := New()
		if s.refuseShapes(p, []byte(message), body) {
			t.Errorf("nested or unrelated refusal %q learned as a whole-field refusal", message)
		}
	}
}

// The field itself turned away, with no display to leave out: magpie asks
// again without the thinking field, and sends none there from then on.
func TestCommandCodeThinkingFieldRefusedGoesWithout(t *testing.T) {
	up, post := thinkingGateway(t, true)
	body := `{"model":"commandcode/claude-sonnet-5-5","max_tokens":32,` +
		`"thinking":{"type":"enabled","budget_tokens":1024},` +
		`"messages":[{"role":"user","content":"Say OK."}]}`
	if code, out := post(body); code != 200 {
		t.Fatalf("status %d: %s", code, out)
	}
	sent := up.all()
	if len(sent) != 2 {
		t.Fatalf("Command Code asked %d times, want once more without thinking", len(sent))
	}
	if _, ok := sent[1]["thinking"]; ok {
		t.Errorf("second ask still has thinking: %v", sent[1]["thinking"])
	}
	if code, out := post(body); code != 200 {
		t.Fatalf("status %d: %s", code, out)
	}
	if sent = up.all(); len(sent) != 3 {
		t.Fatalf("Command Code asked %d times in all, want once more", len(sent))
	}
	if _, ok := sent[2]["thinking"]; ok {
		t.Errorf("the next turn still has thinking: %v", sent[2]["thinking"])
	}
}

// commandCodeClaude is Command Code's Anthropic endpoint as a Claude Code
// turn with an effort and a thinking display meets it: the system message
// inside messages is refused first, and once that is gone the thinking
// display it doesn't know is refused next.
type commandCodeClaude struct {
	mu     sync.Mutex
	bodies []map[string]any
}

func (v *commandCodeClaude) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var m map[string]any
	json.Unmarshal(b, &m)
	v.mu.Lock()
	v.bodies = append(v.bodies, m)
	v.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	msgs, _ := m["messages"].([]any)
	for i, x := range msgs {
		if role := x.(map[string]any)["role"]; role != "user" && role != "assistant" {
			w.WriteHeader(400)
			fmt.Fprintf(w, `{"type":"error","error":{"type":"invalid_request_error","message":"Invalid discriminator value. Expected 'user' | 'assistant' at messages.%d.role"}}`, i)
			return
		}
	}
	if th, _ := m["thinking"].(map[string]any); th != nil {
		if d, _ := th["display"].(string); d != "" && d != "summarized" && d != "omitted" {
			w.WriteHeader(400)
			io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"Invalid input at thinking"}}`)
			return
		}
	}
	io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"claude-sonnet-5-5","content":[{"type":"text","text":"OK."}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":2}}`)
}

func (v *commandCodeClaude) all() []map[string]any {
	v.mu.Lock()
	defer v.mu.Unlock()
	return slices.Clone(v.bodies)
}

func ccRoles(m map[string]any) string {
	var rs []string
	for _, x := range m["messages"].([]any) {
		rs = append(rs, x.(map[string]any)["role"].(string))
	}
	return strings.Join(rs, ",")
}

// #1407 fixed the system message's 400; Claude Code's own turn carries a
// thinking display too, and Command Code's Claude route refuses that next
// with "Invalid input at thinking". One turn then took two retries: the
// system message out, then the display, and answered. Both are learned,
// so the next turn goes as Command Code takes it the first time.
func TestCommandCodeSystemThenThinkingRefusedEndsFixed(t *testing.T) {
	fresh(t)
	up := &commandCodeClaude{}
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "commandcode", Name: "Command Code", Key: "k", Anthropic: srv.URL,
		Models: []string{"claude-sonnet-5-5"}}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	post := func(body string) (int, string) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}
	body := `{"model":"commandcode/claude-sonnet-5-5","max_tokens":32,` +
		`"thinking":{"type":"adaptive","display":"updates"},` +
		`"messages":[{"role":"user","content":"Say OK."},` +
		`{"role":"system","content":"Use concise answers."},` +
		`{"role":"user","content":"Reply OK."}]}`
	if code, out := post(body); code != 200 {
		t.Fatalf("status %d: %s", code, out)
	}
	sent := up.all()
	if len(sent) != 3 {
		t.Fatalf("Command Code asked %d times, want the role, then the display, then taken", len(sent))
	}
	if ccRoles(sent[1]) != "user,user" || ccRoles(sent[2]) != "user,user" {
		t.Errorf("roles went as %s, then %s", ccRoles(sent[1]), ccRoles(sent[2]))
	}
	if d := ccThinkingOf(t, sent[2])["display"]; d != nil {
		t.Errorf("the taken ask still has display %v", d)
	}
	// learned: one ask, no system message and no display
	if code, out := post(body); code != 200 {
		t.Fatalf("status %d: %s", code, out)
	}
	if sent = up.all(); len(sent) != 4 {
		t.Fatalf("Command Code asked %d times in all, want once more", len(sent))
	}
	if ccRoles(sent[3]) != "user,user" || ccThinkingOf(t, sent[3])["display"] != nil {
		t.Errorf("the next turn went as %v with thinking %v", sent[3]["messages"], sent[3]["thinking"])
	}
}
