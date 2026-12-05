package library

import (
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
)

// CyberCaius on Discord: Codex in WSL kept the hub's entry at
// http://192.18.0.0:3425/mcp/magpie/hub/... after the via was let go. When
// agents in WSL are moved to where they reach magpie now (agent.WSLMoved),
// the hub's entry each was given is written at that address too.
func TestHubFollowsAgentsMovedInWSL(t *testing.T) {
	h := hubSandbox(t)
	write(t, filepath.Join(h, ".claude.json"), `{}`)
	port := gateway.Port()
	via, nat := "http://192.18.0.0:"+port, "http://172.25.160.1:"+port
	var mu sync.Mutex
	gw := via
	detect := detectAgents
	t.Cleanup(func() { detectAgents = detect })
	detectAgents = func() []*agent.Agent {
		as := detect()
		for _, a := range as {
			if a.ID == "claude" {
				a.Gateway = func() string {
					mu.Lock()
					defer mu.Unlock()
					return gw
				}
			}
		}
		return as
	}
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "fs-mcp", Agents: []string{"claude"}}))
	if _, err := SetMCPHub(true); err != nil {
		t.Fatal(err)
	}
	hub := func() string {
		t.Helper()
		e, err := targetByID("claude").MCP.entries()
		if err != nil {
			t.Fatal(err)
		}
		u, _ := e[HubEntry]["url"].(string)
		return u
	}
	if u := hub(); u != via+gateway.HubMCPPath+"claude" {
		t.Fatalf("the hub's entry to begin with: %q", u)
	}

	mu.Lock()
	gw = nat
	mu.Unlock()
	runOn = true
	// the sync it sets going reads runOn and detectAgents: it ends before
	// they are put back (#9117)
	t.Cleanup(func() { resyncs.Wait(); runOn = false })
	agent.WSLMoved()
	want := nat + gateway.HubMCPPath + "claude"
	for end := time.Now().Add(20 * time.Second); hub() != want; {
		if time.Now().After(end) {
			t.Fatalf("the hub's entry still %q, want %q\n%s", hub(), want, read(t, filepath.Join(h, ".claude.json")))
		}
		time.Sleep(20 * time.Millisecond)
	}
	if c := read(t, filepath.Join(h, ".claude.json")); strings.Contains(c, "192.18.") {
		t.Errorf("the via still named:\n%s", c)
	}
}
