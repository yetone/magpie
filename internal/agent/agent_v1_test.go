package agent

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
)

// An agent's V1 is the address magpie writes it, which `magpie models
// <agent>` prints: before, every agent was told gw's /v1, while
// Infinitary's connection file says /agent/infinitary/v1 (Arobotmaster,
// #10853), as do the other agents an address names.
func TestAgentV1IsTheAddressWritten(t *testing.T) {
	gw := gateway.URL()
	inf, err := Find("infinitary")
	if err != nil {
		t.Fatal(err)
	}
	written := infinitaryProviderJSON(gw)["baseUrl"]
	if got := inf.V1(gw); got != written || got != gw+"/agent/infinitary/v1" {
		t.Errorf("Infinitary's V1 is %q, its connection file says %v", got, written)
	}
	for _, id := range namedAtPath {
		a, err := Find(id)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := a.V1(gw+"/"), gateway.AgentURL(gw, id)+"/v1"; got != want {
			t.Errorf("%s: V1 %q, written %q", id, got, want)
		}
	}
	claude, err := Find("claude")
	if err != nil {
		t.Fatal(err)
	}
	if got := claude.V1(gw); got != gw+"/v1" {
		t.Errorf("Claude Code's V1 is %q, want %q", got, gw+"/v1")
	}
	// in a WSL distro under NAT, at Windows as the distro reaches it
	wsl := &Agent{ID: "tinycast@wsl:Ubuntu", Gateway: func() string { return "http://172.20.0.1:3425" }}
	if got := wsl.V1(gw); got != "http://172.20.0.1:3425/agent/tinycast/v1" {
		t.Errorf("a WSL agent's V1 is %q", got)
	}
	codex := &Agent{ID: "codex@wsl:Ubuntu", Gateway: func() string { return "http://172.20.0.1:3425" }}
	if got := codex.V1(gw); got != "http://172.20.0.1:3425/v1" {
		t.Errorf("WSL Codex's V1 is %q", got)
	}
}

// namedAtPath is every agent keyedAgentURL is called for, and only those,
// so an agent given an address that names it is told that one by V1.
func TestNamedAtPathListsEveryAgentURL(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	call := regexp.MustCompile(`keyedAgentURL\([^,()]+(?:\(\))?, "([^"]+)"\)`)
	var named []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range call.FindAllStringSubmatch(string(b), -1) {
			named = append(named, m[1])
		}
		if f != "gatewaykey.go" && strings.Contains(string(b), "gateway.AgentURL(") {
			t.Errorf("%s writes gateway.AgentURL itself: go through keyedAgentURL, so namedAtPath has it", f)
		}
		if n := strings.Count(string(b), "keyedAgentURL("); f != "gatewaykey.go" && n != len(call.FindAllString(string(b), -1)) {
			t.Errorf("%s calls keyedAgentURL %d times, %d with an agent id as written: name the agent in the call", f, n, len(call.FindAllString(string(b), -1)))
		}
	}
	slices.Sort(named)
	named = slices.Compact(named)
	if !slices.Equal(named, namedAtPath) {
		t.Errorf("keyedAgentURL is called for %v, namedAtPath lists %v", named, namedAtPath)
	}
}
