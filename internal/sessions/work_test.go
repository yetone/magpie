package sessions

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func workIs(t *testing.T, what string, got Work, requests int, tools ...ToolCount) {
	t.Helper()
	n := 0
	for _, x := range tools {
		n += x.Calls
	}
	if tools == nil {
		tools = []ToolCount{}
	}
	if want := (Work{Requests: requests, ToolCalls: n, Tools: tools}); !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got %+v\nwant %+v", what, got, want)
	}
}

func claudeCalls(id, tool string, sec int) string {
	return swap(claudeMsg(id, "claude-opus-5-5", 10, 5, 0, 0, sec),
		`{"type":"text","text":"hi"}`, `{"type":"tool_use","id":"t`+stamp(sec)+`","name":"`+tool+`","input":{}}`)
}

// cheez_ai on X: how many requests a session made, and which tools it
// called how often. Claude Code's files hold every call, one through
// magpie too, a reply of several blocks being one; its subagent's are the
// session's. Codex's hold one a token count.
func TestWorkOf(t *testing.T) {
	d := setupCalls(t)
	dir := filepath.Join(d.claude, "projects", "-work-app")
	user := `{"type":"user","timestamp":"` + stamp(0) + `","message":{"role":"user","content":"hello"},"cwd":"/work/app","sessionId":"sess1"}`
	writeLines(t, filepath.Join(dir, "sess1.jsonl"), user,
		claudeCalls("m1", "Read", 1), claudeCalls("m1", "Bash", 2), claudeCalls("m2", "Bash", 3), claudeMsg("m3", "claude-opus-5-5", 9, 9, 0, 0, 4))
	writeLines(t, filepath.Join(dir, "sess1", "subagents", "agent-a1.jsonl"),
		swap(claudeCalls("s1", "Grep", 5), `"isSidechain":false`, `"isSidechain":true`))
	writeLines(t, filepath.Join(dir, "sess2.jsonl"), strings.ReplaceAll(user, "sess1", "sess2"), strings.ReplaceAll(claudeCalls("o1", "Edit", 6), "sess1", "sess2"))
	const thread = "0190aaaa-1111-7222-8333-444455556666"
	lines := []string{`{"timestamp":"` + stamp(0) + `","type":"session_meta","payload":{"id":"` + thread + `","cwd":"/work/start"}}`}
	lines = append(lines, cxTurnLines(1, "t1", "gpt-6-astra", "high")...)
	lines = append(lines,
		`{"timestamp":"`+stamp(2)+`","type":"response_item","payload":{"type":"function_call","name":"exec_command","arguments":"{}","call_id":"c1"}}`,
		tokenCountLine(3, cxUse(1000, 600, 0, 50, 20), cxUse(1000, 600, 0, 50, 20)),
		tokenCountLine(5, cxUse(2200, 1200, 0, 90, 40), cxUse(1200, 600, 0, 40, 20)),
		cxDoneLine(6, "t1", 5000, 700))
	writeLines(t, filepath.Join(d.codex, "sessions", "2026", "09", "20", "rollout-2026-09-20T10-00-00-"+thread+".jsonl"), lines...)

	claude := []ToolCount{{"Bash", 2}, {"Grep", 1}, {"Read", 1}}
	workIs(t, "Claude Code", WorkOf("claude", "sess1", 0), 4, claude...)
	workIs(t, "Claude Code, some of it through magpie", WorkOf("claude", "sess1", 3), 4, claude...)
	workIs(t, "Claude Code, more through magpie than its files say", WorkOf("claude", "sess1", 6), 6, claude...)
	workIs(t, "Codex", WorkOf("codex", thread, 0), 2, ToolCount{"exec_command", 1})
	workIs(t, "a session only the gateway saw", WorkOf("codex", "nobody", 4), 4)
}

// Pi's calls through magpie are left to the gateway, so they are added to
// those its files record. Droid's files hold a session's total, not each
// call, and Cline's have no reader of calls: how many requests they made
// isn't said, but for a Droid session all through magpie.
func TestWorkOfByWhatFilesSay(t *testing.T) {
	home := setupAgents(t)
	t.Setenv("FACTORY_HOME_OVERRIDE", "")
	pi := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", pi)
	copyTree(t, "testdata/pi-calls", pi)
	copyTree(t, "testdata/droid-skills", filepath.Join(home, ".factory"))
	Reset()
	// the Sessions page is open: every session's file was read for its row
	ListAgent("pi")
	var mu sync.Mutex
	scanned := map[string]bool{}
	scanHook = func(p string, off int64) {
		mu.Lock()
		scanned[p] = true
		mu.Unlock()
	}
	t.Cleanup(func() { scanHook = nil })
	workIs(t, "Pi, its own provider", WorkOf("pi", "01a1343b-2288-73d4-b1b4-6fb13abf0069", 0), 2)
	mu.Lock()
	for p := range scanned {
		if !strings.Contains(p, "01a1343b-2288-73d4-b1b4-6fb13abf0069") {
			t.Errorf("another session's file was read for this one's details: %s", p)
		}
	}
	if len(scanned) != 1 {
		t.Errorf("%d files read for one session's requests, want its one", len(scanned))
	}
	scanHook = nil
	mu.Unlock()
	workIs(t, "Pi, through magpie too", WorkOf("pi", "01a1343b-2288-73d4-b1b4-6fb13abf0069", 3), 5)
	workIs(t, "a fork of it", WorkOf("pi", "01a1343b-9a0f-7603-b371-4124126b8b05", 0), 1)
	workIs(t, "Pi, two failed and the rest through magpie", WorkOf("pi", "01a1343b-e8a8-704d-b6cd-046b86c5bf00", 4), 4)

	const droid = "86f11060-c188-4609-942b-8c3fc53638dc"
	tools := []ToolCount{{"Read", 1}, {"Skill", 1}}
	workIs(t, "Droid", WorkOf("droid", droid, 2), 0, tools...)
	set := filepath.Join(home, ".factory", "sessions", "-w", droid+".settings.json")
	if err := os.WriteFile(set, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	Reset()
	workIs(t, "Droid, all through magpie", WorkOf("droid", droid, 2), 2, tools...)

	ids := ListAgent("cline")
	if len(ids) == 0 {
		t.Fatal("no Cline session listed")
	}
	if w := WorkOf("cline", ids[0].ID, 2); w.Requests != 0 {
		t.Errorf("Cline: %d requests said of a session only partly known", w.Requests)
	}
}
