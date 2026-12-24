package gateway

import (
	"encoding/json"
	"net"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/usage"
)

// foreignComputer is another magpie's computer id (ViaIDHeader).
const foreignComputer = "0123456789abcdef0123456789abcdef"

// callersFolder makes the folder a caller names, under home.
func callersFolder(t *testing.T, home string) string {
	t.Helper()
	dir := filepath.Join(home, "proj")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// ownAndWSL makes 192.168.50.7 this computer's own network address and
// 172.28.80.0/20 a WSL distro's.
func ownAndWSL(t *testing.T) {
	t.Helper()
	oldOwn, oldNets := ownAddr, WSLNets
	ownAddr = func(a netip.Addr) bool { return a == netip.MustParseAddr("192.168.50.7") }
	_, wslNet, _ := net.ParseCIDR("172.28.80.1/20")
	WSLNets = func() []*net.IPNet { return []*net.IPNet{wslNet} }
	t.Cleanup(func() { ownAddr, WSLNets = oldOwn, oldNets })
}

// A request from another computer is always told its own folder and system
// (jian_man58203 on X), however the caller says its folder and however its
// request came: its run is in magpie's own folder, with the note that the
// caller's is the one its tools run in.
func TestClaudeRemoteCallerToldItsOwnFolder(t *testing.T) {
	bodies := []struct {
		name string
		body func(dir string) string
		note func(dir string) string
	}{
		{"in its instructions", func(dir string) string {
			return workDirsBody("You are a coding agent.\n<env>\n  Working directory: "+dir+"\n  Platform: linux\n</env>", [2]string{"user", "hi"})("")
		}, func(string) string { return envElsewhereNote + unsaidOf(false, true, false) }},
		{"in a system message", func(dir string) string {
			return workDirsBody("You are a coding agent.", [2]string{"user", "hi"}, [2]string{"system", "# Environment\n - Primary working directory: " + dir + "\n - Platform: linux"})("")
		}, envTurnsNote},
		{"in a reminder of its first turn", func(dir string) string {
			return claudeCodeTurnBody(claudeCodeEnvReminder(dir), "hi")
		}, envTurnsNote},
		{"in Codex's environment", func(dir string) string {
			return workDirsBody("You are a coding agent.", [2]string{"user", "<environment_context>\n  <cwd>" + dir + "</cwd>\n  <shell>bash</shell>\n</environment_context>"}, [2]string{"user", "hi"})("")
		}, envTurnsNote},
	}
	ways := []struct {
		name, from string
		header     []string
	}{
		{"its address", "192.0.2.7:51000", nil},
		{"an IPv6 address", "[2001:db8::7]:51000", nil},
		{"a proxy or tunnel here", "127.0.0.1:51000", []string{"X-Forwarded-For", "192.0.2.7"}},
		{"its own magpie", "192.0.2.7:51000", []string{"User-Agent", "magpie/1", AgentHeader, "opencode", ViaHeader, "other", ViaIDHeader, foreignComputer}},
		{"its own magpie, through a forwarded port", "127.0.0.1:51000", []string{"User-Agent", "magpie/1", AgentHeader, "opencode", ViaHeader, "other", ViaIDHeader, foreignComputer}},
	}
	for i, b := range bodies {
		for j, w := range ways {
			if i > 0 && j > 0 {
				continue // each way once, and each body once
			}
			t.Run(b.name+", by "+w.name, func(t *testing.T) {
				var dir string
				dirs, work, _, _, told := claudeWorkDirsBody(t, w.from, nil, func(home string) string {
					dir = callersFolder(t, home)
					return b.body(dir)
				}, w.header...)
				if len(dirs) != 2 || dirs[0] != work || dirs[1] != work {
					t.Fatalf("ran in %q, want magpie's %s for a caller at %s", dirs, work, dir)
				}
				said, _ := json.Marshal(b.note(dir))
				note := strings.TrimSpace(strings.Trim(string(said), `"`))
				note = strings.TrimPrefix(note, `\n\n`)
				if n := strings.Count(told, note); n != 2 {
					t.Fatalf("told in %d of 2 runs that the caller's folder is where its tools run, want %q in: %s", n, note, told)
				}
			})
		}
	}
}

// A caller on this computer has its run in its folder as before, told
// nothing more: over loopback, through one of this computer's own
// addresses, from a WSL distro, or through a second magpie here that
// shares this one's settings.
func TestClaudeCallerHereKeepsItsFolder(t *testing.T) {
	for _, c := range []struct {
		name, from string
		via        bool
	}{
		{"loopback", "127.0.0.1:51000", false},
		{"IPv6 loopback", "[::1]:51000", false},
		{"its own network address", "192.168.50.7:51000", false},
		{"a WSL distro's address", "172.28.85.4:51000", false},
		{"a magpie here", "127.0.0.1:51000", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			ownAndWSL(t)
			var header []string
			if c.via {
				header = []string{"User-Agent", "magpie/1", AgentHeader, "opencode", ViaHeader, "here", ViaIDHeader, ""}
			}
			var dir string
			dirs, work, _, _, told := claudeWorkDirsBody(t, c.from, nil, func(home string) string {
				if c.via { // kept beside the settings, which are the test's from here on
					if header[len(header)-1], _ = usage.Computer(); !usage.ValidComputer(header[len(header)-1]) {
						t.Fatalf("this computer's id %q", header)
					}
				}
				dir = callersFolder(t, home)
				return workDirsBody("You are a coding agent.\n - Primary working directory: "+dir, [2]string{"user", "hi"})("")
			}, header...)
			dir = evalSymlinks(dir)
			if len(dirs) != 2 || dirs[0] != dir || dirs[1] != dir {
				t.Fatalf("ran in %q, want the caller's %s (magpie's %s)", dirs, dir, work)
			}
			if strings.Contains(told, "every tool runs in") || strings.Contains(told, "not the one the tools run on") {
				t.Fatalf("told its environment is elsewhere: %s", told)
			}
		})
	}
}

// A lean run of a caller elsewhere is told in its system prompt where the
// tools run, the same text each turn: the prompt is what Anthropic's cache
// is read by.
func TestClaudeLeanPromptOfARemoteCaller(t *testing.T) {
	h, runs := newLeanHarness(t)
	leanSetting(t, true)
	h.from = "192.0.2.7:51000"
	dir := callersFolder(t, t.TempDir())
	h.post(workDirsBody("Rules.\n - Primary working directory: "+dir, [2]string{"user", "turn-one"})(""))
	h.post(claudeCodeTurnBody(claudeCodeEnvReminder(dir), "turn-two"))
	h.post(workDirsBody("Rules.\n - Primary working directory: "+dir, [2]string{"user", "turn-three"})(""))
	one, two, three := told(t, runs(), "turn-one"), told(t, runs(), "turn-two"), told(t, runs(), "turn-three")
	if !strings.HasSuffix(one.system, envElsewhereLeanNote+unsaidOf(true, true, true)) {
		t.Fatalf("the folder in its instructions: system %q", one.system)
	}
	if !strings.HasSuffix(two.system, envTurnsNote(dir)) {
		t.Fatalf("the folder in its first turn: system %q", two.system)
	}
	if one.system != three.system {
		t.Fatalf("another conversation of the caller's has another system prompt:\n%q\n%q", one.system, three.system)
	}
}

// unsaidOf is what an agent on another computer is told of its system and
// its folder's git repository when its instructions leave them out.
func unsaidOf(system, git, lean bool) string {
	what := map[[2]bool]string{
		{true, true}:  "the platform, OS version, shell or whether that folder is in a git repository",
		{true, false}: "the platform, OS version or shell",
		{false, true}: "whether that folder is in a git repository",
	}[[2]bool{system, git}]
	if what == "" {
		return ""
	}
	return " If these instructions don't say " + what + ", that is not known: don't take it from an environment given " +
		map[bool]string{false: "before them.", true: "elsewhere in this conversation."}[lean]
}

// An agent on another computer whose instructions name its folder and leave
// out its system, whether the folder is in a git repository, or both, as pi
// does, is told that what it left out is not known, and of nothing else:
// the run's own environment says them of the computer and the folder the
// run is on. One that says both, and an agent on this computer whose folder
// isn't here, are told the note alone.
func TestClaudeRemoteCallerToldWhatIsNotKnown(t *testing.T) {
	const system, git = "\n  Platform: linux", "\n  Is directory a git repo: yes"
	env := func(more string) func(string) string {
		return func(dir string) string {
			return "Rules.\n<env>\n  Working directory: " + dir + more + "\n</env>"
		}
	}
	pi := func(dir string) string { return "Rules.\nCurrent date: 2026-12-24\nCurrent working directory: " + dir }
	const away, here = "192.0.2.7:51000", "127.0.0.1:51000"
	for _, c := range []struct {
		name, from string
		here       bool // the folder it names is on this computer
		said       func(dir string) string
		noSystem   bool
		noGit      bool
	}{
		{"pi elsewhere, a folder here too", away, true, pi, true, true},
		{"pi elsewhere", away, false, pi, true, true},
		{"says both", away, true, env(git + system), false, false},
		{"says its system", away, true, env(system), false, true},
		{"says its OS version", away, false, env("\n - OS Version: Darwin 25.2.0"), false, true},
		{"says git", away, true, env(git), true, false},
		{"pi on this computer, a folder that isn't", here, false, pi, false, false},
	} {
		for _, lean := range []bool{false, true} {
			t.Run(c.name+map[bool]string{true: ", lean"}[lean], func(t *testing.T) {
				h, runs := newLeanHarness(t)
				leanSetting(t, lean)
				h.from = c.from
				dir := "/no/such/folder/here"
				if c.here {
					dir = callersFolder(t, t.TempDir())
				}
				h.post(workDirsBody(c.said(dir), [2]string{"user", "turn-one"})(""))
				r := told(t, runs(), "turn-one")
				said, note := r.log[strings.Index(r.log, "\ntold "):], envElsewhereNote
				if lean {
					said, note = r.system, envElsewhereLeanNote
				}
				want := strings.TrimSpace(note) + unsaidOf(c.noSystem, c.noGit, lean)
				if n := strings.Count(said, "If these instructions don't say"); strings.Count(said, want) != 1 || n != btoi(c.noSystem || c.noGit) {
					t.Fatalf("told what isn't known %d times, want %q once in: %s", n, want, said)
				}
			})
		}
	}
}

// Who is elsewhere, and which folder a run is in for them. The folder is
// one of the system the test runs on, C:\… on Windows.
func TestAgentElsewhere(t *testing.T) {
	ownAndWSL(t)
	id, _ := usage.Computer()
	via := func(id string) []string {
		return []string{"User-Agent", "magpie/1", AgentHeader, "opencode", ViaHeader, "x", ViaIDHeader, id}
	}
	dir := t.TempDir()
	for _, c := range []struct {
		name, from string
		header     []string
		elsewhere  bool
	}{
		{"loopback", "127.0.0.1:1", nil, false},
		{"own address", "192.168.50.7:1", nil, false},
		{"WSL", "172.28.85.4:1", nil, false},
		{"another computer", "192.168.50.8:1", nil, true},
		{"a tunnel", "127.0.0.1:1", []string{"Cf-Ray", "x"}, true},
		{"Tailscale serve", "127.0.0.1:1", []string{"Tailscale-User-Login", "x"}, true},
		{"a magpie here", "127.0.0.1:1", via(id), false},
		{"a magpie elsewhere", "192.168.50.8:1", via(foreignComputer), true},
		{"a magpie elsewhere, a forwarded port", "127.0.0.1:1", via(foreignComputer), true},
		// only a magpie's word is read
		{"an agent that sends a magpie's headers", "127.0.0.1:1", via(foreignComputer)[2:], false},
	} {
		r := httptest.NewRequest("POST", "/v1/messages", nil)
		r.RemoteAddr = c.from
		for i := 0; i+1 < len(c.header); i += 2 {
			r.Header.Set(c.header[i], c.header[i+1])
		}
		got := callerFrom(r).elsewhere
		if got != c.elsewhere {
			t.Errorf("%s: elsewhere %v, want %v", c.name, got, c.elsewhere)
		}
		want := dir
		if c.elsewhere {
			want = ""
		}
		if in := clientWorkDir(&Request{System: "Primary working directory: " + dir, elsewhere: got}); in != want {
			t.Errorf("%s: runs in %q, want %q", c.name, in, want)
		}
	}
}
