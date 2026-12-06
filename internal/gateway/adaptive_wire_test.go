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

// adaptiveVendor answers as Anthropic does for a model from 4.6 on: a 400
// for thinking.type=enabled, which claude-opus-5-5 no longer takes.
type adaptiveVendor struct {
	mu     sync.Mutex
	bodies []map[string]any
}

func (v *adaptiveVendor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var m map[string]any
	json.Unmarshal(b, &m)
	v.mu.Lock()
	v.bodies = append(v.bodies, m)
	v.mu.Unlock()
	th, _ := m["thinking"].(map[string]any)
	model, _ := m["model"].(string)
	if th["type"] == "enabled" && strings.Contains(model, "5-5") || strings.Contains(model, "5.5") && th["type"] == "enabled" {
		w.WriteHeader(400)
		io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"thinking.type.enabled is not supported for this model. Use thinking.type.adaptive and output_config.effort to control thinking behavior."}}`)
		return
	}
	if m["stream"] == true {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\""+model+"\",\"content\":[],\"usage\":{\"input_tokens\":1,\"output_tokens\":0}}}\n\n"+
			"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n"+
			"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"ok\"}}\n\n"+
			"event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n"+
			"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":1}}\n\n"+
			"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"`+model+`","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
}

func (v *adaptiveVendor) last() map[string]any {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.bodies[len(v.bodies)-1]
}

// Keenc on Discord: claude-opus-5-5 answers 400 to thinking.type=enabled,
// and magpie sent it so — relaying an agent's budget as it came, and
// building one for a model magpie knows by another name than the vendor's.
// Every request reaching an Anthropic endpoint for it asks adaptive
// thinking, with the effort in output_config; an older Claude keeps its
// budget, and "disabled" stays.
func TestAdaptiveOnlyModelsNeverGetABudget(t *testing.T) {
	fresh(t)
	up := &adaptiveVendor{}
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Anthropic: srv.URL,
		Models: []string{"claude-opus-5.5", "anthropic.claude-opus-5-5-20260901-v1:0", "opus", "claude-sonnet-4-5"}}); err != nil {
		t.Fatal(err)
	}
	// magpie's "opus" is the vendor's claude-opus-5-5[1m]
	if err := provider.SetUpstreamName("relay/opus", "claude-opus-5-5[1m]"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, path, body string
		thinking, effort string
	}{
		{"budget relayed", "/v1/messages",
			`{"model":"relay/claude-opus-5.5","max_tokens":32000,"thinking":{"type":"enabled","budget_tokens":10000},"messages":[{"role":"user","content":"hi"}]}`,
			`{"display":"summarized","type":"adaptive"}`, "medium"},
		{"budget relayed, Bedrock's spelling", "/v1/messages",
			`{"model":"relay/anthropic.claude-opus-5-5-20260901-v1:0","max_tokens":64000,"thinking":{"type":"enabled","budget_tokens":31999},"messages":[{"role":"user","content":"hi"}]}`,
			`{"display":"summarized","type":"adaptive"}`, "max"},
		{"effort kept beside a budget", "/v1/messages",
			`{"model":"relay/claude-opus-5.5","max_tokens":32000,"thinking":{"type":"enabled","budget_tokens":4000,"display":"summarized"},"output_config":{"effort":"high"},"messages":[{"role":"user","content":"hi"}]}`,
			`{"display":"summarized","type":"adaptive"}`, "high"},
		{"the client's own display kept", "/v1/messages",
			`{"model":"relay/claude-opus-5.5","max_tokens":32000,"thinking":{"type":"enabled","budget_tokens":10000,"display":"omitted"},"messages":[{"role":"user","content":"hi"}]}`,
			`{"display":"omitted","type":"adaptive"}`, "medium"},
		{"name mapped after", "/v1/messages",
			`{"model":"relay/opus","max_tokens":32000,"thinking":{"type":"enabled","budget_tokens":24000},"messages":[{"role":"user","content":"hi"}]}`,
			`{"display":"summarized","type":"adaptive"}`, "high"},
		{"chat's effort, name mapped after", "/v1/chat/completions",
			`{"model":"relay/opus","reasoning_effort":"low","messages":[{"role":"user","content":"hi"}]}`,
			`{"display":"summarized","type":"adaptive"}`, "low"},
		{"disabled stays on an older Claude", "/v1/messages",
			`{"model":"relay/claude-sonnet-4-5","max_tokens":100,"thinking":{"type":"disabled"},"messages":[{"role":"user","content":"hi"}]}`,
			`{"type":"disabled"}`, ""},
		// Opus 5.5 refuses disabled at every effort (#1454)
		{"disabled left out for Opus 5.5", "/v1/messages",
			`{"model":"relay/claude-opus-5.5","max_tokens":100,"thinking":{"type":"disabled"},"messages":[{"role":"user","content":"hi"}]}`,
			`null`, "low"},
		{"an older Claude keeps its budget", "/v1/messages",
			`{"model":"relay/claude-sonnet-4-5","max_tokens":32000,"thinking":{"type":"enabled","budget_tokens":10000},"messages":[{"role":"user","content":"hi"}]}`,
			`{"budget_tokens":10000,"type":"enabled"}`, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, body := post(t, c.path, c.body)
			if code != 200 {
				t.Fatalf("status %d: %s", code, body)
			}
			got := up.last()
			if th, _ := json.Marshal(got["thinking"]); string(th) != c.thinking {
				t.Errorf("thinking = %s, want %s", th, c.thinking)
			}
			oc, _ := got["output_config"].(map[string]any)
			if e, _ := oc["effort"].(string); e != c.effort {
				t.Errorf("output_config = %v, want effort %q", got["output_config"], c.effort)
			}
		})
	}
}

// xxapiRelay answers as elonnzhang's relay (Discord, his own xxAPI
// provider) in front of several channels: thinking "enabled" is turned
// away for an Opus in its own words, adaptive or none taken, and while needsEnabled is
// set, the channel a request without thinking reaches says thinking must
// be "enabled" (thinkingNeededRefusal), which a relay was seen to say of
// a Claude 5.5 (cybercaius's 天翼云, v0.1.1862). realWords answers
// "enabled" as Anthropic does instead.
type xxapiRelay struct {
	mu           sync.Mutex
	needsEnabled bool
	realWords    bool
	bodies       []map[string]any
}

func (v *xxapiRelay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var m map[string]any
	json.Unmarshal(b, &m)
	v.mu.Lock()
	v.bodies = append(v.bodies, m)
	needsEnabled, realWords := v.needsEnabled, v.realWords
	v.mu.Unlock()
	th, _ := m["thinking"].(map[string]any)
	model, _ := m["model"].(string)
	switch {
	case th["type"] == "enabled" && !strings.Contains(model, "opus"):
	case th["type"] == "enabled" && realWords:
		w.WriteHeader(400)
		io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"\"thinking.type.enabled\" is not supported for this model. Use \"thinking.type.adaptive\" and \"output_config.effort\" to control thinking behavior."},"request_id":"req_1"}`)
		return
	case th["type"] == "enabled":
		// the reporter's bytes, as magpie showed them after "xxAPI: "
		w.WriteHeader(400)
		io.WriteString(w, `{"error":{"message":"`+model+` requires adaptive thinking; omit thinking or use thinking.type=adaptive and output_config.effort","type":"invalid_request_error"}}`)
		return
	case th["type"] != "adaptive" && needsEnabled:
		w.WriteHeader(400)
		io.WriteString(w, `{"error":{"message":"{\"code\":\"400\",\"message\":\"thinking.type must be \\\"enabled\\\"\"}","type":"upstream_error"}}`)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"`+model+`","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
}

// calls is how many requests reached the relay since the last call, and
// the last one.
func (v *xxapiRelay) calls() (int, map[string]any) {
	v.mu.Lock()
	defer v.mu.Unlock()
	n := len(v.bodies)
	var last map[string]any
	if n > 0 {
		last = v.bodies[n-1]
	}
	v.bodies = nil
	return n, last
}

// elonnzhang on Discord: Claude Code's call to Opus 5.5 on his xxAPI relay
// failed "400 … claude-opus-5-5 requires adaptive thinking; omit thinking
// or use thinking.type=adaptive and output_config.effort". magpie sent
// thinking "enabled" with a budget to a model that takes it adaptively
// alone: once the relay had said thinking must be "enabled" for it, the
// model was given a budget from then on, and never made adaptive again.
// An upstream turning "enabled" away is asked again adaptive, and so from
// then on, whatever it said before and whatever the model's name.
func TestEnabledThinkingRefusedGoesAdaptive(t *testing.T) {
	fresh(t)
	up := &xxapiRelay{needsEnabled: true}
	vendor := httptest.NewServer(up)
	t.Cleanup(vendor.Close)
	if err := provider.Save(provider.Provider{ID: "xxapi", Name: "xxAPI", Key: "k", Anthropic: vendor.URL,
		Models: []string{"claude-opus-5-5", "opus-latest", "claude-sonnet-4-5"}}); err != nil {
		t.Fatal(err)
	}
	srv := New()
	send := func(body string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}
	thinking := func(m map[string]any) string {
		th, _ := json.Marshal(m["thinking"])
		return string(th)
	}
	effort := func(m map[string]any) string {
		oc, _ := m["output_config"].(map[string]any)
		e, _ := oc["effort"].(string)
		return e
	}
	const title = `{"model":"xxapi/claude-opus-5-5","max_tokens":200,"system":"You write short session titles.","messages":[{"role":"user","content":"hi"}]}`
	const turn = `{"model":"xxapi/claude-opus-5-5","max_tokens":32000,"thinking":{"type":"enabled","budget_tokens":10000},"messages":[{"role":"user","content":"hi"}]}`

	// a title, no thinking: "must be enabled", then "requires adaptive"
	// for the budget it was given, then adaptive
	if code, out := send(title); code != 200 {
		t.Fatalf("title: %d %s", code, out)
	}
	if n, last := up.calls(); n != 3 || thinking(last) != `{"display":"summarized","type":"adaptive"}` || effort(last) != "low" {
		t.Fatalf("title: %d calls, last thinking %s effort %q, want 3 and adaptive at low", n, thinking(last), effort(last))
	}
	// Claude Code's turn with a budget, and the next title: adaptive at
	// once, the budget as its effort
	if code, out := send(turn); code != 200 {
		t.Fatalf("turn: %d %s", code, out)
	}
	if n, last := up.calls(); n != 1 || thinking(last) != `{"display":"summarized","type":"adaptive"}` || effort(last) != "medium" {
		t.Fatalf("turn: %d calls, sent thinking %s effort %q, want 1 adaptive at medium", n, thinking(last), effort(last))
	}
	if code, out := send(title); code != 200 {
		t.Fatalf("title again: %d %s", code, out)
	}
	if n, last := up.calls(); n != 1 || thinking(last) != `{"display":"summarized","type":"adaptive"}` || effort(last) != "low" {
		t.Fatalf("title again: %d calls, sent thinking %s effort %q, want 1 adaptive at low", n, thinking(last), effort(last))
	}

	// a name magpie doesn't know as adaptive alone, turned away in
	// Anthropic's words: asked again adaptive, and so from then on
	up.mu.Lock()
	up.needsEnabled, up.realWords = false, true
	up.mu.Unlock()
	alias := strings.Replace(turn, "claude-opus-5-5", "opus-latest", 1)
	for i, want := range []int{2, 1} {
		if code, out := send(alias); code != 200 {
			t.Fatalf("alias %d: %d %s", i, code, out)
		}
		// display is left out for a name that isn't Claude's
		// (withoutForeignDisplay)
		if n, last := up.calls(); n != want || thinking(last) != `{"type":"adaptive"}` || effort(last) != "medium" {
			t.Fatalf("alias %d: %d calls, sent thinking %s effort %q, want %d, adaptive at medium", i, n, thinking(last), effort(last), want)
		}
	}

	// an older Claude, which the relay takes a budget for, keeps it
	older := `{"model":"xxapi/claude-sonnet-4-5","max_tokens":32000,"thinking":{"type":"enabled","budget_tokens":10000},"messages":[{"role":"user","content":"hi"}]}`
	if code, out := send(older); code != 200 {
		t.Fatalf("older Claude: %d %s", code, out)
	}
	if n, last := up.calls(); n != 1 || thinking(last) != `{"budget_tokens":10000,"type":"enabled"}` {
		t.Fatalf("older Claude: %d calls, sent thinking %s, want its budget once", n, thinking(last))
	}
}

// The words an upstream turns thinking "enabled" away in, and those it
// turns "disabled" away in, which aren't these.
func TestAdaptiveNeededRefusal(t *testing.T) {
	for _, c := range []struct {
		msg  string
		want bool
	}{
		// elonnzhang's relay, as posted, and as first shown masked
		{`claude-opus-5-5 requires adaptive thinking; omit thinking or use thinking.type=adaptive and output_config.effort`, true},
		{`claude-opus-5-5 requires adaptive thinking; omit thinking or use ***.type=adaptive and output_config.effort`, true},
		// Anthropic's own
		{`"thinking.type.enabled" is not supported for this model. Use "thinking.type.adaptive" and "output_config.effort" to control thinking behavior.`, true},
		// cybercaius's relay asks for "enabled"
		{`thinking.type must be \"enabled\"`, false},
		// MiniMax refusing thinking off
		{`requires adaptive thinking; thinking.type="disabled" (including reasoning.effort=none) is not allowed (2013)`, false},
	} {
		if got := adaptiveNeededRefusal.MatchString(c.msg); got != c.want {
			t.Errorf("%q: %v, want %v", c.msg, got, c.want)
		}
	}
}
