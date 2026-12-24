package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// googleListUp is googleDecisionsUp with AI Studio's OpenAI-compatible
// chat beside it: /v1beta/openai/chat/completions answers any model, and
// the model each chat asked is kept.
type googleListUp struct {
	*googleDecisionsUp
	chats []string
}

func (u *googleListUp) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Hostname() != "generativelanguage.googleapis.com" || r.URL.Path != "/v1beta/openai/chat/completions" {
		return u.googleDecisionsUp.RoundTrip(r)
	}
	var q struct{ Model string }
	b, _ := io.ReadAll(r.Body)
	json.Unmarshal(b, &q)
	u.mu.Lock()
	u.chats = append(u.chats, q.Model)
	u.mu.Unlock()
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Request: r,
		Body: io.NopCloser(strings.NewReader(`{"id":"x","object":"chat.completion","model":"` + q.Model + `","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`))}, nil
}

// xjdata on X: with the google preset's list fetched, AI Studio names
// each model as models/<id>, and a chat with the bare gemini-3.5-flash
// was 404 "magpie knows no model". It reaches Google's chat as the model
// its list names, asked for with the provider's id before it too; an id no
// provider lists is still no model.
func TestGeminiBareChatIDServed(t *testing.T) {
	fresh(t)
	up := &googleListUp{googleDecisionsUp: &googleDecisionsUp{}}
	s := googleKey(t, up.googleDecisionsUp)
	http.DefaultClient.Transport, s.client = up, &http.Client{Transport: up}
	if err := catalog.SaveLive("google", provider.AIStudioChat, []catalog.Model{{ID: "models/gemini-3.5-flash"}}); err != nil {
		t.Fatal(err)
	}
	for _, model := range []string{"gemini-3.5-flash", "google/gemini-3.5-flash", "models/gemini-3.5-flash"} {
		if code, out := sendTo(s, "/v1/chat/completions", `{"model":"`+model+`","messages":[{"role":"user","content":"hi"}]}`); code != 200 {
			t.Fatalf("chat %s: %d %s", model, code, out)
		}
	}
	if !slices.Equal(up.chats, []string{"models/gemini-3.5-flash", "models/gemini-3.5-flash", "models/gemini-3.5-flash"}) {
		t.Fatalf("Google chatted with %q", up.chats)
	}
	if code, _ := sendTo(s, "/v1/chat/completions", `{"model":"gemini-9-nothing","messages":[{"role":"user","content":"hi"}]}`); code == 200 {
		t.Fatal("an unlisted bare id was served")
	}
}
