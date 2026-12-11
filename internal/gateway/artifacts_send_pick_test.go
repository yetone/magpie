package gateway

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/sessions"
)

// The viewer picks which agent a comment goes to (shenggxhz on X: Pi
// rather than the page's own). The shell is told every agent that can
// take one here, the page's own first; a send names one and goes to it,
// in the publisher's folder; Try again goes where the failed run went;
// an agent that can't take it here is refused, with nothing posted; and
// a send naming none still goes to the page's own, and so does Try
// again once the thread's agent is gone from this computer.
func TestArtifactCommentGoesToThePickedAgent(t *testing.T) {
	h := artifacts(t)
	dir := t.TempDir()
	said, isErr := artifactsCall(t, h, artifactPublishTool, map[string]any{"html": "<!doctype html><title>Board</title><p>x"}, "User-Agent", "claude-cli/2.1.0 (external, cli)", MemoryCwdHeader, dir)
	if isErr {
		t.Fatalf("publish: %s", said)
	}
	id := publishedID(t, said)

	look, ses, run := sendLook, sendSessions, sendRun
	t.Cleanup(func() { sendLook, sendSessions, sendRun = look, ses, run })
	var piGone atomic.Bool
	sendLook = func(ag string) string {
		if ag == "claude" || ag == "pi" && !piGone.Load() || ag == "dsh" {
			return "/fake/" + ag
		}
		return ""
	}
	sendSessions = func() []sessions.Session { return nil }
	var mu sync.Mutex
	var ran []string
	var dirs []string
	piFails := true
	sendRun = func(_ context.Context, d, _ string, _ []string, name string, args ...string) ([]byte, []byte, error) {
		mu.Lock()
		defer mu.Unlock()
		ran = append(ran, strings.Join(append([]string{name}, args...), " "))
		dirs = append(dirs, d)
		switch name {
		case "/fake/pi":
			if piFails {
				piFails = false
				return nil, []byte("pi: model not found"), errors.New("exit status 1")
			}
			return []byte("Pi made it blue."), nil, nil
		case "/fake/claude":
			return []byte(`{"type":"result","result":"Claude made it blue.","is_error":false}`), nil, nil
		}
		return []byte("?"), nil, nil
	}
	// idle waits for the artifact's queue to be done with its last run,
	// which goes on a moment after the run says so; the test ends only
	// then, before its folder goes
	idle := func() {
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			sends.Lock()
			busy := sends.busy[id]
			sends.Unlock()
			if !busy {
				return
			}
		}
		t.Errorf("the send queue of %s is still at work", id)
	}
	t.Cleanup(idle)
	shell, _ := artifact.ShellToken(id)
	settled := func(tid string) artifact.Thread {
		t.Helper()
		var th artifact.Thread
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if th, _ = artifact.GetThread(id, tid); th.Run != nil && (th.Run.State == "done" || th.Run.State == "failed") {
				idle()
				return th
			}
		}
		t.Fatalf("thread %s never settled: %+v", tid, th.Run)
		return th
	}
	lastRun := func() (string, string) {
		mu.Lock()
		defer mu.Unlock()
		if len(ran) == 0 {
			return "", ""
		}
		return ran[len(ran)-1], dirs[len(dirs)-1]
	}

	// the list: the page's own agent, and every other that can take it here
	_, out := commentCall(h, id, map[string]any{"t": shell, "op": "list"})
	ag, _ := out["agent"].(map[string]any)
	if ag["id"] != "claude" || ag["can"] != "available" {
		t.Fatalf("the agent: %v", ag)
	}
	var listed []string
	agents, _ := ag["agents"].([]any)
	for _, o := range agents {
		m := o.(map[string]any)
		listed = append(listed, m["id"].(string)+"="+m["name"].(string))
	}
	if strings.Join(listed, ",") != "claude=Claude Code,pi=Pi,dsh=DeepSeek Harness" {
		t.Fatalf("the agents offered: %v", listed)
	}

	// sent to Pi: Pi runs, in the publisher's folder, and its run is Pi's
	code, out := commentCall(h, id, map[string]any{"t": shell, "op": "create", "text": "Make it blue", "send": true, "agent": "pi"})
	tid, _ := out["threadId"].(string)
	if code != 200 || tid == "" {
		t.Fatalf("create and send to Pi: %d %v", code, out)
	}
	th := settled(tid)
	if r, d := lastRun(); r != "/fake/pi -p" || d != dir {
		t.Fatalf("ran %q in %s, want Pi in %s", r, d, dir)
	}
	if th.Run.Agent != "pi" || th.Run.State != "failed" {
		t.Fatalf("the run: %+v", th.Run)
	}

	// Try again, naming no agent: Pi again, not the page's own
	if _, out := commentCall(h, id, map[string]any{"t": shell, "op": "send", "thread": tid}); errCode(out) != "" {
		t.Fatalf("try again: %v", out)
	}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if th, _ = artifact.GetThread(id, tid); th.Run != nil && th.Run.State == "done" {
			break
		}
	}
	idle()
	if r, _ := lastRun(); r != "/fake/pi -p" || th.Run == nil || th.Run.Agent != "pi" || th.Run.State != "done" {
		t.Fatalf("try again ran %q: %+v", r, th.Run)
	}
	if last := th.Comments[len(th.Comments)-1]; last.Agent != "pi" || last.Text != "Pi made it blue." {
		t.Fatalf("the answer: %+v", last)
	}

	// a reply naming no agent goes on with the thread's
	n := len(th.Comments)
	if _, out := commentCall(h, id, map[string]any{"t": shell, "op": "reply", "thread": tid, "text": "And bolder", "send": true}); errCode(out) != "" {
		t.Fatalf("reply: %v", out)
	}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if th, _ = artifact.GetThread(id, tid); len(th.Comments) == n+2 && th.Run != nil && th.Run.State == "done" {
			break
		}
	}
	idle()
	if r, _ := lastRun(); r != "/fake/pi -p" || len(th.Comments) != n+2 || th.Comments[n+1].Agent != "pi" {
		t.Fatalf("the reply ran %q: %+v", r, th)
	}

	// an agent not installed here, or none magpie knows: refused, nothing posted
	before, _ := artifact.Threads(id)
	for _, bad := range []string{"codex", "cursor"} {
		code, out := commentCall(h, id, map[string]any{"t": shell, "op": "create", "text": "Make it red", "send": true, "agent": bad})
		if code != 400 || errCode(out) != "claude_unavailable" {
			t.Fatalf("sent to %s: %d %v", bad, code, out)
		}
		if _, out := commentCall(h, id, map[string]any{"t": shell, "op": "reply", "thread": tid, "text": "Make it red", "send": true, "agent": bad}); errCode(out) != "claude_unavailable" {
			t.Fatalf("a reply sent to %s: %v", bad, out)
		}
	}
	if after, _ := artifact.Threads(id); len(after) != len(before) || len(after[0].Comments) != n+2 {
		t.Fatalf("a refused send posted: %d threads, then %d", len(before), len(after))
	}

	// naming none, a new thread goes to the page's own agent
	_, out = commentCall(h, id, map[string]any{"t": shell, "op": "create", "text": "Make it green", "send": true})
	tid2, _ := out["threadId"].(string)
	th = settled(tid2)
	if r, _ := lastRun(); !strings.HasPrefix(r, "/fake/claude -p ") || th.Run.Agent != "claude" {
		t.Fatalf("ran %q: %+v", r, th.Run)
	}

	// Pi uninstalled since: Try again on its thread goes to the page's own
	piGone.Store(true)
	if _, out := commentCall(h, id, map[string]any{"t": shell, "op": "send", "thread": tid}); errCode(out) != "" {
		t.Fatalf("try again with Pi gone: %v", out)
	}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if th, _ = artifact.GetThread(id, tid); th.Run != nil && th.Run.Agent == "claude" && th.Run.State == "done" {
			break
		}
	}
	idle()
	if r, _ := lastRun(); !strings.HasPrefix(r, "/fake/claude -p ") || th.Run == nil || th.Run.Agent != "claude" {
		t.Fatalf("try again with Pi gone ran %q: %+v", r, th.Run)
	}
}
