package gateway

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"math/rand"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// These hold the readers and rewriters of a whole request to what they said
// and wrote when each decoded the request for itself, and to what they may
// cost: a request is read by a dozen of them.

// oneOf writes an object whose members are some of those given, each a key
// and what it mostly holds: twice, out of order, or with something else.
func (r tidyJSON) oneOf(members ...[2]string) string {
	var b strings.Builder
	b.WriteString("{" + r.space())
	for i := range r.Intn(len(members) + 2) {
		if i > 0 {
			b.WriteString("," + r.space())
		}
		m := members[r.Intn(len(members))]
		k, v := m[0], m[1]
		switch r.Intn(12) {
		case 0:
			v = r.value(4)
		case 1:
			v = []string{"null", "[]", "{}", `""`, "[[]]", "[null]"}[r.Intn(6)]
		case 2:
			k = strings.ToUpper(k[:1]) + k[1:]
		case 3:
			k = fmt.Sprintf(`\u%04x`, k[0]) + k[1:]
		}
		b.WriteString(`"` + k + `"` + r.space() + ":" + r.space() + v + r.space())
	}
	return b.String() + "}"
}

func (r tidyJSON) list(n int, of func() string) string {
	var els []string
	for range r.Intn(n) {
		els = append(els, of())
	}
	return "[" + r.space() + strings.Join(els, r.space()+","+r.space()) + "]"
}

func (r tidyJSON) pick(from ...string) string { return from[r.Intn(len(from))] }

// item is one of a conversation's, in any of the three protocols.
func (r tidyJSON) item() string {
	name := func() string { return r.pick(`"read"`, `"write"`, `"r\u0065ad"`, `"a b"`, `""`) }
	part := func() string {
		return r.oneOf([2]string{"type", r.pick(`"input_text"`, `"tool_use"`, `"output_text"`)}, [2]string{"text", r.pick(r.text(), `"has \"suggestion\" in it"`)},
			[2]string{"name", name()}, [2]string{"annotations", `[{"a":1}]`}, [2]string{"logprobs", "[]"}, [2]string{"n", r.pick("1.50", "1e5")})
	}
	fn := func() string { return r.oneOf([2]string{"name", name()}, [2]string{"arguments", r.text()}) }
	call := func() string { return r.oneOf([2]string{"id", `"c1"`}, [2]string{"function", fn()}) }
	if r.Intn(60) == 0 {
		return r.pick("7", `"x"`, "[]", "null")
	}
	if r.Intn(8) == 0 {
		return `{"type":"agent_message","author":"a",` + r.space() + `"content":[{"type":"input_text","text":` + r.text() + `}]` + r.pick("", `,"encrypted_content":"x"`, `,"id":"i"`) + "}"
	}
	return r.oneOf(
		[2]string{"type", r.pick(`"message"`, `"function_call"`, `"function_call"`, `"agent_message"`, `"reasoning"`, `"agent\u005fmessage"`)},
		[2]string{"role", r.pick(`"user"`, `"user"`, `"assistant"`, `"developer"`)},
		[2]string{"content", r.pick(r.text(), `"."`, r.list(4, part), r.list(4, part))},
		[2]string{"name", name()}, [2]string{"namespace", r.pick(`""`, `"n"`, "null")}, [2]string{"tool_calls", r.list(3, call)},
		[2]string{"id", `"i1"`}, [2]string{"status", `"completed"`}, [2]string{"internal_chat_message_metadata_passthrough", `{"a":[1]}`},
		[2]string{"arguments", r.text()}, [2]string{"summary", "[]"}, [2]string{"a<b", `{"z":1,"b":[],"annotations":[]}`})
}

// turn is a request of any of the three protocols, now and then not JSON.
func (r tidyJSON) turn() []byte {
	tool := func() string {
		fn := func() string {
			return r.oneOf([2]string{"name", r.pick(`"read"`, `"x"`)}, [2]string{"strict", "true"}, [2]string{"parameters", `{"maximum":1.50,"b":1e5}`})
		}
		return r.oneOf([2]string{"type", r.pick(`"function"`, `"namespace"`)}, [2]string{"name", r.pick(`"read"`, `"x"`)}, [2]string{"strict", "false"},
			[2]string{"function", fn()}, [2]string{"tools", r.list(3, fn)}, [2]string{"maximum", "12345678901234567890"})
	}
	if r.Intn(30) == 0 {
		return []byte(`{"model":"m",` + r.space() + `"max_tokens":` + r.pick("1", "1", "1", "2", `"1"`) + `,"messages":[{"role":` + r.pick(`"user"`, `"user"`, `"assistant"`) + `,"content":"."}]` +
			r.pick("", "", "", `,"system":"s"`, `,"tools":null`, `,"MAX_TOKENS":2`, `,"system":null`) + "}" + r.space())
	}
	s := r.oneOf(
		[2]string{"model", `"m"`}, [2]string{"input", r.list(5, r.item)}, [2]string{"messages", r.list(5, r.item)}, [2]string{"messages", "[" + r.item() + "]"},
		[2]string{"input", r.text()}, [2]string{"tools", r.list(4, tool)}, [2]string{"tools", r.list(4, tool)}, [2]string{"max_tokens", r.pick("1", "1", "4096", "1.0")},
		[2]string{"tool_choice", `"auto"`}, [2]string{"stream", "true"}, [2]string{"previous_response_id", `"r"`}, [2]string{"prompt_cache_key", `"k<b>"`}, [2]string{"metadata", `{ "a": "\u003c", "b": [] }`},
		[2]string{"text", `{"format":{"schema":{"properties":{"suggestion":{}}}}}`})
	if r.Intn(20) == 0 {
		i := r.Intn(len(s))
		s = s[:i] + s[i+1:]
	}
	return []byte(s)
}

func numbered(raw []byte) (v any) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if d.Decode(&v) != nil {
		return nil
	}
	return v
}

// The old readers, each decoding what it is given whole.

func decodedItem(raw []byte) (map[string]any, bool) {
	var bare func(v any) any
	bare = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				if l, ok := e.([]any); k == "annotations" || k == "logprobs" || e == nil || ok && len(l) == 0 {
					delete(x, k)
					continue
				}
				x[k] = bare(e)
			}
		case []any:
			for i, e := range x {
				x[i] = bare(e)
			}
		}
		return v
	}
	m, ok := numbered(raw).(map[string]any)
	for _, k := range []string{"id", "status", "internal_chat_message_metadata_passthrough"} {
		delete(m, k)
	}
	bare(m)
	return m, ok
}

func decodedShape(body []byte) (*codexTurnShape, bool) {
	var top map[string]json.RawMessage
	var input []json.RawMessage
	if json.Unmarshal(body, &top) != nil || top["previous_response_id"] != nil || json.Unmarshal(top["input"], &input) != nil {
		return nil, false
	}
	s := &codexTurnShape{fields: map[string]itemSum{}, sums: make([]itemSum, len(input))}
	for k, v := range top {
		switch k {
		case "input", "client_metadata", "stream_options", "max_output_tokens":
			continue
		}
		var b bytes.Buffer
		if json.Compact(&b, v) != nil {
			return nil, false
		}
		s.fields[k] = sha256.Sum256(b.Bytes())
	}
	for i, raw := range input {
		m, ok := decodedItem(raw)
		if !ok {
			return nil, false
		}
		b, _ := json.Marshal(m)
		s.sums[i] = sha256.Sum256(b)
	}
	return s, true
}

func decodedCalls(proto provider.Protocol, body []byte) (names []string) {
	seen := map[string]bool{"": true}
	add := func(m map[string]any) {
		if n, _ := m["name"].(string); !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	objects := func(v any) (ms []map[string]any) {
		l, _ := v.([]any)
		for _, e := range l {
			if m, ok := e.(map[string]any); ok {
				ms = append(ms, m)
			}
		}
		return ms
	}
	m, _ := numbered(body).(map[string]any)
	switch proto {
	case provider.Chat:
		for _, msg := range objects(m["messages"]) {
			for _, c := range objects(msg["tool_calls"]) {
				if fn, ok := c["function"].(map[string]any); ok {
					add(fn)
				}
			}
		}
	case provider.Responses:
		for _, it := range objects(m["input"]) {
			if ns, _ := it["namespace"].(string); it["type"] == "function_call" && ns == "" {
				add(it)
			}
		}
	case provider.Anthropic:
		for _, msg := range objects(m["messages"]) {
			for _, b := range objects(msg["content"]) {
				if b["type"] == "tool_use" {
					add(b)
				}
			}
		}
	}
	return names
}

func decodedNoStrict(proto provider.Protocol, body []byte) ([]byte, bool) {
	m, _ := numbered(body).(map[string]any)
	tools, _ := m["tools"].([]any)
	if !bodyHas(body, `"strict"`) || !json.Valid(body) || !dropToolStrict(proto, tools) {
		return body, false
	}
	b, _ := marshalPlain(m)
	return b, true
}

func decodedNoAgents(body []byte) ([]byte, bool) {
	var q map[string]json.RawMessage
	var items []json.RawMessage
	if json.Unmarshal(body, &q) != nil || json.Unmarshal(q["input"], &items) != nil {
		return body, false
	}
	changed := false
	for i, raw := range items {
		var item map[string]any
		if json.Unmarshal(raw, &item) != nil {
			continue
		}
		if msg, ok := agentMessageAsUser(item); ok {
			items[i], _ = marshalPlain(msg)
			changed = true
		}
	}
	if !changed {
		return body, false
	}
	q["input"], _ = marshalPlain(items)
	b, _ := marshalPlain(q)
	return b, true
}

func decodedProbe(body []byte) bool {
	var v struct {
		MaxTokens int               `json:"max_tokens"`
		System    json.RawMessage   `json:"system"`
		Tools     json.RawMessage   `json:"tools"`
		Messages  []json.RawMessage `json:"messages"`
	}
	if json.Unmarshal(body, &v) != nil || v.MaxTokens != 1 || len(v.System) > 0 || len(v.Tools) > 0 || len(v.Messages) != 1 {
		return false
	}
	var m struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	return json.Unmarshal(v.Messages[0], &m) == nil && m.Role == "user" && m.Content == "."
}

func decodedWantsObject(body []byte) bool {
	var q struct {
		Text struct {
			Format struct {
				Schema struct {
					Properties map[string]json.RawMessage `json:"properties"`
				} `json:"schema"`
			} `json:"format"`
		} `json:"text"`
		Input json.RawMessage `json:"input"`
	}
	if json.Unmarshal(body, &q) != nil {
		return true
	}
	if _, ok := q.Text.Format.Schema.Properties["suggestion"]; ok {
		return true
	}
	var items []map[string]any
	if json.Unmarshal(q.Input, &items) != nil {
		var one string
		return json.Unmarshal(q.Input, &one) != nil || strings.Contains(one, `"suggestion"`)
	}
	for i := len(items) - 1; i >= 0; i-- {
		typ, _ := items[i]["type"].(string)
		role, text := itemText(items[i])
		if typ != "" && typ != "message" || role != "user" && role != "developer" && role != "system" {
			return false
		}
		if strings.Contains(text, `"suggestion"`) {
			return true
		}
	}
	return false
}

// TestWholeBodyReaders: what each says of a request, and writes of it, is
// what it did decoding it whole, for any request; and none writes in it.
func TestWholeBodyReaders(t *testing.T) {
	acted, least, rounds := map[string]int{}, 50, 20000
	if raceOn {
		least, rounds = 0, 1500
	}
	for seed := range int64(rounds) {
		r := tidyJSON{rand.New(rand.NewSource(seed))}
		body := r.turn()
		was := bytes.Clone(body)
		same := func(name string, got, want any) {
			t.Helper()
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("seed %d: %s of\n%s\ngave %.900v\nwant %.900v", seed, name, body, got, want)
			}
		}
		wrote := func(name string, got []byte, ok bool, want []byte, wantOK bool) {
			t.Helper()
			same(name, fmt.Sprint(ok, string(got)), fmt.Sprint(wantOK, string(want)))
			if ok {
				acted[name]++
			}
		}

		got, want := desktopProbe(body), decodedProbe(body)
		same("desktopProbe", got, want)
		if want {
			acted["desktopProbe"]++
		}
		got, want = predictionWantsObject(body), decodedWantsObject(body)
		same("predictionWantsObject", got, want)
		acted[fmt.Sprint("predictionWantsObject ", want)]++
		b, ok := withoutAgentMessages(body)
		wb, wok := decodedNoAgents(body)
		wrote("withoutAgentMessages", b, ok, wb, wok)
		for _, proto := range []provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic} {
			names := []string(nil)
			if json.Valid(body) {
				names = decodedCalls(proto, body)
			}
			same("calledNames "+string(proto), fmt.Sprint(calledNames(proto, body)), fmt.Sprint(names))
			acted["calledNames "+string(proto)] += len(names)
			if proto != provider.Anthropic {
				b, ok = withoutToolStrict(proto, body)
				wb, wok = decodedNoStrict(proto, body)
				wrote("withoutToolStrict "+string(proto), b, ok, wb, wok)
			}
		}

		for _, proto := range []provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic} {
			b, _, ok := withHistoryTools(proto, body)
			if had, found, _ := topMember(body, "tool_choice"); ok && found {
				got, _, _ := topMember(b, "tool_choice")
				same("withHistoryTools' tool_choice", numbered(got), numbered(had))
				acted["tool_choice"]++
			}
		}
		shape, ok := codexShape(body)
		wshape, wok := decodedShape(body)
		same("codexShape", ok, wok)
		if ok {
			same("codexShape's fields", shape.fields, wshape.fields)
			same("codexShape's items", shape.sums, wshape.sums)
			acted["codexShape"]++
		}

		var q struct {
			Input []json.RawMessage `json:"input"`
		}
		if json.Unmarshal(body, &q) == nil {
			for _, raw := range q.Input {
				sum, ok := codexSocketItem(raw)
				m, wok := decodedItem(raw)
				var wsum itemSum
				members := map[string]itemSum{}
				if wok {
					b, _ := json.Marshal(m)
					wsum = sha256.Sum256(b)
					for k, v := range m {
						b, _ := json.Marshal(v)
						members[k] = sha256.Sum256(b)
					}
					acted["codexSocketItem"]++
				}
				if ok != wok || sum != wsum {
					w, _ := json.Marshal(m)
					d := itemDigest{t: tidy{html: true, bare: true}}
					d.write(raw)
					t.Fatalf("seed %d: codexSocketItem of\n%s\nreads %s, %v\nwant  %s, %v", seed, raw, d.buf, ok, w, wok)
				}
				if sh := codexShapeOf(raw); !maps.Equal(sh.members, members) {
					t.Fatalf("seed %d: codexShapeOf of\n%s\nhas %d members, want %d, or others", seed, raw, len(sh.members), len(members))
				}
			}
		}
		if !bytes.Equal(body, was) {
			t.Fatalf("seed %d: the request was written in:\n%s\nwas\n%s", seed, body, was)
		}
	}
	for _, name := range []string{"desktopProbe", "predictionWantsObject true", "predictionWantsObject false", "withoutAgentMessages",
		"calledNames " + string(provider.Chat), "calledNames " + string(provider.Responses), "calledNames " + string(provider.Anthropic),
		"withoutToolStrict " + string(provider.Chat), "withoutToolStrict " + string(provider.Responses), "codexSocketItem", "codexShape", "tool_choice"} {
		if acted[name] < least {
			t.Errorf("%s had something to do in %d requests: that proves little", name, acted[name])
		}
	}
}

// TestCodexSocketItemBare: what is left out of an item before it is
// compared, member by member.
func TestCodexSocketItemBare(t *testing.T) {
	for in, want := range map[string]string{
		`{"type":"message","id":"i","status":"completed","internal_chat_message_metadata_passthrough":{"a":1}}`: `{"type":"message"}`,
		`{"content":[{"type":"output_text","text":"a","annotations":[{"b":1}],"logprobs":[1]}]}`:                `{"content":[{"text":"a","type":"output_text"}]}`,
		`{"b":null,"a":[],"c":{"id":"kept","status":"kept","d":null}}`:                                          `{"c":{"id":"kept","status":"kept"}}`,
		`{"a":[[]],"b":[null],"c":{},"d":{"e":[]}}`:                                                             `{"a":[[]],"b":[null],"c":{},"d":{}}`,
		`{"a":1,"a":null}`: `{}`,
		`{"a":null,"a":1}`: `{"a":1}`,
		`{"id":"i","annotations":[1],"a":[ ],"b":null}`:    `{}`,
		`{"\u0069d":"i","annotation\u0073":[1],"IDs":"i"}`: `{"IDs":"i"}`,
		`{"b":1.50,"a":"<&>\u003c\/"}`:                     `{"a":"\u003c\u0026\u003e\u003c/","b":1.50}`,
	} {
		d := itemDigest{t: tidy{html: true, bare: true}}
		if ok := d.write([]byte(in)); !ok || string(d.buf) != want {
			t.Errorf("%s\nis compared as %s, %v\nwant           %s", in, d.buf, ok, want)
		}
	}
	for _, in := range []string{`[]`, `"x"`, `null`, `1`, ``, ` `} {
		if _, ok := codexSocketItem([]byte(in)); ok {
			t.Errorf("codexSocketItem(%q) took what is no object", in)
		}
	}
}

// longTurn is a conversation of n rounds: a word, a call and its answer.
func longTurn(proto provider.Protocol, n int) []byte {
	var b strings.Builder
	said := strings.Repeat("what a tool printed, <b> \\\"said\\\" 中文\\n", 12)
	if proto == provider.Anthropic {
		b.WriteString(`{"model":"claude-opus-5-6","max_tokens":4096,"system":[{"type":"text","text":"You are."}],"messages":[`)
	} else {
		b.WriteString(`{"model":"gpt-5.6","prompt_cache_key":"k","store":false,"input":[`)
	}
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		if proto == provider.Anthropic {
			fmt.Fprintf(&b, `{"role":"assistant","content":[{"type":"text","text":"line %d"},{"type":"tool_use","id":"t%d","name":"read","input":{"path":"/tmp/%d"}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"t%d","content":"%s"}]}`, i, i, i, i, said)
			continue
		}
		fmt.Fprintf(&b, `{"type":"message","id":"m%d","role":"assistant","content":[{"type":"output_text","text":"line %d","annotations":[]}]},{"type":"function_call","call_id":"c%d","name":"read","arguments":"{\"path\":\"/tmp/%d\"}"},{"type":"function_call_output","call_id":"c%d","output":"%s"}`, i, i, i, i, i, said)
	}
	if proto == provider.Anthropic {
		return []byte(b.String() + `,{"role":"user","content":"go on"}],"tools":[{"name":"read","input_schema":{"type":"object"}}],"stream":true}`)
	}
	return []byte(b.String() + `,{"type":"message","role":"user","content":[{"type":"input_text","text":"go on"}]}],"tools":[{"type":"function","name":"read","parameters":{"type":"object"}}],"text":{"format":{"schema":{"required":["title"],"properties":{"title":{"type":"string"}}}}},"stream":true}`)
}

// wholeBodyReaders are readers given a request that have nothing to change
// in a plain one.
func wholeBodyReaders() map[provider.Protocol]map[string]func(body []byte) any {
	bools := func(f func([]byte) ([]byte, bool)) func([]byte) any {
		return func(b []byte) any { _, ok := f(b); return ok }
	}
	tools := func(proto provider.Protocol) func([]byte) any {
		return func(b []byte) any { _, added, ok := withHistoryTools(proto, b); return fmt.Sprint(added, ok) }
	}
	return map[provider.Protocol]map[string]func(body []byte) any{
		provider.Anthropic: {
			"small":            func(b []byte) any { return small(b) },
			"hasTools":         func(b []byte) any { return hasTools(b) },
			"withSystemOnTop":  func(b []byte) any { return len(withSystemOnTop(b)) },
			"withTokenFloor":   bools(func(b []byte) ([]byte, bool) { return withTokenFloor(b, 16) }),
			"withHistoryTools": tools(provider.Anthropic),
		},
		provider.Responses: {
			"compactKey":            func(b []byte) any { return compactKey(b) },
			"titleShapeOf":          func(b []byte) any { return fmt.Sprint(titleShapeOf(b)) },
			"predictionWantsObject": func(b []byte) any { return predictionWantsObject(b) },
			"hasOtherItem":          func(b []byte) any { return hasOtherItem(b) },
			"withoutAgentMessages":  bools(withoutAgentMessages),
			"withTokenFloor":        bools(func(b []byte) ([]byte, bool) { return withTokenFloor(b, 16) }),
			"withHistoryTools":      tools(provider.Responses),
			"codexShape":            func(b []byte) any { s, ok := codexShape(b); return ok && len(s.sums) > 0 },
		},
	}
}

// TestWholeBodyNotReadAgain: a request the gateway holds was checked when
// it came, so none of its readers goes through all of it again to find a
// field: a byte that isn't JSON, put in the conversation after that check,
// is not met. Each such read took about 4.5 ms of a request of 1.3 MB.
func TestWholeBodyNotReadAgain(t *testing.T) {
	for proto, readers := range wholeBodyReaders() {
		body := longTurn(proto, 1000)
		at := bytes.Index(body[len(body)/2:], []byte("what a tool")) + len(body)/2
		for name, read := range readers {
			if name == "codexShape" {
				continue // compares every item
			}
			broken := bytes.Clone(body)
			off := holdBodyScoped(broken, nil)
			want := read(broken)
			broken[at] = 1
			if json.Valid(broken) {
				t.Fatal("the request is still JSON")
			}
			if got := read(broken); !reflect.DeepEqual(got, want) {
				t.Errorf("%s of a held %s request gave %v, then %v once its middle was no JSON: it read it all", name, proto, want, got)
			}
			broken[at] = body[at]
			off()
		}
	}
}

// TestWholeBodyAllocs: reading a long conversation doesn't copy it, nor
// make a value for each thing in it.
func TestWholeBodyAllocs(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates too")
	}
	for proto, readers := range wholeBodyReaders() {
		body := longTurn(proto, 1000)
		off := holdBodyScoped(body, nil)
		for name, read := range readers {
			least := uint64(math.MaxUint64)
			for range 5 { // another goroutine may allocate meanwhile
				var was, is runtime.MemStats
				runtime.ReadMemStats(&was)
				read(body)
				runtime.ReadMemStats(&is)
				least = min(least, is.TotalAlloc-was.TotalAlloc)
			}
			if most := uint64(len(body) / 4); least > most {
				t.Errorf("%s takes %d bytes to read a %s request of %d, want %d at most", name, least, proto, len(body), most)
			}
		}
		off()
	}
}
