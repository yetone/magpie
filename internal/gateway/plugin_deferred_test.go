package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
)

// #7350 (jjaychen1e): a plugin's Anthropic route was sent Claude Code's
// deferred tools as written, as Anthropic's API takes them. Devin's plugin
// speaks Messages to magpie but flattens the tools into its own prompt,
// so DeferredToolPlaceholder was a tool the model could call, the tool
// ToolSearch loaded was a tool_reference it couldn't read, and a tool
// loaded by its definition was never declared. A plugin's provider is
// sent them declared, as a translated route sends them: no placeholder,
// no defer_loading, a definition carried inline on the tools list, and a
// reference as the text saying the tool is loaded. One whose config hook
// says its upstream takes them in place (deferredTools) is sent them as
// written.
func TestPluginSentDeferredToolsDeclared(t *testing.T) {
	cc, err := os.ReadFile("testdata/claude-code-2.1.327-toolsearch.json")
	if err != nil {
		t.Fatal(err)
	}
	// a newer build's blocks: Read loaded by a tool_addition carrying its
	// definition, TaskStop by ToolSearch answering with its definition
	defs := `{"model":"m","max_tokens":32,"stream":true,
		"tools":[{"name":"ToolSearch","description":"search tools","input_schema":{"type":"object"}},
			{"name":"DeferredToolPlaceholder","description":"Reserved placeholder that keeps deferred tool loading active; never call this tool.","input_schema":{"type":"object"},"defer_loading":true}],
		"messages":[{"role":"user","content":[{"type":"text","text":"hi"},` + ccAddDef + `]},
			{"role":"assistant","content":[{"type":"tool_use","id":"toolu_02","name":"ToolSearch","input":{"query":"select:TaskStop"}}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_02","content":[{"type":"tool_definition","definition":{"name":"TaskStop","description":"Stop a task.","input_schema":{"type":"object"}}}]}]}]}`
	for _, c := range []struct {
		name, body string
		inPlace    bool
		declared   []string
		loaded     map[string]string // a tool_result's tool_use_id: the tool said loaded
	}{
		{name: "claude code 2.1.327", body: string(cc), declared: []string{"ToolSearch", "WebFetch", "Write"}, loaded: map[string]string{"toolu_x0": "WebFetch"}},
		{name: "definitions", body: defs, declared: []string{"ToolSearch", "Read", "TaskStop"}, loaded: map[string]string{"toolu_02": "TaskStop"}},
		{name: "in place", body: string(cc), inPlace: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.inPlace {
				t.Setenv("FAKE_DEFERRED", "1")
			}
			var mu sync.Mutex
			var sent []byte
			pid := besideFake(t, "fakeco", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				mu.Lock()
				sent = b
				mu.Unlock()
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, sse(`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"fake-claude","content":[],"usage":{"input_tokens":5}}}`,
					`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
					`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"fetched"}}`,
					`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
					`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`,
					`event: message_stop`+"\n"+`data: {"type":"message_stop"}`))
			}))
			var m map[string]json.RawMessage
			if err := json.Unmarshal([]byte(c.body), &m); err != nil {
				t.Fatal(err)
			}
			m["model"], _ = json.Marshal(pid + "/fake-claude")
			body, _ := json.Marshal(m)
			rec := httptest.NewRecorder()
			New().Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/messages", bytes.NewReader(body)))
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), "fetched") {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(sent) == 0 {
				t.Fatal("the plugin's upstream was asked nothing")
			}
			if c.inPlace {
				for _, want := range []string{`"defer_loading"`, `"DeferredToolPlaceholder"`, `"tool_reference"`} {
					if !bytes.Contains(sent, []byte(want)) {
						t.Errorf("said to take deferred tools in place, the plugin wasn't sent %s", want)
					}
				}
				return
			}
			for _, gone := range []string{`"defer_loading"`, `"DeferredToolPlaceholder"`, `"tool_reference"`, `"tool_definition"`, `"tool_addition"`} {
				if bytes.Contains(sent, []byte(gone)) {
					t.Errorf("the plugin was sent %s", gone)
				}
			}
			names := map[string]bool{}
			gjson.GetBytes(sent, "tools.#.name").ForEach(func(_, n gjson.Result) bool {
				names[n.String()] = true
				return true
			})
			for _, n := range c.declared {
				if !names[n] {
					t.Errorf("%s isn't declared: %v", n, names)
				}
			}
			for id, tool := range c.loaded {
				res := gjson.GetBytes(sent, `messages.#.content.#(tool_use_id=="`+id+`")|0`)
				if !res.Exists() {
					t.Fatalf("the tool_result for %s is gone: %s", id, gjson.GetBytes(sent, "messages"))
				}
				if !strings.Contains(res.Get("content").Raw, toolLoadedText(tool)) {
					t.Errorf("the tool_result for %s doesn't say %s is loaded: %s", id, tool, res.Raw)
				}
			}
		})
	}
}
