package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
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

// #8318 phase 2: a computer whose magpie reports its agents is listed
// with each agent and the model it is set to there, under its key's name
// as it is now; two computers of one name stay two; one whose key was
// turned off isn't listed; and a caller another magpie passed on is
// folded into its computer's report when that computer alone reported
// under its name and key.
func TestRemoteAgentsReported(t *testing.T) {
	sandboxHome(t)
	remoteName = func(addr string) (string, bool) { return "", false }
	t.Cleanup(func() { remoteName = defaultRemoteName })
	var ids []string
	for _, name := range []string{"servers", "old"} {
		if _, err := access.Update("add-key", access.Change{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	keys, err := access.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range keys[len(keys)-2:] {
		ids = append(ids, k.ID)
	}
	servers, old := ids[0], ids[1]
	if _, err := access.Update("off-key", access.Change{Key: old}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	devs := []gateway.ReportedDevice{
		{ID: "r1", KeyID: servers, KeyName: "was", Device: "gpu-1", User: "ops", At: now.Add(-time.Minute),
			Agents: []provider.ReportedAgent{{Agent: "claude", Model: "group/fast", Remote: true}, {Agent: "codex", Model: "gpt-5.1", Effort: "high"}}},
		{ID: "r2", KeyID: servers, Device: "box", User: "a", At: now.Add(-2 * time.Minute), Agents: []provider.ReportedAgent{}},
		{ID: "r3", KeyID: servers, Device: "box", User: "b", At: now.Add(-3 * time.Minute), Agents: []provider.ReportedAgent{}},
		{ID: "r4", KeyID: old, Device: "gone", At: now, Agents: []provider.ReportedAgent{}},
	}
	b, _ := json.Marshal(map[string]any{"devices": devs})
	if err := os.WriteFile(filepath.Join(settings.Dir(), "remote-devices.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, r := range []usage.Record{
		{Time: now.Add(-5 * time.Minute), Agent: "claude", Provider: "office", Model: "group/fast", CallerKeyID: servers, CallerKeyName: "servers", ClientIP: "10.0.0.5", Via: "gpu-1"},
		{Time: now.Add(-4 * time.Minute), Agent: "claude", Provider: "office", Model: "group/fast", CallerKeyID: servers, CallerKeyName: "servers", ClientIP: "10.0.0.6", Via: "box"},
	} {
		r.Status, r.Input, r.Output = 200, 10, 5
		usage.Append(r)
	}

	w := httptest.NewRecorder()
	Handler(nil, nil).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/agents/remote", nil))
	var got remoteAgentsReply
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.DevicesUnknown != "" || len(got.Devices) != 3 {
		t.Fatalf("devices %+v (%s)", got.Devices, got.DevicesUnknown)
	}
	d := got.Devices[0]
	if d.ID != "r1" || d.KeyName != "servers" || len(d.Agents) != 2 || d.Agents[0].Name != "Claude Code" || d.Agents[0].Icon == "" || d.Agents[1].Effort != "high" {
		t.Errorf("gpu-1 = %+v", d)
	}
	for _, d := range got.Devices {
		if d.ID == "r4" {
			t.Error("a computer under a key turned off is listed")
		}
	}
	reported := map[string]string{}
	for _, c := range got.Agents {
		reported[c.Device] = c.Reported
	}
	if reported["gpu-1"] != "r1" || reported["box"] != "" {
		t.Errorf("folded %v: gpu-1 is r1's alone, two computers are named box", reported)
	}

	// a file that can't be parsed: said, never taken for none
	if err := os.WriteFile(filepath.Join(settings.Dir(), "remote-devices.json"), []byte("{half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := remoteAgents(now); got.DevicesUnknown == "" || got.Devices == nil {
		t.Errorf("a bad file: %+v", got)
	}
}
