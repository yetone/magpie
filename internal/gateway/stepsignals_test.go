package gateway

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// What a tool said is read as Switchyard reads it (its tool_signals.rs
// tests, at 435d3b9): a failure's severity, and lines that only look like
// one stay clean.
func TestClassifyToolText(t *testing.T) {
	for _, c := range []struct {
		text    string
		sev     float64
		pattern string
	}{
		{"everything went fine", 0, ""},
		{"Traceback (most recent call last):\n  ValueError", sevHard, "traceback"},
		{"Out of memory: kill process 1234", sevCritical, "oom"},
		{"Connection refused on port 8000", sevHard, "connection_refused"},
		// the same refusal on Windows, from a Go and a .NET program
		{"dial tcp 127.0.0.1:8000: connectex: No connection could be made because the target machine actively refused it.", sevHard, "connection_refused"},
		{"System.Net.Sockets.SocketException (10061): No connection could be made because the target machine actively refused it.", sevHard, "connection_refused"},
		{"exit code 1\nTraceback (most recent call last):", sevHard, "traceback"},
		// Codex's clean result
		{"Chunk ID: abc\nProcess exited with code 0\nOutput:\nok", 0, ""},
		{"Process exited with code 1", sevSoft, "exit_nonzero"},
		{"Process exited with code 127", sevSoft, "exit_nonzero"},
		{"exit code: 2", sevSoft, "exit_nonzero"},
		{"exit status 3", sevSoft, "exit_nonzero"},
		{"exited with status 9", sevSoft, "exit_nonzero"},
		{"Process running with session ID 12\nOutput:\nerror[E0509]: cannot move out", sevHard, "compile_error"},
		{"Process exited with code 0\nOutput:\nTypeError: value is undefined\n    at main.js:1:2", sevHard, "runtime_exception"},
		{"Output:\npanic: runtime error: index out of range\n\ngoroutine 6 [running]:", sevHard, "runtime_panic"},
		{"error: patch failed: a.go:12", sevHard, "patch_error"},
		{"git: not found", sevHard, "cmd_not_found"},
		{"sh: 1: git: not found", sevHard, "cmd_not_found"},
		{"/bin/sh: 1: git: not found", sevHard, "cmd_not_found"},
		{"Looking for config key, not found in environment, using default.", 0, ""},
		{"HTTP/1.1 404 Not Found", 0, ""},
		{"lookup finished, key not found", 0, ""},
		{"GET /healthz -> 404 Not Found", 0, ""},
		// source that names exceptions is not one
		{"pub enum TypeError: this is documentation\nlet sample = 'panic: runtime error:';", 0, ""},
		{"Error: File does not exist. Note: current working directory is /app.", sevHard, "no_such_file"},
		{"The directory does not exist yet, creating it now.", 0, ""},
		// a JSON result's fields
		{`{"output":"","exit_code":7,"error":null}`, sevSoft, "exit_nonzero"},
		{`{"output":"","exit_code":-1,"error":null}`, sevSoft, "exit_nonzero"},
		{`{"success":false,"error":"No matching text"}`, sevHard, "tool_error"},
		{`{"success":false,"error":null}`, sevHard, "tool_error"},
		{`{"error":"Overwrite refused","stale_write_blocked":true}`, sevHard, "tool_error"},
		{`{"output":"out of memory","exit_code":1}`, sevCritical, "oom"},
		{`{"output":"done","exit_code":0,"error":null}`, 0, ""},
	} {
		sev, pats := classifyToolText(c.text)
		if sev != c.sev || c.pattern != "" && !slices.Contains(pats, c.pattern) || c.pattern == "" && len(pats) > 0 {
			t.Errorf("%q: %v %v, want %v %q", c.text, sev, pats, c.sev, c.pattern)
		}
	}
}

// stepReq is a request of one turn: the user's words, then each call and
// its result.
func stepReq(calls ...toolStep) *Request {
	req := &Request{Messages: []Message{{Role: "user", Parts: []Part{{Kind: Text, Text: "fix the build"}}}}}
	for i, c := range calls {
		id := fmt.Sprintf("call-%d", i)
		args, _ := json.Marshal(c.args)
		req.Messages = append(req.Messages,
			Message{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: id, Name: c.name, Args: args}}},
			Message{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: id, Text: c.result, IsError: c.err}}})
	}
	return req
}

type toolStep struct {
	name   string
	args   map[string]any
	result string
	err    bool
}

func bashCall(command, result string) toolStep {
	return toolStep{name: "Bash", args: map[string]any{"command": command}, result: result}
}

func turnStepsOf(req *Request) turnSteps {
	_, _, at := turnBegun(req)
	return stepsOf(req, at)
}

// What a read brought back is the file, not a failure: a log full of
// errors read with cat, grep or a Read tool says nothing of the turn.
// Only the read's own failing counts, and a missing file never does. A
// command that runs code keeps its signal however it reads.
func TestStepsReadsAreNoFailure(t *testing.T) {
	pytest := bashCall("pytest", "Traceback (most recent call last):\nValueError")
	for _, c := range []struct {
		name  string
		calls []toolStep
		sev   float64
	}{
		{"only the real run counts", []toolStep{
			pytest,
			{name: "Read", args: map[string]any{"file_path": "notes.md"}, result: `{"success":false,"error":"out of memory","exit_code":7}`},
			{name: "Grep", args: map[string]any{"pattern": "passed"}, result: "CHANGELOG.md: all tests passed"},
		}, sevHard},
		{"cat of a JSON file", []toolStep{bashCall("cat config.json", `{"error":"fixture data"}`)}, 0},
		{"cat that failed", []toolStep{bashCall("cat missing.json", `{"output":"","exit_code":7,"error":null}`)}, sevSoft},
		{"cat and a run", []toolStep{bashCall("cat config.json && python check.py", `{"error":"check rejected"}`)}, sevHard},
		{"a bin path", []toolStep{bashCall("/usr/bin/cat logfile.txt", "MemoryError\nall tests passed")}, 0},
		{"a pipe", []toolStep{bashCall("cd /repo && tail -n 100 logfile.txt | grep MemoryError", "MemoryError")}, 0},
		{"wrappers", []toolStep{bashCall("env MODE=debug timeout 5s rg 'MemoryError' .", "MemoryError")}, 0},
		{"git log", []toolStep{bashCall("git -C repo log --oneline", "abc fix: out of memory in parser")}, 0},
		{"sed's range", []toolStep{bashCall("sed -n 1,80p log.txt", "Out of memory")}, 0},
		{"argv", []toolStep{{name: "exec_command", args: map[string]any{"cmd": []any{"bash", "-lc", "cd repo && rg foo"}}, result: "MemoryError"}}, 0},
		{"argv that runs", []toolStep{{name: "exec_command", args: map[string]any{"cmd": []any{"bash", "-lc", "cat log; pytest"}}, result: "MemoryError"}}, sevCritical},
		{"then a run", []toolStep{bashCall("cat logfile.txt; pytest", "MemoryError")}, sevCritical},
		{"a substitution", []toolStep{bashCall("echo $(pytest)", "MemoryError")}, sevCritical},
		{"find -exec", []toolStep{bashCall("find . -name '*.py' -exec pytest ';'", "MemoryError")}, sevCritical},
		{"too long to read", []toolStep{bashCall("cat "+strings.Repeat("a", maxRetrievalBytes), "MemoryError")}, sevCritical},
		{"sed that writes", []toolStep{bashCall("sed -i s/a/b/ x.go", "MemoryError")}, sevCritical},
		{"missing file", []toolStep{
			bashCall("cat missing.txt", "missing.txt: No such file or directory"),
			{name: "Read", args: map[string]any{"file_path": "x"}, result: "File does not exist.", err: true},
		}, 0},
		{"a read the agent marked failed", []toolStep{{name: "Read", args: map[string]any{"file_path": "x"}, result: "permission denied", err: true}}, sevHard},
		// Codex says how the read went in the header; what it read follows Output:
		{"Codex read, clean", []toolStep{{name: "exec_command", args: map[string]any{"cmd": "cat run.log"}, result: "Chunk ID: abc\nProcess exited with code 0\nOutput:\nTraceback (most recent call last):\nMemoryError\nProcess exited with code 1\n"}}, 0},
		{"Codex read, failed", []toolStep{{name: "exec_command", args: map[string]any{"cmd": "cat run.log"}, result: "Chunk ID: abc\nProcess exited with code 1\nOutput:\nTraceback (most recent call last):\nMemoryError\n"}}, sevCritical},
		{"Hermes read, failed", []toolStep{{name: "terminal", args: map[string]any{"command": "cat run.log"}, result: `{"output":"MemoryError","exit_code":1,"error":null}`}}, sevCritical},
		{"Hermes read, clean", []toolStep{{name: "terminal", args: map[string]any{"command": "cat run.log"}, result: `{"output":"MemoryError","exit_code":0,"error":null}`}}, 0},
		{"an MCP read", []toolStep{{name: "mcp__fs__read_file", args: map[string]any{"path": "x"}, result: "Out of memory"}}, 0},
	} {
		if got := turnStepsOf(stepReq(c.calls...)); got.Severity != c.sev {
			t.Errorf("%s: severity %v %v, want %v", c.name, got.Severity, got.Patterns, c.sev)
		}
	}
}

// A read keeps its place among the latest results, so a failure before
// enough of them ages out.
func TestStepsReadsKeepTheirPlace(t *testing.T) {
	calls := []toolStep{bashCall("pytest", "Traceback (most recent call last):")}
	for range stepWindow - 1 {
		calls = append(calls, bashCall("cat a.txt", "MemoryError"))
	}
	if s := turnStepsOf(stepReq(calls...)); s.Severity != sevHard {
		t.Fatalf("in the window: %+v", s)
	}
	calls = append(calls, bashCall("cat b.txt", "ok"))
	if s := turnStepsOf(stepReq(calls...)); s.Severity != 0 {
		t.Fatalf("aged out: %+v", s)
	}
}

// One failure twice is one, with its paths and numbers apart; two
// failures, or one alone, are not.
func TestStepsRepeated(t *testing.T) {
	for _, c := range []struct {
		name string
		a, b string
		want bool
	}{
		{"paths and numbers", "error[E0308]: mismatched types at /tmp/a/src/lib.rs:12", "error[E0308]: mismatched types at /tmp/b/src/lib.rs:47", true},
		{"two failures", "error[E0308]: mismatched types", "error[E0509]: cannot move out", false},
		{"clean between", "ok", "Connection refused on port 8000", false},
		// an exit code alone is no failure to repeat
		{"soft", "exit code 1", "exit code 1", false},
	} {
		s := turnStepsOf(stepReq(bashCall("cargo build", c.a), bashCall("cargo build", c.b)))
		if s.Repeated != c.want {
			t.Errorf("%s: %+v", c.name, s)
		}
	}
	if s := turnStepsOf(stepReq(bashCall("cargo build", "Connection refused on port 8000"))); s.Repeated {
		t.Errorf("one failure: %+v", s)
	}
}

// A turn is stuck on the same failure twice, on one no retry gets past, or
// on a failure deep in a turn that changes nothing; one failure the agent
// goes on to edit for, or a long turn that changes files, is not.
func TestStepsStuck(t *testing.T) {
	fail := func(n int) toolStep {
		return bashCall("go test ./...", fmt.Sprintf("--- FAIL: TestX%d\npanic: runtime error: index out of range [%d]\n\ngoroutine 7 [running]:", n, n))
	}
	read := func(f string) toolStep {
		return toolStep{name: "Read", args: map[string]any{"file_path": f}, result: "package x"}
	}
	edit := toolStep{name: "Edit", args: map[string]any{"file_path": "x.go"}, result: "ok"}
	for _, c := range []struct {
		name  string
		calls []toolStep
		want  string
	}{
		{"clean", []toolStep{read("a.go"), read("b.go")}, ""},
		{"one failure", []toolStep{read("a.go"), fail(1)}, ""},
		{"the same failure twice", []toolStep{fail(1), read("x.go"), fail(1)}, "repeated"},
		{"out of memory", []toolStep{bashCall("make", "fatal error: out of memory")}, "critical"},
		// shallow: a failure with an edit since
		{"fixing it", []toolStep{fail(1), edit}, ""},
		// deep: four reads, then a failure, and no file changed
		{"stalled", []toolStep{read("a.go"), read("b.go"), read("c.go"), read("d.go"), fail(2)}, "stalled"},
		{"deep, changing files", []toolStep{read("a.go"), read("b.go"), read("c.go"), edit, fail(2)}, ""},
		{"deep, clean", []toolStep{read("a.go"), read("b.go"), read("c.go"), read("d.go"), read("e.go")}, ""},
		// an exit code alone, deep in a stall, is sure enough
		{"soft, stalled", []toolStep{read("a.go"), read("b.go"), read("c.go"), read("d.go"), bashCall("make", "exit status 2")}, "stalled"},
	} {
		s := turnStepsOf(stepReq(c.calls...))
		if got := s.stuck(); got != c.want {
			t.Errorf("%s: %q (%+v, score %.2f), want %q", c.name, got, s, s.score(), c.want)
		}
	}
}

// Only the turn the request is in is read: an earlier turn's failures
// are over, and so is its depth.
func TestStepsFromTheTurnsStart(t *testing.T) {
	req := stepReq(bashCall("make", "fatal error: out of memory"), bashCall("make", "fatal error: out of memory"))
	req.Messages = append(req.Messages,
		Message{Role: "assistant", Parts: []Part{{Kind: Text, Text: "the box is out of memory"}}},
		Message{Role: "user", Parts: []Part{{Kind: Text, Text: "now rename the helper"}}},
		Message{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: "n", Name: "Bash", Args: json.RawMessage(`{"command":"go build ./..."}`)}}},
		Message{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: "n", Text: "ok"}}})
	s := turnStepsOf(req)
	if s.Severity != 0 || s.Repeated || s.Depth != 3 || s.Results != 1 || s.stuck() != "" {
		t.Fatalf("%+v", s)
	}
}

// Who a call is, by what it does: writing, editing, reading or planning;
// a build or a test run is none of them.
func TestEffectOf(t *testing.T) {
	for _, c := range []struct {
		name string
		cmd  any
		want callEffect
	}{
		{"write", nil, effectWrite},
		{"multiedit", nil, effectEdit},
		{"str_replace_based_edit_tool", "view", effectRead},
		{"str_replace_based_edit_tool", "str_replace", effectEdit},
		{"todowrite", nil, effectPlan},
		{"bash", "cat > a.txt <<'EOF'", effectWrite},
		{"bash", "mkdir -p x", effectWrite},
		{"bash", "python -c \"open('a').write('x')\"", effectWrite},
		{"bash", "sed -i s/a/b/ x", effectEdit},
		{"bash", "gofmt -w .", effectEdit},
		{"bash", "git apply x.patch", effectEdit},
		{"bash", "rm -rf build", effectEdit},
		{"bash", "black --check .", effectOther},
		{"bash", "grep -rn foo .", effectRead},
		{"bash", "git status", effectRead},
		{"bash", "go test ./...", effectOther},
		{"shell", []any{"cargo", "fmt"}, effectEdit},
	} {
		if got := effectOf(c.name, c.cmd); got != c.want {
			t.Errorf("%s %v: %v, want %v", c.name, c.cmd, got, c.want)
		}
	}
}

// toolChat is a Chat conversation of one turn whose tool rounds ran these
// shell commands and got these results.
func toolChat(words string, rounds ...[2]string) string {
	ms := []string{`{"role":"user","content":` + quote(words) + `}`}
	for i, r := range rounds {
		id := fmt.Sprintf("c%d", i)
		args, _ := json.Marshal(map[string]string{"command": r[0]})
		ms = append(ms, `{"role":"assistant","content":null,"tool_calls":[{"id":"`+id+`","type":"function","function":{"name":"Bash","arguments":`+quote(string(args))+`}}]}`,
			`{"role":"tool","tool_call_id":"`+id+`","content":`+quote(r[1])+`}`)
	}
	return `{"model":"group/r","messages":[` + strings.Join(ms, ",") + `]}`
}

// A turn the decision model took to be easy goes to the easy rule's
// member; when its tool rounds then fail the same way twice, the rest of
// the turn goes to the hard rule's, and the trace says why. The turn
// stays there: a later round with nothing failing is still held on it.
func TestStepUpWithinATurn(t *testing.T) {
	s, c, _, _ := smartRuled(t, "")
	c.set("2", 0)
	words := "make the tests pass"
	fail := "--- FAIL: TestParse\npanic: runtime error: index out of range [3]\n\ngoroutine 7 [running]:\nmain.parse(/src/a.go:12)"
	out, r := postOK(t, s, "cc", toolChat(words))
	if !strings.Contains(out, "from ka") || r.Rule == nil || r.Rule.Use != "a/small" {
		t.Fatalf("turn start: %s %+v", out, r.Rule)
	}
	rounds := [][2]string{{"go test ./...", fail}}
	out, r = postOK(t, s, "cc", toolChat(words, rounds...))
	if !strings.Contains(out, "from ka") || !r.Rule.Held || r.Rule.Step != nil {
		t.Fatalf("one failure: %s %+v", out, r.Rule)
	}
	rounds = append(rounds, [2]string{"cat a.go", "package main"}, [2]string{"go test ./...", strings.Replace(fail, "[3]", "[4]", 1)})
	out, r = postOK(t, s, "cc", toolChat(words, rounds...))
	st := r.Rule.Step
	if !strings.Contains(out, "from kb") || r.Rule.Use != "b/big" || r.Rule.N != 1 || r.Rule.Held || st == nil ||
		st.N != 2 || st.From != "a/small" || st.Why != "repeated" || st.Depth != 7 || !slices.Contains(st.Patterns, "runtime_panic") {
		t.Fatalf("the same failure twice: %s %+v %+v", out, r.Rule, st)
	}
	rounds = append(rounds, [2]string{"go test ./...", "ok"})
	out, r = postOK(t, s, "cc", toolChat(words, rounds...))
	if !strings.Contains(out, "from kb") || r.Rule.Use != "b/big" || !r.Rule.Held || r.Rule.Step == nil || r.Rule.Step.From != "a/small" {
		t.Fatalf("after: %s %+v", out, r.Rule)
	}
}

// What doesn't step up: a turn whose rounds read files full of errors, a
// turn already on the hard rule, and a group that is strict.
func TestStepUpNotWhen(t *testing.T) {
	fail := "error[E0308]: mismatched types at /tmp/a/src/lib.rs:12"
	twice := [][2]string{{"cargo build", fail}, {"cargo build", fail}}
	for _, c := range []struct {
		name, aff, answer, want string
		rounds                  [][2]string
	}{
		{"reads", "", "2", "ka", [][2]string{{"cat build.log", fail}, {"grep -n error build.log", fail}, {"cat missing.log", "cat: missing.log: No such file or directory"}}},
		{"one failure", "", "2", "ka", twice[:1]},
		{"already hard", "", "1", "kb", twice},
		{"strict", provider.AffinityStrict, "2", "ka", twice},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, cls, _, _ := smartRuled(t, c.aff)
			cls.set(c.answer, 0)
			postOK(t, s, "cc", toolChat("fix the build"))
			out, r := postOK(t, s, "cc", toolChat("fix the build", c.rounds...))
			if !strings.Contains(out, "from "+c.want) || r.Rule == nil || r.Rule.Step != nil {
				t.Fatalf("%s %+v", out, r.Rule)
			}
		})
	}
}
