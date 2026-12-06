package gateway

import (
	"encoding/json"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// A Pro plan's Mistral Vibe key is billed to its Vibe month only when the
// completion says call_source "vibe_code" in its top-level metadata, as
// Mistral's Vibe CLI sends it; without it the small api_budget pays, and
// is soon answered 402 "API budget exhausted." (Fei on Discord). Every
// route that reaches Mistral's Chat Completions says it, beside the
// client's own metadata and the user's extra body; a Studio key's
// requests go as they came.
func TestMistralVibeKeySaysVibe(t *testing.T) {
	defer provider.MistralKeyKindForTest("vibe-key", "chat")()
	defer provider.MistralKeyKindForTest("studio-key", "api")()
	chatWhole := `{"model":"m1","stream":false,"messages":[{"role":"user","content":"Hi"}]}`
	for _, c := range []struct {
		name, key, path, body, reply, ctype string
		extra                               provider.ExtraBody
		vibe                                bool
		want                                map[string]string // more metadata the upstream must see
	}{
		{name: "chat", key: "vibe-key", path: "/v1/chat/completions", body: chatWhole,
			reply: chatWholeOK, ctype: "application/json", vibe: true},
		{name: "chat streamed", key: "vibe-key", path: "/v1/chat/completions",
			body:  `{"model":"m1","stream":true,"messages":[{"role":"user","content":"Hi"}]}`,
			reply: chatSSEReply("OK"), vibe: true},
		{name: "client's metadata kept", key: "vibe-key", path: "/v1/chat/completions",
			body:  `{"model":"m1","stream":false,"metadata":{"user":"u1","trace":"t9"},"messages":[{"role":"user","content":"Hi"}]}`,
			reply: chatWholeOK, ctype: "application/json", vibe: true, want: map[string]string{"user": "u1", "trace": "t9"}},
		{name: "client's call_source kept", key: "vibe-key", path: "/v1/chat/completions",
			body:  `{"model":"m1","stream":false,"metadata":{"call_source":"theirs"},"messages":[{"role":"user","content":"Hi"}]}`,
			reply: chatWholeOK, ctype: "application/json", want: map[string]string{"call_source": "theirs"}},
		{name: "user's extra body kept", key: "vibe-key", path: "/v1/chat/completions", body: chatWhole,
			extra: provider.ExtraBody{"metadata": json.RawMessage(`{"team":"core"}`)},
			reply: chatWholeOK, ctype: "application/json", vibe: true, want: map[string]string{"team": "core"}},
		{name: "messages to chat", key: "vibe-key", path: "/v1/messages",
			body:  `{"model":"m1","max_tokens":100,"messages":[{"role":"user","content":"Hi"}]}`,
			reply: chatSSEReply("OK"), vibe: true},
		{name: "responses to chat", key: "vibe-key", path: "/v1/responses",
			body:  `{"model":"m1","input":"Hi"}`,
			reply: chatSSEReply("OK"), vibe: true},
		{name: "studio key", key: "studio-key", path: "/v1/chat/completions", body: chatWhole,
			reply: chatWholeOK, ctype: "application/json"},
		{name: "studio key, messages", key: "studio-key", path: "/v1/messages",
			body:  `{"model":"m1","max_tokens":100,"messages":[{"role":"user","content":"Hi"}]}`,
			reply: chatSSEReply("OK")},
		{name: "studio key, client's metadata", key: "studio-key", path: "/v1/chat/completions",
			body:  `{"model":"m1","stream":false,"metadata":{"user":"u1"},"messages":[{"role":"user","content":"Hi"}]}`,
			reply: chatWholeOK, ctype: "application/json", want: map[string]string{"user": "u1"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fake{t: t, reply: c.reply, ctype: c.ctype}
			up := setup(t, provider.Chat, f)
			if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: c.key, Models: []string{"m1"},
				Preset: "mistral", Chat: up.URL + "/v1", ExtraBody: c.extra}); err != nil {
				t.Fatal(err)
			}
			code, body := postTo(t, New(), c.path, c.body)
			if code != 200 || f.calls != 1 {
				t.Fatalf("%d after %d calls: %s", code, f.calls, body)
			}
			if f.path != "/v1/chat/completions" {
				t.Fatalf("went to %s", f.path)
			}
			md := gjson.GetBytes(f.got, "metadata")
			src := md.Get("call_source")
			switch {
			case c.vibe && src.String() != "vibe_code":
				t.Errorf("a Vibe key's request didn't say vibe_code: %s", f.got)
			case !c.vibe && c.want["call_source"] == "" && src.Exists():
				t.Errorf("a %s request said call_source: %s", c.key, f.got)
			}
			if !c.vibe && c.want == nil && md.Exists() {
				t.Errorf("a %s request got metadata: %s", c.key, f.got)
			}
			for k, v := range c.want {
				if got := md.Get(k).String(); got != v {
					t.Errorf("metadata.%s = %q, want %q: %s", k, got, v, f.got)
				}
			}
		})
	}
}
