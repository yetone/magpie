package gateway

import (
	"bytes"
	"encoding/json"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// A tool whose parameters are an anyOf, oneOf or allOf at the root, as
// Codex desktop's codex_app automation_update is, is turned away by xAI's
// models wherever they are served ("tool parameter root must be an object
// type", #1271: Grok on a relay's key or xAI's own API, not only the Grok
// subscription, whose requests grokBody folds) and by Anthropic's
// ("input_schema does not support oneOf, allOf, or anyOf at the top
// level", #646) behind a relay's Chat API, and by OpenAI's API and any
// upstream that validates tools as it does ("schema must have type
// 'object' and not have 'oneOf'/'anyOf'/'allOf'/'enum'/'const'/'not' at
// the top level", #1493; for a root with no type, "schema must be a JSON
// Schema of 'type: "object"', got 'type: "None"'"). xAI's own API gets
// such a tool folded to an object root (provider.ObjectRoot) from the
// start; any other upstream that refuses one is asked once more with them
// folded, and so from then on for that model. An Anthropic Messages body is
// folded from the start for every upstream, as one translated to Messages
// is (objectSchema): a client that speaks Messages itself (ZCode, Claude
// Code) had its tools sent as they came, and Claude behind Zed's
// subscription refused every request whose tools had a oneOf at a root.

// rootUnionRefusal is an upstream refusing a tool's parameters for a
// union at their root.
var rootUnionRefusal = lazyre.New(`(?i)tool parameter root must be an object type|does not support oneOf, allOf, or anyOf at the top level|schema must have type .object. and not have .oneOf.|schema must be a JSON Schema of .type: \\?"object\\?".`)

// rootUnionRefused is how unfit remembers model refusing one.
func rootUnionRefused(model string) string { return "root union\x00" + model }

// foldsRoots reports whether p's requests for model go with their tools'
// parameters folded to an object root.
func (s *Server) foldsRoots(p provider.Provider, model string, proto provider.Protocol) bool {
	return proto == provider.Anthropic || p.VendorHost() == "api.x.ai" || !s.fits(p.ID, rootUnionRefused(model), proto)
}

// objectRootsBody is a Chat, Responses or Messages body whose function
// tools' parameters (a Messages tool's input_schema) have an object root,
// and whether any was changed.
func objectRootsBody(proto provider.Protocol, body []byte) ([]byte, bool) {
	if (proto != provider.Chat && proto != provider.Responses && proto != provider.Anthropic) || !bodyHas(body, `Of"`) {
		return body, false
	}
	changed := false
	// only the tools are read and written again: the conversation beside
	// them, most of a long request, goes as it came
	out := rewriteTopMember(body, "tools", func(raw []byte) ([]byte, bool) {
		if !bytes.Contains(raw, []byte(`Of"`)) || !toolsFold(proto, raw) {
			return nil, false
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		var tools []any
		if dec.Decode(&tools) != nil || !foldTools(proto, tools) {
			return nil, false
		}
		b, err := marshalPlain(tools)
		changed = err == nil
		return b, changed
	})
	return out, changed
}

// toolsFold reports whether foldTools would change tools, valid JSON,
// read in place: a schema whose root is an object with no union is left
// as it is, and most requests' tools are all such, with a union deeper
// in. A key named twice counts as its last, as the decoder foldTools
// reads reads it. Nothing is copied: a tool's description, escapes and
// all, is skipped over, not decoded. A namespace in more than
// namespacesDeep others is answered with true, for foldTools to see.
func toolsFold(proto provider.Protocol, tools []byte) bool {
	return toolsFoldIn(proto, tools, namespacesDeep)
}

// namespacesDeep is how deep namespaces of tools are looked into where
// they are, as JSON: each level finds its tools' ends anew, and 1 MB in
// 1,000 of them took 4 to 9 seconds. Codex puts none in another.
const namespacesDeep = 4

func toolsFoldIn(proto provider.Protocol, tools []byte, deep int) bool {
	if deep < 0 {
		return true
	}
	tools = trimJSON(tools)
	if len(tools) == 0 || tools[0] != '[' {
		return false
	}
	key := "parameters"
	switch proto {
	case provider.Anthropic:
		key = "input_schema"
	case provider.Chat:
		key = "function"
	}
	fold := false
	eachElement(tools, func(t []byte) bool {
		if t[0] != '{' {
			return true
		}
		// one pass over the tool for what foldTools reads of it
		var tp, nested, ps []byte
		eachMember(t, func(k, v []byte) bool {
			switch {
			case keyIs(k, "type"):
				tp = v
			case keyIs(k, "tools"):
				nested = v
			case keyIs(k, key):
				ps = v
			}
			return true
		})
		if proto == provider.Responses && stringIs(tp, "namespace") {
			fold = nested != nil && toolsFoldIn(proto, nested, deep-1)
			return !fold
		}
		if proto == provider.Chat && len(ps) > 0 && ps[0] == '{' {
			ps = lastMember(ps, "parameters")
		}
		fold = len(ps) > 0 && ps[0] == '{' && rootFolds(ps)
		return !fold
	})
	return fold
}

// rootFolds is provider.ObjectRoot's answer for the schema ps, a valid
// JSON object, without changing it: false only for an object root with
// no union.
func rootFolds(ps []byte) bool {
	object, union := false, false
	eachMember(ps, func(k, v []byte) bool {
		switch {
		case keyIs(k, "type"):
			object = stringIs(v, "object")
		case keyIs(k, "anyOf"), keyIs(k, "oneOf"), keyIs(k, "allOf"):
			union = true
		}
		return true
	})
	return !object || union
}

// lastMember is obj's member key, obj a valid JSON object, the last when
// obj names it twice; nil when it has none.
func lastMember(obj []byte, key string) []byte {
	var last []byte
	eachMember(obj, func(k, v []byte) bool {
		if keyIs(k, key) {
			last = v
		}
		return true
	})
	return last
}

// stringIs reports whether v, a valid JSON value, is the string s.
func stringIs(v []byte, s string) bool {
	return len(v) > 0 && v[0] == '"' && keyIs(v, s)
}

// foldTools folds the parameters of the function tools among tools, a
// namespace's included, and reports whether it changed any.
func foldTools(proto provider.Protocol, tools []any) bool {
	changed := false
	for _, t := range tools {
		tm, _ := t.(map[string]any)
		if tm == nil {
			continue
		}
		if proto == provider.Responses && tm["type"] == "namespace" {
			nested, _ := tm["tools"].([]any)
			if foldTools(proto, nested) {
				changed = true
			}
			continue
		}
		if proto == provider.Anthropic {
			// a client tool; a server tool (web_search_…) has a type and
			// no input_schema
			if ps, _ := tm["input_schema"].(map[string]any); ps != nil && provider.ObjectRoot(ps) {
				changed = true
			}
			continue
		}
		fn := tm
		if proto == provider.Chat {
			fn, _ = tm["function"].(map[string]any)
		}
		if ps, _ := fn["parameters"].(map[string]any); ps != nil && provider.ObjectRoot(ps) {
			changed = true
		}
	}
	return changed
}

// objectRootsReq is a translated request whose tools' schemas have an
// object root, and whether any was changed.
func objectRootsReq(req *Request) (*Request, bool) {
	var tools []Tool
	for i, t := range req.Tools {
		s := objectSchema(t.Schema)
		if bytes.Equal(s, t.Schema) {
			continue
		}
		if tools == nil {
			tools = append([]Tool(nil), req.Tools...)
		}
		tools[i].Schema = s
	}
	if tools == nil {
		return req, false
	}
	r := *req
	r.Tools = tools
	return &r, true
}
