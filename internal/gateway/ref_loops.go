package gateway

import (
	"bytes"
	"encoding/json"
	"net/url"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// Tool schemas whose $refs loop, in the shape Vertex AI takes them (#9463,
// plugins#2183).
//
// Vertex holds a function declaration's schema to a rule on recursion: "ref
// loops are only supported if they include optional or nullable property
// values, or a potentially-zero-length array items". A loop that can't end
// is answered 400 for the whole request, so every turn that declares such
// a tool fails. Codex's request_environment_input is one: its JSON value,
// zod 4's z.json() as $defs.__schema0, is an anyOf whose object branch has
// `additionalProperties: {"$ref": "#/$defs/__schema0"}` (viowai on
// plugins#2183, gcp-ai on gemini-4-carbon: "a ref loop of required fields
// was found at $defs.__schema0.anyOf.5.additionalProperties"). The rule
// and the break are the plugins' (packages/gcp-ai/lib/ref-loops.mjs),
// ported.
//
// What ends a loop, as Vertex counts it (the reporter's runs against it):
//   - a property that isn't in its object's required, or is nullable (a
//     null type, nullable: true, or a null branch in its anyOf / oneOf);
//   - array items when the array may be empty (no minItems, or 0).
//
// Nothing else does: additionalProperties and patternProperties count as
// required even under a nullable anyOf, and anyOf / oneOf / allOf branches
// and a $ref pass the loop on.
//
// refLoopsBroken finds each loop with nothing in it that ends it and
// changes one step of it, the least it can, until none is left:
//  1. a required property: it leaves the object's required;
//  2. array items: the array's minItems goes;
//  3. additionalProperties, or one patternProperties entry: it goes;
//  4. a loop with none of these (a $ref only through unions): the $ref
//     goes, its notes kept.
//
// Of a loop's steps the first kind on this list is changed, and of those
// the one nearest the $ref that closes it. Everything else is kept: a
// schema with no such loop goes byte for byte as it came.
//
// Where it is applied: buildCodeAssistSent, which builds every translated
// request for Code Assist, Vertex AI (buildVertex), a Gemini API and
// Factory's generate (buildGemini), the Interactions API's included; and
// forwardOnce, for a Gemini-shaped body relayed as it came (Gemini CLI or
// the Interactions API to a Gemini API or Vertex AI) and for a Gemini
// model's Chat, Responses or Messages body, which a relay turns into
// Vertex's request (as geminiToolTypes). Antigravity's plainSchema
// inlines every $ref, so it has none to loop.

const (
	stepPass       = -1 // passes the loop on, and isn't changed
	stepRequired   = 0
	stepMinItems   = 1
	stepAdditional = 2
	stepRef        = 3
)

// refStep is a step out of a schema that doesn't end a loop: the schema it
// goes to, its kind, and how it is taken out.
type refStep struct {
	to   map[string]any
	kind int
	fix  func()
}

var (
	refUnions = []string{"anyOf", "oneOf", "allOf"}
	// keywords whose value is one schema a loop passes through without
	// Vertex counting it as ended
	refPassOne = []string{"not", "if", "then", "else", "contains", "propertyNames", "unevaluatedProperties", "unevaluatedItems", "additionalItems", "contentSchema"}
	refPassMap = []string{"dependentSchemas"}
	refDefs    = []string{"$defs", "definitions"}
)

// schemaID is a decoded schema's identity: the loops are of the objects
// themselves, as a $ref names them.
func schemaID(m map[string]any) uintptr { return reflect.ValueOf(m).Pointer() }

func refNullType(v any) bool {
	s, ok := v.(map[string]any)
	if !ok {
		return false
	}
	switch t := s["type"].(type) {
	case string:
		return t == "null"
	case []any:
		return slices.Contains(t, any("null"))
	}
	return false
}

func refNullable(v any) bool {
	s, ok := v.(map[string]any)
	if !ok {
		return false
	}
	if s["nullable"] == true || refNullType(s) {
		return true
	}
	for _, k := range []string{"anyOf", "oneOf"} {
		if bs, ok := s[k].([]any); ok && slices.ContainsFunc(bs, refNullType) {
			return true
		}
	}
	return false
}

// refPointer is what a local $ref names in root, nil when it is no schema
// here.
func refPointer(root map[string]any, ref string) any {
	if ref == "#" {
		return root
	}
	rest, ok := strings.CutPrefix(ref, "#/")
	if !ok {
		return nil
	}
	var cur any = root
	for _, tok := range strings.Split(rest, "/") {
		if t, err := url.PathUnescape(tok); err == nil {
			tok = t
		}
		tok = strings.ReplaceAll(strings.ReplaceAll(tok, "~1", "/"), "~0", "~")
		switch c := cur.(type) {
		case map[string]any:
			v, ok := c[tok]
			if !ok {
				return nil
			}
			cur = v
		case []any:
			n, err := strconv.Atoi(tok)
			if err != nil || n < 0 || n >= len(c) || strconv.Itoa(n) != tok {
				return nil
			}
			cur = c[n]
		default:
			return nil
		}
	}
	return cur
}

func refKeys(m map[string]any, w *refWork) []string {
	w.spend(len(m))
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// refSteps are the steps out of schema s that don't end a loop.
func refSteps(root, s map[string]any, w *refWork) []refStep {
	var out []refStep
	add := func(to any, kind int, fix func()) {
		if m, ok := to.(map[string]any); ok {
			out = append(out, refStep{m, kind, fix})
		}
	}
	if ref, ok := s["$ref"].(string); ok {
		w.spend(strings.Count(ref, "/"))
		add(refPointer(root, ref), stepRef, func() { delete(s, "$ref") })
	}
	if props, ok := s["properties"].(map[string]any); ok {
		req, _ := s["required"].([]any)
		w.spend(len(req))
		need := make(map[string]bool, len(req))
		for _, r := range req {
			if name, ok := r.(string); ok {
				need[name] = true
			}
		}
		for _, k := range refKeys(props, w) {
			v := props[k]
			if !need[k] || refNullable(v) {
				continue
			}
			add(v, stepRequired, func() {
				cur, _ := s["required"].([]any)
				var rest []any
				for _, r := range cur {
					if r != any(k) {
						rest = append(rest, r)
					}
				}
				if len(rest) > 0 {
					s["required"] = rest
				} else {
					delete(s, "required")
				}
			})
		}
	}
	if n, ok := s["minItems"].(json.Number); ok {
		if f, err := n.Float64(); err == nil && f > 0 {
			drop := func() { delete(s, "minItems") }
			add(s["items"], stepMinItems, drop)
			for _, key := range []string{"items", "prefixItems"} {
				if arr, ok := s[key].([]any); ok {
					for i, v := range arr {
						if float64(i) < f {
							add(v, stepMinItems, drop)
						}
					}
				}
			}
		}
	}
	add(s["additionalProperties"], stepAdditional, func() { delete(s, "additionalProperties") })
	if pp, ok := s["patternProperties"].(map[string]any); ok {
		for _, p := range refKeys(pp, w) {
			add(pp[p], stepAdditional, func() {
				delete(pp, p)
				if len(pp) == 0 {
					delete(s, "patternProperties")
				}
			})
		}
	}
	for _, k := range refUnions {
		if arr, ok := s[k].([]any); ok {
			for _, v := range arr {
				add(v, stepPass, nil)
			}
		}
	}
	for _, k := range refPassOne {
		add(s[k], stepPass, nil)
	}
	for _, k := range refPassMap {
		if m, ok := s[k].(map[string]any); ok {
			for _, n := range refKeys(m, w) {
				add(m[n], stepPass, nil)
			}
		}
	}
	return out
}

// refSchemas is every schema in root, $defs entries and those no loop
// reaches included: a loop is looked for from each of them.
func refSchemas(root map[string]any, w *refWork) []map[string]any {
	var all []map[string]any
	seen := map[uintptr]bool{}
	var walk func(v any)
	walk = func(v any) {
		s, ok := v.(map[string]any)
		if !ok || seen[schemaID(s)] {
			return
		}
		seen[schemaID(s)] = true
		all = append(all, s)
		w.spend(1)
		for _, k := range append(append([]string{"properties", "patternProperties"}, refPassMap...), refDefs...) {
			if m, ok := s[k].(map[string]any); ok {
				for _, n := range refKeys(m, w) {
					walk(m[n])
				}
			}
		}
		for _, k := range append([]string{"items", "additionalProperties"}, refPassOne...) {
			walk(s[k])
		}
		for _, k := range append([]string{"items", "prefixItems"}, refUnions...) {
			if arr, ok := s[k].([]any); ok {
				for _, v := range arr {
					walk(v)
				}
			}
		}
	}
	walk(root)
	return all
}

// refLoop is a loop in root with nothing in it that ends it, as the steps
// that make it, or nil when there is none.
func refLoop(root map[string]any, f *refFind) []refStep {
	w := f.w
	state, at := f.state, map[uintptr]int{} // at: a schema on the path, its depth in path
	var path []refStep
	var visit func(s map[string]any) []refStep
	visit = func(s map[string]any) []refStep {
		id := schemaID(s)
		state[id] = 1
		at[id] = len(path)
		w.spend(1)
		for _, st := range refSteps(root, s, w) {
			if w.out() {
				return nil
			}
			to := schemaID(st.to)
			switch state[to] {
			case 1:
				return append(slices.Clone(path[at[to]:]), st)
			case 2:
				continue
			}
			path = append(path, st)
			if loop := visit(st.to); loop != nil {
				return loop
			}
			path = path[:len(path)-1]
		}
		state[id] = 2
		delete(at, id)
		return nil
	}
	if f.schemas == nil {
		f.schemas = refSchemas(root, w)
	}
	for ; f.next < len(f.schemas); f.next++ {
		s := f.schemas[f.next]
		w.spend(1)
		if w.out() {
			return nil
		}
		if state[schemaID(s)] != 0 {
			continue
		}
		if loop := visit(s); loop != nil {
			// the schemas on the path are looked at again, the loop
			// broken; those done stay done
			for id := range at {
				delete(state, id)
			}
			return loop
		}
	}
	return nil
}

// refFind is what one schema's look for loops keeps from one loop to
// the next. A schema done reaches no loop, and a break only takes steps
// out, so it stays done: the look goes on from where it found the loop
// instead of from the start, which cost a schema's loops times its size.
type refFind struct {
	w       *refWork
	schemas []map[string]any // refSchemas, found once
	next    int              // those before it in schemas are done
	state   map[uintptr]int  // 1 on the path, 2 done
}

// refWorkMost is the most work (schemas visited, keys and steps read)
// one request's tool schemas are looked through for loops with. Each
// break looked again from the start, so a schema of many loops behind
// many plain properties cost its loops times its size: a 1.4MB tool
// schema of 20,000 properties and 10,000 loops held a core for minutes,
// and any caller of a Google route could send one. The look goes on from
// where it was now (refFind), but a schema whose loops all pass through
// a large one still costs that one's size per loop. A real tool's schema
// takes a few thousand; one past the bound goes as it came, as before
// #9463.
const refWorkMost = 2_000_000

// refWork is what is left of a request's refWorkMost.
type refWork struct{ left int }

func newRefWork() *refWork { return &refWork{left: refWorkMost} }

func (w *refWork) spend(n int) { w.left -= n }

func (w *refWork) out() bool { return w.left < 0 }

// refLoopsBroken is schema with every loop Vertex turns away broken, and
// whether it changed. A schema with no such loop, that isn't an object of
// JSON, or whose look ran past w, is given back as it came; the caller's
// bytes are never written.
func refLoopsBroken(schema []byte, w *refWork) ([]byte, bool) {
	if !bytes.Contains(schema, []byte(`"$ref"`)) {
		return schema, false
	}
	dec := json.NewDecoder(bytes.NewReader(schema))
	dec.UseNumber()
	var root map[string]any
	if dec.Decode(&root) != nil || root == nil {
		return schema, false
	}
	f := &refFind{w: w, state: map[uintptr]int{}}
	if w.out() || refLoop(root, f) == nil {
		return schema, false
	}
	// Each break takes one step out of the graph, so this ends; the bound
	// only guards against a schema too large to be worth it.
	for range 10000 {
		loop := refLoop(root, f)
		if w.out() {
			return schema, false
		}
		if loop == nil {
			break
		}
		var pick *refStep
		for j := len(loop) - 1; j >= 0; j-- {
			st := &loop[j]
			if st.kind == stepPass {
				continue
			}
			if pick == nil || st.kind < pick.kind {
				pick = st
			}
		}
		if pick == nil {
			// a loop of unions alone, with no $ref, can't be built
			// from JSON
			break
		}
		pick.fix()
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(root) != nil {
		return schema, false
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), true
}

// refLoopsRaw is refLoopsBroken for a schema held as json.RawMessage.
func refLoopsRaw(schema json.RawMessage, w *refWork) json.RawMessage {
	out, _ := refLoopsBroken(schema, w)
	return out
}

// googleToolRefLoops is body with every tool schema's loops broken, for a
// request that reaches Google's: any to a Gemini API or Vertex AI
// (functionDeclarations' parametersJsonSchema or parameters, in either
// spelling), and a Gemini model's Chat, Responses or Messages body, which
// a relay turns into Vertex's request. Only the schemas that change are
// written; the rest of the body goes as it came, and so does every other
// request.
func googleToolRefLoops(to provider.Protocol, body []byte) []byte {
	if to != provider.Gemini && !geminiNamed(topGet(body, "model").String()) {
		return body
	}
	if !bodyHas(body, `"$ref"`) {
		return body
	}
	tools := topGet(body, "tools")
	if !tools.IsArray() || tools.Index <= 0 {
		return body
	}
	type cut struct {
		r   gjson.Result
		raw []byte
	}
	var cuts []cut
	w := newRefWork()
	try := func(s gjson.Result) {
		if !s.IsObject() || !at(body, s) {
			return
		}
		if raw, changed := refLoopsBroken([]byte(s.Raw), w); changed {
			cuts = append(cuts, cut{s, raw})
		}
	}
	tools.ForEach(func(_, tool gjson.Result) bool {
		if !tool.IsObject() {
			return true
		}
		for _, k := range []string{"function.parameters", "parameters", "input_schema"} {
			try(tool.Get(k))
		}
		for _, dk := range []string{"functionDeclarations", "function_declarations"} {
			tool.Get(dk).ForEach(func(_, d gjson.Result) bool {
				if d.IsObject() {
					for _, pk := range []string{"parametersJsonSchema", "parameters_json_schema", "parameters"} {
						try(d.Get(pk))
					}
				}
				return true
			})
		}
		return true
	})
	if len(cuts) == 0 {
		return body
	}
	// body is written once, however many of its tools loop: written anew
	// for each, a request of 60,000 such tools was copied 60,000 times
	sort.Slice(cuts, func(i, j int) bool { return cuts[i].r.Index < cuts[j].r.Index })
	size := len(body)
	for _, c := range cuts {
		size += len(c.raw) - len(c.r.Raw)
	}
	out, from := make([]byte, 0, max(size, 0)), 0
	for _, c := range cuts {
		if c.r.Index < from {
			continue
		}
		out = append(append(out, body[from:c.r.Index]...), c.raw...)
		from = c.r.Index + len(c.r.Raw)
	}
	return append(out, body[from:]...)
}
