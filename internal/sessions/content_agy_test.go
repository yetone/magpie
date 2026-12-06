package sessions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func agyStepAt(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

// What was said in each of agy's calls, a model's step of a transcript
// as agy 1.3.5 and 1.4.7 write them (testdata/agy-sessions): what came
// after the call before it, the user's words or a tool's result, and the
// step's own thinking, words and tool calls (wodtroz on X: Usage →
// Requests showed no input or output for agy's requests). A step agy
// wrote again reads as it was written last, and a call read back from
// the call cache, which names its transcript, reads the same.
func TestContentOfAgy(t *testing.T) {
	dir := putAgy(t)
	two := filepath.Join(dir, "brain", agyTwoTurns, ".system_generated", "logs", "transcript_full.jsonl")
	f, err := os.OpenFile(two, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`{"step_index":4,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-10-25T09:48:56Z","input_tokens":702,"cache_read_tokens":300,"output_tokens":9,"content":"Hello again, done."}` + "\n")
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	Reset()
	byMsg := map[string]Call{}
	for _, c := range Calls(time.Time{}) {
		if c.Agent == "agy" {
			byMsg[c.Msg] = c
		}
	}
	for _, w := range []struct{ msg, in, out string }{
		{"agy:" + agyTwoTurns + ":1", "user/text: say hi", "assistant/text: Hello from the fake."},
		// the user's second words; the system's notice between is not said
		{"agy:" + agyTwoTurns + ":4", "user/text: again", "assistant/text: Hello again, done."},
		{"agy:" + agyNoRow + ":1", "user/text: what is in this folder", `assistant/thinking: I should list it.|assistant/tool_use/list_dir: {"DirectoryPath":"/work/`},
		// the tool's result, its times left out
		{"agy:" + agyNoRow + ":3", "tool/tool_result: Error invalid tool call:", "assistant/text: The folder has a.txt."},
		{"agy:" + agyRead + ":3", "tool/tool_result: Showing lines 1-1 of 1 1", "assistant/text: The folder has a.txt."},
	} {
		c, ok := byMsg[w.msg]
		if !ok {
			t.Fatalf("no call %s in %v", w.msg, byMsg)
		}
		for _, file := range []string{c.File, filepath.Join(dir, "brain", c.Session, ".system_generated", "logs", "transcript_full.jsonl")} {
			c.File = file
			got, err := ContentOf(c)
			if err != nil {
				t.Fatalf("%s (file %q): %v", w.msg, file, err)
			}
			if in, out := strings.Join(kinds(got.Input), "|"), strings.Join(kinds(got.Output), "|"); in != w.in || out != w.out {
				t.Errorf("%s (file %q):\n got %s => %s\nwant %s => %s", w.msg, file, in, out, w.in, w.out)
			}
		}
	}
	// a step the transcript has no more of says nothing of another's
	if _, err := ContentOf(Call{Agent: "agy", Session: agyTwoTurns, Msg: "agy:" + agyTwoTurns + ":9"}); err == nil {
		t.Error("a step that isn't there")
	}
	if _, err := ContentOf(Call{Agent: "agy", Session: "gone", Msg: "agy:gone:1"}); err == nil {
		t.Error("a conversation that isn't there")
	}
}

// A model's step gets the model its conversation's database names for
// it, on what it said.
func TestContentOfAgyModel(t *testing.T) {
	putAgy(t)
	c, err := ContentOf(Call{Agent: "agy", Session: agyTwoTurns, Msg: "agy:" + agyTwoTurns + ":1", Model: "gemini-4-argon"})
	if err != nil || len(c.Output) != 1 || c.Output[0].Model != "gemini-4-argon" || c.Input[0].Model != "" {
		t.Fatalf("%+v %v", c, err)
	}
}

// A gateway request of agy's names no conversation: its step is the one
// whose counts are the request's and that began in the time before it
// ended that usage's matcher pairs them in, and none when two are.
func TestFindAgyStep(t *testing.T) {
	putAgy(t)
	first := agyStepAt("2026-10-25T09:46:59Z") // agyTwoTurns' step 1; its step 4, the same counts, began 09:48:56
	hi := Tokens{Input: 702, Output: 9, CacheRead: 300}
	for _, w := range []struct {
		name   string
		end    time.Time
		tokens Tokens
		msg    string
	}{
		{"its step", first.Add(20 * time.Second), hi, "agy:" + agyTwoTurns + ":1"},
		{"its step, the read counted in the step's input", first.Add(20 * time.Second), Tokens{Input: 402, Output: 9, CacheRead: 300}, "agy:" + agyTwoTurns + ":1"},
		{"a cache write is input too", first.Add(20 * time.Second), Tokens{Input: 700, Output: 9, CacheRead: 300, CacheWrite: 2}, "agy:" + agyTwoTurns + ":1"},
		{"two steps of the same counts", first.Add(3 * time.Minute), hi, ""},
		{"ended before the step began", first.Add(-3 * time.Second), hi, ""},
		{"ended past the longest a step takes", agyStepAt("2026-10-25T09:48:56Z").Add(AgyStepLongest + time.Second), hi, ""},
		{"other counts", first.Add(20 * time.Second), Tokens{Input: 702, Output: 10, CacheRead: 300}, ""},
		{"two steps of one second", agyStepAt("2026-10-25T09:49:15Z").Add(5 * time.Second), Tokens{Input: 1500, Output: 50, CacheRead: 500}, ""},
		{"none", first, Tokens{}, ""},
	} {
		c, ok := FindAgyStep(w.end, w.tokens)
		if ok != (w.msg != "") || c.Msg != w.msg {
			t.Errorf("%s: %q %v, want %q", w.name, c.Msg, ok, w.msg)
		}
	}
}

// Qoder's lines are Claude Code's, and what was said in one of its calls
// is read as Claude Code's are (qodercli 1.1.89's, testdata/qoder-1.1.89).
func TestContentOfQoder(t *testing.T) {
	home := setupAgents(t)
	copyTree(t, "testdata/qoder-1.1.89/qoder", filepath.Join(home, ".qoder"))
	byMsg := map[string]Call{}
	for _, c := range Calls(time.Time{}) {
		if c.Agent == "qoder" {
			byMsg[c.Msg] = c
		}
	}
	c, err := ContentOf(byMsg["msg_q2"])
	if err != nil {
		t.Fatal(err)
	}
	if in, out := strings.Join(kinds(c.Input), "|"), strings.Join(kinds(c.Output), "|"); in != "tool/tool_result: package main" || out != "assistant/text: It is an empty main pack" {
		t.Fatalf("%s => %s", in, out)
	}
}

// The agents ContentOf reads are the ones it is asked of; another's call,
// though its file is named, says nothing.
func TestContentAgents(t *testing.T) {
	for _, a := range ContentAgents() {
		if !HasContent(a) {
			t.Errorf("%s", a)
		}
	}
	for _, a := range []string{"kimi", "droid", "opencode", "antigravity", ""} {
		if HasContent(a) {
			t.Errorf("%s reads", a)
		}
	}
	setupCalls(t)
	if _, err := ContentOf(Call{Agent: "kimi", File: "/nowhere.jsonl", To: 10}); err == nil {
		t.Error("kimi's call read as Claude Code's")
	}
}
