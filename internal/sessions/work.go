package sessions

import (
	"cmp"
	"slices"
)

// Work is what a session did, for its details on the Sessions page
// (cheez_ai on X: how many requests a session made, and which tools it
// called, were on no page).
type Work struct {
	// Requests are the calls it made to a model, 0 when nothing says
	Requests  int `json:"requests"`
	ToolCalls int `json:"tool_calls"`
	// Tools are its tool calls by the tool's name, the most called first
	Tools []ToolCount `json:"tools"`
}

// ToolCount is how many times a tool was called.
type ToolCount struct {
	Name  string `json:"name"`
	Calls int    `json:"calls"`
}

// WorkOf is what agent's session id did. via is how many of its calls
// magpie sent on, as its row says them: a session only the gateway saw has
// no others. The tools are in the parses its row was made of, and of the
// call files only the session's own are read, so opening a session's
// details reads no other's.
func WorkOf(agent, id string, via int) Work {
	key, w := toolsOf(agent, id)
	if key == "" {
		w.Requests = via
	} else if filed, ok := callsIn(key); ok {
		w.Requests = requestsOf(agent, filed, via)
	}
	return w
}

// toolsOf counts the tool calls in a session's files, its subagents' that
// are among them included (as its models are), and gives the key its files
// go by, "" when the agent keeps no such session here.
func toolsOf(agent, id string) (key string, w Work) {
	w.Tools = []ToolCount{}
	readHermesAhead()
	storeMu.RLock()
	defer storeMu.RUnlock()
	mu.Lock()
	defer mu.Unlock()
	loadCache()
	defer useDBs()()
	all := allFiles()
	l := rowsOf(agent, all, groupFiles(all), true)
	defer l.done()
	i := slices.IndexFunc(l.rows, func(r agentRow) bool { return r.id == id })
	if i < 0 {
		return "", w
	}
	by := map[string]int{}
	for _, f := range l.rows[i].files {
		st := cmp.Or(f.m().antigravityUsage, cache[f.path])
		if st == nil {
			continue
		}
		for _, d := range st.Days.all() {
			for name, n := range d.Tools.all() {
				by[name] += n
				w.ToolCalls += n
			}
		}
	}
	for name, n := range by {
		if n > 0 {
			w.Tools = append(w.Tools, ToolCount{Name: name, Calls: n})
		}
	}
	slices.SortFunc(w.Tools, func(a, b ToolCount) int {
		return cmp.Or(cmp.Compare(b.Calls, a.Calls), cmp.Compare(a.Name, b.Name))
	})
	return l.rows[i].files[0].key, w
}

// callsIn is how many calls the files of the session under key record, one
// copied within them counted once. ok is false for an agent whose files
// have no reader of calls: only what went through magpie is known, not
// whether that was all.
func callsIn(key string) (n int, ok bool) {
	seen := newMsgCalls()
	for _, f := range callSources() {
		if f.key != key {
			continue
		}
		ok = true
		calls := ReadCallSource(CallSource{Path: f.path, Key: f.key, Agent: f.agent, Size: f.size, Modified: f.mod.Time()})
		for i := range calls {
			if calls[i].Msg == "" || !seen.seen(&calls[i]) {
				n++
			}
		}
	}
	return n, ok
}

// requestsOf is how many requests a session of agent made, of which its
// files record filed and magpie sent on via.
func requestsOf(agent string, filed, via int) int {
	switch agent {
	case "claude", "claude-desktop", "codex", "qoder", "qoder-cn":
		// every call is in the file, those through magpie too. The gateway
		// may have had more under the session's id (Claude Code's own
		// for a title), and the Routed lines say those
		return max(filed, via)
	case "droid", "grok":
		// a running total (calls_droid.go) or a turn's (calls_grok.go),
		// not each call: only a session all through magpie is known
		if filed > 0 {
			return 0
		}
		return via
	}
	// the others' readers leave a call through magpie to the gateway
	return filed + via
}
