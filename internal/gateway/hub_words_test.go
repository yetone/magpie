package gateway

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// A request of a few hundred bytes doesn't keep a core busy for seconds.
// What is near a wrong name is told from the tools' names, but every
// description was read again for each word of it (1.6 s for 255 bytes over
// 500 tools, and a batch holds 100 calls), and a query was looked for by
// each of its words, 700 two-letter ones in its 2 KB.
func TestHubManyWordsAreCheap(t *testing.T) {
	fresh(t)
	var ts []HubTool
	for i := range 4000 {
		var b strings.Builder
		for j := range 100 {
			fmt.Fprintf(&b, "word%d creates ", (i*31+j*7)%900)
		}
		desc, _ := json.Marshal(b.String())
		tool := fmt.Sprintf("do_%d", i)
		ts = append(ts, HubTool{Server: "fs", Tool: tool, Spec: map[string]json.RawMessage{
			"name": json.RawMessage(`"` + tool + `"`), "description": desc,
			"inputSchema": json.RawMessage(`{"type":"object"}`),
		}})
	}
	ts = append(ts, HubTool{Server: "github", Tool: "create_issue", Spec: hubSpec("create_issue")})
	withHub(t, &fakeHub{on: true,
		tools:   map[string][]HubTool{"opencode": ts},
		servers: map[string][]HubServer{"opencode": {{Name: "github"}, {Name: "fs"}}},
	})
	h := lanGuard(New().Handler())
	call := func(tool string, args map[string]any) string {
		t.Helper()
		b, _ := json.Marshal(args)
		m := readMCP(t, hubPost(h, "opencode", here, toolsCall(tool, string(b))))
		if m.Error != nil || len(m.Result.Content) == 0 {
			t.Fatalf("%s: %+v", tool, m)
		}
		return m.Result.Content[0].Text
	}
	var words strings.Builder
	for a := 'a'; a <= 'z'; a++ {
		for b := 'a'; b <= 'z'; b++ {
			fmt.Fprintf(&words, "%c%c ", a, b)
		}
	}
	many := words.String()
	inOneGo(t, "call_tool of a wrong name of 80 words", func() {
		if got := call(hubCallTool, map[string]any{"name": "issue " + many[:240]}); !strings.Contains(got, "Close to it:\n- github__create_issue") {
			t.Errorf("call_tool: %.300q", got)
		}
	})
	inOneGo(t, "find_tools of 676 words", func() {
		if got := call(hubFindTool, map[string]any{"query": many}); !strings.Contains(got, "No tool was found") {
			t.Errorf("find_tools: %.300q", got)
		}
	})
	// a query as people write one finds what it did
	if got := call(hubFindTool, map[string]any{"query": "create an issue"}); !strings.Contains(got, "github__create_issue") {
		t.Errorf("find_tools: %.300q", got)
	}
}
