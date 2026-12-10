package gateway

import (
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// countConversationHashes counts the bodies conversationID derives an id
// from until the test ends.
func countConversationHashes(t *testing.T) *atomic.Int64 {
	t.Helper()
	var n atomic.Int64
	f := func([]byte) { n.Add(1) }
	conversationHashed.Store(&f)
	t.Cleanup(func() { conversationHashed.Store(nil) })
	return &n
}

// The conversation's id hashes its first user message, pictures and
// all. The account a conversation stays on is kept by it, so every
// request derives it once, and the turn's trace reads that one; a
// request to a provider that never sends it derives it no more than that, and one whose header names it, in the
// provider's headers or in the model's own, still gets the id derived
// from the conversation, the same every turn.
func TestConversationIDDerivedOnlyWhenSent(t *testing.T) {
	first := `{"role":"user","content":"look at this"}`
	ask := func(t *testing.T, f *fake, turns string) string {
		t.Helper()
		if code, body := post(t, "/v1/chat/completions", `{"model":"m1","messages":[`+first+turns+`]}`); code != 200 {
			t.Fatalf("status %d: %s", code, body)
		}
		return f.head.Get("X-Session-Id")
	}
	derived := map[string]int64{}
	for _, where := range []string{"provider", "model"} {
		t.Run("in the "+where+"'s header", func(t *testing.T) {
			f := &fake{t: t, reply: chatReply}
			setup(t, provider.Chat, f)
			head := map[string]string{"X-Session-Id": "${sessionId}"}
			if where == "provider" {
				withHeaders(t, "fake", head)
			} else if err := provider.SetModelHeaders("fake/m1", head); err != nil {
				t.Fatal(err)
			}
			n := countConversationHashes(t)
			one := ask(t, f, "")
			derived[where] = n.Load()
			again := ask(t, f, `,{"role":"assistant","content":"OK"},{"role":"user","content":"next"}`)
			if !strings.HasPrefix(one, "magpie-") || one != again {
				t.Errorf("ids %q %q", one, again)
			}
		})
	}
	t.Run("not sent", func(t *testing.T) {
		f := &fake{t: t, reply: chatReply}
		setup(t, provider.Chat, f)
		withHeaders(t, "fake", map[string]string{"X-Route": "fixed"})
		n := countConversationHashes(t)
		ask(t, f, "")
		if got, sent := n.Load(), derived["provider"]; got != 1 || got >= sent {
			t.Errorf("conversation id derived %d times for a provider that never sends it, %d for one that does; want once", got, sent)
		}
		if got := f.head.Get("X-Route"); got != "fixed" {
			t.Errorf("X-Route %q", got)
		}
	})
}
