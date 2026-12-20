package library

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/netproxy"
)

// stableMagpie is the path selfExe gives in these tests: the one that
// stays put across updates (update.Program).
const stableMagpie = "/opt/magpie/bin/magpie"

// codexProxyEnv has Codex read env alone for its proxy (and no system
// proxy) until the test ends, the real check standing in for the tests'
// "never" (main_test.go).
func codexProxyEnv(t *testing.T, env map[string]string) {
	t.Helper()
	was, exe := codexProxied, selfExe
	codexProxied, selfExe = agent.CodexProxyCatches, func() (string, error) { return stableMagpie, nil }
	restore := agent.FakeCodexProxyEnv(env, netproxy.Proxy{})
	t.Cleanup(func() {
		resyncs.Wait()
		restore()
		codexProxied, selfExe = was, exe
		hubForms.Lock()
		clear(hubForms.m)
		hubForms.Unlock()
	})
}

// codexHubEntry is the router's entry in Codex's config.toml.
func codexHubEntry(t *testing.T) map[string]any {
	t.Helper()
	e, err := targetByID("codex").MCP.entries()
	if err != nil {
		t.Fatal(err)
	}
	return e[HubEntry]
}

// bridged says the entry is `magpie mcp hub codex` by the stable path,
// with no address beside it.
func bridged(t *testing.T, e map[string]any, id string) {
	t.Helper()
	if e["command"] != stableMagpie || !slices.Equal(anyStrs(e["args"]), []string{"mcp", "hub", id}) || e["url"] != nil || e["http_headers"] != nil {
		t.Fatalf("the router's entry isn't `magpie mcp hub %s`: %v", id, e)
	}
}

// addressed says the entry is the router's address, with no command.
func addressed(t *testing.T, e map[string]any) {
	t.Helper()
	if u, _ := e["url"].(string); !strings.HasSuffix(u, gateway.HubMCPPath+"codex") || e["command"] != nil || e["args"] != nil {
		t.Fatalf("the router's entry isn't its address: %v", e)
	}
}

// Codex sends its MCP requests for 127.0.0.1 through the proxy it reads
// from the login shell unless NO_PROXY names that address, and a proxy
// that doesn't pass loopback on answers 502 with no body: "HTTP 502: ,
// when send initialize request" (bxgz233 on X, all_proxy=socks5://…). It
// is given the router as `magpie mcp hub codex` then, which goes there
// directly; with no such proxy, the address as before.
func TestCodexHubBridgedBehindAProxy(t *testing.T) {
	// a proxy that answers every request as Clash in global mode does one
	// for 127.0.0.1 it can't pass on: 502, no body
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	t.Cleanup(bad.Close)
	for _, c := range []struct {
		name    string
		env     map[string]string
		bridged bool
	}{
		{"all_proxy socks5", map[string]string{"all_proxy": "socks5://127.0.0.1:7890"}, true},
		{"ALL_PROXY socks5h", map[string]string{"ALL_PROXY": "socks5h://127.0.0.1:7890"}, true},
		{"http_proxy", map[string]string{"http_proxy": "http://127.0.0.1:7890", "https_proxy": "http://127.0.0.1:7890"}, true},
		{"a proxy answering 502", map[string]string{"HTTP_PROXY": bad.URL}, true},
		{"localhost in NO_PROXY", map[string]string{"all_proxy": "socks5://127.0.0.1:7890", "no_proxy": "localhost,127.*"}, true},
		{"127.0.0.1 in NO_PROXY", map[string]string{"all_proxy": "socks5://127.0.0.1:7890", "http_proxy": "http://127.0.0.1:7890", "NO_PROXY": "localhost,127.0.0.1"}, false},
		{"127.0.0.0/8 in no_proxy", map[string]string{"http_proxy": bad.URL, "no_proxy": "127.0.0.0/8"}, false},
		{"https_proxy alone", map[string]string{"https_proxy": "http://127.0.0.1:7890"}, false},
		{"no proxy", map[string]string{}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := hubSandbox(t)
			t.Setenv("MAGPIE_ADDR", "")
			codexProxyEnv(t, c.env)
			write(t, filepath.Join(h, ".codex/config.toml"), "")
			ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "fs"}, Agents: []string{"codex"}}))
			ok(t)(SetMCPHub(true))
			e := codexHubEntry(t)
			if c.bridged {
				bridged(t, e, "codex")
			} else {
				addressed(t, e)
			}
			if e["startup_timeout_sec"] == nil {
				t.Errorf("the entry lost its startup timeout: %v", e)
			}
		})
	}
}

// The entry follows the proxy both ways: set in the login shell, the
// address becomes the command; taken out (or 127.0.0.1 put in NO_PROXY),
// the command becomes the address. A key of the user's own on the entry
// stays through both, and an entry the user rewrote themselves is never
// written over.
func TestCodexHubEntryFollowsTheProxy(t *testing.T) {
	h := hubSandbox(t)
	t.Setenv("MAGPIE_ADDR", "")
	env := map[string]string{}
	codexProxyEnv(t, env)
	cfg := filepath.Join(h, ".codex/config.toml")
	write(t, cfg, "")
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "fs"}, Agents: []string{"codex"}}))
	ok(t)(SetMCPHub(true))
	addressed(t, codexHubEntry(t))
	// the user's own key on magpie's entry
	c := read(t, cfg)
	if !strings.Contains(c, "[mcp_servers.magpie]\n") {
		t.Fatalf("no entry:\n%s", c)
	}
	write(t, cfg, strings.Replace(c, "[mcp_servers.magpie]\n", "[mcp_servers.magpie]\nrequired = true\n", 1))
	keep := func() {
		t.Helper()
		keepHubBridged()
		resyncs.Wait()
	}

	env["all_proxy"] = "socks5://127.0.0.1:7890"
	keep()
	e := codexHubEntry(t)
	bridged(t, e, "codex")
	if e["required"] != true {
		t.Errorf("the user's required = true went with the flip: %v\n%s", e, read(t, cfg))
	}
	keep() // nothing changed: nothing written
	bridged(t, codexHubEntry(t), "codex")

	env["NO_PROXY"] = "127.0.0.1"
	keep()
	e = codexHubEntry(t)
	addressed(t, e)
	if e["required"] != true {
		t.Errorf("the user's required = true went with the flip back: %v\n%s", e, read(t, cfg))
	}

	delete(env, "NO_PROXY")
	keep()
	bridged(t, codexHubEntry(t), "codex")

	// the user's own way to the router, under magpie's name, after magpie
	// wrote it: theirs, through a sync and a flip
	own := "[mcp_servers.magpie]\ncommand = \"npx\"\nargs = [\"-y\", \"mcp-remote\", \"http://127.0.0.1:3425/mcp/magpie/hub/codex\"]\n"
	write(t, cfg, own)
	ok(t)(Sync())
	if got := read(t, cfg); got != own {
		t.Fatalf("the user's own magpie entry was written over by a sync:\n%s", got)
	}
	env["NO_PROXY"] = "127.0.0.1"
	keep()
	ok(t)(Sync())
	if got := read(t, cfg); got != own {
		t.Fatalf("the user's own magpie entry was written over after the proxy went:\n%s", got)
	}
	if l, err := load(); err != nil || !slices.Contains(l.Applied["codex"].MCP, HubEntry) {
		t.Errorf("the user's entry is no longer down as magpie's to take out: %v", err)
	}
}

// Codex on magpie gets each Library command as the gateway's /mcp/run/
// address, which the same proxy would catch: behind one, it is given
// each one's own command, as off magpie.
func TestCodexRunsOwnCommandsBehindAProxy(t *testing.T) {
	sandbox(t)
	was := runWired
	runOn, runWired = true, func(*agent.Agent) bool { return true }
	t.Cleanup(func() { resyncs.Wait(); runOn, runWired = false, was })
	env := map[string]string{}
	codexProxyEnv(t, env)
	tg := targetByID("codex")
	base := gatewayOf(tg)
	if !runsFor(tg, base) {
		t.Fatal("Codex on magpie with no proxy isn't given servers through the gateway")
	}
	env["ALL_PROXY"] = "socks5://127.0.0.1:7890"
	if runsFor(tg, base) {
		t.Error("Codex behind a proxy that catches 127.0.0.1 is given servers through the gateway")
	}
}

// A project's router entry for Codex is the command too, with the
// project's key after the agent's id.
func TestCodexProjectHubBridged(t *testing.T) {
	_, proj := scopeProject(t)
	t.Setenv("MAGPIE_ADDR", "")
	codexProxyEnv(t, map[string]string{"all_proxy": "socks5://127.0.0.1:7890"})
	ok(t)(SetMCPHub(true))
	bridged(t, codexHubEntry(t), "codex")
	ok(t)(ProjectServer(proj, "erp", []string{"codex"}))
	f := &mcpFile{Path: filepath.Join(proj, ".codex", "config.toml"), Format: fmtCodex}
	es, err := f.entries()
	if err != nil {
		t.Fatal(err)
	}
	bridged(t, es[HubEntry], "codex"+gateway.HubProjectSep+projectKey(proj))
}
