package gateway

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// runStartedSince is the log of the run that started after before.
func (h *resumeHarness) runStartedSince(before map[string]string) string {
	h.t.Helper()
	for pid, log := range h.runs() {
		if _, ok := before[pid]; !ok {
			return log
		}
	}
	h.t.Fatal("no new run started")
	return ""
}

// A conversation whose run waited for its next turn when magpie stopped
// (an update, a restart) goes on from its saved session in the gateway that
// starts next: Claude Code is started with --resume on it and told the turn
// alone. Before, the run's session was removed as the gateway ended, and
// the new gateway told a new Claude Code the whole conversation, ~100k
// tokens written to the cache again (#6292, recih on X).
func TestClaudeIdleRunSurvivesARestart(t *testing.T) {
	h := newResumeHarness(t)
	h.ask("rules A", "a1")
	var sid string
	for pid := range h.runs() {
		sid = "s" + pid
	}
	h.s.subscription.abortAll() // magpie stops
	if got := h.sessions(); !containsStr(got, sid) {
		t.Fatalf("the idle run's session was removed as the gateway ended: %v", got)
	}

	h.s = New() // the next start
	t.Cleanup(h.s.subscription.abortAll)
	before := h.runs()
	h.ask("rules A", "a1", "a2")
	resumed := h.runStartedSince(before)
	if !strings.Contains(resumed, "--resume "+sid) {
		t.Fatalf("the next start did not resume the session:\n%s", resumed)
	}
	told := resumed[strings.Index(resumed, "\ntold "):]
	if !strings.Contains(told, "a2") || strings.Contains(told, "a1") || strings.Contains(told, "rules A") {
		t.Fatalf("the resumed run was told more than the turn:\n%s", told)
	}
}

// A shelf file that doesn't parse whole is unknown: the conversation is told
// to a new Claude Code, as it is after a start with no file.
func TestClaudeShelfFileUnreadableFallsBackToReplay(t *testing.T) {
	for name, content := range map[string]string{"cut off": `{"version":2,"entries":[{"session":"s1","sess`, "not json": "x", "legacy version 1": `{"version":1,"entries":[]}`, "other version": `{"version":99,"entries":[]}`} {
		t.Run(name, func(t *testing.T) {
			h := newResumeHarness(t)
			h.ask("rules A", "a1")
			h.s.subscription.abortAll()
			if err := os.WriteFile(shelfPath(), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			h.s = New()
			t.Cleanup(h.s.subscription.abortAll)
			before := h.runs()
			h.ask("rules A", "a1", "a2")
			started := h.runStartedSince(before)
			if strings.Contains(started, "--resume") {
				t.Fatalf("resumed from a file that wasn't read whole:\n%s", started)
			}
			if !strings.Contains(started, "a1") {
				t.Fatalf("the new run wasn't told the whole conversation:\n%s", started)
			}
		})
	}
}

// A record whose session file is gone is not resumed, and a folder that is not
// one of Claude Code's project folders is not trusted.
func TestClaudeShelfEntryNeedsItsSession(t *testing.T) {
	e := shelfEntry{Session: "s1", Key: "k", Sessions: []string{"/etc"}, At: time.Now()}
	if e.saved() != nil {
		t.Fatal("a folder that isn't a project folder was trusted")
	}
	e.Sessions = []string{t.TempDir() + "/projects/p"}
	if e.saved() != nil {
		t.Fatal("a record with no session file was trusted")
	}
}

// compacted is Claude Code's /compact of a conversation whose last reply
// called read (toolu_1): the call's result, and the summary asked after it.
const compacted = `[{"role":"user","content":"a1"},` +
	`{"role":"assistant","content":[{"type":"text","text":"ok"},{"type":"tool_use","id":"toolu_1","name":"read","input":{}}]},` +
	`{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"the file read"},{"type":"text","text":"Your task is to create a detailed summary of the conversation so far."}]}]`

// compactBody is the /compact's request (compacted) under "rules A".
const compactBody = `{"model":"claude-sonnet-5","max_tokens":100,"system":"rules A","tools":[{"name":"read","input_schema":{"type":"object"}}],"messages":` + compacted + `}`

// calledRead makes the conversation's one run have called read (toolu_1)
// in its answer to "a1", as its output reader and park note it: the call's
// line in its session, and the conversation the reply answered.
func (h *resumeHarness) calledRead() (sid string) {
	h.t.Helper()
	b := h.s.subscription
	b.mu.Lock()
	var run *subscriptionRun
	for _, r := range b.runs {
		run = r
	}
	b.mu.Unlock()
	if run == nil {
		h.t.Fatal("no run")
	}
	run.mu.Lock()
	sid = run.sessionID
	run.mu.Unlock()
	files, _ := filepath.Glob(filepath.Join(h.config, "projects", "*", sid+".jsonl"))
	if len(files) != 1 {
		h.t.Fatalf("session %s: %v", sid, files)
	}
	line := `{"type":"assistant","uuid":"a-call-1","sessionId":"` + sid + `","message":{"id":"msg_1","role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"read","input":{}}]}}` + "\n"
	f, err := os.OpenFile(files[0], os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		h.t.Fatal(err)
	}
	f.WriteString(line)
	f.Close()
	run.noteLines("a-call-1", "claude-sonnet-5", "msg_1", []string{"toolu_1"})
	run.mu.Lock()
	l := run.lines["toolu_1"]
	l.told = run.told
	l.reply = replySum(run.saying)
	run.lines["toolu_1"] = l
	run.mu.Unlock()
	return sid
}

// toldBranch checks the run started since before went on from a copy of
// sid cut at the call's line, told the result and the summary's ask alone.
func (h *resumeHarness) toldBranch(before map[string]string, sid string) {
	h.t.Helper()
	started := h.runStartedSince(before)
	args, _, _ := strings.Cut(started, "\n")
	if !strings.Contains(args, "--resume ") || strings.Contains(args, "--resume "+sid+" ") {
		h.t.Fatalf("the /compact didn't go on from a copy of the saved session cut at the call (KiKu_jiang: 171.5k written, 15.5%% read):\n%s", started)
	}
	told := started[strings.Index(started, "\ntold "):]
	if !strings.Contains(told, "the file read") || !strings.Contains(told, "detailed summary") || strings.Contains(told, "a1") {
		h.t.Fatalf("the branch was told more than the result and the ask:\n%s", told)
	}
}

// KiKu_jiang on X: after magpie updated and restarted, ordinary turns went
// on from the saved sessions (99.8% read from the cache), but a /compact,
// which answers the calls of a reply its run made before the restart, found
// "no run of the account made the calls": a new Claude Code was told the
// whole conversation, 171.5k tokens written to the cache, 15.5% read.
// Before the update the same request was cut off the run's session in
// memory (236k read, 3.5k written). The shelf kept the session but not
// where the run's calls are in it (lines), and branch looked at live and
// ended runs only. The saved session keeps them through the file, a
// request answering its calls is cut off it, and a run resumed from it
// keeps them as its own, so the turn after the restart doesn't lose them.
func TestClaudeCallsMadeBeforeARestartBranchOffTheSavedSession(t *testing.T) {
	t.Run("on the shelf", func(t *testing.T) {
		h := newResumeHarness(t)
		h.ask("rules A", "a1")
		sid := h.calledRead()
		h.s.subscription.abortAll() // magpie stops
		h.s = New()                 // the next start
		t.Cleanup(h.s.subscription.abortAll)
		before := h.runs()
		h.post(compactBody)
		h.toldBranch(before, sid)
		// the shelf keeps the session for the conversation's next turn
		before = h.runs()
		h.ask("rules A", "a1", "a2")
		if resumed := h.runStartedSince(before); !strings.Contains(resumed, "--resume "+sid) {
			t.Fatalf("the next turn did not resume the saved session:\n%s", resumed)
		}
	})
	t.Run("resumed since", func(t *testing.T) {
		h := newResumeHarness(t)
		h.ask("rules A", "a1")
		sid := h.calledRead()
		h.s.subscription.abortAll()
		h.s = New()
		t.Cleanup(h.s.subscription.abortAll)
		before := h.runs()
		h.ask("rules A", "a1", "a2") // an ordinary turn, from the shelf
		if resumed := h.runStartedSince(before); !strings.Contains(resumed, "--resume "+sid) {
			t.Fatalf("the turn after the restart did not resume the saved session:\n%s", resumed)
		}
		before = h.runs()
		h.post(compactBody)
		h.toldBranch(before, sid)
	})
	t.Run("a file from before lines", func(t *testing.T) {
		// a magpie before this wrote no lines: the session is resumed
		// for its next turn, and the /compact is told whole, as before
		h := newResumeHarness(t)
		h.ask("rules A", "a1")
		h.calledRead()
		h.s.subscription.abortAll()
		data, err := os.ReadFile(shelfPath())
		if err != nil {
			t.Fatal(err)
		}
		var f map[string]any
		if err := json.Unmarshal(data, &f); err != nil {
			t.Fatal(err)
		}
		for _, e := range f["entries"].([]any) {
			delete(e.(map[string]any), "lines")
			delete(e.(map[string]any), "lineSeq")
		}
		if data, err = json.Marshal(f); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(shelfPath(), data, 0o600); err != nil {
			t.Fatal(err)
		}
		h.s = New()
		t.Cleanup(h.s.subscription.abortAll)
		before := h.runs()
		h.post(compactBody)
		started := h.runStartedSince(before)
		if strings.Contains(started, "--resume") || !strings.Contains(started, "a1") {
			t.Fatalf("an entry with no lines wasn't told whole to a new run:\n%s", started)
		}
	})
}

// What a saved session's reply said before its calls comes back from the
// file: without it a side request, which leaves the calls out, isn't known
// to be this conversation's after a restart (#11896).
func TestClaudeShelfKeepsWhoseReplyItIs(t *testing.T) {
	h := newResumeHarness(t)
	h.ask("rules A", "a1")
	sid := h.calledRead()
	b := h.s.subscription
	b.mu.Lock()
	var reply string
	for _, r := range b.runs {
		r.mu.Lock()
		reply = r.lines["toolu_1"].reply
		r.mu.Unlock()
	}
	b.mu.Unlock()
	if reply == "" {
		t.Fatal("the run's call has no key of its reply's")
	}
	b.abortAll()
	h.s = New()
	t.Cleanup(h.s.subscription.abortAll)
	b = h.s.subscription
	b.loadShelf()
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, s := range b.shelf {
		if s.session != sid {
			continue
		}
		if got := s.lines["toolu_1"].reply; got != reply {
			t.Fatalf("read back %q; want %q", got, reply)
		}
		return
	}
	t.Fatalf("session %s isn't on the shelf", sid)
}

// A saved session keeps its run's newest linesMost call lines, as the run
// does, through the file and back.
func TestClaudeShelfEntryLinesBounded(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "projects", "p")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "s1.jsonl"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := &subscriptionRun{lines: map[string]callLine{}}
	for i := 1; i <= linesMost+40; i++ {
		run.lines[fmt.Sprintf("toolu_%d", i)] = callLine{uuid: fmt.Sprintf("u%d", i), seq: i, told: "t"}
	}
	run.lineSeq = linesMost + 40
	lines, seq := run.keptLines()
	if len(lines) != linesMost || seq != linesMost+40 {
		t.Fatalf("kept %d lines, count %d", len(lines), seq)
	}
	if _, ok := lines["toolu_40"]; ok {
		t.Fatal("an older line kept over a newer one")
	}
	e := shelfEntry{Session: "s1", Key: "k", Sessions: []string{dir}, At: time.Now(), LineSeq: seq}
	for id, l := range lines {
		e.Lines = append(e.Lines, shelfEntryLine{Call: id, UUID: l.uuid, Seq: l.seq, Told: l.told})
	}
	e.Lines = append(e.Lines, shelfEntryLine{Call: "toolu_x", Seq: 1}) // no uuid: no place to cut at
	s := e.saved()
	if s == nil || len(s.lines) != linesMost || s.lineSeq != seq || s.lines["toolu_296"].uuid != "u296" {
		t.Fatalf("read back: %+v", s)
	}
	if _, ok := s.lines["toolu_x"]; ok {
		t.Fatal("a line with no uuid was taken")
	}
	run.rewound = true
	if lines, _ := run.keptLines(); lines != nil {
		t.Fatal("a run taken back kept its lines")
	}
}
