package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/access"
)

// wv4kvKSQAWfm4Nq on X: Pi's google-interactions (pi-ai 1.9.0 on) sends
// Google's Interactions API to `${baseUrl}/interactions:createPerUserQuota`,
// a path magpie answered 404. pi-text.req.json and pi-tools.req.json are
// what pi-ai 1.10.0's own streamSimple sent (its buildRequest, captured by
// a fetch of our own): a plain turn, and a tool loop with a signed
// thought, an image, two calls, a result with a picture, a call from
// another model behind Pi's skip_thought_signature_validator, and a
// failed result.

// piPost posts body to Pi's path with the headers Pi sends.
func piPost(t *testing.T, h http.Handler, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", interactionsQuotaPath, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "text/event-stream")
	r.Header.Set("User-Agent", "pi/1.10.0 (darwin; node/v22.22.0; arm64)")
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// Pi's plain turn on its path is answered as on /v1beta/interactions:
// the same stream, from the same Gemini request.
func TestInteractionsPiPath(t *testing.T) {
	reply := [][]string{{
		`{"candidates":[{"content":{"role":"model","parts":[{"text":"hello"}]},"finishReason":"STOP","index":0}],"usageMetadata":{"promptTokenCount":8,"candidatesTokenCount":1,"totalTokenCount":9}}`,
	}}
	up := &geminiUp{replies: [][]string{reply[0], reply[0]}}
	ixGemini(t, up)
	h := New().Handler()
	body := ixFixture(t, "pi-text.req.json")
	pi := piPost(t, h, "", body)
	if pi.Code != 200 || !strings.HasPrefix(pi.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("Pi's path: %d %q: %s", pi.Code, pi.Header().Get("Content-Type"), pi.Body.String())
	}
	google := ixPost(t, h, "", body)
	if google.Code != 200 {
		t.Fatalf("/v1beta/interactions: %d %s", google.Code, google.Body.String())
	}
	if a, b := ixShape(t, pi.Body.String()), ixShape(t, google.Body.String()); !reflect.DeepEqual(a, b) {
		t.Errorf("Pi's path streamed\n%s\n/v1beta/interactions\n%s", strings.Join(a, "\n"), strings.Join(b, "\n"))
	}
	if !strings.Contains(pi.Body.String(), "interaction.completed") || !strings.Contains(pi.Body.String(), `"hello"`) {
		t.Errorf("stream %s", pi.Body.String())
	}
	if len(up.paths) != 2 || up.paths[0] != up.paths[1] || !strings.HasSuffix(up.paths[0], "gemini-3.8-flash:streamGenerateContent") {
		t.Fatalf("upstream asked %v", up.paths)
	}
	if !reflect.DeepEqual(up.bodies[0], up.bodies[1]) {
		t.Errorf("Pi's path sent\n%v\n/v1beta/interactions\n%v", up.bodies[0], up.bodies[1])
	}
	sent, _ := json.Marshal(up.bodies[0])
	for _, s := range []string{`"systemInstruction":{"parts":[{"text":"You are a helpful assistant."}]}`, `"thinkingLevel":"high"`, `"maxOutputTokens":4096`, `"name":"read"`} {
		if !strings.Contains(string(sent), s) {
			t.Errorf("Gemini was sent %s, without %s", sent, s)
		}
	}
}

// Pi's tool loop on a Copilot model that lists /interactions reaches
// Copilot's /interactions as the steps Pi sent, store aside: the thought's
// signature and Pi's skip sentinel each a thought step before its call,
// a picture in a result, a failed result.
func TestInteractionsPiToolsOnCopilot(t *testing.T) {
	u := &copilotIxUp{ix: ixFixture(t, "tool2.sse")}
	s := copilotIx(t, u)
	w := piPost(t, s.Handler(), "", ixAs(t, "pi-tools.req.json", "copilot/gemini-3.8-flash"))
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if got := u.asked(); !reflect.DeepEqual(got, []string{"/interactions"}) {
		t.Fatalf("Copilot was asked %v, want /interactions", got)
	}
	var want map[string]any
	json.Unmarshal([]byte(ixFixture(t, "pi-tools.req.json")), &want)
	var got map[string]any
	json.Unmarshal(u.bodies[0], &got)
	if !reflect.DeepEqual(got["input"], want["input"]) {
		a, _ := json.Marshal(got["input"])
		b, _ := json.Marshal(want["input"])
		t.Errorf("Copilot was sent the steps\n%s\nPi sent\n%s", a, b)
	}
	if gjson.GetBytes(u.bodies[0], "system_instruction").String() != "You are a coding agent." ||
		gjson.GetBytes(u.bodies[0], "tools.0.name").String() != "read" ||
		gjson.GetBytes(u.bodies[0], "generation_config.thinking_level").String() != "high" {
		t.Errorf("Copilot was sent %s", u.bodies[0])
	}
	if !strings.Contains(w.Body.String(), "interaction.completed") {
		t.Errorf("stream %s", w.Body.String())
	}
}

// A gateway key, sent as Pi sends it (Authorization: Bearer), is held to
// its models on Pi's path as on /v1beta/interactions, 403 in Google's
// shape before any upstream is asked; without a key Pi's path answers as
// generateContent does.
func TestInteractionsPiPathKeyModels(t *testing.T) {
	fresh(t)
	plan := &fake{t: t, reply: sse(
		`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`,
		`data: [DONE]`)}
	spare := &fake{t: t, reply: plan.reply}
	twoProviders(t, plan, spare)
	keys, secrets := newCaller(t, "Held")
	if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: []string{"plan/*"}}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	body := func(model string) string { return ixAs(t, "pi-text.req.json", model) }
	w := piPost(t, h, secrets[0], body("spare/m2"))
	if w.Code != 403 || gjson.Get(w.Body.String(), "error.status").String() != "PERMISSION_DENIED" || gjson.Get(w.Body.String(), "error.code").Int() != 403 {
		t.Fatalf("held model: %d %s", w.Code, w.Body.String())
	}
	if spare.calls != 0 || plan.calls != 0 {
		t.Fatalf("a held request reached a provider: plan %d, spare %d", plan.calls, spare.calls)
	}
	if w = piPost(t, h, secrets[0], body("plan/m1")); w.Code != 200 || !strings.Contains(w.Body.String(), "interaction.completed") {
		t.Fatalf("allowed model: %d %s", w.Code, w.Body.String())
	}
	if plan.calls != 1 {
		t.Errorf("plan asked %d times, want 1", plan.calls)
	}
	r := httptest.NewRequest("POST", "/v1beta/models/plan/m1:streamGenerateContent?alt=sse", strings.NewReader(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`))
	gw := httptest.NewRecorder()
	h.ServeHTTP(gw, r)
	if w = piPost(t, h, "", body("plan/m1")); w.Code != gw.Code {
		t.Errorf("no key: %d here, %d on generateContent: %s", w.Code, gw.Code, w.Body.String())
	}
}
