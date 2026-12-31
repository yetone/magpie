package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// manyHubTools are n tools of two servers, github's create_issue among
// them, more than an agent is given whole.
func manyHubTools(n int) []HubTool {
	ts := []HubTool{{Server: "github", Tool: "create_issue", Spec: map[string]json.RawMessage{
		"name":        json.RawMessage(`"create_issue"`),
		"description": json.RawMessage(`"Opens a new issue in a GitHub repository. Needs a title."`),
		"inputSchema": json.RawMessage(`{"type":"object","properties":{"title":{"type":"string"}},"required":["title"]}`),
	}}}
	for i := 1; len(ts) < n; i++ {
		ts = append(ts, HubTool{Server: "fs", Tool: fmt.Sprintf("op%d", i), Spec: hubSpec(fmt.Sprintf("op%d", i))})
	}
	return ts
}

func listedNames(t *testing.T, m mcpReply) []string {
	t.Helper()
	var out []string
	for _, x := range m.Result.Tools {
		out = append(out, x.Name)
	}
	return out
}

func initInstructions(t *testing.T, body string) string {
	t.Helper()
	var m struct {
		Result struct{ Instructions string }
	}
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	return m.Result.Instructions
}

const hubInit = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`

// An agent that doesn't search its MCP tools itself, given more than
// hubOnDemandOver, is given find_tools and call_tool in their place
// (ArvinCharl on X: the tools filled the context); the instructions say
// so and still name each server's tools. find_tools gives a match's
// parameters, call_tool runs it by its name, its bare name or with its
// arguments as a string, and a name no server gives is told the close
// ones. A tool called by its own name still runs.
func TestHubMCPToolsOnDemand(t *testing.T) {
	fresh(t)
	tools := manyHubTools(hubOnDemandOver + 2)
	f := &fakeHub{on: true, tools: map[string][]HubTool{"opencode": tools},
		servers: map[string][]HubServer{"opencode": {
			{Name: "github", Known: true, Tools: []HubToolNote{{Name: "create_issue", About: "Opens a new issue"}}},
			{Name: "fs", Known: true, Tools: func() (ns []HubToolNote) {
				for _, x := range tools[1:] {
					ns = append(ns, HubToolNote{Name: x.Tool})
				}
				return
			}()},
		}}}
	withHub(t, f)
	h := lanGuard(New().Handler())

	say := initInstructions(t, hubPost(h, "opencode", here, hubInit).Body.String())
	if !strings.Contains(say, "on demand") || !strings.Contains(say, "create_issue") {
		t.Fatalf("instructions: %s", say)
	}
	if got := listedNames(t, readMCP(t, hubPost(h, "opencode", here, toolsList))); !slices.Equal(got, []string{hubFindTool, hubCallTool, hubCodeTool}) {
		t.Fatalf("listed %v", got)
	}

	found := readMCP(t, hubPost(h, "opencode", here, toolsCall(hubFindTool, `{"query":"open an issue"}`)))
	if found.Result.IsError || len(found.Result.Content) == 0 {
		t.Fatalf("find: %+v", found)
	}
	text := found.Result.Content[0].Text
	if !strings.Contains(text, `"github__create_issue"`) || !strings.Contains(text, `"required"`) || strings.Contains(text, "fs__op") {
		t.Fatalf("find gave: %s", text)
	}
	all := readMCP(t, hubPost(h, "opencode", here, toolsCall(hubFindTool, `{}`))).Result.Content[0].Text
	for _, x := range []string{"github__create_issue", "fs__op1", "fs__op11"} {
		if !strings.Contains(all, x) {
			t.Fatalf("an empty query left out %s: %s", x, all)
		}
	}
	if s := readMCP(t, hubPost(h, "opencode", here, toolsCall(hubFindTool, `{"query":"op","server":"github"}`))); strings.Contains(s.Result.Content[0].Text, "fs__") {
		t.Fatalf("server not kept to: %s", s.Result.Content[0].Text)
	}

	for _, args := range []string{
		`{"name":"github__create_issue","arguments":{"title":"a"}}`,
		`{"name":"create_issue","arguments":{"title":"a"}}`,
		`{"name":"github__create_issue","arguments":"{\"title\":\"a\"}"}`,
		// the agent's own names for it: Alma's, Claude Code's
		`{"name":"magpie__github_create_issue","arguments":{"title":"a"}}`,
		`{"name":"mcp__magpie__github__create_issue","arguments":{"title":"a"}}`,
		// as the instructions shorten a tool after its server's first
		`{"name":"__create_issue","arguments":{"title":"a"}}`,
	} {
		ran := readMCP(t, hubPost(h, "opencode", here, toolsCall(hubCallTool, args)))
		if ran.Result.IsError || ran.Result.Content[0].Text != "ran github create_issue" {
			t.Fatalf("call_tool %s: %+v", args, ran)
		}
	}
	for _, c := range f.ran() {
		if c != `opencode github create_issue {"title":"a"}` {
			t.Fatalf("ran %q", c)
		}
	}
	missed := readMCP(t, hubPost(h, "opencode", here, toolsCall(hubCallTool, `{"name":"create_isue"}`)))
	if !missed.Result.IsError || !strings.Contains(missed.Result.Content[0].Text, "github__create_issue") {
		t.Fatalf("an unknown name: %+v", missed)
	}
	if direct := readMCP(t, hubPost(h, "opencode", here, toolsCall("fs__op3", `{"q":"x"}`))); direct.Result.IsError {
		t.Fatalf("by its own name: %+v", direct)
	}
	// the row names the tool that ran, not call_tool
	rows := mcpRows(t)
	if len(rows) == 0 || !slices.ContainsFunc(rows, func(r usage.Record) bool { return r.Requested == "github__create_issue" && r.Host == "github" }) ||
		slices.ContainsFunc(rows, func(r usage.Record) bool { return r.Requested == hubCallTool && r.Error == "" }) {
		t.Fatalf("rows %+v", rows)
	}
}

// An agent that searches its tools itself (a WSL one's id too: Droid,
// which defers every MCP tool to its ToolSearch, and omp, which names them
// in a catalog, are such agents; tao5010 on Discord), the
// address for any other app, an agent given a few tools, and every agent
// once the user turns on every tool whole, are given every tool.
func TestHubMCPToolsWhole(t *testing.T) {
	fresh(t)
	many := manyHubTools(hubOnDemandOver + 2)
	f := &fakeHub{on: true, tools: map[string][]HubTool{
		"claude": many, "claude@wsl:Ubuntu": many, "claude-desktop": many, "codex": many, "pi": many, "": many,
		"droid": many, "droid@wsl:Ubuntu": many, "omp": many, "agy": many, "antigravity": many,
		"gemini": manyHubTools(hubOnDemandOver), "opencode": many,
	}}
	withHub(t, f)
	h := lanGuard(New().Handler())
	for _, a := range []string{"claude", "claude@wsl:Ubuntu", "claude-desktop", "codex", "pi", "droid", "droid@wsl:Ubuntu", "omp", "agy", "antigravity", "gemini"} {
		if got := listedNames(t, readMCP(t, hubPost(h, a, here, toolsList))); len(got) != len(f.tools[a])+1 || got[len(got)-1] != hubCodeTool {
			t.Fatalf("%s listed %v", a, got)
		}
	}
	if got := listedNames(t, readMCP(t, hubPostAt(h, HubMCPAll, here, toolsList))); len(got) != len(many)+1 {
		t.Fatalf("any app listed %v", got)
	}
	s := settings.Load()
	s.RouterAllTools = true
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		s := settings.Load()
		s.RouterAllTools = false
		settings.Save(s)
	})
	if got := listedNames(t, readMCP(t, hubPost(h, "opencode", here, toolsList))); len(got) != len(many)+1 {
		t.Fatalf("with every tool whole, listed %v", got)
	}
}

// listedSpecs are tools/list's tools, by name, with their descriptions.
func listedSpecs(t *testing.T, body string) map[string]string {
	t.Helper()
	var m struct {
		Result struct {
			Tools []struct{ Name, Description string }
		}
	}
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	out := map[string]string{}
	for _, x := range m.Result.Tools {
		out[x.Name] = x.Description
	}
	return out
}

// imageAndNotes are an image server and one of n tools, ticked for agent,
// as the hub lists and describes them.
func imageAndNotes(agent string, n int) *fakeHub {
	img := []HubTool{
		{Server: "magpie-image", Tool: "generate_image", Spec: map[string]json.RawMessage{
			"name":        json.RawMessage(`"generate_image"`),
			"description": json.RawMessage(`"Generate an image from a text prompt, saved in the project."`),
			"inputSchema": json.RawMessage(`{"type":"object","properties":{"prompt":{"type":"string"}},"required":["prompt"]}`),
		}},
	}
	notes := HubServer{Name: "notes", Known: true}
	ts := slices.Clone(img)
	for i := 1; i <= n; i++ {
		name := fmt.Sprintf("note_op%d", i)
		ts = append(ts, HubTool{Server: "notes", Tool: name, Spec: hubSpec(name)})
		notes.Tools = append(notes.Tools, HubToolNote{Name: name, About: "Does " + name})
	}
	return &fakeHub{on: true, tools: map[string][]HubTool{agent: ts}, servers: map[string][]HubServer{agent: {
		{Name: "magpie-image", About: "Generate and edit images", Known: true, Tools: []HubToolNote{{Name: "generate_image", About: "Generate an image from a text prompt"}}},
		notes,
	}}}
}

// An agent given its tools on demand learns from tools/list alone what is
// behind them: find_tools' description starts with the line naming each
// server and what it is for, the part an agent showing a tool by its first
// line shows (omp's catalog), and names each server's tools after what it
// does. Told only how to search, a model asked for a picture of a cat
// searched three times and stopped (tao5010 on Discord, 11-04). Many
// servers keep it bounded.
func TestHubFindToolsSaysWhatIsBehind(t *testing.T) {
	fresh(t)
	withHub(t, imageAndNotes("opencode", hubOnDemandOver+2))
	h := lanGuard(New().Handler())
	specs := listedSpecs(t, hubPost(h, "opencode", here, toolsList).Body.String())
	find, ok := specs[hubFindTool]
	if !ok || len(specs) != 3 {
		t.Fatalf("listed %v", specs)
	}
	first, _, _ := strings.Cut(find, "\n")
	if !strings.Contains(first, "magpie-image (Generate and edit images)") || !strings.Contains(first, "notes") {
		t.Fatalf("find_tools' first line doesn't say what is behind it: %q", first)
	}
	for _, x := range []string{"magpie-image__generate_image (Generate an image from a text prompt)", "notes__note_op1", "__note_op12", "query"} {
		if !strings.Contains(find, x) {
			t.Fatalf("find_tools' description has no %q: %s", x, find)
		}
	}
	// the same on every ask, or each would miss the prompt cache
	if again := listedSpecs(t, hubPost(h, "opencode", here, toolsList).Body.String())[hubFindTool]; again != find {
		t.Fatalf("asked again, find_tools says\n%s\nit said\n%s", again, find)
	}
	say := initInstructions(t, hubPost(h, "opencode", here, hubInit).Body.String())
	if again := initInstructions(t, hubPost(h, "opencode", here, hubInit).Body.String()); again != say || !strings.Contains(say, "magpie-image__generate_image") {
		t.Fatalf("asked again, the instructions are\n%s\nthey were\n%s", again, say)
	}

	// forty servers of twenty tools each: the description stays bounded
	many := &fakeHub{on: true, tools: map[string][]HubTool{}, servers: map[string][]HubServer{}}
	for i := range 40 {
		s := HubServer{Name: fmt.Sprintf("server%02d", i), About: "Does a long list of things for the user, each of them described at length", Known: true}
		for j := range 20 {
			name := fmt.Sprintf("tool_with_a_long_name_%d", j)
			many.tools["opencode"] = append(many.tools["opencode"], HubTool{Server: s.Name, Tool: name, Spec: hubSpec(name)})
			s.Tools = append(s.Tools, HubToolNote{Name: name, About: "Does something rather long to describe in a clause"})
		}
		many.servers["opencode"] = append(many.servers["opencode"], s)
	}
	withHub(t, many)
	find = listedSpecs(t, hubPost(h, "opencode", here, toolsList).Body.String())[hubFindTool]
	if max := hubLineMax + len(hubFindHow) + hubFindSayMax + 2; runeLen(find) > max || !strings.Contains(find, "server00") {
		t.Fatalf("with 40 servers find_tools' description is %d characters (at most %d): %s", runeLen(find), max, find)
	}
}

// HubFindsItself, which the Library's Tools on demand row names, is every
// agent hubOnDemand gives every tool whole and no other: its words named
// four of the six (11-18).
func TestHubFindsItselfIsWhoGetsEveryTool(t *testing.T) {
	fresh(t)
	n := hubOnDemandOver + 1
	for _, id := range HubFindsItself() {
		if hubOnDemand(id, n, false) || hubOnDemand(id+"@wsl:Ubuntu", n, false) {
			t.Fatalf("%s is named as searching itself but is given its tools on demand", id)
		}
	}
	for id := range hubSearchesItself {
		if !slices.Contains(HubFindsItself(), id) {
			t.Fatalf("%s is given every tool but not named", id)
		}
	}
	for _, id := range []string{"opencode", "gemini", "kimi", "qwen", "goose", "crush", "copilot", "cursor"} {
		if !hubOnDemand(id, n, false) {
			t.Fatalf("%s is given every tool but not named", id)
		}
	}
	if hubOnDemand("fx", n, false) {
		t.Fatal("fx searches its MCP tools itself and should receive them whole")
	}
	if !slices.Contains(HubFindsItself(), "fx") {
		t.Fatal("fx searches its MCP tools itself but is not named")
	}
}

// jjaychen1e on X (#7349): a Claude Code whose user set
// ENABLE_TOOL_SEARCH=false doesn't search its MCP tools, and was given
// every one whole (89 tools, ~38K tokens, on each request). With its
// search off (HubSearchOff, agent.HubSearchOff) it is given find_tools and
// call_tool past hubOnDemandOver, through the hub's own route, a project's
// address too, and isn't named as finding its tools itself; the others
// still are, and a few tools still go whole.
func TestHubSearchOffGivesToolsOnDemand(t *testing.T) {
	fresh(t)
	n := hubOnDemandOver + 5
	off := map[string]bool{"claude": true}
	var asked []string
	old := HubSearchOff
	HubSearchOff = func(agent string) bool { asked = append(asked, agent); return off[agent] }
	t.Cleanup(func() { HubSearchOff = old })
	withHub(t, &fakeHub{on: true, tools: map[string][]HubTool{
		"claude": manyHubTools(n), "claude~1a2b3c4d5e6f": manyHubTools(n), "codex": manyHubTools(n),
	}})
	h := lanGuard(New().Handler())
	for _, id := range []string{"claude", "claude~1a2b3c4d5e6f"} {
		got := listedNames(t, readMCP(t, hubPost(h, id, here, toolsList)))
		if !slices.Contains(got, hubFindTool) || !slices.Contains(got, hubCallTool) || slices.Contains(got, "github__create_issue") {
			t.Fatalf("hub/%s with tool search off listed %v", id, got)
		}
	}
	if slices.Contains(asked, "claude~1a2b3c4d5e6f") {
		t.Fatalf("asked by the project's address: %q", asked)
	}
	if got := listedNames(t, readMCP(t, hubPost(h, "codex", here, toolsList))); slices.Contains(got, hubFindTool) {
		t.Fatalf("codex, searching, listed %v", got)
	}
	if hubOnDemand("claude", hubOnDemandOver, false) {
		t.Fatal("a few tools given on demand")
	}
	if names := HubFindsItself(); slices.Contains(names, "claude") || !slices.Contains(names, "codex") || !slices.Contains(names, "claude-desktop") {
		t.Fatalf("named as finding their tools themselves: %q", names)
	}
	// turned on again, every tool whole
	off["claude"] = false
	if got := listedNames(t, readMCP(t, hubPost(h, "claude", here, toolsList))); slices.Contains(got, hubFindTool) {
		t.Fatalf("searching again, listed %v", got)
	}
	if !slices.Contains(HubFindsItself(), "claude") {
		t.Fatal("claude, searching again, not named")
	}
}

// A profile of an agent that searches its MCP tools itself searches them
// as that agent does: a Claude Code config folder (claude#work, its
// address hub/claude%23work), omp's profile (omp#work) and one in a WSL
// distro are given every tool whole, as claude and omp are, through the
// hub's own route. Read by the whole id, each was given find_tools in
// place of the tools it searches itself.
func TestHubProfileSearchesAsItsAgent(t *testing.T) {
	fresh(t)
	n := hubOnDemandOver + 2
	ids := []string{"claude#work", "omp#work", "claude#work@wsl:Ubuntu", "claude#work~1a2b3c4d5e6f"}
	tools := map[string][]HubTool{}
	for _, id := range ids {
		tools[id] = manyHubTools(n)
	}
	withHub(t, &fakeHub{on: true, tools: tools})
	h := lanGuard(New().Handler())
	for _, id := range ids {
		if hubOnDemand(id, n, false) {
			t.Errorf("%s given its %d tools on demand", id, n)
		}
		got := listedNames(t, readMCP(t, hubPost(h, url.PathEscape(id), here, toolsList)))
		if slices.Contains(got, hubFindTool) || !slices.Contains(got, "github__create_issue") {
			t.Errorf("hub/%s listed %v", id, got)
		}
	}
	// a profile of an agent that sends every tool keeps them on demand
	if !hubOnDemand("hermes#work", n, false) {
		t.Error("hermes#work given every tool whole")
	}
}

// T_t__biu on X (#7873) asked for Cindy among the agents given every tool
// whole. Its Codex, the one runtime of Cindy's that reaches hub/cindy,
// defers MCP tools only for a model its catalog marks supports_search_tool,
// which a model of magpie's isn't unless its slug is one of Cindy's bundled
// GPT ones: given every tool whole, it would send them all on every
// request. So Cindy keeps find_tools and call_tool past hubOnDemandOver.
func TestCindyGetsToolsOnDemand(t *testing.T) {
	fresh(t)
	if slices.Contains(HubFindsItself(), "cindy") {
		t.Fatal("cindy is named as searching its MCP tools itself")
	}
	if hubOnDemand("cindy", hubOnDemandOver, false) {
		t.Errorf("cindy given %d tools on demand", hubOnDemandOver)
	}
	if !hubOnDemand("cindy", hubOnDemandOver+1, false) {
		t.Errorf("cindy given %d tools whole", hubOnDemandOver+1)
	}
}

// The address for any other app gives its tools on demand when asked
// (HubOnDemandQuery): Passings_z on X (11-21) connected their own harness
// to /mcp/magpie/hub with Tools on demand on and was given every tool.
// Asked, it is held to the same rule as an agent: past hubOnDemandOver
// tools, and not with every tool whole (RouterAllTools); find_tools and
// call_tool run its tools. Not asked, it lists every tool, as before.
func TestHubMCPOtherAppsAskForToolsOnDemand(t *testing.T) {
	fresh(t)
	many := manyHubTools(hubOnDemandOver + 2)
	fs := HubServer{Name: "fs", Known: true}
	for _, x := range many[1:] {
		fs.Tools = append(fs.Tools, HubToolNote{Name: x.Tool})
	}
	f := &fakeHub{on: true, tools: map[string][]HubTool{"": many}, servers: map[string][]HubServer{"": {
		{Name: "github", Known: true, Tools: []HubToolNote{{Name: "create_issue", About: "Opens a new issue"}}}, fs,
	}}}
	withHub(t, f)
	h := lanGuard(New().Handler())
	asked := HubMCPAll + "?" + HubOnDemandQuery

	if got := listedNames(t, readMCP(t, hubPostAt(h, asked, here, toolsList))); !slices.Equal(got, []string{hubFindTool, hubCallTool, hubCodeTool}) {
		t.Fatalf("asked for them on demand, listed %v", got)
	}
	if say := initInstructions(t, hubPostAt(h, asked, here, hubInit).Body.String()); !strings.Contains(say, "on demand") {
		t.Fatalf("instructions: %s", say)
	}
	found := readMCP(t, hubPostAt(h, asked, here, toolsCall(hubFindTool, `{"query":"open an issue"}`)))
	if found.Result.IsError || !strings.Contains(found.Result.Content[0].Text, `"github__create_issue"`) {
		t.Fatalf("find: %+v", found)
	}
	ran := readMCP(t, hubPostAt(h, asked, here, toolsCall(hubCallTool, `{"name":"github__create_issue","arguments":{"title":"a"}}`)))
	if ran.Result.IsError || ran.Result.Content[0].Text != "ran github create_issue" {
		t.Fatalf("call_tool: %+v", ran)
	}

	for _, path := range []string{HubMCPAll, HubMCPAll + "?tools=all", HubMCPAll + "?other=on-demand"} {
		if got := listedNames(t, readMCP(t, hubPostAt(h, path, here, toolsList))); len(got) != len(many)+1 {
			t.Fatalf("%s listed %v", path, got)
		}
	}

	withHub(t, &fakeHub{on: true, tools: map[string][]HubTool{"": manyHubTools(hubOnDemandOver)}})
	if got := listedNames(t, readMCP(t, hubPostAt(h, asked, here, toolsList))); len(got) != hubOnDemandOver+1 {
		t.Fatalf("with %d tools, asked listed %v", hubOnDemandOver, got)
	}

	withHub(t, f)
	s := settings.Load()
	s.RouterAllTools = true
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		s := settings.Load()
		s.RouterAllTools = false
		settings.Save(s)
	})
	if got := listedNames(t, readMCP(t, hubPostAt(h, asked, here, toolsList))); len(got) != len(many)+1 {
		t.Fatalf("with every tool whole, asked listed %v", got)
	}
}

// A tool its server marks always loaded (Magpie Artifacts' publish) is
// listed whole beside find_tools and call_tool, with its _meta, so an
// agent declares it to its model and an ask for a page reaches it
// without naming it; the server's other tools, the guide included, stay
// behind find_tools. Turned off, the mark lists nothing more.
func TestHubOnDemandKeepsAlwaysLoaded(t *testing.T) {
	fresh(t)
	tools := manyHubTools(hubOnDemandOver + 2)
	var pub map[string]json.RawMessage
	for _, x := range artifactsMCPTools() {
		m := x.(map[string]any)
		spec := map[string]json.RawMessage{}
		for k, v := range m {
			spec[k], _ = json.Marshal(v)
		}
		if m["name"] == artifactPublishTool {
			pub = spec
		}
		tools = append(tools, HubTool{Server: artifactsServerName, Tool: m["name"].(string), Spec: spec})
	}
	withHub(t, &fakeHub{on: true, tools: map[string][]HubTool{"opencode": tools}})
	h := lanGuard(New().Handler())
	body := hubPost(h, "opencode", here, toolsList).Body.String()
	want := HubToolName(artifactsServerName, artifactPublishTool)
	if got := listedNames(t, readMCP(t, hubPost(h, "opencode", here, toolsList))); !slices.Equal(got, []string{hubFindTool, hubCallTool, want, hubCodeTool}) {
		t.Fatalf("listed %v", got)
	}
	if !strings.Contains(body, `"anthropic/alwaysLoad":true`) || !strings.Contains(body, `"antigravity/alwaysLoad":true`) {
		t.Fatalf("the publish tool's _meta is gone: %s", body)
	}
	delete(pub, "_meta")
	if got := listedNames(t, readMCP(t, hubPost(h, "opencode", here, toolsList))); !slices.Equal(got, []string{hubFindTool, hubCallTool, hubCodeTool}) {
		t.Fatalf("without the mark, listed %v", got)
	}
}

// memory_search is declared whole to an agent that defers MCP tools
// behind a search of its own, and beside find_tools and call_tool on
// demand: agents shown the memory server by name only never searched it
// (af3g453f on X: 304 memories in a week, no search). Saving and the
// rest stay behind the search.
func TestHubMemorySearchAlwaysLoaded(t *testing.T) {
	fresh(t)
	tools := manyHubTools(hubOnDemandOver + 2)
	for _, x := range memoryMCPTools() {
		m := x.(map[string]any)
		spec := map[string]json.RawMessage{}
		for k, v := range m {
			spec[k], _ = json.Marshal(v)
		}
		tools = append(tools, HubTool{Server: memoryServerName, Tool: m["name"].(string), Spec: spec})
	}
	withHub(t, &fakeHub{on: true, tools: map[string][]HubTool{"opencode": tools, "agy": tools}})
	h := lanGuard(New().Handler())
	want := HubToolName(memoryServerName, memorySearchTool)
	if got := listedNames(t, readMCP(t, hubPost(h, "opencode", here, toolsList))); !slices.Equal(got, []string{hubFindTool, hubCallTool, want, hubCodeTool}) {
		t.Fatalf("on demand, listed %v", got)
	}
	var list struct {
		Result struct {
			Tools []map[string]json.RawMessage `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(hubPost(h, "agy", here, toolsList).Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	marked := map[string]bool{}
	for _, x := range list.Result.Tools {
		var name string
		json.Unmarshal(x["name"], &name)
		if strings.HasPrefix(name, memoryServerName+"__") {
			marked[name] = strings.Contains(string(x["_meta"]), `"anthropic/alwaysLoad":true`) && strings.Contains(string(x["_meta"]), `"antigravity/alwaysLoad":true`)
		}
	}
	if !marked[want] {
		t.Fatalf("agy's memory_search isn't marked always loaded: %v", marked)
	}
	for n, m := range marked {
		if m && n != want {
			t.Errorf("%s is marked always loaded too", n)
		}
	}
}

// A name the server doesn't list is asked of it all the same, and when the
// server refuses it, the answer says which of its tools are close: only
// "unknown tool" left a model to guess again (srafyhucl-cpu, #9654). The
// server's own words come first, as they were, and one that runs, or a
// listed tool that failed, or a server whose list isn't known is answered
// as before.
func TestHubUnlistedToolSaysWhatIsClose(t *testing.T) {
	fresh(t)
	var ts []HubTool
	for _, n := range []string{"get_me", "get_commit", "get_file_contents", "get_label", "get_latest_release", "get_tag", "get_teams", "issue_read", "issue_write"} {
		ts = append(ts, HubTool{Server: "github", Tool: n, Spec: hubSpec(n)})
	}
	f := &fakeHub{on: true,
		tools:   map[string][]HubTool{"opencode": ts},
		servers: map[string][]HubServer{"opencode": {{Name: "github"}, {Name: "down"}}},
	}
	f.call = func(_ context.Context, server, tool string) (json.RawMessage, error) {
		switch tool {
		case "old_name":
			return json.RawMessage(`{"content":[{"type":"text","text":"ran"}]}`), nil
		case "says_itself":
			return json.RawMessage(`{"content":[{"type":"text","text":"no such tool"}],"isError":true,"_meta":{"a":1}}`), nil
		case "bare":
			return json.RawMessage(`{"isError":true}`), nil
		}
		return nil, errors.New(`unknown tool "` + tool + `" (-32602)`)
	}
	withHub(t, f)
	h := lanGuard(New().Handler())
	const refused = `The MCP server github couldn't run get_issue: unknown tool "get_issue" (-32602)`
	issues := "github lists no tool called get_issue. Close to it:\n"
	for _, n := range []string{"issue_read", "issue_write", "get_me", "get_commit", "get_file_contents"} {
		issues += "- github__" + n + ": Does " + n + "\n"
	}
	every := "github lists no tool called %s. What it lists: github (9 tools: get_me, get_commit, get_file_contents, get_label, get_latest_release, get_tag, get_teams, issue_read, issue_write)."
	for _, c := range []struct {
		name string
		want []string
	}{
		{"github__get_issue", []string{refused, issues}},
		{"github__frobnicate", []string{`The MCP server github couldn't run frobnicate: unknown tool "frobnicate" (-32602)`, fmt.Sprintf(every, "frobnicate")}},
		{"github__says_itself", []string{"no such tool", fmt.Sprintf(every, "says_itself")}},
		{"github__bare", []string{fmt.Sprintf(every, "bare")}},
		{"github__old_name", []string{"ran"}},
		{"github__get_me", []string{`The MCP server github couldn't run get_me: unknown tool "get_me" (-32602)`}},
		{"down__get_issue", []string{`The MCP server down couldn't run get_issue: unknown tool "get_issue" (-32602)`}},
	} {
		for how, body := range map[string]string{
			"tools/call": toolsCall(c.name, `{}`),
			"call_tool":  toolsCall(hubCallTool, `{"name":"`+c.name+`"}`),
		} {
			m := readMCP(t, hubPost(h, "opencode", here, body))
			var got []string
			for _, p := range m.Result.Content {
				got = append(got, p.Text)
			}
			if m.Error != nil || !slices.Equal(got, c.want) || m.Result.IsError != (c.name != "github__old_name") {
				t.Errorf("%s %s: %q (error %v)\nwant %q", how, c.name, got, m.Result.IsError, c.want)
			}
		}
	}
	// a script is thrown both, so it can tell its model
	code, _ := json.Marshal(map[string]string{"code": `try { await tools.github__get_issue({}) } catch (e) { return e.message }`})
	if m := readMCP(t, hubPost(h, "opencode", here, toolsCall(hubCodeTool, string(code)))); m.Result.IsError || !strings.Contains(m.Result.Content[0].Text, refused+"\n"+strings.TrimSpace(issues)) {
		t.Errorf("run_code: %+v", m)
	}
	// the request log keeps the server's reason
	if rows := mcpRows(t); !slices.ContainsFunc(rows, func(r usage.Record) bool { return r.Requested == "github__get_issue" && r.Error == refused }) {
		t.Errorf("rows %+v", rows)
	}
}

// A name or a query of any length is answered at once: each word was
// compared with every tool's, and a request of megabytes of them kept a
// core busy long after its caller was gone. Past hubNameMax a name is no
// tool's, whatever it ends with, and of a query hubQueryMax is looked for.
func TestHubLongNamesAndQueriesAreBounded(t *testing.T) {
	fresh(t)
	f := &fakeHub{on: true,
		tools:   map[string][]HubTool{"opencode": manyHubTools(20)},
		servers: map[string][]HubServer{"opencode": {{Name: "github"}, {Name: "fs"}}},
	}
	f.call = func(_ context.Context, _, tool string) (json.RawMessage, error) {
		return json.RawMessage(`{"content":[{"type":"text","text":"ran ` + tool + `"}]}`), nil
	}
	withHub(t, f)
	h := lanGuard(New().Handler())
	call := func(tool string, args map[string]any) string {
		t.Helper()
		b, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		m := readMCP(t, hubPost(h, "opencode", here, toolsCall(tool, string(b))))
		if m.Error != nil || len(m.Result.Content) == 0 {
			t.Fatalf("%s: %+v", tool, m)
		}
		return m.Result.Content[0].Text
	}
	const tool = "github__create_issue"
	// as an agent names it, up to the longest one looked for
	most := strings.Repeat("a ", (hubNameMax-len(tool))/2) + tool
	if len(most) != hubNameMax {
		t.Fatalf("%d bytes, not %d", len(most), hubNameMax)
	}
	script := func(name string) string {
		return `try { return await tools[` + fmt.Sprintf("%q", name) + `]({}) } catch (e) { return e.message }`
	}
	if got := call(hubCallTool, map[string]any{"name": most}); got != "ran create_issue" {
		t.Errorf("call_tool of a name of %d: %.300q", len(most), got)
	}
	if got := call(hubCodeTool, map[string]any{"code": script(most)}); !strings.Contains(got, "ran create_issue") {
		t.Errorf("run_code of a name of %d: %.300q", len(most), got)
	}
	// past it neither found nor near anything
	long := "a " + most
	if got, want := call(hubCallTool, map[string]any{"name": long}), "No tool is called "+long+". "+hubFindTool+" gives the tools' names."; got != want {
		t.Errorf("call_tool of a name of %d: %.600q", len(long), got)
	}
	if got := call(hubCodeTool, map[string]any{"code": script(long)}); !strings.Contains(got, "no tool is called "+long) || strings.Contains(got, "close to it") {
		t.Errorf("run_code of a name of %d: %.600q", len(long), got)
	}
	// one a server is asked for that it doesn't list
	if near := hubNear(hubTools(context.Background(), "opencode"), "create_issue"+strings.Repeat("_x", hubNameMax)); near != nil {
		t.Errorf("%d tools near a name past hubNameMax", len(near))
	}
	// a query is looked for by its start alone
	var many strings.Builder
	for i := range hubQueryMax {
		fmt.Fprintf(&many, "w%d ", i)
	}
	if n := len(strings.Join(hubKeyWords(many.String()), "")); n == 0 || n > hubQueryMax {
		t.Errorf("%d bytes of key words from a query of %d", n, many.Len())
	}
	if n := len(strings.Join(hubKeyWords(strings.Repeat("截图", hubQueryMax)), "")); n == 0 || n > hubQueryMax {
		t.Errorf("%d bytes of key words from a long Chinese query", n)
	}
	if got := call(hubFindTool, map[string]any{"query": "create issue" + strings.Repeat(" ", hubQueryMax) + many.String()}); !strings.Contains(got, tool) {
		t.Errorf("find_tools with a long query: %.300q", got)
	}
}

// A tool the user pinned in the Library (nuzar_0 on X) is listed whole
// beside find_tools, and what its server said in _meta stays.
func TestHubPinnedToolListedWhole(t *testing.T) {
	fresh(t)
	tools := manyHubTools(hubOnDemandOver + 2)
	was := tools[3].Spec
	was["_meta"] = json.RawMessage(`{"acme/kind":"note"}`)
	tools[3].Spec = HubAlwaysLoad(was)
	if string(was["_meta"]) != `{"acme/kind":"note"}` {
		t.Fatalf("the server's own spec was changed: %s", was["_meta"])
	}
	withHub(t, &fakeHub{on: true, tools: map[string][]HubTool{"opencode": tools}})
	h := lanGuard(New().Handler())
	rec := hubPost(h, "opencode", here, toolsList)
	body := rec.Body.String()
	want := HubToolName(tools[3].Server, tools[3].Tool)
	if got := listedNames(t, readMCP(t, hubPost(h, "opencode", here, toolsList))); !slices.Equal(got, []string{hubFindTool, hubCallTool, want, hubCodeTool}) {
		t.Fatalf("listed %v", got)
	}
	for _, m := range []string{`"acme/kind":"note"`, `"anthropic/alwaysLoad":true`, `"antigravity/alwaysLoad":true`} {
		if !strings.Contains(body, m) {
			t.Fatalf("no %s in %s", m, body)
		}
	}
}
