package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A legacy /responses/compact that magpie relays signed as another of
// Codex's accounts — the one that sealed the conversation (#2727), or the
// one on while the sign-in is paused (compactOn, #263) — goes past serve,
// so nothing held it at that account's usage cap: a conversation's
// compactions went on spending an account capped at 90% to 100%
// (yalifesign on X). It is held there as a turn is, nothing asked of the
// backend, and the paused sign-in's compact goes to an account under its
// cap before one held at it.
func TestCompactRelayHeldAtCap(t *testing.T) {
	compactUp := func(t *testing.T) func() string {
		t.Helper()
		var mu sync.Mutex
		var seen []string
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.ReadAll(r.Body)
			mu.Lock()
			seen = append(seen, r.Header.Get("chatgpt-account-id"))
			mu.Unlock()
			io.WriteString(w, `{"output":[{"type":"compaction","encrypted_content":"gAAAAAx"}]}`)
		}))
		t.Cleanup(up.Close)
		was := provider.CodexBase
		provider.CodexBase = up.URL + "/backend-api/codex"
		t.Cleanup(func() { provider.CodexBase = was })
		return func() string {
			mu.Lock()
			defer mu.Unlock()
			out := strings.Join(seen, ",")
			seen = nil
			return out
		}
	}
	compact := func(t *testing.T, body string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", CodexPath+"/responses/compact", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer chatgpt-token")
		New().Handler().ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}

	t.Run("sealed by an account at its cap", func(t *testing.T) {
		codexSignedIn(t, "biz@example.com") // the sign-in is me@example.com (acct-1); biz@example.com is acct-2
		nativeOn(t, "codex")
		seen := compactUp(t)
		if err := provider.SetAccountCap("codex", "biz@example.com", 90); err != nil {
			t.Fatal(err)
		}
		wroteCheckpoint("gAAAAB-sealed-by-biz", ptrTo(sealedBy("biz@example.com")))
		body := `{"model":"gpt-5.5","input":[{"type":"compaction","encrypted_content":"gAAAAB-sealed-by-biz"},{"type":"message","role":"user","content":[{"type":"input_text","text":"go on"}]}]}`

		capUsage(t, map[string]float64{"me@example.com": 10, "biz@example.com": 40})
		if code, out := compact(t, body); code != 200 || seen() != "acct-2" {
			t.Fatalf("under its cap: %d %s", code, out)
		}
		capUsage(t, map[string]float64{"me@example.com": 10, "biz@example.com": 92})
		code, out := compact(t, body)
		if code != 429 || !strings.Contains(out, "90% cap") || !strings.Contains(out, "compacted natively by "+provider.RestShown("codex@biz@example.com")) || !strings.Contains(out, "biz@example.com") {
			t.Fatalf("past its cap: %d %s", code, out)
		}
		if got := seen(); got != "" {
			t.Fatalf("past its cap, the backend was asked as %q", got)
		}
	})

	t.Run("the paused sign-in's compact goes to an account under its cap", func(t *testing.T) {
		codexSignedIn(t, "two@example.com", "three@example.com") // acct-2, acct-3
		seen := compactUp(t)
		if err := provider.SetLoginOn("codex", "me@example.com", false); err != nil {
			t.Fatal(err)
		}
		if err := provider.SetAccountCap("codex", "two@example.com", 90); err != nil {
			t.Fatal(err)
		}
		body := `{"model":"gpt-5.5","input":[{"type":"message","role":"user","content":"ping"}]}`
		capUsage(t, map[string]float64{"two@example.com": 95, "three@example.com": 20})
		if code, out := compact(t, body); code != 200 || seen() != "acct-3" {
			t.Fatalf("one past its cap, one under: %d %s", code, out)
		}
		if err := provider.SetAccountCap("codex", "three@example.com", 90); err != nil {
			t.Fatal(err)
		}
		capUsage(t, map[string]float64{"two@example.com": 95, "three@example.com": 91})
		code, out := compact(t, body)
		if code != 429 || !strings.Contains(out, "90% cap") {
			t.Fatalf("both past their caps: %d %s", code, out)
		}
		if got := seen(); got != "" {
			t.Fatalf("both past their caps, the backend was asked as %q", got)
		}
	})
}
