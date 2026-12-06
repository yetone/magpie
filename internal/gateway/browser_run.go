package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/coderun"
)

// The run action is the browser's code mode: a script, the body of an
// async function, calls browser.<action>({...}) for each step, so a form
// filled in, a list paged through or a menu opened and an item chosen is
// one call of the model's, not one call a step with the page read back
// each time. It runs as run_code's scripts do (hub_code.go): moejs in a
// process of its own, with nothing of the computer's, its only reach the
// browser tool. Each step is carried out as a call of its own would be
// (browserToolCall), one at a time in the order the script asks, and the
// script reads its answer as text, the page in it whole. What the model
// gets back is what the script returns and logs, then, when a step acted
// on the page, the page as it is after the script: what changed since the
// model last read it (browser_diff.go).

// browserRunTool is the run action's tool, which the gateway answers
// itself.
const browserRunTool = "run"

// browserRunWait is how long a script runs in all, its steps included:
// under the stdio server's two minutes (browsermcp), and long enough for
// a few steps at a person's pace.
var browserRunWait = 100 * time.Second

const (
	browserRunCalls = 60
	browserRunMax   = 30000
	browserRunHeap  = 256 << 20
)

// browserLooks are the actions that only read: a script of these alone
// is answered with what it returns, no page after.
var browserLooks = map[string]bool{
	"tabs": true, "browsers": true, "snapshot": true, "text": true, "console": true, "wait": true, "screenshot": true,
}

// browserRunPrelude makes browser.<action>(args) a call of the browser
// tool, browser.<action>("e12") one with that ref, and browser.find a
// list of the refs whose line in an interactive snapshot matches. One
// line, so a script's errors keep its own line numbers less one.
const browserRunPrelude = `const browser = new Proxy({}, {get(_, k) { if (typeof k !== "string" || k === "then" || k === "toJSON") return undefined; if (k === "find") return async (p, o = {}) => { const s = await tools.browser(Object.assign({}, o, {action: "snapshot", interactive: true})); const re = typeof p === "string" ? null : p; return String(s).split("\n").filter((l) => /\[ref=e\d+\]/.test(l) && (re ? re.test(l) : l.includes(p))).map((l) => ({ref: /\[ref=(e\d+)\]/.exec(l)[1], line: l.trim()})); }; return (a = {}) => tools.browser(Object.assign({}, typeof a === "string" ? {ref: a} : a, {action: k})); }});`

// browserRun runs the script a run action carries.
func (s *Server) browserRun(r *http.Request, acted map[string]any) map[string]any {
	code, _ := acted["code"].(string)
	if strings.TrimSpace(code) == "" {
		return toolResult(`BAD_ARGS: run needs code, the body of an async function: await browser.click("e12"); await browser.type({ref: "e3", text: "hi", submit: true}); return await browser.text()`, true)
	}
	var sargs json.RawMessage
	if v, ok := acted["args"]; ok {
		sargs, _ = json.Marshal(v)
	}
	session := browserSession(r)
	exe := hubCodeHelper
	if exe == "" {
		var err error
		if exe, err = os.Executable(); err != nil {
			return toolResult("run couldn't start: "+err.Error(), true)
		}
	}
	var mu sync.Mutex
	// a step without a tab acts in the run's
	runTab, _ := acted["tab"].(string)
	acts, tab := false, runTab // tab: the last a step named, for the page after
	call := func(ctx context.Context, name string, inner json.RawMessage) (any, error) {
		if name != "browser" {
			return nil, errors.New("a run script has one tool, browser: call browser.<action>(args)")
		}
		var a struct {
			Action string
			Tab    string
		}
		json.Unmarshal(inner, &a)
		if a.Tab == "" && runTab != "" {
			m := map[string]any{}
			if json.Unmarshal(inner, &m) == nil {
				m["tab"] = runTab
				inner, _ = json.Marshal(m)
			}
		}
		mu.Lock()
		if t := browserActions[a.Action].tool; !browserLooks[a.Action] && t != "" && t != browserRecordTool {
			acts = true
		}
		if a.Tab != "" {
			tab = a.Tab
		}
		mu.Unlock()
		return s.browserToolCall(r.WithContext(ctx), "browser", inner, true), nil
	}
	res := coderun.Run(r.Context(), exe, coderun.Script{Code: browserRunPrelude + "\n{\n" + code + "\n}", Args: sargs, Tools: []string{"browser"}}, coderun.Limits{
		// one step at a time: two clicks at once in one tab land in no
		// order a person's would
		Calls: browserRunCalls, AtOnce: 1, Max: browserRunMax, Heap: browserRunHeap, Wait: browserRunWait,
	}, call)
	m, _ := res.(map[string]any)
	if m == nil || !acts {
		return m
	}
	// the page after it, as an action's answer ends with it
	snap := map[string]any{}
	if tab != "" {
		snap["tab"] = tab
	}
	sa, _ := json.Marshal(snap)
	out, err := s.browser.call(r.Context(), session, "browser_snapshot", sa)
	if err != nil {
		return m
	}
	var now struct {
		Content []struct{ Type, Text string }
		IsError bool
	}
	if json.Unmarshal(out, &now) != nil || now.IsError || len(now.Content) == 0 || now.Content[0].Type != "text" {
		return m
	}
	prefix := session
	if c := s.browser.forSession(session); c != nil {
		prefix += "\x00" + c.id
	}
	page := browserSay(s.browser.pages.see(prefix, now.Content[0].Text, false, true))
	content, _ := m["content"].([]any)
	m["content"] = append(content, map[string]any{"type": "text", "text": "The page after the code:\n" + page})
	return m
}
