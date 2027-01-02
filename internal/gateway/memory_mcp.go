package gateway

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/access"
	// search by meaning, when switched on (memory.Semantic)
	"github.com/yetone/magpie/internal/mcprelay"
	_ "github.com/yetone/magpie/internal/memembed"
	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/internal/uncpath"
	"github.com/yetone/magpie/internal/usage"
)

// magpie's memory (internal/memory) is an MCP server every agent can mount,
// so what one agent learns of the user, another knows: memory_search,
// memory_save, memory_forget and memory_context (who the caller is taken
// for), Streamable HTTP at MemoryMCPPath, served
// as SearchMCPPath is (serveMCP), to the agents on this computer alone.
// The Library gives it as `magpie mcp memory`, which passes each message on with the folder the
// agent started it in (MemoryCwdHeader) and the client's name from its
// initialize (MemoryClientHeader); behind the hub, the call's _meta names
// the agent's roots and client (HubRootsMeta, HubClientMeta).
//
// A memory is kept for everyone (global), for one project (the git
// repository the agent works in, by its remote, so every clone and
// worktree shares it) or for one agent. Searches look in the global ones,
// the agent's own and the project's.

// MemoryMCPPath is where the memory MCP server is served.
const MemoryMCPPath = mcprelay.MemoryPath

// MemoryCwdHeader and MemoryClientHeader are the folder `magpie mcp
// memory` was started in and the client name the agent gave at initialize.
const (
	MemoryCwdHeader    = mcprelay.CwdHeader
	MemoryClientHeader = mcprelay.ClientHeader
	// MemoryProject*Header carry the project the memory stdio bridge found on
	// the agent's computer. They are used only for a remote request that has
	// already passed the Memory gateway-key permission check.
	MemoryProjectKeyHeader  = mcprelay.ProjectKeyHeader
	MemoryProjectNameHeader = mcprelay.ProjectNameHeader
	MemoryProjectRootHeader = mcprelay.ProjectRootHeader
)

const (
	memorySearchTool  = "memory_search"
	memorySaveTool    = "memory_save"
	memoryForgetTool  = "memory_forget"
	memoryContextTool = "memory_context"
)

const memoryServerName = "magpie-memory"

func (s *Server) memoryMCP(w http.ResponseWriter, r *http.Request) {
	if !memoryReaches(r) {
		http.Error(w, "magpie's memory MCP server answers the agents on this computer, and another computer's only while magpie is shared and by a gateway key let use Magpie Memory (the key's ··· › Advanced in magpie's gateway keys, or `magpie gateway-key memory <id> on`); never a web page", http.StatusForbidden)
		return
	}
	serveMCP(w, r, "magpie's memory", memoryServerName, 1<<20, s.memoryMCPCall)
}

// memoryReaches is whether r may read and write magpie's memory: what is
// known about this computer's user, and what goes into every agent's
// instructions here (the digest). An agent on this computer may; another
// computer's only while magpie is shared, by a gateway key the user let
// use it themselves (access.Key.Memory, Niapyaya on X: an agent on a
// remote machine saving to it), as the hub gives it (HubVisitor's
// Memory). Any other key, which may be a friend's and uses every MCP
// server unless held to some, and a web page, one Settings lists and that
// sends a key included, are turned away. From elsewhere a page is told by
// hubFromPage, not fromBrowser, whose Sec-Fetch-Mode Node's fetch sends
// too (#5522): the MCP SDK's own transport, which a remote agent uses.
func memoryReaches(r *http.Request) bool {
	if local(r) {
		return !fromBrowser(r)
	}
	return sharedWith(r) && access.Caller(r.Context()).Memory && !hubFromPage(r)
}

var memoryKinds = strings.Join(memory.Kinds, ", ")

func memoryMCPTools() []any {
	return []any{
		map[string]any{
			"name":  memorySearchTool,
			"title": "Search memory",
			"description": "Searches what is remembered from earlier conversations with the user, in any agent: their preferences, rules, facts about them and their projects, how things are done. " +
				"Search before asking the user something they may have told you before, and when starting work in a project. With no query, lists the memories. " +
				"What the user asks for now goes before a remembered preference: for this task leave out the one it conflicts with, and keep the memory as it is.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":   map[string]any{"type": "string", "description": "What to look for, in a few words"},
					"scope":   map[string]any{"type": "string", "enum": []string{"all", "project", "global"}, "description": "project: this project's memories; global: those for every project; all (default): both, and yours"},
					"kind":    map[string]any{"type": "string", "description": "Only memories of this kind: " + memoryKinds},
					"project": map[string]any{"type": "string", "description": "Another project than the one you work in: its folder on this computer (absolute, or relative to yours), or its key as memory_context shows it (github.com/owner/repo)"},
					"tags":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Only memories with every one of these tags"},
					"limit":   map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "default": 10},
				},
			},
			"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
			// declared whole, never behind the agent's own tool search
			// (hubAlwaysLoaded): Codex, Antigravity and agy show a deferred
			// server's tools by name only, and their agents never searched
			// memory, its "when starting work" unread (af3g453f on X)
			"_meta": hubAlwaysLoadMeta(),
		},
		map[string]any{
			"name":  memorySaveTool,
			"title": "Save memory",
			"description": "Remembers one thing for later conversations, in every agent: what the user asks you to remember, a preference or rule they state, a correction they make, a fact about them or the project that will still hold next time. " +
				"One fact per memory, written so it reads on its own. Don't save what is in the code or its history, a task's progress, or secrets. " +
				"Memory is for what holds for the user across projects. A rule, convention or fact of one project belongs in that project's own instruction files or docs (AGENTS.md and the like) when it keeps them: offer to write it there instead, and don't save what they already say or what disagrees with them. " +
				"Saving what is already remembered merges into it; with id, changes that memory.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"text":    map[string]any{"type": "string", "description": "The memory, one self-contained fact or instruction"},
					"kind":    map[string]any{"type": "string", "enum": memory.Kinds, "description": "profile: who the user is; preference: how they like things; rule: what must or must not be done; reference: where something is; fact: something true of a project; procedure: how something is done; episode: a decision or event worth recalling"},
					"scope":   map[string]any{"type": "string", "enum": []string{"project", "global", "agent"}, "description": "project: holds only in this project (default for facts, references, procedures and episodes); global: holds everywhere (default for profile, preference and rule); agent: only for you"},
					"tags":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "A few words to find it by (a topic, a tool, a language)"},
					"why":     map[string]any{"type": "string", "description": "Why it holds, when the user said, so it can be judged later"},
					"id":      map[string]any{"type": "string", "description": "A memory's id, to change that memory rather than save a new one"},
					"project": map[string]any{"type": "string", "description": "Another project than the one you work in: its folder on this computer (absolute, or relative to yours), or its key as memory_context shows it (github.com/owner/repo)"},
				},
				"required": []string{"text"},
			},
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
		map[string]any{
			"name":        memoryForgetTool,
			"title":       "Forget memory",
			"description": "Sets a memory aside when the user says it is wrong or no longer holds. It is kept for the user to look at, but no longer searched or given to agents.",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"id": map[string]any{"type": "string", "description": "The memory's id, from memory_search"}},
				"required":   []string{"id"},
			},
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": true, "openWorldHint": false},
		},
		map[string]any{
			"name":        memoryContextTool,
			"title":       "Memory context",
			"description": "Says who the memory server takes you for: the agent \"only for you\" is kept for, the project \"this project\" means, how each was found, and where a search looks. Check it before saving or moving memories for an agent or a project.",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"project": map[string]any{"type": "string", "description": "A project to check instead of the one you work in, as memory_search and memory_save take it"}},
			},
			"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
		},
	}
}

// memoryMCPCall answers one request: its result, or its JSON-RPC error.
func (s *Server) memoryMCPCall(r *http.Request, m mcpMessage) (any, map[string]any) {
	switch m.Method {
	case "initialize":
		rememberMemoryClient(r, m)
		return map[string]any{
			"protocolVersion": mcpVersion(m),
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": memoryServerName, "title": "Magpie Memory", "version": Version},
			"instructions":    "Memory shared by every agent the user works with. Search it when starting a task, and before asking the user something they may have said before; save what they ask to be remembered, and preferences, rules and corrections they state; forget what they say no longer holds.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": memoryMCPTools()}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
			Meta      json.RawMessage `json:"_meta"`
		}
		if err := json.Unmarshal(m.Params, &p); err != nil {
			return nil, map[string]any{"code": -32602, "message": "invalid params: " + err.Error()}
		}
		var a memoryArgs
		if len(p.Arguments) > 0 {
			if err := json.Unmarshal(p.Arguments, &a); err != nil {
				return toolResult("the arguments don't read: "+err.Error(), true), nil
			}
		}
		c := memoryCallerOf(r, p.Meta)
		var said string
		var err error
		switch p.Name {
		case memorySearchTool, memorySaveTool, memoryContextTool:
			if c, err = c.inProject(a.Project); err != nil {
				return toolResult(err.Error(), true), nil
			}
		}
		switch p.Name {
		case memorySearchTool:
			said, err = memorySearch(c, a)
		case memorySaveTool:
			said, err = memorySave(c, a)
		case memoryForgetTool:
			said, err = memoryForget(a)
		case memoryContextTool:
			said, ctx := memoryContext(c)
			res := toolResult(said, false)
			res["structuredContent"] = ctx
			return res, nil
		default:
			return nil, map[string]any{"code": -32602, "message": "unknown tool " + p.Name + ": this server has " + memorySearchTool + ", " + memorySaveTool + ", " + memoryForgetTool + " and " + memoryContextTool}
		}
		if err != nil {
			return toolResult(err.Error(), true), nil
		}
		return toolResult(said, false), nil
	}
	return nil, map[string]any{"code": -32601, "message": "method not found: " + m.Method}
}

type memoryArgs struct {
	Query string    `json:"query"`
	Text  string    `json:"text"`
	Kind  string    `json:"kind"`
	Scope string    `json:"scope"`
	Tags  flexTags  `json:"tags"`
	Why   string    `json:"why"`
	ID    string    `json:"id"`
	Limit flexCount `json:"limit"`
	// Project is another project than the caller's: a folder, or a
	// project's key (memoryCaller.inProject)
	Project string `json:"project"`
}

// flexTags are tags as a model may write them: a list, or one string of
// them split at commas.
type flexTags []string

func (t *flexTags) UnmarshalJSON(b []byte) error {
	var l []string
	if json.Unmarshal(b, &l) == nil {
		*t = l
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return nil // anything else is no tags
	}
	*t = strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '，' })
	return nil
}

// flexCount is a count as a model may write it: a number, or one in a
// string; 0 for anything else.
type flexCount int

func (c *flexCount) UnmarshalJSON(b []byte) error {
	if n := searchCountArg(b); n != nil {
		*c = flexCount(*n)
	}
	return nil
}

// memoryCaller is who calls: the agent, by magpie's id for it ("" when
// it can't be told), and the project it works in (nil when none).
type memoryCaller struct {
	agent   string
	project *memory.Project
	dir     string
	// how the agent and the project were found, for memory_context
	agentFrom, projectFrom string
	// asked is the project argument the call named ("" for none)
	asked bool
	// elsewhere: dir is on the agent's computer, as its memory bridge
	// named it, not a folder here to look in
	elsewhere bool
	// remoteKey is the gateway key of a caller on another computer, "" for
	// one on this
	remoteKey string
}

// memoryCallerOf is the caller of r: the agent its key or User-Agent
// names, else the client the hub's _meta or `magpie mcp memory` names;
// the project of the folder the hub's _meta names, else the folder `magpie
// mcp memory` runs in, else the one the agent says when asked (roots/list)
// or the Codex turn names. An agent on another computer has no folder
// here: the project its `magpie mcp memory` found there, named in
// MemoryProject*Header, is taken instead (#8880).
func memoryCallerOf(r *http.Request, rawMeta json.RawMessage) memoryCaller {
	var meta hubCallMeta
	var extra struct {
		Roots  *[]string `json:"magpie/roots"`
		Client string    `json:"magpie/client"`
		Key    string    `json:"magpie/key"`
	}
	if len(rawMeta) > 0 {
		json.Unmarshal(rawMeta, &meta)
		json.Unmarshal(rawMeta, &extra)
	}
	// the client the hub or `magpie mcp memory` names first: their own
	// requests go under magpie's key and a Go User-Agent
	c := memoryCaller{}
	for i, name := range []string{extra.Client, r.Header.Get(MemoryClientHeader)} {
		if c.agent == "" && strings.TrimSpace(name) != "" {
			c.agent = memoryAgent(usage.AgentOf(name))
			c.agentFrom = []string{"the client the MCP router names", "the client named at magpie mcp memory's initialize"}[i]
		}
	}
	if c.agent == "" {
		if c.agent = memoryAgent(callerOf(r).agent); c.agent != "" {
			c.agentFrom = "the request's key or User-Agent"
		}
	}
	if c.agent == "" {
		// the client the session's initialize named (#6392): Codex's
		// HTTP client says nothing of itself but there
		if c.agent = memoryClients.of(r.Header.Get("Mcp-Session-Id")); c.agent != "" {
			c.agentFrom = "the client named at this session's initialize"
		}
	}
	if !local(r) {
		// A remote agent's folder is not on this computer, so ProjectOf cannot
		// inspect it. The memory bridge computed this metadata locally. The
		// request has already passed memoryReaches, which requires a key the
		// user explicitly enabled for Memory. Such a caller could name any
		// known project with the project argument already; a folder-only
		// project is kept apart under its key (#8880).
		key := strings.TrimSpace(r.Header.Get(MemoryProjectKeyHeader))
		keyID := access.Caller(r.Context()).KeyID
		c.remoteKey = keyID
		if strings.HasPrefix(key, "dir:") && keyID == "" {
			key = "" // no key of its own to keep it apart under
		}
		if key != "" && len(key) <= 512 && !strings.ContainsAny(key, "\r\n") {
			name := strings.TrimSpace(r.Header.Get(MemoryProjectNameHeader))
			if len(name) > 256 || strings.ContainsAny(name, "\r\n") {
				name = ""
			}
			root := strings.TrimSpace(r.Header.Get(MemoryProjectRootHeader))
			// kept with the project, which a computer looks at later and this
			// one's memories are synced to others: on Windows a look at a
			// path on a stranger's computer sends it the user's sign-in
			if len(root) > 4096 || strings.ContainsAny(root, "\r\n") || uncpath.OnWindows(root) != "" {
				root = ""
			}
			// A path-only project has no repository identity to share. Keep it
			// separate for each gateway key so remote paths cannot collide with
			// this computer or another user's remote project.
			if strings.HasPrefix(key, "dir:") {
				key = "dir:remote:" + keyID + ":" + strings.TrimPrefix(key, "dir:")
			}
			if name == "" {
				name = filepath.Base(strings.TrimRight(key, "/"))
			}
			c.project = &memory.Project{Key: key, Name: name}
			if root != "" {
				c.project.Roots = []string{root}
			}
			c.dir, c.projectFrom, c.elsewhere = root, "the project named by the remote memory bridge", true
		}
		return c
	}
	if id := boundedClient(extra.Key); id != "" {
		// the MCP router's own request, for a caller on another computer: it
		// names no folder here, and the ones it names are kept under its key,
		// as they are at this server's own address (weixinzhuyi on Discord)
		c.remoteKey = id
		return c
	}
	var dirs []string
	var from string
	if extra.Roots != nil {
		// behind the hub: its roots, none when the agent has none
		dirs, from = rootDirs(*extra.Roots), "the roots the MCP router names"
	} else if d := strings.TrimSpace(r.Header.Get(MemoryCwdHeader)); d != "" {
		dirs, from = []string{d}, "the folder the client runs in"
	} else {
		dirs, from = rootDirs(hubRoots(r, meta)), "the agent's roots or its Codex thread"
	}
	for _, d := range dirs {
		if p := memory.ProjectOf(d); p != nil {
			c.project, c.dir, c.projectFrom = p, d, from
			break
		}
	}
	return c
}

// memoryAgent is id when it names an agent: not magpie itself, nor an
// HTTP library (curl, Go's), which says nothing of which agent; else "".
func memoryAgent(id string) string {
	l := strings.ToLower(strings.TrimSpace(id))
	if strings.HasPrefix(l, "codex") {
		// codex-mcp-client, codex-tui, codex_cli_rs: Codex, as `magpie
		// mcp memory` and the sessions know it
		return "codex"
	}
	if l == "" || l == "magpie" || l == "other" || l == "go-http-client" || usage.IsLibrary(l) {
		return ""
	}
	if agentKept(id) != id {
		return ""
	}
	return id
}

// rootDirs are the folders of file URIs.
func rootDirs(uris []string) []string {
	out := []string{}
	for _, u := range uris {
		p, err := url.Parse(u)
		if err != nil || p.Scheme != "file" || p.Path == "" {
			continue
		}
		d := filepath.FromSlash(p.Path)
		if len(d) > 2 && d[0] == filepath.Separator && d[2] == ':' {
			d = d[1:] // file:///C:/p is C:\p
		}
		out = append(out, d)
	}
	return out
}

// inProject is c in the project a call names (memoryArgs.Project): a
// folder on this computer, absolute or under the caller's own, or the key
// (or the one name) of a project memory knows. "" leaves c as it is. A
// folder an agent on another computer names, and this one hasn't, is that
// computer's (folderThere).
// Behind the router or stdio the folder is the caller's, so a migration
// run from one project can keep memories for another, and say which.
func (c memoryCaller) inProject(arg string) (memoryCaller, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return c, nil
	}
	folder := func(d string) (memoryCaller, bool) {
		st, err := os.Stat(d)
		if err != nil || !st.IsDir() {
			return c, false
		}
		p := memory.ProjectOf(d)
		if p == nil {
			return c, false
		}
		c.project, c.dir, c.projectFrom, c.asked, c.elsewhere = p, d, "the project argument (a folder)", true, false
		return c, true
	}
	if why := uncpath.Refusal(arg); why != "" {
		return c, searchMCPError("magpie " + why)
	}
	if filepath.IsAbs(arg) {
		if out, ok := folder(filepath.Clean(arg)); ok {
			return out, nil
		}
		if c.remoteKey == "" {
			return c, searchMCPError(fmt.Sprintf("project %q isn't a folder on this computer", arg))
		}
	}
	if c.remoteKey != "" {
		if dir := absThere(arg); dir != "" {
			return c.folderThere(arg, dir)
		}
	}
	_, known, err := memory.All()
	if err != nil {
		return c, fmt.Errorf("memory can't be read now: %v", err)
	}
	key := strings.TrimPrefix(arg, "project:")
	var byName []*memory.Project
	for k, p := range known {
		if strings.EqualFold(k, key) {
			byName = []*memory.Project{p}
			break
		}
		if strings.EqualFold(p.Name, key) {
			byName = append(byName, p)
		}
	}
	if len(byName) == 1 {
		p := byName[0]
		c.project, c.dir, c.projectFrom, c.asked, c.elsewhere = &memory.Project{Key: p.Key, Name: p.Name, Roots: p.Roots}, "", "the project argument (a key)", true, false
		if len(p.Roots) > 0 {
			c.dir = p.Roots[len(p.Roots)-1]
		}
		return c, nil
	}
	// a folder relative to the agent's own, unless that is on its computer
	if c.dir != "" && !c.elsewhere {
		if out, ok := folder(filepath.Join(c.dir, arg)); ok {
			return out, nil
		}
	}
	if len(byName) > 1 {
		var keys []string
		for _, p := range byName {
			keys = append(keys, p.Key)
		}
		slices.Sort(keys)
		return c, searchMCPError(fmt.Sprintf("project %q names %d projects: give one's key (%s)", arg, len(keys), strings.Join(keys, ", ")))
	}
	keys := slices.Sorted(maps.Keys(known))
	if len(keys) > 10 {
		keys = append(keys[:10], "…")
	}
	have := "none yet"
	if len(keys) > 0 {
		have = strings.Join(keys, ", ")
	}
	return c, searchMCPError(fmt.Sprintf("project %q is neither a folder here nor a project memory knows (it knows %s)", arg, have))
}

// absThere is p with slashes and cleaned when it is absolute on some
// system, which needn't be this one: the agent may run on Windows and
// magpie on Linux. "" when it isn't.
func absThere(p string) string {
	drive := len(p) > 2 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') &&
		(p[0] >= 'a' && p[0] <= 'z' || p[0] >= 'A' && p[0] <= 'Z')
	if drive || strings.HasPrefix(p, `\\`) {
		p = strings.ReplaceAll(p, `\`, "/")
	} else if !strings.HasPrefix(p, "/") {
		return ""
	}
	if strings.HasPrefix(p, "//") {
		return "/" + path.Clean(p[1:]) // \\server\share keeps both
	}
	return path.Clean(p)
}

// folderThere is c in folder arg of the agent's own computer, dir as
// absThere gives it: the project its memory bridge named when the folder
// is that one's, else the folder by itself, kept apart under the caller's
// key as the bridge's are. What repository it is in can't be seen from
// here.
func (c memoryCaller) folderThere(arg, dir string) (memoryCaller, error) {
	if len(arg) > 4096 || strings.ContainsAny(arg, "\r\n") {
		return c, searchMCPError("project isn't a folder's path")
	}
	if why := uncpath.OnWindows(arg); why != "" {
		return c, searchMCPError("magpie " + why)
	}
	c.asked, c.projectFrom = true, "the project argument (a folder on the agent's computer)"
	if c.elsewhere && c.project != nil && c.dir != "" {
		root := absThere(c.dir)
		inRepo := !strings.HasPrefix(c.project.Key, "dir:") && strings.HasPrefix(dir, strings.TrimSuffix(root, "/")+"/")
		if root != "" && (dir == root || inRepo) {
			return c, nil
		}
	}
	c.project = &memory.Project{Key: "dir:remote:" + c.remoteKey + ":" + dir, Name: path.Base(dir), Roots: []string{arg}}
	c.dir, c.elsewhere = arg, true
	return c, nil
}

// memoryContext is who the server takes c for, and where its searches
// look: as text, and as an object for a script to check.
func memoryContext(c memoryCaller) (string, map[string]any) {
	scopes, _ := c.scopes("")
	ctx := map[string]any{"server": map[string]any{"name": memoryServerName, "version": Version}, "scopes": scopes}
	var b strings.Builder
	if c.agent != "" {
		ctx["agent"] = map[string]any{"id": c.agent, "from": c.agentFrom}
		fmt.Fprintf(&b, "Agent: %s (from %s); scope agent keeps memories for it alone.\n", c.agent, c.agentFrom)
	} else {
		ctx["agent"] = nil
		b.WriteString("Agent: unknown. Nothing named the client: an MCP client names itself at initialize (clientInfo.name) on this session; until then scope agent can't be used.\n")
	}
	if c.project != nil {
		p := map[string]any{"key": c.project.Key, "name": c.project.Name, "scope": memory.ScopeOf(c.project), "from": c.projectFrom}
		if c.dir != "" {
			p["folder"] = c.dir
		}
		ctx["project"] = p
		fmt.Fprintf(&b, "Project: %s (%s), from %s", c.project.Key, c.project.Name, c.projectFrom)
		if c.dir != "" {
			fmt.Fprintf(&b, ", folder %s", c.dir)
		}
		b.WriteString("; scope project keeps memories there.\n")
	} else {
		ctx["project"] = nil
		b.WriteString("Project: none. None of your folders is known here: give memory_search and memory_save a project (a folder, or a key), or run magpie mcp memory in the project's folder.\n")
	}
	fmt.Fprintf(&b, "A search with scope all looks in: %s.\nmagpie-memory %s", strings.Join(scopes, ", "), Version)
	return b.String(), ctx
}

// whereSaid is where a search for c looked, the last line of its answer.
func (c memoryCaller) whereSaid(scopes []string) string {
	var parts []string
	for _, s := range scopes {
		switch {
		case s == memory.Global:
			parts = append(parts, "everywhere")
		case strings.HasPrefix(s, "project:"):
			parts = append(parts, "project "+strings.TrimPrefix(s, "project:"))
		case s == "agent:codex-mcp-client" && c.agent == "codex":
		case strings.HasPrefix(s, "agent:"):
			parts = append(parts, "agent "+strings.TrimPrefix(s, "agent:"))
		}
	}
	return "(looked in: " + strings.Join(parts, ", ") + ")"
}

// scopes are the scopes a search for c looks in.
func (c memoryCaller) scopes(which string) ([]string, error) {
	proj := memory.ScopeOf(c.project)
	switch strings.ToLower(strings.TrimSpace(which)) {
	case "", "all":
		out := []string{memory.Global}
		if proj != "" {
			out = append(out, proj)
		}
		if c.agent != "" {
			out = append(out, "agent:"+c.agent)
			if c.agent == "codex" {
				// kept under Codex's MCP client name before it was Codex
				out = append(out, "agent:codex-mcp-client")
			}
		}
		return out, nil
	case "global":
		if c.asked {
			return nil, searchMCPError("a project goes with scope project or all, not global")
		}
		return []string{memory.Global}, nil
	case "project":
		if proj == "" {
			return nil, memoryNoProject()
		}
		return []string{proj}, nil
	}
	return nil, fmt.Errorf("scope %q isn't all, project or global", which)
}

func memoryNoProject() error {
	return searchMCPError("there is no project here: the folder you work in isn't known to the memory server. Use scope global, or work in a project folder")
}

func memorySearch(c memoryCaller, a memoryArgs) (string, error) {
	scopes, err := c.scopes(a.Scope)
	if err != nil {
		return "", err
	}
	q := memory.Query{Text: a.Query, Scopes: scopes, Tags: a.Tags, Limit: min(max(int(a.Limit), 0), 50)}
	if q.Limit == 0 {
		q.Limit = 10
	}
	if k := strings.ToLower(strings.TrimSpace(a.Kind)); k != "" {
		if !slices.Contains(memory.Kinds, k) {
			return "", fmt.Errorf("kind %q isn't one of %s", a.Kind, memoryKinds)
		}
		q.Kinds = []string{k}
	}
	hits, err := memory.Search(q)
	if err != nil {
		return "", fmt.Errorf("memory can't be read now: %v", err)
	}
	if len(hits) == 0 {
		if strings.TrimSpace(a.Query) == "" {
			return "Nothing is remembered here yet. " + c.whereSaid(scopes), nil
		}
		return "Nothing remembered matches " + quotedQuery(a.Query) + ". " + c.whereSaid(scopes), nil
	}
	var b strings.Builder
	for _, h := range hits {
		b.WriteString(memoryLine(h.Memory, c))
		b.WriteString("\n")
	}
	b.WriteString(c.whereSaid(scopes))
	return b.String(), nil
}

// memoryLine is one memory as an agent reads it: its id, kind, where it
// holds, tags, text and why.
func memoryLine(m *memory.Memory, c memoryCaller) string {
	where := "everywhere"
	switch {
	case strings.HasPrefix(m.Scope, "agent:"):
		where = "only for you (" + strings.TrimPrefix(m.Scope, "agent:") + ")"
	case strings.HasPrefix(m.Scope, "project:"):
		where = "this project (" + strings.TrimPrefix(m.Scope, "project:") + ")"
		if s := memory.ScopeOf(c.project); s != m.Scope {
			where = "project " + strings.TrimPrefix(m.Scope, "project:")
		}
	}
	l := fmt.Sprintf("[%s] %s, %s", m.ID, m.Kind, where)
	if len(m.Tags) > 0 {
		l += ", #" + strings.Join(m.Tags, " #")
	}
	if m.Pinned {
		l += ", pinned"
	}
	l += ", " + memoryStamp(m.Updated) + ": " + memory.Indented(m.Text, "  ")
	if m.Why != "" {
		l += " (why: " + strings.Join(strings.Fields(m.Why), " ") + ")"
	}
	return l
}

func quotedQuery(s string) string { b, _ := json.Marshal(strings.TrimSpace(s)); return string(b) }

func memorySave(c memoryCaller, a memoryArgs) (string, error) {
	in := memory.Input{}
	text := strings.TrimSpace(a.Text)
	if text == "" && a.ID == "" {
		return "", searchMCPError("memory_save needs the text to remember")
	}
	if text != "" {
		in.Text = &text
	}
	kind := strings.ToLower(strings.TrimSpace(a.Kind))
	if kind != "" {
		in.Kind = &kind
	}
	if a.Tags != nil {
		tags := []string(a.Tags)
		in.Tags = &tags
	}
	if w := strings.TrimSpace(a.Why); w != "" {
		in.Why = &w
	}
	which := strings.ToLower(strings.TrimSpace(a.Scope))
	if c.asked {
		// a project named is where the memory goes
		if which == "" {
			which = "project"
		}
		if which != "project" {
			return "", searchMCPError("a project goes with scope project, not " + which)
		}
	}
	if which == "" && a.ID == "" {
		// by kind (memory.DefaultScope); a save naming no kind holds
		// everywhere
		which = "global"
		if kind != "" && memory.DefaultScope(kind, c.project) != memory.Global {
			which = "project"
		}
	}
	var scope string
	switch which {
	case "":
	case "global":
		scope = memory.Global
	case "project":
		if c.project == nil {
			return "", memoryNoProject()
		}
		scope = memory.ScopeOf(c.project)
	case "agent":
		if c.agent == "" {
			return "", searchMCPError("the memory server can't tell which agent you are, so it can't keep a memory for you alone: use scope global or project")
		}
		scope = "agent:" + c.agent
	default:
		return "", fmt.Errorf("scope %q isn't project, global or agent", a.Scope)
	}
	if scope != "" {
		in.Scope = &scope
	}
	if id := strings.TrimSpace(a.ID); id != "" {
		if scope != "" && scope == memory.ScopeOf(c.project) {
			// its name and folders, for the Memory tab
			if err := memory.NoteProject(c.project); err != nil {
				return "", err
			}
		}
		m, err := memory.Edit(id, in, false)
		if err != nil {
			return "", err
		}
		return "Changed: " + memoryLine(m, c), nil
	}
	if kind == "" {
		k := memory.Fact
		in.Kind = &k
	}
	src := &memory.Source{Agent: c.agent, Dir: c.dir}
	var proj *memory.Project
	if scope == memory.ScopeOf(c.project) {
		proj = c.project
	}
	m, added, err := memory.Save(in, memory.FromAgent, src, proj)
	if err != nil {
		return "", err
	}
	if !added {
		return "Already remembered, merged: " + memoryLine(m, c), nil
	}
	return "Remembered: " + memoryLine(m, c) + projectFilesNote(c, m), nil
}

// projectInstructionFiles are the files, under a project's root, an agent
// reads the project's own instructions from.
var projectInstructionFiles = []string{"AGENTS.md", "CLAUDE.md", "GEMINI.md", ".github/copilot-instructions.md", ".cursorrules"}

// projectFilesNote points a save that belongs in the project's own
// instruction files there: a project's rules kept in memory too disagree
// with those files once the files are tidied (flying_crp on X). It is for
// a memory of the caller's project, or a rule or procedure kept for
// everyone, saved in a project that keeps such files; "" otherwise. It
// names only the files found, never this app nor a vendor.
func projectFilesNote(c memoryCaller, m *memory.Memory) string {
	// a remote agent's project files are on its computer, not here
	if c.project == nil || m == nil || c.elsewhere {
		return ""
	}
	inProject := m.Scope == memory.ScopeOf(c.project)
	switch {
	case inProject && m.Kind != memory.Profile && m.Kind != memory.Preference:
	case m.Scope == memory.Global && (m.Kind == memory.Rule || m.Kind == memory.Procedure):
	default:
		return ""
	}
	var found []string
	for _, root := range c.project.Roots {
		if uncpath.Refusal(root) != "" {
			continue // as memory's own projectHere: not looked at
		}
		for _, f := range projectInstructionFiles {
			if fi, err := os.Stat(filepath.Join(root, filepath.FromSlash(f))); err == nil && !fi.IsDir() {
				found = append(found, f)
			}
		}
		if len(found) > 0 {
			break
		}
	}
	if len(found) == 0 {
		return ""
	}
	files := strings.Join(found, ", ")
	if inProject {
		return "\nThis project keeps its own instructions in " + files + ". A rule or fact of the project is better written there, where everyone working on it reads it and it is kept up to date with the project: offer the user to add it there, and forget this memory once it is."
	}
	return "\nIf this holds only in this project, it belongs in the project's own " + files + " rather than in memory: offer the user to add it there, and forget this memory once it is."
}

func memoryForget(a memoryArgs) (string, error) {
	id := strings.TrimSpace(a.ID)
	if id == "" {
		return "", searchMCPError("memory_forget needs the memory's id, from memory_search")
	}
	m, err := memory.Forget(id)
	if err != nil {
		return "", err
	}
	return "Forgotten: [" + m.ID + "] " + memory.Indented(m.Text, "  "), nil
}

// memoryStamp is when a memory was last changed, in the reader's own zone
// with its offset (2026-11-11T04:30+08:00). A date alone, taken in UTC,
// put a memory on the day before or after the one the user lived
// (Norethcy on X). Memories saved before this are stored in UTC ("…Z")
// and are shown the same way.
func memoryStamp(t time.Time) string { return t.In(memoryZone()).Format("2006-01-02T15:04Z07:00") }

// memoryZone is the zone memoryStamp writes in: time.Local, a variable for
// tests, which must never swap time.Local itself (every goroutine still
// running reads it, so the swap is a race).
var memoryZone = func() *time.Location { return time.Local }

// memoryClients are the agents the clients of the memory server named at
// initialize, by Mcp-Session-Id: a client of the HTTP route says who it is
// there alone, and its calls carry no User-Agent of an agent's (#6392).
var memoryClients = &sessionClients{m: map[string]sessionClient{}}

type sessionClient struct {
	agent string
	at    time.Time
}

type sessionClients struct {
	mu sync.Mutex
	m  map[string]sessionClient
}

const (
	memoryClientsKept = 1024
	memoryClientsFor  = 24 * time.Hour
)

func (c *sessionClients) set(sid, agent string) {
	if sid == "" || agent == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if len(c.m) >= memoryClientsKept {
		for k, v := range c.m {
			if now.Sub(v.at) > memoryClientsFor {
				delete(c.m, k)
			}
		}
		for k := range c.m {
			if len(c.m) < memoryClientsKept {
				break
			}
			delete(c.m, k)
		}
	}
	c.m[sid] = sessionClient{agent, now}
}

func (c *sessionClients) of(sid string) string {
	if sid == "" {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.m[sid].agent
}

// rememberMemoryClient keeps the client name an initialize gave under the
// session it was given (or sent on).
func rememberMemoryClient(r *http.Request, m mcpMessage) {
	var p struct {
		ClientInfo struct {
			Name string `json:"name"`
		} `json:"clientInfo"`
	}
	if json.Unmarshal(m.Params, &p) != nil {
		return
	}
	agent := memoryAgent(usage.AgentOf(p.ClientInfo.Name))
	sid := r.Header.Get("Mcp-Session-Id")
	if x, _ := r.Context().Value(mcpExchangeKey{}).(*mcpExchange); x != nil && sid == "" {
		sid = x.w.Header().Get("Mcp-Session-Id")
	}
	memoryClients.set(sid, agent)
}

// RunClient names the agent behind a request to /mcp/run/<server>, the
// route only Codex is given: what its headers say, else Codex.
func RunClient(r *http.Request) string {
	if a := memoryAgent(agentOf(r)); a != "" {
		return a
	}
	return "codex"
}
