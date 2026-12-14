package gateway

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// The reasoning remembered for one gateway key is not given to another
// key from the same agent, nor to a caller on this computer with no key
// of its own (#10126). Asked through Front, as the gateway serves:
// identifyCaller puts Token in place of every accepted key before the
// scope is made.
func TestRecalledReasoningStaysWithItsGatewayKey(t *testing.T) {
	setup(t, provider.Chat, &fake{})
	up := &deepseekToolLoop{think: "Key A's private thinking about the login bug."}
	us := httptest.NewServer(up)
	defer us.Close()
	chatProvider(t, us.URL, provider.Provider{ID: "ds", Models: []string{"deepseek-v4.1-flash"}})
	srv := New()
	key := func(name string) string {
		k, err := access.IssueKey(access.Issue{Name: name, TTL: time.Hour})
		if err != nil {
			t.Fatal(err)
		}
		return k.Key
	}
	ask := func(key, body string) string {
		t.Helper()
		r := httptest.NewRequest("POST", "http://127.0.0.1:3425/v1/chat/completions", strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:50001"
		r.Header.Set("Authorization", "Bearer "+key)
		r.Header.Set("User-Agent", "Cursor-CLI/unknown")
		w := httptest.NewRecorder()
		srv.Front().ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return w.Body.String()
	}
	a, b := key("A"), key("B")
	id := toolCallID(t, ask(a, fmt.Sprintf(`{"model":"ds/deepseek-v4.1-flash",%s,"messages":[{"role":"user","content":"where is the login bug?"}]}`, grokTools)))
	back := calledBack(false, id, "read_file", "")

	ask(a, back)
	if got := reasoningSent(t, up.last()); got != up.think {
		t.Errorf("key A got back %q, want its own reasoning", got)
	}
	for who, k := range map[string]string{"key B": b, "a caller with no key of its own": Token} {
		ask(k, back)
		if got := reasoningSent(t, up.last()); got != noReasoning {
			t.Errorf("%s was given key A's reasoning: %q", who, got)
		}
	}
}
