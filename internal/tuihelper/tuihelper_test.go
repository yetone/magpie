//go:build darwin || linux

package tuihelper

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

// helper runs serve on pipes: what the test writes is the caller's stdin,
// and each line serve writes comes back on the channel.
func helper(t *testing.T) (io.WriteCloser, <-chan out, <-chan error) {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	lines := make(chan out, 256)
	done := make(chan error, 1)
	go func() {
		err := serve(inR, outW, make(chan os.Signal))
		outW.Close()
		done <- err
	}()
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(outR)
		sc.Buffer(make([]byte, 64<<10), 16<<20)
		for sc.Scan() {
			var o out
			if err := json.Unmarshal(sc.Bytes(), &o); err != nil {
				t.Errorf("not JSON: %q", sc.Text())
				continue
			}
			lines <- o
		}
	}()
	t.Cleanup(func() { inW.Close() })
	return inW, lines, done
}

func send(t *testing.T, w io.Writer, v any) {
	t.Helper()
	b, _ := json.Marshal(v)
	if _, err := w.Write(append(b, '\n')); err != nil {
		t.Fatal(err)
	}
}

// The wait covers starting another test binary and its tool server, which
// passed the old 10s limit in a loaded full suite (#8489). It returns as soon
// as the line arrives; the cap only turns a real hang into a failure.
const outputWait = 2 * time.Minute

func until(t *testing.T, lines <-chan out, what string, ok func(out) bool) out {
	t.Helper()
	end := time.After(outputWait)
	for {
		select {
		case o, open := <-lines:
			if !open {
				t.Fatalf("%s: the helper ended first", what)
			}
			if ok(o) {
				return o
			}
		case <-end:
			t.Fatalf("%s: not in %s", what, outputWait)
		}
	}
}

func shows(s string) func(out) bool {
	return func(o out) bool { return o.Screen != nil && strings.Contains(*o.Screen, s) }
}

// The tools listing starts another test binary and its tool server. A loaded
// full suite passed the old 10s limit before the agent's screen arrived
// (#8489). The fake clock makes that delay real to the wait without slowing
// the test.
func TestUntilTakesLateAgentScreen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// On the old 10s timeout the fatal exit runs this before the bubble
		// ends, so the 10.25s sender can finish and the assertion is the only
		// failure.
		defer time.Sleep(time.Second)
		lines := make(chan out, 1)
		go func() {
			time.Sleep(10*time.Second + 250*time.Millisecond)
			screen := "ready with 1 tools"
			lines <- out{Screen: &screen}
		}()
		got := until(t, lines, "the agent's tools", shows("ready with 1 tools"))
		if !shows("ready with 1 tools")(got) {
			t.Fatalf("got %+v", got)
		}
	})
}

// A program started is told on, what it draws comes as screens, what is
// written is typed to it, and its end is the last line.
func TestTypedAndDrawn(t *testing.T) {
	w, lines, done := helper(t)
	dir := t.TempDir()
	send(t, w, map[string]any{"start": map[string]any{
		"path": "/bin/sh",
		"args": []string{"-c", `printf 'ready in %s\n' "$(basename "$PWD")"; read x; printf 'got %s\n' "$x"; exit 3`},
		"env":  []string{"PATH=/usr/bin:/bin", "TERM=xterm-256color"},
		"dir":  dir,
	}})
	until(t, lines, "started", func(o out) bool { return o.Started })
	until(t, lines, "the program's first words", shows("ready in "+dirBase(dir)))
	send(t, w, map[string]any{"write": "hello helper\r"})
	until(t, lines, "the answer to what was typed", shows("got hello helper"))
	e := until(t, lines, "the exit", func(o out) bool { return o.Exit != nil })
	if e.Exit.Code != 3 {
		t.Errorf("exit %+v, want code 3", *e.Exit)
	}
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func dirBase(d string) string { return d[strings.LastIndex(d, "/")+1:] }

// A reply the caller gave is the terminal's answer when the program asks
// it: a program that waits on the answer goes on.
func TestRepliesAnswered(t *testing.T) {
	w, lines, _ := helper(t)
	send(t, w, map[string]any{"start": map[string]any{
		"path":    "/bin/sh",
		"args":    []string{"-c", `printf 'ASK?'; read x; printf '\nanswered %s\n' "$x"; sleep 30`},
		"env":     []string{"PATH=/usr/bin:/bin", "TERM=xterm-256color"},
		"replies": []map[string]string{{"ask": "ASK?", "answer": "yes\r"}},
	}})
	until(t, lines, "the answer the program read", shows("answered yes"))
	send(t, w, map[string]any{"stop": true})
	until(t, lines, "the exit after stop", func(o out) bool { return o.Exit != nil })
}

// The caller going away ends the program with the helper.
func TestCallerGoneEndsProgram(t *testing.T) {
	w, lines, done := helper(t)
	pidFile := t.TempDir() + "/pid"
	send(t, w, map[string]any{"start": map[string]any{
		"path": "/bin/sh",
		"args": []string{"-c", `echo $$ > ` + pidFile + `; echo up; sleep 60`},
		"env":  []string{"PATH=/usr/bin:/bin", "TERM=xterm-256color"},
	}})
	until(t, lines, "up", shows("up"))
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	w.Close()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the helper outlived its caller by 10s")
	}
	if pid := strings.TrimSpace(string(b)); alive(pid) {
		t.Errorf("the program (%s) outlived the helper", pid)
	}
}

// A first line that isn't a start is answered with an error, and nothing
// runs.
func TestFirstLineMustStart(t *testing.T) {
	w, lines, done := helper(t)
	send(t, w, map[string]any{"write": "x"})
	o := until(t, lines, "the error", func(o out) bool { return o.Error != "" })
	if !strings.Contains(o.Error, "start") {
		t.Errorf("error %q", o.Error)
	}
	if err := <-done; err != nil {
		t.Error(err)
	}
}

// A program that can't be started is said so, as the last line.
func TestStartFailsSaid(t *testing.T) {
	w, lines, _ := helper(t)
	send(t, w, map[string]any{"start": map[string]any{"path": "/no/such/program", "env": []string{"PATH=/usr/bin:/bin"}}})
	until(t, lines, "the error", func(o out) bool { return o.Error != "" })
}

func alive(pid string) bool {
	p, err := strconv.Atoi(pid)
	if err != nil {
		return false
	}
	return syscall.Kill(p, 0) == nil
}

// With no env, the program has the helper's own environment.
func TestNoEnvIsHelpers(t *testing.T) {
	t.Setenv("TUIHELPER_SEEN", "from the helper")
	w, lines, _ := helper(t)
	send(t, w, map[string]any{"start": map[string]any{
		"path": "/bin/sh",
		"args": []string{"-c", `printf 'env %s\n' "$TUIHELPER_SEEN"; sleep 30`},
	}})
	until(t, lines, "the helper's variable", shows("env from the helper"))
	send(t, w, map[string]any{"stop": true})
	until(t, lines, "the exit after stop", func(o out) bool { return o.Exit != nil })
}

// Told tools first, the helper names the tool server to give the agent;
// the agent's calls come out as calls, the caller's results go back to
// it, and the first message can wait for the agent to have listed them.
func TestToolsCalledAndAnswered(t *testing.T) {
	w, lines, done := helper(t)
	send(t, w, map[string]any{"tools": []map[string]any{
		{"name": "read", "description": "Read a file", "inputSchema": map[string]any{"type": "object"}},
	}})
	m := until(t, lines, "the tool server", func(o out) bool { return o.MCP != nil })
	exe, _ := os.Executable()
	if m.MCP.Command != exe || len(m.MCP.Args) != 4 || m.MCP.Args[0] != "mcp-helper" {
		t.Fatalf("mcp = %+v", *m.MCP)
	}
	for _, a := range m.MCP.Args {
		if strings.HasPrefix(a, "http") {
			t.Errorf("the callback's address is on the command line: %v", m.MCP.Args)
		}
	}
	spec, _ := json.Marshal(m.MCP)
	send(t, w, map[string]any{"start": map[string]any{
		"path": exe,
		"env":  []string{"PATH=/usr/bin:/bin", "TERM=xterm-256color", fakeAgentEnv + "=" + string(spec)},
	}})
	until(t, lines, "listed", func(o out) bool { return o.Listed })
	until(t, lines, "the agent's tools", shows("ready with 1 tools"))
	send(t, w, map[string]any{"write": "notes.txt\r"})
	c := until(t, lines, "the call", func(o out) bool { return o.Call != nil }).Call
	if c.Name != "read" || string(c.Arguments) != `{"path":"notes.txt"}` {
		t.Fatalf("call %+v", *c)
	}
	send(t, w, map[string]any{"result": map[string]any{"id": "nope", "content": "x"}})
	if o := until(t, lines, "the unknown id's error", func(o out) bool { return o.Error != "" }); !strings.Contains(o.Error, "nope") {
		t.Errorf("error %q", o.Error)
	}
	send(t, w, map[string]any{"result": map[string]any{"id": c.ID, "content": "line one", "isError": true}})
	until(t, lines, "the result the agent got", shows("got [line one] error=true"))
	send(t, w, map[string]any{"stop": true})
	until(t, lines, "the exit after stop", func(o out) bool { return o.Exit != nil })
	if err := <-done; err != nil {
		t.Error(err)
	}
}

// A call still held when the program ends is refused, and its files go:
// nothing is left of the run.
func TestToolsGoneWithTheProgram(t *testing.T) {
	w, lines, done := helper(t)
	send(t, w, map[string]any{"tools": []map[string]any{{"name": "read", "inputSchema": map[string]any{"type": "object"}}}})
	m := until(t, lines, "the tool server", func(o out) bool { return o.MCP != nil })
	spec, _ := json.Marshal(m.MCP)
	exe, _ := os.Executable()
	send(t, w, map[string]any{"start": map[string]any{
		"path": exe,
		"env":  []string{"PATH=/usr/bin:/bin", "TERM=xterm-256color", fakeAgentEnv + "=" + string(spec)},
	}})
	until(t, lines, "the agent's tools", shows("ready with 1 tools"))
	send(t, w, map[string]any{"write": "a\r"})
	until(t, lines, "the call", func(o out) bool { return o.Call != nil })
	send(t, w, map[string]any{"stop": true})
	until(t, lines, "the exit", func(o out) bool { return o.Exit != nil })
	if err := <-done; err != nil {
		t.Error(err)
	}
	dir := m.MCP.Args[1][:strings.LastIndex(m.MCP.Args[1], "/")]
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the tools' folder %s outlived the helper: %v", dir, err)
	}
}

// A result with no tools given is said to be one.
func TestResultWithoutTools(t *testing.T) {
	w, lines, _ := helper(t)
	send(t, w, map[string]any{"start": map[string]any{
		"path": "/bin/sh", "args": []string{"-c", "sleep 30"}, "env": []string{"PATH=/usr/bin:/bin"},
	}})
	until(t, lines, "started", func(o out) bool { return o.Started })
	send(t, w, map[string]any{"result": map[string]any{"id": "x", "content": "y"}})
	if o := until(t, lines, "the error", func(o out) bool { return o.Error != "" }); !strings.Contains(o.Error, "no tools") {
		t.Errorf("error %q", o.Error)
	}
	send(t, w, map[string]any{"stop": true})
	until(t, lines, "the exit", func(o out) bool { return o.Exit != nil })
}
