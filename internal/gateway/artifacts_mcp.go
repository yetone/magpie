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
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/mcprelay"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/uncpath"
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
	ArtifactsMCPPath = mcprelay.ArtifactsPath
	// ArtifactPagePath is where an artifact's page is: <id>/, or
	// <id>@<version>/ for one version, and its files beside it.
	ArtifactPagePath = "/a/"

	artifactsServerName  = "magpie-artifacts"
	artifactPublishTool  = "publish_artifact"
	artifactReadTool     = "read_artifact"
	artifactListTool     = "list_artifacts"
	artifactDeleteTool   = "delete_artifact"
	artifactOpenTool     = "open_artifact"
	artifactDataTool     = "artifact_data"
	artifactGuideTool    = "artifact_guide"
	artifactShareTool    = "share_artifact"
	artifactCommentsTool = "artifact_comments"
	artifactCheckTool    = "artifact_check"
	artifactRoomTool     = "artifact_room"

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
var artifactContractRe = lazyre.New(`^\d+\.\d+\.\d+$`)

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
			"description": "Publishes an HTML page as a private local artifact (versioned, browser-opened). " +
				"Use for reports, charts, dashboards, diagrams, explainers, prototypes, tools or games (even if asked for an HTML file; not a project's source). " +
				"Pass file_path (write a large page to a file first) or html for a small one (<title>); files takes local path, {text}, {base64}, {artifact, path}, or null. " +
				"Update via id or edits (version locks); asset:true uploads/copies /_blob/. Private until " + artifactShareTool + ".",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"file_path":   map[string]any{"type": "string", "description": "Local .html file path (or asset path when asset:true)"},
					"html":        map[string]any{"type": "string", "description": "Inline HTML, for a small page"},
					"title":       map[string]any{"type": "string", "description": "Title when page has no <title>"},
					"description": map[string]any{"type": "string", "description": "One-sentence summary"},
					"id":          map[string]any{"type": "string", "description": "Artifact id/URL to update; omit for new"},
					"root":        map[string]any{"type": "string", "description": "Base dir for relative file_path/files paths"},
					"edits": map[string]any{
						"type":        "array",
						"description": "Targeted patches [{path?, old_str, new_str, replace_all?}] on an existing artifact",
						"items":       map[string]any{"type": "object"},
					},
					"files": map[string]any{
						"type":        "object",
						"description": "Supporting files by relative path: local path, {text}, {base64}, {artifact, path, version?}, or null to remove. A file is at most " + artifactLimits + ".",
						"additionalProperties": map[string]any{"anyOf": []any{
							map[string]any{"type": "string"},
							map[string]any{"type": "object"},
							map[string]any{"type": "null"},
						}},
					},
					"capabilities": map[string]any{
						"type": "object",
						"description": "Declared capabilities ({db:{}, user:{}}): db: store (" + artifactDataTool + "); user: viewer; artifact: self-save; " +
							"assets: /_blob/; sample: LLM; comments: threads; downloads: save; tts: speech; dictation: STT; mcp: MCP; files: dir; room: live; " +
							"paste: clipboard; network: origins; reads: other db; embed: sub-pages; ui: controls; trace: tags; session: AI threads; " +
							"endpoints: HTTP API; server: sync; call: voice; desktop: native app; plus device perms (camera/microphone/geolocation/midi/motion/display/speech). " +
							"Read " + artifactGuideTool + " first. Omit to keep; {} clears.",
					},
					"label":            map[string]any{"type": "string", "description": "Version label (<=60 chars)"},
					"version":          map[string]any{"type": "integer", "minimum": 1, "description": "Expected latest version (optimistic lock)"},
					"force":            map[string]any{"type": "boolean", "description": "Bypass version lock"},
					"overwrite_unread": map[string]any{"type": "boolean", "description": "Bypass unread-version check"},
					"type":             map[string]any{"type": "string", "description": "Starter template: docs, slides, motion, design, sheets, data, whiteboard, 3d"},
					"icon":             map[string]any{"type": "string", "description": "Short icon keyword or emoji"},
					"session_context":  map[string]any{"type": "string", "description": "Cross-session memo kept on the artifact"},
					"pin":              map[string]any{"type": "boolean", "description": "Pin or unpin the artifact"},
					"asset":            map[string]any{"type": "boolean", "description": "Upload file_path/file_paths or copy from_id/asset_ids to /_blob/"},
					"file_paths":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Up to 32 local files to upload when asset:true"},
					"from_id":          map[string]any{"type": "string", "description": "Source artifact id/URL to copy asset_ids from"},
					"asset_ids":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Asset IDs to copy from from_id"},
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
			"description": "How an artifact's page calls the capabilities publish_artifact declares (db, user, artifact, assets, sample, comments, downloads, tts, dictation, mcp, files, room, paste, network, reads, embed, ui, trace, session, endpoints, server, call, desktop, permissions): each call's shape, what it answers and its error codes, as Magpie's page runtime serves them. " +
				"Read it before writing a page that uses one.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"capabilities": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "The ones the page uses, e.g. [\"db\", \"user\", \"types\"]; left out, every one"},
					"type":         map[string]any{"type": "string", "description": "Optional artifact type manifest to inspect: docs, slides, motion, design, sheets, data, whiteboard, 3d, or all"},
				},
			},
			// not always loaded: only a page that uses a capability needs it,
			// and publish's capabilities name it for an agent's tool search
			"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
		},
		map[string]any{
			"name":        artifactReadTool,
			"title":       "Read artifact",
			"description": "Reads an artifact: its metadata, versions, files, assets, open comment count, and its page (or one file with path, up to 256 files with paths, or an asset with asset_id). Pass out_dir to write read files to disk.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":       ref,
					"path":     map[string]any{"type": "string", "description": "One of its files instead of the page"},
					"paths":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Up to 256 relative paths to read in one call (use \"index.html\" for the page)"},
					"asset_id": map[string]any{"type": "string", "description": "Read an uploaded /_blob/ asset instead of a version file"},
					"out_dir":  map[string]any{"type": "string", "description": "Folder to write the read file(s) or asset into: in the folder you work in, or in the temporary folder. A file already there is not written over"},
					"version":  map[string]any{"type": "integer", "minimum": 1, "description": "An earlier version; left out, the newest"},
				},
				"required": []string{"id"},
			},
			"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
		},
		map[string]any{
			"name":        artifactListTool,
			"title":       "List artifacts",
			"description": "Lists artifacts on this computer (newest first, pinned tagged), or with scope \"files\" / \"assets\" lists the files or /_blob/ assets of one artifact (id). Supports cursor pagination.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"scope":  map[string]any{"type": "string", "enum": []string{"all", "mine", "public", "pinned", "files", "assets"}, "description": "What to list (default all); files and assets require id"},
					"id":     ref,
					"query":  map[string]any{"type": "string", "description": "Filter by words in title, description or icon"},
					"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": 200, "default": 25},
					"cursor": map[string]any{"type": "string", "description": "Pagination cursor from a previous call"},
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
				"action: get, list (collections or documents with cursor), query (where, order_by, desc, limit, cursor), set, update (supports {\"__delete__\": true} at any object depth to remove fields), str_replace, delete, batch (up to 500 ops), profiles (viewer profiles for user_ids). " +
				"Supports if_version optimistic concurrency, file_path (load JSON body/ops from disk), out_dir (export read docs to disk), and as_level (\"view\"|\"interact\"|\"admin\"|\"owner\") to test db access rules.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":         ref,
					"action":     map[string]any{"type": "string", "enum": []string{"get", "list", "query", "set", "update", "str_replace", "delete", "batch", "profiles"}},
					"path":       map[string]any{"type": "string", "description": "A document's path (even segments) or a collection's (odd)"},
					"data":       map[string]any{"type": "object", "description": "The document's body, for set and update"},
					"file_path":  map[string]any{"type": "string", "description": "Local JSON file containing document body (set/update) or ops array (batch)"},
					"out_dir":    map[string]any{"type": "string", "description": "Folder to export fetched document(s) to as .json files: in the folder you work in, or in the temporary folder. A file already there is not written over"},
					"if_version": map[string]any{"type": "integer", "minimum": 0, "description": "Optimistic lock: expected document version (0 requires doc not to exist)"},
					"as_level":   map[string]any{"type": "string", "enum": []string{"view", "interact", "admin", "owner"}, "description": "Simulate db security rules at this viewer access level"},
					"as_user":    map[string]any{"type": "string", "description": "Optional viewer id when simulating {self} rules with as_level"},
					"where":      map[string]any{"type": "array", "description": "For query: at most 10 filters, each {field, op, value}", "items": map[string]any{"type": "object", "properties": map[string]any{"field": map[string]any{"type": "string"}, "op": map[string]any{"type": "string"}, "value": map[string]any{}}}},
					"order_by":   map[string]any{"type": "string", "description": "For query: field to sort by; left out, by id"},
					"desc":       map[string]any{"type": "boolean"},
					"limit":      map[string]any{"type": "integer", "minimum": 1, "maximum": 1000},
					"cursor":     map[string]any{"type": "string", "description": "Pagination cursor from a previous list or query"},
					"old_str":    map[string]any{"type": "string", "description": "For str_replace: text that is in the document's JSON once"},
					"new_str":    map[string]any{"type": "string", "description": "For str_replace: what takes its place"},
					"ops":        map[string]any{"type": "array", "description": "For batch: at most 500 writes, each {op: set|update|delete, path, data?, if_version?}", "items": map[string]any{"type": "object", "properties": map[string]any{"op": map[string]any{"type": "string"}, "path": map[string]any{"type": "string"}, "data": map[string]any{"type": "object"}, "if_version": map[string]any{"type": "integer"}}}},
					"user_ids":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "For profiles: viewer IDs to resolve (omit for all known)"},
				},
				"required": []string{"id", "action"},
			},
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false, "openWorldHint": false},
		},
		map[string]any{
			"name":  artifactCommentsTool,
			"title": "Artifact comments",
			"description": "Reads, replies to, resolves, reopens, deletes, or watches viewer comment threads on an artifact. " +
				"Use read to inspect open/resolved comments (or one thread_id with its attached images), reply to answer in a thread, resolve/reopen to update thread state, status for counts/stamp, and watch to long-poll for new viewer comments.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":              ref,
					"action":          map[string]any{"type": "string", "enum": []string{"read", "reply", "resolve", "reopen", "delete", "status", "watch", "unwatch", "resume_replies"}},
					"thread_id":       map[string]any{"type": "string", "description": "Comment thread id (for single-thread read, reply, resolve, reopen, delete)"},
					"comment_id":      map[string]any{"type": "string", "description": "Optional single comment id for delete"},
					"text":            map[string]any{"type": "string", "description": "Reply text (1 to 4096 bytes UTF-8)"},
					"status":          map[string]any{"type": "string", "enum": []string{"all", "open", "resolved"}, "description": "Filter threads for read"},
					"limit":           map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
					"cursor":          map[string]any{"type": "string", "description": "Pagination cursor for read"},
					"after_stamp":     map[string]any{"type": "string", "description": "For watch: return immediately if comments stamp differs from this"},
					"since":           map[string]any{"type": "string", "description": "For watch: RFC3339 timestamp; return threads updated after this time"},
					"timeout_seconds": map[string]any{"type": "integer", "minimum": 1, "maximum": 60, "description": "For watch: seconds to wait (default 25, max 60)"},
				},
				"required": []string{"id", "action"},
			},
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false, "openWorldHint": false},
		},
		map[string]any{
			"name":  artifactCheckTool,
			"title": "Check artifact",
			"description": "Verifies an artifact before or after sharing: action \"verify\" runs static checks (doctype, title, script balance, JSON script blocks, broken relative/asset refs, undeclared claude.use() capabilities); " +
				"action \"preview\" also renders the page in a headless browser across widths and light/dark theme to report console errors, uncaught page errors, failed loads, broken images, horizontal overflow, and optional PNG screenshots in out_dir.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":      ref,
					"action":  map[string]any{"type": "string", "enum": []string{"verify", "preview"}},
					"version": map[string]any{"type": "integer", "minimum": 1, "description": "Version to check (default latest)"},
					"widths":  map[string]any{"type": "array", "items": map[string]any{"type": "integer", "minimum": 240, "maximum": 3840}, "description": "Viewport widths for preview (up to 4, default [1280])"},
					"theme":   map[string]any{"type": "string", "enum": []string{"light", "dark"}, "description": "Color scheme for preview (default light)"},
					"wait_ms": map[string]any{"type": "integer", "minimum": 0, "maximum": 5000, "description": "Settle time after load in ms (default 400)"},
					"out_dir": map[string]any{"type": "string", "description": "Folder to save PNG screenshots for each preview width: in the folder you work in, or in the temporary folder"},
				},
				"required": []string{"id"},
			},
			"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
		},
		map[string]any{
			"name":        artifactRoomTool,
			"title":       "Artifact room",
			"description": "Sends a live room event (action \"send\") to all currently open views of an artifact declaring room, or lists live connected peers and their presence (action \"peers\").",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":     ref,
					"action": map[string]any{"type": "string", "enum": []string{"send", "peers"}},
					"room":   map[string]any{"type": "string", "description": "Optional named sub-room (omit for lobby)"},
					"topic":  map[string]any{"type": "string", "description": "For send: topic name (^[a-z][a-z0-9_.-]{0,47}$)"},
					"data":   map[string]any{"description": "For send: optional JSON payload (<= 4096 bytes, depth <= 8)"},
				},
				"required": []string{"id", "action"},
			},
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false, "openWorldHint": false},
		},
		artifactEndpointsToolDef(ref),
		artifactReplToolDef(ref),
		map[string]any{
			"name":  artifactShareTool,
			"title": "Share artifact",
			"description": "Shares an artifact on usemagpie.ai (or self-hosted share site), stops sharing, manages ACL roles & one-time invite links, or imports/remixes a shared link locally. " +
				"Only when the user asks: action \"share\" (default), \"unshare\" (or stop:true), \"access\" (read ACL/requests/links), \"set_access\" (access: anyone|invited, default_role, invite_email/invite_role, remove), \"invite_link\" (role, max_uses, ttl_hours), or \"import\" (url, invite_token).",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":           ref,
					"action":       map[string]any{"type": "string", "enum": []string{"share", "unshare", "access", "set_access", "invite_link", "import"}},
					"stop":         map[string]any{"type": "boolean", "description": "Stop sharing it: the link no longer opens"},
					"access":       map[string]any{"type": "string", "enum": []string{"anyone", "invited"}},
					"default_role": map[string]any{"type": "string", "enum": []string{"view", "comment", "interact", "edit", "admin"}},
					"invite_email": map[string]any{"type": "string", "description": "Email address to grant an ACL role"},
					"invite_role":  map[string]any{"type": "string", "enum": []string{"view", "comment", "interact", "edit", "admin"}},
					"remove":       map[string]any{"type": "string", "description": "ACL subject to remove"},
					"max_uses":     map[string]any{"type": "integer", "minimum": 1, "description": "Max uses for invite_link (default 1)"},
					"ttl_hours":    map[string]any{"type": "integer", "minimum": 1, "description": "Optional expiry in hours for invite_link"},
					"url":          map[string]any{"type": "string", "description": "Shared artifact URL for action \"import\""},
					"invite_token": map[string]any{"type": "string", "description": "Optional invite token for action \"import\""},
				},
			},
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": true, "openWorldHint": true},
		},
		map[string]any{
			"name":        artifactDeleteTool,
			"title":       "Delete artifact",
			"description": "Deletes an artifact and every version of it for good, OR with asset_id/asset_ids deletes only those uploaded /_blob/ assets from the artifact. Only when the user asks.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":        ref,
					"asset_id":  map[string]any{"type": "string", "description": "Delete only this /_blob/ asset instead of the artifact"},
					"asset_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Delete only these /_blob/ assets instead of the artifact"},
				},
				"required": []string{"id"},
			},
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": true, "openWorldHint": false},
		},
	}
}

// artifactSource is a supporting file as a publish names it: a local
// file's path, inline text or base64, a cross-artifact copy, or null to remove it.
type artifactSource struct {
	from, text, b64 string
	copyArt         string
	copyPath        string
	copyVer         int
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
		From     *string `json:"from"`
		Text     *string `json:"text"`
		Base64   *string `json:"base64"`
		Artifact *string `json:"artifact"`
		Path     *string `json:"path"`
		Version  int     `json:"version"`
		Ver      int     `json:"ver"`
	}
	if err := json.Unmarshal(b, &o); err != nil {
		return errors.New("a file is a path, {\"text\": …}, {\"base64\": …}, {\"artifact\": …, \"path\": …} or null")
	}
	switch {
	case o.Text != nil:
		a.text, a.inline = *o.Text, true
	case o.Base64 != nil:
		a.b64, a.inline = *o.Base64, true
	case o.From != nil:
		a.from = *o.From
	case o.Artifact != nil && o.Path != nil:
		a.copyArt, a.copyPath = *o.Artifact, *o.Path
		a.copyVer = o.Version
		if a.copyVer == 0 {
			a.copyVer = o.Ver
		}
	default:
		return errors.New("a file is a path, {\"text\": …}, {\"base64\": …}, {\"artifact\": …, \"path\": …} or null")
	}
	return nil
}

type artifactArgs struct {
	FilePath        string                     `json:"file_path"`
	FilePaths       []string                   `json:"file_paths"`
	HTML            *string                    `json:"html"`
	Title           string                     `json:"title"`
	Description     string                     `json:"description"`
	ID              string                     `json:"id"`
	URL             string                     `json:"url"`
	Root            string                     `json:"root"`
	Files           map[string]*artifactSource `json:"files"`
	Edits           []artifact.FileEdit        `json:"edits"`
	Label           string                     `json:"label"`
	Version         flexCount                  `json:"version"`
	Force           bool                       `json:"force"`
	OverwriteUnread bool                       `json:"overwrite_unread"`
	Path            string                     `json:"path"`
	Paths           []string                   `json:"paths"`
	OutDir          string                     `json:"out_dir"`
	Query           string                     `json:"query"`
	Scope           string                     `json:"scope"`
	Cursor          string                     `json:"cursor"`
	PageToken       string                     `json:"page_token"`
	Limit           flexCount                  `json:"limit"`
	Icon            *string                    `json:"icon"`
	SessionContext  *string                    `json:"session_context"`
	Pin             *bool                      `json:"pin"`
	// asset upload / copy / read / delete
	Asset       bool     `json:"asset"`
	AssetID     string   `json:"asset_id"`
	AssetIDs    []string `json:"asset_ids"`
	FromID      string   `json:"from_id"`
	FromURL     string   `json:"from_url"`
	ContentType string   `json:"content_type"`
	// capabilities, for a publish; as given, so ParseCapabilities tells
	// left out from {}
	Capabilities json.RawMessage `json:"capabilities"`
	Contract     string          `json:"contract"`
	// artifact_data's
	Action    string            `json:"action"`
	Data      json.RawMessage   `json:"data"`
	IfVersion *int64            `json:"if_version"`
	AsLevel   string            `json:"as_level"`
	AsUser    string            `json:"as_user"`
	UserIDs   []string          `json:"user_ids"`
	Where     []artifact.Filter `json:"where"`
	OrderBy   string            `json:"order_by"`
	Desc      bool              `json:"desc"`
	OldStr    *string           `json:"old_str"`
	NewStr    *string           `json:"new_str"`
	Ops       []artifact.Op     `json:"ops"`
	// artifact_comments'
	ThreadID       string    `json:"thread_id"`
	CommentID      string    `json:"comment_id"`
	Text           string    `json:"text"`
	Status         string    `json:"status"`
	AfterStamp     string    `json:"after_stamp"`
	Since          string    `json:"since"`
	TimeoutSeconds flexCount `json:"timeout_seconds"`
	// artifact_check's
	Widths []flexCount `json:"widths"`
	Theme  string      `json:"theme"`
	WaitMs flexCount   `json:"wait_ms"`
	// artifact_room's
	Room  string `json:"room"`
	Topic string `json:"topic"`
	// publish_artifact & artifact_guide type
	Type string `json:"type"`
	// share_artifact's
	Stop        bool      `json:"stop"`
	Access      string    `json:"access"`
	DefaultRole string    `json:"default_role"`
	InviteEmail string    `json:"invite_email"`
	InviteRole  string    `json:"invite_role"`
	Remove      string    `json:"remove"`
	MaxUses     flexCount `json:"max_uses"`
	TTLHours    flexCount `json:"ttl_hours"`
	InviteToken string    `json:"invite_token"`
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
	far   bool // away
	sent  *heldRun
}

func newArtifactCaller(r *http.Request, rawMeta json.RawMessage) *artifactCaller {
	c := &artifactCaller{r: r, meta: rawMeta}
	var extra struct {
		Client string `json:"magpie/client"`
		Base   string `json:"magpie/base"`
		Sent   string `json:"magpie/sent"`
	}
	json.Unmarshal(rawMeta, &extra)
	c.base, c.far = artifactBase(extra.Base), strings.TrimSpace(extra.Base) != ""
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
	c.sent = sentRunOf(r, c.agent, extra.Sent)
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
// container), whose files magpie doesn't see. The router says so by naming
// the address it called at, and it is the caller who wrote that (its Host
// header): one that reads as no address, "x:y", is away all the same.
func (c *artifactCaller) away() bool { return c.far }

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
	if dirs := c.dirs(); len(dirs) > 0 {
		return dirs[0]
	}
	return ""
}

// dirs are the folders the caller works in, dir's first.
func (c *artifactCaller) dirs() []string {
	if c.sent != nil {
		return c.sent.dirs()
	}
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
	return dirs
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
	p = spelledPath(p)
	if why := uncpath.Refusal(p); why != "" {
		return "", nil, errors.New("magpie " + why)
	}
	return c.fileAt(p)
}

// fileAt is localFile for a path whose computer was judged already
// (uncpath): the caller's own folder may be on one no path may name.
func (c *artifactCaller) fileAt(p string) (string, fs.FileInfo, error) {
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
	if !fi.Mode().IsRegular() {
		// a pipe or a device: reading one waits for ever, or never ends
		return "", nil, fmt.Errorf("%s isn't a regular file", p)
	}
	if c.away() {
		if err := farPrivate(p); err != nil {
			return "", nil, err
		}
	} else if err := c.herePrivate(p); err != nil {
		return "", nil, err
	}
	if c.sent != nil {
		if err := c.sent.mayPut(p); err != nil {
			return "", nil, err
		}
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
		c := newArtifactCaller(r, p.Meta)
		var moved string
		p.Arguments, moved = c.ownPages(p.Arguments)
		answer := func(text string, failed bool) map[string]any {
			res := toolResult(text, failed)
			if moved != "" {
				res["content"] = append(res["content"].([]any), map[string]any{"type": "text", "text": moved})
			}
			return res
		}
		var a artifactArgs
		if len(p.Arguments) > 0 {
			if err := json.Unmarshal(p.Arguments, &a); err != nil {
				return answer("the arguments don't read: "+err.Error(), true), nil
			}
		}
		if a.ID == "" {
			a.ID = a.URL
		}
		if err := c.held(p.Name, a); err != nil {
			return answer(err.Error(), true), nil
		}
		if err := c.unreadMoved(p.Name, a); err != nil {
			return answer(err.Error(), true), nil
		}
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
			said, err = artifactShare(r.Context(), c, a)
		case artifactDataTool:
			said, err = artifactData(c, a)
		case artifactGuideTool:
			said, err = artifactGuide(a)
		case artifactCommentsTool:
			said, err = artifactCommentsToolCall(r.Context(), c, a)
		case artifactCheckTool:
			said, err = artifactCheckToolCall(r.Context(), c, a)
		case artifactRoomTool:
			said, err = artifactRoomToolCall(c, a)
		case artifactEndpointsTool:
			said, err = artifactEndpointsToolCall(r.Context(), p.Arguments)
		case artifactReplTool:
			said, err = artifactReplToolCall(r.Context(), c, p.Arguments)
		default:
			return nil, map[string]any{"code": -32602, "message": "unknown tool " + p.Name + ": this server has " +
				strings.Join([]string{artifactPublishTool, artifactGuideTool, artifactReadTool, artifactListTool, artifactOpenTool, artifactDataTool, artifactCommentsTool, artifactCheckTool, artifactRoomTool, artifactEndpointsTool, artifactReplTool, artifactShareTool, artifactDeleteTool}, ", ")}
		}
		if err != nil {
			return answer(err.Error(), true), nil
		}
		if id, _, ok := ArtifactRef(a.ID); ok && p.Name == artifactReadTool {
			if err := artifact.ReadMoved(id, c.agent); err != nil {
				return answer(err.Error(), true), nil
			}
		}
		return answer(said, false), nil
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
	return artifact.GuideWithType(names, a.Type)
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

func (c *artifactCaller) localDir(p string) (string, error) {
	p = spelledPath(p)
	if why := uncpath.Refusal(p); why != "" {
		return "", errors.New("magpie " + why)
	}
	if !filepath.IsAbs(p) {
		if c.away() {
			return "", artifactFarFile(p)
		}
		d := c.dir()
		if d == "" {
			return "", fmt.Errorf("%s: give an absolute path; the folder you work in isn't known here", p)
		}
		p = filepath.Join(d, p)
	}
	fi, err := os.Stat(p)
	if err != nil {
		if c.away() && errors.Is(err, fs.ErrNotExist) {
			return "", artifactFarFile(p)
		}
		return "", err
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("%s is not a directory", p)
	}
	return filepath.Clean(p), nil
}

func (c *artifactCaller) localFileUnder(baseDir, p string) (string, fs.FileInfo, error) {
	if baseDir != "" {
		raw := strings.TrimSpace(p)
		if !strings.HasPrefix(raw, "~/") && raw != "~" && !strings.HasPrefix(raw, "file://") && !filepath.IsAbs(raw) {
			if why := uncpath.Refusal(raw); why != "" {
				return "", nil, errors.New("magpie " + why)
			}
			return c.fileAt(filepath.Join(baseDir, raw))
		}
	}
	return c.localFile(p)
}

func artifactPublishAsset(c *artifactCaller, a artifactArgs, rootDir string) (string, error) {
	art, _, err := artifactNamed(artifactArgs{ID: a.ID})
	if err != nil {
		return "", err
	}
	fromRef := strings.TrimSpace(a.FromID)
	if fromRef == "" {
		fromRef = strings.TrimSpace(a.FromURL)
	}
	uploaded := []map[string]any{}
	if fromRef != "" {
		srcID, _, ok := ArtifactRef(fromRef)
		if !ok {
			return "", fmt.Errorf("%q isn't an artifact's id or address", fromRef)
		}
		ids := slices.Clone(a.AssetIDs)
		if id1 := strings.TrimSpace(a.AssetID); id1 != "" {
			ids = append(ids, id1)
		}
		if len(ids) == 0 {
			return "", errors.New("copying assets requires asset_ids (or asset_id)")
		}
		if len(ids) > 32 {
			return "", errors.New("at most 32 assets per copy call")
		}
		for _, rawID := range ids {
			aid := strings.TrimPrefix(strings.TrimSpace(rawID), artifact.BlobPath)
			as, err := artifact.CopyAsset(srcID, aid, art.ID)
			if err != nil {
				return "", fmt.Errorf("asset %s: %w", rawID, err)
			}
			uploaded = append(uploaded, map[string]any{
				"id":          as.ID,
				"url":         artifact.BlobPath + as.ID,
				"contentType": as.ContentType,
				"sizeBytes":   as.Size,
				"copiedFrom":  aid,
			})
		}
	} else {
		var paths []string
		if p := strings.TrimSpace(a.FilePath); p != "" {
			paths = append(paths, p)
		}
		for _, p := range a.FilePaths {
			if p = strings.TrimSpace(p); p != "" {
				paths = append(paths, p)
			}
		}
		if len(paths) == 0 {
			return "", errors.New("asset upload requires file_path, file_paths, or from_id + asset_ids")
		}
		if len(paths) > 32 {
			return "", errors.New("file_paths takes at most 32 files per call")
		}
		for _, fp := range paths {
			where, fi, err := c.localFileUnder(rootDir, fp)
			if err != nil {
				return "", fmt.Errorf("%s: %w", fp, err)
			}
			ct := strings.TrimSpace(a.ContentType)
			if ct == "" {
				ct = artifact.AssetMIMEForPath(where)
			}
			if ct == "" {
				return "", fmt.Errorf("%s: unsupported file extension for assets; pass content_type or use one of %s", fp, strings.Join(artifact.AssetTypes, ", "))
			}
			if fi.Size() > int64(artifact.AssetLimit(ct)) {
				return "", fmt.Errorf("%s is %d bytes; limit for %s is %d", fp, fi.Size(), ct, artifact.AssetLimit(ct))
			}
			body, err := os.ReadFile(where)
			if err != nil {
				return "", err
			}
			as, err := artifact.UploadAsset(art.ID, body, ct)
			if err != nil {
				return "", fmt.Errorf("%s: %w", fp, err)
			}
			uploaded = append(uploaded, map[string]any{
				"id":          as.ID,
				"url":         artifact.BlobPath + as.ID,
				"contentType": as.ContentType,
				"sizeBytes":   as.Size,
				"source":      fp,
			})
		}
	}
	_, u, _ := artifact.Assets(art.ID)
	res := map[string]any{
		"id":     art.ID,
		"assets": uploaded,
		"usage":  u,
	}
	if !art.Latest().Capabilities.Has("assets") {
		res["note"] = "This artifact does not declare the assets capability yet; publish with capabilities {\"assets\": {}} if the page uses claude.use(\"assets\")."
	}
	b, err := json.MarshalIndent(res, "", "  ")
	return string(b), err
}

func artifactPublish(c *artifactCaller, a artifactArgs) (string, error) {
	if a.Contract != "" && !artifactContractRe.MatchString(a.Contract) {
		return "", fmt.Errorf("contract %q isn't a runtime contract version (e.g. %s)", a.Contract, artifact.RuntimeContract)
	}
	var rootDir string
	if strings.TrimSpace(a.Root) != "" {
		var err error
		if rootDir, err = c.localDir(a.Root); err != nil {
			return "", fmt.Errorf("root: %w", err)
		}
	}
	if a.Asset {
		return artifactPublishAsset(c, a, rootDir)
	}
	p := artifact.Publish{
		Title:          a.Title,
		Description:    a.Description,
		Label:          a.Label,
		Agent:          c.agent,
		Cwd:            c.dir(),
		Base:           int(a.Version),
		Contract:       a.Contract,
		Icon:           a.Icon,
		SessionContext: a.SessionContext,
		Pin:            a.Pin,
	}
	if a.Force || a.OverwriteUnread {
		p.Base = 0
	}
	if rootDir != "" && p.Cwd == "" {
		p.Cwd = rootDir
	}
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
	// Metadata-only update (pin, icon, session_context, title, description) on an
	// existing artifact without creating a new version.
	if p.ID != "" && len(a.Edits) == 0 && a.HTML == nil && a.FilePath == "" && len(a.Files) == 0 &&
		caps == nil && a.Contract == "" && a.Label == "" &&
		(a.Icon != nil || a.SessionContext != nil || a.Pin != nil || a.Title != "" || a.Description != "") {
		patch := artifact.MetaPatch{Icon: a.Icon, SessionContext: a.SessionContext, Pinned: a.Pin}
		if a.Title != "" {
			t := a.Title
			patch.Title = &t
		}
		if a.Description != "" {
			d := a.Description
			patch.Description = &d
		}
		art, err := artifact.SetMeta(p.ID, patch)
		if errors.Is(err, artifact.ErrNotFound) {
			return "", fmt.Errorf("there is no artifact %s on this computer (%s lists them)", p.ID, artifactListTool)
		}
		if err != nil {
			return "", err
		}
		var b strings.Builder
		fmt.Fprintf(&b, "Updated metadata for %q: %s\nid: %s, version %d", art.Title, c.link(art.ID, 0), art.ID, art.Latest().N)
		if art.Pinned {
			b.WriteString(", pinned")
		}
		if art.Icon != "" {
			fmt.Fprintf(&b, ", icon %s", art.Icon)
		}
		b.WriteString(".")
		return b.String(), nil
	}
	if len(a.Edits) > 0 {
		if p.ID == "" {
			return "", errors.New("edits require an existing artifact id")
		}
		if a.HTML != nil || a.FilePath != "" {
			return "", errors.New("give edits or html/file_path, not both")
		}
		edPage, edFiles, base, err := artifact.ApplyEdits(p.ID, int(a.Version), a.Edits)
		if err != nil {
			return "", err
		}
		p.Page = edPage
		if len(edFiles) > 0 {
			p.Files = edFiles
		}
		if p.Base == 0 {
			p.Base = base
		}
	} else {
		switch {
		case a.HTML != nil && a.FilePath != "":
			return "", errors.New("give the page as file_path or as html, not both")
		case a.HTML != nil:
			p.Page = []byte(*a.HTML)
		case a.Type != "" && p.ID == "" && a.FilePath == "":
			at, ok := artifact.ArtifactTypeByID(a.Type)
			if !ok {
				return "", fmt.Errorf("unknown artifact type %q (available: %s)", a.Type, strings.Join(artifact.ArtifactTypeIDs(), ", "))
			}
			p.Page = artifact.RenderTypeStarter(at, p.Title, p.Description)
			if p.Icon == nil && at.Icon != "" {
				ic := at.Icon
				p.Icon = &ic
			}
			if tc := artifact.TypeCapabilities(at); len(tc) > 0 {
				if p.Capabilities == nil {
					p.Capabilities = tc
				} else {
					for k, v := range tc {
						if !p.Capabilities.Has(k) {
							p.Capabilities[k] = v
						}
					}
				}
			}
		case a.FilePath != "":
			where, fi, err := c.localFileUnder(rootDir, a.FilePath)
			if err != nil {
				return "", err
			}
			if fi.Size() > artifact.MaxPage {
				return "", fmt.Errorf("%s is %d bytes; the most is %d", where, fi.Size(), artifact.MaxPage)
			}
			b, err := os.ReadFile(where)
			if err != nil {
				return "", err
			}
			ext := strings.ToLower(filepath.Ext(where))
			if ext == ".jsx" || ext == ".tsx" {
				var before []byte
				if p.ID != "" {
					page, _, err := artifact.File(p.ID, 0, "")
					if err == nil {
						before, err = os.ReadFile(page)
					}
					// one that isn't there is PublishPage's to say
					if err != nil && !errors.Is(err, artifact.ErrNotFound) && !errors.Is(err, fs.ErrNotExist) {
						return "", err
					}
				}
				base := filepath.Base(where)
				wrapped, werr := artifact.WrapStandaloneJSX(context.Background(), base, string(b), a.Title, before)
				if werr != nil {
					return "", werr
				}
				p.Page = wrapped
				if p.Files == nil {
					p.Files = map[string][]byte{}
				}
				p.Files[base] = b
			} else {
				p.Page = b
			}
		case p.ID == "":
			return "", errors.New("give the page: file_path (a local .html file) or html")
		}
	}
	if len(a.Files) > 0 && p.Files == nil {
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
		case src.copyArt != "":
			srcID, srcVer, ok := ArtifactRef(src.copyArt)
			if !ok {
				return "", fmt.Errorf("%s: %q isn't an artifact's id or address", name, src.copyArt)
			}
			if src.copyVer > 0 {
				srcVer = src.copyVer
			}
			copyPath := strings.TrimSpace(src.copyPath)
			if copyPath == artifact.Page {
				copyPath = ""
			}
			where, _, err := artifact.File(srcID, srcVer, copyPath)
			if err != nil {
				return "", fmt.Errorf("%s: copy from %s:%s: %w", name, srcID, src.copyPath, err)
			}
			if p.From == nil {
				p.From = map[string]string{}
			}
			p.From[name] = where
			continue
		default:
			// copied into the version by the store, never held here
			where, _, err := c.localFileUnder(rootDir, src.from)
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
	if err := c.heldPublish(&p); err != nil {
		return "", err
	}
	art, err := artifact.PublishPage(p)
	if err == nil && c.sent != nil {
		c.sent.has(art)
	}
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

	var out *artifactOut
	if strings.TrimSpace(a.OutDir) != "" {
		if out, err = c.outDir(a.OutDir); err != nil {
			return "", err
		}
		defer out.Close()
	}

	// Read a single uploaded /_blob/ asset when asset_id is given.
	if rawAsset := strings.TrimSpace(a.AssetID); rawAsset != "" {
		aid := strings.TrimPrefix(rawAsset, artifact.BlobPath)
		list, _, err := artifact.Assets(art.ID)
		if err != nil {
			return "", err
		}
		if !slices.ContainsFunc(list, func(x artifact.Asset) bool { return x.ID == aid }) {
			return "", fmt.Errorf("artifact %s has no asset %q", art.ID, rawAsset)
		}
		where, meta, err := artifact.BlobFile(aid)
		if err != nil {
			return "", err
		}
		if out != nil {
			ext := ""
			if exts, _ := mime.ExtensionsByType(meta.ContentType); len(exts) > 0 {
				ext = exts[0]
			}
			body, err := os.ReadFile(where)
			if err != nil {
				return "", err
			}
			dst, err := out.write(aid+ext, body, false)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("asset %s (%s, %d bytes, url %s%s) written to %s", aid, meta.ContentType, meta.Size, artifact.BlobPath, aid, dst), nil
		}
		var b strings.Builder
		fmt.Fprintf(&b, "asset %s\nurl: %s%s\ntype: %s\nsize: %d bytes\nfile: %s", aid, artifact.BlobPath, aid, meta.ContentType, meta.Size, where)
		if meta.Size <= artifactTextMost {
			if body, err := os.ReadFile(where); err == nil && utf8.Valid(body) && !bytes.ContainsRune(body, 0) {
				fmt.Fprintf(&b, "\n\ncontent:\n%s", body)
			}
		}
		return b.String(), nil
	}

	var b strings.Builder
	fmt.Fprintf(&b, "%s\naddress: %s\nid: %s, version %d of %d", art.Title, c.link(art.ID, 0), art.ID, v.N, art.Latest().N)
	if art.Description != "" {
		fmt.Fprintf(&b, "\ndescription: %s", art.Description)
	}
	if art.Pinned {
		b.WriteString("\npinned: true")
	}
	if art.Icon != "" {
		fmt.Fprintf(&b, "\nicon: %s", art.Icon)
	}
	if art.SessionContext != "" {
		fmt.Fprintf(&b, "\nsession_context: %s", art.SessionContext)
	}
	if v.Contract != "" {
		fmt.Fprintf(&b, "\ncontract: %s", v.Contract)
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
	if ts, err := artifact.Threads(art.ID); err == nil && len(ts) > 0 {
		openCount := 0
		for _, th := range ts {
			if !th.Resolved {
				openCount++
			}
		}
		fmt.Fprintf(&b, "\ncomments: %d open, %d total (%s reads them)", openCount, len(ts), artifactCommentsTool)
	}

	// Batch read up to 256 files via paths
	if len(a.Paths) > 0 {
		if len(a.Paths) > 256 {
			return "", errors.New("paths reads at most 256 files per call")
		}
		var written []string
		for _, reqP := range a.Paths {
			name := strings.TrimSpace(reqP)
			lookup := name
			if name == "" || name == artifact.Page {
				name, lookup = artifact.Page, ""
			}
			where, _, err := artifact.File(art.ID, v.N, lookup)
			if err != nil {
				return "", fmt.Errorf("%s: %w", name, err)
			}
			if out != nil {
				body, err := os.ReadFile(where)
				if err != nil {
					return "", err
				}
				dst, err := out.write(name, body, false)
				if err != nil {
					return "", err
				}
				written = append(written, dst)
				continue
			}
			fi, err := os.Stat(where)
			if err != nil {
				return "", err
			}
			if fi.Size() > artifactTextMost && name != artifact.Page {
				fmt.Fprintf(&b, "\n\n%s is %d bytes, at %s", name, fi.Size(), where)
				continue
			}
			body, err := os.ReadFile(where)
			if err != nil {
				return "", err
			}
			if !utf8.Valid(body) {
				fmt.Fprintf(&b, "\n\n%s is %d bytes of binary data, at %s", name, len(body), where)
				continue
			}
			fmt.Fprintf(&b, "\n\n%s:\n%s", name, body)
		}
		if out != nil {
			fmt.Fprintf(&b, "\n\nwritten %d files to %s:\n- %s", len(written), out.at, strings.Join(written, "\n- "))
		}
		return b.String(), nil
	}

	where, _, err := artifact.File(art.ID, v.N, a.Path)
	if err != nil {
		return "", fmt.Errorf("%v (its files: %s)", err, strings.Join(append([]string{artifact.Page}, v.Files...), ", "))
	}
	name := a.Path
	if name == "" {
		name = artifact.Page
	}
	if out != nil {
		body, err := os.ReadFile(where)
		if err != nil {
			return "", err
		}
		dst, err := out.write(name, body, false)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "\n\nwritten %s (%d bytes) to %s", name, len(body), dst)
		return b.String(), nil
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
	scope := strings.ToLower(strings.TrimSpace(a.Scope))
	cursor := strings.TrimSpace(a.Cursor)
	if cursor == "" {
		cursor = strings.TrimSpace(a.PageToken)
	}
	offset := 0
	if cursor != "" {
		n, err := strconv.Atoi(cursor)
		if err != nil || n < 0 {
			return "", fmt.Errorf("invalid cursor %q", cursor)
		}
		offset = n
	}
	limit := int(a.Limit)
	if limit <= 0 {
		limit = 25
	}
	if limit > 200 {
		limit = 200
	}

	if scope == "files" {
		art, n, err := artifactNamed(a)
		if err != nil {
			return "", err
		}
		v := art.Version(n)
		allFiles := append([]string{artifact.Page}, v.Files...)
		var entries []map[string]any
		for _, f := range allFiles {
			lookup := f
			if f == artifact.Page {
				lookup = ""
			}
			var sz int64
			if fp, _, ferr := artifact.File(art.ID, v.N, lookup); ferr == nil {
				if fi, serr := os.Stat(fp); serr == nil {
					sz = fi.Size()
				}
			}
			sha, _, _ := artifact.FileSHA(art.ID, v.N, lookup)
			entries = append(entries, map[string]any{"path": f, "sizeBytes": sz, "sha256": sha})
		}
		out := map[string]any{"id": art.ID, "version": v.N, "files": entries}
		b, err := json.MarshalIndent(out, "", "  ")
		return string(b), err
	}

	if scope == "assets" {
		art, _, err := artifactNamed(artifactArgs{ID: a.ID})
		if err != nil {
			return "", err
		}
		list, u, err := artifact.Assets(art.ID)
		if err != nil {
			return "", err
		}
		var page []artifact.Asset
		next := ""
		if offset < len(list) {
			end := offset + limit
			if end >= len(list) {
				end = len(list)
			} else {
				next = strconv.Itoa(end)
			}
			page = list[offset:end]
		}
		items := make([]map[string]any, 0, len(page))
		for _, as := range page {
			items = append(items, map[string]any{
				"id":          as.ID,
				"url":         artifact.BlobPath + as.ID,
				"contentType": as.ContentType,
				"sizeBytes":   as.Size,
				"createdAt":   as.Created.UTC().Format(time.RFC3339),
			})
		}
		out := map[string]any{"id": art.ID, "assets": items, "usage": u}
		if next != "" {
			out["next_cursor"] = next
		}
		b, err := json.MarshalIndent(out, "", "  ")
		return string(b), err
	}

	if scope != "" && scope != "all" && scope != "mine" && scope != "shared" && scope != "public" && scope != "pinned" {
		return "", fmt.Errorf("scope must be all, mine, public, pinned, files or assets, not %q", a.Scope)
	}

	all, err := artifact.List()
	if len(all) == 0 && err != nil {
		return "", err
	}
	words := strings.Fields(strings.ToLower(a.Query))
	matched := make([]*artifact.Artifact, 0, len(all))
	for _, art := range all {
		if c.sent != nil {
			if _, ok := c.sent.page(art.ID); !ok {
				continue
			}
		}
		if scope == "pinned" && !art.Pinned {
			continue
		}
		if scope == "shared" || scope == "public" {
			if sh, serr := artifact.Shared(art.ID); serr != nil || sh == nil {
				continue
			}
		}
		hay := strings.ToLower(art.Title + " " + art.Description + " " + art.Icon)
		match := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				match = false
				break
			}
		}
		if match {
			matched = append(matched, art)
		}
	}
	if len(matched) == 0 {
		if len(words) > 0 {
			return "No artifact's title or description has those words.", nil
		}
		if scope == "shared" {
			return "No artifacts are currently shared.", nil
		}
		if scope == "pinned" {
			return "No artifacts are pinned.", nil
		}
		return "There are no artifacts on this computer yet.", nil
	}
	var b strings.Builder
	shown := 0
	next := ""
	if offset < len(matched) {
		end := offset + limit
		if end < len(matched) {
			next = strconv.Itoa(end)
		} else {
			end = len(matched)
		}
		for _, art := range matched[offset:end] {
			shown++
			v := art.Latest()
			prefix := "- "
			if art.Pinned {
				prefix = "- [pinned] "
			}
			if art.Icon != "" {
				prefix += art.Icon + " "
			}
			fmt.Fprintf(&b, "%s%s — %s (id %s, version %d, updated %s)", prefix, art.Title, c.link(art.ID, 0), art.ID, v.N, art.Updated.Local().Format(time.DateTime))
			if art.Description != "" {
				fmt.Fprintf(&b, ": %s", art.Description)
			}
			if l := sharedLine(art.ID); l != "" {
				fmt.Fprintf(&b, "; %s", l)
			}
			b.WriteString("\n")
		}
	}
	if next != "" {
		fmt.Fprintf(&b, "… and more: ask for a higher limit or pass cursor %q\n", next)
	}
	if shown == 0 && offset > 0 {
		return "No more artifacts past that cursor.", nil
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
	assetTargets := slices.Clone(a.AssetIDs)
	if id1 := strings.TrimSpace(a.AssetID); id1 != "" {
		assetTargets = append(assetTargets, id1)
	}
	if len(assetTargets) > 0 {
		var deleted, missing []string
		for _, raw := range assetTargets {
			aid := strings.TrimPrefix(strings.TrimSpace(raw), artifact.BlobPath)
			ok, err := artifact.DeleteAsset(art.ID, aid)
			if err != nil {
				return "", fmt.Errorf("asset %s: %w", raw, err)
			}
			if ok {
				deleted = append(deleted, aid)
			} else {
				missing = append(missing, aid)
			}
		}
		res := map[string]any{"id": art.ID, "deleted": deleted}
		if len(missing) > 0 {
			res["not_found"] = missing
		}
		b, err := json.MarshalIndent(res, "", "  ")
		return string(b), err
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
func artifactShare(ctx context.Context, c *artifactCaller, a artifactArgs) (string, error) {
	act := strings.ToLower(strings.TrimSpace(a.Action))
	if a.Stop && act == "" {
		act = "unshare"
	}
	if act == "" {
		act = "share"
	}
	if act == "import" {
		if strings.TrimSpace(a.URL) == "" {
			return "", errors.New("import requires url")
		}
		art, err := artifact.ImportShared(ctx, a.URL, a.InviteToken, c.agent)
		if err != nil {
			return "", err
		}
		said := fmt.Sprintf("Imported %q locally: %s\nid: %s, version %d.", art.Title, c.link(art.ID, 0), art.ID, art.Latest().N)
		if artifact.CodeStayed(art.Latest()) {
			said += " " + artifact.CodeStays
		}
		return said, nil
	}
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
	switch act {
	case "unshare":
		if old == nil {
			return fmt.Sprintf("%q isn't shared.", art.Title), nil
		}
		if err := artifact.Unshare(ctx, art.ID); err != nil {
			return "", fmt.Errorf("it is still shared at %s: %v", old.URL, err)
		}
		return fmt.Sprintf("%q isn't shared any more: %s no longer opens.", art.Title, old.URL), nil
	case "access":
		st, err := artifact.GetShareAccess(ctx, art.ID)
		if err != nil {
			return "", err
		}
		b, _ := json.MarshalIndent(st, "", "  ")
		return string(b), nil
	case "set_access":
		st, err := artifact.SetShareAccess(ctx, art.ID, artifact.ShareAccessPatch{
			Access:      a.Access,
			DefaultRole: a.DefaultRole,
			InviteEmail: a.InviteEmail,
			InviteRole:  a.InviteRole,
			Remove:      a.Remove,
		})
		if err != nil {
			return "", err
		}
		b, _ := json.MarshalIndent(st, "", "  ")
		return string(b), nil
	case "invite_link":
		role := a.InviteRole
		if role == "" {
			role = a.DefaultRole
		}
		ttl := time.Duration(a.TTLHours) * time.Hour
		link, err := artifact.CreateShareInviteLink(ctx, art.ID, role, int(a.MaxUses), ttl)
		if err != nil {
			return "", err
		}
		b, _ := json.MarshalIndent(link, "", "  ")
		return string(b), nil
	case "share":
		sh, err := artifact.ShareLatest(ctx, art.ID)
		if errors.Is(err, artifact.ErrSharedGone) {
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
	default:
		return "", fmt.Errorf("unknown share action %q", act)
	}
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

// serveCompiledScript answers with f, a .jsx, .tsx or .ts file of an
// artifact, as the JavaScript it compiles to, or with why it doesn't. False,
// with nothing written and f at its start, when f isn't text: a video's
// segment is a .ts too, and is served as it is.
func serveCompiledScript(w http.ResponseWriter, r *http.Request, name string, f io.ReadSeeker) bool {
	src, err := io.ReadAll(io.LimitReader(f, artifact.MaxScriptSource+1))
	if err != nil {
		http.Error(w, "the artifact can't be read", http.StatusInternalServerError)
		return true
	}
	if bytes.IndexByte(src, 0) >= 0 {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			http.Error(w, "the artifact can't be read", http.StatusInternalServerError)
			return true
		}
		return false
	}
	if len(src) > artifact.MaxScriptSource {
		http.Error(w, fmt.Sprintf("a script to compile is at most %d MiB: add ?raw=1 for the file itself", artifact.MaxScriptSource>>20), http.StatusRequestEntityTooLarge)
		return true
	}
	compiled, err := artifact.TransformJSX(r.Context(), name, string(src))
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return true
	}
	h := w.Header()
	h.Set("Content-Type", "text/javascript; charset=utf-8")
	h.Set("Content-Security-Policy", artifactPageCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	// a module script comes from the page's opaque origin
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, compiled)
	return true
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
	// Transparently compile .jsx/.tsx/.ts supporting scripts on serve (unless ?raw=1).
	if !page && !isHTML && artifact.IsTranspilableScript(name) && r.URL.Query().Get("raw") != "1" && serveCompiledScript(w, r, name, f) {
		return
	}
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
			rt.Theme = settings.Ref().Theme
			if signedInViewer(r) != nil {
				rt.Blobs = artifactAssetAt(r)
				// the desktop is this computer's, not the one they view from
				delete(rt.Caps, "desktop")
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
	kept, err2 := artifact.KeptAs(art.ID)
	if err = errors.Join(err, err2); err != nil {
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
		Kept:    kept,
		Title:   art.Title,
		Src:     src,
		Version: shown,
		Pinned:  n > 0,
		Origin:  viewerOrigin(r),
		Lang:    settings.Ref().Lang,
		Theme:   settings.Ref().Theme,
		Base:    at,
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
		body = artifact.AppWorkerJS(settings.Ref().Lang)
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
func artifactType(name string) string { return artifact.FileType(name) }
