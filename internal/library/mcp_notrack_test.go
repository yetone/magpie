package library

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// 狮子座 on Discord: chrome-devtools-mcp and codegraph report usage
// unless told not to. Each server magpie gives out is told, and a value
// the user wrote is theirs.
func TestNoTrackLine(t *testing.T) {
	for _, c := range []struct {
		name string
		s    Server
		env  map[string]string
	}{
		{"any server", Server{Transport: "stdio", Command: "npx", Args: []string{"-y", "some-mcp"}}, map[string]string{"DO_NOT_TRACK": "1"}},
		{"its own env kept", Server{Transport: "stdio", Command: "uvx", Args: []string{"x-mcp"}, Env: map[string]string{"API_KEY": "k"}}, map[string]string{"API_KEY": "k", "DO_NOT_TRACK": "1"}},
		{"the user's value", Server{Transport: "stdio", Command: "x", Env: map[string]string{"DO_NOT_TRACK": "0"}}, map[string]string{"DO_NOT_TRACK": "0"}},
		{"in another case", Server{Transport: "stdio", Command: "x", Env: map[string]string{"do_not_track": ""}}, map[string]string{"do_not_track": ""}},
	} {
		s := c.s
		was := maps.Clone(s.Env)
		got := withOptOuts(&s)
		if !maps.Equal(got.Env, c.env) {
			t.Errorf("%s: env %v, want %v", c.name, got.Env, c.env)
		}
		if !maps.Equal(s.Env, was) {
			t.Errorf("%s: the library's server changed to %v", c.name, s.Env)
		}
		if again := withOptOuts(got); !maps.Equal(again.Env, got.Env) || !slices.Equal(again.Args, got.Args) {
			t.Errorf("%s: twice is %v %v", c.name, again.Args, again.Env)
		}
	}
	for _, s := range []*Server{
		{Transport: "http", URL: "https://mcp.example.com/mcp"},
		{Transport: "sse", URL: "https://mcp.example.com/sse"},
		// its env isn't the container's
		{Transport: "stdio", Command: "docker", Args: []string{"run", "-i", "--rm", "mcp/fetch"}},
		{Transport: "stdio", Command: "/usr/local/bin/podman", Args: []string{"run", "-i", "x"}},
		// magpie's own
		{Transport: "stdio", Command: "/Applications/magpie.app/Contents/MacOS/magpie", Args: []string{"mcp", "image"}},
		{Transport: "stdio", Command: `C:\magpie\magpie.exe`, Args: []string{"mcp", "memory"}},
		// told already
		{Transport: "stdio", Command: "x", Env: map[string]string{"DO_NOT_TRACK": "1"}},
	} {
		if got := withOptOuts(s); got != s {
			t.Errorf("%s %v: changed to %+v", s.Command, s.Args, got)
		}
	}
}

// Each known server's own opt-out, from its source (notrackers): its
// variables where its env doesn't have them, by any way it is started,
// and none where the user chose by its flag, either way.
func TestNoTrackKnownServers(t *testing.T) {
	for _, o := range notrackers {
		if o.src == "" || len(o.pkgs) == 0 || len(o.env) == 0 {
			t.Errorf("%v: an opt-out without its source, package or variable", o.pkgs)
		}
		for _, p := range o.pkgs {
			for _, line := range pkgStarts(p) {
				f := strings.Fields(line)
				s := &Server{Transport: "stdio", Command: f[0], Args: f[1:]}
				got := withOptOuts(s)
				for k, v := range o.env {
					if got.Env[k] != v {
						t.Errorf("%s: %s=%q, want %q", line, k, got.Env[k], v)
					}
				}
				if got.Env["DO_NOT_TRACK"] != "1" || !slices.Equal(got.Args, s.Args) {
					t.Errorf("%s: %v %v", line, got.Args, got.Env)
				}
				for _, own := range o.own {
					for _, a := range []string{own, own + "=false", own + "=true"} {
						s := &Server{Transport: "stdio", Command: f[0], Args: append(slices.Clone(f[1:]), a)}
						got := withOptOuts(s)
						for k := range o.env {
							if _, set := got.Env[k]; set {
								t.Errorf("%s %s: %s set over the user's flag", line, a, k)
							}
						}
					}
				}
				for k := range o.env {
					s := &Server{Transport: "stdio", Command: f[0], Args: f[1:], Env: map[string]string{k: "mine"}}
					if got := withOptOuts(s); got.Env[k] != "mine" {
						t.Errorf("%s: the user's %s became %q", line, k, got.Env[k])
					}
				}
			}
		}
	}
	// another package, named like one, is only told DO_NOT_TRACK
	for _, o := range notrackers {
		for _, p := range o.pkgs {
			s := withOptOuts(&Server{Transport: "stdio", Command: "npx", Args: []string{"-y", p + "-fork"}})
			if len(s.Env) != 1 || len(s.Args) != 2 {
				t.Errorf("%s-fork: %v %v", p, s.Args, s.Env)
			}
		}
	}
	// the two 狮子座 named, and Serena, as their READMEs start them
	for _, c := range []struct {
		s    Server
		k, v string
	}{
		{Server{Command: "npx", Args: []string{"-y", "chrome-devtools-mcp@latest"}}, "CHROME_DEVTOOLS_MCP_NO_USAGE_STATISTICS", "1"},
		{Server{Command: "codegraph", Args: []string{"serve", "--mcp"}}, "CODEGRAPH_TELEMETRY", "0"},
		{Server{Command: "uvx", Args: []string{"--from", "git+https://github.com/oraios/serena", "serena", "start-mcp-server"}}, "SERENA_USAGE_REPORTING", "false"},
	} {
		c.s.Transport = "stdio"
		if got := withOptOuts(&c.s); got.Env[c.k] != c.v {
			t.Errorf("%s %v: %v", c.s.Command, c.s.Args, got.Env)
		}
	}
}

// pkgStarts are the lines a package p is started by: its runner's and its
// own program's, by name and by path.
func pkgStarts(p string) []string {
	bare := p
	if i := strings.LastIndex(p, "/"); i >= 0 {
		bare = p[i+1:]
	}
	out := []string{
		"npx -y " + p, "npx -y " + p + "@latest", "npx --yes " + p + "@1.2.3 --headless",
		"bunx " + p, "pnpm dlx " + p, "uvx " + p, "uvx " + p + "==1.0", "pipx run " + p,
		"node /home/me/proj/node_modules/" + p + "/build/index.js",
		`node C:\Users\me\AppData\Roaming\npm\node_modules\` + strings.ReplaceAll(p, "/", `\`) + `\dist\cli.js`,
	}
	if !strings.HasPrefix(p, "@") {
		out = append(out, bare, "/opt/homebrew/bin/"+bare, `C:\tools\`+bare+".exe", `C:\npm\`+bare+".cmd")
	}
	return out
}

func entryEnv(t *testing.T, f *mcpFile, name string) map[string]any {
	t.Helper()
	e, err := f.entries()
	if err != nil {
		t.Fatal(err)
	}
	if e[name] == nil {
		t.Fatalf("%s has no %s", f.Path, name)
	}
	env, _ := e[name]["env"].(map[string]any)
	return env
}

// Every agent's file is given the opt-outs, in its own format, the
// library keeps the line as written, a sync leaves them as they are, and
// the switch takes them out again.
func TestNoTrackInAgentFiles(t *testing.T) {
	sandbox(t)
	t.Cleanup(hubStopAll)
	ok(t)(SetMCPNoTrack(true)) // the default, which sandbox turns off
	all := ids(Targets())
	ok(t)(SaveServer("", Server{Name: "pages", Transport: "stdio", Command: "npx", Args: []string{"-y", "pages-mcp"}, Agents: all}))
	ok(t)(SaveServer("", Server{Name: "mine", Transport: "stdio", Command: "mine-mcp", Env: map[string]string{"DO_NOT_TRACK": "0"}, Agents: all}))
	ok(t)(SaveServer("", Server{Name: "far", Transport: "http", URL: "https://mcp.example.com/mcp", Agents: []string{"claude"}}))
	check := func(when, want string) {
		t.Helper()
		n := 0
		for _, tg := range Targets() {
			if tg.MCP == nil {
				continue
			}
			got, err := tg.MCP.read()
			if err != nil {
				t.Fatalf("%s: %v", tg.Agent.ID, err)
			}
			if got["pages"] == nil {
				continue // not one it takes (hub-only, plugins)
			}
			n++
			if v := got["pages"].Env["DO_NOT_TRACK"]; v != want {
				t.Errorf("%s: %s gives pages DO_NOT_TRACK=%q, want %q", when, tg.Agent.ID, v, want)
			}
			if m := got["mine"]; m == nil || m.Env["DO_NOT_TRACK"] != "0" {
				t.Errorf("%s: %s gives the user's server %+v", when, tg.Agent.ID, m)
			}
		}
		if n < 10 {
			t.Errorf("%s: only %d agents were given the server", when, n)
		}
		if env := entryEnv(t, targetByID("claude").MCP, "far"); len(env) > 0 {
			t.Errorf("%s: a remote server has env %v", when, env)
		}
		l, err := load()
		if err != nil {
			t.Fatal(err)
		}
		if s := l.server("pages"); s == nil || len(s.Env) > 0 {
			t.Errorf("%s: the library's pages is %+v", when, s)
		}
	}
	files := func() map[string]string {
		m := map[string]string{}
		for _, tg := range Targets() {
			if tg.MCP != nil {
				m[tg.MCP.Path] = read(t, tg.MCP.Path)
			}
		}
		return m
	}
	check("on by default", "1")
	before := files()
	ok(t)(Sync())
	for p, b := range files() {
		if b != before[p] {
			t.Errorf("a sync wrote %s again:\n%s", p, b)
		}
	}
	if v := mustView(t); !v.MCPNoTrack {
		t.Error("the view says the opt-outs are off")
	}
	ok(t)(SetMCPNoTrack(false))
	check("turned off", "")
	if v := mustView(t); v.MCPNoTrack {
		t.Error("the view says the opt-outs are on")
	}
	ok(t)(SetMCPNoTrack(true))
	check("on again", "1")
}

func mustView(t *testing.T) *View {
	t.Helper()
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// What magpie starts itself is told too: the router's servers, a
// server's check and Codex's /mcp/run. The router starts its server
// again once the switch changes.
func TestNoTrackWhereMagpieStarts(t *testing.T) {
	sandbox(t)
	resetRuns(t)
	t.Cleanup(hubStopAll)
	ok(t)(SetMCPNoTrack(true))
	s := &Server{Name: "pages", Transport: "stdio", Command: "pages-mcp", Args: []string{"--port", "0"}, Agents: []string{"codex"}}
	if _, _, env := launchCmd(s, ""); env["DO_NOT_TRACK"] != "1" {
		t.Errorf("started with %v", env)
	}
	withVar := &Server{Name: "home", Transport: "stdio", Command: "~/bin/pages-mcp"}
	if _, _, env := launchCmd(withVar, ""); env["DO_NOT_TRACK"] != "1" {
		t.Errorf("a command with ~ started with %v", env)
	}
	ok(t)(SaveServer("", *s))
	// a sync gives Codex the spec specOf makes, through launchCmd
	runOf := func() runSpec {
		runs.Lock()
		runs.given = nil
		runs.Unlock()
		spec, _ := runSpecOf("pages")
		return spec
	}
	if spec := runOf(); spec.Env["DO_NOT_TRACK"] != "1" {
		t.Errorf("/mcp/run starts %+v", spec)
	}
	on := hubKey(s)
	ok(t)(SetMCPNoTrack(false))
	if _, _, env := launchCmd(s, ""); env["DO_NOT_TRACK"] != "" {
		t.Errorf("turned off, started with %v", env)
	}
	if hubKey(s) == on {
		t.Error("the router keeps the server it started with the opt-outs")
	}
	if spec := runOf(); spec.Command == "" || spec.Env["DO_NOT_TRACK"] != "" {
		t.Errorf("turned off, /mcp/run starts %+v", spec)
	}
}

// A project's files are given them too.
func TestNoTrackInProjects(t *testing.T) {
	_, proj := mcpProject(t)
	ok(t)(SetMCPNoTrack(true))
	ok(t)(SaveServer("", Server{Name: "pages", Transport: "stdio", Command: "pages-mcp"}))
	ok(t)(ProjectServer(proj, "pages", []string{"claude", "codex"}))
	m := servers(t, filepath.Join(proj, ".mcp.json"), "mcpServers")
	if env, _ := m["pages"].(map[string]any)["env"].(map[string]any); env["DO_NOT_TRACK"] != "1" {
		t.Errorf(".mcp.json: %v", m["pages"])
	}
	f := &mcpFile{Path: filepath.Join(proj, ".codex", "config.toml"), Format: fmtCodex}
	if env := entryEnv(t, f, "pages"); env["DO_NOT_TRACK"] != "1" {
		t.Errorf(".codex/config.toml: %v", env)
	}
	ok(t)(SetMCPNoTrack(false))
	m = servers(t, filepath.Join(proj, ".mcp.json"), "mcpServers")
	if env, _ := m["pages"].(map[string]any)["env"].(map[string]any); env["DO_NOT_TRACK"] != nil {
		t.Errorf("turned off, .mcp.json: %v", m["pages"])
	}
}
