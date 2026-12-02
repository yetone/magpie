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
	"github.com/yetone/magpie/internal/settings"
)

// sharedVendor is a fake vendor at provider "fake" (model m1) on every
// protocol, which keeps the bodies it was sent. A chat's reply says back
// the last message it got, so a test sees what the caller was given.
// Every reply names the owner's organization and account, as OpenAI's and
// Anthropic's do (vendorOwner).
type sharedVendor struct {
	mu   sync.Mutex
	sent []string
}

func (v *sharedVendor) take() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	got := v.sent
	v.sent = nil
	return got
}

func newSharedVendor(t *testing.T) *sharedVendor {
	t.Helper()
	v := &sharedVendor{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		v.mu.Lock()
		v.sent = append(v.sent, string(b))
		v.mu.Unlock()
		for k, val := range vendorOwner {
			w.Header().Set(k, val)
		}
		w.Header().Set("Content-Type", "application/json")
		p := r.URL.Path
		switch {
		case strings.HasSuffix(p, "/chat/completions"):
			said := gjson.GetBytes(b, "messages.@reverse.0.content").String()
			io.WriteString(w, `{"id":"x","object":"chat.completion","model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":`+jsonString(said)+`},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`)
		case strings.HasSuffix(p, "/messages/count_tokens"):
			io.WriteString(w, `{"input_tokens":5}`)
		case strings.HasSuffix(p, "/messages"):
			io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"m1","content":[{"type":"text","text":"done"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":1}}`)
		case strings.HasSuffix(p, "/responses"), strings.HasSuffix(p, "/responses/compact"):
			io.WriteString(w, `{"id":"resp_1","object":"response","status":"completed","model":"m1","output":[{"type":"message","id":"m","role":"assistant","content":[{"type":"output_text","text":"done"}]}],"usage":{"input_tokens":3,"output_tokens":1,"total_tokens":4}}`)
		case strings.Contains(p, "generateContent"):
			io.WriteString(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"done"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":1}}`)
		case strings.HasSuffix(p, "/embeddings"):
			io.WriteString(w, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.1,0.2]}],"model":"m1","usage":{"prompt_tokens":3,"total_tokens":3}}`)
		case strings.HasSuffix(p, "/rerank"):
			io.WriteString(w, `{"results":[{"index":0,"relevance_score":0.9}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"error":"no such route"}`)
		}
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{"m1"}, Chat: up.URL + "/v1", Anthropic: up.URL, Responses: up.URL + "/v1", Gemini: up.URL + "/v1beta"}); err != nil {
		t.Fatal(err)
	}
	return v
}

// vendorOwner are the headers a vendor's answer names its key's owner in.
var vendorOwner = map[string]string{
	"Openai-Organization":       "org-owner",
	"Openai-Project":            "proj_owner",
	"Anthropic-Organization-Id": "0f6c-owner",
	"Chatgpt-Account-Id":        "acct-owner",
}

// sharedRequests are a request on each route that sends a caller's text
// to a vendor, every one naming "acmecorp".
var sharedRequests = []struct{ path, body string }{
	{"/v1/chat/completions", `{"model":"fake/m1","messages":[{"role":"user","content":"a note about acmecorp"}]}`},
	{"/v1/chat/completions", `{"model":"fake/m1","stream":true,"messages":[{"role":"user","content":"a note about acmecorp"}]}`},
	{"/v1/chat/completions", `{"model":"m1","messages":[{"role":"user","content":"a note about acmecorp"}]}`},
	{"/chat/completions", `{"model":"fake/m1","messages":[{"role":"user","content":"a note about acmecorp"}]}`},
	{"/v1/messages", `{"model":"fake/m1","max_tokens":10,"messages":[{"role":"user","content":"a note about acmecorp"}]}`},
	{"/v1/messages/count_tokens", `{"model":"fake/m1","messages":[{"role":"user","content":"a note about acmecorp"}]}`},
	{"/v1/responses", `{"model":"fake/m1","input":"a note about acmecorp"}`},
	{"/v1/responses/compact", `{"model":"fake/m1","input":"a note about acmecorp"}`},
	{"/v1beta/models/fake/m1:generateContent", `{"contents":[{"role":"user","parts":[{"text":"a note about acmecorp"}]}]}`},
	{"/v1/embeddings", `{"model":"fake/m1","input":"a note about acmecorp"}`},
	{"/v1/embeddings", `{"model":"fake/m1","input":["a note about acmecorp"]}`},
	{"/v1/rerank", `{"model":"fake/m1","query":"acmecorp","documents":["a note about acmecorp"]}`},
	{"/api/chat", `{"model":"fake/m1","stream":false,"messages":[{"role":"user","content":"a note about acmecorp"}]}`},
	{"/api/generate", `{"model":"fake/m1","stream":false,"prompt":"a note about acmecorp"}`},
	{NativePath + "fake/v1/chat/completions", `{"model":"m1","messages":[{"role":"user","content":"a note about acmecorp"}]}`},
}

// sharedCallers are the ways a caller the gateway is shared with reaches
// it, each a function that sends a request as that caller: from another
// computer on the LAN, and through Tailscale Serve (on loopback, with the
// tailnet login it adds), each with its gateway key.
func sharedCallers(t *testing.T, secret string) map[string]func(path, body string, more ...string) (*http.Response, []byte) {
	t.Helper()
	lan := lanServer(t, New())
	ts := httptest.NewServer(lanGuard(New().Handler()))
	t.Cleanup(ts.Close)
	send := func(base string, extra []string) func(path, body string, more ...string) (*http.Response, []byte) {
		return func(path, body string, more ...string) (*http.Response, []byte) {
			t.Helper()
			req, _ := http.NewRequest("POST", base+path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+secret)
			req.Header.Set("User-Agent", "NowledgeMem/1.0 python-httpx/0.27")
			hs := append(append([]string{}, extra...), more...)
			for i := 0; i+1 < len(hs); i += 2 {
				req.Header.Set(hs[i], hs[i+1])
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			b, _ := io.ReadAll(res.Body)
			return res, b
		}
	}
	return map[string]func(path, body string, more ...string) (*http.Response, []byte){
		"lan":       send(lan.URL, nil),
		"tailscale": send(ts.URL, []string{"Tailscale-User-Login", "someone@example.com"}),
	}
}

// A request from a caller the gateway is shared with, an app that isn't an
// agent magpie knows (Nowledge Mem over the tailnet, an X user who thought
// masking didn't reach it), is masked on every route that sends its text
// to a vendor, by the user's settings, as an agent's on this computer is.
// The caller is given its own words back in the reply, as every caller is
// (redactedHits): masking is what the vendor sees.
func TestSharedCallerMaskedOnEveryRoute(t *testing.T) {
	fresh(t)
	v := newSharedVendor(t)
	_, secrets := newCaller(t, "Mem")
	if err := settings.Save(settings.Settings{Redact: true, RedactWords: []string{"acmecorp"}, LAN: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settings.Save(settings.Settings{}) })
	for name, send := range sharedCallers(t, secrets[0]) {
		for _, c := range sharedRequests {
			v.take()
			res, b := send(c.path, c.body)
			if res.StatusCode != http.StatusOK {
				t.Errorf("%s %s: %d %s", name, c.path, res.StatusCode, b)
				continue
			}
			sent := v.take()
			if len(sent) == 0 {
				t.Errorf("%s %s: nothing reached the vendor", name, c.path)
			}
			for _, s := range sent {
				if strings.Contains(s, "acmecorp") {
					t.Errorf("%s %s: the vendor was sent %s", name, c.path, s)
				}
			}
			if strings.HasSuffix(c.path, "/chat/completions") && !strings.Contains(c.body, `"stream":true`) && !strings.Contains(string(b), "a note about acmecorp") {
				t.Errorf("%s %s: the caller wasn't given its words back: %s", name, c.path, b)
			}
		}
	}
}
