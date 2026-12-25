package gui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
)

// settings/quota-reads sets what it is sent: Claude's own choice (WhiCCX on
// X) leaves the others', and the others' leaves Claude's. A value it
// doesn't know is refused and changes neither.
func TestClaudeReadsRoute(t *testing.T) {
	sandboxHome(t)
	h := Handler(folderOnly{}, gateway.New())
	post := func(body string) int {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/api/settings/quota-reads", strings.NewReader(body)))
		return w.Code
	}
	for _, c := range []struct {
		body          string
		ok            bool
		reads, claude string
	}{
		{`{"claude":"asked"}`, true, "", "asked"},
		{`{"reads":"asked"}`, true, "asked", "asked"},
		{`{"claude":""}`, true, "asked", ""},
		{`{"reads":"","claude":"asked"}`, true, "", "asked"},
		{`{"claude":"never"}`, false, "", "asked"},
	} {
		if code := post(c.body); (code == http.StatusOK) != c.ok {
			t.Fatalf("%s: %d", c.body, code)
		}
		if s := settings.Load(); s.QuotaReads != c.reads || s.ClaudeReads != c.claude {
			t.Fatalf("%s: reads %q claude %q, want %q %q", c.body, s.QuotaReads, s.ClaudeReads, c.reads, c.claude)
		}
	}
}
