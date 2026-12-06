package sessions

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// testdata/stepcode holds Step Code 0.1.8's own files (`step -p` in a
// sandbox HOME at a fake OpenAI-compatible server, the cwd renamed
// /work/step): "say ping" then "again" (-c) on a provider of the user's
// ("relay"), "via magpie" on magpie's entry ("magpie"), and "delegate this
// to a subagent", whose subagent tool ran Step's explore agent, which wrote
// a session of its own beside it (subagent-<uuid>, origin "subagent").
const (
	stepPing  = "01a2350a-7aee-7f8e-96a3-d5d11eb19dd9"
	stepViaUs = "01a2350a-9234-72d0-97c4-0746927a73e8"
	stepLead  = "01a2350d-670c-7ac8-a9fa-aa3c056afd3c"
	stepChild = "subagent-fcb68009-54a7-434c-ba71-482ce704e8cc"
)

// stepcodeSetup puts the files in dir, a Step Code agent folder's
// sessions/--work-step--, or flat in it when flat.
func stepcodeSetup(t *testing.T, dir string, flat bool) {
	t.Helper()
	src, _ := filepath.Glob(filepath.Join("testdata", "stepcode", "sessions", "--work-step--", "*.jsonl"))
	if len(src) != 4 {
		t.Fatalf("stepcode testdata: %v", src)
	}
	if !flat {
		dir = filepath.Join(dir, "sessions", "--work-step--")
	}
	os.MkdirAll(dir, 0o755)
	old := time.Now().Add(-24 * time.Hour)
	for _, from := range src {
		data, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, filepath.Base(from))
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, old, old)
	}
	Reset()
}

func TestStepCodeSessions(t *testing.T) {
	manageSetup(t)
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".stepcode", "agent")
	if StepCodeDir() != dir {
		t.Fatalf("StepCodeDir %q, want %q", StepCodeDir(), dir)
	}
	stepcodeSetup(t, dir, false)

	ss := List(0)
	ids := map[string]bool{}
	for _, s := range ss {
		if s.Agent == "stepcode" {
			ids[s.ID] = true
		}
		if s.Agent == "pi" {
			t.Fatalf("a Step Code session listed as Pi's: %+v", s)
		}
	}
	// the subagent's file is its lead's session's, not one of its own
	if len(ids) != 3 || !ids[stepPing] || !ids[stepViaUs] || !ids[stepLead] {
		t.Fatalf("Step Code sessions %v, want the three a user started", ids)
	}
	p := find(t, ss, "stepcode", stepPing)
	if p.Cwd != "/work/step" || p.Title != "say ping" || p.Resume == "" || !strings.Contains(p.Resume, "step --session "+stepPing) {
		t.Fatalf("stepcode: %+v", p)
	}
	if p.Tokens != (Tokens{Input: 403, Output: 63, CacheRead: 2000}) {
		t.Fatalf("its tokens: %+v", p.Tokens)
	}
	if l := find(t, ss, "stepcode", stepLead); l.Title != "delegate this to a subagent" {
		t.Fatalf("the lead: %+v", l)
	}

	if !HasTranscript("stepcode") {
		t.Fatal("no transcript for Step Code")
	}
	tr, err := TranscriptOf(p)
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, x := range tr.Parts {
		if x.Role == "user" && x.Kind == "text" {
			said = append(said, x.Text)
		}
	}
	if strings.Join(said, "|") != "say ping|again" {
		t.Fatalf("prompts %q in %+v", said, tr.Parts)
	}

	// its calls are Step Code's on the Usage page, the subagent's in the
	// session it ran for, and the one through magpie the gateway's
	type key struct {
		session string
		tokens  Tokens
	}
	got := map[key]int{}
	for _, c := range Calls(time.Time{}) {
		if c.Agent != "stepcode" {
			if c.Agent == "pi" {
				t.Errorf("a Step Code call counted as Pi's: %+v", c)
			}
			continue
		}
		if c.Upstream != "relay" || c.Model != "fake-model" {
			t.Errorf("a call through magpie, or on another model: %+v", c)
		}
		got[key{c.Session, c.Tokens}]++
	}
	want := map[key]int{
		{stepPing, Tokens{Input: 201, Output: 31, CacheRead: 1000}}: 1,
		{stepPing, Tokens{Input: 202, Output: 32, CacheRead: 1000}}: 1,
		{stepLead, Tokens{Input: 301, Output: 41, CacheRead: 1000}}: 1,
		{stepLead, Tokens{Input: 302, Output: 42, CacheRead: 1000}}: 1, // the subagent's
		{stepLead, Tokens{Input: 303, Output: 43, CacheRead: 1000}}: 1,
	}
	if len(got) != len(want) {
		t.Fatalf("Step Code's calls %v, want %v", got, want)
	}
	for k, n := range want {
		if got[k] != n {
			t.Fatalf("Step Code's calls %v, want %v", got, want)
		}
	}

	found := false
	for _, d := range Dirs() {
		found = found || d == dir
	}
	if !found {
		t.Fatalf("Step Code's folder not among %v", Dirs())
	}
	if !Deletable("stepcode") {
		t.Fatal("Step Code's sessions not deletable")
	}
}

// Step Code's own variables move its folder: STEP_CODING_AGENT_DIR is the
// agent folder itself, STEPCODE_CONFIG_DIR names the one in the home, and
// STEP_CODING_AGENT_SESSION_DIR keeps the sessions flat in a folder of
// their own.
func TestStepCodeFolders(t *testing.T) {
	manageSetup(t)
	home, _ := os.UserHomeDir()
	t.Setenv("STEPCODE_CONFIG_DIR", ".step-work")
	if d := StepCodeDir(); d != filepath.Join(home, ".step-work", "agent") {
		t.Fatalf("under STEPCODE_CONFIG_DIR: %q", d)
	}
	agentDir := filepath.Join(t.TempDir(), "step-agent")
	t.Setenv("STEP_CODING_AGENT_DIR", agentDir)
	if d := StepCodeDir(); d != agentDir {
		t.Fatalf("under STEP_CODING_AGENT_DIR: %q", d)
	}
	stepcodeSetup(t, agentDir, false)
	if n := len(stepcodeFiles()); n != 4 {
		t.Fatalf("%d files under STEP_CODING_AGENT_DIR, want 4", n)
	}

	flat := filepath.Join(t.TempDir(), "step-sessions")
	t.Setenv("STEP_CODING_AGENT_DIR", filepath.Join(t.TempDir(), "empty"))
	t.Setenv("STEP_CODING_AGENT_SESSION_DIR", flat)
	stepcodeSetup(t, flat, true)
	ss := List(0)
	if s := find(t, ss, "stepcode", stepPing); s.Title != "say ping" {
		t.Fatalf("under STEP_CODING_AGENT_SESSION_DIR: %+v", s)
	}
	n := 0
	for _, c := range Calls(time.Time{}) {
		if c.Agent == "stepcode" {
			n++
		}
	}
	if n != 5 {
		t.Fatalf("%d Step Code calls under STEP_CODING_AGENT_SESSION_DIR, want 5", n)
	}
}

// A child agent's session with no lead named in its header (one Step
// wrote before the header said) is a session of its own, its calls
// counted still.
func TestStepCodeChildWithNoLead(t *testing.T) {
	manageSetup(t)
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".stepcode", "agent")
	stepcodeSetup(t, dir, false)
	p := filepath.Join(dir, "sessions", "--work-step--", "2026-12-02T04-40-03-661Z_"+stepChild+".jsonl")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	head := `,"origin":"subagent","parentSessionId":"` + stepLead + `","parentToolCallId":"call_sub1"`
	if !strings.Contains(string(b), head) {
		t.Fatalf("no lead in the header: %.300s", b)
	}
	b = []byte(strings.Replace(string(b), head, "", 1))
	os.WriteFile(p, b, 0o600)
	Reset()
	stepcodeLeads.Delete(p)
	find(t, List(0), "stepcode", stepChild)
}

// stepcodeTimes is each Step Code call's Millis by its output tokens, and
// fails when one has a TTFT.
func stepcodeTimes(t *testing.T) map[int]int64 {
	t.Helper()
	got := map[int]int64{}
	for _, c := range Calls(time.Time{}) {
		if c.Agent != "stepcode" {
			continue
		}
		if c.TTFT != 0 {
			t.Errorf("a TTFT from Step's ttftMs, its headers' time: %+v", c)
		}
		got[c.Tokens.Output] = c.Millis
	}
	return got
}

// Each Step Code call takes how long it took from the step.usage_provenance
// line Step writes after it, by the reply's entry id (kiva_sir on X asked
// for Step Code calls' times on Usage). Its ttftMs, the time to the
// response's headers, is not taken as the first token's.
func TestStepCodeCallTimes(t *testing.T) {
	manageSetup(t)
	home, _ := os.UserHomeDir()
	stepcodeSetup(t, filepath.Join(home, ".stepcode", "agent"), false)
	// by output tokens: "say ping", "again", the lead's two and its
	// subagent's, each its own line's durationMs
	want := map[int]int64{31: 78, 32: 196, 41: 44, 43: 13, 42: 46}
	if got := stepcodeTimes(t); !maps.Equal(got, want) {
		t.Fatalf("Step Code calls' ms %v, want %v", got, want)
	}
}

// A file read between a reply's line and its provenance line has its call
// timed when it is read on, and the time is kept in the call's shard.
func TestStepCodeCallTimeReadOn(t *testing.T) {
	manageSetup(t)
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".stepcode", "agent")
	stepcodeSetup(t, dir, false)
	p := filepath.Join(dir, "sessions", "--work-step--", "2026-12-02T04-36-49-006Z_"+stepPing+".jsonl")
	whole, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	cut := bytes.Index(whole, []byte(`{"type":"custom","customType":"step.usage_provenance"`))
	if cut < 0 {
		t.Fatal("no provenance line in the fixture")
	}
	os.WriteFile(p, whole[:cut], 0o600)
	os.Chtimes(p, time.Now().Add(-time.Hour), time.Now().Add(-time.Hour))
	Reset()
	if got := stepcodeTimes(t); got[31] != 0 || len(got) != 4 {
		t.Fatalf("before its provenance line: %v", got)
	}
	os.WriteFile(p, whole, 0o600)
	if got := stepcodeTimes(t); got[31] != 78 || got[32] != 196 {
		t.Fatalf("read on: %v", got)
	}
	resetCalls() // from the shard on disk
	if got := stepcodeTimes(t); got[31] != 78 || got[32] != 196 {
		t.Fatalf("from its shard: %v", got)
	}
}

// A shard a build before the times wrote holds its calls untimed: kept so
// while its file is the same (the call parse version isn't raised for it,
// which would have every user read every agent's shards again), and read
// whole again, timed, once the file changes.
func TestStepCodeUntimedShardReadAgain(t *testing.T) {
	manageSetup(t)
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".stepcode", "agent")
	real := lineCallReaders["stepcode"]
	t.Cleanup(func() { lineCallReaders["stepcode"] = real })
	// the reader as it was: no StepTimes, provenance lines not read
	lineCallReaders["stepcode"] = lineCallReader{
		func(st *callFile, f file) { piCallsBegin(st, f); st.Pi.StepTimes = false },
		func(st *callFile, b []byte) {
			if !bytes.Contains(b, stepProvenance) {
				readPiCallLine(st, b)
			}
		},
		piCallsKept,
	}
	stepcodeSetup(t, dir, false)
	if got := stepcodeTimes(t); len(got) != 5 || got[31] != 0 {
		t.Fatalf("the old reader: %v", got)
	}
	lineCallReaders["stepcode"] = real
	resetCalls()
	if got := stepcodeTimes(t); got[31] != 0 {
		t.Fatalf("an unchanged file's old shard: %v", got)
	}
	p := filepath.Join(dir, "sessions", "--work-step--", "2026-12-02T04-36-49-006Z_"+stepPing+".jsonl")
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"type":"custom","customType":"step.activity_capabilities","data":{"version":1},"id":"9a9a9a9a","parentId":"1b1a18c1","timestamp":"2026-12-02T04:37:10.000Z"}` + "\n")
	f.Close()
	if got := stepcodeTimes(t); got[31] != 78 || got[32] != 196 || got[41] != 0 {
		t.Fatalf("after its file changed (the lead's unchanged): %v", got)
	}
}
