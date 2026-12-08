package gateway

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// longChatConversation is a Chat request as an agent sends one deep in a
// session: a long system prompt, turns tools are called in, each tool's
// output several KB of lines, and a tool named web_search on offer. Some
// words of it say "video".
func longChatConversation(turns int) string {
	var msgs []map[string]any
	msgs = append(msgs, map[string]any{"role": "system", "content": strings.Repeat("You are a coding agent. Follow the rules of the repository.\n", 300)})
	line := "func handler(w http.ResponseWriter, r *http.Request) { // serves the video page\n"
	for i := range turns {
		id := fmt.Sprintf("call_%d", i)
		msgs = append(msgs,
			map[string]any{"role": "user", "content": fmt.Sprintf("Step %d: read the next file and fix what is wrong in it.", i)},
			map[string]any{"role": "assistant", "content": "Reading it.", "tool_calls": []any{map[string]any{"id": id, "type": "function", "function": map[string]any{"name": "read_file", "arguments": fmt.Sprintf(`{"path":"internal/x/file_%d.go"}`, i)}}}},
			map[string]any{"role": "tool", "tool_call_id": id, "content": strings.Repeat(line, 80)},
		)
	}
	b, _ := json.Marshal(map[string]any{
		"model":    "group/g",
		"messages": msgs,
		"tools": []any{
			map[string]any{"type": "function", "function": map[string]any{"name": "read_file", "parameters": map[string]any{"type": "object"}}},
			map[string]any{"type": "function", "function": map[string]any{"name": "web_search", "parameters": map[string]any{"type": "object"}}},
		},
	})
	return string(b)
}

// What serving one long request through a group allocates, with a member
// too small for it (MAGPIE_BENCH=1).
func TestServedParseBench(t *testing.T) {
	if os.Getenv("MAGPIE_BENCH") == "" {
		t.Skip("MAGPIE_BENCH=1")
	}
	fresh(t)
	small := &scripted{replies: []reply{{200, "", chatOK}}}
	big := &scripted{replies: []reply{{200, "", chatOK}}}
	roomyMember(t, "small", 32000, small)
	roomyMember(t, "big", 1000000, big)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"small/m", "big/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	body := longChatConversation(120)
	for range 3 { // warm
		if code, out := postAs(t, s, "", body); code != 200 {
			t.Fatalf("%d %s", code, out)
		}
	}
	const n = 20
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	start := time.Now()
	for range n {
		postAs(t, s, "", body)
	}
	took := time.Since(start)
	runtime.ReadMemStats(&b)
	t.Logf("a request of %d KB: %.2f ms, %.2f MB, %d allocs (small %d, big %d)", len(body)>>10,
		float64(took.Microseconds())/1000/n, float64(b.TotalAlloc-a.TotalAlloc)/n/(1<<20), (b.Mallocs-a.Mallocs)/n, small.n, big.n)
}
