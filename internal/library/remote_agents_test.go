package library

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
)

// noDsh is a sandbox with the router on and no DeepSeek Harness: a magpie
// in Docker, as bitxeno303 on X ran it, with dsh on their own computer.
func noDsh(t *testing.T) string {
	t.Helper()
	h := hubSandbox(t)
	if err := os.RemoveAll(filepath.Join(h, ".dsh")); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"dsh", "dsh.exe"} {
		if err := os.Remove(filepath.Join(h, "bin", f)); err != nil {
			t.Fatal(err)
		}
	}
	clear(hereSeen)
	t.Cleanup(func() { clear(hereSeen) })
	if targetByID("dsh") != nil {
		t.Fatal("dsh is still an agent here")
	}
	ok(t)(SetMCPHub(true))
	return h
}

// An agent on another computer connecting to the router at its own
// address is given, the first time, every server on that goes through the
// router, and is listed with the agents that take MCP servers; its tools
// are then the hub's for it, and the CLI can tick a server for it.
func TestRemoteAgentGivenTheRoutersServers(t *testing.T) {
	noDsh(t)
	fake := fakeStdio(t, "ok", nil)
	fake.Agents = []string{"claude"}
	ok(t)(SaveServer("", *fake))
	ok(t)(SaveServer("", Server{Name: "direct", Transport: "stdio", Command: "x", Hub: "direct", Agents: []string{"claude"}}))
	ok(t)(SaveServer("", Server{Name: "off", Transport: "stdio", Command: "x", Hidden: true}))
	h := theHub{}
	ctx := context.Background()
	if got := h.Tools(ctx, "dsh"); len(got) != 0 {
		t.Fatalf("dsh lists %v before it connected", hubNames(got))
	}

	h.Met("dsh")
	mu.Lock()
	l, err := load()
	mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(l.RemoteAgents, []string{"dsh"}) {
		t.Fatalf("remote agents %v", l.RemoteAgents)
	}
	for _, s := range l.MCP {
		if want := s.Name == "fake"; slices.Contains(s.Agents, "dsh") != want {
			t.Errorf("%s given to dsh: %v, want %v (only what goes through the router, and is on)", s.Name, s.Agents, want)
		}
	}
	if got, want := hubNames(h.Tools(ctx, "dsh")), []string{"fake/a", "fake/b", "fake/c"}; !slices.Equal(got, want) {
		t.Fatalf("dsh's tools %v, want %v", got, want)
	}
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(v.Agents, func(a AgentView) bool { return a.ID == "dsh" })
	if i < 0 {
		t.Fatalf("dsh isn't listed: %+v", v.Agents)
	}
	if a := v.Agents[i]; !a.Remote || a.Gone || a.MCP != gateway.HubMCPPath+"dsh" || a.Hub != "on" || a.Name == "" {
		t.Fatalf("dsh listed as %+v", a)
	}
	// the CLI ticks a new server for it, as the page's chips do
	if id, err := Takes("dsh", "mcp"); err != nil || id != "dsh" {
		t.Fatalf("Takes(dsh, mcp) = %q, %v", id, err)
	}
	ok(t)(SaveServer("", Server{Name: "later", Transport: "stdio", Command: "x"}))
	ok(t)(EveryServerAgents([]string{"dsh"}, true))
	mu.Lock()
	l, _ = load()
	mu.Unlock()
	if s := l.server("later"); !slices.Contains(s.Agents, "dsh") {
		t.Fatalf("every server for dsh left out later: %v", s.Agents)
	}
	if s := l.server("direct"); slices.Contains(s.Agents, "dsh") {
		t.Fatalf("every server for dsh gave it direct, which the router doesn't serve: %v", s.Agents)
	}
}

// The servers go to it the first time only: one unticked for it after
// stays so when it connects again, and one ticked for it before (a
// synced library's) is all it is given.
func TestRemoteAgentKeepsWhatTheUserTicked(t *testing.T) {
	noDsh(t)
	ok(t)(SaveServer("", Server{Name: "a", Transport: "stdio", Command: "x", Agents: []string{"claude"}}))
	ok(t)(SaveServer("", Server{Name: "b", Transport: "stdio", Command: "x", Agents: []string{"claude"}}))
	theHub{}.Met("dsh")
	ok(t)(ServerAgents("a", []string{"claude"}))
	theHub{}.Met("dsh")
	mu.Lock()
	l, _ := load()
	mu.Unlock()
	if s := l.server("a"); slices.Contains(s.Agents, "dsh") {
		t.Fatalf("a, unticked for dsh, was given it again: %v", s.Agents)
	}

	l2 := &Library{MCP: []*Server{{Name: "a", Agents: []string{"dsh"}}, {Name: "b"}}}
	l2.meetRemote("dsh")
	if !slices.Equal(l2.RemoteAgents, []string{"dsh"}) || len(l2.MCP[1].Agents) != 0 {
		t.Fatalf("with a ticked for it already: remote %v, b's agents %v", l2.RemoteAgents, l2.MCP[1].Agents)
	}
}

// Only an agent magpie knows by its very id, that isn't on this computer,
// with the router on, is met: an agent here, an unknown name, an alias, a
// WSL agent's or a profile's id, and any agent while the router is off are
// recorded as nothing.
func TestRemoteAgentOnlyAKnownOneNotHere(t *testing.T) {
	noDsh(t)
	ok(t)(SaveServer("", Server{Name: "a", Transport: "stdio", Command: "x", Agents: []string{"codex"}}))
	for _, id := range []string{"claude", "nope", "deepseek-harness", "codex@wsl:Ubuntu", "hermes#coder", "../x"} {
		theHub{}.Met(id)
	}
	ok(t)(SetMCPHub(false))
	theHub{}.Met("dsh")
	mu.Lock()
	l, _ := load()
	mu.Unlock()
	if len(l.RemoteAgents) != 0 || !slices.Equal(l.server("a").Agents, []string{"codex"}) {
		t.Fatalf("remote agents %v, a's agents %v", l.RemoteAgents, l.server("a").Agents)
	}
}

// remoteClockAt holds the clock RemoteSeen is read and written by, at *now.
func remoteClockAt(t *testing.T, now *time.Time) {
	t.Helper()
	was := remoteNow
	remoteNow = func() time.Time { return *now }
	t.Cleanup(func() { remoteNow = was })
}

// remoteListed is whether the Library lists id as a remote agent, as the
// page and the CLI's Takes ask.
func remoteListed(t *testing.T, id string) bool {
	t.Helper()
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	in := slices.ContainsFunc(v.Agents, func(a AgentView) bool { return a.ID == id && a.Remote })
	if r := isRemote(id); r != in {
		t.Fatalf("%s listed %v, but isRemote says %v", id, in, r)
	}
	return in
}

func remoteSaved(t *testing.T) *Library {
	t.Helper()
	mu.Lock()
	defer mu.Unlock()
	l, err := readSaved()
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// 五斤二十一 on Discord: a client that once tried every agent's address
// left a chip of each for good. One not seen for remoteFor is no longer
// listed; one that keeps connecting (weekly, or less often than daily
// writes) stays, a connection within remoteTouch writes nothing, and one
// back after it went is met anew, given the router's servers again.
func TestRemoteAgentNotSeenForAMonthGoes(t *testing.T) {
	noDsh(t)
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	remoteClockAt(t, &now)
	ok(t)(SaveServer("", Server{Name: "a", Transport: "stdio", Command: "x", Agents: []string{"claude"}}))
	theHub{}.Met("dsh")
	if got := remoteSaved(t).RemoteSeen["dsh"]; got != "2026-11-01T12:00:00Z" {
		t.Fatalf("dsh's stamp %q", got)
	}
	// within a day it is written no more: library.json is the hub's
	// Version, which tells every client to list its tools again
	b, _ := os.ReadFile(path())
	now = now.Add(remoteTouch - time.Minute)
	theHub{}.Met("dsh")
	if c, _ := os.ReadFile(path()); string(c) != string(b) {
		t.Fatal("a connection an hour after the last wrote library.json")
	}
	// weekly, for long
	for range 8 {
		now = now.Add(7 * 24 * time.Hour)
		theHub{}.Met("dsh")
		if !remoteListed(t, "dsh") {
			t.Fatalf("dsh, connecting weekly, isn't listed at %s", now)
		}
	}
	last := now
	ok(t)(ServerAgents("a", []string{"claude"})) // unticked for it
	now = last.Add(remoteFor - time.Hour)
	if !remoteListed(t, "dsh") {
		t.Fatal("dsh went before a month without it")
	}
	now = last.Add(remoteFor)
	if remoteListed(t, "dsh") {
		t.Fatal("dsh is listed a month after it last connected")
	}
	// back: met anew, as the first time
	theHub{}.Met("dsh")
	if !remoteListed(t, "dsh") {
		t.Fatal("dsh, back, isn't listed")
	}
	if l := remoteSaved(t); !slices.Contains(l.server("a").Agents, "dsh") || l.RemoteSeen["dsh"] != now.Format(time.RFC3339) {
		t.Fatalf("dsh back: a's agents %v, stamp %q", l.server("a").Agents, l.RemoteSeen["dsh"])
	}
}

// One recorded before stamps were is taken as seen when magpie was
// updated: listed until a month after that, neither dropped at once nor
// kept for good. A stamp that can't be read is unknown, never gone, and
// the library is read all the same.
func TestRemoteAgentRecordedBeforeStamps(t *testing.T) {
	noDsh(t)
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	remoteClockAt(t, &now)
	ok(t)(SaveServer("", Server{Name: "a", Transport: "stdio", Command: "x", Agents: []string{"dsh"}}))
	// as a magpie before RemoteSeen wrote it, with a stamp that can't be
	// read beside
	var raw map[string]any
	b, _ := os.ReadFile(path())
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	raw["remoteAgents"] = []string{"dsh", "kimi"}
	raw["remoteSeen"] = map[string]string{"kimi": "last week"}
	b, _ = json.Marshal(raw)
	if err := os.WriteFile(path(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if !remoteListed(t, "dsh") || !remoteListed(t, "kimi") {
		t.Fatal("recorded before stamps, dropped at once")
	}
	// the update's first write keeps when it was
	ok(t)(SaveServer("", Server{Name: "b", Transport: "stdio", Command: "x"}))
	if l := remoteSaved(t); l.RemoteSeen["dsh"] != "2026-12-05T09:00:00Z" || l.RemoteSeen["kimi"] != "2026-12-05T09:00:00Z" {
		t.Fatalf("stamps written %v", l.RemoteSeen)
	}
	now = now.Add(remoteFor - time.Hour)
	if !remoteListed(t, "dsh") {
		t.Fatal("dsh went within a month of the update")
	}
	now = now.Add(time.Hour)
	if remoteListed(t, "dsh") || remoteListed(t, "kimi") {
		t.Fatal("recorded before stamps, kept a month after the update")
	}
	// another's connection takes them out, ticks and all, and that one
	// is met anew
	theHub{}.Met("kimi")
	if l := remoteSaved(t); !slices.Equal(l.RemoteAgents, []string{"kimi"}) || slices.Contains(l.server("a").Agents, "dsh") || l.RemoteSeen["dsh"] != "" {
		t.Fatalf("dsh, gone, still in the file: %v, a's agents %v, %v", l.RemoteAgents, l.server("a").Agents, l.RemoteSeen)
	}
	if !remoteListed(t, "kimi") {
		t.Fatal("kimi, back, isn't listed")
	}
}

// The page's Remove takes a remote agent off at once, its ticks with it;
// it is recorded again, as new, when it connects again. One that isn't a
// remote agent is refused, and a library that can't be read is left as
// it is: unknown, never empty.
func TestForgetRemoteAgent(t *testing.T) {
	noDsh(t)
	ok(t)(SaveServer("", Server{Name: "a", Transport: "stdio", Command: "x", Agents: []string{"claude"}}))
	theHub{}.Met("dsh")
	if !remoteListed(t, "dsh") {
		t.Fatal("dsh isn't listed")
	}
	ok(t)(ForgetRemote("dsh"))
	l := remoteSaved(t)
	if len(l.RemoteAgents) != 0 || len(l.RemoteSeen) != 0 || slices.Contains(l.server("a").Agents, "dsh") || !slices.Contains(l.server("a").Agents, "claude") {
		t.Fatalf("after Remove: remote %v, seen %v, a's agents %v", l.RemoteAgents, l.RemoteSeen, l.server("a").Agents)
	}
	if remoteListed(t, "dsh") {
		t.Fatal("dsh is listed after Remove")
	}
	if _, err := ForgetRemote("dsh"); err == nil {
		t.Fatal("dsh removed twice")
	}
	if _, err := ForgetRemote("claude"); err == nil {
		t.Fatal("an agent on this computer removed as a remote one")
	}
	theHub{}.Met("dsh")
	if l := remoteSaved(t); !slices.Equal(l.RemoteAgents, []string{"dsh"}) || !slices.Contains(l.server("a").Agents, "dsh") {
		t.Fatalf("dsh connecting again: remote %v, a's agents %v", l.RemoteAgents, l.server("a").Agents)
	}

	bad := []byte("{\"remoteAgents\": [\"dsh\"], ")
	if err := os.WriteFile(path(), bad, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ForgetRemote("dsh"); err == nil {
		t.Fatal("removed from a library that can't be read")
	}
	theHub{}.Met("kimi")
	if b, _ := os.ReadFile(path()); string(b) != string(bad) {
		t.Fatalf("a library that can't be read was written over: %s", b)
	}
}
