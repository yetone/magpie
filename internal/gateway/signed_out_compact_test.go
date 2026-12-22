package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A ChatGPT account whose refresh OpenAI refused (its row: sign-in has
// expired) is passed over for a compaction while the sign-in is paused,
// as one whose sign-in was revoked is (#1793): the compaction goes to an
// account that works, never through its refusal (gaubeebangeel on X).
func TestSignedOutNotCompactedOn(t *testing.T) {
	codexSignedIn(t, "spare@example.com", "third@example.com")
	path := filepath.Join(filepath.Dir(provider.Path()), "logins.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	marked := strings.Replace(string(b), `"agent":"codex",`, `"agent":"codex","lapsed":"spare@example.com's sign-in has expired — add the account again to use it",`, 1)
	if marked == string(b) || os.WriteFile(path, []byte(marked), 0o600) != nil {
		t.Fatalf("couldn't mark spare in %s", b)
	}
	provider.ForgetAccounts()
	var mu sync.Mutex
	var tried []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		tried = append(tried, r.Header.Get("chatgpt-account-id"))
		mu.Unlock()
		if r.Header.Get("chatgpt-account-id") == "acct-2" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":{"message":"Your authentication token has expired. Please try signing in again.","code":"token_expired"},"status":401}`)
			return
		}
		io.WriteString(w, `{"output":[{"type":"compaction","encrypted_content":"gAAAAAx"}]}`)
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	if err := provider.SetLoginOn("codex", "me@example.com", false); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		mu.Lock()
		tried = nil
		mu.Unlock()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", CodexPath+"/responses/compact", strings.NewReader(`{"model":"gpt-5.5","input":[{"type":"message","role":"user","content":"ping"}]}`))
		req.Header.Set("Authorization", "Bearer chatgpt-token")
		req.Header.Set("chatgpt-account-id", "acct-1")
		New().Handler().ServeHTTP(rec, req)
		mu.Lock()
		asked := strings.Join(tried, ",")
		mu.Unlock()
		if rec.Code != 200 || asked != "acct-3" {
			t.Fatalf("compacted with spare signed out: %d, asked %s: %s", rec.Code, asked, rec.Body)
		}
	}
}
