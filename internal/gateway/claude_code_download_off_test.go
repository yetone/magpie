package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/claudecode"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Alex on Discord: with "Download Claude Code automatically" off, a
// Claude account's request with no Claude Code here downloads nothing
// and is answered 503 with Anthropic's install command, not "magpie is
// downloading"; no account rests for it.
func TestClaudeRunWithoutClaudeCodeWhileOffSaysHowToInstall(t *testing.T) {
	fresh(t)
	claudeMadeFirst(t, false)
	t.Setenv("PATH", t.TempDir())
	var asked atomic.Int32
	dl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		http.NotFound(w, r)
	}))
	defer dl.Close()
	oldFind, oldFetch, oldBase := claudeFind, fetchClaudeCode, claudecode.Base
	t.Cleanup(func() { claudeFind, fetchClaudeCode, claudecode.Base = oldFind, oldFetch, oldBase })
	claudeFind = func() string { return "" }
	fetchClaudeCode = provider.FetchClaudeCode // the real one, against dl
	claudecode.Base = dl.URL
	s, err := settings.LoadChecked()
	if err != nil {
		t.Fatal(err)
	}
	s.ClaudeCodeNoDownload = true
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		s.ClaudeCodeNoDownload = false
		_ = settings.Save(s)
	})

	srv := New()
	t.Cleanup(srv.subscription.abortAll)
	r := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"claude/claude-sonnet-5","max_tokens":100,"messages":[{"role":"user","content":"hello"}]}`))
	r.Header.Set("x-api-key", Token)
	r.RemoteAddr = "127.0.0.1:12345"
	w := httptest.NewRecorder()
	lanGuard(srv.Handler()).ServeHTTP(w, r)
	body := w.Body.String()
	if w.Code != 503 || !strings.Contains(body, claudeMissingSaid) || !strings.Contains(body, "install it with `"+claudecode.InstallCommand()+"`") {
		t.Fatalf("got %d %s; want 503 with the install command", w.Code, body)
	}
	if strings.Contains(body, "magpie is downloading") || strings.Contains(body, "magpie claude-code install") {
		t.Fatalf("offers magpie's download while it is off: %s", body)
	}
	noneRested(t, "claude")
	if n := asked.Load(); n != 0 {
		t.Fatalf("asked downloads.claude.ai %d times while off", n)
	}
}
