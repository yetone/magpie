package gateway

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Each tool with no name of its own is looked at for Google's tools, and
// was found by its place from the request's start: 100,000 of them, a 2 MB
// request, kept a core busy for minutes. Google's own among them are still
// found, where they stand.
func TestManyToolsWithNoNameAreReadOnce(t *testing.T) {
	fresh(t)
	const said = `{"id":"c","object":"chat.completion","model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`
	up := &fake{t: t, reply: said, ctype: "application/json"}
	setup(t, provider.Chat, up)
	many := strings.Repeat(`{"type":"function"},`, 100_000)
	body := `{"model":"fake/m1","messages":[{"role":"user","content":"hi"}],"tools":[{"googleSearch":{}},` + many +
		`{"type":"url_context"},{"type":"function","function":{"name":"look","parameters":{"type":"object"}}}]}`
	inOneGo(t, "100,000 tools with no name", func() {
		if code, out := post(t, "/v1/chat/completions", body); code != http.StatusOK {
			t.Fatalf("answered %d: %.200s", code, out)
		}
	})
	r, err := parseChat([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if !r.WebSearch || len(r.GoogleTools) != 1 || !strings.Contains(string(r.GoogleTools[0]), "urlContext") {
		t.Fatalf("Google's own tools read as search %v, %s", r.WebSearch, r.GoogleTools)
	}
	if n := len(r.Tools); n != 100_001 || r.Tools[n-1].Name != "look" {
		t.Fatalf("%d tools read", n)
	}
}

// A saved session is resumed when the request still has every tool it
// called: each name was looked for through every tool.
func TestManyToolsCoverManyNames(t *testing.T) {
	const n = 100_000
	names, tools := map[string]bool{}, make([]Tool, n)
	for i := range tools {
		tools[i].Name = "tool_" + strings.Repeat("x", 20) + strconv.Itoa(i)
		names[tools[i].Name] = true
	}
	inOneGo(t, "100,000 names among 100,000 tools", func() {
		if !toolsCover(tools, names) {
			t.Fatal("tools it has were not found")
		}
	})
	names["gone"] = true
	if toolsCover(tools, names) {
		t.Fatal("a tool it hasn't was found")
	}
	if !toolsCover(nil, nil) || toolsCover(nil, names) {
		t.Fatal("no tools cover no names, and nothing else")
	}
	if two := []Tool{{Name: "a"}, {Name: "a"}}; toolsCover(two, map[string]bool{"a": true, "b": true}) {
		t.Fatal("one tool told twice stood for two")
	}
}
