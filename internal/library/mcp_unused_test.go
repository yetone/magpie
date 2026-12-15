package library

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func unusedNames(is []UnusedServer) []string {
	var out []string
	for _, s := range is {
		out = append(out, s.Name)
	}
	slices.Sort(out)
	return out
}

// The Library's MCP servers offered as 30 days unused (gandli on X): only
// one magpie sees every call of, with no call through the router in 30
// days, and not added since. One there before magpie noted when it saw
// each counts from its last call, or from the note's start; one added
// after waits its 30 days whatever its name's calls before. What can't be
// read, or a synced library, offers none.
func TestUnusedServers(t *testing.T) {
	h := hubSandbox(t)
	write(t, filepath.Join(h, ".claude.json"), `{}`)
	ok(t)(SetMCPHub(true))
	web := func(name string) Server {
		return Server{Name: name, Transport: "http", URL: "https://example.com/" + name}
	}
	for _, s := range []Server{web("quiet"), web("busy"), web("never"), web("shut")} {
		ok(t)(SaveServer("", s))
	}
	direct := web("direct")
	direct.Hub = HubDirect
	ok(t)(SaveServer("", direct))
	ok(t)(ServerOn("shut", false))
	proj := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	ok(t)(SaveServer("", web("project")))
	ok(t)(AddProject(proj))
	ok(t)(ProjectServer(proj, "project", []string{"claude"}))
	claude := web("claude")
	claude.Agents = []string{"claude"}
	ok(t)(SaveServer("", claude))
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if r := reachNow(l); !r.hubReady["claude"] {
		t.Fatalf("Claude Code doesn't take the router's entry here: %+v", r.hubReady)
	}

	day := 24 * time.Hour
	now := time.Now()
	old := now.Add(-40 * day)
	last := map[string]time.Time{"quiet": old, "busy": now.Add(-2 * day), "direct": old, "shut": old, "project": old, "claude": old}

	if got := UnusedServers(last, false, false, now); got != nil {
		t.Fatalf("an unread log offered %v", got)
	}
	if got := UnusedServers(last, true, true, now); got != nil {
		t.Fatalf("a synced library offered %v", got)
	}
	got := UnusedServers(last, true, false, now)
	if want := []string{"claude", "quiet"}; !slices.Equal(unusedNames(got), want) {
		t.Fatalf("offered %v, want %v", unusedNames(got), want)
	}
	for _, s := range got {
		if s.Days != 40 || !s.LastUsed.Equal(old) {
			t.Fatalf("%s: %d days, last %v; want 40 and %v", s.Name, s.Days, s.LastUsed, old)
		}
	}

	// a month on: one with no call counts 30 days from the note's start
	later := now.Add(31 * day)
	if got := unusedNames(UnusedServers(last, true, false, later)); !slices.Equal(got, []string{"busy", "claude", "never", "quiet"}) {
		t.Fatalf("a month on: %v", got)
	}

	// taken out and added again by the name: its calls before don't count
	ok(t)(RemoveServer("quiet"))
	ok(t)(SaveServer("", web("quiet")))
	if got := unusedNames(UnusedServers(last, true, false, now.Add(day))); !slices.Equal(got, []string{"claude"}) {
		t.Fatalf("added again: %v", got)
	}

	// a note that can't be read is unknown, and is left as it is
	write(t, seenPath(), "{")
	if got := UnusedServers(last, true, false, now); got != nil {
		t.Fatalf("an unread note offered %v", got)
	}
	if b, _ := os.ReadFile(seenPath()); string(b) != "{" {
		t.Fatalf("the unread note was written over: %s", b)
	}
	os.Remove(seenPath())

	// another computer's agents: synced
	write(t, elsewherePath(), `{"computers":[]}`)
	if got := UnusedServers(last, true, false, now); got != nil {
		t.Fatalf("with another computer's record, offered %v", got)
	}
}

// A Claude Code with an entry called magpie of its own before the router
// was turned on keeps it, so its servers aren't the router's: their calls
// pass magpie by, and a server given to it alone is never offered.
func TestUnusedServersLeaveAnAgentsOwnMagpie(t *testing.T) {
	h := hubSandbox(t)
	write(t, filepath.Join(h, ".claude.json"), `{"mcpServers":{"magpie":{"command":"their-own"}}}`)
	ok(t)(SetMCPHub(true))
	claude := Server{Name: "claude", Transport: "http", URL: "https://example.com/claude", Agents: []string{"claude"}}
	ok(t)(SaveServer("", claude))
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if r := reachNow(l); r.hubReady["claude"] {
		t.Fatal("set up: Claude Code takes the router's entry")
	}
	now := time.Now()
	last := map[string]time.Time{"claude": now.Add(-40 * 24 * time.Hour)}
	if got := UnusedServers(last, true, false, now); len(got) != 0 {
		t.Fatalf("offered %v", unusedNames(got))
	}
}
