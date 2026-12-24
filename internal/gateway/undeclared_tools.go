package gateway

import (
	"bytes"
	"regexp"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/capre"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// An agent that loads its tools when it needs them (pi's and T3 Code's
// tool_search, Gearclickist on Discord) declares a few tools and
// tool_search in each request, while its history holds calls to tools a
// search found earlier and the request no longer declares; one that has
// no tools to offer sends "tools": [] beside a history of calls. OpenAI's
// Chat and Responses APIs and Gemini take such a history. Anthropic's
// Messages API takes a call to a tool it isn't given, but not a call with
// no tools at all ("Requests which include `tool_use` or `tool_result`
// blocks must define tools"), so anthropicBody declares a stub for each
// tool the history called when the request has none, with tool_choice
// none: the client offered nothing to call. A stricter upstream (a relay
// in front of Kiro or Bedrock, a vendor that checks each call's name
// against tools) turns the request away naming the tool; it is asked
// once more with a stub declared for each tool the history called and
// tools lacks, and so from then on. A request whose calls are all
// declared goes as it was.

// historyToolsRefused is how unfit remembers a provider refusing a
// history call to a tool its request didn't declare: the provider's
// validator, not a model, turns it away.
const historyToolsRefused = "tools[].history"

// stubToolDescription is a stub's description: the call it stands for
// was made earlier and the tool isn't offered now.
const stubToolDescription = "Called earlier in this conversation; not available now."

// anthropicToolName is a name Anthropic takes for a tool.
var anthropicToolName = capre.MustCompile(`^[a-zA-Z0-9_-]+$`, 128)

// toolsMissing is an upstream refusing tool calls in a request with no
// tools: Anthropic's "must define tools", Bedrock's "The toolConfig field
// must be defined when using toolUse and toolResult content blocks", or
// tools said required beside the calls.
var toolsMissing = lazyre.New("(?i)must define tools|toolconfig field must be defined|tools?\\W{1,4}(?:param(?:eter)?|field)?\\W{0,4}(?:is |are )?(?:required|must be (?:defined|provided|specified))[^\\n]{0,80}(?:tool_calls?|tool_use|tool_result|toolUse|toolResult|function_call)")

// toolNotDeclared is what follows or leads a tool's name in a refusal of
// a call to it: not found, not defined, unknown.
const toolNotDeclared = `(?:not (?:found|defined|declared|provided|offered|available|present|exist|in (?:the )?(?:tools?|request|list))|unknown|undefined|undeclared|does ?n[o']t exist|no such|missing|invalid)`

// historyToolRes keeps a compiled refusal per tool name, for the first
// historyToolResMax names only: the names come from the client's request,
// so a cache that kept every one grew for as long as the gateway ran.
var (
	historyToolRes  sync.Map // tool name -> *regexp.Regexp
	historyToolResN atomic.Int32
)

const historyToolResMax = 256

// containsFoldASCII reports whether b holds sub with ASCII case folding
// (zero allocation). For non-ASCII sub it returns true so callers fall back
// to regexp matching with full Unicode folding.
func containsFoldASCII(b []byte, sub string) bool {
	if len(sub) == 0 {
		return true
	}
	if len(sub) > len(b) {
		return false
	}
	for i := range len(sub) {
		if sub[i] >= utf8.RuneSelf {
			return true
		}
	}
	first := sub[0]
	if 'A' <= first && first <= 'Z' {
		first += 'a' - 'A'
	}
	upper := first
	if 'a' <= first && first <= 'z' {
		upper = first - 'a' + 'A'
	}
	for len(b) >= len(sub) {
		lim := b[:len(b)-len(sub)+1]
		i := bytes.IndexByte(lim, first)
		if upper != first {
			ulim := lim
			if i >= 0 {
				ulim = lim[:i]
			}
			if k := bytes.IndexByte(ulim, upper); k >= 0 {
				i = k
			}
		}
		if i < 0 {
			return false
		}
		match := true
		for j := 1; j < len(sub); j++ {
			cb, cs := b[i+j], sub[j]
			if 'A' <= cb && cb <= 'Z' {
				cb += 'a' - 'A'
			}
			if 'A' <= cs && cs <= 'Z' {
				cs += 'a' - 'A'
			}
			if cb != cs {
				match = false
				break
			}
		}
		if match {
			return true
		}
		b = b[i+1:]
	}
	return false
}

// refusesHistoryTools reports whether b, a 4xx body, refuses a history
// call to one of names, the tools the history called that the request
// doesn't declare, or calls in a request with no tools (toolless).
func refusesHistoryTools(b []byte, names []string, toolless bool) bool {
	if toolless && toolsMissing.Match(b) {
		return true
	}
	for _, n := range names {
		if !containsFoldASCII(b, n) {
			continue
		}
		var re *regexp.Regexp
		if v, ok := historyToolRes.Load(n); ok {
			re = v.(*regexp.Regexp)
		} else {
			q := regexp.QuoteMeta(n)
			name := `(?:^|[^A-Za-z0-9_.-])` + q + `(?:$|[^A-Za-z0-9_-])`
			var err error
			re, err = regexp.Compile(`(?i)` + toolNotDeclared + `[^\n{}]{0,80}?` + name + `|` + name + `[^\n{}]{0,80}?` + toolNotDeclared)
			if err != nil {
				continue
			}
			if historyToolResN.Load() < historyToolResMax {
				if _, had := historyToolRes.LoadOrStore(n, re); !had {
					historyToolResN.Add(1)
				}
			}
		}
		if re.Match(b) {
			return true
		}
	}
	return false
}

// withHistoryTools is a Chat, Responses or Messages body with a stub
// declared for each tool its history calls and its tools don't, the
// names it declared, and whether tools was empty. tool_choice goes none
// where the client offered no tools, so the model calls none of them.
func withHistoryTools(proto provider.Protocol, body []byte) ([]byte, []string, bool) {
	if proto != provider.Chat && proto != provider.Responses && proto != provider.Anthropic {
		return body, nil, false
	}
	tools := toolsNumbered(body)
	declared := map[string]bool{}
	declaredNames(proto, tools, declared)
	var add []string
	for _, n := range calledNames(proto, body) {
		if !declared[n] && (proto != provider.Anthropic || anthropicToolName.MatchString(n)) {
			declared[n] = true
			add = append(add, n)
		}
	}
	if len(add) == 0 {
		return body, nil, false
	}
	toolless := len(tools) == 0
	for _, n := range add {
		tools = append(tools, stubTool(proto, n))
	}
	set := map[string]any{"tools": tools}
	if toolless && !topGet(body, "tool_choice").Exists() {
		if proto == provider.Anthropic {
			set["tool_choice"] = map[string]any{"type": "none"}
		} else {
			set["tool_choice"] = "none"
		}
	}
	out, ok := withFieldsSet(body, set)
	if !ok {
		return body, nil, false
	}
	return out, add, toolless
}

// declaredNames adds the names tools declares to into: a function's, a
// custom tool's, and on Responses a namespace's own tools.
func declaredNames(proto provider.Protocol, tools []any, into map[string]bool) {
	for _, t := range tools {
		tm, _ := t.(map[string]any)
		if tm == nil {
			continue
		}
		if proto == provider.Responses && tm["type"] == "namespace" {
			nested, _ := tm["tools"].([]any)
			declaredNames(proto, nested, into)
			continue
		}
		if n, _ := tm["name"].(string); n != "" {
			into[n] = true
		}
		for _, k := range []string{"function", "custom"} {
			if fn, _ := tm[k].(map[string]any); fn != nil {
				if n, _ := fn["name"].(string); n != "" {
					into[n] = true
				}
			}
		}
	}
}

// calledNames is the names of the functions m's history calls, in order,
// each once. A Responses call under a namespace is the namespace's, which
// declares its own tools, and is left to it.
func calledNames(proto provider.Protocol, body []byte) []string {
	var names []string
	seen := map[string]bool{}
	add := func(raw []byte) {
		if name, ok := stringBytes(raw); ok && len(name) > 0 && !seen[string(name)] {
			n := string(name)
			seen[n] = true
			names = append(names, n)
		}
	}
	is := func(raw []byte, want string) bool {
		s, ok := stringBytes(raw)
		return ok && string(s) == want
	}
	switch proto {
	case provider.Chat:
		msgs, _, _ := topMember(body, "messages")
		eachObject(msgs, func(msg []byte) {
			eachObject(memberOrNil(msg, "tool_calls"), func(c []byte) {
				if fn := memberOrNil(c, "function"); len(fn) > 0 && fn[0] == '{' {
					add(memberOrNil(fn, "name"))
				}
			})
		})
	case provider.Responses:
		items, _, _ := topMember(body, "input")
		eachObject(items, func(it []byte) {
			if !is(memberOrNil(it, "type"), "function_call") {
				return
			}
			if ns, ok := stringBytes(memberOrNil(it, "namespace")); ok && len(ns) > 0 {
				return
			}
			add(memberOrNil(it, "name"))
		})
	case provider.Anthropic:
		msgs, _, _ := topMember(body, "messages")
		eachObject(msgs, func(msg []byte) {
			eachObject(memberOrNil(msg, "content"), func(b []byte) {
				if is(memberOrNil(b, "type"), "tool_use") {
					add(memberOrNil(b, "name"))
				}
			})
		})
	}
	return names
}

// eachObject calls f with each object in arr, valid JSON.
func eachObject(arr []byte, f func(obj []byte)) {
	eachElement(arr, func(el []byte) bool {
		if el[0] == '{' {
			f(el)
		}
		return true
	})
}

// stubTool is a function tool named n that takes any object, as proto
// declares one.
func stubTool(proto provider.Protocol, n string) map[string]any {
	params := map[string]any{"type": "object", "properties": map[string]any{}}
	switch proto {
	case provider.Chat:
		return map[string]any{"type": "function", "function": map[string]any{"name": n, "description": stubToolDescription, "parameters": params}}
	case provider.Responses:
		return map[string]any{"type": "function", "name": n, "description": stubToolDescription, "parameters": params}
	}
	return map[string]any{"name": n, "description": stubToolDescription, "input_schema": params}
}

// historyCallNames is the names of the tools r's history calls that
// Anthropic takes as a tool's name, in order, each once.
func historyCallNames(r *Request) []string {
	var names []string
	seen := map[string]bool{}
	for _, m := range r.Messages {
		for _, p := range m.Parts {
			if p.Kind == ToolCall && !seen[p.Name] && anthropicToolName.MatchString(p.Name) {
				seen[p.Name] = true
				names = append(names, p.Name)
			}
		}
	}
	return names
}
