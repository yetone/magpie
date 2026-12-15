package gateway

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Alex on Discord, magpie in Docker: a Claude account added in the browser
// UI by setup-token, or imported, never ran the sign-in that downloads
// Claude Code, so its requests failed "Claude Code is not installed …
// `magpie claude-code install`", a command typed into the container. A
// request for it starts magpie's download now (provider.FetchClaudeCode)
// and says so. No account's fault, the same for every Claude account: it
// is a 503 that no account rests for, and in a group the next provider
// answers.
func TestClaudeRunWithoutClaudeCodeStartsTheDownload(t *testing.T) {
	fresh(t)
	claudeMadeFirst(t, false) // two Claude accounts
	t.Setenv("PATH", t.TempDir())
	oldFind, oldFetch := claudeFind, fetchClaudeCode
	t.Cleanup(func() { claudeFind, fetchClaudeCode = oldFind, oldFetch })
	claudeFind = func() string { return "" }
	var asked atomic.Int32
	fetching, fetchErr := true, error(nil)
	fetchClaudeCode = func() (bool, error) {
		asked.Add(1)
		return fetching, fetchErr
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"m","type":"message","role":"assistant","model":"claude-sonnet-5","content":[{"type":"text","text":"from key"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":2}}`)
	}))
	defer up.Close()
	if err := provider.Save(provider.Provider{ID: "other", Name: "Other", Key: "k", Anthropic: up.URL, Models: []string{"claude-sonnet-5"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "Two", Members: []string{"claude/claude-sonnet-5", "other/claude-sonnet-5"}, Routing: provider.Ordered, Patience: -1}); err != nil {
		t.Fatal(err)
	}
	s := New()
	t.Cleanup(s.subscription.abortAll)
	post := func(model string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"`+model+`","max_tokens":100,"messages":[{"role":"user","content":"hello"}]}`))
		r.Header.Set("x-api-key", Token)
		r.RemoteAddr = "127.0.0.1:12345"
		w := httptest.NewRecorder()
		lanGuard(s.Handler()).ServeHTTP(w, r)
		return w
	}

	w := post("group/two")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "from key") {
		t.Fatalf("group: %d %s", w.Code, w.Body)
	}
	tries := s.trace.routes[len(s.trace.routes)-1].Tries
	if len(tries) != 2 || tries[0].Status != 503 || tries[0].Rest != nil {
		t.Fatalf("tries %+v", tries)
	}
	if asked.Load() == 0 {
		t.Fatal("the download wasn't started")
	}
	noneRested(t, "claude")

	w = post("claude/claude-sonnet-5")
	if w.Code != 503 || !strings.Contains(w.Body.String(), "magpie is downloading") || strings.Contains(w.Body.String(), "claude-code install") {
		t.Fatalf("downloading: %d %s", w.Code, w.Body)
	}
	if tries := s.trace.routes[len(s.trace.routes)-1].Tries; len(tries) != 1 {
		t.Fatalf("asked %d times: %+v", len(tries), tries)
	}
	noneRested(t, "claude")

	// a download that failed says why, and the command that does it by hand
	fetching, fetchErr = false, errors.New("downloads.claude.ai: 403 Forbidden")
	w = post("claude/claude-sonnet-5")
	if w.Code != 503 || !strings.Contains(w.Body.String(), "403 Forbidden") || !strings.Contains(w.Body.String(), "magpie claude-code install") {
		t.Fatalf("failed: %d %s", w.Code, w.Body)
	}
	noneRested(t, "claude")
}
