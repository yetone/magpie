// Package tooldefaults fills in the arguments a call of an MCP tool left
// out with the ones the user keeps for the tool in the Library (rigentei on
// X): a search tool told once to answer in JSON does so for every agent
// whose call goes through magpie. The library keeps them (its Server's
// ToolDefaults); the MCP hub and every route of the gateway that passes a
// call on fill them here.
package tooldefaults

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/tidwall/gjson"
)

// Tools are a server's defaults: by the tool's name, then the argument's.
// A null is an argument with no value (a backup made without keys leaves
// one): it is never filled in.
type Tools map[string]map[string]json.RawMessage

const (
	maxName  = 128
	maxValue = 64 << 10
)

// Clean is t as it is kept: names trimmed, each value one line of JSON, no
// tool with nothing set; or what in it can't be a default. The error names
// the argument, never its value, which may be private. Nil stays nil: none
// were said, which isn't none to be kept.
func (t Tools) Clean() (Tools, error) {
	if t == nil {
		return nil, nil
	}
	out := Tools{}
	for tool, args := range t {
		name, err := cleanName(tool, "a tool's name")
		if err != nil {
			return nil, err
		}
		for arg, v := range args {
			key, err := cleanName(arg, "an argument's name")
			if err != nil {
				return nil, err
			}
			if len(bytes.TrimSpace(v)) == 0 {
				continue
			}
			line := compact(v)
			if line == nil {
				return nil, fmt.Errorf("the default of %s's %s isn't JSON", name, key)
			}
			if len(line) > maxValue {
				return nil, fmt.Errorf("the default of %s's %s is over %d KB", name, key, maxValue>>10)
			}
			if out[name] == nil {
				out[name] = map[string]json.RawMessage{}
			}
			out[name][key] = line
		}
	}
	return out, nil
}

func cleanName(n, what string) (string, error) {
	n = strings.TrimSpace(n)
	if n == "" || strings.ContainsAny(n, "\r\n\x00") || utf8.RuneCountInString(n) > maxName {
		return "", fmt.Errorf("%q isn't %s", n, what)
	}
	return n, nil
}

// compact is raw on one line, nil when it isn't JSON.
func compact(raw []byte) json.RawMessage {
	var b bytes.Buffer
	if json.Compact(&b, raw) != nil {
		return nil
	}
	return b.Bytes()
}

// Blank is t with the value of each argument secret names taken away, its
// name left (null), as a backup without keys leaves a server's env.
func (t Tools) Blank(secret func(string) bool) Tools {
	return t.each(func(_, arg string, v json.RawMessage) json.RawMessage {
		if secret(arg) {
			return json.RawMessage("null")
		}
		return v
	})
}

// Filled is t with what Blank took away put back from have.
func (t Tools) Filled(have Tools, secret func(string) bool) Tools {
	return t.each(func(tool, arg string, v json.RawMessage) json.RawMessage {
		if h := have[tool][arg]; isNull(v) && len(h) > 0 && secret(arg) {
			return h
		}
		return v
	})
}

func (t Tools) each(f func(tool, arg string, v json.RawMessage) json.RawMessage) Tools {
	if t == nil {
		return nil
	}
	out := Tools{}
	for tool, args := range t {
		out[tool] = map[string]json.RawMessage{}
		for arg, v := range args {
			out[tool][arg] = f(tool, arg, v)
		}
	}
	return out
}

func isNull(v json.RawMessage) bool { return string(bytes.TrimSpace(v)) == "null" }

// ---- what a tool takes --------------------------------------------------------

// Arg is one argument of a tool, as its inputSchema says.
type Arg struct {
	Name string `json:"name"`
	// Types are the JSON types it takes, none when the schema doesn't say
	// in a way magpie reads: any value then
	Types    []string          `json:"types,omitempty"`
	Enum     []json.RawMessage `json:"enum,omitempty"`
	Required bool              `json:"required,omitempty"`
	// Default is what the server says it takes when the argument is left
	// out, for the page to show; magpie never sends it
	Default json.RawMessage `json:"default,omitempty"`
	// Header is the header a client of the MCP versions with no initialize
	// sends the argument in too (x-mcp-header)
	Header string `json:"-"`
}

// Args are the arguments a tool takes. Open is whether it may take others
// than those: its schema says so, or isn't known.
type Args struct {
	Args []Arg `json:"args,omitempty"`
	Open bool  `json:"open,omitempty"`
}

// Unknown are the arguments of a tool whose schema magpie hasn't seen.
var Unknown = Args{Open: true}

const (
	maxArgs    = 100
	maxEnum    = 100
	maxDefault = 80
)

// Parse reads a tool's inputSchema.
func Parse(schema json.RawMessage) Args {
	root := gjson.ParseBytes(schema)
	if !json.Valid(schema) || !root.IsObject() {
		return Unknown
	}
	props, extra := root.Get("properties"), root.Get("additionalProperties")
	// a schema with other parts (allOf, a $ref) may name more there. One
	// that lists its properties and says nothing else is taken to have only
	// those, so an argument renamed since is told, though JSON Schema would
	// let any through
	out := Args{Open: !props.IsObject() || extra.IsObject() || extra.Bool()}
	for _, k := range []string{"allOf", "anyOf", "oneOf", "if", "$ref", "patternProperties"} {
		out.Open = out.Open || root.Get(k).Exists()
	}
	required := map[string]bool{}
	for _, r := range root.Get("required").Array() {
		required[r.String()] = true
	}
	props.ForEach(func(k, v gjson.Result) bool {
		if len(out.Args) == maxArgs {
			out.Open = true
			return false
		}
		a := Arg{Name: k.String(), Required: required[k.String()]}
		a.Types, a.Enum = takes(root, v, 0)
		if len(a.Enum) > maxEnum {
			a.Enum = nil
		}
		if d := v.Get("default"); d.Exists() && d.Type != gjson.Null && len(d.Raw) <= maxDefault {
			a.Default = compact([]byte(d.Raw))
		}
		if h := v.Get("x-mcp-header"); h.Type == gjson.String {
			a.Header = h.String()
		}
		out.Args = append(out.Args, a)
		return true
	})
	return out
}

// takes are the types and the values the schema of one argument lets
// through; none for what magpie can't tell, which is then anything.
func takes(root, s gjson.Result, depth int) (types []string, enum []json.RawMessage) {
	if !s.IsObject() || depth > 8 {
		return nil, nil
	}
	if ref := s.Get("$ref"); ref.Exists() {
		return takes(root, local(root, ref.String()), depth+1)
	}
	switch t := s.Get("type"); {
	case t.Type == gjson.String:
		types = []string{t.String()}
	case t.IsArray():
		for _, x := range t.Array() {
			types = append(types, x.String())
		}
	}
	if c := s.Get("const"); c.Exists() {
		enum = []json.RawMessage{compact([]byte(c.Raw))}
	} else if e := s.Get("enum"); e.IsArray() {
		for _, x := range e.Array() {
			enum = append(enum, compact([]byte(x.Raw)))
		}
	}
	for _, k := range []string{"anyOf", "oneOf"} {
		if parts := s.Get(k).Array(); len(parts) > 0 {
			ts, es := union(root, parts, depth+1)
			if types == nil {
				types = ts
			}
			if enum == nil {
				enum = es
			}
		}
	}
	// a single one is how some generators put a description beside a $ref
	if all := s.Get("allOf").Array(); len(all) == 1 && types == nil && enum == nil {
		return takes(root, all[0], depth+1)
	}
	return types, enum
}

// union is what any of the schemas lets through: types only when each says
// its own, values only when each but null lists its own.
func union(root gjson.Result, parts []gjson.Result, depth int) (types []string, enum []json.RawMessage) {
	typed, listed := true, true
	for _, s := range parts {
		ts, es := takes(root, s, depth)
		if len(ts) == 0 {
			typed = false
		}
		for _, t := range ts {
			if !slices.Contains(types, t) {
				types = append(types, t)
			}
		}
		switch {
		case len(es) > 0:
			enum = append(enum, es...)
		case len(ts) == 1 && ts[0] == "null":
			enum = append(enum, json.RawMessage("null"))
		default:
			listed = false
		}
	}
	if !typed {
		types = nil
	}
	if !listed {
		enum = nil
	}
	return types, enum
}

// local is what a $ref to a part of the same schema (#/$defs/Format) is.
func local(root gjson.Result, ref string) gjson.Result {
	p, ok := strings.CutPrefix(ref, "#/")
	if !ok {
		return gjson.Result{}
	}
	cur := root
	for k := range strings.SplitSeq(p, "/") {
		k = strings.ReplaceAll(strings.ReplaceAll(k, "~1", "/"), "~0", "~")
		cur = cur.Get(gjson.Escape(k))
	}
	return cur
}

// What is wrong with a default, as Problem says it.
const (
	Gone  = "gone"  // the tool has no such argument
	Wrong = "wrong" // the argument doesn't take such a value
)

// Problem is why v can't be sent as the argument name: Gone, Wrong, or ""
// when it can, as far as the schema says. What is inside a list or an
// object isn't looked at: the server judges that itself.
func (a Args) Problem(name string, v json.RawMessage) string {
	i := slices.IndexFunc(a.Args, func(x Arg) bool { return x.Name == name })
	if i < 0 {
		if a.Open {
			return ""
		}
		return Gone
	}
	var got any
	if json.Unmarshal(v, &got) != nil {
		return Wrong
	}
	x := a.Args[i]
	if len(x.Types) > 0 && !slices.ContainsFunc(x.Types, func(t string) bool { return isA(got, t) }) {
		return Wrong
	}
	if len(x.Enum) > 0 && !slices.ContainsFunc(x.Enum, func(e json.RawMessage) bool {
		var want any
		return json.Unmarshal(e, &want) == nil && reflect.DeepEqual(got, want)
	}) {
		return Wrong
	}
	return ""
}

func isA(v any, t string) bool {
	switch v := v.(type) {
	case nil:
		return t == "null"
	case string:
		return t == "string"
	case bool:
		return t == "boolean"
	case float64:
		return t == "number" || t == "integer" && v == math.Trunc(v)
	case []any:
		return t == "array"
	case map[string]any:
		return t == "object"
	}
	return false
}

// ---- a call ---------------------------------------------------------------------

// Server is a Library server's defaults as a route that passes its calls on
// uses them. A nil one has none: Fill and Relax give back what they are
// given.
type Server struct {
	Defaults Tools
	// Args is what a tool takes, as its server last said, Unknown when
	// magpie hasn't seen it; nil is Unknown for every tool
	Args func(ctx context.Context, tool string) Args
	// Listed, when set, is told the inputSchema of each tool with defaults
	// in a list that passes (Relax), for a route magpie keeps no list of
	// its own for
	Listed func(tool string, schema json.RawMessage)
}

// Has is whether s has a default for tool.
func (s *Server) Has(tool string) bool { return s != nil && len(s.Defaults[tool]) > 0 }

// usable are the names of the defaults d a call is filled with, in order:
// each that has a value the tool takes. One the tool has no argument for
// any more, or of the wrong type, is left out and the call goes as its
// caller made it: sent, it would have the server refuse calls that work
// without it. The Library says so at the default.
func usable(d map[string]json.RawMessage, a Args) []string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(d)) {
		if !isNull(d[k]) && a.Problem(k, d[k]) == "" {
			out = append(out, k)
		}
	}
	return out
}

// Fill is args, a call of tool's, with each argument the caller left out
// that has a default, and the headers those are sent in too, by name
// (Arg.Header). What the caller sent stays, byte for byte: null, false, 0
// and "" were sent, and nothing inside an argument is looked at. Arguments
// that aren't an object are left for the server to refuse.
func (s *Server) Fill(ctx context.Context, tool string, args json.RawMessage) (json.RawMessage, map[string]string) {
	if !s.Has(tool) {
		return args, nil
	}
	sent := bytes.TrimSpace(args)
	if len(sent) == 0 || isNull(sent) {
		sent = []byte("{}")
	}
	var have map[string]json.RawMessage
	if sent[0] != '{' || json.Unmarshal(sent, &have) != nil {
		return args, nil
	}
	takes := Unknown
	if s.Args != nil {
		takes = s.Args(ctx, tool)
	}
	d := s.Defaults[tool]
	// a new array: the caller's bytes aren't written over
	out := slices.Clip(bytes.TrimRight(sent[:len(sent)-1], " \t\r\n"))
	var headers map[string]string
	filled := false
	for _, k := range usable(d, takes) {
		if _, was := have[k]; was {
			continue
		}
		if len(have) > 0 || filled {
			out = append(out, ',')
		}
		filled = true
		key, _ := json.Marshal(k)
		// on one line, as a command's messages are: the library's file is
		// indented
		v := compact(d[k])
		out = append(append(append(out, key...), ':'), v...)
		i := slices.IndexFunc(takes.Args, func(a Arg) bool { return a.Name == k })
		if i < 0 || takes.Args[i].Header == "" {
			continue
		}
		if h, ok := HeaderValue(v); ok {
			if headers == nil {
				headers = map[string]string{}
			}
			headers[takes.Args[i].Header] = h
		}
	}
	if !filled {
		return args, nil
	}
	return append(out, '}'), headers
}

// Relax is a tool's entry in tools/list with the arguments magpie fills in
// no longer required, so a client that holds a call to the schema lets one
// without them through; spec itself when nothing changes. It doesn't say
// there is a default: that may be private.
func (s *Server) Relax(tool string, spec map[string]json.RawMessage) map[string]json.RawMessage {
	if !s.Has(tool) {
		return spec
	}
	schema := spec["inputSchema"]
	if s.Listed != nil {
		s.Listed(tool, schema)
	}
	out, changed := s.RelaxSchema(tool, schema)
	if !changed {
		return spec
	}
	spec = maps.Clone(spec)
	spec["inputSchema"] = out
	return spec
}

// RelaxSchema is Relax for the inputSchema alone, and whether it changed.
func (s *Server) RelaxSchema(tool string, schema json.RawMessage) (json.RawMessage, bool) {
	if !s.Has(tool) || !json.Valid(schema) {
		return schema, false
	}
	req := gjson.GetBytes(schema, "required")
	if !req.IsArray() {
		return schema, false
	}
	filled := usable(s.Defaults[tool], Parse(schema))
	var left []string
	all := req.Array()
	for _, r := range all {
		if !slices.Contains(filled, r.String()) {
			left = append(left, r.Raw)
		}
	}
	if len(left) == len(all) {
		return schema, false
	}
	if len(left) == 0 {
		// an empty list isn't one in the JSON Schema some clients check by
		var m map[string]json.RawMessage
		if json.Unmarshal(schema, &m) != nil {
			return schema, false
		}
		delete(m, "required")
		out, err := json.Marshal(m)
		return out, err == nil
	}
	return slices.Concat(schema[:req.Index], []byte("["+strings.Join(left, ",")+"]"), schema[req.Index+len(req.Raw):]), true
}

// ---- an argument that is a header too -------------------------------------------

// maxSafeInt is the largest integer a header may carry (JavaScript's safe
// range).
const maxSafeInt = 1<<53 - 1

// HeaderValue is an argument's value as its x-mcp-header carries it, false
// for one that isn't of a type a header carries.
func HeaderValue(raw json.RawMessage) (string, bool) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return "", false
	}
	switch v := v.(type) {
	case string:
		return HeaderText(v), true
	case bool:
		return fmt.Sprint(v), true
	case json.Number:
		n, err := v.Int64()
		if err != nil || n > maxSafeInt || n < -maxSafeInt {
			return "", false
		}
		return fmt.Sprint(n), true
	}
	return "", false
}

// HeaderText is v as a header carries it: as it is when it is plain ASCII,
// else in the spec's Base64 sentinel, =?base64?…?=, which a plain value
// that looks like one is put in too.
func HeaderText(v string) string {
	plain := v == strings.Trim(v, " \t") && !(strings.HasPrefix(v, "=?base64?") && strings.HasSuffix(v, "?="))
	for i := 0; plain && i < len(v); i++ {
		if v[i] < 0x20 || v[i] >= 0x7f {
			plain = false
		}
	}
	if plain {
		return v
	}
	return "=?base64?" + base64.StdEncoding.EncodeToString([]byte(v)) + "?="
}
