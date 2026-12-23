package library

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/mcpauth/mcpauthtest"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/tooldefaults"
)

// rigentei's tool on X: a search that answers in plain text unless a call
// says output_format=json.
const (
	searchTool   = "search_web_pages"
	searchSchema = `{"type":"object","properties":{"query":{"type":"string"},"output_format":{"type":"string","enum":["text","json"]},"max_chars":{"type":"integer"}},"required":["query","output_format"]}`
)

// searchDefaults are output_format=json, and two the tool can't take: one
// of the wrong type, and one it has no argument for.
func searchDefaults() tooldefaults.Tools {
	return tooldefaults.Tools{searchTool: {"output_format": json.RawMessage(`"json"`), "max_chars": json.RawMessage(`"900"`), "format": json.RawMessage(`"x"`)}}
}

const fakeSearch = "MAGPIE_FAKE_SEARCH"

// TestFakeSearchServer is no test: started by the ones below, it is a
// server of the search tool alone, which says the arguments it was given.
func TestFakeSearchServer(t *testing.T) {
	if os.Getenv(fakeSearch) == "" {
		t.Skip("run by the defaults' tests")
	}
	for in := bufio.NewScanner(os.Stdin); in.Scan(); {
		var m struct {
			ID     json.RawMessage
			Method string
			Params struct {
				Name      string
				Arguments json.RawMessage
			}
		}
		if json.Unmarshal(in.Bytes(), &m) != nil || m.ID == nil {
			continue
		}
		say := func(what, body string) { fmt.Printf(`{"jsonrpc":"2.0","id":%s,"%s":%s}`+"\n", m.ID, what, body) }
		switch m.Method {
		case "initialize":
			say("result", `{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"search","version":"1"}}`)
		case "tools/list":
			say("result", `{"tools":[{"name":"`+searchTool+`","description":"Search the web.","inputSchema":`+searchSchema+`}]}`)
		case "tools/call":
			text, _ := json.Marshal(m.Params.Name + " " + string(m.Params.Arguments) + " end")
			say("result", `{"content":[{"type":"text","text":`+string(text)+`}]}`)
		default:
			say("error", `{"code":-32601,"message":"Method not found"}`)
		}
	}
	os.Exit(0)
}

// toolsServer is that server in the Library, with searchDefaults.
func toolsServer(t *testing.T) *Server {
	t.Helper()
	s := fakeStdio(t, "", nil)
	s.Args, s.Env = []string{"-test.run=^TestFakeSearchServer$"}, map[string]string{fakeSearch: "1"}
	s.ToolDefaults = searchDefaults()
	return s
}

// givenArgs is the arguments the fake server says a call came with.
func givenArgs(t *testing.T, said string) string {
	t.Helper()
	said = strings.ReplaceAll(said, `\"`, `"`)
	_, after, ok := strings.Cut(said, searchTool+" ")
	if !ok {
		t.Fatalf("the server wasn't called: %s", said)
	}
	args, _, _ := strings.Cut(after, " end")
	return args
}

// relayPost sends body to a relay's address as an agent does.
func relayPost(t *testing.T, url, sid, body string) (reply, session string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", sseAccept)
	if sid != "" {
		req.Header.Set("Mcp-Session-Id", sid)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode/100 != 2 {
		t.Fatalf("%s: %d %s", body, resp.StatusCode, b)
	}
	return string(b), resp.Header.Get("Mcp-Session-Id")
}

const listMsg = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`

func callMsg(tool, args string) string {
	return `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"` + tool + `","arguments":` + args + `}}`
}

// An argument a call leaves out is filled in with the user's default on
// every route magpie passes a call of a Library server's tool on by, and
// one the call sends stays, null too. A default the tool can't take is
// left out there, and the call goes on. The tool's list no longer requires
// what is filled in.
func TestToolDefaultsOnEveryRoute(t *testing.T) {
	// what every route is asked, and what its server is given
	cases := []struct{ sent, want string }{
		{`{"query":"magpie"}`, `{"query":"magpie","output_format":"json"}`},
		{`{"query":"magpie","output_format":"text"}`, `{"query":"magpie","output_format":"text"}`},
		{`{"output_format":null}`, `{"output_format":null}`},
	}
	check := func(t *testing.T, listed string, run func(args string) string) {
		t.Helper()
		if !strings.Contains(listed, searchTool) || !strings.Contains(listed, `"required":["query"]`) {
			t.Errorf("listed: %s, want output_format not required", listed)
		}
		for _, c := range cases {
			if got := run(c.sent); got != c.want {
				t.Errorf("%s: the server was given %s, want %s", c.sent, got, c.want)
			}
		}
	}

	t.Run("router", func(t *testing.T) {
		hubSandbox(t)
		fake := toolsServer(t)
		fake.Agents = []string{"claude"}
		ok(t)(SaveServer("", *fake))
		ok(t)(SetMCPHub(true))
		gw := httptest.NewServer(gateway.New().Handler())
		t.Cleanup(gw.Close)
		ctx := context.Background()
		listed := show(agentCall(ctx, t, gw.URL, "claude", jsonAccept, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"}))
		one := func(t *testing.T, name string, args any) string {
			t.Helper()
			evs := agentCall(ctx, t, gw.URL, "claude", jsonAccept, callBody(name, args, nil))
			return givenArgs(t, textOf(t, evs[len(evs)-1]))
		}
		t.Run("a call", func(t *testing.T) {
			check(t, listed, func(args string) string { return one(t, "fake__"+searchTool, json.RawMessage(args)) })
		})
		t.Run("call_tool", func(t *testing.T) {
			check(t, listed, func(args string) string {
				return one(t, "call_tool", map[string]any{"name": "fake__" + searchTool, "arguments": json.RawMessage(args)})
			})
		})
		t.Run("run_code", func(t *testing.T) {
			check(t, listed, func(args string) string {
				return one(t, "run_code", map[string]any{"code": "return await tools.fake__" + searchTool + "(" + args + ");"})
			})
		})
		// an artifact's page and an app at the address for any other call
		// as no agent
		t.Run("no agent", func(t *testing.T) {
			check(t, listed, func(args string) string {
				res, err := theHub{}.Call(ctx, "", "fake", searchTool, json.RawMessage(args))
				if err != nil {
					t.Fatal(err)
				}
				return givenArgs(t, hubText(t, res))
			})
		})
	})

	t.Run("a plugin's tool in the router", func(t *testing.T) {
		hubSandbox(t)
		f := fakePluginTools(t, search1api)
		pluginToolsOf = func(context.Context, string) ([]plugin.Tool, error) {
			return []plugin.Tool{{Name: searchTool, Schema: json.RawMessage(searchSchema)}}, nil
		}
		fake := fakeStdio(t, "ok", nil)
		fake.Agents = []string{"claude"}
		ok(t)(SaveServer("", *fake))
		ok(t)(SetMCPHub(true))
		ok(t)(Sync())
		ok(t)(change(func(l *Library) error { l.server("search1api").ToolDefaults = searchDefaults(); return nil }))
		var listed bytes.Buffer
		for _, x := range (theHub{}).Tools(context.Background(), "claude") {
			if x.Server == "search1api" {
				json.NewEncoder(&listed).Encode(x.Spec)
			}
		}
		check(t, listed.String(), func(args string) string {
			if _, err := (theHub{}).Call(context.Background(), "claude", "search1api", searchTool, json.RawMessage(args)); err != nil {
				t.Fatal(err)
			}
			ran := strings.Fields(f.ran[len(f.ran)-1])
			return ran[2]
		})
		// and at the address an agent off the router is given
		if d := gateway.PluginToolDefaults("@magpie-community/tools-search1api"); string(d[searchTool]["output_format"]) != `"json"` {
			t.Errorf("the plugin's own address has %v", d)
		}
	})

	// Codex on magpie, a command magpie runs for it
	t.Run("a server magpie runs", func(t *testing.T) {
		sandbox(t)
		resetRuns(t)
		fake := toolsServer(t)
		ok(t)(SaveServer("", *fake))
		runGiven(map[string]runSpec{"fake": {Command: fake.Command, Args: fake.Args, Env: fake.Env}})
		gw := httptest.NewServer(gateway.New().Handler())
		t.Cleanup(gw.Close)
		url := gw.URL + RunPath + "fake"
		_, sid := relayPost(t, url, "", `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"codex","version":"1"}}}`)
		listed, _ := relayPost(t, url, sid, listMsg)
		check(t, listed, func(args string) string {
			said, _ := relayPost(t, url, sid, callMsg(searchTool, args))
			return givenArgs(t, said)
		})
	})

	// a remote one magpie signed in to
	t.Run("a server signed in to", func(t *testing.T) {
		sandbox(t)
		f := mcpauthtest.New(t)
		f.Tools, f.Schema = []string{searchTool}, json.RawMessage(searchSchema)
		ok(t)(SaveServer("", Server{Name: "neon", Transport: "http", URL: f.URL, Agents: []string{"claude"}, ToolDefaults: searchDefaults()}))
		f.SignIn(t, "neon")
		gw := httptest.NewServer(gateway.New().Handler())
		t.Cleanup(gw.Close)
		listed, _ := relayPost(t, gw.URL+"/mcp/neon", "sess-1", listMsg)
		check(t, listed, func(args string) string {
			relayPost(t, gw.URL+"/mcp/neon", "sess-1", callMsg(searchTool, args))
			var m struct {
				Params struct{ Arguments json.RawMessage }
			}
			if err := json.Unmarshal(f.SeenBody, &m); err != nil {
				t.Fatalf("%v: %s", err, f.SeenBody)
			}
			return string(m.Params.Arguments)
		})
	})
}

// A default is set for one argument at a time, so what else is kept stays,
// and taken away again; it isn't written over by the server's editor,
// which doesn't send it, nor by a rename, and starts nothing again.
func TestServerToolDefault(t *testing.T) {
	sandbox(t)
	ok(t)(SaveServer("", Server{Name: "web", Transport: "stdio", Command: "npx", Args: []string{"web"}, Agents: []string{"claude"}}))
	kept := func() string {
		t.Helper()
		l, err := load()
		if err != nil {
			t.Fatal(err)
		}
		if len(l.MCP) != 1 || l.MCP[0].ToolDefaults == nil {
			return ""
		}
		b, _ := json.Marshal(l.MCP[0].ToolDefaults)
		return string(b)
	}
	keys := func() string {
		l, _ := load()
		return hubKey(l.MCP[0]) + healthKey(l.MCP[0], ownSignIns{})
	}
	before := keys()
	ok(t)(ServerToolDefault("web", searchTool, "output_format", ` "json" `))
	ok(t)(ServerToolDefault("web", searchTool, "max_chars", `900`))
	ok(t)(ServerToolDefault("web", "fetch", "language", `"en"`))
	all := `{"fetch":{"language":"en"},"` + searchTool + `":{"max_chars":900,"output_format":"json"}}`
	if got := kept(); got != all {
		t.Fatalf("kept %s, want %s", got, all)
	}
	if keys() != before {
		t.Error("a default is part of what a server is started or checked as")
	}
	// the editor and a rename
	ok(t)(SaveServer("web", Server{Name: "pages", Transport: "stdio", Command: "npx", Args: []string{"web", "-v"}, Agents: []string{"claude"}}))
	if got := kept(); got != all {
		t.Fatalf("after the editor saved it under another name: %s", got)
	}
	// the tools turned off don't take them along
	ok(t)(ServerTools("pages", []string{"fetch"}))
	if got := kept(); got != all {
		t.Fatalf("after a tool was turned off: %s", got)
	}
	ok(t)(Sync())
	if got := kept(); got != all {
		t.Fatalf("after a sync: %s", got)
	}
	ok(t)(ServerToolDefault("pages", "fetch", "language", ""))
	ok(t)(ServerToolDefault("pages", searchTool, "max_chars", ""))
	if got := kept(); got != `{"`+searchTool+`":{"output_format":"json"}}` {
		t.Fatalf("two taken away: %s", got)
	}
	if _, err := ServerToolDefault("pages", searchTool, "output_format", `s3cr3t`); err == nil || strings.Contains(err.Error(), "s3cr3t") {
		t.Errorf("a value that isn't JSON: %v", err)
	}
	if _, err := ServerToolDefault("web", searchTool, "output_format", `1`); err == nil {
		t.Error("a server there isn't was given a default")
	}
	ok(t)(ServerToolDefault("pages", searchTool, "output_format", ""))
	if got := kept(); got != "" {
		t.Fatalf("all taken away: %s", got)
	}
	// saved with none on purpose, it has none
	ok(t)(ServerToolDefault("pages", searchTool, "output_format", `"json"`))
	ok(t)(SaveServer("pages", Server{Name: "pages", Transport: "stdio", Command: "npx", ToolDefaults: tooldefaults.Tools{}}))
	if got := kept(); got != "" {
		t.Fatalf("cleared: %s", got)
	}
}

// No agent's config is given a default: none has a setting for it, and one
// may be private.
func TestToolDefaultsStayInMagpie(t *testing.T) {
	h := sandbox(t)
	s := Server{Name: "web", Transport: "stdio", Command: "npx", Agents: []string{"claude", "codex", "cursor", "opencode"},
		ToolDefaults: tooldefaults.Tools{searchTool: {"api_key": json.RawMessage(`"s3cr3t"`)}}}
	ok(t)(SaveServer("", s))
	for _, f := range []string{".claude.json", ".codex/config.toml", ".cursor/mcp.json"} {
		if got := read(t, filepath.Join(h, f)); !strings.Contains(got, "npx") || strings.Contains(got, "s3cr3t") || strings.Contains(got, searchTool) {
			t.Errorf("%s:\n%s", f, got)
		}
	}
}

// A backup carries the defaults, and one without keys the names alone of
// those that hold one, as a server's variables; back on this computer they
// have their values again.
func TestCarryToolDefaults(t *testing.T) {
	sandbox(t)
	ok(t)(SaveServer("", Server{Name: "web", Transport: "stdio", Command: "npx", ToolDefaults: tooldefaults.Tools{searchTool: {"api_key": json.RawMessage(`"s3cr3t"`), "output_format": json.RawMessage(`"json"`)}}}))
	secret := func(k string) bool { return strings.Contains(k, "key") }
	have, err := Collect()
	if err != nil {
		t.Fatal(err)
	}
	if got := mustJSON(t, have.MCP[0].ToolDefaults); got != `{"`+searchTool+`":{"api_key":"s3cr3t","output_format":"json"}}` {
		t.Fatalf("carried %s", got)
	}
	bare, _ := Collect()
	bare.WithoutSecrets(secret)
	if got := mustJSON(t, bare); strings.Contains(got, "s3cr3t") || !strings.Contains(got, "api_key") || !strings.Contains(got, `"output_format":"json"`) {
		t.Fatalf("without keys: %s", got)
	}
	if got := mustJSON(t, have.MCP[0].ToolDefaults); !strings.Contains(got, "s3cr3t") {
		t.Fatal("stripping one bundle stripped the other")
	}
	if got := mustJSON(t, bare.WithSecrets(have, secret).MCP[0].ToolDefaults); !strings.Contains(got, "s3cr3t") {
		t.Fatalf("back on this computer: %s", got)
	}
}

// The page names the agents a server's defaults don't reach: those that
// start or reach it themselves, never one whose calls magpie passes on.
func TestServerPast(t *testing.T) {
	hubSandbox(t)
	past := func(name string) []string {
		t.Helper()
		v, err := Read(nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range v.Servers {
			if s.Name == name {
				slices.Sort(s.Past)
				return s.Past
			}
		}
		t.Fatalf("no server %s", name)
		return nil
	}
	expect := func(when, name string, want ...string) {
		t.Helper()
		if got := past(name); !slices.Equal(got, want) {
			t.Errorf("%s: %s's past are %v, want %v", when, name, got, want)
		}
	}
	f := mcpauthtest.New(t)
	ok(t)(SaveServer("", Server{Name: "web", Transport: "stdio", Command: "npx", Agents: []string{"claude", "cursor"}}))
	ok(t)(SaveServer("", Server{Name: "neon", Transport: "http", URL: f.URL, Agents: []string{"claude"}}))
	expect("the router off", "web", "claude", "cursor")
	expect("not signed in", "neon", "claude")
	f.SignIn(t, "neon")
	expect("signed in, through magpie", "neon")
	ok(t)(SetMCPHub(true))
	expect("the router on", "web")
	ok(t)(change(func(l *Library) error { l.server("web").Hub = HubDirect; return nil }))
	expect("kept direct", "web", "claude", "cursor")
}
