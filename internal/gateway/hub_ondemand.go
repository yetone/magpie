package gateway

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/yetone/magpie/internal/settings"
)

// The router's tools on demand (ArvinCharl on X, 11-04: MCP tools fill
// the context). An agent that searches its MCP tools itself, loading one
// only when its model asks for it, is given every tool: Claude Code
// (ENABLE_TOOL_SEARCH, agent/claude.go), Claude Desktop, whose Code tab is
// Claude Code, Codex (supports_search_tool, codexcat.go), Pi, whose MCP
// extension lists a server's tools only when they are searched for, Droid,
// which defers every MCP tool to its ToolSearch, and omp, which mounts
// them as xd:// devices named in a catalog, fx, and Antigravity and agy, which
// list an MCP tool by name only and read its schema file when it is called
// for; and OpenCode from 2 on, whose code mode searches them (hubByVersion).
// Any other agent sends every tool it is given, with its whole inputSchema,
// on every request, and so does one of those whose search the user turned
// off (HubSearchOff), so past hubOnDemandOver tools it is given two in their
// place: find_tools, which gives the tools that match what the model looks
// for with their parameters, and call_tool, which runs one by name. find_tools' own
// description names every server and its tools (hubFindSay), since a model
// picks a tool by what tools/list says and not every agent shows the
// instructions (Droid shows none); the instructions name them too
// (hubDetails). settings' RouterAllTools turns it off.

// hubFindTool and hubCallTool are the two tools. A tool of the hub's is
// <server>__<tool>, so neither is ever one of its tools' names.
const (
	hubFindTool = "find_tools"
	hubCallTool = "call_tool"
)

// hubOnDemandOver is how many tools an agent is given whole at most: a
// few tools cost less than a search before each call.
const hubOnDemandOver = 10

// hubSearchesItself are the agents that load MCP tools only when searched
// for, by their id without a WSL distro or a profile (hubKindOf:
// claude@wsl:Ubuntu, a Claude Code config folder's claude#work and omp's
// profile omp#work are claude, claude and omp).
// Droid (0.231) defers every MCP tool but GitHub's and agent-browser's to
// its ToolSearch, which matches the names and descriptions it is given, and
// omp (18.9) mounts every MCP tool as an xd:// device, its schema read only
// when asked for: given find_tools in their place, neither showed its
// model which tools were behind it (tao5010 on Discord, 11-04).
// Antigravity (agy 1.5.12) loads MCP tools lazily: its prompt names each
// server's tools and its own call tool for a lazy MCP tool says "Read the
// tool's schema file", one JSON file per tool under
// ~/.gemini/antigravity-cli/mcp/<server>/ (the binary's McpToolConfig has
// enable_lazy_load and SplitEnabledToolsByEagerLazy; a server marks a tool
// always loaded with `_meta` "antigravity/alwaysLoad"). Given find_tools in
// their place it searched twice (izhidigua on X, 11-19).
// The Library's Tools on demand row names them from HubFindsItself, so its
// words can't leave one out again (they named four of the six, 11-18).
// Cindy isn't one (T_t__biu on X, #7873, Cindy 0.1.146): the only runtime
// of its own that reaches /mcp/magpie/hub/cindy is its Codex (codex-home's
// config.toml; its Pi gets MCP servers only from Cindy's own database,
// which magpie never writes, and its Claude Code reads ~/.claude.json,
// hub/claude). That Codex defers MCP tools only for a model
// whose catalog entry has supports_search_tool, and Cindy's catalog
// (catalogWithModels in maker-host) copies the flag only for a GPT slug
// that matches its own bundled catalog: a model of magpie's under any other
// name gets the fallback entry, with no supports_search_tool, so Cindy's
// Codex sends every tool whole on every request. find_tools and call_tool
// are what keep those requests small.
var hubSearchers = []string{"claude", "claude-desktop", "codex", "pi", "droid", "omp", "fx", "agy", "antigravity"}

var hubSearchesItself = func() map[string]bool {
	m := map[string]bool{}
	for _, id := range hubSearchers {
		m[id] = true
	}
	return m
}()

// HubFindsItself is the agents given every tool whole because they search
// their MCP tools themselves (hubSearchesItself), by id, in the order the
// Library names them: one whose search the user turned off
// (HubSearchOff) is given its tools on demand and isn't named. After them
// come those that do from some version on (hubByVersion), when the one
// installed here does.
func HubFindsItself() []string {
	out := slices.DeleteFunc(slices.Clone(hubSearchers), hubSearchOff)
	for _, id := range hubByVersion {
		if HubFindsFrom != nil && HubFindsFrom(id, "") {
			out = append(out, id)
		}
	}
	return out
}

// HubOnDemandOver is hubOnDemandOver, for the Library to say.
const HubOnDemandOver = hubOnDemandOver

// hubFindFull is how many of find_tools' matches come with their
// parameters, and hubFindMore how many more it names after them.
const (
	hubFindFull = 5
	hubFindMore = 15
)

// HubOnDemandParam and HubOnDemandValue are the query the address for any
// other app (HubMCPAll) takes to give its tools on demand: which app
// connects there isn't known, so without it every tool is listed whole (an
// app that searches its MCP tools itself wants them so), and an app that
// sends every tool on every request asks for find_tools and call_tool with
// /mcp/magpie/hub?tools=on-demand (Passings_z on X, 11-21: their own
// harness got every tool with Tools on demand on).
const (
	HubOnDemandParam = "tools"
	HubOnDemandValue = "on-demand"
)

// HubOnDemandQuery is HubOnDemandParam=HubOnDemandValue, for the Library to
// give.
const HubOnDemandQuery = HubOnDemandParam + "=" + HubOnDemandValue

// hubAsksOnDemand is whether r asks for the tools on demand (HubOnDemandParam).
func hubAsksOnDemand(r *http.Request) bool {
	return r.URL.Query().Get(HubOnDemandParam) == HubOnDemandValue
}

// hubOnDemand is whether agent is given find_tools and call_tool in place
// of its n tools. The address for any other app ("") lists every tool
// unless asked for them on demand (hubAsksOnDemand).
func hubOnDemand(agent string, n int, asked bool) bool {
	if (agent == "" && !asked) || n <= hubOnDemandOver {
		return false
	}
	if hubSearchesItself[hubKindOf(agent)] && !hubSearchOff(HubAgentOf(agent)) {
		return false
	}
	return !settings.Ref().RouterAllTools
}

// HubSearchOff says whether an agent that searches its MCP tools itself
// (hubSearchesItself), by its id, has that search turned off by the
// user's own settings: a Claude Code with ENABLE_TOOL_SEARCH=false sends
// every tool it is given whole on every request, as any other agent does,
// so it is given them on demand (jjaychen1e on X, #7349: 89 tools, ~38K
// tokens, on each request, and a Claude Code past 50 deferred tools on a
// route that doesn't take them, whose loads change the tools mid-session,
// is one the user can turn search off for). agent.HubSearchOff, set by
// the cli; nil, every such agent searches.
var HubSearchOff func(agent string) bool

func hubSearchOff(agent string) bool { return HubSearchOff != nil && HubSearchOff(agent) }

// hubByVersion are the agents that search their MCP tools themselves from
// some version on, by their id, which is the name they give themselves in
// initialize's clientInfo too. OpenCode 2's code mode gives its model one
// tool in place of every MCP server's: execute, whose code calls them and
// finds them, with their signatures, by search. Given find_tools in their
// place, that search found only the tools always listed, and any other
// called by its own name was answered "Unknown tool … Did you mean
// tools.magpie.find_tools?" (samwei12, #6200; OpenCode 2.5.1 and 2.6.7
// run). OpenCode 1 sends every tool whole.
var hubByVersion = []string{"opencode"}

// HubFindsFrom says whether an agent of hubByVersion, by its id, searches
// its MCP tools itself at the version its client gave ("" for the one
// installed): the version does, and the user's settings leave its search
// on. agent.HubFindsFrom, set by the cli; nil, none does.
var HubFindsFrom func(agent, version string) bool

// hubOnDemandTo is hubOnDemand for the client of r, which may search its
// tools itself by its version (hubByVersion). One that didn't say its
// version, or runs on another computer, where its settings can't be read,
// is given them on demand, and so is one whose address asks for that.
func hubOnDemandTo(r *http.Request, agent string, n int) bool {
	if !hubOnDemand(agent, n, hubAsksOnDemand(r)) {
		return false
	}
	if hubAsksOnDemand(r) || HubFindsFrom == nil || !slices.Contains(hubByVersion, hubKindOf(agent)) || !(local(r) || fromWSL(r)) {
		return true
	}
	v := hubClientVersion(r)
	return v == "" || !HubFindsFrom(HubAgentOf(agent), v)
}

// hubMarkVersion ends the session id initialize gives r's client with the
// version the client says it is (magpie-….2.6.7), for an agent of
// hubByVersion under its own name. The client sends the id with every
// request after, so its tools/list is answered as its initialize was, by a
// magpie started again since too: magpie keeps no sessions, and OpenCode
// lists the tools again under the same id when it comes back.
func hubMarkVersion(r *http.Request, agent string, params json.RawMessage) {
	kind := hubKindOf(agent)
	if !slices.Contains(hubByVersion, kind) {
		return
	}
	var p struct {
		ClientInfo struct{ Name, Version string } `json:"clientInfo"`
	}
	json.Unmarshal(params, &p)
	x, _ := r.Context().Value(mcpExchangeKey{}).(*mcpExchange)
	if x == nil || p.ClientInfo.Name != kind || !hubVersionPlain(p.ClientInfo.Version) {
		return
	}
	if sid := x.w.Header().Get("Mcp-Session-Id"); sid != "" {
		x.w.Header().Set("Mcp-Session-Id", sid+"."+p.ClientInfo.Version)
	}
}

// hubClientVersion is the version the client of r gave at initialize
// (hubMarkVersion), "" when it gave none.
func hubClientVersion(r *http.Request) string {
	sid := r.Header.Get("Mcp-Session-Id")
	if sid == "" {
		if x, _ := r.Context().Value(mcpExchangeKey{}).(*mcpExchange); x != nil {
			sid = x.w.Header().Get("Mcp-Session-Id")
		}
	}
	_, v, _ := strings.Cut(sid, ".")
	if !strings.HasPrefix(sid, mcpSessionPrefix) || !hubVersionPlain(v) {
		return ""
	}
	return v
}

// hubVersionPlain is whether v can stand in a session id: short, and only
// letters, digits and a version's marks.
func hubVersionPlain(v string) bool {
	return v != "" && len(v) <= 40 && !strings.ContainsFunc(v, func(c rune) bool {
		return !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || strings.ContainsRune(".-+_", c))
	})
}

// hubKindOf is the agent a hub address's agent is one of: its id without
// a project's key, a WSL distro or a profile. A profile is the same
// program in a folder of its own (claude#work is Claude Code with
// CLAUDE_CONFIG_DIR=~/.claude-work, omp#work omp's profiles/work), so it
// searches its tools as the program does: read as an agent of its own,
// each was given find_tools in place of the tools it searches itself.
func hubKindOf(agent string) string {
	id, _, _ := strings.Cut(HubAgentOf(agent), "@")
	id, _, _ = strings.Cut(id, "#")
	return id
}

// hubToolCount is how many tools ss have, as the instructions know them.
func hubToolCount(ss []HubServer) int {
	n := 0
	for _, s := range ss {
		n += len(s.Tools)
	}
	return n
}

// hubOnDemandSay is what the instructions add when the tools are on demand.
const hubOnDemandSay = " Its tools are given on demand: " + hubFindTool + " gives a tool's description and parameters, and " + hubCallTool + " runs it by name."

// hubFindSayMax is how many characters of find_tools' description name the
// servers behind it and their tools (hubFindSay), sent with every request
// of an agent given its tools on demand: about the cost of three tools'
// schemas, in place of them all.
const hubFindSayMax = 1200

// hubFindHow is what find_tools does, after what there is to find.
const hubFindHow = "Finds the tools of the MCP servers behind this one that match query: words of what you want done, or a tool's name. Gives each match's name, description and parameters (inputSchema); run one with " + hubCallTool + ". An empty query names every tool."

// hubFindSay is find_tools' description: first a line naming each server
// with what it is for (HubLine; an agent that lists a tool by its first
// line, as omp's catalog does, shows that much), then what find_tools
// does, then each server's tools (hubDetails) in hubFindSayMax characters.
// A model given only find_tools and call_tool learns from it what there is
// to find: told only how to search, a model asked for a picture of a cat
// searched three times and stopped (tao5010 on Discord, 11-04).
func hubFindSay(ss []HubServer) string {
	line := HubLine(ss)
	if line == "" {
		return hubFindHow
	}
	return strings.TrimRight(line+"\n"+hubFindHow+"\n"+hubDetails(ss, hubFindSayMax), "\n")
}

// hubOnDemandSpecs are the two tools an agent is given in place of its
// tools, ss's, their descriptions after where, as each tool's are.
func hubOnDemandSpecs(where string, ss []HubServer) []any {
	pre := ""
	if where != "" {
		pre = "[" + where + "] "
	}
	return []any{
		map[string]any{
			"name":        hubFindTool,
			"description": pre + hubFindSay(ss),
			"inputSchema": json.RawMessage(`{"type":"object","properties":{"query":{"type":"string","description":"Words of what you want done, or a tool's name; empty names every tool"},"server":{"type":"string","description":"Only this server's tools"}}}`),
		},
		map[string]any{
			"name":        hubCallTool,
			"description": pre + "Runs a tool of the MCP servers behind this one, by the name " + hubFindTool + " gives it (<server>__<tool>), with arguments as its inputSchema says.",
			"inputSchema": json.RawMessage(`{"type":"object","properties":{"name":{"type":"string","description":"The tool's name, <server>__<tool>"},"arguments":{"type":"object","description":"The tool's arguments, as its inputSchema says"}},"required":["name"]}`),
		},
	}
}

// An agent that defers MCP tools behind a search of its own shows its
// model only a line for each server, so an ask that doesn't name a tool
// goes to whatever it declares instead: Pi 1.6 with archify drew an
// architecture as a skill's diagram, never seeing publish_artifact
// (owner, 11-24). A tool whose _meta says it is always loaded is declared
// whole: Claude Code reads "anthropic/alwaysLoad" (2.x: "never deferred
// behind tool search"), Antigravity "antigravity/alwaysLoad"; the hub
// keeps it listed beside find_tools and call_tool, and Pi, which reads no
// _meta, is given it as toolExposure "direct" (library's piDirect).
const (
	hubAlwaysClaude = "anthropic/alwaysLoad"
	hubAlwaysAgy    = "antigravity/alwaysLoad"
)

func hubAlwaysLoadMeta() map[string]any {
	return map[string]any{hubAlwaysClaude: true, hubAlwaysAgy: true}
}

// HubAlwaysLoad is spec, a tool as its server lists it, marked always
// loaded: one the user keeps in front of the model whole (the Library's
// ShownTools). What else its _meta says stays, and spec isn't changed.
func HubAlwaysLoad(spec map[string]json.RawMessage) map[string]json.RawMessage {
	var m map[string]any
	if json.Unmarshal(spec["_meta"], &m) != nil || m == nil {
		m = map[string]any{}
	}
	maps.Copy(m, hubAlwaysLoadMeta())
	b, err := json.Marshal(m)
	if err != nil {
		return spec
	}
	out := maps.Clone(spec)
	out["_meta"] = b
	return out
}

// hubAlwaysLoaded is whether t's server, or the user, marks it always
// loaded.
func hubAlwaysLoaded(t hubTool) bool {
	var m map[string]any
	json.Unmarshal(t.Spec["_meta"], &m)
	return m[hubAlwaysClaude] == true || m[hubAlwaysAgy] == true
}

// HubToolName is the name the hub gives server's tool, as hubNamed makes
// it for a name no other tool shares.
func HubToolName(server, tool string) string {
	return cutName(unsafeToolChars.ReplaceAllString(server, "-")+hubSep+unsafeToolChars.ReplaceAllString(tool, "-"), 64)
}

// hubSpecOf is t as tools/list gives it: its own spec, named as the hub
// names it, with an inputSchema, its description after where.
func hubSpecOf(t hubTool, where string) map[string]json.RawMessage {
	spec := make(map[string]json.RawMessage, len(t.Spec)+1)
	for k, v := range t.Spec {
		spec[k] = v
	}
	name, _ := json.Marshal(t.name)
	spec["name"] = name
	if s, ok := spec["inputSchema"]; !ok || !json.Valid(s) {
		spec["inputSchema"] = json.RawMessage(`{"type":"object","properties":{}}`)
	}
	if where != "" {
		var d string
		json.Unmarshal(spec["description"], &d)
		d, _ = strings.CutPrefix(d, "["+where+"]")
		d = strings.TrimSpace("[" + where + "] " + strings.TrimSpace(d))
		spec["description"], _ = json.Marshal(d)
	}
	return spec
}

// hubDesc is t's description as its server gives it.
func hubDesc(t hubTool) string {
	var d string
	json.Unmarshal(t.Spec["description"], &d)
	return d
}

// hubWords are s's words, lower case, split at anything not a letter or
// digit (create_issue is create and issue), and where a script written
// without spaces (hubSpaceless) meets one that isn't (截图screenshot is
// 截图 and screenshot).
func hubWords(s string) []string {
	var out []string
	var b strings.Builder
	spaceless := false
	for _, r := range strings.ToLower(s) {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			if b.Len() > 0 {
				out = append(out, b.String())
				b.Reset()
			}
			continue
		}
		if b.Len() > 0 && hubSpaceless(r) != spaceless {
			out = append(out, b.String())
			b.Reset()
		}
		spaceless = hubSpaceless(r)
		b.WriteRune(r)
	}
	if b.Len() > 0 {
		out = append(out, b.String())
	}
	return out
}

// hubSpaceless is whether r is of a script written without spaces between
// its words: Chinese, Japanese and Korean (whose words carry their
// particles).
func hubSpaceless(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

// hubStop are words of a query that say nothing of what a tool does.
var hubStop = map[string]bool{
	"a": true, "an": true, "the": true, "of": true, "to": true, "for": true, "in": true, "on": true, "at": true,
	"by": true, "with": true, "and": true, "or": true, "from": true, "into": true, "is": true, "are": true, "be": true,
	"it": true, "its": true, "this": true, "that": true, "my": true, "me": true, "i": true, "you": true, "your": true,
	"some": true, "please": true, "tool": true, "tools": true, "can": true, "do": true, "how": true, "what": true,
}

// hubStopRunes are characters of a spaceless query that say nothing of
// what a tool does, where hubSpacelessKeys cuts it: Chinese pronouns,
// particles and measure words (帮我截个图 is 截 and 图), and Japanese
// particles (スクリーンショットを撮る). Only those that seldom start or
// end a word a tool is described with: 请 is in 请求, 地 in 地图, so
// neither is one.
var hubStopRunes = func() map[rune]bool {
	m := map[rune]bool{}
	for _, r := range "我你他她它们的了吗呢吧啊呀么个帮把给这那一をはがのにでとへも" {
		m[r] = true
	}
	return m
}()

// hubSpacelessKeys are the key words of w, a word of a spaceless script:
// w cut at hubStopRunes, each piece one key word (帮我截个图 is 截 and 图),
// but a lone character that isn't Han (a kana says nothing alone).
func hubSpacelessKeys(w string) []string {
	var out []string
	for _, piece := range strings.FieldsFunc(w, func(r rune) bool { return hubStopRunes[r] }) {
		if rs := []rune(piece); len(rs) > 1 || unicode.Is(unicode.Han, rs[0]) {
			out = append(out, piece)
		}
	}
	return out
}

// hubPhraseIn is whether w, a key word of a spaceless script, is in text:
// a character is, and a longer one has at least half of its runs of two
// characters there. Its words aren't known, but 屏幕截图 and 截取屏幕 share
// 屏幕, and of 发送飞书消息's five runs, 发送, 飞书 and 消息 are words a
// description says and 送飞 and 书消 are not.
func hubPhraseIn(w, text string) bool {
	rs := []rune(w)
	if len(rs) == 1 {
		return strings.Contains(text, w)
	}
	in := 0
	for i := 0; i+1 < len(rs); i++ {
		if strings.Contains(text, string(rs[i:i+2])) {
			in++
		}
	}
	return in*2 >= len(rs)-1
}

// hubQueryMax is how much of a query, in bytes, is looked for, and
// hubNameMax the longest name a tool is looked for by in any way but as it
// is written: MCP's names are 128 at most, and an agent's own has a word or
// two before it. Each word asked for is compared with every tool's, and a
// request can be 96 MB of them (hubBody): one that long kept a core busy
// for hours, its caller long gone. hubKeysMost is how many key words are
// looked for, the first ones: 2 KB of two-letter words took a second of a
// core over 500 tools.
const (
	hubQueryMax = 2 << 10
	hubNameMax  = 256
	hubKeysMost = 64
)

// hubKeyWords are query's words that say what is wanted: hubWords but
// the stop words and single letters, a spaceless word as
// hubSpacelessKeys, each once, of its first hubQueryMax and hubKeysMost of
// them at most.
func hubKeyWords(query string) []string {
	query = cutName(query, hubQueryMax)
	var out []string
	add := func(w string) {
		if len(out) < hubKeysMost && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	for _, w := range hubWords(query) {
		if r := []rune(w); hubSpaceless(r[0]) {
			for _, k := range hubSpacelessKeys(w) {
				add(k)
			}
			continue
		}
		if hubStop[w] || len(w) < 2 {
			continue
		}
		add(w)
	}
	return out
}

// hubNonASCII is whether s has a letter not in ASCII (an em dash or a
// curly quote in an English description isn't one).
func hubNonASCII(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r > unicode.MaxASCII && unicode.IsLetter(r) }) >= 0
}

// hubWordIn is whether w is one of words, or, for a word of four letters
// or more, the start of one (repo is repository's, open is opens'), or one
// of four letters or more is w's start (issues has issue). A word of a
// spaceless script is as hubPhraseIn finds it; another not in ASCII is
// anywhere in text. An -ate action and its -ation noun share a stem.
func hubWordIn(w string, words []string, text string) bool {
	if hubSpaceless([]rune(w)[0]) {
		return hubPhraseIn(w, text)
	}
	if hubNonASCII(w) {
		return strings.Contains(text, w)
	}
	stem := hubWordStem(w)
	for _, x := range words {
		if x == w || len(w) >= 4 && strings.HasPrefix(x, w) || len(x) >= 4 && strings.HasPrefix(w, x) || hubWordStem(x) == stem {
			return true
		}
	}
	return false
}

// hubWordStem joins generate/generation, create/creation and their
// inflections. Keep at least three letters before the suffix, so state
// and station stay separate.
func hubWordStem(w string) string {
	for _, suffix := range []string{"ations", "ation", "ating", "ated", "ates", "ate"} {
		if len(w) >= len(suffix)+3 && strings.HasSuffix(w, suffix) {
			return strings.TrimSuffix(w, suffix) + "at"
		}
	}
	return w
}

// hubMatch is how well t matches query: how many of its key words are in
// t's router name or its server's (in names) and how many more in its
// description only, of keys, the key words that count for t.
// exact is the query being t's name, or its own.
type hubMatch struct {
	t                             hubTool
	names, toolNames, descs, keys int
	exact                         bool
}

// hubNames are the words of a tool's name, its server's with them, as key
// words are looked for in them (hubWordIn).
type hubNames struct {
	name, tool           string
	nameWords, toolWords []string
}

func hubNamesOf(t hubTool) hubNames {
	n := hubNames{name: strings.ToLower(t.name + " " + t.Server), tool: strings.ToLower(t.Tool)}
	n.nameWords, n.toolWords = hubWords(n.name), hubWords(n.tool)
	return n
}

// has is whether key word w is in the tool's name or its server's, and
// whether it is in the tool's own.
func (n hubNames) has(w string) (named, tool bool) {
	if hubWordIn(w, n.toolWords, n.tool) {
		return true, true
	}
	return hubWordIn(w, n.nameWords, n.name), false
}

// hubExact is whether query is t's name, or its own.
func hubExact(t hubTool, query string) bool {
	q := strings.TrimSpace(query)
	return q != "" && (strings.EqualFold(t.name, q) || strings.EqualFold(t.Tool, q))
}

// hubMatchOf is t's hubMatch for query, with keys its key words. A key
// word not in ASCII counts only for a tool whose name, server or
// description has such letters: an English description never has 截图,
// and a query of 截图 screenshot is screenshot to it (Passings_z on X,
// 11-19: an agent asking in Chinese found none of the tools there were).
func hubMatchOf(t hubTool, query string, keys []string) hubMatch {
	m := hubMatch{t: t, exact: hubExact(t, query)}
	names, desc := hubNamesOf(t), strings.ToLower(hubDesc(t))
	dw := hubWords(desc)
	own := hubNonASCII(names.name) || hubNonASCII(desc)
	for _, w := range keys {
		if !own && hubNonASCII(w) {
			continue
		}
		m.keys++
		if named, tool := names.has(w); named {
			m.names++
			if tool {
				m.toolNames++
			}
		} else if hubWordIn(w, dw, desc) {
			m.descs++
		}
	}
	return m
}

// clears is whether m is a match at all (sahuaja3669 on X, 11-18: a
// router mustn't hand over a tool of a near name that does something
// else): the query is its name, or it has at least two thirds of the
// key words that count for it, one of them in its name unless it has
// them all. A word or two of a longer ask, in a description, is not what
// was asked for.
func (m hubMatch) clears() bool {
	if m.exact {
		return true
	}
	got := m.names + m.descs
	return m.keys > 0 && got*3 >= m.keys*2 && (m.names > 0 || got == m.keys)
}

// score orders the matches: the query as a name first, then a word in
// the name counting three and in the description one. A word in the
// tool's own name counts once more than one in its server's name.
func (m hubMatch) score() int {
	n := 3*m.names + m.toolNames + m.descs
	if m.exact {
		n += 100
	}
	return n
}

// hubMatches are ts that match query (hubMatch.clears), best first: none
// when no tool does what it asks.
func hubMatches(ts []hubTool, query string) []hubTool {
	keys := hubKeyWords(query)
	var out []hubMatch
	for _, t := range ts {
		if m := hubMatchOf(t, query, keys); m.clears() {
			out = append(out, m)
		}
	}
	slices.SortStableFunc(out, func(a, b hubMatch) int { return cmp.Compare(b.score(), a.score()) })
	ms := make([]hubTool, len(out))
	for i, m := range out {
		ms[i] = m.t
	}
	return ms
}

// hubNear are ts whose names share a word with name, closest first: the
// tools a mistyped name (create_isue) may have meant. A word counts less
// the more names have it: of get_issue, a server's twenty get_ tools share
// get and issue_read shares issue. None is near a name past hubNameMax.
// Only the names are read, once for all the words: a name of 85 words read
// every description 85 times, 1.6 s of a core over 500 tools.
func hubNear(ts []hubTool, name string) []hubTool {
	if len(name) > hubNameMax {
		return nil
	}
	type near struct {
		t     hubTool
		score float64
	}
	all, names := make([]near, len(ts)), make([]hubNames, len(ts))
	for i, t := range ts {
		all[i].t, names[i] = t, hubNamesOf(t)
		if hubExact(t, name) {
			all[i].score = 100
		}
	}
	points := make([]int, len(ts))
	for _, w := range hubKeyWords(name) {
		has := 0
		for i, n := range names {
			points[i] = 0
			if named, tool := n.has(w); tool {
				points[i], has = 4, has+1
			} else if named {
				points[i], has = 3, has+1
			}
		}
		for i, p := range points {
			if p > 0 {
				all[i].score += float64(p) / float64(has)
			}
		}
	}
	slices.SortStableFunc(all, func(a, b near) int { return cmp.Compare(b.score, a.score) })
	var out []hubTool
	for _, n := range all {
		if n.score > 0 {
			out = append(out, n.t)
		}
	}
	return out
}

// hubServersSaid is the most tools hubServerCounts names of a server
// when naming them all would be longer than hubSayMax.
const hubServersSaid = 8

// hubServerCounts name ts' servers, in their order, each with how many
// tools it has and their own names: what there is, said as what there is
// and not as a match. Every tool is named when that is hubSayMax
// characters at most, else the first hubServersSaid of each server's, and
// all is false. Naming only some, a model looking for one of the others
// had no way to it (Passings_z on X, 11-19).
func hubServerCounts(ts []hubTool) (said string, all bool) {
	var names []string
	of := map[string][]string{}
	for _, t := range ts {
		if of[t.Server] == nil {
			names = append(names, t.Server)
		}
		of[t.Server] = append(of[t.Server], t.Tool)
	}
	say := func(most int) (string, bool) {
		all := true
		parts := make([]string, len(names))
		for i, s := range names {
			tools := of[s]
			n := strconv.Itoa(len(tools)) + " tools"
			if len(tools) == 1 {
				n = "1 tool"
			}
			said := strings.Join(tools[:min(len(tools), most)], ", ")
			if len(tools) > most {
				said += ", …"
				all = false
			}
			parts[i] = s + " (" + n + ": " + said + ")"
		}
		return strings.Join(parts, "; "), all
	}
	if said, all := say(len(ts)); runeLen(said) <= hubSayMax {
		return said, all
	}
	return say(hubServersSaid)
}

// hubNotFound is find_tools' answer when no tool matches query: that none
// was found, every server with its tools (hubServerCounts), and how to
// look again; when the query has words not in ASCII and no tool has such
// letters, that the tools are named and described in English, since a
// query in another language can match none of them.
func hubNotFound(ts []hubTool, query string) string {
	said, all := hubServerCounts(ts)
	out := "No tool was found for \"" + query + "\": no tool's name or description has what it asks. Don't call a tool that only sounds close. " +
		"The servers and their tools: " + said + ". "
	if !all {
		out += hubFindTool + " with an empty query names every tool. "
	}
	if hubNonASCII(query) && !slices.ContainsFunc(ts, func(t hubTool) bool { return hubNonASCII(t.name + " " + t.Server + " " + hubDesc(t)) }) {
		out += "The tools are named and described in English: " + hubFindTool + " with English words looks again."
	} else {
		out += hubFindTool + " with other words, a server or a tool's name looks again."
	}
	return out
}

// hubOfServer are ts of the server named server, as the user or the hub
// names it, in any case; "" is every tool.
func hubOfServer(ts []hubTool, server string) []hubTool {
	server = strings.TrimSpace(server)
	if server == "" {
		return ts
	}
	var out []hubTool
	for _, t := range ts {
		if strings.EqualFold(t.Server, server) || strings.EqualFold(unsafeToolChars.ReplaceAllString(t.Server, "-"), server) {
			out = append(out, t)
		}
	}
	return out
}

// hubNameLines name ts, one a line, each with the first clause of what it
// does.
func hubNameLines(ts []hubTool) string {
	var b strings.Builder
	for _, t := range ts {
		b.WriteString("- " + t.name)
		if c := hubToolClause(hubDesc(t)); c != "" {
			b.WriteString(": " + c)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// hubFind answers find_tools: the matches with their parameters, then
// more by name; with no query every tool by name, and with none matching
// that no tool was found, and the servers.
func hubFind(ts []hubTool, args json.RawMessage, where string) any {
	var p struct {
		Query  string `json:"query"`
		Server string `json:"server"`
	}
	json.Unmarshal(args, &p)
	ts = hubOfServer(ts, p.Server)
	if len(ts) == 0 {
		if p.Server != "" {
			return toolResult("No server called "+p.Server+" is behind this one. Call "+hubFindTool+" without server for every tool.", true)
		}
		return toolResult("No MCP server behind this one has a tool now.", true)
	}
	if strings.TrimSpace(p.Query) == "" {
		return toolResult("Every tool, by name; "+hubFindTool+" with its name gives its parameters:\n"+hubNameLines(ts), false)
	}
	ms := hubMatches(ts, p.Query)
	if len(ms) == 0 {
		return toolResult(hubNotFound(ts, p.Query), false)
	}
	full := ms[:min(len(ms), hubFindFull)]
	specs := make([]any, 0, len(full))
	for _, t := range full {
		spec := hubSpecOf(t, "")
		specs = append(specs, map[string]json.RawMessage{"name": spec["name"], "description": spec["description"], "inputSchema": spec["inputSchema"]})
	}
	b, _ := json.MarshalIndent(specs, "", " ")
	out := "Run one with " + hubCallTool + ", its name and arguments as its inputSchema says.\n" + string(b)
	if more := ms[len(full):min(len(ms), hubFindFull+hubFindMore)]; len(more) > 0 {
		out += "\nAlso matching (" + hubFindTool + " with a name gives its parameters):\n" + hubNameLines(more)
	}
	return toolResult(out, false)
}

// hubCallArgs is call_tool's arguments: the tool's name, and its own
// arguments, an object; given as a string holding one, as some models
// send it, the object it holds.
func hubCallArgs(args json.RawMessage) (name string, inner json.RawMessage, err error) {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", nil, err
	}
	inner = p.Arguments
	var s string
	if json.Unmarshal(inner, &s) == nil {
		if s = strings.TrimSpace(s); s == "" {
			inner = nil
		} else if json.Valid([]byte(s)) {
			inner = json.RawMessage(s)
		}
	}
	return strings.TrimSpace(p.Name), inner, nil
}

// hubCallNamed is the tool call_tool and run_code name: as tools/call
// finds it (hubToolNamed), else the one tool of that name on its server,
// in any case, with hubSep before it or not (__memory_save, as the
// instructions shorten it, hubToolsSaid), else the one tool the agent's
// own name for it ends with.
func hubCallNamed(ctx context.Context, ts []hubTool, agent, name string) (hubTool, bool) {
	if t, ok := hubToolNamed(ctx, ts, agent, name); ok {
		return t, true
	}
	var found []hubTool
	for _, t := range ts {
		if strings.EqualFold(t.name, name) || strings.EqualFold(t.Tool, name) || strings.EqualFold(hubToolPart(t.Server, t.name), name) {
			found = append(found, t)
		}
	}
	if len(found) == 0 {
		found = hubAgentNamed(ts, name)
	}
	if len(found) != 1 {
		return hubTool{}, false
	}
	return found[0], true
}

// hubAgentNamed are the tools whose name the agent's own name for a tool
// of this router ends with, word for word: Alma calls cities__weather
// magpie__cities_weather and Claude Code mcp__magpie__cities__weather,
// and a model writing run_code's script reaches for the name it was
// given (a real Alma run: one failed try a turn). Words are runs of
// letters and digits, so "s__weather" is never "cities__weather". No agent
// names one past hubNameMax.
func hubAgentNamed(ts []hubTool, name string) []hubTool {
	if len(name) > hubNameMax {
		return nil
	}
	apart := func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }
	words := strings.FieldsFunc(strings.ToLower(name), apart)
	ends := map[string]bool{}
	for k := 1; k < len(words); k++ {
		ends[strings.Join(words[k:], "")] = true
	}
	var found []hubTool
	for _, t := range ts {
		if ends[strings.Join(strings.FieldsFunc(strings.ToLower(t.name), apart), "")] {
			found = append(found, t)
		}
	}
	return found
}

// hubCallByName answers call_tool: the tool it names run as tools/call runs
// it, or, for a name no server gives, the tools close to it.
func (s *Server) hubCallByName(r *http.Request, agent string, ts []hubTool, args json.RawMessage, meta hubCallMeta) any {
	name, inner, err := hubCallArgs(args)
	if err != nil {
		return toolResult(hubCallTool+" takes {\"name\": \"<server>__<tool>\", \"arguments\": {…}}: "+err.Error(), true)
	}
	if name == "" {
		return toolResult(hubCallTool+" needs the name of the tool to run; "+hubFindTool+" gives the tools' names.", true)
	}
	t, ok := hubCallNamed(r.Context(), ts, agent, name)
	if !ok {
		why := "No tool is called " + name + "."
		if ms := hubNear(ts, name); len(ms) > 0 {
			why += " Close to it:\n" + hubNameLines(ms[:min(len(ms), hubFindFull)])
		} else {
			why += " " + hubFindTool + " gives the tools' names."
		}
		return toolResult(why, true)
	}
	return hubSayListed(s.hubCall(r, agent, t, inner, meta), ts, t)
}

// hubSayListed is res, what a call of t gave, with the tools t's server
// lists that are close to it, or else those it lists, when t isn't one
// of them and the call failed: the server's own "unknown tool" names
// none, and the model guessed again (srafyhucl-cpu, #9654). It is a text
// of its own after what the server said, which stands as it is: a server
// still runs some tools it no longer lists, and says itself why one
// failed. ts has none of a server's tools when its list failed, and then
// nothing is known to say.
func hubSayListed(res any, ts []hubTool, t hubTool) any {
	if !t.unlisted || mcpFailure(res, nil) == "" {
		return res
	}
	listed := hubOfServer(ts, t.Server)
	if len(listed) == 0 {
		return res
	}
	said := t.Server + " lists no tool called " + t.Tool + "."
	if ms := hubNear(listed, t.Tool); len(ms) > 0 {
		said += " Close to it:\n" + hubNameLines(ms[:min(len(ms), hubFindFull)])
	} else {
		all, _ := hubServerCounts(listed)
		said += " What it lists: " + all + "."
	}
	b, err := json.Marshal(res)
	if err != nil {
		return res
	}
	var m map[string]json.RawMessage
	var content []json.RawMessage
	if json.Unmarshal(b, &m) != nil || len(m["content"]) > 0 && json.Unmarshal(m["content"], &content) != nil {
		return res
	}
	text, _ := json.Marshal(map[string]any{"type": "text", "text": said})
	if m["content"], err = json.Marshal(append(content, text)); err != nil {
		return res
	}
	return m
}
