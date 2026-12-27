package gateway

import (
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// The commands a desktop page runs with Full Computer Access. They last
// while the viewer allows it and has the page open: taking the access back,
// deleting the artifact, closing its last tab or quitting magpie ends them,
// with what they started.
const (
	desktopProcsMost = 64      // commands a page has running at most
	desktopExecMost  = 8 << 20 // bytes of each of exec's outputs kept
)

// how often what a page has going on the computer is looked at, and how long
// it goes on with no tab of the page open
var desktopWatchEvery, desktopAlone = 5 * time.Second, time.Minute

// desktopPTYHandle abstracts a native platform pseudo-terminal whose process
// lifecycle is tied to the PTY itself (such as Windows ConPTY).
type desktopPTYHandle interface {
	io.ReadWriteCloser
	Resize(cols, rows int) error
	Pid() int
	Wait() (int, error)
	Kill()
}

type desktopProc struct {
	stdin     io.WriteCloser
	ptyMaster *os.File         // non-nil on Unix when backed by /dev/ptmx
	ptyHandle desktopPTYHandle // non-nil on Windows when backed by ConPTY
	tree      *proc.Tree       // nil until it has started
	ended     bool             // killed, maybe before it started
	over      chan struct{}    // closed once it has ended, or never started
}

// hold keeps a place for a command under key, or answers why it can't.
func (st *desktopState) hold(key string) (*desktopProc, map[string]any) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.procs[key] != nil {
		return nil, desktopErr("EEXIST", "a process with this id is running")
	}
	if len(st.procs) >= desktopProcsMost {
		return nil, desktopErr("EAGAIN", "this page has too many processes running")
	}
	dp := &desktopProc{over: make(chan struct{})}
	st.procs[key] = dp
	st.look()
	return dp, nil
}

// started has dp be tree, ended at once when dp was killed meanwhile.
func (st *desktopState) started(dp *desktopProc, tree *proc.Tree, stdin io.WriteCloser, ptyMaster *os.File) {
	st.mu.Lock()
	dp.tree, dp.stdin, dp.ptyMaster = tree, stdin, ptyMaster
	ended := dp.ended
	st.mu.Unlock()
	if ended {
		if ptyMaster != nil {
			_ = ptyMaster.Close()
		}
		tree.Kill()
	}
}

func (st *desktopState) drop(key string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if dp := st.procs[key]; dp != nil {
		delete(st.procs, key)
		close(dp.over)
	}
}

// stopDesktopCommands kills every page's commands and returns what closes as
// each ends: the magpie they run in is ending, on macOS and Linux they would
// go on without it, and no page could reach them then. A key, a tray icon
// and the Dock's badge are the app's own and go with it.
func stopDesktopCommands() (over []<-chan struct{}) {
	desktopStatesMu.Lock()
	all := slices.Collect(maps.Values(desktopStates))
	desktopStatesMu.Unlock()
	for _, st := range all {
		st.mu.Lock()
		for _, dp := range st.procs {
			over = append(over, dp.over)
		}
		st.mu.Unlock()
		st.kill("")
	}
	return over
}

// endDesktopCommands is stopDesktopCommands, waited for until ctx ends: it
// returns how many commands still run then.
func endDesktopCommands(ctx context.Context) int {
	all := stopDesktopCommands()
	for i, over := range all {
		select {
		case <-over:
		case <-ctx.Done():
			return len(all) - i
		}
	}
	return 0
}

// kill ends the command at key, or every one with key "".
func (st *desktopState) kill(key string) {
	var trees []*proc.Tree
	var masters []*os.File
	var handles []desktopPTYHandle
	st.mu.Lock()
	for k, dp := range st.procs {
		if key == "" || k == key {
			dp.ended = true
			if dp.ptyMaster != nil {
				masters = append(masters, dp.ptyMaster)
				dp.ptyMaster = nil
			}
			if dp.ptyHandle != nil {
				handles = append(handles, dp.ptyHandle)
				dp.ptyHandle = nil
			}
			if dp.tree != nil {
				trees = append(trees, dp.tree)
			}
		}
	}
	st.mu.Unlock()
	for _, h := range handles {
		h.Kill()
		_ = h.Close()
	}
	for _, m := range masters {
		_ = m.Close()
	}
	for _, t := range trees {
		t.Kill()
	}
}

// desktopOut sends what a command writes to the page as events.
type desktopOut struct {
	st        *desktopState
	id, event string
}

func (o desktopOut) Write(b []byte) (int, error) {
	o.st.emit(desktopEvent{ID: o.id, Event: o.event, Payload: string(b)})
	return len(b), nil
}

// cappedOutput keeps the first most bytes written to it.
type cappedOutput struct {
	bytes.Buffer
	most int
	cut  bool
}

func (c *cappedOutput) Write(b []byte) (int, error) {
	n := len(b)
	if left := c.most - c.Len(); n > left {
		b, c.cut = b[:left], true
	}
	c.Buffer.Write(b)
	return n, nil
}

func desktopArgs(v any) []string {
	arr, _ := v.([]any)
	var out []string
	for _, a := range arr {
		if s, ok := a.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func argAny(args []any, i int) any {
	if i >= len(args) {
		return nil
	}
	return args[i]
}

func argInt(args []any, i, def int) int {
	if i >= len(args) || args[i] == nil {
		return def
	}
	switch v := args[i].(type) {
	case float64:
		return int(v)
	case int:
		return v
	default:
		return def
	}
}

func desktopProcEnv(opts map[string]any, pty bool, cols, rows int) []string {
	var extra map[string]any
	if opts != nil {
		extra, _ = opts["env"].(map[string]any)
	}
	if !pty && len(extra) == 0 {
		return nil
	}
	env := append([]string{}, os.Environ()...)
	hasTerm := false
	for _, e := range env {
		if strings.HasPrefix(e, "TERM=") {
			hasTerm = true
			break
		}
	}
	if pty {
		if !hasTerm {
			env = append(env, "TERM=xterm-256color")
		}
		env = append(env, "COLUMNS="+strconv.Itoa(cols), "LINES="+strconv.Itoa(rows))
	}
	added := 0
	for k, v := range extra {
		if added >= 64 {
			break
		}
		vs, ok := v.(string)
		if !ok || k == "" || len(k) > 128 || len(vs) > 4096 || strings.ContainsAny(k, "=\x00") || strings.ContainsRune(vs, 0) {
			continue
		}
		env = append(env, k+"="+vs)
		added++
	}
	return env
}

// spawn starts the page's command under its id: childProcess's, whose
// stdout and stderr come apart, or pty's, backed by a real OS PTY on Unix
// (falling back to a merged pipe where native PTY is unavailable).
func (st *desktopState) spawn(args []any, pty bool) map[string]any {
	id, bin := argStr(args, 0), argStr(args, 1)
	if bin == "" && pty {
		bin, _ = desktopShell()
	}
	if id == "" || bin == "" || strings.ContainsRune(id, 0) {
		return desktopErr("EINVAL", "spawn requires id and command")
	}
	dp, no := st.hold(id)
	if no != nil {
		return no
	}
	opts := argMap(args, 3)
	cols, rows := 80, 24
	if opts != nil {
		if c, ok := opts["cols"].(float64); ok && c >= 1 && c <= 500 {
			cols = int(c)
		}
		if r, ok := opts["rows"].(float64); ok && r >= 1 && r <= 500 {
			rows = int(r)
		}
	}
	cmdArgs := desktopArgs(argAny(args, 2))
	var cmdDir string
	if opts != nil {
		cmdDir, _ = opts["cwd"].(string)
	}
	bin = desktopBin(bin, cmdDir)
	env := desktopProcEnv(opts, pty, cols, rows)

	// On Windows, attach directly to a native ConPTY (CreatePseudoConsole).
	if pty {
		if ph, perr := startPlatformPTY(bin, cmdArgs, cmdDir, env, cols, rows); perr == nil {
			st.mu.Lock()
			dp.stdin = ph
			dp.ptyHandle = ph
			ended := dp.ended
			st.mu.Unlock()
			if ended {
				ph.Kill()
				_ = ph.Close()
				st.drop(id)
				return desktopErr("EINTR", "process killed before start")
			}
			readDone := make(chan struct{})
			go func() {
				defer close(readDone)
				defer contained("what a page's program says")
				buf := make([]byte, 8192)
				for {
					n, rerr := ph.Read(buf)
					if n > 0 {
						st.emit(desktopEvent{ID: id, Event: "data", Payload: string(buf[:n])})
					}
					if rerr != nil {
						return
					}
				}
			}()
			go func() {
				defer contained("the end of a page's program")
				code, werr := ph.Wait()
				select {
				case <-readDone:
				case <-time.After(150 * time.Millisecond):
				}
				_ = ph.Close()
				<-readDone
				st.drop(id)
				st.emit(desktopEvent{ID: id, Event: "exit", Payload: map[string]any{"exitCode": desktopExit(code, werr)}})
			}()
			return desktopOK(map[string]any{"pid": ph.Pid(), "nativePty": true})
		}
	}

	cmd := proc.CommandContext(context.Background(), bin, cmdArgs...)
	if cmdDir != "" {
		cmd.Dir = cmdDir
	}
	if len(env) > 0 {
		cmd.Env = env
	}

	var stdin io.WriteCloser
	var ptyMaster *os.File
	var ptySlave *os.File
	if pty {
		if m, sl, perr := openDesktopPTY(cols, rows); perr == nil {
			ptyMaster, ptySlave = m, sl
			cmd.Stdin, cmd.Stdout, cmd.Stderr = sl, sl, sl
			setDesktopPTYAttr(cmd)
			stdin = m
		}
	}
	if ptyMaster == nil {
		var err error
		stdin, err = cmd.StdinPipe()
		if err != nil {
			st.drop(id)
			return desktopErr("EIO", err.Error())
		}
		if pty {
			out := desktopOut{st, id, "data"}
			cmd.Stdout, cmd.Stderr = out, out
		} else {
			cmd.Stdout, cmd.Stderr = desktopOut{st, id, "stdout"}, desktopOut{st, id, "stderr"}
		}
	}
	tree, err := proc.StartTree(cmd)
	if ptySlave != nil {
		_ = ptySlave.Close()
	}
	if err != nil {
		if ptyMaster != nil {
			_ = ptyMaster.Close()
		} else if stdin != nil {
			_ = stdin.Close()
		}
		st.drop(id)
		return desktopErr("ENOENT", err.Error())
	}
	st.started(dp, tree, stdin, ptyMaster)
	var readDone chan struct{}
	if ptyMaster != nil {
		readDone = make(chan struct{})
		go func(m *os.File) {
			defer close(readDone)
			defer contained("what a page's program says")
			buf := make([]byte, 8192)
			for {
				n, rerr := m.Read(buf)
				if n > 0 {
					st.emit(desktopEvent{ID: id, Event: "data", Payload: string(buf[:n])})
				}
				if rerr != nil {
					return
				}
			}
		}(ptyMaster)
	}
	go func() {
		defer contained("the end of a page's program")
		err := tree.Wait()
		// Give PTY reader a brief moment to drain buffered output before closing master.
		if ptyMaster != nil {
			select {
			case <-readDone:
			case <-time.After(150 * time.Millisecond):
			}
			_ = ptyMaster.Close()
			if readDone != nil {
				<-readDone
			}
		}
		st.drop(id)
		code := desktopExit(cmd.ProcessState.ExitCode(), err)
		exit := map[string]any{"code": code, "signal": nil}
		if pty {
			exit = map[string]any{"exitCode": code}
		}
		st.emit(desktopEvent{ID: id, Event: "exit", Payload: exit})
	}()
	return desktopOK(map[string]any{"pid": cmd.Process.Pid, "nativePty": ptyMaster != nil})
}

// desktopExit is a command's exit code. One whose output a child of its
// kept open has ended all the same.
func desktopExit(code int, err error) int {
	if code == 0 && err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return 1
	}
	return code
}

// exec runs a line in the system's shell and answers what it wrote.
func (st *desktopState) exec(ctx context.Context, args []any) map[string]any {
	line := strings.TrimSpace(argStr(args, 0))
	if line == "" {
		return desktopErr("EINVAL", "command is required")
	}
	opts := argMap(args, 1)
	timeout := 30 * time.Second
	if ms, ok := opts["timeout"].(float64); ok && ms > 0 && ms <= 120000 {
		timeout = time.Duration(ms) * time.Millisecond
	}
	// no id of a page's holds a NUL
	key := "\x00" + newCallID()
	dp, no := st.hold(key)
	if no != nil {
		return no
	}
	defer st.drop(key)
	bin, flag := desktopShell()
	cmd := proc.CommandContext(context.Background(), bin, flag, line)
	cmd.Dir, _ = opts["cwd"].(string)
	stdout, stderr := &cappedOutput{most: desktopExecMost}, &cappedOutput{most: desktopExecMost}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	tree, err := proc.StartTree(cmd)
	if err != nil {
		return desktopErr("EIO", err.Error())
	}
	st.started(dp, tree, nil, nil)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stop := context.AfterFunc(ctx, tree.Kill)
	err = tree.Wait()
	stop()
	out := map[string]any{"stdout": stdout.String(), "stderr": stderr.String(), "code": desktopExit(cmd.ProcessState.ExitCode(), err)}
	if stdout.cut || stderr.cut {
		out["truncated"] = true
	}
	return desktopOK(out)
}

func handleDesktopChildProcess(ctx context.Context, st *desktopState, method string, args []any) map[string]any {
	switch method {
	case "exec":
		return st.exec(ctx, args)
	case "spawn":
		return st.spawn(args, false)
	case "write", "end":
		st.mu.Lock()
		var stdin io.WriteCloser
		if dp := st.procs[argStr(args, 0)]; dp != nil {
			stdin = dp.stdin
		}
		st.mu.Unlock()
		if method == "end" {
			if stdin != nil {
				_ = stdin.Close()
			}
			return desktopOK(true)
		}
		if stdin == nil {
			return desktopErr("ESRCH", "process not running")
		}
		if _, err := io.WriteString(stdin, argStr(args, 1)); err != nil {
			return desktopErr("EIO", err.Error())
		}
		return desktopOK(true)
	case "kill":
		if id := argStr(args, 0); id != "" {
			st.kill(id)
		}
		return desktopOK(true)
	default:
		return desktopErr("EINVAL", "unknown childProcess method "+method)
	}
}

func handleDesktopPTY(st *desktopState, method string, args []any) map[string]any {
	switch method {
	case "spawn":
		return st.spawn(args, true)
	case "write", "kill":
		return handleDesktopChildProcess(context.Background(), st, method, args)
	case "resize":
		id := argStr(args, 0)
		cols := argInt(args, 1, 80)
		rows := argInt(args, 2, 24)
		st.mu.Lock()
		var master *os.File
		var ph desktopPTYHandle
		if dp := st.procs[id]; dp != nil {
			master = dp.ptyMaster
			ph = dp.ptyHandle
		}
		st.mu.Unlock()
		if ph != nil {
			if err := ph.Resize(cols, rows); err != nil {
				return desktopErr("EIO", err.Error())
			}
		} else if master != nil {
			if err := resizeDesktopPTY(master, cols, rows); err != nil {
				return desktopErr("EIO", err.Error())
			}
		}
		return desktopOK(true)
	default:
		return desktopErr("EINVAL", "unknown pty method "+method)
	}
}
