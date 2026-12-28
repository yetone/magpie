package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// deepSize is about how much text the deepest value holds: a megabyte,
// less where the race detector makes every read slower.
func deepSize() int {
	if raceOn {
		return 1 << 18
	}
	return 1 << 20
}

// deepSchema is a tool's parameters of about deepSize, in many small
// values: they take longer to read past than one long text.
func deepSchema() string {
	var b strings.Builder
	b.WriteString(`{"type":"object","properties":{"p":{"type":"string"}`)
	for i := 0; b.Len() < deepSize(); i++ {
		fmt.Fprintf(&b, `,"p%d":{"type":"string"}`, i)
	}
	b.WriteString(`}}`)
	return b.String()
}

// inLevels is inner within n of open and shut.
func inLevels(open, inner, shut string, n int) string {
	return strings.Repeat(open, n) + inner + strings.Repeat(shut, n)
}

// Every level of a field of a key held to some models was read to its end
// again for its members: 1 MB in 9,000 levels took 6 to 14 seconds. What
// is too deep to be read may not name a model the key doesn't have.
func TestHeldKeysDeepFieldsAreReadInOneGo(t *testing.T) {
	const (
		chat = "/v1/chat/completions"
		resp = "/v1/responses"
	)
	schema := deepSchema()
	for _, c := range []struct{ name, path, before, after string }{
		{"a field nobody knows", chat, `"zz":`, ``},
		{"a tool's", chat, `"tools":[{"type":"zz","name":"zz","config":`, `}]`},
		{"extra_body", chat, `"extra_body":`, ``},
		{"models", chat, `"models":`, ``},
		{"fallbacks", chat, `"fallbacks":`, ``},
		{"plugins", chat, `"plugins":[{"id":"zz","a":`, `}]`},
		{"tool_choice", resp, `"tools":[{"type":"zz","name":"zz","model":"evil"}],"tool_choice":{"type":"allowed_tools","tools":`, `}`},
	} {
		for _, by := range []struct{ name, open, shut string }{
			{"objects", `{"a":`, `}`}, {"lists", `[`, `]`}, {"extra bodies", `{"extra_body":`, `}`}, {"tools", `{"type":"zz","tools":[`, `]}`},
		} {
			n := 9000 / len(by.shut)
			t.Run(c.name+" in "+by.name, func(t *testing.T) {
				f, secrets := heldPlan(t, heldReply)
				h := New().Handler()
				given := `"messages":[{"role":"user","content":"hi"}]`
				if c.path == resp {
					given = `"store":false,"input":"hi"`
				}
				body := `{"model":"plan/m1",` + given + `,` + c.before +
					inLevels(by.open, `{"type":"zz","model":"evil","b":`+schema+`}`, by.shut, n) + c.after + `}`
				inOneGo(t, "a megabyte 9,000 levels deep", func() {
					if w := askWith(h, secrets[0], c.path, "application/json", body); w.Code != 200 {
						t.Fatalf("%d %.200s", w.Code, w.Body)
					}
				})
				if f.calls == 0 || !json.Valid(f.got) {
					t.Fatalf("asked %d times, with %.200s", f.calls, f.got)
				}
				if bytes.Contains(f.got, []byte("evil")) {
					t.Errorf("the vendor was told another model: %.200s", f.got)
				}
			})
		}
	}
}

// A model's name is found right up to where fields are read, and past it;
// a value that deep that names none goes as it was written.
func TestHeldKeysFieldsAtAnyDepth(t *testing.T) {
	for _, n := range []int{1, heldDeep - 2, heldDeep - 1, heldDeep, heldDeep + 1, heldDeep + 2, 500} {
		for _, by := range []struct{ name, open, shut string }{
			{"objects", `{"a":`, `}`}, {"lists", `[`, `]`}, {"extra bodies", `{"extra_body":`, `}`},
		} {
			for _, names := range []string{`"model":"evil"`, `"judge_models":["evil"]`, `"fallbacks":[{"model":"evil"}]`,
				`"mod\u0065l" : "evil"`, `"tools":[{"type":"openrouter:advisor","parameters":{"model":"evil"}}]`} {
				f, secrets := heldPlan(t, heldReply)
				body := `{"model":"plan/m1","messages":[{"role":"user","content":"hi"}],"zz":` + inLevels(by.open, `{`+names+`}`, by.shut, n) + `}`
				if w := askWith(New().Handler(), secrets[0], "/v1/chat/completions", "application/json", body); w.Code != 200 {
					t.Fatalf("%s in %d %s: %d %s", names, n, by.name, w.Code, w.Body)
				}
				if !json.Valid(f.got) || bytes.Contains(f.got, []byte("evil")) {
					t.Errorf("%s in %d %s: sent %s", names, n, by.name, f.got)
				}
			}
			f, secrets := heldPlan(t, heldReply)
			plain := `"zz":` + inLevels(by.open, `{"b": "a \"model\": m", "c": ["model", "tools"], "d":{}}`, by.shut, n)
			body := `{"model":"plan/m1","messages":[{"role":"user","content":"hi"}],` + plain + `}`
			if w := askWith(New().Handler(), secrets[0], "/v1/chat/completions", "application/json", body); w.Code != 200 {
				t.Fatalf("plain in %d %s: %d %s", n, by.name, w.Code, w.Body)
			}
			if !bytes.Contains(f.got, []byte(plain)) {
				t.Errorf("plain in %d %s: sent %s", n, by.name, f.got)
			}
		}
	}
}

// Namespaces in one another were read to their ends again at each level,
// with any key: 1 MB in 4,000 of them took 8 to 18 seconds.
func TestDeepNamespacesAreReadInOneGo(t *testing.T) {
	schema := deepSchema()
	for _, proto := range []provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic} {
		for _, name := range []string{"s", "functions"} {
			space := inLevels(`{"type":"namespace","name":"`+name+`","description":"d","tools":[`,
				`{"type":"function","name":"look","description":"d","parameters":`+schema+`}`, `]}`, 4000)
			for _, c := range []struct{ name, fields string }{
				{"tools", `"input":"hi","tools":[` + space + `]`},
				{"found", `"input":[{"type":"message","role":"user","content":"hi"},{"type":"tool_search_call","call_id":"c1","execution":"client","arguments":{"query":"a"}},` +
					`{"type":"tool_search_output","call_id":"c1","execution":"client","status":"completed","tools":[` + space + `]}],` +
					`"tools":[{"type":"tool_search","execution":"client","description":"d","parameters":{"type":"object","properties":{}}}]`},
				{"added", `"input":[{"type":"additional_tools","role":"developer","tools":[` + space + `]},{"type":"message","role":"user","content":"hi"}]`},
			} {
				t.Run(fmt.Sprint(proto, " ", name, " ", c.name), func(t *testing.T) {
					f := &fake{t: t, reply: heldReply, ctype: "application/json"}
					setup(t, proto, f)
					body := `{"model":"fake/m1","store":false,` + c.fields + `}`
					inOneGo(t, "a megabyte in 4,000 namespaces", func() { post(t, "/v1/responses", body) })
					if f.calls == 0 {
						t.Error("the vendor wasn't asked")
					}
				})
			}
		}
	}
}

// The two that read a request's tools as JSON for a vendor of their own.
func TestDeepNamespacesOfOneVendor(t *testing.T) {
	deep := func(n int, name, schema string) []byte {
		return []byte(`{"model":"m","tools":[` + inLevels(`{"type":"namespace","name":"s","tools":[`,
			`{"type":"function","name":"`+name+`","description":"d","parameters":`+schema+`}`, `]}`, n) + `],"input":"hi"}`)
	}
	long := deep(4000, "look", deepSchema())
	inOneGo(t, "Mistral's tools", func() { mistralToolsOff(long) })
	inOneGo(t, "the ChatGPT backend's names", func() { provider.CodexToolNames(long) })
	for _, n := range []int{0, 1, 2} {
		if mistralToolsOff(deep(n, "look", "{}")) {
			t.Errorf("functions in %d namespaces are turned away", n)
		}
	}
	for _, n := range []int{0, 1, 3, 4, 5, 6, 40} {
		valid := deep(n, "look", "{}")
		var was, is any
		if got := provider.CodexToolNames(valid); json.Unmarshal(got, &is) != nil || json.Unmarshal(valid, &was) != nil || fmt.Sprint(was) != fmt.Sprint(is) {
			t.Errorf("a valid name in %d namespaces was changed: %s", n, got)
		}
		if got := provider.CodexToolNames(deep(n, "look at", "{}")); bytes.Contains(got, []byte(`look at`)) {
			t.Errorf("a name in %d namespaces stayed as it was: %s", n, got)
		}
	}
}

// A schema whose root is a union is folded however deep its tool is.
func TestUnionRootInDeepNamespacesIsFolded(t *testing.T) {
	for _, n := range []int{0, 1, namespacesDeep, namespacesDeep + 1, namespacesDeep + 2, 40} {
		body := []byte(`{"model":"m","tools":[` + inLevels(`{"type":"namespace","name":"s","tools":[`,
			`{"type":"function","name":"look","parameters":{"anyOf":[{"type":"object","properties":{"a":{"type":"string"}}}]}}`, `]}`, n) + `],"input":"hi"}`)
		if out, changed := objectRootsBody(provider.Responses, body); !changed || bytes.Contains(out, []byte(`"parameters":{"anyOf"`)) {
			t.Errorf("in %d namespaces: %s", n, out)
		}
	}
}

// Each tool a search found was compared with every one offered before it,
// and each one added to a namespace with all that namespace had.
func TestManyFoundToolsAreReadInOneGo(t *testing.T) {
	n := 100_000
	if raceOn {
		n = 10_000
	}
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, `{"type":"function","name":"t%d"},`, i)
	}
	many := b.String() + `{"type":"function","name":"t0"},{"type":"function","name":"old"}`
	space := func(tools string) string { return `{"type":"namespace","name":"s","tools":[` + tools + `]}` }
	const old = `{"type":"function","name":"old"}`
	search := `{"type":"tool_search","execution":"client","description":"d","parameters":{"type":"object","properties":{}}}`
	body := func(kind, tools, found string) []byte {
		item := `{"type":"additional_tools","role":"developer","tools":[` + found + `]}`
		if kind == "found" {
			item = `{"type":"tool_search_call","call_id":"c1","execution":"client","arguments":{"query":"a"}},` +
				`{"type":"tool_search_output","call_id":"c1","execution":"client","status":"completed","tools":[` + found + `]}`
		}
		return []byte(`{"model":"m","input":[` + item + `],"tools":[` + tools + `]}`)
	}
	// counted says how often "t0", "old" and the last tool are among the
	// tools of a body, in a namespace or beside it.
	counted := func(t *testing.T, body []byte) {
		t.Helper()
		for _, name := range []string{"t0", "old", fmt.Sprintf("t%d", n-1)} {
			if got := bytes.Count(body, []byte(`"name":"`+name+`"`)); got != 1 {
				t.Errorf("%s is there %d times", name, got)
			}
		}
	}
	t.Run("translated", func(t *testing.T) {
		var req *Request
		inOneGo(t, "reading them", func() {
			var err error
			if req, err = readResponses(body("found", search+`,`+old, many), false); err != nil {
				t.Fatal(err)
			}
		})
		var names []string
		for _, tool := range req.Tools {
			names = append(names, tool.Name)
		}
		if len(names) < n+1 {
			t.Fatalf("%d tools of %d", len(names), n+1)
		}
		slices.Sort(names)
		if left := len(slices.Compact(names)); left != len(req.Tools) {
			t.Errorf("%d tools, %d names", len(req.Tools), left)
		}
	})
	t.Run("added", func(t *testing.T) {
		in := body("added", space(old), space(many))
		var out []byte
		inOneGo(t, "lifting them", func() { out = liftTools(in, true) })
		counted(t, out)
	})
	for _, inPlace := range []bool{false, true} {
		t.Run(fmt.Sprint("found, in place ", inPlace), func(t *testing.T) {
			in := body("found", search+`,`+space(old), space(many))
			var out []byte
			inOneGo(t, "adding them", func() { out, _ = searchAsFunctionIn(in, inPlace) })
			counted(t, out)
		})
	}
}
