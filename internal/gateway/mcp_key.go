package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/access"
)

// A gateway key held to some MCP servers and tools (access.Key.MCP,
// wakaka on Discord) is held to them on every route that reaches one:
//
//   - magpie's own servers (web search, image recognition, image
//     generation, Magpie Browser, the plugin tools) and the hub all answer
//     through serveMCP, which refuses a server the key may not use, leaves
//     the tools it may not use out of tools/list and refuses a tools/call
//     of one (mcpKeyServe);
//   - the hub's tools are of the Library's servers, so it holds each to
//     the key by the server behind it: hubServersOf and hubTools leave out
//     what the key may not use, and hubMCPRun, which every hub call goes
//     through, refuses it;
//   - the relays, /mcp/<name> (a remote server magpie signed in to) and
//     /mcp/run/<name> (a command magpie runs), pass the server's own
//     messages on, so mcpKeyGuard reads the request for a tools/call and
//     the answer for a tools/list (mcpToolsFilter);
//   - OwnMCPPath lists only the servers the key may use.

// hubServerName is what serveMCP names the hub by; its tools are the
// Library's servers', which the hub holds to the key itself.
const hubServerName = "magpie"

// keyMCPServerRefused is what a key is told of a server it may not use.
func keyMCPServerRefused(who access.Identity, server string) string {
	return "the gateway key " + quoteName(who.KeyName) + " may not use the MCP server " + server + ": its owner picks the MCP servers it may use in Gateway → Gateway keys"
}

// keyMCPToolRefused is what a key is told of a tool it may not use.
func keyMCPToolRefused(who access.Identity, server, tool string) string {
	return "the gateway key " + quoteName(who.KeyName) + " may not use the tool " + tool + " of the MCP server " + server + ": its owner picks the MCP tools it may use in Gateway → Gateway keys"
}

func quoteName(s string) string { return "\"" + s + "\"" }

// mcpCallName is the tool a tools/call names.
func mcpCallName(params json.RawMessage) string {
	var p struct {
		Name string `json:"name"`
	}
	json.Unmarshal(params, &p)
	return p.Name
}

// mcpKeyServe is whether serveMCP may answer r for server at all: a key
// held to MCP servers that may not use it is refused, and told so.
func mcpKeyServe(w http.ResponseWriter, r *http.Request, server string) bool {
	if server == hubServerName {
		return true
	}
	who := access.Caller(r.Context())
	if ok, _ := who.MCPServer(server); ok {
		return true
	}
	log.Printf("refused %s %s: gateway key %q may not use the MCP server %s", r.Method, r.URL.Path, who.KeyName, server)
	http.Error(w, keyMCPServerRefused(who, server), http.StatusForbidden)
	return false
}

// mcpKeyCall is the JSON-RPC error a tools/call of server is refused
// with for r's key; nil when it may run. The hub's calls are held by the
// server behind each (hubMCPRun).
func mcpKeyCall(r *http.Request, server string, m mcpMessage) map[string]any {
	if server == hubServerName {
		return nil
	}
	who := access.Caller(r.Context())
	if tool := mcpCallName(m.Params); !who.MCPAllows(server, tool) {
		return map[string]any{"code": -32602, "message": keyMCPToolRefused(who, server, tool)}
	}
	return nil
}

// mcpKeyList is result, a tools/list's of server, without the tools r's
// key may not use.
func mcpKeyList(r *http.Request, server string, result any) any {
	if server == hubServerName {
		return result
	}
	who := access.Caller(r.Context())
	if _, every := who.MCPServer(server); every {
		return result
	}
	b, err := json.Marshal(map[string]any{"result": result})
	if err != nil {
		return map[string]any{"tools": []any{}}
	}
	out, changed := keepTools(b, func(tool string) bool { return who.MCPAllows(server, tool) })
	if !changed {
		return result
	}
	var m struct {
		Result json.RawMessage `json:"result"`
	}
	if json.Unmarshal(out, &m) != nil {
		return map[string]any{"tools": []any{}}
	}
	return m.Result
}

// keepTools is b, a JSON-RPC message or a batch of them, with each
// result's tools (a tools/list's answer) cut to those keep names, and
// whether anything was cut. A tools list that can't be read is none.
func keepTools(b []byte, keep func(string) bool) ([]byte, bool) {
	return editListedTools(b, func(raw json.RawMessage) (json.RawMessage, bool) {
		var tools []json.RawMessage
		json.Unmarshal(raw, &tools)
		kept := make([]json.RawMessage, 0, len(tools))
		for _, tool := range tools {
			var named struct {
				Name string `json:"name"`
			}
			if json.Unmarshal(tool, &named) == nil && named.Name != "" && keep(named.Name) {
				kept = append(kept, tool)
			}
		}
		if len(kept) == len(tools) && len(tools) > 0 || string(bytes.TrimSpace(raw)) == "[]" {
			return raw, false
		}
		out, _ := json.Marshal(kept)
		return out, true
	})
}

// editListedTools is b, a JSON-RPC message or a batch of them, with each
// result's tools (a tools/list's answer) as edit makes them, and whether
// any changed.
func editListedTools(b []byte, edit func(tools json.RawMessage) (json.RawMessage, bool)) ([]byte, bool) {
	t := bytes.TrimSpace(bytes.TrimPrefix(b, utf8BOM))
	if len(t) > 0 && t[0] == '[' {
		var msgs []json.RawMessage
		if json.Unmarshal(t, &msgs) != nil {
			return b, false
		}
		changed := false
		for i, m := range msgs {
			if m = bytes.TrimSpace(m); len(m) > 0 && m[0] == '[' {
				// no message is a batch: read as one, a batch in a batch
				// would be read again at every level
				msgs[i], changed = json.RawMessage("null"), true
			} else if out, ok := editListedTools(m, edit); ok {
				msgs[i], changed = out, true
			}
		}
		if !changed {
			return b, false
		}
		out, err := json.Marshal(msgs)
		if err != nil {
			return []byte("[]"), true
		}
		return out, true
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(t, &m) != nil || len(m["result"]) == 0 {
		return b, false
	}
	var res map[string]json.RawMessage
	if json.Unmarshal(m["result"], &res) != nil {
		return b, false
	}
	raw, ok := res["tools"]
	if !ok {
		return b, false
	}
	if res["tools"], ok = edit(raw); !ok {
		return b, false
	}
	m["result"], _ = json.Marshal(res)
	out, err := json.Marshal(m)
	if err != nil {
		return b, false
	}
	return out, true
}

// mcpKeyGuard holds a request to a relayed server (/mcp/<name>,
// /mcp/run/<name>) to its key's MCP list: refused when the key may not
// use the server; when it may use only some of its tools, a tools/call of
// another is answered with a JSON-RPC error and never sent, and the
// answers are passed through mcpToolsFilter. It is the writer to answer
// through, the request (its body read again), and done, to call once the
// answer is written; ok false when it answered r itself.
func mcpKeyGuard(w http.ResponseWriter, r *http.Request, server string) (_ http.ResponseWriter, _ *http.Request, done func(), ok bool) {
	who := access.Caller(r.Context())
	if !who.MCPHeld() {
		return w, r, func() {}, true
	}
	allowed, every := who.MCPServer(server)
	if !allowed {
		log.Printf("refused %s %s: gateway key %q may not use the MCP server %s", r.Method, r.URL.Path, who.KeyName, server)
		http.Error(w, keyMCPServerRefused(who, server), http.StatusForbidden)
		return nil, nil, nil, false
	}
	if every {
		return w, r, func() {}, true
	}
	return mcpToolsGuard(w, r, server,
		func(tool string) bool { return who.MCPAllows(server, tool) },
		func(tool string) string { return keyMCPToolRefused(who, server, tool) })
}

// mcpOffGuard is mcpToolsGuard for off, the server's tools the user turned
// off in the Library.
func mcpOffGuard(w http.ResponseWriter, r *http.Request, server string, off []string) (_ http.ResponseWriter, _ *http.Request, done func(), ok bool) {
	if len(off) == 0 {
		return w, r, func() {}, true
	}
	return mcpToolsGuard(w, r, server,
		func(tool string) bool { return !slices.Contains(off, tool) },
		func(tool string) string {
			return "the tool " + tool + " of the MCP server " + server + " is turned off in magpie's Library"
		})
}

// mcpToolsGuard holds r to the server's tools allows says yes to, as
// mcpKeyGuard says; refused is why another isn't run.
func mcpToolsGuard(w http.ResponseWriter, r *http.Request, server string, allows func(tool string) bool, refused func(tool string) string) (_ http.ResponseWriter, _ *http.Request, done func(), ok bool) {
	if r.Method == http.MethodPost {
		body, ok := readMCPBody(w, r, 32<<20)
		if !ok {
			return nil, nil, nil, false
		}
		// the server is sent the body as checked: one read the server could
		// read another way (a key in another case, which Go's decoder
		// matches, or a key twice) is refused
		body, msgs, err := strictMCPBody(body)
		// a message that can't be read can't be told a tool it may use
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": "parse error: the body isn't a JSON-RPC message magpie can read one way: " + err.Error()}})
			return nil, nil, nil, false
		}
		for _, m := range msgs {
			if !strings.EqualFold(m.Method, "tools/call") {
				continue
			}
			if tool := mcpCallName(m.Params); !allows(tool) {
				why := refused(tool)
				log.Printf("refused %s %s: %s", r.Method, r.URL.Path, why)
				if len(msgs) > 1 {
					http.Error(w, why, http.StatusForbidden)
					return nil, nil, nil, false
				}
				writeJSON(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32602, "message": why}})
				return nil, nil, nil, false
			}
		}
		r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	}
	f := &mcpToolsFilter{w: w, held: true, edit: func(b []byte) ([]byte, bool) { return keepTools(b, allows) }}
	return f, r, f.finish, true
}

// mcpToolsFilter writes a relayed server's answers with each tools/list's
// tools as edit makes them (keepTools: those its caller's key may not use
// left out): a JSON answer whole once written (done), an event stream
// event by event.
type mcpToolsFilter struct {
	w http.ResponseWriter
	// edit is a JSON-RPC message, or a batch of them, as it is to go, and
	// whether it changed
	edit func([]byte) ([]byte, bool)
	// held is for a caller that may not have what edit leaves out: an
	// answer that can't be read (its encoding, a message cut short or
	// longer than eventMost) isn't passed on; without it, it is, as it came
	held bool
	// mode is how the body is written, decided by its Content-Type
	mode   int
	status int
	// buf is what is held: a JSON answer, or an event stream's event not
	// yet ended, of which the bytes to seen are looked through and the
	// line not yet ended begins at line
	buf        bytes.Buffer
	seen, line int
	begun      bool // the stream's first bytes, where a BOM may be, are read
	newline    bool // the last event ended in a \r that a \n may yet follow
}

// under is the writer beneath, for what is to be found there (namesUntold).
// It is no Unwrap: what is held here is not to be written past.
func (f *mcpToolsFilter) under() http.ResponseWriter { return f.w }

// utf8BOM is what a server may begin its answer with, and a reader of it
// skips.
var utf8BOM = []byte("\xef\xbb\xbf")

const (
	mcpFilterUndecided = iota
	mcpFilterJSON
	mcpFilterEvents
	mcpFilterPass
	mcpFilterRefused
)

func (f *mcpToolsFilter) Header() http.Header { return f.w.Header() }

func (f *mcpToolsFilter) WriteHeader(code int) {
	if f.mode != mcpFilterUndecided {
		return
	}
	ct := strings.ToLower(strings.TrimSpace(f.w.Header().Get("Content-Type")))
	enc := strings.ToLower(strings.TrimSpace(f.w.Header().Get("Content-Encoding")))
	readable := enc == "" || enc == "identity"
	f.status = code
	switch {
	case !readable && !f.held:
		f.mode = mcpFilterPass
	case !readable && code != http.StatusAccepted && code != http.StatusNoContent:
		// an answer that can't be read can't be told to list only the
		// tools the key may use
		f.refuse("answered in an encoding (" + enc + ") magpie can't read")
		return
	case strings.HasPrefix(ct, "text/event-stream"):
		f.mode = mcpFilterEvents
		f.w.Header().Del("Content-Length")
	case strings.HasPrefix(ct, "application/json"), f.held:
		// a held caller's answer of any other type is read too: a server
		// that names no type, or text/plain, lists its tools all the same
		f.mode = mcpFilterJSON
		f.w.Header().Del("Content-Length")
		return
	default:
		f.mode = mcpFilterPass
	}
	f.w.WriteHeader(code)
}

// refuse answers in place of what the server did, which says why it can't
// be held to the tools the caller may use.
func (f *mcpToolsFilter) refuse(why string) {
	f.mode, f.buf = mcpFilterRefused, bytes.Buffer{}
	f.w.Header().Del("Content-Encoding")
	f.w.Header().Del("Content-Length")
	f.w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	f.w.WriteHeader(http.StatusBadGateway)
	io.WriteString(f.w, "the MCP server "+why+", so it can't hold the answer to the tools this gateway key may use\n")
}

func (f *mcpToolsFilter) Write(b []byte) (int, error) {
	if f.mode == mcpFilterUndecided {
		f.WriteHeader(http.StatusOK)
	}
	switch f.mode {
	case mcpFilterJSON, mcpFilterEvents:
		f.buf.Write(b)
		if f.mode == mcpFilterEvents {
			if err := f.events(); err != nil {
				return 0, err
			}
		}
		if f.buf.Len() > eventMost {
			if err := f.tooLong(); err != nil {
				return 0, err
			}
		}
		return len(b), nil
	case mcpFilterRefused:
		return len(b), nil
	}
	return f.w.Write(b)
}

var errMCPTooLong = errors.New("a message of the MCP server is longer than magpie holds")

// tooLong gives up on a message longer than eventMost: a held caller isn't
// given it, another gets it and what follows as they come.
func (f *mcpToolsFilter) tooLong() error {
	switch {
	case !f.held:
		if f.mode == mcpFilterJSON {
			f.w.WriteHeader(f.status)
		}
		held := f.buf.Bytes()
		f.mode, f.buf = mcpFilterPass, bytes.Buffer{}
		_, err := f.w.Write(held)
		return err
	case f.mode == mcpFilterJSON:
		f.refuse("answered with a message longer than magpie holds")
	default:
		f.mode, f.buf = mcpFilterRefused, bytes.Buffer{}
	}
	log.Printf("mcp: %v", errMCPTooLong)
	return errMCPTooLong
}

// events writes each event of the stream that has ended. A line ends in
// \n, \r\n or \r, and an event at an empty one, as an event stream's
// readers have it.
func (f *mcpToolsFilter) events() error {
	if !f.begun {
		if b := f.buf.Bytes(); len(b) < len(utf8BOM) && bytes.HasPrefix(utf8BOM, b) {
			return nil
		}
		f.begun = true
		if bytes.HasPrefix(f.buf.Bytes(), utf8BOM) {
			f.buf.Next(len(utf8BOM))
		}
	}
	for {
		b := f.buf.Bytes()
		if f.newline && len(b) > 0 {
			f.newline = false
			if b[0] == '\n' {
				if _, err := f.w.Write(f.buf.Next(1)); err != nil {
					return err
				}
				continue
			}
		}
		n := bytes.IndexAny(b[f.seen:], "\r\n")
		if n < 0 {
			f.seen = len(b)
			return nil
		}
		at := f.seen + n
		empty, end := at == f.line, at+1
		if b[at] == '\r' {
			switch {
			case end < len(b) && b[end] == '\n':
				end++
			case end == len(b) && !empty:
				f.seen = at // its \n may come yet
				return nil
			case end == len(b):
				f.newline = true
			}
		}
		if f.seen, f.line = end, end; !empty {
			continue
		}
		f.seen, f.line = 0, 0
		if err := f.event(f.buf.Next(end)); err != nil {
			return err
		}
	}
}

// event writes ev, an event with the empty line that ends it, its data's
// tools edited.
func (f *mcpToolsFilter) event(ev []byte) error {
	var data, rest, end []byte
	some := false
	for b := ev; len(b) > 0; {
		n := len(b)
		if i := bytes.IndexAny(b, "\r\n"); i >= 0 {
			if n = i + 1; b[i] == '\r' && n < len(b) && b[n] == '\n' {
				n++
			}
		}
		line := bytes.TrimRight(b[:n], "\r\n")
		if len(line) == 0 {
			end = b[:n]
		}
		b = b[n:]
		v, ok := bytes.CutPrefix(line, []byte("data:"))
		if !ok {
			if len(line) > 0 {
				rest = append(append(rest, line...), '\n')
			}
			continue
		}
		if some {
			data = append(data, '\n')
		}
		data, some = append(data, bytes.TrimPrefix(v, []byte(" "))...), true
	}
	if some {
		kept, changed := f.edit(data)
		switch {
		case changed:
			ev = slices.Concat(rest, []byte("data: "), kept, []byte("\n"), end)
		case f.held && cutMessage(data):
			return nil
		}
	}
	_, err := f.w.Write(ev)
	return err
}

// cutMessage is whether b is JSON that doesn't parse: a message cut short,
// whose tools can't be told.
func cutMessage(b []byte) bool {
	b = bytes.TrimSpace(bytes.TrimPrefix(b, utf8BOM))
	return len(b) > 0 && (b[0] == '{' || b[0] == '[') && !json.Valid(b)
}

func (f *mcpToolsFilter) Flush() {
	if f.mode == mcpFilterJSON || f.mode == mcpFilterRefused {
		return
	}
	if fl, ok := f.w.(http.Flusher); ok {
		fl.Flush()
	}
}

// finish writes what is held: a JSON answer, edited, or the end of a stream
// that stopped mid-event, edited as a whole event is.
func (f *mcpToolsFilter) finish() {
	switch f.mode {
	case mcpFilterJSON:
		out, changed := f.edit(f.buf.Bytes())
		if f.held && !changed && cutMessage(out) {
			f.refuse("answered with a message magpie can't read whole")
			return
		}
		f.w.WriteHeader(f.status)
		f.w.Write(out)
	case mcpFilterEvents:
		if f.buf.Len() > 0 {
			f.event(f.buf.Bytes())
		}
	}
}

// mcpEnvelopeKeys and mcpParamsKeys are the keys a relayed message is
// read by: the JSON-RPC envelope's, and a tools/call's params'.
var (
	mcpEnvelopeKeys = []string{"jsonrpc", "id", "method", "params", "result", "error"}
	mcpParamsKeys   = []string{"name", "arguments"}
)

// strictMCPBody is body, a JSON-RPC message or a batch of them, written
// again from what magpie read of it, and the messages read. Go's decoder
// matches a key in any case and keeps a key's last value, while a relayed
// server reads keys as written and may keep the first: so a key that is
// one of the envelope's or params' in another case is refused, and a key
// given twice reaches the server once, with the value magpie checked.
func strictMCPBody(body []byte) ([]byte, []mcpMessage, error) {
	t := bytes.TrimSpace(body)
	if len(t) > 0 && t[0] == '[' {
		var raws []json.RawMessage
		if err := json.Unmarshal(t, &raws); err != nil {
			return nil, nil, err
		}
		if len(raws) == 0 {
			return nil, nil, errors.New("an empty batch")
		}
		msgs := make([]mcpMessage, len(raws))
		for i, raw := range raws {
			out, m, err := strictMCPMessage(raw)
			if err != nil {
				return nil, nil, err
			}
			raws[i], msgs[i] = out, m
		}
		out, err := json.Marshal(raws)
		return out, msgs, err
	}
	out, m, err := strictMCPMessage(t)
	if err != nil {
		return nil, nil, err
	}
	return out, []mcpMessage{m}, nil
}

func strictMCPMessage(raw []byte) (json.RawMessage, mcpMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, mcpMessage{}, err
	}
	if m == nil {
		return nil, mcpMessage{}, errors.New("a message that is null")
	}
	if err := exactKeys(m, mcpEnvelopeKeys); err != nil {
		return nil, mcpMessage{}, err
	}
	var msg mcpMessage
	if v, ok := m["method"]; ok {
		if err := json.Unmarshal(v, &msg.Method); err != nil {
			return nil, mcpMessage{}, errors.New("a method that isn't a string")
		}
	}
	if p := bytes.TrimSpace(m["params"]); len(p) > 0 && p[0] == '{' {
		var pm map[string]json.RawMessage
		if err := json.Unmarshal(p, &pm); err != nil {
			return nil, mcpMessage{}, err
		}
		if err := exactKeys(pm, mcpParamsKeys); err != nil {
			return nil, mcpMessage{}, err
		}
		if v, ok := pm["name"]; ok {
			var name string
			if err := json.Unmarshal(v, &name); err != nil {
				return nil, mcpMessage{}, errors.New("a tool name that isn't a string")
			}
		}
		out, err := json.Marshal(pm)
		if err != nil {
			return nil, mcpMessage{}, err
		}
		m["params"] = out
	} else if strings.EqualFold(msg.Method, "tools/call") {
		return nil, mcpMessage{}, errors.New("a tools/call whose params aren't an object")
	}
	msg.ID, msg.Params = m["id"], m["params"]
	out, err := json.Marshal(m)
	if err != nil {
		return nil, mcpMessage{}, err
	}
	return out, msg, nil
}

// exactKeys refuses a key of m that is one of keys in another case (as
// Go's decoder, and so mcpMessage, would read it).
func exactKeys(m map[string]json.RawMessage, keys []string) error {
	for k := range m {
		for _, want := range keys {
			if k != want && strings.EqualFold(k, want) {
				return fmt.Errorf("the key %q, which could be read as %q", k, want)
			}
		}
	}
	return nil
}
