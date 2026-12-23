package gateway

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/provider"
)

// callPage is a page with call, and the call its shell makes for it.
func callPage(t *testing.T, h http.Handler) (id string, call func(op string, body map[string]any) (int, map[string]any)) {
	t.Helper()
	a, err := artifact.PublishPage(artifact.Publish{
		Page:         []byte("<!doctype html><title>Call</title><p>voice"),
		Capabilities: artifact.Capabilities{"call": json.RawMessage(`{}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	tok, err := artifact.ShellToken(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	return a.ID, func(op string, body map[string]any) (int, map[string]any) {
		t.Helper()
		m := map[string]any{"t": tok, "op": op}
		for k, v := range body {
			m[k] = v
		}
		rr := postLocalJSON(t, h, "/a/"+a.ID+"/_api/call", m)
		var out map[string]any
		json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}
}

func startCall(t *testing.T, call func(string, map[string]any) (int, map[string]any), more map[string]any) string {
	t.Helper()
	body := map[string]any{"prompt": "You are a tutor."}
	for k, v := range more {
		body[k] = v
	}
	code, out := call("start", body)
	id, _ := out["callId"].(string)
	if code != 200 || id == "" {
		t.Fatalf("start: %d %v", code, out)
	}
	return id
}

func freshCalls(t *testing.T) http.Handler {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	holdLimitClock(t, artifactSamples)
	clear := func() { callSessMu.Lock(); callSess = map[string]*callSession{}; callSessMu.Unlock() }
	clear()
	t.Cleanup(clear)
	return New().Handler()
}

// A call's turns are the page asking a model, so they count with sample's:
// a page can't ask without end by calling instead.
func TestCallTurnsCountWithSample(t *testing.T) {
	h := freshCalls(t)
	u := newSampleUpstream(t, func(map[string]any) (int, string) { return 200, sampleSSE("end_turn", "hi") })
	_, call := callPage(t, h)
	id := startCall(t, call, nil)
	limited := 0
	for i := range artifactSampleMost + 5 {
		code, out := call("turn", map[string]any{"callId": id, "text": fmt.Sprintf("say %d", i)})
		switch {
		case code == http.StatusTooManyRequests:
			limited++
		case code != 200 || out["replyText"] != "hi":
			t.Fatalf("turn %d: %d %v", i, code, out)
		}
	}
	u.mu.Lock()
	asked := len(u.asked)
	u.mu.Unlock()
	if limited != 5 || asked != artifactSampleMost {
		t.Errorf("%d turns refused and %d asked, want 5 and %d", limited, asked, artifactSampleMost)
	}
	if code, _ := call("toolResult", map[string]any{"callId": id, "results": []any{map[string]any{"id": "t1", "content": "x"}}}); code != http.StatusTooManyRequests {
		t.Errorf("a tool's result past the limit: %d", code)
	}
	// a note asks nothing
	if code, _ := call("turn", map[string]any{"callId": id, "text": "n", "note": true}); code != 200 {
		t.Errorf("a note: %d", code)
	}
}

func TestCallHoldsWhatItIsGiven(t *testing.T) {
	h := freshCalls(t)
	u := newSampleUpstream(t, func(map[string]any) (int, string) { return 200, sampleSSE("end_turn", "hi") })
	_, call := callPage(t, h)
	tool := func(name, desc string, schema map[string]any) map[string]any {
		return map[string]any{"name": name, "description": desc, "inputSchema": schema}
	}
	obj := map[string]any{"type": "object"}
	many := []any{}
	for i := range artifactSampleTools + 1 {
		many = append(many, tool(fmt.Sprintf("t%d", i), "d", obj))
	}
	for why, tools := range map[string][]any{
		"too many":        many,
		"a bad name":      {tool("a b", "d", obj)},
		"twice":           {tool("a", "d", obj), tool("a", "d", obj)},
		"a long text":     {tool("a", strings.Repeat("d", artifactSampleToolDesc+1), obj)},
		"not an object":   {tool("a", "d", map[string]any{"type": "string"})},
		"a schema's size": {tool("a", "d", map[string]any{"type": "object", "x": strings.Repeat("y", artifactSampleToolSchema)})},
	} {
		if code, out := call("start", map[string]any{"prompt": "p", "tools": tools}); code != http.StatusBadRequest {
			t.Errorf("tools %s: %d %v", why, code, out)
		}
	}
	long := strings.Repeat("a", artifactSampleText+1)
	if code, _ := call("start", map[string]any{"prompt": long}); code != http.StatusRequestEntityTooLarge {
		t.Errorf("a long prompt: %d", code)
	}
	id := startCall(t, call, map[string]any{"tools": []any{map[string]any{"name": "bare", "description": ""}}})
	if code, _ := call("turn", map[string]any{"callId": id, "text": long}); code != http.StatusRequestEntityTooLarge {
		t.Errorf("a long text: %d", code)
	}
	if code, _ := call("toolResult", map[string]any{"callId": id, "results": []any{map[string]any{"id": "t", "content": long}}}); code != http.StatusRequestEntityTooLarge {
		t.Errorf("a long result: %d", code)
	}
	if code, _ := call("turn", map[string]any{"callId": id, "text": "look", "frameBase64": "!!", "frameMime": "image/jpeg"}); code != http.StatusBadRequest {
		t.Errorf("a frame that isn't base64: %d", code)
	}
	if code, _ := call("turn", map[string]any{"callId": id, "text": "look", "frameBase64": base64.StdEncoding.EncodeToString([]byte("<svg/>")), "frameMime": "image/svg+xml"}); code == 200 {
		t.Error("an svg went to the model as a frame")
	}
	u.mu.Lock()
	n := len(u.asked)
	u.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d of them went to the model", n)
	}
	// the text of a long call stays under what one sample carries
	chunk := strings.Repeat("b", artifactSampleText/4)
	for range 8 {
		if code, out := call("turn", map[string]any{"callId": id, "text": chunk}); code != 200 {
			t.Fatalf("a turn: %d %v", code, out)
		}
	}
	u.mu.Lock()
	b, _ := json.Marshal(u.asked[len(u.asked)-1]["messages"])
	u.mu.Unlock()
	if len(b) > artifactSampleText+32<<10 {
		t.Errorf("the eighth turn sent %d bytes of what was said", len(b))
	}
}

// Trimming drops whole turns, so no tool's result is left without its call.
func TestCallTrimmedKeepsToolsWhole(t *testing.T) {
	big := strings.Repeat("x", artifactSampleText*2/3)
	text := func(role, s string) map[string]any {
		return map[string]any{"role": role, "content": []map[string]any{{"type": "text", "text": s}}}
	}
	h := []map[string]any{
		text("user", big),
		{"role": "assistant", "content": []map[string]any{{"type": "tool_use", "id": "t1", "name": "a", "input": map[string]any{}}}},
		{"role": "user", "content": []map[string]any{{"type": "tool_result", "tool_use_id": "t1", "content": big}}},
		text("assistant", "done"),
		text("user", "next"),
	}
	got, ok := callTrimmed(h)
	if !ok || len(got) != 1 || callBlocks(got[0])[0]["text"] != "next" {
		t.Errorf("kept %d turns, ok %v: %.200v", len(got), ok, got)
	}
	if got, ok := callTrimmed(h[3:]); !ok || len(got) != 2 {
		t.Errorf("a short history was cut to %d, ok %v", len(got), ok)
	}
	img := func(d string) map[string]any {
		return map[string]any{"role": "user", "content": []map[string]any{{"type": "image", "data": d}, {"type": "text", "text": d}}}
	}
	got, _ = callTrimmed([]map[string]any{img("1"), img("2"), img("3"), img("4")})
	if len(got) != 4 || len(callBlocks(got[0])) != 1 || len(callBlocks(got[3])) != 2 || len(callBlocks(got[2])) != 2 {
		t.Errorf("frames kept: %v", got)
	}
}

// One page's calls are its own: another's token neither ends them nor
// pushes them out.
func TestCallsAreTheirPagesOwn(t *testing.T) {
	h := freshCalls(t)
	newSampleUpstream(t, func(map[string]any) (int, string) { return 200, sampleSSE("end_turn", "hi") })
	_, mine := callPage(t, h)
	_, other := callPage(t, h)
	id := startCall(t, mine, nil)
	other("end", map[string]any{"callId": id})
	if code, out := mine("turn", map[string]any{"callId": id, "text": "still there?"}); code != 200 {
		t.Fatalf("another page ended it: %d %v", code, out)
	}
	first := startCall(t, other, nil)
	for range artifactCallMaxSess + 5 {
		startCall(t, other, nil)
	}
	if code, out := mine("turn", map[string]any{"callId": id, "text": "still there?"}); code != 200 {
		t.Errorf("another page's calls pushed it out: %d %v", code, out)
	}
	if code, _ := other("turn", map[string]any{"callId": first, "text": "x"}); code != http.StatusNotFound {
		t.Errorf("the other page's first call of %d: %d", artifactCallMaxSess+6, code)
	}
	callSessMu.Lock()
	n := len(callSess)
	callSessMu.Unlock()
	if n != 1+artifactCallPageSess {
		t.Errorf("%d calls kept, want %d", n, 1+artifactCallPageSess)
	}
	mine("end", map[string]any{"callId": id})
	if code, _ := mine("turn", map[string]any{"callId": id, "text": "x"}); code != http.StatusNotFound {
		t.Errorf("after its own end: %d", code)
	}
}

// A turn the vendor refuses says what the vendor said, not a bare status.
func TestCallTurnSaysTheRefusal(t *testing.T) {
	h := freshCalls(t)
	const said = "prompt is too long: 250000 tokens > 200000 maximum"
	newSampleUpstream(t, func(map[string]any) (int, string) {
		return 400, `{"type":"error","error":{"type":"invalid_request_error","message":"` + said + `"}}`
	})
	_, call := callPage(t, h)
	id := startCall(t, call, nil)
	code, out := call("turn", map[string]any{"callId": id, "text": "hello"})
	e, _ := out["error"].(map[string]any)
	if code < 400 || e["code"] != "prompt_too_large" || !strings.Contains(fmt.Sprint(e["message"]), said) {
		t.Errorf("a refused turn: %d %v", code, out)
	}
}

// A turn the vendor refuses is out of the call: it would fail each after it.
func TestCallForgetsATurnThatFailed(t *testing.T) {
	h := freshCalls(t)
	fail := true
	u := newSampleUpstream(t, func(map[string]any) (int, string) {
		if fail {
			return 400, `{"type":"error","error":{"type":"invalid_request_error","message":"no"}}`
		}
		return 200, sampleSSE("end_turn", "hi")
	})
	_, call := callPage(t, h)
	id := startCall(t, call, nil)
	if code, _ := call("turn", map[string]any{"callId": id, "text": "BAD"}); code != http.StatusBadGateway {
		t.Fatalf("a refused turn: %d", code)
	}
	fail = false
	if code, out := call("turn", map[string]any{"callId": id, "text": "good"}); code != 200 {
		t.Fatalf("the turn after: %d %v", code, out)
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if b, _ := json.Marshal(u.asked[len(u.asked)-1]); strings.Contains(string(b), "BAD") {
		t.Errorf("the refused turn went again: %s", b)
	}
}

// A call that can't speak says why beside the text of its reply, wherever a
// reply comes from, and one that can't hear says why instead of a bare
// status. A reply no one asked to hear has nothing to say.
func TestCallSaysWhyItCantSpeakOrHear(t *testing.T) {
	h := freshCalls(t)
	refuse := false
	newSampleUpstream(t, func(map[string]any) (int, string) {
		if refuse {
			return 400, `{"type":"error","error":{"type":"invalid_request_error","message":"the model is out"}}`
		}
		return 200, sampleSSE("end_turn", "hi")
	})
	b := otherUp(t)
	_, call := callPage(t, h)
	sound := base64.StdEncoding.EncodeToString(silentWAV(1e8))
	why := func(out map[string]any, field string) (code, msg string) {
		e, _ := out[field].(map[string]any)
		code, _ = e["code"].(string)
		msg, _ = e["message"].(string)
		return code, msg
	}
	// each reply there is: an opening's, a turn's, and after a tool
	replies := func(more map[string]any) map[string]map[string]any {
		t.Helper()
		body := map[string]any{"prompt": "p", "opening": "Greet them."}
		for k, v := range more {
			body[k] = v
		}
		got := map[string]map[string]any{}
		var code int
		if code, got["start"] = call("start", body); code != 200 {
			t.Fatalf("start: %d %v", code, got["start"])
		}
		id := got["start"]["callId"]
		if code, got["turn"] = call("turn", map[string]any{"callId": id, "text": "hello"}); code != 200 {
			t.Fatalf("turn: %d %v", code, got["turn"])
		}
		if code, got["toolResult"] = call("toolResult", map[string]any{"callId": id, "results": []any{map[string]any{"id": "t1", "content": "x"}}}); code != 200 {
			t.Fatalf("toolResult: %d %v", code, got["toolResult"])
		}
		return got
	}

	for op, out := range replies(nil) {
		if out["audioBase64"] == nil || out["audioMime"] != "audio/mpeg" || out["speechError"] != nil {
			t.Errorf("%s, spoken: %v", op, out)
		}
	}

	b.retire("the voices of MODEL are being serviced", "voxtral-tts", "whisper-large-v3")
	b.mu.Lock()
	b.code = "busy"
	b.mu.Unlock()
	for op, out := range replies(nil) {
		code, msg := why(out, "speechError")
		if out["replyText"] != "hi" || out["audioBase64"] != nil || code != "upstream_error" || !strings.Contains(msg, "the voices of voxtral-tts are being serviced") {
			t.Errorf("%s, refused by the vendor: %v", op, out)
		}
	}
	for op, out := range replies(map[string]any{"replies": "text"}) {
		if out["replyText"] != "hi" || out["speechError"] != nil {
			t.Errorf("%s of a call in text: %v", op, out)
		}
	}
	id := startCall(t, call, nil)
	code, out := call("turn", map[string]any{"callId": id, "audioBase64": sound, "audioMime": "audio/wav"})
	if _, msg := why(out, "error"); code != http.StatusServiceUnavailable || !strings.Contains(msg, "the voices of whisper-large-v3 are being serviced") {
		t.Errorf("a turn no one could hear: %d %v", code, out)
	}

	if err := provider.Delete("b"); err != nil {
		t.Fatal(err)
	}
	for op, out := range replies(nil) {
		code, msg := why(out, "speechError")
		if out["replyText"] != "hi" || code != "unavailable" || !strings.Contains(msg, "add a provider") {
			t.Errorf("%s with no model that speaks: %v", op, out)
		}
	}
	id = startCall(t, call, nil)
	code, out = call("turn", map[string]any{"callId": id, "audioBase64": sound, "audioMime": "audio/wav"})
	if _, msg := why(out, "error"); code != http.StatusServiceUnavailable || !strings.Contains(msg, "add a provider") {
		t.Errorf("a turn with no model that hears: %d %v", code, out)
	}

	// an opening the model didn't answer: the call is on, and says so
	refuse = true
	code, out = call("start", map[string]any{"prompt": "p", "opening": "Greet them."})
	if _, msg := why(out, "replyError"); code != 200 || out["callId"] == nil || !strings.Contains(msg, "the model is out") {
		t.Errorf("an opening the model refused: %d %v", code, out)
	}
}
