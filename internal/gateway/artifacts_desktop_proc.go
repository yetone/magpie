package gateway

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/proc"
)

// The commands a desktop page runs with Full Computer Access. They last
// while the viewer allows it and has the page open: taking the access back,
// deleting the artifact or closing its last tab ends them, with what they
// started.
const (
	desktopProcsMost = 64      // commands a page has running at most
	desktopExecMost  = 8 << 20 // bytes of each of exec's outputs kept
)

// how often a page's running commands are looked at, and how long they go
// on with no tab of it open
var desktopWatchEvery, desktopAlone = 5 * time.Second, time.Minute

type desktopProc struct {
	stdin io.WriteCloser
	tree  *proc.Tree // nil until it has started
	ended bool       // killed, maybe before it started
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
	dp := &desktopProc{}
	st.procs[key] = dp
	if !st.watched {
		st.watched = true
		go st.watch(desktopWatchEvery, desktopAlone)
	}
	return dp, nil
}

// started has dp be tree, ended at once when dp was killed meanwhile.
func (st *desktopState) started(dp *desktopProc, tree *proc.Tree, stdin io.WriteCloser) {
	st.mu.Lock()
	dp.tree, dp.stdin = tree, stdin
	ended := dp.ended
	st.mu.Unlock()
	if ended {
		tree.Kill()
	}
}

func (st *desktopState) drop(key string) {
	st.mu.Lock()
	delete(st.procs, key)
	st.mu.Unlock()
}

// kill ends the command at key, or every one with key "".
func (st *desktopState) kill(key string) {
	var trees []*proc.Tree
	st.mu.Lock()
	for k, dp := range st.procs {
		if key == "" || k == key {
			dp.ended = true
			if dp.tree != nil {
				trees = append(trees, dp.tree)
			}
		}
	}
	st.mu.Unlock()
	for _, t := range trees {
		t.Kill()
	}
}

// watch ends the page's commands once it no longer has Full, whichever
// process took it back or deleted the artifact, or once no tab has had the
// page open for alone. It returns when none is left.
func (st *desktopState) watch(every, alone time.Duration) {
	var since time.Time
	for {
		time.Sleep(every)
		st.mu.Lock()
		if len(st.procs) == 0 {
			st.watched = false
			st.mu.Unlock()
			return
		}
		if len(st.subs) > 0 {
			since = time.Time{}
		} else if since.IsZero() {
			since = time.Now()
		}
		st.mu.Unlock()
		// a tier that can't be read is not one that was taken back
		tier, err := artifact.GetDesktopTier(st.artID)
		if err == nil && tier != artifact.DesktopTierFull || !since.IsZero() && time.Since(since) >= alone {
			st.kill("")
		}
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

// spawn starts the page's command under its id: childProcess's, whose
// stdout and stderr come apart, or pty's, whose output is one stream.
func (st *desktopState) spawn(args []any, pty bool) map[string]any {
	id, bin := argStr(args, 0), argStr(args, 1)
	if bin == "" && pty {
		bin = "/bin/sh"
		if runtime.GOOS == "windows" {
			bin = "cmd.exe"
		}
	}
	if id == "" || bin == "" || strings.ContainsRune(id, 0) {
		return desktopErr("EINVAL", "spawn requires id and command")
	}
	dp, no := st.hold(id)
	if no != nil {
		return no
	}
	cmd := proc.CommandContext(context.Background(), bin, desktopArgs(argAny(args, 2))...)
	cmd.Dir, _ = argMap(args, 3)["cwd"].(string)
	stdin, err := cmd.StdinPipe()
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
	tree, err := proc.StartTree(cmd)
	if err != nil {
		stdin.Close()
		st.drop(id)
		return desktopErr("ENOENT", err.Error())
	}
	st.started(dp, tree, stdin)
	go func() {
		err := tree.Wait()
		st.drop(id)
		code := desktopExit(cmd.ProcessState.ExitCode(), err)
		exit := map[string]any{"code": code, "signal": nil}
		if pty {
			exit = map[string]any{"exitCode": code}
		}
		st.emit(desktopEvent{ID: id, Event: "exit", Payload: exit})
	}()
	return desktopOK(map[string]any{"pid": cmd.Process.Pid})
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
	bin, flag := "/bin/sh", "-c"
	if runtime.GOOS == "windows" {
		bin, flag = "cmd.exe", "/C"
	}
	cmd := proc.CommandContext(context.Background(), bin, flag, line)
	cmd.Dir, _ = opts["cwd"].(string)
	stdout, stderr := &cappedOutput{most: desktopExecMost}, &cappedOutput{most: desktopExecMost}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	tree, err := proc.StartTree(cmd)
	if err != nil {
		return desktopErr("EIO", err.Error())
	}
	st.started(dp, tree, nil)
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
		return desktopOK(true)
	default:
		return desktopErr("EINVAL", "unknown pty method "+method)
	}
}
