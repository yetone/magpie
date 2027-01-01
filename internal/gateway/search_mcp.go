package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/mcprelay"
	"github.com/yetone/magpie/internal/settings"
)

// magpie's web search, the one a model that can't search is given
// (webSearch: the searcher's model, a Kimi Code plan's service, the
// search APIs), is also an MCP server of its own (Kayphoon on Discord),
// so Cursor, Claude Desktop and any other agent can mount it as a
// web_search tool: Streamable HTTP at SearchMCPPath, JSON answered to each
// POST. It is a gateway route like the others: this computer calls it with
// any key, another one only while magpie is shared and with an enabled
// gateway key (lanGuard), a gateway key's limit holds each search
// (reserveFor), and a web page is turned away, as the MCP spec has a
// server check Origin.

// SearchMCPPath is where the web search MCP server is served. It has two
// segments under /mcp/, so it can't hide a signed-in server's /mcp/{name}.
const SearchMCPPath = mcprelay.SearchPath

// OwnMCPServers are the MCP servers the gateway serves itself, by the
// names `magpie tools` lists their tools under, in the order a tool name
// two of them have is looked for.
var OwnMCPServers = []struct{ Name, Path string }{
	{"image", ImageMCPPath},
	{"vision", VisionMCPPath},
	{"web-search", SearchMCPPath},
	{"memory", MemoryMCPPath},
	{"sessions", SessionsMCPPath},
	{"settings", SettingsMCPPath},
	{"mailbox", MailboxMCPPath},
	{"artifacts", ArtifactsMCPPath},
	{"tools", ToolsMCPPath},
}

// searchMCPVersions are the MCP versions the server speaks, newest first:
// a client asking for one of them is answered in it, any other in the first.
var searchMCPVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

const (
	searchMCPTool   = "web_search"
	searchMCPServer = "magpie-web-search"
)

// searchMCPSchema is web_search's input: the query, and how many results,
// held to 1 through searchHitsMost; when not given, n, the count the user
// set (settings.SearchPages).
func searchMCPSchema(n int) string {
	return fmt.Sprintf(`{"type":"object","properties":{"query":{"type":"string","description":"What to search for"},`+
		`"count":{"type":"integer","minimum":1,"maximum":%d,"default":%d,"description":"How many results to return, 1 to %d (%d when not given)"},`+
		searchScopeSchema+`},"required":["query"]}`,
		searchHitsMost, n, searchHitsMost, n)
}

// searchCountArg is the count a web_search call names: a number, or a
// number in a string, as a model may write it; nil when it names none, or
// something that isn't a number, which is searched for as if not given.
func searchCountArg(raw json.RawMessage) *int {
	if t := bytes.TrimSpace(raw); len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return nil
	}
	var f float64
	if json.Unmarshal(raw, &f) != nil {
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return nil
		}
		var err error
		if f, err = strconv.ParseFloat(strings.TrimSpace(s), 64); err != nil {
			return nil
		}
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	n := int(max(min(f, 1e6), -1e6))
	return &n
}

type mcpMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	// a client's answer to a request of the server's (askClient)
	Result json.RawMessage `json:"result,omitempty"`
	Error  json.RawMessage `json:"error,omitempty"`
}

func (s *Server) searchMCP(w http.ResponseWriter, r *http.Request) {
	serveMCP(w, r, "magpie's web search", searchMCPServer, 1<<20, s.searchMCPCall)
}

// mcpServes is whether one of magpie's own MCP servers may answer r at
// all, and r is refused when not: another machine's request without a
// gateway key, a web page's, a key held to other MCP servers.
func mcpServes(w http.ResponseWriter, r *http.Request, what, server string) bool {
	if !local(r) && !sharedWith(r) {
		http.Error(w, what+" is served to another machine only when magpie is shared on the local network and the request carries a gateway key (Authorization: Bearer <key>)", http.StatusForbidden)
		return false
	}
	// a page on this computer (localhost) gets past corsGuard; only one the
	// user listed in Settings, which corsGuard held to a gateway key, may
	// call this
	if o := r.Header.Get("Origin"); o != "" && !corsAllowed(o) {
		http.Error(w, what+" MCP server answers agents, not web pages", http.StatusForbidden)
		return false
	}
	// a gateway key held to some MCP servers (access.Key.MCP)
	return mcpKeyServe(w, r, server)
}

// serveMCP answers the JSON-RPC messages POSTed to one of magpie's own MCP
// servers (what names it in a refusal, server in the request log) with
// call, a body up to limit bytes long: guarded as a gateway route, and a
// web page turned away. Each tools/call is a row of the request log
// (callMCPTool). A run a comment on a page started is given few of them
// (sentOpen).
func serveMCP(w http.ResponseWriter, r *http.Request, what, server string, limit int64, call func(*http.Request, mcpMessage) (any, map[string]any)) {
	if mcpServes(w, r, what, server) {
		answerMCP(w, r, server, limit, closedToSent(server, call))
	}
}

// mcpBatchMost is how many messages one JSON-RPC batch holds, and
// mcpBatchHeld the most its answers are together before the calls left are
// answered as not run: an answer is held until the last is made, and a call
// of a few bytes may be answered with tens of MB of images.
const (
	mcpBatchMost = 100
	mcpBatchHeld = 64 << 20
)

var errMCPBatchLong = fmt.Errorf("a batch of over %d messages: send them as several", mcpBatchMost)

// mcpBatch is the messages of the batch body, read one at a time and no
// further than mcpBatchMost.
func mcpBatch(body []byte) ([]mcpMessage, error) {
	d := json.NewDecoder(bytes.NewReader(body))
	if _, err := d.Token(); err != nil { // [
		return nil, err
	}
	var msgs []mcpMessage
	for d.More() {
		if len(msgs) == mcpBatchMost {
			return nil, errMCPBatchLong
		}
		var m mcpMessage
		if err := d.Decode(&m); err != nil {
			return nil, err
		}
		msgs = append(msgs, m)
	}
	if _, err := d.Token(); err != nil { // ]
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errors.New("more after the batch")
	}
	return msgs, nil
}

// answerMCP is serveMCP for a request already known to be one the server
// may answer.
func answerMCP(w http.ResponseWriter, r *http.Request, server string, limit int64, call func(*http.Request, mcpMessage) (any, map[string]any)) {
	if r.Method != http.MethodPost {
		// no stream of the server's own (GET) and no session to end (DELETE)
		w.Header().Set("Allow", "POST")
		http.Error(w, "POST JSON-RPC messages here (MCP Streamable HTTP)", http.StatusMethodNotAllowed)
		return
	}
	body, ok := readMCPBody(w, r, limit)
	if !ok {
		return
	}
	body = bytes.TrimSpace(body)
	batch := len(body) > 0 && body[0] == '['
	var msgs []mcpMessage
	var err error
	if batch {
		msgs, err = mcpBatch(body)
	} else {
		var m mcpMessage
		err = json.Unmarshal(body, &m)
		msgs = []mcpMessage{m}
	}
	if err == errMCPBatchLong {
		writeJSON(w, http.StatusBadRequest, map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32600, "message": err.Error()}})
		return
	}
	if err != nil || len(msgs) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": "parse error: the body isn't a JSON-RPC message"}})
		return
	}
	// one request, by a client that takes an event stream back, may be
	// answered by one, for the server to ask the client something first
	// a client that initializes is given a session id, which it sends on
	// every request after (Streamable HTTP's Mcp-Session-Id): magpie keeps
	// nothing by it and never refuses a request for it, but tells two
	// clients of one server apart by it, as Magpie Browser does to give
	// each its own tab (browserSession, hubSession)
	if r.Header.Get("Mcp-Session-Id") == "" && slices.ContainsFunc(msgs, func(m mcpMessage) bool { return m.Method == "initialize" }) {
		w.Header().Set("Mcp-Session-Id", newMCPSession())
	}
	x := &mcpExchange{w: w, canStream: !batch && strings.Contains(r.Header.Get("Accept"), "text/event-stream")}
	r = r.WithContext(context.WithValue(r.Context(), mcpExchangeKey{}, x))
	var one any          // the answer of a message sent alone
	var out bytes.Buffer // a batch's, as they are sent
	for i, m := range msgs {
		// a notification (no id) or a response to the server is answered
		// with nothing; a response is handed to the request it answers
		if m.Method == "" && len(m.ID) > 0 {
			clientAnswered(m)
		}
		if len(m.ID) == 0 || bytes.Equal(m.ID, []byte("null")) || m.Method == "" {
			continue
		}
		var result any
		var rpcErr map[string]any
		switch {
		case i > 0 && r.Context().Err() != nil:
			rpcErr = map[string]any{"code": -32000, "message": "not run: the request ended before this call's turn"}
		case out.Len() > mcpBatchHeld:
			rpcErr = map[string]any{"code": -32000, "message": fmt.Sprintf("not run: this batch's answers are over %d MB already: send the call on its own", mcpBatchHeld>>20)}
		case m.Method == "tools/call":
			if rpcErr = mcpKeyCall(r, server, m); rpcErr == nil {
				result, rpcErr = callMCPTool(r, server, m, call)
			}
		case m.Method == "tools/list":
			if result, rpcErr = call(r, m); rpcErr == nil {
				result = mcpKeyList(r, server, result)
			}
		default:
			result, rpcErr = call(r, m)
		}
		reply := map[string]any{"jsonrpc": "2.0", "id": m.ID}
		if rpcErr != nil {
			reply["error"] = rpcErr
		} else {
			reply["result"] = result
		}
		one = untoldIn(r.Context()).rpcSaid(reply)
		if !batch {
			continue
		}
		if out.Len() == 0 {
			out.WriteByte('[')
		} else {
			out.WriteByte(',')
		}
		e := json.NewEncoder(&out)
		e.SetEscapeHTML(false)
		if err := e.Encode(one); err != nil {
			e.Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32603, "message": "the answer couldn't be written: " + err.Error()}})
		}
	}
	if x.streamed {
		x.send(one)
		return
	}
	if one == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if batch {
		out.WriteString("]\n")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(out.Bytes())
		return
	}
	writeReply(w, one)
}

// searchMCPCall answers one request: its result, or its JSON-RPC error.
func (s *Server) searchMCPCall(r *http.Request, m mcpMessage) (any, map[string]any) {
	switch m.Method {
	case "initialize":
		return map[string]any{
			"protocolVersion": mcpVersion(m),
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": searchMCPServer, "title": "Magpie Web Search", "version": Version},
			"instructions":    "web_search searches the web with the search magpie gives its models: a provider that can search, or the search APIs set up in magpie (Settings → Models → Web search). web_fetch reads a page it found, by its URL.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		t := searchTool(nil)
		return map[string]any{"tools": []any{map[string]any{
			"name":        searchMCPTool,
			"title":       "Web search",
			"description": t.Description,
			"inputSchema": json.RawMessage(searchMCPSchema(settings.Ref().SearchPages())),
			"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": true},
		}, fetchTool()}}, nil
	case "tools/call":
		var p struct {
			Name      string `json:"name"`
			Arguments struct {
				Query string          `json:"query"`
				Count json.RawMessage `json:"count"`
				searchArgs
				fetchArgs
			} `json:"arguments"`
		}
		if err := json.Unmarshal(m.Params, &p); err != nil {
			return nil, map[string]any{"code": -32602, "message": "invalid params: " + err.Error()}
		}
		var said string
		var err error
		switch p.Name {
		case searchMCPTool:
			said, err = s.searchMCPRun(r, strings.TrimSpace(p.Arguments.Query), searchCountArg(p.Arguments.Count), p.Arguments.searchArgs.scope())
		case fetchMCPTool:
			said, err = s.fetchMCPRun(r, p.Arguments.fetchArgs)
		default:
			return nil, map[string]any{"code": -32602, "message": "unknown tool " + p.Name + ": this server has " + searchMCPTool + " and " + fetchMCPTool}
		}
		if err != nil {
			return toolResult(err.Error(), true), nil
		}
		return toolResult(said, false), nil
	}
	return nil, map[string]any{"code": -32601, "message": "method not found: " + m.Method}
}

// mcpVersion is the MCP version an initialize is answered in: the one it
// asks for when the server speaks it, else the newest.
func mcpVersion(m mcpMessage) string {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	json.Unmarshal(m.Params, &p)
	if slices.Contains(searchMCPVersions, p.ProtocolVersion) {
		return p.ProtocolVersion
	}
	return searchMCPVersions[0]
}

func toolResult(text string, isError bool) map[string]any {
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}, "isError": isError}
}

type searchMCPError string

func (e searchMCPError) Error() string { return string(e) }

// searchMCPRun searches for the query as a model's web_search would be:
// held to the calling gateway key's limit, and named in the Routing view
// as the agent's MCP call; for count results when it is given (held to 1
// through searchHitsMost), else the count the user set (searchCount).
func (s *Server) searchMCPRun(r *http.Request, query string, count *int, scope *searchScope) (string, error) {
	if query == "" {
		return "", searchMCPError("web_search needs a query")
	}
	release, err := reserveFor(access.Caller(r.Context()), int64(len(query)), "", limitClock())
	if err != nil {
		return "", err
	}
	defer release()
	said, _, err := s.searchAsked(r.Context(), r, query, count, scope)
	if err != nil {
		return "", err
	}
	// what was masked on the way out (maskedQuery, or the searcher's
	// request) is the agent's own: it gets it back
	return restored(said, false), nil
}

// searchAsked searches for a query r's agent asks magpie itself, for no
// model of magpie's: by the web_search tool above, or in Firecrawl's shape
// (firecrawlSearch). It returns what was found as the searcher said it,
// values masked on the way out still masked, and the pages; its error says
// why nothing was, and where to set a search up when none is.
func (s *Server) searchAsked(ctx context.Context, r *http.Request, query string, count *int, scope *searchScope) (string, []Hit, error) {
	ctx = context.WithValue(ctx, searchForKey{}, &CallFor{Agent: callerOf(r).agent, MCP: true})
	ctx = withAdviseFor(ctx, r.Header)
	if count != nil {
		ctx = withSearchCount(ctx, *count)
	}
	ctx = withScope(ctx, scope)
	said, hits, err := s.webSearch(ctx, query)
	if err != nil {
		if r.Context().Err() == nil {
			log.Printf("web search asked at %s: %s", r.URL.Path, logWords(err.Error()))
		}
		return "", nil, searchAskedError(err)
	}
	return said, hits, nil
}

// searchAskedError is why a search asked of magpie itself failed, with
// where to set one up when there is none.
func searchAskedError(err error) error {
	if errors.Is(err, errNoSearcher) {
		return fmt.Errorf("magpie couldn't search the web: %w: add a search API in magpie's Settings → Models → Web search (or magpie search add <api> <key>), or a provider that can search", err)
	}
	return fmt.Errorf("magpie couldn't search the web: %w", err)
}

// readMCPBody reads a request body of at most limit bytes, answering 413
// for a longer one. A LimitReader alone ends at the limit as if the body
// had, so a valid message padded past it was read as its prefix and run
// (#1766); one byte more tells a body that ended from one that was cut.
func readMCPBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, bool) {
	if r.Body == nil {
		return nil, true
	}
	tooLarge := func() ([]byte, bool) {
		w.Header().Set("Connection", "close")
		http.Error(w, "the request body is longer than this server takes", http.StatusRequestEntityTooLarge)
		return nil, false
	}
	if r.ContentLength > limit {
		return tooLarge()
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return nil, false
	}
	if int64(len(body)) > limit {
		return tooLarge()
	}
	if err := tooManyValues(body, valuesMost); err != nil {
		http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
		return nil, false
	}
	return body, true
}
