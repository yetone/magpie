package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// Magpie Artifacts are an MCP server, served as the sessions' is
// (serveMCP) to the agents on this computer alone and given as `magpie
// mcp artifacts`, with which an agent publishes a page for the user to
// look at or use (a report, a chart, a small app) and updates, reads,
// lists, opens and deletes it. The pages are internal/artifact's, kept on
// this computer with every version, and served at ArtifactPagePath<id>/,
// whichever account or agent made them: an artifact made under one
// Claude account still opens after magpie switches to another.
//
// A page is someone else's code, run in the user's browser at the
// gateway's address, so it is served in a sandbox of its own
// (artifactPageCSP): an opaque origin, which reads no cookie, storage or
// reply of the gateway's, and which corsGuard turns away on every other
// route, as it does any Origin: null without a key. Its own files are the
// one thing it reads (artifactRead).

const (
	// ArtifactsMCPPath is where the artifacts' MCP server is served.
	ArtifactsMCPPath = "/mcp/magpie/artifacts"
	// ArtifactPagePath is where an artifact's page is: <id>/, or
	// <id>@<version>/ for one version, and its files beside it.
	ArtifactPagePath = "/a/"

	artifactsServerName = "magpie-artifacts"
	artifactPublishTool = "publish_artifact"
	artifactReadTool    = "read_artifact"
	artifactListTool    = "list_artifacts"
	artifactDeleteTool  = "delete_artifact"
	artifactOpenTool    = "open_artifact"
	artifactDataTool    = "artifact_data"
	artifactGuideTool   = "artifact_guide"
	artifactShareTool   = "share_artifact"

	// artifactsMCPBody is the most a message may be: 64 MiB given inline
	// (html, text, base64), in base64, and the JSON around it. The message
	// is read whole, so a bigger version is made of files given by their
	// path (artifact.Publish.From), which the store copies, or of several
	// publishes, each keeping the files of the one before.
	artifactsMCPBody = 96 << 20
	// artifactInlineMost is what one publish carries inline, through
	// either route that reads its body whole (artifactsMCPBody,
	// artifactPublishBody)
	artifactInlineMost = 64 << 20
)

// artifactLimits says what a publish may hold, as its tool and its
// refusals word it.
var artifactLimits = fmt.Sprintf("%d MiB (an HTML one %d MiB) and a version %d GiB; content given inline comes to at most %d MiB a call",
	artifact.MaxFile>>20, artifact.MaxPage>>20, artifact.MaxVersion>>30, artifactInlineMost>>20)

// artifactPageCSP is what an artifact's page and files are served under:
// a sandbox without allow-same-origin, so the page's origin is opaque.
// It runs its scripts, forms, dialogs, popups (links in a new tab
// included, out of the sandbox) and downloads.
const artifactPageCSP = "sandbox allow-scripts allow-forms allow-modals allow-popups allow-popups-to-escape-sandbox allow-downloads"

// ArtifactURL is the address of artifact id's page that its links give,
// version 0 being the newest: on this computer, or, while magpie web is
// served at MAGPIE_PUBLIC_URL (SetArtifactsAt), there (#7665), where a
// browser signed in to the page opens it.
func ArtifactURL(id string, version int) string {
	if at := artifactsAt.Load(); at != nil {
		return strings.TrimRight(*at, "/") + ArtifactPath(id, version)
	}
	return ArtifactLocalURL(id, version)
}

// ArtifactLocalURL is the address of artifact id's page on this
// computer, where open_artifact opens it.
func ArtifactLocalURL(id string, version int) string {
	return URL() + ArtifactPath(id, version)
}

// ArtifactPath is the path of artifact id's page, at whichever address
// serves it: the gateway's on this computer, or magpie web's.
func ArtifactPath(id string, version int) string {
	if version > 0 {
		return ArtifactPagePath + id + "@" + strconv.Itoa(version) + "/"
	}
	return ArtifactPagePath + id + "/"
}

// artifactsAt is the address artifacts' links are at, when not this
// computer's (SetArtifactsAt).
var artifactsAt atomic.Pointer[string]

// SetArtifactsAt has artifacts' links name base, where magpie web serves
// them (#7665); "" puts them back on this computer.
func SetArtifactsAt(base string) {
	if base == "" {
		artifactsAt.Store(nil)
		return
	}
	artifactsAt.Store(&base)
}

// ArtifactsOpenAway: the gateway serves an artifact's page to another
// computer's browser without a key, as magpie is on the network
// (remoteKeyed, artifactPageAsked). magpie web's port hands such a
// request to the gateway then, and takes it behind its own sign-in
// otherwise (#7665).
func ArtifactsOpenAway() bool { return remoteKeyed() }

// openArtifactURL opens an address in the user's browser; tests stand in.
var openArtifactURL = proc.OpenBrowser

var artifactRefRe = lazyre.New(`(?:^|/a/)([a-z2-7]{26})(?:@(\d+))?(?:/|$)`)

// ArtifactRef reads an artifact named by its id, id@version or address.
func ArtifactRef(s string) (id string, version int, ok bool) {
	s = strings.TrimSpace(s)
	m := artifactRefRe.FindStringSubmatch(s)
	if m == nil {
		return "", 0, false
	}
	if m[2] != "" {
		n, err := strconv.Atoi(m[2])
		if err != nil || n < 1 {
			return "", 0, false
		}
		version = n
	}
	return m[1], version, true
}

func (s *Server) artifactsMCP(w http.ResponseWriter, r *http.Request) {
	// it reads and writes files on this computer for the agent: only an
	// agent on this computer calls it, never a page
	if !local(r) || fromBrowser(r) {
		http.Error(w, "magpie's artifacts MCP server answers the agents on this computer alone", http.StatusForbidden)
		return
	}
	serveMCP(w, r, "magpie's artifacts", artifactsServerName, artifactsMCPBody, s.artifactsMCPCall)
}

func artifactsMCPTools() []any {
	ref := map[string]any{"type": "string", "description": "The artifact: its id or its address, as a publish or list gave it"}
	return []any{
		map[string]any{
			"name":  artifactPublishTool,
			"title": "Publish artifact",
			"description": "Publishes an HTML page as an artifact: a private page on this computer, kept with every version, that the user opens in their browser. " +
				"Use it whenever a page would be clearer than text, or when the user would use the page rather than only read it: a report, a chart or dashboard, a diagram, an explainer, a prototype, a small app or game. " +
				"This is how the user opens a page you make for them: an HTML page, tool, game or app you write for them to open is published, even when they ask for an HTML file or you save it in the folder, and they get its address rather than a file to open. Not a project's own source (a site or an app the folder is the code of). " +
				"Write the page to a file and pass file_path (or pass the page as html). The page is self-contained HTML; a <title> of two to four words names it. " +
				"file_path and files' paths are read on the computer magpie runs on: from another computer or container, pass the page as html and its files as text or base64. " +
				"Supporting files (scripts, styles, data, images, more pages) go in files, by the relative path the page uses, each from a local file. " +
				"To change an artifact, pass its id: a new version is made at the same address; files left out are kept and null removes one. " +
				"Pass the version you last read or published to refuse a publish over a newer one. Give the user the address from the answer. " +
				"It stays private until shared (" + artifactShareTool + ", only when the user asks); once shared, its link shows each version published after.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"file_path":   map[string]any{"type": "string", "description": "The page: a .html file on the computer magpie runs on, absolute or relative to the folder you work in"},
					"html":        map[string]any{"type": "string", "description": "The page itself, in place of file_path"},
					"title":       map[string]any{"type": "string", "description": "Its name, when the page has no <title>"},
					"description": map[string]any{"type": "string", "description": "One sentence on what it is"},
					"id":          map[string]any{"type": "string", "description": "An artifact to update (its id or address); left out, a new one is made"},
					"files": map[string]any{
						"type":        "object",
						"description": "Files beside the page, by the relative path the page references (e.g. \"app.js\", \"img/logo.png\"). Each is a local file's path, {\"text\": \"…\"} or {\"base64\": \"…\"} for content given here, or null to remove the file from an update. A file is at most " + artifactLimits + ".",
						"additionalProperties": map[string]any{"anyOf": []any{
							map[string]any{"type": "string"},
							map[string]any{"type": "object", "properties": map[string]any{"from": map[string]any{"type": "string"}, "text": map[string]any{"type": "string"}, "base64": map[string]any{"type": "string"}}},
							map[string]any{"type": "null"},
						}},
					},
					"capabilities": map[string]any{
						"type": "object",
						"description": "What the page may do beyond static HTML, as Claude's artifacts declare it: {\"db\": {}, \"user\": {}}. " +
							"db keeps data outside the page, which the page reads and writes through `await claude.use(\"db\")` (doc, collection, get, set, update, delete, where, orderBy, limit, onSnapshot) and you read and seed with " + artifactDataTool + "; " +
							"{\"db\": {\"rules\": [{\"path\": \"votes\", \"read\": \"view\", \"write\": \"owner\"}]}} sets who reads and writes where, by levels: view, interact, admin, owner, self. user is who views it, through `await claude.use(\"user\")`. " +
							"artifact lets the page save itself: `await (await claude.use(\"artifact\")).publish(html)` publishes the whole page, state embedded, as the newest version, and every open view reloads to it; publish({path: content}) saves files and keeps the page running. " +
							"assets keeps files people add (images, video, PDF, fonts, CSV and text, 20 MiB each): `(await claude.use(\"assets\")).upload(blob)` gives {id, url}; keep the id in db and show it at \"/_blob/\" + id. " +
							"sample lets the page ask a model: `await (await claude.use(\"sample\"))(input, {onText, tools, modelTier})` gives {text, truncated}, and sample.json(input) a parsed value; {\"sample\": {\"images\": true}} lets it send images too. Each call is memoryless, so send the instructions, data and format with it. " +
							"comments adds ways into the viewer's comments, which magpie's viewer draws around the page and the viewer can send to you: {\"comments\": {\"composer_only\": true}} gives `(await claude.use(\"comments\")).openComposer({element})`, and {\"comments\": {}} create, reply and sendToClaude too; never build the page's own list of comments. " +
							"downloads hands the viewer a file the page made, once they say yes: {\"downloads\": true}, then `await (await claude.use(\"downloads\")).save({filename, data})`. " +
							"tts reads text aloud to the viewer: {\"tts\": {}}, then `await (await claude.use(\"tts\")).speak(text)` on their click, in the voice buttery, airy, glassy or rounded. " +
							"dictation gives the page the viewer's words as they speak: {\"dictation\": {}}, then `(await claude.use(\"dictation\")).start()` on their click, with onPartial, onFinal and onState. " +
							"mcp calls the tools of MCP servers in the Library as the viewer, once they allow each server: {\"mcp\": {\"servers\": [{\"server\": \"github\", \"tools\": [\"list_issues\"]}]}}, then `(await claude.use(\"mcp\")).watchTool(server, tool, input, handler)` for data to show and callTool for an action. " +
							"files reads the files of the folder you publish from, once the viewer allows it: {\"files\": {}}, then `(await claude.use(\"files\")).list({path, recursive})`, read(path) for {bytes, size, revision}, download(path) and asSampleTools(). " +
							"room reaches whoever has the page open right now, its visitors on usemagpie.ai too: {\"room\": {}}, then `(await claude.use(\"room\"))` emit(topic, data), on(topic, fn), presence(patch), onPeers(fn) and join(name); nothing is kept, so state a late joiner needs goes in db, and {\"room\": {\"topics\": {\"move\": \"interact\"}}} lets signed-in visitors send on move. " +
							"Any other capability resolves null on the page here, so a page lights it up only when it is there. Left out, an update keeps the version before's; {} clears them. " +
							"Before writing a page that uses one, read its calls' shapes and answers with " + artifactGuideTool + ".",
					},
					"label":   map[string]any{"type": "string", "description": "A short name for this version, at most 60 characters"},
					"version": map[string]any{"type": "integer", "minimum": 1, "description": "The version this publish was built on; a newer one makes it fail instead of being written over"},
				},
			},
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false, "openWorldHint": false},
			// declared to the model at once, as a built-in tool is, so an ask
			// for a page reaches it without naming it (hubAlwaysLoaded)
			"_meta": hubAlwaysLoadMeta(),
		},
		map[string]any{
			"name":  artifactGuideTool,
			"title": "Artifact capabilities guide",
			"description": "How an artifact's page calls the capabilities publish_artifact declares (db, user, artifact, assets, sample, comments, downloads, tts, dictation, mcp, files, room, permissions): each call's shape, what it answers and its error codes, as Magpie's page runtime serves them. " +
				"Read it before writing a page that uses one.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"capabilities": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "The ones the page uses, e.g. [\"db\", \"user\"]; left out, every one"},
				},
			},
			"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
			"_meta":       hubAlwaysLoadMeta(),
		},
		map[string]any{
			"name":        artifactReadTool,
			"title":       "Read artifact",
			"description": "Reads an artifact: what it is, its versions and files, and its page as published (or one of its files, with path). Read one before changing it, and build the new version on what comes back.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":      ref,
					"path":    map[string]any{"type": "string", "description": "One of its files instead of the page"},
					"version": map[string]any{"type": "integer", "minimum": 1, "description": "An earlier version; left out, the newest"},
				},
				"required": []string{"id"},
			},
			"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
		},
		map[string]any{
			"name":        artifactListTool,
			"title":       "List artifacts",
			"description": "Lists the artifacts on this computer, the most recently updated first, with their titles, addresses and versions. Use it to find an artifact to update or open again.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{"type": "string", "description": "Only those whose title or description has these words"},
					"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 200, "default": 25},
				},
			},
			"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
		},
		map[string]any{
			"name":        artifactOpenTool,
			"title":       "Open artifact",
			"description": "Opens an artifact in the user's browser, without changing it. Use it when the user asks to see one; a publish needs no open unless they ask.",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"id": ref, "version": map[string]any{"type": "integer", "minimum": 1}},
				"required":   []string{"id"},
			},
			"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
		},
		map[string]any{
			"name":  artifactDataTool,
			"title": "Artifact data",
			"description": "Reads and writes the data of an artifact whose page declares the db capability: the documents its page reads with claude.use(\"db\"). " +
				"Paths alternate collection and document: \"tasks\" is a collection, \"tasks/t1\" a document in it; a document's body is a JSON object. " +
				"Seed a new page's data here after publishing it, never hard-coded in the page. Each write shows at once on every open view of the page. " +
				"action: get (the document at path), list (the collections, or the documents of the collection at path), query (the collection at path with where, order_by, desc and limit), " +
				"set (write the whole document), update (merge data into it; nested objects merge, arrays are replaced), str_replace (replace old_str, once, in the document's JSON as get shows it), " +
				"delete (the document at path), batch (ops, together or not at all).",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":       ref,
					"action":   map[string]any{"type": "string", "enum": []string{"get", "list", "query", "set", "update", "str_replace", "delete", "batch"}},
					"path":     map[string]any{"type": "string", "description": "A document's path (an even number of segments) or a collection's (odd)"},
					"data":     map[string]any{"type": "object", "description": "The document's body, for set and update"},
					"where":    map[string]any{"type": "array", "description": "For query: at most 10 filters, each {field, op, value}; op is one of == != < <= > >= in not-in array-contains", "items": map[string]any{"type": "object", "properties": map[string]any{"field": map[string]any{"type": "string"}, "op": map[string]any{"type": "string"}, "value": map[string]any{}}}},
					"order_by": map[string]any{"type": "string", "description": "For query: the field to sort by; left out, by id"},
					"desc":     map[string]any{"type": "boolean"},
					"limit":    map[string]any{"type": "integer", "minimum": 1, "maximum": 1000},
					"old_str":  map[string]any{"type": "string", "description": "For str_replace: text that is in the document's JSON once"},
					"new_str":  map[string]any{"type": "string", "description": "For str_replace: what takes its place"},
					"ops":      map[string]any{"type": "array", "description": "For batch: at most 500 writes, each {op: set|update|delete, path, data}", "items": map[string]any{"type": "object", "properties": map[string]any{"op": map[string]any{"type": "string"}, "path": map[string]any{"type": "string"}, "data": map[string]any{"type": "object"}}}},
				},
				"required": []string{"id", "action"},
			},
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false, "openWorldHint": false},
		},
		map[string]any{
			"name":  artifactShareTool,
			"title": "Share artifact",
			"description": "Shares an artifact on usemagpie.ai, or stops sharing it: anyone with the link opens its newest version, and each version published after shows at the same link, until it stops being shared or is deleted. " +
				"Only when the user asks for this artifact to be shared (or to stop): the page, its files and the files people added go public to whoever has the link, and a page that declares db takes its data there, where visitors read and write it; stopping brings the data back. " +
				"Give the user the link from the answer. Shared already, it brings the link up to the newest version.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":   ref,
					"stop": map[string]any{"type": "boolean", "description": "Stop sharing it: the link no longer opens"},
				},
				"required": []string{"id"},
			},
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": true, "openWorldHint": true},
		},
		map[string]any{
			"name":        artifactDeleteTool,
			"title":       "Delete artifact",
			"description": "Deletes an artifact and every version of it, for good: its address stops working. Only when the user asks for that artifact to be deleted.",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"id": ref},
				"required":   []string{"id"},
			},
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": true, "openWorldHint": false},
		},
	}
}

// artifactSource is a supporting file as a publish names it: a local
// file's path, inline text or base64, or null to remove it.
type artifactSource struct {
	from, text, b64 string
	inline, remove  bool
}

func (a *artifactSource) UnmarshalJSON(b []byte) error {
	switch {
	case string(b) == "null":
		a.remove = true
		return nil
	case len(b) > 0 && b[0] == '"':
		return json.Unmarshal(b, &a.from)
	}
	var o struct {
		From   *string `json:"from"`
		Text   *string `json:"text"`
		Base64 *string `json:"base64"`
	}
	if err := json.Unmarshal(b, &o); err != nil {
		return errors.New("a file is a path, {\"text\": …}, {\"base64\": …} or null")
	}
	switch {
	case o.Text != nil:
		a.text, a.inline = *o.Text, true
	case o.Base64 != nil:
		a.b64, a.inline = *o.Base64, true
	case o.From != nil:
		a.from = *o.From
	default:
		return errors.New("a file is a path, {\"text\": …}, {\"base64\": …} or null")
	}
	return nil
}

type artifactArgs struct {
	FilePath    string                     `json:"file_path"`
	HTML        *string                    `json:"html"`
	Title       string                     `json:"title"`
	Description string                     `json:"description"`
	ID          string                     `json:"id"`
	URL         string                     `json:"url"`
	Files       map[string]*artifactSource `json:"files"`
	Label       string                     `json:"label"`
	Version     flexCount                  `json:"version"`
	Path        string                     `json:"path"`
	Query       string                     `json:"query"`
	Limit       flexCount                  `json:"limit"`
	// capabilities, for a publish; as given, so ParseCapabilities tells
	// left out from {}
	Capabilities json.RawMessage `json:"capabilities"`
	// artifact_data's
	Action  string            `json:"action"`
	Data    json.RawMessage   `json:"data"`
	Where   []artifact.Filter `json:"where"`
	OrderBy string            `json:"order_by"`
	Desc    bool              `json:"desc"`
	OldStr  *string           `json:"old_str"`
	NewStr  *string           `json:"new_str"`
	Ops     []artifact.Op     `json:"ops"`
	// share_artifact's
	Stop bool `json:"stop"`
}

// artifactCaller is who publishes, and the folder its relative paths are
// in ("" when not known). base is the address an agent on another
// computer reaches magpie at, as the hub passed it on (HubBaseMeta), ""
// for one on this computer.
type artifactCaller struct {
	r     *http.Request
	meta  json.RawMessage
	agent string
	base  string
}

func newArtifactCaller(r *http.Request, rawMeta json.RawMessage) *artifactCaller {
	c := &artifactCaller{r: r, meta: rawMeta}
	var extra struct {
		Client string `json:"magpie/client"`
		Base   string `json:"magpie/base"`
	}
	json.Unmarshal(rawMeta, &extra)
	c.base = artifactBase(extra.Base)
	for _, name := range []string{extra.Client, r.Header.Get(MemoryClientHeader)} {
		if c.agent == "" && strings.TrimSpace(name) != "" {
			c.agent = memoryAgent(usage.AgentOf(name))
		}
	}
	if c.agent == "" {
		c.agent = memoryAgent(callerOf(r).agent)
	}
	if c.agent == "" {
		c.agent = memoryClients.of(r.Header.Get("Mcp-Session-Id"))
	}
	return c
}

// artifactBase is s when it is an http(s) address with a host, and a
// path at most (a proxy's https://example.com/magpie), without its
// trailing slash; else "". The path is kept: MAGPIE_PUBLIC_URL behind a
// proxy on a sub-path is where magpie is, and links at its host alone
// would miss it.
func artifactBase(s string) string {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil ||
		u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || strings.ContainsAny(u.Host, " \"\\<>") {
		return ""
	}
	return u.Scheme + "://" + u.Host + strings.TrimRight(u.EscapedPath(), "/")
}

// away: the caller is an agent on another computer (or in another
// container), whose files magpie doesn't see.
func (c *artifactCaller) away() bool { return c.base != "" }

// link is the address of artifact id's page (version 0: the newest) for
// the caller: magpie web's when it is served at MAGPIE_PUBLIC_URL
// (SetArtifactsAt), for a caller here or away (#7665); else, for one
// away, at the address it reaches magpie at; else this computer's
// (ArtifactURL).
func (c *artifactCaller) link(id string, version int) string {
	if c == nil || c.base == "" || artifactsAt.Load() != nil {
		return ArtifactURL(id, version)
	}
	return c.base + ArtifactPath(id, version)
}

// artifactFarFile is why an agent on another computer can't give the
// page as file_path: its files are on its own computer, and magpie reads
// only those of the one it runs on.
func artifactFarFile(p string) error {
	return fmt.Errorf("%s isn't on the computer magpie runs on: you are on another computer or in another container, and magpie reads only its own files. "+
		"Pass the page itself as html, and each file beside it in files as {\"text\": …} or {\"base64\": …}; "+
		"or put the file in a folder mounted into both, and give the path magpie sees it at", p)
}

// dir is the folder the caller works in: the hub's roots, the folder
// `magpie mcp artifacts` runs in, else the agent's roots.
func (c *artifactCaller) dir() string {
	var meta hubCallMeta
	var extra struct {
		Roots *[]string `json:"magpie/roots"`
	}
	if len(c.meta) > 0 {
		json.Unmarshal(c.meta, &meta)
		json.Unmarshal(c.meta, &extra)
	}
	var dirs []string
	if extra.Roots != nil {
		dirs = rootDirs(*extra.Roots)
	} else if d := strings.TrimSpace(c.r.Header.Get(MemoryCwdHeader)); d != "" {
		dirs = []string{d}
	} else {
		dirs = rootDirs(hubRoots(c.r, meta))
	}
	if len(dirs) == 0 {
		return ""
	}
	return dirs[0]
}

// readLocal reads the file p names, relative to the caller's folder.
func (c *artifactCaller) readLocal(p string, most int64) ([]byte, error) {
	p, fi, err := c.localFile(p)
	if err != nil {
		return nil, err
	}
	if fi.Size() > most {
		return nil, fmt.Errorf("%s is %d bytes; the most is %d", p, fi.Size(), most)
	}
	return os.ReadFile(p)
}

// localFile is where the file p names is, relative to the caller's
// folder, and what it is.
func (c *artifactCaller) localFile(p string) (string, fs.FileInfo, error) {
	p = strings.TrimSpace(p)
	if strings.HasPrefix(p, "~/") || p == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[1:])
		}
	}
	if strings.HasPrefix(p, "file://") {
		if ds := rootDirs([]string{p}); len(ds) == 1 {
			p = ds[0]
		}
	}
	if !filepath.IsAbs(p) {
		if c.away() {
			// relative to the agent's own folder, which isn't here
			return "", nil, artifactFarFile(p)
		}
		d := c.dir()
		if d == "" {
			return "", nil, fmt.Errorf("%s: give its absolute path; the folder you work in isn't known here", p)
		}
		p = filepath.Join(d, p)
	}
	fi, err := os.Stat(p)
	if err != nil {
		if c.away() && errors.Is(err, fs.ErrNotExist) {
			return "", nil, artifactFarFile(p)
		}
		return "", nil, err
	}
	if fi.IsDir() {
		return "", nil, fmt.Errorf("%s is a folder, not a file", p)
	}
	return p, fi, nil
}

func (s *Server) artifactsMCPCall(r *http.Request, m mcpMessage) (any, map[string]any) {
	switch m.Method {
	case "initialize":
		rememberMemoryClient(r, m)
		return map[string]any{
			"protocolVersion": mcpVersion(m),
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": artifactsServerName, "title": "Magpie Artifacts", "version": Version},
			// The first sentence carries the trigger: an agent that defers
			// these tools shows only the start of this text (Codex cuts it
			// near 250 characters), and has to search for the tool by it.
			"instructions": "Publish every HTML page, chart, report, diagram, dashboard, tool, game or small app you make for the user with " + artifactPublishTool + ", even when they ask for an HTML file; they open it in their browser. " +
				"Artifacts are private pages on this computer, kept with every version. " +
				"Make one whenever a page would be clearer than text, or the user would use the page rather than only read it (an explainer, a prototype, a calculator), then give the user its address. " +
				"A page saved in the folder is published too, unless it is a project's own source (a site or an app the folder is the code of). " +
				"To change one, read it first with " + artifactReadTool + " and publish with its id. Share one at a public link with " + artifactShareTool + ", or delete one, only when the user asks. " +
				"Files are read on the computer this server runs on: an agent on another computer or in another container passes the page as html. " +
				"A page that keeps data (a poll, a tracker, a board, a sign-up sheet) declares capabilities {\"db\": {}, \"user\": {}} and reads it with `await claude.use(\"db\")`, as Claude's artifacts do; seed and read its data with " + artifactDataTool + ". " +
				"A page that is its own record (a checklist kept in the page) declares {\"artifact\": {}} and publishes itself with `(await claude.use(\"artifact\")).publish(html)`.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": artifactsMCPTools()}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
			Meta      json.RawMessage `json:"_meta"`
		}
		if err := json.Unmarshal(m.Params, &p); err != nil {
			return nil, map[string]any{"code": -32602, "message": "invalid params: " + err.Error()}
		}
		var a artifactArgs
		if len(p.Arguments) > 0 {
			if err := json.Unmarshal(p.Arguments, &a); err != nil {
				return toolResult("the arguments don't read: "+err.Error(), true), nil
			}
		}
		if a.ID == "" {
			a.ID = a.URL
		}
		c := newArtifactCaller(r, p.Meta)
		var said string
		var err error
		switch p.Name {
		case artifactPublishTool:
			said, err = artifactPublish(c, a)
		case artifactReadTool:
			said, err = artifactRead(c, a)
		case artifactListTool:
			said, err = artifactList(c, a)
		case artifactOpenTool:
			said, err = artifactOpen(c, a)
		case artifactDeleteTool:
			said, err = artifactDelete(c, a)
		case artifactShareTool:
			said, err = artifactShare(r.Context(), a)
		case artifactDataTool:
			said, err = artifactData(a)
		case artifactGuideTool:
			said, err = artifactGuide(a)
		default:
			return nil, map[string]any{"code": -32602, "message": "unknown tool " + p.Name + ": this server has " +
				strings.Join([]string{artifactPublishTool, artifactGuideTool, artifactReadTool, artifactListTool, artifactOpenTool, artifactDataTool, artifactShareTool, artifactDeleteTool}, ", ")}
		}
		if err != nil {
			return toolResult(err.Error(), true), nil
		}
		return toolResult(said, false), nil
	}
	return nil, map[string]any{"code": -32601, "message": "method not found: " + m.Method}
}

// artifactGuide is the guide to the capabilities a.Capabilities names:
// a list of names, or a declaration's object, whose keys they are.
func artifactGuide(a artifactArgs) (string, error) {
	var names []string
	if len(a.Capabilities) > 0 && string(a.Capabilities) != "null" {
		if json.Unmarshal(a.Capabilities, &names) != nil {
			var m map[string]json.RawMessage
			if json.Unmarshal(a.Capabilities, &m) != nil {
				return "", errors.New("capabilities is a list of their names, e.g. [\"db\", \"user\"]")
			}
			for k := range m {
				names = append(names, k)
			}
		}
	}
	return artifact.Guide(names)
}

// artifactNamed is the artifact the arguments name, and the version.
func artifactNamed(a artifactArgs) (*artifact.Artifact, int, error) {
	if strings.TrimSpace(a.ID) == "" {
		return nil, 0, errors.New("name the artifact: its id or address")
	}
	id, n, ok := ArtifactRef(a.ID)
	if !ok {
		return nil, 0, fmt.Errorf("%q isn't an artifact's id or address", a.ID)
	}
	if a.Version > 0 {
		n = int(a.Version)
	}
	art, err := artifact.Get(id)
	if errors.Is(err, artifact.ErrNotFound) {
		return nil, 0, fmt.Errorf("there is no artifact %s on this computer (%s lists them)", id, artifactListTool)
	}
	if err != nil {
		return nil, 0, err
	}
	if n > 0 && art.Version(n) == nil {
		return nil, 0, fmt.Errorf("artifact %s has versions 1 to %d, not %d", id, art.Latest().N, n)
	}
	return art, n, nil
}

func artifactPublish(c *artifactCaller, a artifactArgs) (string, error) {
	p := artifact.Publish{Title: a.Title, Description: a.Description, Label: a.Label, Agent: c.agent, Cwd: c.dir(), Base: int(a.Version)}
	caps, err := artifact.ParseCapabilities(a.Capabilities)
	if err != nil {
		return "", err
	}
	p.Capabilities = caps
	if strings.TrimSpace(a.ID) != "" {
		id, _, ok := ArtifactRef(a.ID)
		if !ok {
			return "", fmt.Errorf("%q isn't an artifact's id or address", a.ID)
		}
		p.ID = id
	}
	switch {
	case a.HTML != nil && a.FilePath != "":
		return "", errors.New("give the page as file_path or as html, not both")
	case a.HTML != nil:
		p.Page = []byte(*a.HTML)
	case a.FilePath != "":
		b, err := c.readLocal(a.FilePath, artifact.MaxPage)
		if err != nil {
			return "", err
		}
		p.Page = b
	case p.ID == "":
		return "", errors.New("give the page: file_path (a local .html file) or html")
	}
	if len(a.Files) > 0 {
		p.Files = map[string][]byte{}
	}
	for name, src := range a.Files {
		switch {
		case src == nil || src.remove:
			p.Files[name] = nil
		case src.inline && src.b64 != "":
			b, err := base64.StdEncoding.DecodeString(src.b64)
			if err != nil {
				return "", fmt.Errorf("%s: the base64 doesn't read: %v", name, err)
			}
			p.Files[name] = b
		case src.inline:
			p.Files[name] = []byte(src.text)
		default:
			// copied into the version by the store, never held here
			where, _, err := c.localFile(src.from)
			if err != nil {
				return "", fmt.Errorf("%s: %w", name, err)
			}
			if p.From == nil {
				p.From = map[string]string{}
			}
			p.From[name] = where
			continue
		}
		if p.Files[name] == nil && !(src == nil || src.remove) {
			p.Files[name] = []byte{}
		}
	}
	art, err := artifact.PublishPage(p)
	if errors.Is(err, artifact.ErrNotFound) {
		return "", fmt.Errorf("there is no artifact %s on this computer (%s lists them); leave id out to make a new one", p.ID, artifactListTool)
	}
	if errors.Is(err, artifact.ErrConflict) {
		return "", fmt.Errorf("%v: read it again with %s, make your change on what comes back, and publish with that version", err, artifactReadTool)
	}
	if err != nil {
		return "", err
	}
	v := art.Latest()
	var b strings.Builder
	if v.N == 1 {
		fmt.Fprintf(&b, "Published %q: %s\n", art.Title, c.link(art.ID, 0))
	} else {
		fmt.Fprintf(&b, "Published version %d of %q: %s\n", v.N, art.Title, c.link(art.ID, 0))
	}
	fmt.Fprintf(&b, "id: %s, version %d", art.ID, v.N)
	if len(v.Files) > 0 {
		fmt.Fprintf(&b, ", with %s", strings.Join(v.Files, ", "))
	}
	b.WriteString(".\n")
	if l := capsLine(v); l != "" {
		b.WriteString(l + "\n")
		if v.Capabilities.Has("db") {
			if docs, _, _ := artifact.Stats(art.ID); docs == 0 {
				fmt.Fprintf(&b, "Its data is empty: seed what the page needs with %s.\n", artifactDataTool)
			}
		}
	}
	sh, err := artifact.Shared(art.ID)
	switch {
	case err != nil:
		fmt.Fprintf(&b, "Whether it is shared doesn't read: %v. Give the user the address.", err)
	case sh == nil && artifactsAt.Load() != nil:
		// magpie web's address, for an agent here or away (link)
		if remoteKeyed() {
			b.WriteString("Give the user the address: a browser that reaches magpie there opens it, without a key.")
		} else {
			b.WriteString("It is private: give the user the address, which opens in a browser signed in to magpie web there.")
		}
		if len(v.Capabilities) > 0 && remoteKeyed() {
			// the address alone opens it read only; a browser signed in to
			// magpie web gets its runtime (ServeArtifactSignedIn)
			b.WriteString(" What it does beyond showing (its data, Claude, files) works in a browser signed in to magpie web; with the address alone it shows without them.")
		}
	case sh == nil && c.away():
		b.WriteString("Give the user the address: a browser that reaches magpie there opens it, without a key.")
		if c.base != publicURL() {
			b.WriteString(" It is the address you called magpie at; if the user's browser reaches magpie at another, magpie's MAGPIE_PUBLIC_URL set to it gives links there.")
		}
	case sh == nil:
		b.WriteString("It is private to this computer: give the user the address.")
	default:
		// the user shared it: its link shows each new version
		ctx, cancel := context.WithTimeout(c.r.Context(), 3*time.Minute)
		sh2, err := artifact.ShareLatest(ctx, art.ID)
		cancel()
		if err != nil {
			fmt.Fprintf(&b, "The user shared it at %s, which still shows version %d: %v. Give the user the address, and say so.", sh.URL, sh.Version, err)
		} else {
			fmt.Fprintf(&b, "The user shared it: anyone with its link, %s, sees this version now. Give the user the address.", sh2.URL)
			if sh2.Note != "" {
				fmt.Fprintf(&b, " On the shared copy, %s: say so.", sh2.Note)
			}
		}
	}
	return b.String(), nil
}

// sharedLine says where the artifact is shared, or "" when it isn't.
func sharedLine(id string) string {
	sh, err := artifact.Shared(id)
	if err != nil || sh == nil {
		return ""
	}
	return fmt.Sprintf("shared at %s (version %d)", sh.URL, sh.Version)
}

// artifactTextMost is the most of a file read_artifact gives as text.
const artifactTextMost = 1 << 20

func artifactRead(c *artifactCaller, a artifactArgs) (string, error) {
	art, n, err := artifactNamed(a)
	if err != nil {
		return "", err
	}
	v := art.Version(n)
	var b strings.Builder
	fmt.Fprintf(&b, "%s\naddress: %s\nid: %s, version %d of %d", art.Title, c.link(art.ID, 0), art.ID, v.N, art.Latest().N)
	if art.Description != "" {
		fmt.Fprintf(&b, "\ndescription: %s", art.Description)
	}
	if l := sharedLine(art.ID); l != "" {
		fmt.Fprintf(&b, "\n%s", l)
	}
	if len(v.Files) > 0 {
		fmt.Fprintf(&b, "\nfiles: %s", strings.Join(v.Files, ", "))
	}
	if l := capsLine(v); l != "" {
		fmt.Fprintf(&b, "\n%s", l)
		if v.Capabilities.Has("db") {
			if docs, size, err := artifact.Stats(art.ID); err == nil {
				fmt.Fprintf(&b, "\ndata: %d documents, %d bytes (%s reads them)", docs, size, artifactDataTool)
			}
		}
		if list, u, err := artifact.Assets(art.ID); err == nil && len(list) > 0 {
			fmt.Fprintf(&b, "\nassets: %d, %d bytes, served at %s<id>", u.Files, u.Bytes, artifactBlobPath)
		}
	}
	where, _, err := artifact.File(art.ID, v.N, a.Path)
	if err != nil {
		return "", fmt.Errorf("%v (its files: %s)", err, strings.Join(append([]string{artifact.Page}, v.Files...), ", "))
	}
	name := a.Path
	if name == "" {
		name = artifact.Page
	}
	fi, err := os.Stat(where)
	if err != nil {
		return "", err
	}
	if fi.Size() > artifactTextMost && name != artifact.Page {
		fmt.Fprintf(&b, "\n\n%s is %d bytes, at %s", name, fi.Size(), where)
		return b.String(), nil
	}
	body, err := os.ReadFile(where)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(body) {
		fmt.Fprintf(&b, "\n\n%s is %d bytes of binary data, at %s", name, len(body), where)
		return b.String(), nil
	}
	fmt.Fprintf(&b, "\n\n%s:\n%s", name, body)
	return b.String(), nil
}

func artifactList(c *artifactCaller, a artifactArgs) (string, error) {
	all, err := artifact.List()
	if len(all) == 0 && err != nil {
		return "", err
	}
	limit := int(a.Limit)
	if limit <= 0 {
		limit = 25
	}
	words := strings.Fields(strings.ToLower(a.Query))
	var b strings.Builder
	shown := 0
	for _, art := range all {
		hay := strings.ToLower(art.Title + " " + art.Description)
		match := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		if shown == limit {
			fmt.Fprintf(&b, "… and more: ask for a higher limit\n")
			break
		}
		shown++
		v := art.Latest()
		fmt.Fprintf(&b, "- %s — %s (id %s, version %d, updated %s)", art.Title, c.link(art.ID, 0), art.ID, v.N, art.Updated.Local().Format(time.DateTime))
		if art.Description != "" {
			fmt.Fprintf(&b, ": %s", art.Description)
		}
		if l := sharedLine(art.ID); l != "" {
			fmt.Fprintf(&b, "; %s", l)
		}
		b.WriteString("\n")
	}
	if shown == 0 {
		if len(words) > 0 {
			return "No artifact's title or description has those words.", nil
		}
		return "There are no artifacts on this computer yet.", nil
	}
	if err != nil {
		fmt.Fprintf(&b, "Some couldn't be read: %v\n", err)
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func artifactOpen(c *artifactCaller, a artifactArgs) (string, error) {
	art, n, err := artifactNamed(a)
	if err != nil {
		return "", err
	}
	if c.away() {
		// a browser would open on the computer magpie runs on, not the user's
		return "", fmt.Errorf("magpie runs on another computer than yours, so it opens no browser for you: give the user the address, %s", c.link(art.ID, n))
	}
	// it opens in this computer's browser, at this computer's address
	u := ArtifactLocalURL(art.ID, n)
	if err := openArtifactURL(u); err != nil {
		return "", fmt.Errorf("the browser didn't open: %v; the address is %s", err, u)
	}
	return fmt.Sprintf("Opened %q in the browser: %s", art.Title, u), nil
}

func artifactDelete(c *artifactCaller, a artifactArgs) (string, error) {
	art, _, err := artifactNamed(a)
	if err != nil {
		return "", err
	}
	sh, _ := artifact.Shared(art.ID)
	if err := artifact.Delete(art.ID); err != nil {
		return "", err
	}
	said := fmt.Sprintf("Deleted %q and its %d versions; %s no longer opens", art.Title, art.Latest().N, c.link(art.ID, 0))
	if sh != nil {
		said += ", and neither does its shared link, " + sh.URL
	}
	return said + ".", nil
}

// artifactShare shares the artifact's newest version on usemagpie.ai, or
// with Stop takes its link down, as Work › Artifacts' Share… and Stop
// sharing do.
func artifactShare(ctx context.Context, a artifactArgs) (string, error) {
	art, n, err := artifactNamed(a)
	if err != nil {
		return "", err
	}
	if n != 0 {
		return "", fmt.Errorf("sharing takes the whole artifact, its newest version and each one after: give %s without @%d", art.ID, n)
	}
	old, err := artifact.Shared(art.ID)
	if err != nil {
		return "", err
	}
	if a.Stop {
		if old == nil {
			return fmt.Sprintf("%q isn't shared.", art.Title), nil
		}
		if err := artifact.Unshare(ctx, art.ID); err != nil {
			return "", fmt.Errorf("it is still shared at %s: %v", old.URL, err)
		}
		return fmt.Sprintf("%q isn't shared any more: %s no longer opens.", art.Title, old.URL), nil
	}
	sh, err := artifact.ShareLatest(ctx, art.ID)
	if errors.Is(err, artifact.ErrSharedGone) {
		// a reported page: never shared again unless the user asks again
		return "", fmt.Errorf("%q's shared link, %s, was taken down on usemagpie.ai, so it isn't shared any more. Tell the user; share it again only if they ask again", art.Title, old.URL)
	}
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if old != nil {
		fmt.Fprintf(&b, "%q was shared already; its link, %s, shows version %d.", art.Title, sh.URL, sh.Version)
	} else {
		fmt.Fprintf(&b, "Shared %q: anyone with its link, %s, opens version %d, and each version published after shows there too.", art.Title, sh.URL, sh.Version)
	}
	if sh.Note != "" {
		fmt.Fprintf(&b, " On the shared copy, %s: say so.", sh.Note)
	}
	b.WriteString(" Give the user the link.")
	return b.String(), nil
}

// artifactPageRead: r reads an artifact's page, file or asset, which the
// page itself asks for with Origin: null (a module script, a fetch of its
// data), and corsGuard lets it.
func artifactPageRead(r *http.Request) bool {
	return (r.Method == http.MethodGet || r.Method == http.MethodHead) && (strings.HasPrefix(r.URL.Path, ArtifactPagePath) || strings.HasPrefix(r.URL.Path, artifact.BlobPath))
}

// artifactPageAsked: r, from another computer, reads an artifact's page
// or one of its files, by the address an agent there was given (#7890).
// lanGuard lets it in without a key while magpie is on the network, or
// takes the tunnel it came through in (keyedFrom): the page's id, 128 random bits, is what opens it, as a
// shared copy's link on usemagpie.ai is. Its store (artifactAPIDir) and
// assets aren't reached this way.
func artifactPageAsked(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead || r.URL.RawPath != "" || len(callerKeys(r)) > 0 {
		return false
	}
	rest, ok := strings.CutPrefix(r.URL.Path, ArtifactPagePath)
	return ok && rest != "" && !strings.Contains(rest, "/"+artifactAPIDir)
}

// artifactPage serves an artifact's page and files: at
// ArtifactPagePath<id>/ the newest version, at <id>@<n>/ version n, each
// file at its path after that. The browser on this computer runs the
// page with its runtime and store; one on another computer, while magpie
// is on the network, reads it as a shared copy's is read, each
// capability null and no token in it.
func (s *Server) artifactPage(w http.ResponseWriter, r *http.Request) {
	reader := !local(r)
	// from this computer, at its own name only: a page rebound to
	// 127.0.0.1 by its DNS (another Host) reads nothing here
	if reader && !keyedFrom(r) || !reader && !loopbackHost(r.Host) {
		http.Error(w, "an artifact opens in a browser on this computer, at "+URL(), http.StatusForbidden)
		return
	}
	serveArtifact(s, w, r, ArtifactPagePath, r.PathValue("ref"), r.PathValue("path"), reader)
}

// ServeArtifactElsewhere serves an artifact's page and files, as
// artifactPage does to another computer's browser, to one that magpie
// web let in through its sign-in (#7665), with the artifact's folders
// under base: the same sandbox and headers, the page alone (no viewer
// shell), and the runtime a shared copy runs, every capability null.
// None of the page's _api is served there: its store, Claude, app files
// and assets stay the gateway's, for this computer's browser.
func ServeArtifactElsewhere(w http.ResponseWriter, r *http.Request, base, ref, name string) {
	serveArtifact(nil, w, r, base, ref, name, true)
}

// serveArtifact serves the page or file name of the artifact version ref
// names, in its folder under base; reader: to another computer's
// browser. s is the gateway serving it, nil for magpie web's read-only
// copy. A browser signed in to magpie web (signedInViewer) gets this
// computer's runtime and shell, at the folder magpie web names.
func serveArtifact(s *Server, w http.ResponseWriter, r *http.Request, base, ref, name string, reader bool) {
	id, n, ok := ArtifactRef(ref)
	if !ok || strings.Contains(ref, "/") {
		http.NotFound(w, r)
		return
	}
	// at: the folders as the browser names them
	at, viewer := ArtifactPagePath, signedInViewer(r)
	if viewer != nil {
		at = viewer.At
	}
	if !strings.HasPrefix(r.URL.Path, base+ref+"/") {
		// the page's relative links are to its own folder
		to := base + ref + "/"
		if viewer != nil {
			to = at + ref + "/"
		}
		http.Redirect(w, r, to, http.StatusFound)
		return
	}
	if app, ok := strings.CutPrefix(name, artifactAPIDir); ok && (s == nil || viewer != nil || n == 0) {
		if s == nil || viewer != nil {
			// magpie web serves the page's files, none of its _api
			http.NotFound(w, r)
			return
		}
		s.artifactApp(w, r, id, app)
		return
	}
	where, art, err := artifact.File(id, n, name)
	if err != nil {
		if errors.Is(err, artifact.ErrNotFound) {
			http.Error(w, "no such artifact, version or file here", http.StatusNotFound)
			return
		}
		http.Error(w, "the artifact can't be read: "+err.Error(), http.StatusInternalServerError)
		return
	}
	page := name == "" || name == artifact.Page
	if page && !reader && r.Header.Get("Sec-Fetch-Dest") == "document" {
		// a tab gets the viewer shell, which frames the page (served
		// below, to the frame) and draws its comments; another
		// computer's tab reads the page alone, as a shared copy
		s.artifactShell(w, r, art, ref, n)
		return
	}
	f, err := os.Open(where)
	if err != nil {
		http.Error(w, "the artifact can't be read: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer f.Close()
	ct := artifactType(name)
	if page {
		ct = "text/html; charset=utf-8"
	}
	isHTML := strings.HasPrefix(ct, "text/html")
	// any other file is served from the disk as it is, a range at a
	// time: a version's file may be up to artifact.MaxFile, and a video
	// asks for many ranges
	var content io.ReadSeeker = f
	var body []byte
	if isHTML {
		// at most artifact.MaxPage, read whole to put the runtime in
		if body, err = io.ReadAll(io.LimitReader(f, artifact.MaxPage+1)); err != nil {
			http.Error(w, "the artifact can't be read: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}
	if page {
		body = artifact.Served(body)
	}
	h := w.Header()
	if isHTML {
		// the page's runtime, and the token to its store, go into what a
		// browser navigates to alone (artifactRuntimeFor)
		h.Add("Vary", "Sec-Fetch-Mode")
		if page {
			h.Add("Vary", "Sec-Fetch-Dest")
		}
		if reader {
			body = artifact.WithRuntime(body, artifact.SharedRuntime(nil)) // no link session there: every capability null
		} else if artifactRuntimeFor(r) {
			rt, err := artifact.PageRuntime(art, n, at+ref+"/"+strings.TrimSuffix(artifactAPIDir, "/"))
			if err != nil {
				http.Error(w, "the artifact's runtime can't be made: "+err.Error(), http.StatusInternalServerError)
				return
			}
			rt.Home = at + id + "/"
			rt.Origin = viewerOrigin(r)
			if signedInViewer(r) != nil {
				rt.Blobs = artifactAssetAt(r)
			}
			body = artifact.WithRuntime(body, rt)
		}
	}
	h.Set("Content-Type", ct)
	h.Set("Content-Security-Policy", artifactPageCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	// the page's own module scripts and fetches come from its opaque
	// origin (Origin: null)
	h.Set("Access-Control-Allow-Origin", "*")
	if n > 0 {
		// a version never changes
		h.Set("Cache-Control", "private, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
		h.Set("ETag", strconv.Quote(art.ID+"-"+strconv.Itoa(art.Latest().N)))
	}
	if isHTML {
		content = bytes.NewReader(body)
	}
	http.ServeContent(w, r, "", art.Latest().At, content)
}

// artifactShell serves the viewer shell for the page at ref
// (docs/subsystems/artifacts.md, "Comments"). It runs at magpie's own
// origin, so it takes no other origin's reads (no
// Access-Control-Allow-Origin) and no frame around it.
func (s *Server) artifactShell(w http.ResponseWriter, r *http.Request, art *artifact.Artifact, ref string, n int) {
	tok, err := artifact.ShellToken(art.ID)
	if err != nil {
		http.Error(w, "the artifact's viewer can't be made: "+err.Error(), http.StatusInternalServerError)
		return
	}
	shown := art.Latest().N
	if v := art.Version(n); v != nil {
		shown = v.N
	}
	at, app := ArtifactPagePath, ArtifactPagePath+art.ID+"/"+strings.TrimSuffix(artifactAPIDir, "/")
	if v := signedInViewer(r); v != nil {
		// magpie web's: its app (a manifest and a service worker) is
		// this computer's alone
		at, app = v.At, ""
	}
	src := at + ref + "/"
	if r.URL.RawQuery != "" {
		src += "?" + r.URL.RawQuery
	}
	page, nonce := artifact.ShellPage(artifact.ShellConfig{
		API:     at + ref + "/" + strings.TrimSuffix(artifactAPIDir, "/"),
		Token:   tok,
		ID:      art.ID,
		Title:   art.Title,
		Src:     src,
		Version: shown,
		Pinned:  n > 0,
		Origin:  viewerOrigin(r),
		Lang:    settings.Shared().Lang,
		App:     app,
	})
	h := w.Header()
	h.Add("Vary", "Sec-Fetch-Mode")
	h.Add("Vary", "Sec-Fetch-Dest")
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", artifact.ShellCSP(nonce))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
	if r.Method != http.MethodHead {
		w.Write(page)
	}
}

// artifactApp serves what installs artifact id as an app from the
// browser (artifact.Manifest): its manifest, icons and service worker,
// under its newest page's _api. A pinned version has none: the app
// always opens the newest.
func (s *Server) artifactApp(w http.ResponseWriter, r *http.Request, id, name string) {
	a, err := artifact.Get(id)
	if err != nil {
		if errors.Is(err, artifact.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "the artifact can't be read: "+err.Error(), http.StatusInternalServerError)
		return
	}
	home := ArtifactPagePath + id + "/"
	api := home + strings.TrimSuffix(artifactAPIDir, "/")
	var body []byte
	h := w.Header()
	switch {
	case name == artifact.AppManifest:
		body = artifact.Manifest(a, home, api)
		h.Set("Content-Type", "application/manifest+json")
		h.Set("Cache-Control", "no-cache")
	case name == artifact.AppWorker:
		body = artifact.AppWorkerJS(settings.Shared().Lang)
		h.Set("Content-Type", "text/javascript; charset=utf-8")
		h.Set("Cache-Control", "no-cache")
		// its scope is the page's folder, above _api where it is
		h.Set("Service-Worker-Allowed", home)
		// it fetches the app's window from magpie, and nothing else
		h.Set("Content-Security-Policy", "default-src 'none'; connect-src 'self'")
	case strings.HasPrefix(name, artifact.AppIcon) && strings.HasSuffix(name, ".png"):
		size, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, artifact.AppIcon), ".png"))
		if err != nil || !slices.Contains(artifact.AppIconSizes, size) {
			http.NotFound(w, r)
			return
		}
		if body, err = artifact.AppIconPNG(a, size); err != nil {
			http.Error(w, "the icon can't be drawn: "+err.Error(), http.StatusInternalServerError)
			return
		}
		h.Set("Content-Type", "image/png")
		// drawn from the title, which a new version may change
		h.Set("Cache-Control", "no-cache")
	default:
		http.NotFound(w, r)
		return
	}
	h.Set("X-Content-Type-Options", "nosniff")
	if h.Get("Content-Security-Policy") == "" {
		h.Set("Content-Security-Policy", "default-src 'none'")
	}
	if r.Method != http.MethodHead {
		w.Write(body)
	}
}

// requestOrigin is the origin r was made to, as a browser names it.
func requestOrigin(r *http.Request) string {
	if r.TLS != nil {
		return "https://" + r.Host
	}
	return "http://" + r.Host
}

// viewerOrigin is the origin the viewer shell runs at, which the page
// posts to: magpie web's, as its browser opened it, for one signed in
// there, else the one r was made to.
func viewerOrigin(r *http.Request) string {
	if v := signedInViewer(r); v != nil && v.Origin != "" {
		return v.Origin
	}
	return requestOrigin(r)
}

// artifactType is the Content-Type a file is served with, by its name.
func artifactType(name string) string {
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".js", ".mjs", ".cjs":
		return "text/javascript; charset=utf-8"
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json", ".map":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".md", ".txt", ".csv", ".tsv", "":
		if ext == ".csv" {
			return "text/csv; charset=utf-8"
		}
		return "text/plain; charset=utf-8"
	case ".wasm":
		return "application/wasm"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".ttf":
		return "font/ttf"
	case ".otf":
		return "font/otf"
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return "application/octet-stream"
}
