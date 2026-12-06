package library

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/wslrun"
)

// wslCheck is a Windows machine with WSL whose running distros are up;
// probes are the distros a command was looked for in, and runs the
// wsl.exe command line of each check started there. The check's run is
// this test binary as the fake server, in mode (MAGPIE_FAKE_MCP: "exit"
// for one that fails), or as the server's own variables say for "".
type wslCheck struct {
	mu     sync.Mutex
	probes []string
	runs   [][]string
	mode   string
}

func fakeWSLCheck(t *testing.T, up ...string) *wslCheck {
	t.Helper()
	sandbox(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	w := &wslCheck{}
	on, run, cmd := wslrun.On, wslrun.Run, wslCommand
	wslrun.On = true
	wslrun.Forget()
	wslrun.Run = func(_ time.Duration, args ...string) ([]byte, error) {
		switch {
		case slices.Equal(args, []string{"-l", "--running", "-q"}):
			return []byte(strings.Join(up, "\n")), nil
		case len(args) > 4 && args[0] == "-d" && args[2] == "-e" && args[4] == "-lc":
			w.mu.Lock()
			w.probes = append(w.probes, args[1])
			w.mu.Unlock()
			return []byte("bin:/home/loong/.nvm/versions/node/v24.9.0/bin/node\npath:/home/loong/.nvm/versions/node/v24.9.0/bin:/usr/bin\nlpath:/usr/bin\nmount:/mnt/c/\n"), nil
		case len(args) > 3 && args[0] == "-d" && args[2] == "--exec":
			return nil, nil // the run in the distro ended
		}
		return nil, errors.New("unexpected wsl.exe " + strings.Join(args, " "))
	}
	wslCommand = func(ctx context.Context, tl wslrun.Tool, args ...string) *exec.Cmd {
		// wsl.exe as magpie starts it, its program swapped for the fake
		c := tl.Command(ctx, args...)
		w.mu.Lock()
		w.runs = append(w.runs, slices.Clone(c.Args))
		mode := w.mode
		w.mu.Unlock()
		c.Err = nil
		c.Path, c.Args = self, []string{self, "-test.run=^TestFakeMCPServer$"}
		if mode != "" {
			c.Path, c.Args = "/usr/bin/env", append([]string{"/usr/bin/env", fakeMode + "=" + mode}, c.Args...)
		}
		return c
	}
	t.Cleanup(func() {
		wslrun.On, wslrun.Run, wslCommand = on, run, cmd
		wslrun.Forget()
	})
	return w
}

// loong on Discord: a server whose command is a program in WSL, given
// only to agents there, was checked on Windows, where it "exited (1)",
// while the agents started it fine. It is checked in their distro, through
// wsl.exe, on the PATH an interactive shell there has (nvm's node).
func TestCheckWSLOnlyServerInItsDistro(t *testing.T) {
	w := fakeWSLCheck(t, "Ubuntu", "Debian")
	s := &Server{Name: "x", Transport: "stdio", Command: "node", Args: []string{"/home/loong/tools/xxx.js"},
		Env: map[string]string{fakeMode: "ok"}, Agents: []string{"claude@wsl:Ubuntu", "codex@wsl:Ubuntu"}}
	h := CheckServer(context.Background(), s)
	if h.State != "ok" || h.Tools != 3 || !slices.Equal(h.Checked, []string{"Ubuntu"}) {
		t.Fatalf("got %+v, want ok with 3 tools, checked in Ubuntu", h)
	}
	if !slices.Equal(w.probes, []string{"Ubuntu"}) || len(w.runs) != 1 {
		t.Fatalf("probes %v, runs %v: want one run, in Ubuntu", w.probes, w.runs)
	}
	r := w.runs[0]
	want := []string{"wsl.exe", "-d", "Ubuntu", "--exec", "/usr/bin/env", "PATH=/home/loong/.nvm/versions/node/v24.9.0/bin:/usr/bin"}
	if len(r) != 9 || !slices.Equal(r[:6], want) || !strings.HasPrefix(r[6], "MAGPIE_WSL_RUN=") ||
		r[7] != "/home/loong/.nvm/versions/node/v24.9.0/bin/node" || r[8] != "/home/loong/tools/xxx.js" {
		t.Fatalf("run %q", r)
	}

	// a distro that isn't running isn't started to check it: the check
	// says it couldn't, not that the server failed
	s.Agents = []string{"claude@wsl:Arch"}
	h = CheckServer(context.Background(), s)
	if h.State != "error" || h.Why != "wsldown" || h.Detail != "Arch" || len(h.Checked) != 0 {
		t.Fatalf("got %+v, want wsldown for Arch", h)
	}
	if slices.Contains(w.probes, "Arch") || len(w.runs) != 1 {
		t.Fatalf("a stopped distro was asked: probes %v, runs %v", w.probes, w.runs)
	}

	// a program the distro hasn't is not found there
	old := wslrun.Run
	wslrun.Run = func(d time.Duration, args ...string) ([]byte, error) {
		if len(args) > 4 && args[4] == "-lc" {
			return []byte("mount:/mnt/c/\n"), nil
		}
		return old(d, args...)
	}
	s.Command, s.Agents = "magpie-no-such-node", []string{"claude@wsl:Debian"}
	if h = CheckServer(context.Background(), s); h.Why != "notfound" || h.Detail != "magpie-no-such-node" || !slices.Equal(h.Checked, []string{"Debian"}) {
		t.Fatalf("got %+v, want notfound in Debian", h)
	}
}

// A server only this machine's agents have is checked here as before,
// WSL never asked; so is a Windows program given to agents in WSL
// (magpie's own image server, which runs on Windows whoever starts it).
func TestCheckWindowsServerHere(t *testing.T) {
	w := fakeWSLCheck(t, "Ubuntu")
	s := fakeStdio(t, "ok", nil)
	s.Agents = []string{"claude", "codex"}
	h := CheckServer(context.Background(), s)
	if h.State != "ok" || h.Tools != 3 || h.Checked != nil {
		t.Fatalf("got %+v, want ok here with nothing named", h)
	}
	for _, c := range []string{`D:\tools\Magpie\magpie-windows-amd64.exe`, `C:/x/npx.cmd`} {
		if got := checkSides(&Server{Transport: "stdio", Command: c, Agents: []string{"claude@wsl:Ubuntu"}}); !slices.Equal(got, []string{""}) {
			t.Errorf("%s: sides %q, want this machine", c, got)
		}
	}
	if len(w.probes) != 0 || len(w.runs) != 0 {
		t.Fatalf("WSL was asked: probes %v, runs %v", w.probes, w.runs)
	}
}

// A server both this machine's agents and a distro's have is checked in
// each place, and a failure says which one failed.
func TestCheckMixedServerEachSide(t *testing.T) {
	if runtime.GOOS == "windows" {
		// the fake server is this test binary, a Windows program here, and
		// one is checked on this machine only (TestCheckWindowsServerHere);
		// the distro's side runs it through /usr/bin/env
		t.Skip("the fake server is a Windows program here")
	}
	w := fakeWSLCheck(t, "Ubuntu")
	s := fakeStdio(t, "ok", nil)
	s.Agents = []string{"claude", "codex@wsl:Ubuntu"}
	h := CheckServer(context.Background(), s)
	if h.State != "ok" || h.Tools != 3 || !slices.Equal(h.Checked, []string{"", "Ubuntu"}) {
		t.Fatalf("got %+v, want ok here and in Ubuntu", h)
	}
	if len(w.runs) != 1 || w.runs[0][2] != "Ubuntu" {
		t.Fatalf("runs %v", w.runs)
	}

	// it fails in WSL only: named as Ubuntu's
	w.mode = "exit"
	h = CheckServer(context.Background(), s)
	if h.State != "error" || h.Why != "exited" || h.Code != 3 || !slices.Equal(h.Checked, []string{"", "Ubuntu"}) {
		t.Fatalf("got %+v, want exited 3 in Ubuntu after ok here", h)
	}

	// it fails here: named as this machine's, before WSL is asked
	w.mode = ""
	runs := len(w.runs)
	bad := *s
	bad.Env = map[string]string{fakeMode: "exit"}
	h = CheckServer(context.Background(), &bad)
	if h.State != "error" || h.Why != "exited" || !slices.Equal(h.Checked, []string{""}) || len(w.runs) != runs {
		t.Fatalf("got %+v (runs %d → %d), want exited here", h, runs, len(w.runs))
	}

	// a distro that isn't running: checked here only, and said so
	s.Agents = []string{"claude", "codex@wsl:Arch"}
	if h = CheckServer(context.Background(), s); h.State != "ok" || !slices.Equal(h.Checked, []string{""}) {
		t.Fatalf("got %+v, want ok here only", h)
	}

	// the agents moving from here into WSL is a check of its own
	a, b := *s, *s
	a.Agents, b.Agents = []string{"claude"}, []string{"claude@wsl:Ubuntu"}
	if healthKey(&a, nil) == healthKey(&b, nil) {
		t.Fatal("a server moved into WSL keeps its check from Windows")
	}
}

// hubWSL saves a library with the router on (or off) holding s, whose
// agents in WSL named in given were given magpie's entry by a sync.
func hubWSL(t *testing.T, on bool, s *Server, given ...string) {
	t.Helper()
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	c := *s
	l.MCPHub, l.MCP, l.Applied = on, []*Server{&c}, map[string]*Applied{}
	for _, id := range given {
		l.Applied[id] = &Applied{MCP: []string{HubEntry}}
	}
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
}

// loong on Discord: with the router on, his agents in WSL were given
// magpie's entry, and the hub started `cmd /c D:\…` and `wsl -d ubuntu …`
// on Windows, where they work; the page checked them in Ubuntu and said
// "can't start: cmd not found · WSL Ubuntu". A server the router gives
// agents in WSL is checked where the hub starts it, on this machine; one
// kept direct, or with the router off, still in their distro.
func TestCheckHubbedServerHere(t *testing.T) {
	w := fakeWSLCheck(t, "Ubuntu", "Debian")
	agents := []string{"claude@wsl:Ubuntu", "codex@wsl:Ubuntu"}
	cmd := &Server{Name: "archery-wos", Transport: "stdio", Command: "cmd",
		Args: []string{"/c", `D:\Software\Tools\AI Toolbox\archery-wos\start.bat`}, Agents: agents}
	wsl := &Server{Name: "coding", Transport: "stdio", Command: "wsl",
		Args: []string{"-d", "ubuntu", "/home/loong/.nvm/versions/node/v24.19.0/bin/node", "/home/loong/coding/index.js"}, Agents: agents}
	for _, s := range []*Server{cmd, wsl} {
		hubWSL(t, true, s, agents...)
		if got := checkSides(s); !slices.Equal(got, []string{""}) {
			t.Errorf("%s through the router: sides %q, want this machine", s.Name, got)
		}
		on := healthKey(s, nil)

		// kept direct: each agent starts it in its distro
		d := *s
		d.Hub = HubDirect
		hubWSL(t, true, &d, agents...)
		if got := checkSides(&d); !slices.Equal(got, []string{"Ubuntu"}) {
			t.Errorf("%s kept direct: sides %q, want Ubuntu", s.Name, got)
		}
		// the router off: the same
		hubWSL(t, false, s, agents...)
		if got := checkSides(s); !slices.Equal(got, []string{"Ubuntu"}) {
			t.Errorf("%s with the router off: sides %q, want Ubuntu", s.Name, got)
		}
		if healthKey(s, nil) == on {
			t.Errorf("%s: the router turned off keeps its check from this machine", s.Name)
		}
	}

	// an agent the router isn't given (one with a magpie entry of its own,
	// one in a distro not synced since the router went on) starts it in
	// its distro still, beside the hub here for the one that is
	cmd.Agents = []string{"claude@wsl:Ubuntu", "codex@wsl:Debian"}
	hubWSL(t, true, cmd, "claude@wsl:Ubuntu")
	if got := checkSides(cmd); !slices.Equal(got, []string{"", "Debian"}) {
		t.Errorf("one agent through the router: sides %q, want here and Debian", got)
	}
	// a library server called magpie is no router entry
	taken := *cmd
	taken.Agents = []string{"claude@wsl:Ubuntu"}
	hubWSL(t, true, &taken, "claude@wsl:Ubuntu")
	mu.Lock()
	l, _ := load()
	l.MCP = append(l.MCP, &Server{Name: HubEntry, Transport: "stdio", Command: "x"})
	_ = l.save()
	mu.Unlock()
	if got := checkSides(&taken); !slices.Equal(got, []string{"Ubuntu"}) {
		t.Errorf("a library server called magpie: sides %q, want Ubuntu", got)
	}

	if runtime.GOOS == "windows" {
		// the fake server is a Windows program here, checked here anyway
		return
	}
	// the check itself: started here, WSL never asked
	s := fakeStdio(t, "ok", nil)
	s.Agents = []string{"claude@wsl:Ubuntu"}
	hubWSL(t, true, s, "claude@wsl:Ubuntu")
	h := CheckServer(context.Background(), s)
	if h.State != "ok" || h.Tools != 3 || h.Checked != nil || len(w.probes) != 0 || len(w.runs) != 0 {
		t.Fatalf("got %+v (probes %v, runs %v), want ok here with WSL not asked", h, w.probes, w.runs)
	}
	s.Hub = HubDirect
	hubWSL(t, true, s, "claude@wsl:Ubuntu")
	h = CheckServer(context.Background(), s)
	if h.State != "ok" || !slices.Equal(h.Checked, []string{"Ubuntu"}) || len(w.runs) != 1 {
		t.Fatalf("got %+v (runs %v), want ok in Ubuntu", h, w.runs)
	}
}

// The whole path: a sync with the router on gives the agents in WSL
// magpie's entry in place of the server, and the check follows it; kept
// direct, the server's own entry goes back to them and the check goes
// back to their distro.
func TestCheckFollowsTheRouterSync(t *testing.T) {
	h := wslSandbox(t)
	sides := func() []string {
		t.Helper()
		on := wslrun.On
		wslrun.On = true
		defer func() { wslrun.On = on }()
		mu.Lock()
		l, err := load()
		mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		return checkSides(l.server("archery-wos"))
	}
	s := Server{Name: "archery-wos", Transport: "stdio", Command: "cmd",
		Args: []string{"/c", `D:\Software\Tools\AI Toolbox\archery-wos\start.bat`}, Agents: []string{wslCodex, wslClaude}}
	if res := ok(t)(SaveServer("", s)); len(res.Problems) != 0 {
		t.Fatalf("problems: %+v", res.Problems)
	}
	if got := sides(); !slices.Equal(got, []string{"Ubuntu-24.04"}) {
		t.Fatalf("router off: sides %q, want the distro", got)
	}
	ok(t)(SetMCPHub(true))
	if c := read(t, filepath.Join(h, ".codex/config.toml")); !strings.Contains(c, "[mcp_servers.magpie]") || strings.Contains(c, "archery-wos") {
		t.Fatalf("codex@wsl isn't given the router in place of the server:\n%s", c)
	}
	if got := sides(); !slices.Equal(got, []string{""}) {
		t.Fatalf("router on: sides %q, want this machine", got)
	}
	ok(t)(ServerHub("archery-wos", true))
	if c := read(t, filepath.Join(h, ".codex/config.toml")); !strings.Contains(c, "[mcp_servers.archery-wos]") {
		t.Fatalf("codex@wsl isn't given the server kept direct:\n%s", c)
	}
	if got := sides(); !slices.Equal(got, []string{"Ubuntu-24.04"}) {
		t.Fatalf("kept direct: sides %q, want the distro", got)
	}
}
