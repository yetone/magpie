package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// dugujie62 on Discord: two ChatGPT accounts under Smart, the routing
// nobody picked. A new account signed in and made first (设为首选) showed
// First, yet every request went on to the old one: Smart spends the
// account whose week renews soonest, and the new one's week, not started,
// renews last. Make first now routes the provider In order, so the
// account made first takes the next request; a routing the user picked
// is kept.
func TestMadeFirstTakesTheNextRequest(t *testing.T) {
	codexSignedIn(t, "new@example.com")
	t.Cleanup(provider.ForgetReorders)
	b := newResetBackend(t)
	old := allowances
	t.Cleanup(func() { allowances = old })
	now := time.Now()
	allowances = func(string) map[string]provider.Allowance {
		return map[string]provider.Allowance{
			// the old account's week renews in two days, the new one's
			// isn't started: it renews its whole span from now
			"me@example.com":  {{Name: "Weekly", Used: 30, Resets: now.Add(48 * time.Hour), Span: 7 * 24 * time.Hour}},
			"new@example.com": {{Name: "Weekly", Used: 0, Resets: now.Add(7 * 24 * time.Hour), Span: 7 * 24 * time.Hour}},
		}
	}
	ask := func() string {
		t.Helper()
		b.mu.Lock()
		b.tried = nil
		b.mu.Unlock()
		if code, body := resetPost(t, New()); code != 200 {
			t.Fatalf("%d %s", code, body)
		}
		tried, _ := b.seen()
		return tried
	}
	if got := ask(); got != "acct-1" {
		t.Fatalf("before: Smart sent it to %q, not the account renewing soonest", got)
	}

	// Make first, as the GUI's putFirst and `magpie accounts switch` do it
	if err := provider.SwitchLogin("codex", "new@example.com"); err != nil {
		t.Fatal(err)
	}
	provider.NoteReordered("codex")
	moved, err := provider.MadeFirst("codex")
	if err != nil || !moved {
		t.Fatalf("Smart not moved to In order: %v %v", moved, err)
	}
	if p, _ := provider.Find("codex"); p.Routing != provider.Ordered {
		t.Fatalf("routing is %q", p.Routing)
	}
	if got := ask(); got != "acct-2" {
		t.Fatalf("made first, the next request went to %q, not the new account", got)
	}

	// a routing the user picked stays theirs
	for _, r := range []string{provider.LeastUsed, provider.Pace, provider.Ordered} {
		if err := provider.SetRouting("codex", r); err != nil {
			t.Fatal(err)
		}
		if moved, err := provider.MadeFirst("codex"); err != nil || moved {
			t.Fatalf("%s: moved %v %v", r, moved, err)
		}
		if p, _ := provider.Find("codex"); p.Routing != r {
			t.Fatalf("%s became %q", r, p.Routing)
		}
	}
}

// dugujie62's own case: the Codex app's window open from before, its
// model picked again after Make first (gpt-6.2-sol to gpt-6.3-astra and
// back). The conversation's stick, from either model, is the old
// account's from before the Make first, and its next turn goes to the
// account made first, whichever model it asks for; the turns after stay
// there.
func TestMadeFirstMovesAnOpenConversationAcrossModels(t *testing.T) {
	codexSignedIn(t, "new@example.com")
	t.Cleanup(provider.ForgetReorders)
	b := newResetBackend(t)
	old := allowances
	t.Cleanup(func() { allowances = old })
	now := time.Now()
	allowances = func(string) map[string]provider.Allowance {
		return map[string]provider.Allowance{
			"me@example.com":  {{Name: "Weekly", Used: 30, Resets: now.Add(48 * time.Hour), Span: 7 * 24 * time.Hour}},
			"new@example.com": {{Name: "Weekly", Used: 0, Resets: now.Add(7 * 24 * time.Hour), Span: 7 * 24 * time.Hour}},
		}
	}
	srv := New()
	turn := func(model string) string {
		t.Helper()
		b.mu.Lock()
		b.tried = nil
		b.mu.Unlock()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(`{"model":"`+model+`","stream":true,"input":"ping"}`))
		req.Header.Set("Authorization", "Bearer chatgpt-token")
		req.Header.Set("chatgpt-account-id", "acct-1")
		req.Header.Set("session_id", "thread-open-window")
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", model, rec.Code, rec.Body.String())
		}
		tried, _ := b.seen()
		return tried
	}
	for _, m := range []string{"gpt-6.2-sol", "gpt-6.3-astra", "gpt-6.2-sol"} {
		if got := turn(m); got != "acct-1" {
			t.Fatalf("before, %s went to %q", m, got)
		}
	}
	if err := provider.SwitchLogin("codex", "new@example.com"); err != nil {
		t.Fatal(err)
	}
	provider.NoteReordered("codex")
	if _, err := provider.MadeFirst("codex"); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"gpt-6.3-astra", "gpt-6.2-sol", "gpt-6.3-astra", "gpt-6.2-sol"} {
		if got := turn(m); got != "acct-2" {
			t.Fatalf("made first, the open conversation's %s turn went to %q, not the new account", m, got)
		}
	}
}
