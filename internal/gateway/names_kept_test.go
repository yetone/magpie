package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/usage"
)

// An agent magpie doesn't know isn't noted as seen, which lasts as long
// as magpie does; one it knows is.
func TestOnlyKnownAgentsAreSeen(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", testenv.TempDir(t))
	old := usage.PluginAgents
	usage.PluginAgents = func() []usage.Known {
		return []usage.Known{{ID: "an-agent", Names: []string{"an-agent"}}}
	}
	t.Cleanup(func() { usage.PluginAgents = old })
	sawAgent("a-name-of-its-own")
	if at := usage.LastSeen("a-name-of-its-own"); !at.IsZero() {
		t.Errorf("an unknown agent is kept as seen at %v", at)
	}
	sawAgent("an-agent")
	if usage.LastSeen("an-agent").IsZero() {
		t.Error("a known agent wasn't seen")
	}
}

// Codex run by an app under the app's own name (Verre's `codex app-server`,
// 惜萱 on Discord) counts as that app, and Codex is seen too: its config
// brought the request here. Another client's request leaves Codex unseen.
func TestCodexUnderAnAppsNameIsSeen(t *testing.T) {
	f := &fake{t: t, ctype: "application/json", reply: `{"id":"r","object":"response","status":"completed","output":[]}`}
	setup(t, provider.Responses, f)
	// package agent, which says who magpie knows, isn't in this binary
	old := usage.PluginAgents
	usage.PluginAgents = func() []usage.Known {
		return []usage.Known{{ID: "codex", Names: []string{"codex"}}}
	}
	t.Cleanup(func() { usage.PluginAgents = old })
	send := func(head map[string]string) time.Time {
		t.Helper()
		req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"fake/m1","input":"hi","stream":false}`))
		req.Header.Set("Authorization", "Bearer "+Token)
		for k, v := range head {
			req.Header.Set(k, v)
		}
		at := time.Now()
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		return at
	}
	at := send(map[string]string{"User-Agent": "opencode/1.0"})
	if seen := usage.LastSeen("codex"); !seen.Before(at) {
		t.Errorf("another client's request at %v has Codex seen at %v", at, seen)
	}
	at = send(map[string]string{
		"User-Agent":            "verre/0.180.0 (Windows 10.0.26300; x86_64) unknown (verre; 0.8.9)",
		"Originator":            "verre",
		"X-Codex-Window-Id":     "ses-verre:0",
		"X-Codex-Turn-Metadata": `{"session_id":"ses-verre","turn_id":"t1"}`,
	})
	if seen := usage.LastSeen("codex"); seen.Before(at) {
		t.Errorf("Codex's turn under Verre's name at %v leaves Codex last seen at %v", at, seen)
	}
}

// A model's name as vendors have them passes, a Bedrock profile's ARN
// too; one longer is refused without being said back.
func TestModelNameLength(t *testing.T) {
	arn := "arn:aws:bedrock:us-east-1:123456789012:application-inference-profile/" + strings.Repeat("a", 64)
	for _, m := range []string{"fake/m1", "bedrock/" + arn, strings.Repeat("m", budget.NameMost)} {
		if got, err := validateModel(m); err != nil || got != m {
			t.Errorf("validateModel(%.40q…) = %.40q…, %v", m, got, err)
		}
	}
	_, err := validateModel(strings.Repeat("m", budget.NameMost+1))
	if err == nil || len(err.Error()) > 200 {
		t.Errorf("a name past the most: %v", err)
	}
}
