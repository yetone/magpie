package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
)

// fxHere makes ~/.fx in the sandbox, which is fx being here, and has it
// say version (fxVersionOf). It returns its mcp.json's path.
func fxHere(t *testing.T, h, version string) string {
	t.Helper()
	d := filepath.Join(h, ".fx")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	was := fxVersionOf
	fxVersionOf = func(*agent.Agent) string { return version }
	t.Cleanup(func() { fxVersionOf = was })
	return filepath.Join(d, "mcp.json")
}

// frankittee on Discord: the Library's MCP servers couldn't be given to
// fx. fx 0.0.15 on reads ~/.fx/mcp.json entry by entry, so it is a target
// there; an older one, or one whose version isn't known, fails the whole
// file on an entry it refuses, and gets none.
func TestFxMCPTarget(t *testing.T) {
	for _, c := range []struct {
		version string
		mcp     bool
	}{{"0.0.15", true}, {"0.0.20", true}, {"0.0.14", false}, {"0.0.1", false}, {"", false}} {
		t.Run(c.version, func(t *testing.T) {
			h := sandbox(t)
			p := fxHere(t, h, c.version)
			tg := targetByID("fx")
			if tg == nil {
				t.Fatalf("fx is not a target: %v", ids(Targets()))
			}
			if tg.Skills != filepath.Join(h, ".fx", "skills") || tg.Instructions != filepath.Join(h, ".fx", "AGENTS.md") {
				t.Errorf("skills %q, instructions %q", tg.Skills, tg.Instructions)
			}
			id, err := Takes("fx", "mcp")
			if !c.mcp {
				if tg.MCP != nil || err == nil {
					t.Errorf("fx %q given MCP servers: %+v %q", c.version, tg.MCP, id)
				}
				return
			}
			if tg.MCP == nil || tg.MCP.Path != p || tg.MCP.Format != fmtFx || tg.MCP.key() != "mcpServers" {
				t.Fatalf("mcp: %+v", tg.MCP)
			}
			if id != "fx" || err != nil {
				t.Errorf("Takes(fx, mcp): %q %v", id, err)
			}
		})
	}
}

// Each server goes into mcp.json as `fx mcp add` writes it: a command with
// no type, a url with type http or sse beside it. The user's own server
// is found to bring in, and stays; what fx reads in magpie's entry and
// magpie doesn't write (enabled, shared, required, a startup timeout,
// oauth) stays when magpie writes the entry again; taking magpie's out
// leaves the user's. A file magpie makes is owner-only, as fx's own is.
func TestFxMCPKeepsWhatFxSets(t *testing.T) {
	h := sandbox(t)
	p := fxHere(t, h, "0.0.20")
	agents := []string{"fx"}
	fs := Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/fs"}, Env: map[string]string{"K": "V"}, Agents: agents}
	ok(t)(SaveServer("", fs))
	if runtime.GOOS != "windows" {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Errorf("magpie made mcp.json %v, fx keeps it 0600", st.Mode().Perm())
		}
	}
	web := Server{Name: "web", Transport: "http", URL: "https://example.com/mcp", Headers: map[string]string{"X-Api-Key": "${WEB_KEY}"}, Agents: agents}
	old := Server{Name: "old", Transport: "sse", URL: "http://127.0.0.1:9/sse", Agents: agents}
	ok(t)(SaveServer("", web))
	if res, err := SaveServer("", old); err != nil || len(res.Problems) > 0 {
		t.Fatalf("sse: %+v %v", res, err)
	}
	entry := func(name string) string {
		t.Helper()
		b, _ := json.Marshal(servers(t, p, "mcpServers")[name])
		return string(b)
	}
	for name, want := range map[string]string{
		"fs":  `{"args":["-y","@mcp/fs"],"command":"npx","env":{"K":"V"}}`,
		"web": `{"headers":{"X-Api-Key":"${WEB_KEY}"},"type":"http","url":"https://example.com/mcp"}`,
		"old": `{"type":"sse","url":"http://127.0.0.1:9/sse"}`,
	} {
		if got := entry(name); got != want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, want)
		}
	}

	// as fx and its user leave the file: their own server, and fx's keys
	// in magpie's entries
	var doc map[string]map[string]map[string]any
	if err := json.Unmarshal([]byte(read(t, p)), &doc); err != nil {
		t.Fatal(err)
	}
	e := doc["mcpServers"]["fs"]
	e["enabled"], e["shared"], e["required"], e["startup_timeout_ms"], e["restart_limit"] = false, false, true, 90000, 2
	doc["mcpServers"]["web"]["oauth"] = map[string]any{"client_id": "mine"}
	doc["mcpServers"]["web"]["bearer_token_env"] = "WEB_TOKEN"
	doc["mcpServers"]["mine"] = map[string]any{"command": []any{"uvx", "mine"}, "environment": map[string]any{"A": "b"}, "enabled": false}
	b, _ := json.MarshalIndent(doc, "", "  ")
	write(t, p, string(b))

	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, f := range foundServers(l) {
		found = found || f.Server.Name == "mine" && f.Server.Command == "uvx" && strings.Join(f.Server.Args, " ") == "mine" &&
			f.Server.Env["A"] == "b" && strings.Contains(strings.Join(f.Server.Agents, ","), "fx")
	}
	if !found {
		t.Errorf("the user's server isn't found: %+v", foundServers(l))
	}

	fs.Args = []string{"-y", "@mcp/fs", "/work"}
	ok(t)(SaveServer("fs", fs))
	web.Headers = map[string]string{"X-Api-Key": "${OTHER_KEY}"}
	ok(t)(SaveServer("web", web))
	for name, want := range map[string]string{
		"fs":   `{"args":["-y","@mcp/fs","/work"],"command":"npx","enabled":false,"env":{"K":"V"},"required":true,"restart_limit":2,"shared":false,"startup_timeout_ms":90000}`,
		"web":  `{"bearer_token_env":"WEB_TOKEN","headers":{"X-Api-Key":"${OTHER_KEY}"},"oauth":{"client_id":"mine"},"type":"http","url":"https://example.com/mcp"}`,
		"mine": `{"command":["uvx","mine"],"enabled":false,"environment":{"A":"b"}}`,
	} {
		if got := entry(name); got != want {
			t.Errorf("%s written again:\n got %s\nwant %s", name, got, want)
		}
	}
	back, err := targetByID("fx").MCP.read()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []Server{fs, web, old} {
		if s := back[want.Name]; s == nil || !s.same(&want) {
			t.Errorf("%s read back as %+v", want.Name, s)
		}
	}
	before := read(t, p)
	ok(t)(Sync())
	if read(t, p) != before {
		t.Errorf("a sync rewrote servers that are as the library has them:\n%s", read(t, p))
	}

	for _, n := range []string{"fs", "web", "old"} {
		ok(t)(RemoveServer(n))
	}
	if all := servers(t, p, "mcpServers"); len(all) != 1 || all["mine"] == nil {
		t.Errorf("after removing magpie's:\n%s", read(t, p))
	}
}

// fx reads "mcp" alone when the file has it, mcpServers then being a
// note: a server goes under "mcp" in such a file, and none under
// mcpServers beside it.
func TestFxMCPUnderItsMCPKey(t *testing.T) {
	h := sandbox(t)
	p := fxHere(t, h, "0.0.15")
	write(t, p, `{"mcp": {"mine": {"type": "local", "command": ["uvx", "mine"]}}}`)
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Agents: []string{"fx"}}))
	doc := jsonOf(t, p)
	if _, ok := doc["mcpServers"]; ok {
		t.Errorf("mcpServers beside mcp:\n%s", read(t, p))
	}
	all := servers(t, p, "mcp")
	if all["fs"] == nil || all["mine"] == nil {
		t.Errorf("mcp:\n%s", read(t, p))
	}
	ok(t)(RemoveServer("fs"))
	if all := servers(t, p, "mcp"); len(all) != 1 || all["mine"] == nil {
		t.Errorf("after removing:\n%s", read(t, p))
	}
}

// What fx refuses in its own mcp.json isn't given to it: an Authorization
// header (a project's .mcp.json alone may have one), a header fx sets
// itself, and plain http to another machine. The hub's entry on this
// computer's gateway has none of these, and is given a startup timeout
// in fx's milliseconds, past the hub's tools/list wait.
func TestFxMCPRefuses(t *testing.T) {
	f := &mcpFile{Format: fmtFx}
	for _, c := range []struct {
		s    Server
		want error
	}{
		{Server{Transport: "http", URL: "https://x/mcp", Headers: map[string]string{"authorization": "Bearer t"}}, errFxAuth},
		{Server{Transport: "http", URL: "https://x/mcp", Headers: map[string]string{"Content-Type": "text/plain"}}, errFxHead},
		{Server{Transport: "http", URL: "https://x/mcp", Headers: map[string]string{"Mcp-Param-Foo": "1"}}, errFxHead},
		{Server{Transport: "http", URL: "http://192.168.1.2:3425/mcp"}, errFxURL},
		{Server{Transport: "sse", URL: "https://u:p@x/sse"}, errFxURL},
		{Server{Transport: "http", URL: "https://x/mcp#a"}, errFxURL},
		{Server{Transport: "http", URL: "http://localhost:3425/mcp", Headers: map[string]string{"X-Api-Key": "k"}}, nil},
		{Server{Transport: "sse", URL: "http://[::1]:9/sse"}, nil},
		{Server{Transport: "stdio", Command: "npx", Env: map[string]string{"Authorization": "x"}}, nil},
	} {
		if err := f.supports(&c.s); err != c.want {
			t.Errorf("%+v: %v, want %v", c.s, err, c.want)
		}
	}
	hub := &Server{Name: HubEntry, Transport: "http", URL: "http://127.0.0.1:3425/mcp/hub/fx", StartupTimeout: hubEntryStart()}
	if err := f.supports(hub); err != nil {
		t.Fatalf("the hub's entry: %v", err)
	}
	b, _ := json.Marshal(f.encode(hub))
	if want := `"startup_timeout_ms":` + jsonNum(hubEntryStart()*1000); !strings.Contains(string(b), want) {
		t.Errorf("the hub's entry %s, want %s", b, want)
	}
}

func jsonNum(n int) string { b, _ := json.Marshal(n); return string(b) }

// An entry is read back as fx reads it (parseServerEntry): no type, local
// or stdio is a command, whole or an array with its args, environment over
// env; http and streamable-http are one; a url with no type, or a type fx
// doesn't know, is no server.
func TestFxMCPReadBack(t *testing.T) {
	f := &mcpFile{Format: fmtFx}
	for _, c := range []struct {
		entry string
		want  *Server
	}{
		{`{"command": "uvx", "args": ["a"], "env": {"K": "V"}}`, &Server{Transport: "stdio", Command: "uvx", Args: []string{"a"}, Env: map[string]string{"K": "V"}}},
		{`{"type": "local", "command": ["uvx", "a"], "args": ["ignored"], "environment": {"K": "E"}, "env": {"K": "V"}}`, &Server{Transport: "stdio", Command: "uvx", Args: []string{"a"}, Env: map[string]string{"K": "E"}}},
		{`{"type": "stdio", "command": "uvx"}`, &Server{Transport: "stdio", Command: "uvx"}},
		{`{"type": "http", "url": "https://x/mcp", "headers": {"A": "b"}}`, &Server{Transport: "http", URL: "https://x/mcp", Headers: map[string]string{"A": "b"}}},
		{`{"type": "streamable-http", "url": "https://x/mcp"}`, &Server{Transport: "http", URL: "https://x/mcp"}},
		{`{"type": "sse", "url": "https://x/sse"}`, &Server{Transport: "sse", URL: "https://x/sse"}},
		{`{"url": "https://x/mcp"}`, nil},
		{`{"type": "remote", "url": "https://x/mcp"}`, nil},
		{`{"type": "", "command": "uvx"}`, nil},
		{`{"type": 1, "command": "uvx"}`, nil},
		{`{"command": ["uvx", 1]}`, nil},
		{`{"command": []}`, nil},
	} {
		var m map[string]any
		if err := json.Unmarshal([]byte(c.entry), &m); err != nil {
			t.Fatal(err)
		}
		s, ok := f.decode("x", m)
		if c.want == nil {
			if ok {
				t.Errorf("%s read as %+v", c.entry, s)
			}
			continue
		}
		c.want.Name = "x"
		if !ok || !s.same(c.want) {
			t.Errorf("%s read as %+v, want %+v", c.entry, s, c.want)
		}
	}
}

// A startup timeout goes to fx in its milliseconds, and the one magpie
// wrote is told from the user's by that: it changes with the server's,
// and a sync leaves it.
func TestFxMCPStartupInMilliseconds(t *testing.T) {
	h := sandbox(t)
	p := fxHere(t, h, "0.0.20")
	s := Server{Name: "slow", Transport: "stdio", Command: "uvx", StartupTimeout: 50, Agents: []string{"fx"}}
	ok(t)(SaveServer("", s))
	at := func() any { return servers(t, p, "mcpServers")["slow"].(map[string]any)["startup_timeout_ms"] }
	if v := at(); v != float64(50000) {
		t.Fatalf("startup_timeout_ms %v:\n%s", v, read(t, p))
	}
	s.StartupTimeout = 70
	ok(t)(SaveServer("slow", s))
	if v := at(); v != float64(70000) {
		t.Errorf("magpie's own startup_timeout_ms not changed: %v", v)
	}
	before := read(t, p)
	ok(t)(Sync())
	if read(t, p) != before {
		t.Errorf("a sync rewrote it:\n%s", read(t, p))
	}
}
