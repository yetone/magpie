package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/lazyre"
)

// A page's mcp (docs/subsystems/artifacts.md, "MCP") is the tools of the
// MCP servers in magpie's Library, as Claude's mcp capability is a
// viewer's connectors: the page declares a manifest of servers and their
// tools, the viewer's shell asks the viewer once for each server, and
// posts each call here with its own token. The page never reaches this
// route, and nothing outside the manifest is listed or run.
const (
	artifactMCPMost  = 300     // calls a minute, for each artifact
	artifactMCPInput = 1 << 20 // bytes of one call's input, as the contract has it
)

var artifactMCPCalls = newMinuteLimit(artifactMCPMost)

// hostNameChars are what a host:<name> server's name keeps of a local
// server's: the rest is _, as the contract has it.
var hostNameChars = lazyre.New(`[^A-Za-z0-9_-]`)

// artifactMCPError refuses a call with the contract's McpError members
// besides code and message.
func artifactMCPError(w http.ResponseWriter, status int, code, server, msg string, more map[string]any) {
	e := map[string]any{"code": code, "message": msg}
	if server != "" {
		e["server"] = server
	}
	for k, v := range more {
		e[k] = v
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": e})
}

// libraryServerOf is the Library server a manifest's name is: the one of
// that name, else, for host:<name>, the one whose name reads <name> with
// anything outside [A-Za-z0-9_-] as _. "" when there is none.
func libraryServerOf(name string, ss []HubServer) string {
	for _, s := range ss {
		if s.Name == name {
			return s.Name
		}
	}
	host, ok := strings.CutPrefix(name, "host:")
	if !ok || host == "" {
		return ""
	}
	for _, s := range ss {
		if s.Name == host {
			return s.Name
		}
	}
	for _, s := range ss {
		if hostNameChars.ReplaceAllString(s.Name, "_") == host {
			return s.Name
		}
	}
	return ""
}

// pageToolInfo is a tool as listTools gives it.
type pageToolInfo struct {
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	Annotations  json.RawMessage `json:"annotations,omitempty"`
	InputSchema  json.RawMessage `json:"inputSchema,omitempty"`
	OutputSchema json.RawMessage `json:"outputSchema,omitempty"`
}

// toolAnnotations are the hints a server declared of a tool, only those
// it gave as true or false: absent means it didn't say.
func toolAnnotations(raw json.RawMessage) json.RawMessage {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	out := map[string]bool{}
	for _, k := range []string{"readOnlyHint", "destructiveHint", "idempotentHint", "openWorldHint"} {
		if b, ok := m[k].(bool); ok {
			out[k] = b
		}
	}
	if len(out) == 0 {
		return nil
	}
	b, _ := json.Marshal(out)
	return b
}

func pageToolOf(t HubTool, schemas bool) pageToolInfo {
	p := pageToolInfo{Name: t.Tool, Annotations: toolAnnotations(t.Spec["annotations"])}
	json.Unmarshal(t.Spec["description"], &p.Description)
	if schemas {
		p.InputSchema = t.Spec["inputSchema"]
		if len(p.InputSchema) == 0 {
			p.InputSchema = json.RawMessage(`{"type":"object"}`)
		}
		p.OutputSchema = t.Spec["outputSchema"]
	}
	return p
}

// readOnly is whether t's server declared it doesn't change anything:
// yes, no, or not said (ok false).
func readOnly(t pageToolInfo) (ro, ok bool) {
	var a struct {
		ReadOnly *bool `json:"readOnlyHint"`
	}
	if json.Unmarshal(t.Annotations, &a) != nil || a.ReadOnly == nil {
		return false, false
	}
	return *a.ReadOnly, true
}

// pageMCPAllowed is what the viewer allowed the page of one server: what the
// shell's question told them. The version served may have changed since, or
// may never have been the one they were asked about, so magpie holds a call
// to it as well as to the manifest.
type pageMCPAllowed struct {
	Kind      string   `json:"kind"`
	Artifact  string   `json:"artifact"`
	Tools     []string `json:"tools"`
	Resources bool     `json:"resources"`
	Prompts   bool     `json:"prompts"`
}

// covers is whether op (a tool's, or a resource's or prompt's) of d was
// allowed. nil is a shell from before this, or a yes it kept from before:
// both were asked about the tools of a server in the Library, by name. of is
// what a yes to d is kept by: its artifact's name for that (artifact.KeptAs).
func (p *pageMCPAllowed) covers(d *artifact.MCPServerDecl, of, op, tool string) bool {
	if p == nil {
		return d.Kind != "artifact" && (op == "call" || op == "describe")
	}
	if (p.Kind == "artifact") != (d.Kind == "artifact") || p.Artifact != of {
		return false
	}
	switch op {
	case "list_resources", "read_resource":
		return p.Resources
	case "list_prompts", "get_prompt":
		return p.Prompts
	}
	return slices.Contains(p.Tools, tool)
}

// artifactMCP is POST <page>/_api/mcp from the shell: {t, version, op,
// server, tool, input, watch, allowed}. op list answers {servers}, the manifest's
// servers that are in the Library with the manifest's tools they list;
// describe, one tool with its schemas; call, {result, annotations}, or
// the McpError the page gets.
func (s *Server) artifactMCP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	var c struct {
		Token   string          `json:"t"`
		Version int             `json:"version"`
		Op      string          `json:"op"`
		Server  string          `json:"server"`
		Tool    string          `json:"tool"`
		URI     string          `json:"uri"`
		Prompt  string          `json:"prompt"`
		Input   json.RawMessage `json:"input"`
		Watch   bool            `json:"watch"`
		// Files: the viewer allowed this page to read the project files,
		// said by the shell, never by the page
		Files bool `json:"files"`
		// Allowed: what the viewer allowed of the server, said by the shell
		Allowed *pageMCPAllowed `json:"allowed"`
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, artifactMCPInput+64<<10))
	if err != nil || len(body) > artifactMCPInput+32<<10 || json.Unmarshal(body, &c) != nil {
		artifactMCPError(w, http.StatusBadRequest, "bad_request", "", fmt.Sprintf("a call is a JSON object, its input at most %d MiB", artifactMCPInput>>20), nil)
		return
	}
	if !artifactViewerOK(r) {
		artifactMCPError(w, http.StatusForbidden, "not_granted", "", "an artifact calls MCP tools in "+artifactViewerWhere(), nil)
		return
	}
	id, n, ok := ArtifactRef(r.PathValue("ref"))
	if !ok || strings.Contains(r.PathValue("ref"), "/") {
		artifactMCPError(w, http.StatusNotFound, "not_granted", "", "no such artifact here", nil)
		return
	}
	a, err := artifact.Get(id)
	if err != nil {
		artifactMCPError(w, http.StatusNotFound, "not_granted", "", "the artifact is gone", nil)
		return
	}
	if !artifact.ShellTokenOK(id, c.Token) {
		artifactMCPError(w, http.StatusForbidden, "not_granted", "", "only the viewer's shell calls MCP tools", nil)
		return
	}
	if c.Version <= 0 {
		c.Version = a.Latest().N
		if n > 0 {
			c.Version = n
		}
	}
	var man *artifact.MCPConfig
	v := a.Version(c.Version)
	if v != nil {
		man = v.Capabilities.MCP()
	}
	if man == nil {
		artifactMCPError(w, http.StatusForbidden, "not_granted", "", "this version of the page doesn't declare mcp", nil)
		return
	}
	hasFileArgs := v.Capabilities.Has("assets") || (v.Capabilities.Has("files") && v.FilesDir != "")
	on := MCPHub != nil && MCPHub.On()
	var ss []HubServer
	if on {
		ss = hubServersOf(r.Context(), "")
	}
	switch c.Op {
	case "list":
		out := []map[string]any{}
		allDecls := man.AllServers()
		if on {
			lib := s.pageTools(r.Context(), man, ss)
			for _, d := range allDecls {
				if d.Kind == "artifact" {
					continue
				}
				name := libraryServerOf(d.Server, ss)
				if name == "" {
					continue
				}
				tools := []pageToolInfo{}
				for _, t := range lib[name] {
					if man.Allows(d.Server, t.Tool) {
						tools = append(tools, pageToolOf(t, false))
					}
				}
				out = append(out, map[string]any{"server": d.Server, "kind": "connector", "authStatus": "connected", "tools": tools})
			}
		}
		for _, d := range allDecls {
			if d.Kind != "artifact" {
				continue
			}
			if tools, ok := artifactServerTools(d, false); ok {
				out = append(out, map[string]any{"server": d.Server, "kind": "artifact", "authStatus": "connected", "tools": tools})
			}
		}
		// the manifest too: the shell asks the viewer about its servers,
		// and lists one not asked about yet from it alone. An artifact is
		// asked about by its title: the name here is the page's own word.
		type declared struct {
			artifact.MCPServerDecl
			Title string `json:"title,omitempty"`
			// Kept is what the shell keeps a yes to the artifact by
			Kept string `json:"kept,omitempty"`
		}
		asked := make([]declared, len(allDecls))
		for i, d := range allDecls {
			asked[i] = declared{MCPServerDecl: d}
			if d.Kind == "artifact" {
				if asked[i].Kept, err = artifact.KeptAs(d.Artifact); err != nil {
					artifactMCPError(w, http.StatusInternalServerError, "upstream_error", d.Server, "what the viewer allowed can't be read: "+err.Error(), nil)
					return
				}
				if t, err := artifact.Get(d.Artifact); err == nil {
					asked[i].Title = t.Title
				}
			}
		}
		res := map[string]any{"servers": out, "manifest": asked}
		if hasFileArgs {
			res["fileArgs"] = true
		}
		if !on {
			res["off"] = errHubOff
		}
		writeJSON(w, http.StatusOK, res)
		return
	case "describe", "call", "list_resources", "read_resource", "list_prompts", "get_prompt":
	default:
		artifactMCPError(w, http.StatusBadRequest, "bad_request", "", "op is list, describe, call, list_resources, read_resource, list_prompts or get_prompt", nil)
		return
	}
	decl := man.ServerDecl(c.Server)
	prim := c.Op != "describe" && c.Op != "call"
	if why := pageMCPUndeclared(decl, c.Op, c.Server, c.Tool); why != "" {
		artifactMCPError(w, http.StatusForbidden, "not_in_manifest", c.Server, why, nil)
		return
	}
	of := decl.Artifact
	if decl.Kind == "artifact" {
		if of, err = artifact.KeptAs(decl.Artifact); err != nil {
			artifactMCPError(w, http.StatusInternalServerError, "upstream_error", c.Server, "what the viewer allowed can't be read: "+err.Error(), nil)
			return
		}
	}
	if !c.Allowed.covers(decl, of, c.Op, c.Tool) {
		artifactMCPError(w, http.StatusForbidden, "approval_required", c.Server, "the viewer hasn't allowed the page this of "+c.Server, nil)
		return
	}
	if decl.Kind == "artifact" {
		s.handleArtifactMCPServer(w, r, a, decl, c.Op, c.Tool, c.Input, c.Watch)
		return
	}
	if !on {
		artifactMCPError(w, http.StatusNotFound, "server_not_connected", c.Server, errHubOff, nil)
		return
	}
	name := libraryServerOf(c.Server, ss)
	if name == "" {
		artifactMCPError(w, http.StatusNotFound, "server_not_connected", c.Server, "no MCP server named "+c.Server+" in magpie's Library: add it in Library → MCP", nil)
		return
	}
	if prim {
		s.pageMCPPrimitive(w, r, a, ss, name, c.Op, c.Server, c.URI, c.Prompt, c.Input)
		return
	}
	who := access.Caller(r.Context())
	if !who.MCPAllows(name, c.Tool) {
		artifactMCPError(w, http.StatusForbidden, "blocked_by_policy", c.Server, keyMCPToolRefused(who, name, c.Tool), nil)
		return
	}
	var info *pageToolInfo
	for _, t := range s.pageTools(r.Context(), man, ss)[name] {
		if t.Tool == c.Tool {
			p := pageToolOf(t, c.Op == "describe")
			info = &p
		}
	}
	if c.Op == "describe" {
		if info == nil {
			artifactMCPError(w, http.StatusBadRequest, "bad_request", c.Server, c.Server+" doesn't list "+c.Tool+" now", nil)
			return
		}
		writeJSON(w, http.StatusOK, info)
		return
	}
	if info != nil && c.Watch {
		if ro, said := readOnly(*info); said && !ro {
			artifactMCPError(w, http.StatusBadRequest, "bad_request", c.Server, c.Tool+" changes things (readOnlyHint false): call it with callTool, never watch it", nil)
			return
		}
	}
	input, why := pageMCPInput(c.Input, "a tool's input")
	if why != "" {
		artifactMCPError(w, http.StatusBadRequest, "bad_request", c.Server, why, nil)
		return
	}
	if bytes.Contains(input, []byte(`"$file"`)) {
		resolved, code, msg := resolveMCPFileArgs(a, v, input, c.Files)
		if code != "" {
			status := http.StatusBadRequest
			if code == "capability_disabled" || code == mcpFilesConsent {
				status = http.StatusForbidden
			}
			artifactMCPError(w, status, code, c.Server, msg, nil)
			return
		}
		input = resolved
	}
	if !artifactMCPCalls.allow(a.ID) {
		artifactMCPError(w, http.StatusTooManyRequests, "rate_limited", c.Server, fmt.Sprintf("a page makes at most %d MCP calls a minute", artifactMCPMost), map[string]any{"retryable": true, "retryAfterMs": 10000})
		return
	}
	res, ok := pageMCPRun(w, r, a, ss, name, c.Server, c.Tool, func(ctx context.Context) (json.RawMessage, error) {
		return MCPHub.Call(ctx, "", name, c.Tool, input)
	})
	if !ok {
		return
	}
	var got struct {
		IsError bool `json:"isError"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if json.Unmarshal(res, &got) != nil {
		artifactMCPError(w, http.StatusBadGateway, "upstream_error", c.Server, c.Server+" answered something that isn't a tool's result", nil)
		return
	}
	if got.IsError {
		msg := c.Tool + " failed"
		for _, b := range got.Content {
			if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
				msg = hubCut(strings.TrimSpace(b.Text), 2000)
				break
			}
		}
		artifactMCPError(w, http.StatusOK, "tool_error", c.Server, msg, map[string]any{"result": res})
		return
	}
	out := map[string]any{"result": res}
	if info != nil && len(info.Annotations) > 0 {
		out["annotations"] = info.Annotations
	}
	writeJSON(w, http.StatusOK, out)
}

func isMCPAuthError(msg string) bool {
	low := strings.ToLower(msg)
	return strings.Contains(low, "401") || strings.Contains(low, "unauthorized") || strings.Contains(low, "sign in") || strings.Contains(low, "oauth") || strings.Contains(low, "auth_required")
}

// pageMCPUndeclared is why the page's manifest doesn't have op, "" when it
// does.
func pageMCPUndeclared(d *artifact.MCPServerDecl, op, server, tool string) string {
	if d == nil {
		return server + " isn't in the page's manifest"
	}
	kind, has := "", false
	switch op {
	case "list_resources", "read_resource":
		kind, has = "resources", d.Resources
	case "list_prompts", "get_prompt":
		kind, has = "prompts", d.Prompts
	default:
		if !slices.Contains(d.Tools, tool) {
			return fmt.Sprintf("%s's %s isn't in the page's manifest", server, tool)
		}
		return ""
	}
	if !has && d.Kind == "artifact" {
		return server + " is another artifact, which has tools only, no " + kind
	}
	if !has {
		return fmt.Sprintf("the page's manifest doesn't say it uses %s's %s: declare %q: true beside its tools", server, kind, kind)
	}
	return ""
}

// pageMCPInput is a call's input as a JSON object, or why it isn't one.
func pageMCPInput(in json.RawMessage, what string) (json.RawMessage, string) {
	if len(in) == 0 || string(in) == "null" {
		return json.RawMessage(`{}`), ""
	}
	if len(in) > artifactMCPInput {
		return nil, fmt.Sprintf("a call's input is at most %d MiB", artifactMCPInput>>20)
	}
	if in[0] != '{' {
		return nil, what + " is a JSON object"
	}
	return in, ""
}

// pageMCPRun runs one call of a Library server for the page, recorded as
// what, within the time the server is given. false: it failed, and the page
// was told.
func pageMCPRun(w http.ResponseWriter, r *http.Request, a *artifact.Artifact, ss []HubServer, name, server, what string, run func(context.Context) (json.RawMessage, error)) (json.RawMessage, bool) {
	use := mcpUseOf(r.Context())
	use.on(name)
	use.as("artifact")
	use.named(what)
	var wait time.Duration
	for _, sv := range ss {
		if sv.Name == name {
			wait = sv.Wait
		}
	}
	ctx, cancel := context.WithTimeout(WithHubCaller(r.Context(), HubCaller{Session: "artifact-" + a.ID}), hubWait(wait))
	defer cancel()
	res, err := run(ctx)
	if err == nil {
		return res, true
	}
	why := err.Error()
	if r.Context().Err() != nil {
		artifactMCPError(w, 499, "cancelled", server, "the call was cancelled", nil)
		return nil, false
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		why = hubLate(wait)
	}
	if isMCPAuthError(why) {
		artifactMCPError(w, http.StatusUnauthorized, "auth_required", server, server+" requires sign-in in Magpie Library → MCP: "+why, map[string]any{"reconnect": "/#/library"})
		return nil, false
	}
	artifactMCPError(w, http.StatusBadGateway, "server_unavailable", server, "the MCP server "+server+" couldn't run "+what+": "+why, map[string]any{"retryable": true})
	return nil, false
}

// pageMCPPrimitive answers resources/list, resources/read, prompts/list and
// prompts/get of the Library's server name, which the page's manifest says
// it uses and the viewer allowed. A key held to some of a server's tools
// says nothing of its resources, so it gets none.
func (s *Server) pageMCPPrimitive(w http.ResponseWriter, r *http.Request, a *artifact.Artifact, ss []HubServer, name, op, server, uri, prompt string, input json.RawMessage) {
	who := access.Caller(r.Context())
	if ok, every := who.MCPServer(name); !ok || !every {
		artifactMCPError(w, http.StatusForbidden, "blocked_by_policy", server, keyMCPServerRefused(who, name), nil)
		return
	}
	prims, ok := MCPHub.(HubPrimitives)
	if !ok {
		artifactMCPError(w, http.StatusNotImplemented, "unavailable", server, "MCP resources and prompts are unavailable on this hub", nil)
		return
	}
	method, params := "", map[string]any{}
	switch op {
	case "list_resources":
		method = "resources/list"
	case "read_resource":
		if strings.TrimSpace(uri) == "" {
			artifactMCPError(w, http.StatusBadRequest, "bad_request", server, "read_resource requires uri", nil)
			return
		}
		method, params["uri"] = "resources/read", uri
	case "list_prompts":
		method = "prompts/list"
	case "get_prompt":
		if strings.TrimSpace(prompt) == "" {
			artifactMCPError(w, http.StatusBadRequest, "bad_request", server, "get_prompt requires prompt name", nil)
			return
		}
		args, why := pageMCPInput(input, "a prompt's arguments")
		if why != "" {
			artifactMCPError(w, http.StatusBadRequest, "bad_request", server, why, nil)
			return
		}
		method, params["name"] = "prompts/get", prompt
		if string(args) != "{}" {
			params["arguments"] = args
		}
	}
	b, err := json.Marshal(params)
	if err != nil || len(b) > artifactMCPInput {
		artifactMCPError(w, http.StatusBadRequest, "bad_request", server, fmt.Sprintf("a call's input is at most %d MiB", artifactMCPInput>>20), nil)
		return
	}
	if !artifactMCPCalls.allow(a.ID) {
		artifactMCPError(w, http.StatusTooManyRequests, "rate_limited", server, fmt.Sprintf("a page makes at most %d MCP calls a minute", artifactMCPMost), map[string]any{"retryable": true, "retryAfterMs": 10000})
		return
	}
	res, ok := pageMCPRun(w, r, a, ss, name, server, method, func(ctx context.Context) (json.RawMessage, error) {
		return prims.Request(ctx, "", name, method, b)
	})
	if ok {
		writeJSON(w, http.StatusOK, map[string]any{"result": res})
	}
}

// pageTools are the tools the Library servers a manifest names list
// now, by Library server.
func (s *Server) pageTools(ctx context.Context, man *artifact.MCPConfig, ss []HubServer) map[string][]HubTool {
	want := map[string]bool{}
	for _, d := range man.Servers {
		if name := libraryServerOf(d.Server, ss); name != "" {
			want[name] = true
		}
	}
	out := map[string][]HubTool{}
	if len(want) == 0 {
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, hubListWait)
	defer cancel()
	who := access.Caller(ctx)
	for _, t := range MCPHub.Tools(ctx, "") {
		if want[t.Server] && who.MCPAllows(t.Server, t.Tool) {
			out[t.Server] = append(out[t.Server], t)
		}
	}
	return out
}

const mcpFileArgMaxBytes = 10 << 20

// mcpFilesConsent is the refusal of a call that reads a project file the
// viewer hasn't allowed: the shell (shell.js, mcpOp) asks, and calls again.
const mcpFilesConsent = "files_consent_required"

// resolveMCPFileArgs walks an MCP tool input JSON object and replaces any
// {"$file": ...} markers with the resolved content of an artifact asset or
// project file (when the artifact version declares assets or files). A
// project file is read only when allowed, the viewer's answer to the files
// question: without it the call is refused with mcpFilesConsent, nothing
// read, and the shell asks. This walk is the only judge of what reads a
// file: a second one in the shell saw other values than JSON gives here.
func resolveMCPFileArgs(a *artifact.Artifact, v *artifact.Version, raw json.RawMessage, allowed bool) (json.RawMessage, string, string) {
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, "bad_request", "a tool's input isn't valid JSON"
	}
	hasAssets := v.Capabilities.Has("assets")
	hasFiles := v.Capabilities.Has("files") && v.FilesDir != ""
	var walk func(node any, depth int) (any, string, string)
	walk = func(node any, depth int) (any, string, string) {
		if depth > 64 {
			return nil, "bad_request", "input nests too deep"
		}
		switch x := node.(type) {
		case []any:
			for i, item := range x {
				nv, code, msg := walk(item, depth+1)
				if code != "" {
					return nil, code, msg
				}
				x[i] = nv
			}
			return x, "", ""
		case map[string]any:
			if len(x) == 1 {
				if fv, ok := x["$file"]; ok {
					if !hasAssets && !hasFiles {
						return nil, "capability_disabled", "file arguments need assets or files declared on this artifact"
					}
					return loadMCPFileArg(a, v, hasAssets, hasFiles, allowed, fv)
				}
			}
			for k, val := range x {
				nv, code, msg := walk(val, depth+1)
				if code != "" {
					return nil, code, msg
				}
				x[k] = nv
			}
			return x, "", ""
		}
		return node, "", ""
	}
	out, code, msg := walk(parsed, 0)
	if code != "" {
		return nil, code, msg
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, "bad_request", err.Error()
	}
	return b, "", ""
}

func loadMCPFileArg(a *artifact.Artifact, v *artifact.Version, hasAssets, hasFiles, allowed bool, fv any) (any, string, string) {
	var assetID, relPath, encoding string
	switch f := fv.(type) {
	case string:
		assetID = strings.TrimPrefix(f, artifact.BlobPath)
	case map[string]any:
		if s, ok := f["asset"].(string); ok {
			assetID = strings.TrimPrefix(s, artifact.BlobPath)
		}
		if s, ok := f["assetId"].(string); ok && assetID == "" {
			assetID = strings.TrimPrefix(s, artifact.BlobPath)
		}
		if s, ok := f["path"].(string); ok {
			relPath = s
		}
		if s, ok := f["encoding"].(string); ok {
			encoding = s
		}
	default:
		return nil, "bad_request", "$file takes an asset id or {asset | path, encoding?}"
	}
	if (assetID == "") == (relPath == "") {
		return nil, "bad_request", "$file takes either an asset id or a project file path"
	}
	if encoding != "" && encoding != "utf8" && encoding != "base64" && encoding != "dataUrl" {
		return nil, "bad_request", "$file encoding is utf8, base64 or dataUrl"
	}
	var data []byte
	var contentType string
	if assetID != "" {
		if !hasAssets {
			return nil, "capability_disabled", "asset $file arguments require the assets capability"
		}
		p, meta, err := artifact.AssetFile(a.ID, assetID)
		if err != nil {
			return nil, "bad_request", "no such asset on this artifact"
		}
		if meta.Size > mcpFileArgMaxBytes {
			return nil, "bad_request", fmt.Sprintf("asset is over %d MiB", mcpFileArgMaxBytes>>20)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, "upstream_error", "the asset couldn't be read"
		}
		data, contentType = b, meta.ContentType
	} else {
		if !hasFiles {
			return nil, "capability_disabled", "project file $file arguments require the files capability"
		}
		if !allowed {
			return nil, mcpFilesConsent, "the viewer hasn't allowed this page to read the project files"
		}
		clean, ok := filesPath(relPath)
		if !ok || clean == "." || filesInGit(v.FilesDir, clean) {
			return nil, "bad_request", "invalid project file path in $file"
		}
		root, err := os.OpenRoot(v.FilesDir)
		if err != nil {
			return nil, "bad_request", "the project folder isn't available"
		}
		defer root.Close()
		// a pipe or a device is refused before it is opened: opening a
		// pipe waits for its writer
		fi, err := root.Stat(filepath.FromSlash(clean))
		if err != nil {
			return nil, "bad_request", "no such project file: " + relPath
		}
		if !fi.Mode().IsRegular() {
			return nil, "bad_request", "project path isn't a regular file: " + relPath
		}
		f, err := root.Open(filepath.FromSlash(clean))
		if err != nil {
			return nil, "bad_request", "no such project file: " + relPath
		}
		defer f.Close()
		if fi.Size() > mcpFileArgMaxBytes {
			return nil, "bad_request", fmt.Sprintf("project file is over %d MiB", mcpFileArgMaxBytes>>20)
		}
		b, err := io.ReadAll(io.LimitReader(f, mcpFileArgMaxBytes+1))
		if err != nil || len(b) > mcpFileArgMaxBytes {
			return nil, "bad_request", "project file couldn't be read"
		}
		data = b
		contentType = artifactType(clean)
	}
	if encoding == "" {
		if (strings.HasPrefix(contentType, "text/") || strings.HasPrefix(contentType, "application/json")) && utf8.Valid(data) && !bytes.ContainsRune(data, 0) {
			encoding = "utf8"
		} else {
			encoding = "base64"
		}
	}
	switch encoding {
	case "utf8":
		return string(data), "", ""
	case "dataUrl":
		ct, _, _ := strings.Cut(contentType, ";")
		if ct == "" {
			ct = "application/octet-stream"
		}
		return "data:" + ct + ";base64," + base64.StdEncoding.EncodeToString(data), "", ""
	default:
		return base64.StdEncoding.EncodeToString(data), "", ""
	}
}
