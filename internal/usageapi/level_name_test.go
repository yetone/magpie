package usageapi

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// The rows the Requests page, the Usage API and another computer's share
// read name Codex's Persistent, which the Responses API's word for it,
// "disabled", read as reasoning switched off (MiPoNianYou on X): the same
// asked and sent, and the two words apart where the member took less. A
// Chat client's own "disabled" stays.
func TestLedgerNamesPersistent(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	now := time.Now()
	rows := []struct {
		agent, path, asked, sent string
		wantAsked, want          string
	}{
		{"codex", "/backend-api/codex/responses", "disabled", "disabled", "persistent", "persistent"},
		{"codex", "/v1/responses → /v1/chat/completions", "disabled", "max", "persistent", "max"},
		{"opencode", "/v1/chat/completions", "disabled", "disabled", "disabled", "disabled"},
	}
	for i, r := range rows {
		usage.AppendWith(usage.Record{Time: now.Add(-time.Duration(i+1) * time.Minute), RouteID: int64(i + 1), Agent: r.agent, Provider: "p", Model: "m",
			Effort: r.sent, Endpoint: r.path, Input: 10, Output: 2, Status: 200}, usage.Extra{AskedEffort: r.asked})
	}
	l := LedgerPage(usage.All, usage.Filter{}, 0, 100)
	if len(l.Rows) != len(rows) {
		t.Fatalf("%d rows, want %d", len(l.Rows), len(rows))
	}
	for i, r := range rows {
		if got := l.Rows[i]; got.AskedEffort != r.wantAsked || got.Effort != r.want {
			t.Errorf("%s at %s: asked %q, sent %q; want %q, %q", r.agent, r.path, got.AskedEffort, got.Effort, r.wantAsked, r.want)
		}
	}
}
