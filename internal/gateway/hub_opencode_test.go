package gateway

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// hubInitAs is initialize from a client that gives its name and version.
func hubInitAs(name, version string) string {
	b, _ := json.Marshal(map[string]string{"name": name, "version": version})
	return `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":` + string(b) + `}}`
}

// hubFindsFrom stands in for agent.HubFindsFrom: OpenCode 2 on this
// computer and in WSL, its settings leaving code mode on while on says so.
func hubFindsFrom(t *testing.T, on *bool) (asked *[]string) {
	t.Helper()
	old := HubFindsFrom
	asked = &[]string{}
	HubFindsFrom = func(agent, v string) bool {
		*asked = append(*asked, agent+" "+v)
		return *on && strings.HasPrefix(v, "2.")
	}
	t.Cleanup(func() { HubFindsFrom = old })
	return asked
}

// OpenCode 2 searches its MCP tools itself: its code mode gives its model
// execute in their place, whose code finds them by search. Given find_tools
// and call_tool past hubOnDemandOver tools, it found only the tools always
// listed, and one called by its exact name was answered "Unknown tool … Did
// you mean tools.magpie.find_tools?" (samwei12, #6200). It is given every
// tool, told by what it says of itself at initialize; an OpenCode 1, one
// that doesn't say, and one whose user turned code mode off are given them
// on demand, as before.
func TestHubOpenCode2IsGivenEveryTool(t *testing.T) {
	fresh(t)
	n := hubOnDemandOver + 2
	f := &fakeHub{on: true, tools: map[string][]HubTool{}, servers: map[string][]HubServer{}}
	ids := []string{"opencode", "opencode~1a2b3c4d5e6f", "opencode@wsl:Debian", "gemini"}
	for _, id := range ids {
		f.tools[id] = manyHubTools(n)
		f.servers[id] = []HubServer{{Name: "github", Known: true, Tools: []HubToolNote{{Name: "create_issue"}}}, {Name: "fs", Known: true, Tools: make([]HubToolNote, n-1)}}
	}
	withHub(t, f)
	on := true
	asked := hubFindsFrom(t, &on)
	h := lanGuard(New().Handler())

	// ask is one client's initialize, then its tools/list under the session
	// it was given, to a magpie started again since when again
	ask := func(t *testing.T, id, addr, init string, again bool, hdr ...string) (say string, got []string) {
		t.Helper()
		w := hubPost(h, id, addr, init, hdr...)
		say = initInstructions(t, w.Body.String())
		sid := w.Header().Get("Mcp-Session-Id")
		if !strings.HasPrefix(sid, "magpie-") {
			t.Fatalf("session %q", sid)
		}
		to := h
		if again {
			to = lanGuard(New().Handler())
		}
		return say, listedNames(t, readMCP(t, hubPost(to, id, addr, toolsList, append([]string{"Mcp-Session-Id", sid}, hdr...)...)))
	}
	whole := func(t *testing.T, say string, got []string) {
		t.Helper()
		if len(got) != n+1 || !slices.Contains(got, "github__create_issue") || !slices.Contains(got, "fs__op11") || slices.Contains(got, hubFindTool) || slices.Contains(got, hubCallTool) {
			t.Errorf("listed %v", got)
		}
		if strings.Contains(say, "on demand") || strings.Contains(say, hubFindTool) {
			t.Errorf("told of tools on demand: %s", say)
		}
	}
	onDemand := func(t *testing.T, say string, got []string) {
		t.Helper()
		if !slices.Equal(got, []string{hubFindTool, hubCallTool, hubCodeTool}) {
			t.Errorf("listed %v", got)
		}
		if !strings.Contains(say, "on demand") {
			t.Errorf("not told of tools on demand: %s", say)
		}
	}

	for _, c := range []struct{ name, id, init string }{
		{"2.6.7", "opencode", hubInitAs("opencode", "2.6.7")},
		{"a pre-release", "opencode", hubInitAs("opencode", "2.7.0-beta.1+a1")},
		{"a project's address", "opencode~1a2b3c4d5e6f", hubInitAs("opencode", "2.5.1")},
	} {
		t.Run(c.name, func(t *testing.T) {
			say, got := ask(t, c.id, here, c.init, false)
			whole(t, say, got)
			// magpie started again: the client lists its tools under the
			// session it has, and is given the same
			say, got = ask(t, c.id, here, c.init, true)
			whole(t, say, got)
		})
	}
	if !slices.Contains(*asked, "opencode 2.6.7") || slices.ContainsFunc(*asked, func(s string) bool { return strings.Contains(s, "~") }) {
		t.Fatalf("asked of %q", *asked)
	}

	for _, c := range []struct{ name, id, init string }{
		{"OpenCode 1", "opencode", hubInitAs("opencode", "1.19.6")},
		{"no version", "opencode", hubInitAs("opencode", "")},
		{"no clientInfo", "opencode", hubInit},
		{"a version that can't stand in a header", "opencode", hubInitAs("opencode", "2.6.7\r\nX-A: b")},
		{"a version with no end", "opencode", hubInitAs("opencode", "2."+strings.Repeat("6", 60))},
		{"another client at its address", "opencode", hubInitAs("claude-code", "2.1.314")},
		{"another agent", "gemini", hubInitAs("gemini", "2.6.7")},
		{"OpenCode at another agent's address", "gemini", hubInitAs("opencode", "2.6.7")},
	} {
		t.Run(c.name, func(t *testing.T) {
			say, got := ask(t, c.id, here, c.init, false)
			onDemand(t, say, got)
		})
	}
	t.Run("no session", func(t *testing.T) {
		if got := listedNames(t, readMCP(t, hubPost(h, "opencode", here, toolsList))); !slices.Equal(got, []string{hubFindTool, hubCallTool, hubCodeTool}) {
			t.Errorf("listed %v", got)
		}
	})
	t.Run("a session magpie didn't give", func(t *testing.T) {
		if got := listedNames(t, readMCP(t, hubPost(h, "opencode", here, toolsList, "Mcp-Session-Id", "other.2.6.7"))); slices.Contains(got, "fs__op1") {
			t.Errorf("listed %v", got)
		}
	})
	t.Run("an address that asks for them on demand", func(t *testing.T) {
		w := hubPost(h, "opencode?"+HubOnDemandQuery, here, hubInitAs("opencode", "2.6.7"))
		got := listedNames(t, readMCP(t, hubPost(h, "opencode?"+HubOnDemandQuery, here, toolsList, "Mcp-Session-Id", w.Header().Get("Mcp-Session-Id"))))
		onDemand(t, initInstructions(t, w.Body.String()), got)
	})
	t.Run("code mode turned off", func(t *testing.T) {
		on = false
		defer func() { on = true }()
		say, got := ask(t, "opencode", here, hubInitAs("opencode", "2.6.7"), false)
		onDemand(t, say, got)
	})
	t.Run("nothing to ask", func(t *testing.T) {
		old := HubFindsFrom
		HubFindsFrom = nil
		defer func() { HubFindsFrom = old }()
		say, got := ask(t, "opencode", here, hubInitAs("opencode", "2.6.7"), false)
		onDemand(t, say, got)
	})

	t.Run("10 tools or fewer", func(t *testing.T) {
		withHub(t, &fakeHub{on: true, tools: map[string][]HubTool{"opencode": manyHubTools(hubOnDemandOver)}})
		one, few := ask(t, "opencode", here, hubInitAs("opencode", "1.19.6"), false)
		two, same := ask(t, "opencode", here, hubInitAs("opencode", "2.6.7"), false)
		if len(few) != hubOnDemandOver+1 || !slices.Equal(few, same) || one != two {
			t.Errorf("OpenCode 1 listed %v, 2 %v\n%s\n%s", few, same, one, two)
		}
	})
}

// An OpenCode 2 on another computer is given its tools on demand: whether
// its user turned code mode off can't be read there.
func TestHubOpenCode2ElsewhereOnDemand(t *testing.T) {
	fresh(t)
	withHub(t, &fakeHub{on: true, tools: map[string][]HubTool{"opencode": manyHubTools(hubOnDemandOver + 2)}})
	on := true
	hubFindsFrom(t, &on)
	r, _ := http.NewRequest(http.MethodPost, "http://127.0.0.1:3425"+HubMCPPath+"opencode", nil)
	r.Header.Set("Mcp-Session-Id", newMCPSession()+".2.6.7")
	for addr, want := range map[string]bool{here: false, "192.168.1.20:50000": true} {
		r.RemoteAddr = addr
		if got := hubOnDemandTo(r, "opencode", hubOnDemandOver+2); got != want {
			t.Errorf("from %s: on demand %v, want %v", addr, got, want)
		}
	}
}

// What an agent that isn't one of hubByVersion is given doesn't change with
// what it says of its version: the same tools and the same words, byte for
// byte, and a session with nothing after it.
func TestHubVersionLeavesOtherAgentsAlone(t *testing.T) {
	fresh(t)
	f := &fakeHub{on: true, tools: map[string][]HubTool{}}
	ids := []string{"", "claude", "codex", "pi", "gemini", "crush", "kilo", "mimocode", "claude-desktop"}
	for _, id := range ids {
		f.tools[id] = manyHubTools(hubOnDemandOver + 2)
	}
	withHub(t, f)
	h := lanGuard(New().Handler())
	all := func(init string) (out []string) {
		for _, id := range ids {
			path := HubMCPPath + id
			if id == "" {
				path = HubMCPAll
			}
			w := hubPostAt(h, path, here, init)
			sid := w.Header().Get("Mcp-Session-Id")
			if strings.Contains(sid, ".") {
				t.Errorf("%q was given the session %s", id, sid)
			}
			out = append(out, w.Body.String(), hubPostAt(h, path, here, toolsList, "Mcp-Session-Id", sid).Body.String())
		}
		return out
	}
	before := all(hubInit)
	on := true
	hubFindsFrom(t, &on)
	for _, init := range []string{hubInitAs("opencode", "2.6.7"), hubInitAs("claude-code", "2.1.314")} {
		if after := all(init); !slices.Equal(before, after) {
			t.Errorf("answered otherwise to %s", init)
		}
	}
}

// The Library names an agent of hubByVersion as searching its tools itself
// while the one installed here does.
func TestHubFindsItselfByVersion(t *testing.T) {
	old := HubFindsFrom
	t.Cleanup(func() { HubFindsFrom = old })
	HubFindsFrom = nil
	if slices.Contains(HubFindsItself(), "opencode") {
		t.Fatal("named with nothing to say its version")
	}
	for _, finds := range []bool{true, false} {
		HubFindsFrom = func(agent, v string) bool { return finds && agent == "opencode" && v == "" }
		if got := HubFindsItself(); slices.Contains(got, "opencode") != finds || !slices.Contains(got, "claude") {
			t.Fatalf("searching %v: %q", finds, got)
		}
	}
}
