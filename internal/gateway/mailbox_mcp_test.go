package gateway

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/mailbox"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// mailboxCall is one tools/call of the mailbox server from this computer,
// sent with hdr, and its text, whether it is an error, and its
// structuredContent.
func mailboxCall(t *testing.T, h http.Handler, tool, args, meta string, hdr ...string) (string, bool, map[string]any) {
	t.Helper()
	params := `{"name":"` + tool + `","arguments":` + args
	if meta != "" {
		params += `,"_meta":` + meta
	}
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":` + params + `}}`
	w := mcpPostTo(h, MailboxMCPPath, "127.0.0.1:50000", body, hdr...)
	m := readMCP(t, w)
	if m.Error != nil || len(m.Result.Content) != 1 {
		t.Fatalf("%s: %+v", tool, m)
	}
	var sc struct {
		Result struct {
			StructuredContent map[string]any `json:"structuredContent"`
		}
	}
	json.Unmarshal(w.Body.Bytes(), &sc)
	return m.Result.Content[0].Text, m.Result.IsError, sc.Result.StructuredContent
}

// Two agents in two harnesses talk in one channel: each message is kept
// with the agent that posted it (named by the hub's _meta, the stdio
// bridge's client header, or the session's initialize), its folder and
// its time, and each reads on from its own cursor.
func TestMailboxMCPTwoAgents(t *testing.T) {
	fresh(t)
	// the agents as package agent names them in magpie (not linked here)
	was := usage.PluginAgents
	usage.PluginAgents = func() []usage.Known {
		return []usage.Known{{ID: "claude", Names: []string{"claude"}, UA: []string{"claude-cli", "claude-code"}}}
	}
	t.Cleanup(func() { usage.PluginAgents = was })
	h := lanGuard(New().Handler())
	list := readMCP(t, mcpPostTo(h, MailboxMCPPath, "127.0.0.1:50000", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	var names []string
	for _, tl := range list.Result.Tools {
		names = append(names, tl.Name)
	}
	if strings.Join(names, ",") != "list_channels,post,read,wait" {
		t.Fatalf("tools: %v", names)
	}
	if said, isErr, _ := mailboxCall(t, h, mailboxListTool, `{}`, ""); isErr || !strings.Contains(said, "No channels yet") {
		t.Fatalf("empty list: %q", said)
	}
	api := filepath.Join(t.TempDir(), "api")
	web := filepath.Join(t.TempDir(), "web")
	// Claude Code through `magpie mcp mailbox`: the bridge names the client
	// and the folder
	claude := []string{MemoryClientHeader, "claude-code", MemoryCwdHeader, api}
	said, isErr, sc := mailboxCall(t, h, mailboxPostTool, `{"channel":"#Build","text":"I take the API; who has the web page?","as":"planner"}`, "", claude...)
	if isErr || !strings.Contains(said, "message 1") || sc["channel"] != "build" {
		t.Fatalf("claude's post: %q %v", said, sc)
	}
	// Codex behind the router: its _meta names the client and its roots
	meta := `{"magpie/client":"codex-mcp-client","magpie/roots":["` + fileURI(web) + `"]}`
	said, isErr, _ = mailboxCall(t, h, mailboxPostTool, `{"channel":"build","text":"I have the web page.","reply_to":"1"}`, meta)
	if isErr || !strings.Contains(said, "message 2") {
		t.Fatalf("codex's post: %q", said)
	}
	// OpenCode over HTTP: it named itself at initialize alone
	init := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"opencode","version":"1"}}}`
	w := mcpPostTo(h, MailboxMCPPath, "127.0.0.1:50000", init)
	sid := w.Header().Get("Mcp-Session-Id")
	if readMCP(t, w).Result.ServerInfo.Name != mailboxServerName || sid == "" {
		t.Fatalf("initialize: %s", w.Body)
	}
	mailboxCall(t, h, mailboxPostTool, `{"channel":"build","text":"I'll review both."}`, "", "Mcp-Session-Id", sid)

	// Codex reads from the start: every message, with who and where
	said, _, sc = mailboxCall(t, h, mailboxReadTool, `{"channel":"build","since":0}`, meta)
	for _, want := range []string{"[1] planner (claude), ", ", in api:\nI take the API", "[2] codex, ", ", in web, replying to [1]:", "[3] opencode, ", "read on from since 3"} {
		if !strings.Contains(said, want) {
			t.Errorf("read lacks %q:\n%s", want, said)
		}
	}
	if sc["next"] != float64(3) || sc["more"] != false {
		t.Fatalf("structured: %v", sc)
	}
	msgs, _ := sc["messages"].([]any)
	if len(msgs) != 3 {
		t.Fatalf("messages: %v", sc["messages"])
	}
	first, _ := msgs[0].(map[string]any)
	if first["agent"] != "claude" || first["as"] != "planner" || first["folder"] != api || first["at"] == "" {
		t.Fatalf("kept as %v", first)
	}
	// Claude reads on from its own cursor, two at a time
	said, _, sc = mailboxCall(t, h, mailboxReadTool, `{"channel":"build","since":1,"limit":1}`, "", claude...)
	if !strings.Contains(said, "[2] codex") || strings.Contains(said, "[3]") || sc["next"] != float64(2) || sc["more"] != true || !strings.Contains(said, "More are there already") {
		t.Fatalf("since 1 limit 1: %q %v", said, sc)
	}
	said, _, _ = mailboxCall(t, h, mailboxReadTool, `{"channel":"build","since":3}`, "", claude...)
	if !strings.Contains(said, "No messages in build after 3") {
		t.Fatalf("caught up: %q", said)
	}
	said, _, sc = mailboxCall(t, h, mailboxListTool, `{}`, "")
	if !strings.Contains(said, "build: 3 messages, last 3 by opencode at ") {
		t.Fatalf("list: %q", said)
	}
}

// A wait gives the message another agent posts meanwhile, and with
// nothing posted ends at its timeout, saying where to wait again from.
func TestMailboxMCPWait(t *testing.T) {
	fresh(t)
	h := lanGuard(New().Handler())
	mailboxCall(t, h, mailboxPostTool, `{"channel":"done","text":"started"}`, "", MemoryClientHeader, "claude-code")
	start := time.Now()
	said, isErr, sc := mailboxCall(t, h, mailboxWaitTool, `{"channel":"done","since":1,"timeout":"1"}`, "")
	if isErr || !strings.Contains(said, "No new message in done yet. Wait again from since 1.") || sc["next"] != float64(1) || time.Since(start) > 20*time.Second {
		t.Fatalf("timed out: %q %v", said, sc)
	}
	got := make(chan string, 1)
	go func() {
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"wait","arguments":{"channel":"done","since":1,"timeout":30}}}`
		w := mcpPostTo(h, MailboxMCPPath, "127.0.0.1:50000", body)
		got <- w.Body.String()
	}()
	mailboxCall(t, h, mailboxPostTool, `{"channel":"done","text":"the API is done","reply_to":1}`, "", MemoryClientHeader, "codex-mcp-client")
	select {
	case b := <-got:
		if !strings.Contains(b, "[2] codex") || !strings.Contains(b, "the API is done") {
			t.Fatalf("woken with %s", b)
		}
	case <-time.After(40 * time.Second):
		t.Fatal("the wait never ended")
	}
}

// A wait with Accept: text/event-stream and a _meta.progressToken answers
// on a Streamable HTTP event stream, sending notifications/progress
// heartbeats while it blocks and ending with the tool result (zhDoveLie on
// X). The schema accepts up to 300s (default 30s); a wait without a token
// or without SSE stays plain JSON.
func TestMailboxMCPWaitProgressSSE(t *testing.T) {
	fresh(t)
	wasEvery := mailboxProgressEvery
	mailboxProgressEvery = 25 * time.Millisecond
	t.Cleanup(func() { mailboxProgressEvery = wasEvery })

	h := lanGuard(New().Handler())
	listW := mcpPostTo(h, MailboxMCPPath, "127.0.0.1:50000", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	var listResp struct {
		Result struct {
			Tools []struct {
				Name        string `json:"name"`
				InputSchema struct {
					Properties struct {
						Timeout struct {
							Maximum int `json:"maximum"`
							Default int `json:"default"`
						} `json:"timeout"`
					} `json:"properties"`
				} `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(listW.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("tools/list decode: %v", err)
	}
	var gotMax, gotDef int
	for _, tl := range listResp.Result.Tools {
		if tl.Name == mailboxWaitTool {
			gotMax = tl.InputSchema.Properties.Timeout.Maximum
			gotDef = tl.InputSchema.Properties.Timeout.Default
		}
	}
	if gotMax != 300 || gotDef != 30 {
		t.Fatalf("wait timeout schema: max=%d default=%d, want max=300 default=30", gotMax, gotDef)
	}

	mailboxCall(t, h, mailboxPostTool, `{"channel":"sync","text":"start"}`, "", MemoryClientHeader, "claude-code")

	// Streamable HTTP with progressToken: heartbeats arrive before the result.
	for _, tok := range []string{`"wait-tok"`, `7`} {
		_, _, sc := mailboxCall(t, h, mailboxReadTool, `{"channel":"sync"}`, "")
		since := int64(sc["next"].(float64))
		done := make(chan []map[string]json.RawMessage, 1)
		go func() {
			body := `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"wait","arguments":{"channel":"sync","since":` + strconv.FormatInt(since, 10) + `,"timeout":300},"_meta":{"progressToken":` + tok + `}}}`
			w := mcpPostTo(h, MailboxMCPPath, "127.0.0.1:50000", body, "Accept", "application/json, text/event-stream")
			done <- noteEvents(t, w)
		}()
		time.Sleep(85 * time.Millisecond)
		mailboxCall(t, h, mailboxPostTool, `{"channel":"sync","text":"reply for `+strings.Trim(tok, `"`)+`"}`, "", MemoryClientHeader, "codex-mcp-client")
		var evs []map[string]json.RawMessage
		select {
		case evs = <-done:
		case <-time.After(10 * time.Second):
			t.Fatalf("token %s: wait never finished", tok)
		}
		if len(evs) < 3 {
			t.Fatalf("token %s: got %d events %v, want >=2 progress heartbeats + result", tok, len(evs), evs)
		}
		prev := 0.0
		for i, ev := range evs[:len(evs)-1] {
			if string(ev["method"]) != `"notifications/progress"` {
				t.Fatalf("token %s: event %d method=%s, want notifications/progress", tok, i, ev["method"])
			}
			var p struct {
				ProgressToken json.RawMessage `json:"progressToken"`
				Progress      float64         `json:"progress"`
				Message       string          `json:"message"`
			}
			json.Unmarshal(ev["params"], &p)
			if string(p.ProgressToken) != tok || p.Progress <= prev || !strings.Contains(p.Message, "sync") {
				t.Fatalf("token %s: bad progress event %d: %s", tok, i, ev["params"])
			}
			prev = p.Progress
		}
		last := evs[len(evs)-1]
		if string(last["id"]) != "9" || !strings.Contains(string(last["result"]), "reply for "+strings.Trim(tok, `"`)) {
			t.Fatalf("token %s: final event %v", tok, last)
		}
	}

	// Without progressToken (even with SSE Accept), response stays JSON.
	w := mcpPostTo(h, MailboxMCPPath, "127.0.0.1:50000",
		`{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"wait","arguments":{"channel":"sync","since":0,"timeout":300}}}`,
		"Accept", "application/json, text/event-stream")
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("without progressToken got Content-Type %q, want application/json", ct)
	}
	if m := readMCP(t, w); m.Error != nil || len(m.Result.Content) == 0 || !strings.Contains(m.Result.Content[0].Text, "start") {
		t.Fatalf("without progressToken result: %+v", m)
	}
}

// What a call can't do is said as the tool's error, and nothing is kept:
// a bad name, no text, too much text, a reply to nothing, a channel that
// isn't there; an unknown tool is the protocol's error.
func TestMailboxMCPRefusals(t *testing.T) {
	fresh(t)
	h := lanGuard(New().Handler())
	for _, c := range []struct{ tool, args, says string }{
		{mailboxPostTool, `{"channel":"a b","text":"x"}`, "a channel's name"},
		{mailboxPostTool, `{"channel":"con","text":"x"}`, "Windows"},
		{mailboxPostTool, `{"channel":"x","text":" "}`, "needs text"},
		{mailboxPostTool, `{"channel":"x","text":"` + strings.Repeat("y", mailbox.TextMost+1) + `"}`, "up to 16 KB"},
		{mailboxPostTool, `{"channel":"x","text":"y","reply_to":4}`, "no message 4"},
		{mailboxReadTool, `{"channel":"nowhere"}`, "no such channel"},
		{mailboxPostTool, `{"channel":3}`, "the arguments don't read"},
	} {
		said, isErr, _ := mailboxCall(t, h, c.tool, c.args, "")
		if !isErr || !strings.Contains(said, c.says) {
			t.Errorf("%s %.60s: %v %q", c.tool, c.args, isErr, said)
		}
	}
	if cs, _ := mailbox.List(); len(cs) != 0 {
		t.Fatalf("kept %+v", cs)
	}
	m := readMCP(t, mcpPostTo(h, MailboxMCPPath, "127.0.0.1:50000", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"delete","arguments":{}}}`))
	if m.Error == nil || m.Error.Code != -32602 {
		t.Fatalf("unknown tool: %+v", m)
	}
}

// What the agents here tell each other is theirs alone: another
// computer, even with a key, a web page and a held key are turned away.
// It is listed among magpie's own servers with its tools.
func TestMailboxMCPOnlyForAgentsHere(t *testing.T) {
	fresh(t)
	h := lanGuard(New().Handler())
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	for _, c := range []struct {
		name, addr string
		hdr        []string
	}{
		{"a page", "127.0.0.1:50000", []string{"Origin", "http://127.0.0.1:3425"}},
		{"a browser", "127.0.0.1:50000", []string{"User-Agent", "Mozilla/5.0", "Sec-Fetch-Mode", "cors"}},
		{"another computer", "192.0.2.7:4000", nil},
	} {
		if w := mcpPostTo(h, MailboxMCPPath, c.addr, list, c.hdr...); w.Code == 200 {
			t.Errorf("%s was answered: %s", c.name, w.Body)
		}
	}
	keys, secrets := newCaller(t, "Narrow")
	if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: []string{"relay/m1"}}); err != nil {
		t.Fatal(err)
	}
	post := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"post","arguments":{"channel":"x","text":"y"}}}`
	if w := mcpPostTo(h, MailboxMCPPath, "127.0.0.1:50000", post, "Authorization", "Bearer "+secrets[0]); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), provider.KeyHeldCode) {
		t.Fatalf("a held key: %d %s", w.Code, w.Body)
	}
	if cs, _ := mailbox.List(); len(cs) != 0 {
		t.Fatalf("kept %+v", cs)
	}
	if got := ownMCPNames(t, New()); got[mailboxServerName] != MailboxMCPPath {
		t.Fatalf("not listed: %v", got)
	}
	i := slices.IndexFunc(OwnMCPTools(t.Context()), func(s OwnMCPServer) bool { return s.Name == mailboxServerName })
	if i < 0 || strings.Join(OwnMCPTools(t.Context())[i].Tools, ",") != "list_channels,post,read,wait" {
		t.Fatalf("tools for the key picker: %v", OwnMCPTools(t.Context()))
	}
}
