package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// The Agents page's other computers (#8318, AGI_on_the_way on X): two
// Claude Codes on two computers under one shared key are two rows, each
// with its own device and the model it last used; a service calling with
// a key of its own is a read-only caller; this computer's own LAN address
// is no other computer, and a call older than 30 days isn't listed.
func TestRemoteAgentsByDevice(t *testing.T) {
	sandboxHome(t)
	names := map[string]string{"192.168.1.10": "studio", "192.168.1.20": "own-lan"}
	remoteName = func(addr string) (string, bool) { return names[addr], addr == "192.168.1.20" }
	t.Cleanup(func() { remoteName = defaultRemoteName })
	now := time.Now()
	ago := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	for _, r := range []usage.Record{
		{Time: ago(30), Agent: "claude", Provider: "anthropic", Model: "claude-sonnet-4-5", CallerKeyID: "k1", CallerKeyName: "team", ClientIP: "192.168.1.10"},
		{Time: ago(20), Agent: "claude", Provider: "anthropic", Model: "claude-opus-4-5", CallerKeyID: "k1", CallerKeyName: "team", ClientIP: "192.168.1.10"},
		{Time: ago(10), Agent: "claude", Provider: "deepseek", Model: "deepseek-chat", CallerKeyID: "k1", CallerKeyName: "team", ClientIP: "192.168.1.11"},
		{Time: ago(5), Agent: "python-httpx", Provider: "openai", Model: "gpt-5-mini", CallerKeyID: "k2", CallerKeyName: "memory-svc", ClientIP: "192.168.1.11"},
		{Time: ago(1), Agent: "codex", Provider: "openai", Model: "gpt-5.1-codex", CallerKeyID: "k3", ClientIP: "192.168.1.20"},
		{Time: now.AddDate(0, 0, -31), Agent: "pi", Provider: "openai", Model: "gpt-5", CallerKeyID: "k4", ClientIP: "192.168.1.12"},
	} {
		r.Status, r.Input, r.Output = 200, 10, 5
		usage.Append(r)
	}

	w := httptest.NewRecorder()
	Handler(nil, nil).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/agents/remote", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/agents/remote: %d %s", w.Code, w.Body)
	}
	var got remoteAgentsReply
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	type row struct {
		device, agent, name, key, model string
		readOnly                        bool
	}
	want := []row{
		{"192.168.1.11", "python-httpx", "python-httpx", "memory-svc", "gpt-5-mini", true},
		{"192.168.1.11", "claude", "Claude Code", "team", "deepseek-chat", false},
		{"studio", "claude", "Claude Code", "team", "claude-opus-4-5", false},
	}
	if got.Unknown != "" || len(got.Agents) != len(want) {
		t.Fatalf("got %+v, want %d rows", got, len(want))
	}
	for i, w := range want {
		g := got.Agents[i]
		if (row{g.Device, g.Agent, g.Name, g.KeyName, g.Model, g.ReadOnly}) != w {
			t.Errorf("row %d = %+v, want %+v", i, g, w)
		}
		if !w.readOnly && g.Icon == "" {
			t.Errorf("row %d (%s) has no icon", i, g.Agent)
		}
		if w.readOnly && g.Icon != "" {
			t.Errorf("row %d (%s) is read-only with an agent's icon %q", i, g.Agent, g.Icon)
		}
	}
}
