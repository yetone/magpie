package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// geminiBridge answers as an Anthropic endpoint that bridges to Gemini:
// every system block, a {role: "system"} message's too, goes into
// Gemini's systemInstruction, which holds text alone, and any other block
// there is refused in words that name no message (angin_Lv on X, two
// relays). status is the refusal's: 400, or a converter's 500.
type geminiBridge struct {
	status int
	mu     sync.Mutex
	bodies []string
}

func (v *geminiBridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	v.mu.Lock()
	v.bodies = append(v.bodies, string(b))
	v.mu.Unlock()
	refused := false
	for _, m := range gjson.GetBytes(b, "messages").Array() {
		if m.Get("role").String() != "system" {
			continue
		}
		for _, bl := range m.Get("content").Array() {
			if bl.Get("type").String() != "text" {
				refused = true
			}
		}
	}
	for _, bl := range gjson.GetBytes(b, "system").Array() {
		if bl.Get("type").String() != "text" {
			refused = true
		}
	}
	w.Header().Set("Content-Type", "application/json")
	if refused {
		w.WriteHeader(v.status)
		io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"GenAI systemInstruction can only represent text system blocks"}}`)
		return
	}
	if gjson.GetBytes(b, "stream").Bool() {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"m\",\"content\":[],\"usage\":{\"input_tokens\":1,\"output_tokens\":0}}}\n\n"+
			"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n"+
			"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"ok\"}}\n\n"+
			"event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n"+
			"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":1}}\n\n"+
			"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
		return
	}
	io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
}

func (v *geminiBridge) sent() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]string(nil), v.bodies...)
}

// angin_Lv on X: Claude Code's advisor turn (a {role: "system"} message of
// its instructions and a tool_addition naming advisor, messages[1] in
// claude-code-advisor-turn.json) to two relays that bridge Anthropic's
// Messages to Gemini was refused whole, "GenAI systemInstruction can only
// represent text system blocks". The refusal names no message, so nothing
// was learned and every turn failed. Now it is asked again at once without
// the deferred blocks, the advisor's instructions kept where they were,
// and the provider is sent none from then on; whether the bridge refuses
// with a 400 or a 500. A provider that takes them is sent them as written.
func TestGeminiBridgeTakesSystemTextOnly(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			fresh(t)
			bridge := &geminiBridge{status: status}
			bSrv := httptest.NewServer(bridge)
			t.Cleanup(bSrv.Close)
			takes := &geminiBridge{status: status}
			tSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				takes.mu.Lock()
				takes.bodies = append(takes.bodies, string(b))
				takes.mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
			}))
			t.Cleanup(tSrv.Close)
			for _, p := range []provider.Provider{
				{ID: "bridge", Name: "Bridge", Key: "k", Anthropic: bSrv.URL, Models: []string{"claude-opus-5-5", "claude-sonnet-5-5"}},
				{ID: "takes", Name: "Takes", Key: "k", Anthropic: tSrv.URL, Models: []string{"claude-opus-5-5", "claude-sonnet-5-5"}},
			} {
				if err := provider.Save(p); err != nil {
					t.Fatal(err)
				}
			}
			h := New().Handler()
			post := func(body string) {
				t.Helper()
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)))
				if rec.Code != 200 {
					t.Fatalf("status %d: %s", rec.Code, rec.Body)
				}
			}
			turn := advisorTurn("bridge/claude-sonnet-5-5", "bridge/claude-opus-5-5")
			if gjson.Get(turn, "messages.1.role").String() != "system" || gjson.Get(turn, "messages.1.content.1.type").String() != "tool_addition" ||
				gjson.Get(turn, "messages.1.content.1.tool.name").String() != "advisor" {
				t.Fatalf("not the reported shape: %s", gjson.Get(turn, "messages").Raw)
			}
			post(turn)
			sent := bridge.sent()
			if len(sent) != 2 || !strings.Contains(sent[0], `"tool_addition"`) {
				t.Fatalf("the bridge was asked %d times, want the tool_addition once and then without it: %q", len(sent), sent)
			}
			again := sent[1]
			if strings.Contains(again, `"tool_addition"`) {
				t.Fatalf("asked again with the tool_addition: %s", again)
			}
			sys := gjson.Get(again, `messages.#(role=="system")`)
			if !strings.Contains(sys.Raw, "# Advisor Tool") && !strings.Contains(sys.Raw, "advisor") {
				t.Errorf("the advisor's instructions were lost: %s", gjson.Get(again, "messages").Raw)
			}
			if gjson.Get(again, `system`).Raw != gjson.Get(sent[0], `system`).Raw {
				t.Errorf("the top-level system changed on the second try:\n%s\n%s", gjson.Get(sent[0], "system").Raw, gjson.Get(again, "system").Raw)
			}
			// learned: the next turn goes without them from the start
			post(turn)
			if sent = bridge.sent(); len(sent) != 3 || strings.Contains(sent[2], `"tool_addition"`) {
				t.Fatalf("after the refusal the bridge was sent %q", sent[2:])
			}
			// a provider that takes them keeps getting them
			post(advisorTurn("takes/claude-sonnet-5-5", "takes/claude-opus-5-5"))
			if got := takes.sent(); len(got) != 1 || !strings.Contains(got[0], `"tool_addition"`) {
				t.Fatalf("a provider that takes tool_addition was sent %q", got)
			}
		})
	}
}

// A 500 in other words is the upstream's own failure: passed on as it
// came, and nothing learned from it.
func TestServerErrorNotReadAsAShape(t *testing.T) {
	fresh(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(500)
		io.WriteString(w, `{"type":"error","error":{"type":"api_error","message":"messages.1: upstream failed"}}`)
	}))
	t.Cleanup(srv.Close)
	p := provider.Provider{ID: "bridge", Name: "Bridge", Key: "k", Anthropic: srv.URL, Models: []string{"claude-opus-5-5", "claude-sonnet-5-5"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	s := New()
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(advisorTurn("bridge/claude-sonnet-5-5", "bridge/claude-opus-5-5"))))
	if rec.Code < 500 || !strings.Contains(rec.Body.String(), "upstream failed") {
		t.Errorf("status %d: %s", rec.Code, rec.Body)
	}
	if !s.fits(p.ID, shapeDeferred, provider.Anthropic) || !s.fits(p.ID, shapeTurnSystem, provider.Anthropic) {
		t.Error("a shape learned from a 500 that names none")
	}
}

// Another block than a deferred one in a system message, refused in the
// same words, puts the system messages on top as their text alone.
func TestSystemTextOnlyOtherBlock(t *testing.T) {
	fresh(t)
	s := New()
	p := provider.Provider{ID: "bridge", Name: "Bridge", Key: "k", Anthropic: "http://127.0.0.1:1", Models: []string{"claude-sonnet-5-5"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"model":"claude-sonnet-5-5","max_tokens":8,"messages":[{"role":"user","content":"hi"},` +
		`{"role":"system","content":[{"type":"text","text":"t"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AA=="}}]},` +
		`{"role":"user","content":"ok?"}]}`)
	refusal := []byte(`{"error":{"message":"GenAI systemInstruction can only represent text system blocks"}}`)
	if !s.refuseShapes(p, refusal, body) {
		t.Fatal("not learned")
	}
	sent := s.withoutRefusedShapes(p, body)
	if gjson.GetBytes(sent, `messages.#(role=="system")`).Exists() || strings.Contains(string(sent), `"image"`) {
		t.Errorf("system messages not on top as text: %s", sent)
	}
	if !strings.Contains(gjson.GetBytes(sent, "system").Raw, `"t"`) {
		t.Errorf("the system message's text was lost: %s", sent)
	}
	// learned once: the same refusal again has nothing new to leave out
	if s.refuseShapes(p, refusal, body) {
		t.Error("learned twice")
	}
}

// The same turn rebuilt for the bridge (the advisor run by magpie, its
// model on another provider: read as sent, Claude Code's system message
// and tool_addition kept, #9906) is asked again the same way.
func TestGeminiBridgeAdvisorRunHere(t *testing.T) {
	fresh(t)
	bridge := &geminiBridge{status: http.StatusBadRequest}
	bSrv := httptest.NewServer(bridge)
	t.Cleanup(bSrv.Close)
	for _, p := range []provider.Provider{
		{ID: "bridge", Name: "Bridge", Key: "k", Anthropic: bSrv.URL, Models: []string{"claude-sonnet-5-5"}},
		{ID: "other", Name: "Other", Key: "k", Anthropic: bSrv.URL, Models: []string{"claude-opus-5-5"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(advisorTurn("bridge/claude-sonnet-5-5", "other/claude-opus-5-5"))))
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	sent := bridge.sent()
	if len(sent) != 2 || !strings.Contains(sent[0], `"tool_addition"`) || strings.Contains(sent[1], `"tool_addition"`) {
		t.Fatalf("the bridge was asked %d times, want the tool_addition once and then without it: %q", len(sent), sent)
	}
	if !gjson.Get(sent[1], `tools.#(name=="advisor")`).Exists() {
		t.Errorf("magpie's advisor tool was lost: %s", gjson.Get(sent[1], "tools").Raw)
	}
}
