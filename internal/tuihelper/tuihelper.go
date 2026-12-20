// Package tuihelper is `magpie tui-helper`: internal/tuidrive's terminal
// for a program that isn't Go, a plugin that drives an agent's interactive
// mode (the agy-tui plugin drives agy's). The helper runs one program in a
// terminal of its own and speaks JSON, one object a line:
//
// It reads, on stdin:
//
//	{"tools": [{"name", "description", "inputSchema"}, …]}
//	                   first, when the agent is to have the caller's tools
//	{"start": {"path": …, "args": […], "env": […], "dir": …,
//	           "replies": [{"ask": …, "answer": …}]}}  once
//	{"write": "…"}                                     typed to the program
//	{"result": {"id", "content", "isError", "tools"}}  answers a call
//	{"pause": true}    holds the program stopped (SIGSTOP; nothing on
//	                   Windows) while its caller waits on something else,
//	                   as agy-tui does on a call's result: it draws
//	                   nothing, and neither it nor the helper spends CPU.
//	                   Any other line lets it run again first.
//	{"stop": true}                                     ends it
//
// and writes, on stdout:
//
//	{"mcp": {"command": …, "args": […]}}   told tools: the stdio MCP server
//	                  (magpie's tuitools.RunMCP) to give the agent before
//	                  it starts, as its own configuration names one
//	{"started": true}
//	{"paused": true|false}   the program was held stopped, or runs again
//	{"listed": true}  the agent has listed the tools: send the first
//	                  message after it
//	{"call": {"id", "name", "arguments"}}   the agent called a tool; it
//	                  waits until a result with that id is given
//	{"dropped": "id"} the agent stopped waiting for that call
//	{"screen": "…"}   the screen as it stands (tuidrive's Now), each time
//	                  it changed, no more often than every screenWait
//	{"exit": {"code": n, "error": "…"}}   last: the program ended
//	{"error": "…"}    last: it couldn't be started; before then, a line
//	                  that couldn't be done (a write, a result)
//
// The tools are served through tuitools.Bridge: a callback on loopback
// under a token kept in a 0600 file, never on a command line. Calls still
// held when the program ends are refused.
//
// The environment is the one given, whole (tuidrive adds nothing); with
// none ("env" left out), the helper's own, as its caller started it. The
// program ends with the helper: on stdin closing (its caller gone), on
// "stop", and on the signals tuidrive names (EndSignals).
package tuihelper

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/tuidrive"
	"github.com/yetone/magpie/internal/tuitools"
)

// Command is the hidden subcommand that runs it.
const Command = "tui-helper"

// screenWait is the least time between two screens told: an agent redraws
// a spinner many times a second, and its caller wants what is on the
// screen, not each frame.
var screenWait = 50 * time.Millisecond

type start struct {
	Path    string   `json:"path"`
	Args    []string `json:"args"`
	Env     []string `json:"env"`
	Dir     string   `json:"dir"`
	Replies []struct {
		Ask    string `json:"ask"`
		Answer string `json:"answer"`
	} `json:"replies"`
}

type in struct {
	Tools  json.RawMessage  `json:"tools"`
	Start  *start           `json:"start"`
	Write  *string          `json:"write"`
	Result *tuitools.Result `json:"result"`
	Pause  bool             `json:"pause"`
	Stop   bool             `json:"stop"`
	// long is a line of longLine or more (set as it is read)
	long bool
}

// longLine is a line long enough that the heap it took goes back to the
// system once it has been handled. The helper allocates little else, so
// the runtime collects it only when it forces a collection, every two
// minutes, and gives the pages back over minutes after: on a test Mac a
// helper given two 2 MB tool results stayed at 22 MB for two minutes.
// The collection costs about a millisecond, after a line that took more
// to read and decode.
const longLine = 1 << 20

type mcpServer struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

type exitInfo struct {
	Code  int    `json:"code"`
	Error string `json:"error,omitempty"`
}

type out struct {
	MCP     *mcpServer     `json:"mcp,omitempty"`
	Started bool           `json:"started,omitempty"`
	Paused  *bool          `json:"paused,omitempty"`
	Listed  bool           `json:"listed,omitempty"`
	Call    *tuitools.Call `json:"call,omitempty"`
	Dropped string         `json:"dropped,omitempty"`
	Screen  *string        `json:"screen,omitempty"`
	Exit    *exitInfo      `json:"exit,omitempty"`
	Error   string         `json:"error,omitempty"`
}

// Run is the helper, on os.Stdin and os.Stdout.
func Run(args []string) error {
	if len(args) > 0 {
		fmt.Fprintln(os.Stderr, "usage: magpie tui-helper (JSON lines on stdin; see internal/tuihelper)")
		return errors.New("tui-helper takes no arguments")
	}
	// One P: the helper relays one program's terminal, a read, a redraw
	// and a line at a time, with nothing to run in parallel. With one P a
	// core (GOMAXPROCS's default) each read also woke idle Ps' threads to
	// look for work: on a test Mac with 18 cores, a helper behind a 30fps
	// redraw spent 1.0% of a core and ran 15 threads; on one P, 0.5% and
	// 10 threads, with 1 MB less footprint.
	runtime.GOMAXPROCS(1)
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, tuidrive.EndSignals...)
	return serve(os.Stdin, os.Stdout, sigs)
}

func serve(r io.Reader, w io.Writer, sigs <-chan os.Signal) error {
	var mu sync.Mutex
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	say := func(o out) {
		mu.Lock()
		defer mu.Unlock()
		_ = enc.Encode(o)
	}
	lines := newLines(r)
	var first in
	if !lines.Scan() {
		return lines.Err()
	}
	if err := json.Unmarshal(lines.Bytes(), &first); err != nil {
		first = in{}
	}
	var bridge *tuitools.Bridge
	var listed <-chan struct{}
	if len(first.Tools) > 0 {
		exe, err := os.Executable()
		if err != nil {
			say(out{Error: err.Error()})
			return nil
		}
		bridge, err = tuitools.NewBridge(first.Tools,
			func(c tuitools.Call) { say(out{Call: &c}) },
			func(id string) { say(out{Dropped: id}) })
		if err != nil {
			say(out{Error: err.Error()})
			return nil
		}
		defer bridge.Close()
		listed = bridge.Listed()
		say(out{MCP: &mcpServer{Command: exe, Args: bridge.Args()}})
		if !lines.Scan() {
			return lines.Err()
		}
		if err := json.Unmarshal(lines.Bytes(), &first); err != nil {
			first = in{}
		}
	}
	if first.Start == nil || first.Start.Path == "" {
		say(out{Error: "the first line is {\"start\": {\"path\": …}}, or {\"tools\": […]} and then it"})
		return nil
	}
	s := first.Start
	if s.Dir != "" {
		// the helper is the program's alone: it starts in the folder given
		if err := os.Chdir(s.Dir); err != nil {
			say(out{Error: err.Error()})
			return nil
		}
	}
	t := tuidrive.New()
	for _, r := range s.Replies {
		if r.Ask != "" {
			t.Replies = append(t.Replies, tuidrive.Reply{Ask: r.Ask, Answer: r.Answer})
		}
	}
	env := s.Env
	if env == nil {
		env = os.Environ()
	}
	if err := t.Start(s.Path, s.Args, env); err != nil {
		say(out{Error: err.Error()})
		return nil
	}
	say(out{Started: true})

	// what the caller sends, read beside the screen
	input := make(chan in)
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		for lines.Scan() {
			var m in
			if json.Unmarshal(lines.Bytes(), &m) == nil {
				m.long = len(lines.Bytes()) >= longLine
				input <- m
			}
		}
	}()

	last := ""
	tell := func() {
		if now := t.Now(); now != last {
			last = now
			say(out{Screen: &now})
		}
	}
	var wait <-chan time.Time
	for {
		select {
		case <-t.Changed():
			if wait == nil {
				wait = time.After(screenWait)
			}
		case <-wait:
			wait = nil
			tell()
		case <-listed:
			listed = nil
			say(out{Listed: true})
		case m := <-input:
			if m.Pause {
				if t.Pause(true) {
					say(out{Paused: &m.Pause})
					// held stopped, the program draws nothing and the
					// helper has nothing to do, often for an hour (a
					// parked turn): the heap a long line or a screen grew
					// goes back to the system now, not over the minutes
					// the runtime's scavenger takes
					debug.FreeOSMemory()
				}
				continue
			}
			// whatever comes next is for a running program: a write to a
			// stopped one fills the terminal's input and waits
			if t.Pause(false) {
				say(out{Paused: &m.Pause})
			}
			if m.Write != nil {
				if _, err := t.Write([]byte(*m.Write)); err != nil {
					say(out{Error: "write: " + err.Error()})
				}
			}
			if m.Result != nil {
				if bridge == nil {
					say(out{Error: "result: the program was given no tools"})
				} else if err := bridge.Answer(*m.Result); err != nil {
					say(out{Error: "result: " + err.Error()})
				}
			}
			if m.Stop {
				t.Stop()
			}
			if m.long {
				debug.FreeOSMemory()
			}
		case <-gone:
			// the caller is gone: nothing reads what the program does
			t.Stop()
			<-t.Exited()
			return nil
		case <-sigs:
			t.Stop()
			<-t.Exited()
			return nil
		case <-t.Exited():
			// a call still held is refused before the exit is told
			bridge.Close()
			tell()
			e := exitInfo{}
			if err := t.Exit(); err != nil {
				e.Code = -1
				var ee *exec.ExitError
				if errors.As(err, &ee) {
					e.Code = ee.ExitCode()
				}
				e.Error = err.Error()
			}
			say(out{Exit: &e})
			return nil
		}
	}
}
