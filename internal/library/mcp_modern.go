package library

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/tooldefaults"
)

// MCP 2026-07-28 has no initialize. Every request carries its protocol
// version and the client's capabilities in _meta, server/discover stands
// for the handshake, there are no sessions, and a server asks the client
// for input in a tool's result (input_required) rather than in a request
// of its own. magpie opens a server with initialize, as every server
// before that version takes, and turns to server/discover when initialize
// is refused (openServer): spec basic/transports/stdio.mdx and
// streamable-http.mdx, "Backward Compatibility". A server found to speak
// only the new versions is remembered as one (eras), and opened with
// server/discover from then on.

const (
	metaProtocolVersion    = "io.modelcontextprotocol/protocolVersion"
	metaClientCapabilities = "io.modelcontextprotocol/clientCapabilities"
	metaClientInfo         = "io.modelcontextprotocol/clientInfo"
	metaServerInfo         = "io.modelcontextprotocol/serverInfo"

	// the errors of the versions with no initialize (spec basic/index.mdx)
	codeHeaderMismatch     = -32020
	codeMissingCapability  = -32021
	codeUnsupportedVersion = -32022
)

// modernVersions are the versions with no initialize that magpie speaks.
var modernVersions = []string{"2026-07-28"}

// newestModern is the newest of named that magpie speaks, "" for none.
func newestModern(named []string) string {
	best := ""
	for _, v := range named {
		if slices.Contains(modernVersions, v) && v > best {
			best = v
		}
	}
	return best
}

func clientInfo() map[string]any {
	return map[string]any{"name": "magpie", "version": gateway.Version}
}

// modern is a server opened at a version with no initialize: what each
// request tells it of magpie, and what it said of itself.
type modern struct {
	version string
	caps    any
	client  any
	// result is what it said of itself (server/discover), as initialize's
	// result says it: protocolVersion, capabilities, serverInfo and
	// instructions
	result json.RawMessage
	// listens are the subscriptions/listen filters its capabilities offer
	listens map[string]bool
}

func (md *modern) meta() map[string]any {
	return map[string]any{metaProtocolVersion: md.version, metaClientCapabilities: md.caps, metaClientInfo: md.client}
}

// params is params with md's _meta laid over any _meta it has (a progress
// token stays).
func (md *modern) params(params any) map[string]json.RawMessage {
	p := map[string]json.RawMessage{}
	if params != nil {
		b, _ := json.Marshal(params)
		_ = json.Unmarshal(b, &p)
		if p == nil {
			p = map[string]json.RawMessage{}
		}
	}
	meta := map[string]json.RawMessage{}
	_ = json.Unmarshal(p["_meta"], &meta)
	if meta == nil {
		meta = map[string]json.RawMessage{}
	}
	for k, v := range md.meta() {
		meta[k], _ = json.Marshal(v)
	}
	p["_meta"], _ = json.Marshal(meta)
	return p
}

// body is a message with md's _meta in its params, when it is a request;
// a notification or an answer is as it was.
func (md *modern) body(b []byte) []byte {
	var m map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil || len(m["method"]) == 0 || len(m["id"]) == 0 || string(m["id"]) == "null" {
		return b
	}
	var params any
	if len(m["params"]) > 0 && string(m["params"]) != "null" {
		params = m["params"]
	}
	m["params"], _ = json.Marshal(md.params(params))
	out, err := json.Marshal(m)
	if err != nil {
		return b
	}
	return out
}

// listen is the subscriptions/listen request for the notifications md's
// server offers, nil when it offers none (spec basic/patterns/subscriptions.mdx).
func (md *modern) listen(id any) []byte {
	if len(md.listens) == 0 {
		return nil
	}
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": "subscriptions/listen", "params": md.params(map[string]any{"notifications": md.listens})})
	return b
}

// discovered is server/discover's result (spec schema DiscoverResult).
type discovered struct {
	Supported    []string                   `json:"supportedVersions"`
	Capabilities json.RawMessage            `json:"capabilities"`
	Instructions string                     `json:"instructions"`
	Meta         map[string]json.RawMessage `json:"_meta"`
}

func (o opening) modernAt(v string, d discovered) *modern {
	md := &modern{version: v, caps: o.caps, client: o.client}
	r := map[string]any{"protocolVersion": v, "capabilities": json.RawMessage("{}")}
	if len(d.Capabilities) > 0 && string(d.Capabilities) != "null" {
		r["capabilities"] = d.Capabilities
	}
	if si := d.Meta[metaServerInfo]; len(si) > 0 {
		r["serverInfo"] = si
	}
	if d.Instructions != "" {
		r["instructions"] = d.Instructions
	}
	md.result, _ = json.Marshal(r)
	var caps map[string]struct {
		ListChanged bool `json:"listChanged"`
	}
	_ = json.Unmarshal(d.Capabilities, &caps)
	for what, filter := range map[string]string{"tools": "toolsListChanged", "prompts": "promptsListChanged", "resources": "resourcesListChanged"} {
		if caps[what].ListChanged {
			if md.listens == nil {
				md.listens = map[string]bool{}
			}
			md.listens[filter] = true
		}
	}
	return md
}

// eras are the servers found to speak only versions with no initialize,
// by their key (opening.key), and the version they were opened at: the
// spec's clients "SHOULD cache the result for the lifetime of the server
// process (stdio) or origin (HTTP) ... re-probing if the cached assumption
// later fails" (basic/versioning.mdx).
var eras = struct {
	sync.Mutex
	m map[string]string
}{m: map[string]string{}}

func eraOf(key string) string {
	if key == "" {
		return ""
	}
	eras.Lock()
	defer eras.Unlock()
	return eras.m[key]
}

func setEra(key, v string) {
	if key == "" {
		return
	}
	eras.Lock()
	defer eras.Unlock()
	if v == "" {
		delete(eras.m, key)
	} else {
		eras.m[key] = v
	}
}

// stdioKey is a command's key among eras: what it runs, and where.
func stdioKey(s *Server, distro string) string {
	command, args, env := launchCmd(s, distro)
	b, _ := json.Marshal([]any{distro, command, args, env})
	return "stdio " + string(b)
}

// opening is how a client of magpie's opens a server.
type opening struct {
	// key is the server's among eras, "" not to remember it
	key string
	// again: initialize is asked again at a version the server names
	// (versionAsked)
	again bool
	// initAt is initialize's params at version v
	initAt func(v string) any
	// caps and client are what each request tells a server of the
	// versions with no initialize of magpie (_meta)
	caps, client any
}

func (o opening) meta(v string) map[string]any {
	return map[string]any{metaProtocolVersion: v, metaClientCapabilities: o.caps, metaClientInfo: o.client}
}

// askFn sends method with params under id (a client may use its own)
// and is the reply, or why there is none.
type askFn func(ctx context.Context, id int, method string, params any) (*rpcMsg, *ServerHealth)

// opened is a server opened: initialize's reply and the version it was
// asked at, or, for a server of the versions with no initialize, md.
type opened struct {
	init  *rpcMsg
	asked string
	md    *modern
}

// The ids server/discover is asked under: after initialize's (1 and
// initAgainID), as one id is used once on a connection.
const (
	discoverID      = 1001
	discoverAgainID = 1002
)

// probeWait is how long server/discover is given after initialize was
// refused: a server of the versions before 2026-07-28 may not answer it
// at all (stdio.mdx: "or not at all"), and is then taken as one.
var probeWait = 10 * time.Second

// openServer opens a server: with initialize, as every server before
// 2026-07-28 takes, and with server/discover when initialize is refused
// in a way a server of the versions after may refuse it (worthProbe). A
// server remembered as one of those (eras) is asked server/discover
// first, and initialize when that fails.
func openServer(ctx context.Context, o opening, ask askFn) (opened, *ServerHealth) {
	if eraOf(o.key) != "" {
		md, h := o.discover(ctx, ask)
		if md != nil {
			return opened{md: md}, nil
		}
		if h != nil && h.Why == "timeout" && ctx.Err() != nil {
			return opened{}, h
		}
		// not one now (its command or address serves another server):
		// opened as any other
		setEra(o.key, "")
	}
	stepTo(ctx, "initialize")
	asked := mcpProtocol
	m, h := ask(ctx, 1, "initialize", o.initAt(mcpProtocol))
	if v := versionAsked(m, mcpProtocol); o.again && v != "" && h == nil {
		m, h = ask(ctx, initAgainID, "initialize", o.initAt(v))
		asked = v
	}
	if h == nil && m.Error == nil {
		return opened{init: m, asked: asked}, nil
	}
	if h != nil && !worthProbe(h) {
		return opened{}, h
	}
	md, mh := o.discover(ctx, ask)
	if md != nil {
		setEra(o.key, md.version)
		return opened{md: md}, nil
	}
	if mh != nil && (mh.Why != "timeout" || ctx.Err() != nil) {
		return opened{}, mh
	}
	if m != nil && m.Error != nil && (h == nil || statelessOnly(m) != nil) {
		return opened{}, initError(m)
	}
	return opened{}, h
}

// worthProbe is whether a refused initialize may be a server of the
// versions with no initialize refusing it: over HTTP, a 4xx
// (streamable-http.mdx: "rejected ... with 400 Bad Request"; an unknown
// method is 404) other than a sign-in's, a timeout's or a rate limit's.
// A JSON-RPC error over stdio, or in a 2xx, is one too (the caller's).
func worthProbe(h *ServerHealth) bool {
	return h.Why == "http" && h.Code/100 == 4 && h.Code != 408 && h.Code != 429
}

// discover asks the server what it is (server/discover): md when it
// speaks a version magpie speaks; h when it speaks only versions with no
// initialize that magpie doesn't, or refused magpie in its versions'
// words; neither when it isn't such a server ("The fallback MUST NOT be
// keyed to one specific error code", stdio.mdx).
func (o opening) discover(ctx context.Context, ask askFn) (*modern, *ServerHealth) {
	stepTo(ctx, "server/discover")
	pctx, cancel := context.WithTimeout(ctx, probeWait)
	defer cancel()
	v := modernVersions[len(modernVersions)-1]
	for try := 0; try < 2; try++ {
		m, h := ask(pctx, discoverID+try, "server/discover", map[string]any{"_meta": o.meta(v)})
		if m == nil {
			if h != nil && h.Why == "timeout" && ctx.Err() != nil {
				return nil, h
			}
			return nil, nil
		}
		if m.Error == nil {
			var d discovered
			if json.Unmarshal(m.Result, &d) != nil || len(d.Supported) == 0 {
				return nil, nil
			}
			if !slices.Contains(d.Supported, v) {
				if v = newestModern(d.Supported); v == "" {
					return nil, onlyNewer(d.Supported)
				}
			}
			return o.modernAt(v, d), nil
		}
		switch m.Error.Code {
		case codeUnsupportedVersion:
			named := versionsNamed(m)
			w := newestModern(named)
			if w != "" && w != v && try == 0 {
				v = w
				continue
			}
			if w != "" {
				// it refuses the version it names as its own
				h := failed("protocol", "server/discover: "+m.Error.Message)
				return nil, &h
			}
			return nil, onlyNewer(named)
		case codeHeaderMismatch, codeMissingCapability:
			h := failed("protocol", "server/discover: "+m.Error.Message)
			return nil, &h
		}
		return nil, nil
	}
	return nil, nil
}

// onlyNewer is the health of a server whose versions are all ones with
// no initialize, none of which magpie speaks; nil when it names one with
// initialize, or none.
func onlyNewer(named []string) *ServerHealth {
	named = slices.DeleteFunc(slices.Clone(named), func(v string) bool { return !isProtocolVersion(v) })
	if len(named) == 0 || slices.ContainsFunc(named, func(v string) bool { return v < statelessFrom }) {
		return nil
	}
	h := failed("version", strings.Join(named, ", "))
	return &h
}

// ---- a tool asking for input (spec basic/patterns/mrtr.mdx) -----------------

// maxInputRounds is how many times a call is asked again with what its
// server asked for before magpie gives up on it.
const maxInputRounds = 8

// maxInputs is how many questions one round of a call may ask: each is put
// to the user, one after another.
const maxInputs = 32

// inputRequired is a result that asks for input before the server goes
// on: the requests to answer, by key, and the state to send back.
type inputRequired struct {
	ResultType    string `json:"resultType"`
	InputRequests map[string]struct {
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	} `json:"inputRequests"`
	RequestState *string `json:"requestState"`
}

// tooMany is why r isn't put to anyone, nil when it may be.
func (r *inputRequired) tooMany() error {
	if n := len(r.InputRequests); n > maxInputs {
		return fmt.Errorf("it asks for %d things at once, and magpie asks for %d at most", n, maxInputs)
	}
	return nil
}

// inputRequiredOf is result's request for input, nil for a result that is
// complete.
func inputRequiredOf(result json.RawMessage) *inputRequired {
	if !bytes.Contains(result, []byte("input_required")) {
		return nil
	}
	var r inputRequired
	if json.Unmarshal(result, &r) != nil || r.ResultType != "input_required" {
		return nil
	}
	return &r
}

// asBefore is a complete result as the versions with initialize shape it,
// for a client of those versions: without resultType, which they don't
// have, and without the serverInfo the server repeats in each result's
// _meta (spec basic/patterns/mrtr.mdx, server/discover.mdx), which the
// client was told once, at initialize. Anything else stays as it came.
func asBefore(result json.RawMessage) json.RawMessage {
	if !bytes.Contains(result, []byte(`"resultType"`)) && !bytes.Contains(result, []byte(metaServerInfo)) {
		return result
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(result, &m) != nil {
		return result
	}
	delete(m, "resultType")
	if raw, ok := m["_meta"]; ok {
		var meta map[string]json.RawMessage
		if json.Unmarshal(raw, &meta) == nil {
			delete(meta, metaServerInfo)
			if len(meta) == 0 {
				delete(m, "_meta")
			} else if b, err := json.Marshal(meta); err == nil {
				m["_meta"] = b
			}
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		return result
	}
	return b
}

// again is params to ask the call again with: the answers to what it
// asked (inputResponses) and its state (requestState), each left out
// when there is none.
func (r *inputRequired) again(params map[string]any, answers map[string]json.RawMessage) map[string]any {
	p := make(map[string]any, len(params)+2)
	for k, v := range params {
		if k != "inputResponses" && k != "requestState" {
			p[k] = v
		}
	}
	if len(answers) > 0 {
		p["inputResponses"] = answers
	}
	if r.RequestState != nil {
		p["requestState"] = *r.RequestState
	}
	return p
}

// answer asks the agent of the call ctx is of what the server asked for:
// the router asks an agent elicitation/create (gateway.HubAsked), and
// declares nothing else (hubInitParamsAt).
func (r *inputRequired) answer(ctx context.Context) (map[string]json.RawMessage, error) {
	if len(r.InputRequests) == 0 {
		return nil, nil
	}
	if err := r.tooMany(); err != nil {
		return nil, err
	}
	n := notesOf(ctx)
	keys := make([]string, 0, len(r.InputRequests))
	for k := range r.InputRequests {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := map[string]json.RawMessage{}
	for _, k := range keys {
		q := r.InputRequests[k]
		if !slices.Contains(gateway.HubAsked, q.Method) {
			return nil, fmt.Errorf("it asks for %s, which magpie's hub doesn't offer", q.Method)
		}
		if n == nil || n.ask == nil {
			return nil, fmt.Errorf("it asks the user a question (%s), and this agent can't be asked one", q.Method)
		}
		res, rpcErr, err := n.ask(n.ctx, q.Method, q.Params)
		switch {
		case err != nil:
			return nil, errors.New("magpie's hub couldn't ask the agent " + q.Method + ": " + err.Error())
		case len(rpcErr) > 0:
			var e struct {
				Message string `json:"message"`
			}
			_ = json.Unmarshal(rpcErr, &e)
			return nil, errors.New("the agent didn't answer " + q.Method + ": " + e.Message)
		}
		if len(res) == 0 {
			res = json.RawMessage("{}")
		}
		out[k] = res
	}
	return out, nil
}

// ---- HTTP headers (spec basic/transports/streamable-http.mdx) ---------------

// headerParam is a tool argument a server takes as a header too
// (x-mcp-header): Mcp-Param-<name>, from the value at path.
type headerParam struct {
	name string
	path []string
}

// schemaKeys are the JSON Schema keywords whose values are schemas, or
// lists of them: an x-mcp-header under any of them isn't
// reached through properties alone.
var schemaKeys = map[string]bool{
	"items": true, "prefixItems": true, "additionalItems": true, "contains": true,
	"additionalProperties": true, "propertyNames": true,
	"unevaluatedProperties": true, "unevaluatedItems": true,
	"oneOf": true, "anyOf": true, "allOf": true, "not": true,
	"if": true, "then": true, "else": true,
}

// schemaMaps are the keywords whose value maps names to schemas, none of
// them reached through properties alone either.
var schemaMaps = map[string]bool{
	"$defs": true, "definitions": true, "patternProperties": true,
	"dependentSchemas": true, "dependencies": true,
}

// How far into a tool's schema an argument sent as a header too may be, how
// many such one tool may have, what all of a server's may take (headersSize)
// and how long a schema with any may be. A schema is the server's word: one
// nested thousands deep with a header at each level was kept as the square
// of its depth.
const (
	headerDeep       = 16
	headersMost      = 64
	headersMostHeld  = 4 << 20
	headerSchemaMost = 1 << 20
)

// headersSize is about what a tool's headers take in memory.
func headersSize(tool string, hp []headerParam) int {
	if len(hp) == 0 {
		return 0
	}
	n := 64 + len(tool)
	for _, p := range hp {
		n += 64 + len(p.name)
		for _, k := range p.path {
			n += 16 + len(k)
		}
	}
	return n
}

// headerParamsOf are the x-mcp-header annotations of a tool's inputSchema,
// or why the tool is invalid: "Clients using the Streamable HTTP transport
// MUST reject tool definitions where any x-mcp-header value violates
// these constraints".
func headerParamsOf(schema json.RawMessage) ([]headerParam, error) {
	if !bytes.Contains(schema, []byte("x-mcp-header")) {
		return nil, nil
	}
	if len(schema) > headerSchemaMost {
		return nil, fmt.Errorf("its inputSchema, with an x-mcp-header, is over %d KB", headerSchemaMost>>10)
	}
	var root any
	if json.Unmarshal(schema, &root) != nil {
		return nil, nil
	}
	var out []headerParam
	seen := map[string]bool{}
	var walk func(node any, path []string, reached bool) error
	walk = func(node any, path []string, reached bool) error {
		switch n := node.(type) {
		case []any:
			for _, v := range n {
				if err := walk(v, path, false); err != nil {
					return err
				}
			}
		case map[string]any:
			if hv, ok := n["x-mcp-header"]; ok {
				if !reached || len(path) == 0 {
					return errors.New("an x-mcp-header isn't reached through properties alone")
				}
				name, _ := hv.(string)
				if !isToken(name) {
					return fmt.Errorf("x-mcp-header %v isn't a header name", hv)
				}
				if seen[strings.ToLower(name)] {
					return fmt.Errorf("x-mcp-header %s is used twice", name)
				}
				if len(path) > headerDeep || len(out) == headersMost {
					return fmt.Errorf("x-mcp-header %s is more than %d levels in, or one of more than %d", name, headerDeep, headersMost)
				}
				seen[strings.ToLower(name)] = true
				if !headerType(n["type"]) {
					return fmt.Errorf("x-mcp-header %s is on a property that isn't a string, an integer or a boolean", name)
				}
				out = append(out, headerParam{name: name, path: slices.Clone(path)})
			}
			keys := make([]string, 0, len(n))
			for k := range n {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				v := n[k]
				switch {
				case k == "properties":
					props, _ := v.(map[string]any)
					names := make([]string, 0, len(props))
					for p := range props {
						names = append(names, p)
					}
					sort.Strings(names)
					for _, p := range names {
						to := path
						if len(to) <= headerDeep {
							to = append(slices.Clip(path), p)
						}
						if err := walk(props[p], to, reached); err != nil {
							return err
						}
					}
				case schemaMaps[k]:
					m, _ := v.(map[string]any)
					for _, sub := range m {
						if err := walk(sub, path, false); err != nil {
							return err
						}
					}
				case schemaKeys[k] || strings.HasPrefix(k, "$ref"):
					if err := walk(v, path, false); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	if err := walk(root, nil, true); err != nil {
		return nil, err
	}
	return out, nil
}

// headerType is whether a schema's type is one a header may carry:
// integer, string or boolean ("number" is not permitted), alone or with
// null.
func headerType(t any) bool {
	ok := func(s string) bool { return s == "string" || s == "integer" || s == "boolean" }
	switch t := t.(type) {
	case string:
		return ok(t)
	case []any:
		n := 0
		for _, x := range t {
			s, _ := x.(string)
			if s == "null" {
				continue
			}
			if !ok(s) {
				return false
			}
			n++
		}
		return n == 1
	}
	return false
}

// isToken is whether s is an HTTP field name (RFC 9110 1*tchar).
func isToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0:
		default:
			return false
		}
	}
	return true
}

// argHeader is the header value of the argument at path, false when
// there is none: absent, null, or not of a type a header carries.
func argHeader(args json.RawMessage, path []string) (string, bool) {
	cur := args
	for _, p := range path {
		var m map[string]json.RawMessage
		if json.Unmarshal(cur, &m) != nil {
			return "", false
		}
		v, ok := m[p]
		if !ok {
			return "", false
		}
		cur = v
	}
	return tooldefaults.HeaderValue(cur)
}

// modernHeaders are the headers a request at a version with no initialize
// carries (streamable-http.mdx, "Standard Request Headers"): its version,
// method and name, and for a tool's call the arguments its server takes
// as headers (params, by tool); nil for a message of an older version.
func modernHeaders(body []byte, params map[string][]headerParam) map[string]string {
	var m struct {
		Method string `json:"method"`
		Params struct {
			Name      *string         `json:"name"`
			URI       *string         `json:"uri"`
			Arguments json.RawMessage `json:"arguments"`
			Meta      struct {
				Version string `json:"io.modelcontextprotocol/protocolVersion"`
			} `json:"_meta"`
		} `json:"params"`
	}
	if json.Unmarshal(body, &m) != nil || m.Params.Meta.Version == "" {
		return nil
	}
	h := map[string]string{"MCP-Protocol-Version": m.Params.Meta.Version}
	if m.Method != "" {
		h["Mcp-Method"] = m.Method
	}
	switch {
	case (m.Method == "tools/call" || m.Method == "prompts/get") && m.Params.Name != nil:
		h["Mcp-Name"] = tooldefaults.HeaderText(*m.Params.Name)
	case m.Method == "resources/read" && m.Params.URI != nil:
		h["Mcp-Name"] = tooldefaults.HeaderText(*m.Params.URI)
	}
	if m.Method == "tools/call" && m.Params.Name != nil {
		for _, p := range params[*m.Params.Name] {
			if v, ok := argHeader(m.Params.Arguments, p.path); ok {
				h["Mcp-Param-"+p.name] = v
			}
		}
	}
	return h
}

// methodOf is a message's method, "" for a reply.
func methodOf(body []byte) string {
	var m struct {
		Method string `json:"method"`
	}
	_ = json.Unmarshal(body, &m)
	return m.Method
}
