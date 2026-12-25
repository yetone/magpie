package gateway

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/sessions"
)

// sentThread is a page of h's with a thread on it, sent to claude; claude's
// command is run. It returns once the thread's agent is at work.
func sentThread(t *testing.T, h http.Handler, run func(ctx context.Context) ([]byte, []byte, error)) (a *artifact.Artifact, shell, tid string) {
	t.Helper()
	keepSends(t)
	sendLook = func(ag string) string {
		if ag == "claude" {
			return "/fake/claude"
		}
		return ""
	}
	sendSessions = func() []sessions.Session { return nil }
	began := make(chan struct{}, 8)
	sendRun = func(ctx context.Context, _, _ string, _ []string, _ string, _ ...string) ([]byte, []byte, error) {
		began <- struct{}{}
		return run(ctx)
	}
	id := publishFor(t, h, nil)
	a, err := artifact.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	shell, err = artifact.ShellToken(id)
	if err != nil {
		t.Fatal(err)
	}
	code, out := commentCall(h, id, map[string]any{"t": shell, "op": "create", "text": "Make the title bigger", "send": true, "agent": "claude"})
	tid, _ = out["threadId"].(string)
	if code != http.StatusOK || tid == "" {
		t.Fatalf("create and send: %d %v", code, out)
	}
	select {
	case <-began:
	case <-time.After(30 * time.Second):
		t.Fatal("its agent never started")
	}
	return a, shell, tid
}

// runOf waits until thread tid's run satisfies ok, and returns it.
func runOf(t *testing.T, id, tid string, ok func(*artifact.Run) bool) *artifact.Run {
	t.Helper()
	var th artifact.Thread
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		var err error
		if th, err = artifact.GetThread(id, tid); err == nil && ok(th.Run) {
			return th.Run
		}
	}
	t.Fatalf("the thread's run is still %+v", th.Run)
	return nil
}

func untilStopped(ctx context.Context) ([]byte, []byte, error) {
	<-ctx.Done()
	return nil, nil, ctx.Err()
}

func madeBigger(context.Context) ([]byte, []byte, error) {
	return []byte(`{"type":"result","result":"Made it bigger.","is_error":false}`), nil, nil
}

// A magpie that quits ends the agents at work on its pages, and the thread
// says so by the time it is gone, with a way to send it again.
func TestQuitEndsArtifactRuns(t *testing.T) {
	h := artifacts(t)
	ended := make(chan struct{})
	a, _, tid := sentThread(t, h, func(ctx context.Context) ([]byte, []byte, error) {
		defer close(ended)
		return untilStopped(ctx)
	})
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:0")
	stop, done := listening(t, New())
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	default:
		t.Error("its agent is still at work")
	}
	th, err := artifact.GetThread(a.ID, tid)
	if err != nil {
		t.Fatal(err)
	}
	if th.Run == nil || th.Run.State != "failed" || th.Run.Error != artifact.QuitEarly {
		t.Errorf("the thread's run is %+v, want failed", th.Run)
	}
}

// An agent that was through as its magpie quit, with only its answer left to
// save, didn't fail: the thread has its answer.
func TestQuitKeepsAnAnsweredArtifactRun(t *testing.T) {
	h := artifacts(t)
	a, _, tid := sentThread(t, h, func(ctx context.Context) ([]byte, []byte, error) {
		<-ctx.Done()
		return madeBigger(ctx)
	})
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:0")
	stop, done := listening(t, New())
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	th, err := artifact.GetThread(a.ID, tid)
	if err != nil {
		t.Fatal(err)
	}
	if th.Run == nil || th.Run.State != "done" || len(th.Comments) != 2 {
		t.Errorf("the thread's run is %+v, with %d comments, want done, with its answer", th.Run, len(th.Comments))
	}
}

// One that hands the gateway over lets them finish, as it does the requests
// under way.
func TestHandoverLetsArtifactRunsFinish(t *testing.T) {
	h := artifacts(t)
	release := make(chan struct{})
	a, _, tid := sentThread(t, h, func(ctx context.Context) ([]byte, []byte, error) {
		select {
		case <-release:
			return madeBigger(ctx)
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	})
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:0")
	was := Handover
	Handover = true
	t.Cleanup(func() { Handover = was })
	stop, done := listening(t, New())
	stop()
	select {
	case err := <-done:
		t.Fatalf("it ended with its agent at work: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	th, err := artifact.GetThread(a.ID, tid)
	if err != nil {
		t.Fatal(err)
	}
	if th.Run == nil || th.Run.State != "done" || len(th.Comments) != 2 {
		t.Errorf("the thread's run is %+v, with %d comments, want done, with its answer", th.Run, len(th.Comments))
	}
}

// lookOften has a run see soon that what it is for is gone.
func lookOften(t *testing.T) {
	was := goneLook
	goneLook = 5 * time.Millisecond
	t.Cleanup(func() { endPageWork(t); goneLook = was })
}

// Deleting a page, or the thread, ends the agent at work on it, whatever
// deleted it; what else is written in the page's threads doesn't, and the
// agent at work on another page goes on.
func TestDeletedEndsArtifactRuns(t *testing.T) {
	for name, del := range map[string]func(t *testing.T, h http.Handler, a *artifact.Artifact, tid string){
		"the page, by an agent's tool": func(t *testing.T, h http.Handler, a *artifact.Artifact, _ string) {
			if said, isErr := artifactsCall(t, h, "delete_artifact", map[string]any{"id": a.ID}); isErr {
				t.Fatal(said)
			}
		},
		"the page, by another magpie": func(t *testing.T, _ http.Handler, a *artifact.Artifact, _ string) {
			if err := artifact.Delete(a.ID); err != nil {
				t.Fatal(err)
			}
		},
		"the thread, by an agent's tool": func(t *testing.T, h http.Handler, a *artifact.Artifact, tid string) {
			if said, isErr := artifactsCall(t, h, "artifact_comments", map[string]any{"id": a.ID, "action": "delete", "thread_id": tid}); isErr {
				t.Fatal(said)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := artifacts(t)
			lookOften(t)
			release := make(chan struct{})
			b, _, btid := sentThread(t, h, func(ctx context.Context) ([]byte, []byte, error) {
				select {
				case <-release:
					return madeBigger(ctx)
				case <-ctx.Done():
					return nil, nil, ctx.Err()
				}
			})
			ended := make(chan struct{})
			a, _, tid := sentThread(t, h, func(ctx context.Context) ([]byte, []byte, error) {
				defer close(ended)
				return untilStopped(ctx)
			})
			if _, err := artifact.Reply(a.ID, tid, "viewer", "", "and blue", false); err != nil {
				t.Fatal(err)
			}
			other, err := artifact.StartThread(a.ID, artifact.NewThread{Version: 1, Author: "viewer", Text: "x"})
			if err != nil {
				t.Fatal(err)
			}
			if err := artifact.DeleteThread(a.ID, other.ID); err != nil {
				t.Fatal(err)
			}
			select {
			case <-ended:
				t.Fatal("its agent was stopped with its thread still there")
			case <-time.After(20 * goneLook):
			}
			del(t, h, a, tid)
			select {
			case <-ended:
			case <-time.After(30 * time.Second):
				t.Fatal("its agent is still at work")
			}
			time.Sleep(20 * goneLook)
			close(release)
			run := runOf(t, b.ID, btid, func(r *artifact.Run) bool { return r == nil || r.State != "working" })
			if run == nil || run.State != "done" {
				t.Errorf("another page's run is %+v, want done", run)
			}
		})
	}
}

// As does a session's turn with its page.
func TestDeletedPageEndsItsSessionTurn(t *testing.T) {
	lookOften(t)
	id, post, up := sessionPage(t)
	if code, out := post(map[string]any{"op": "send", "thread": "main", "text": "Hi"}); code != http.StatusOK {
		t.Fatalf("send: %d %v", code, out)
	}
	out := func() int {
		up.Lock()
		defer up.Unlock()
		return up.out
	}
	soon(t, "the model's turn", func() bool { return out() == 1 })
	if err := artifact.Delete(id); err != nil {
		t.Fatal(err)
	}
	soon(t, "the turn's end", func() bool { return out() == 0 })
}

// fakeRun is a run of a fake agent: what it was asked, where to put its
// answer ("" fails it), and its end.
type fakeRun struct {
	prompt string
	answer chan string
	ended  <-chan struct{}
}

// fakeAgent is a page of h's, its shell token, and the runs of the fake
// claude its comments go to, each handed over as it starts.
func fakeAgent(t *testing.T, h http.Handler) (id, shell string, next func() fakeRun) {
	t.Helper()
	keepSends(t)
	sendLook = func(ag string) string {
		if ag == "claude" {
			return "/fake/claude"
		}
		return ""
	}
	sendSessions = func() []sessions.Session { return nil }
	runs := make(chan fakeRun)
	sendRun = func(ctx context.Context, _, stdin string, _ []string, _ string, _ ...string) ([]byte, []byte, error) {
		r := fakeRun{stdin, make(chan string), ctx.Done()}
		select {
		case runs <- r:
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
		select {
		case said := <-r.answer:
			if said == "" {
				return nil, nil, errors.New("it fell over")
			}
			out, _ := json.Marshal(map[string]any{"type": "result", "result": said, "is_error": false})
			return out, nil, nil
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	}
	id = publishFor(t, h, nil)
	shell, err := artifact.ShellToken(id)
	if err != nil {
		t.Fatal(err)
	}
	return id, shell, func() fakeRun {
		t.Helper()
		select {
		case r := <-runs:
			return r
		case <-time.After(30 * time.Second):
			t.Fatal("the agent wasn't started")
			return fakeRun{}
		}
	}
}

// said does op on page id, as its viewer does.
func said(t *testing.T, h http.Handler, id, shell string, call map[string]any) (thread, comment string) {
	t.Helper()
	call["t"] = shell
	code, out := commentCall(h, id, call)
	if code != http.StatusOK {
		t.Fatalf("%v: %d %v", call["op"], code, out)
	}
	thread, _ = out["threadId"].(string)
	comment, _ = out["commentId"].(string)
	return thread, comment
}

func isDone(r *artifact.Run) bool { return r != nil && r.State == "done" }

// A comment deleted while a page's agent is at work, that one's or one that
// waits, leaves every other to be done.
func TestDeletedCommentLeavesTheOthersToBeDone(t *testing.T) {
	texts := []string{"First", "Second", "Third"}
	for name, c := range map[string]struct {
		gone int
		del  func(t *testing.T, h http.Handler, id, shell, tid string)
	}{
		"the one at work on, in the viewer": {0, func(t *testing.T, h http.Handler, id, shell, tid string) {
			said(t, h, id, shell, map[string]any{"op": "delete", "thread": tid})
		}},
		"the one at work on, by a tool": {0, func(t *testing.T, h http.Handler, id, _, tid string) {
			if said, isErr := artifactsCall(t, h, "artifact_comments", map[string]any{"id": id, "action": "delete", "thread_id": tid}); isErr {
				t.Fatal(said)
			}
		}},
		"one that waits, in the viewer": {1, func(t *testing.T, h http.Handler, id, shell, tid string) {
			said(t, h, id, shell, map[string]any{"op": "delete", "thread": tid})
		}},
		"one that waits, by a tool": {1, func(t *testing.T, h http.Handler, id, _, tid string) {
			if said, isErr := artifactsCall(t, h, "artifact_comments", map[string]any{"id": id, "action": "delete", "thread_id": tid}); isErr {
				t.Fatal(said)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			h := artifacts(t)
			lookOften(t)
			id, shell, next := fakeAgent(t, h)
			var tids []string
			for _, text := range texts {
				tid, _ := said(t, h, id, shell, map[string]any{"op": "create", "text": text, "send": true})
				tids = append(tids, tid)
			}
			first := next()
			c.del(t, h, id, shell, tids[c.gone])
			if c.gone == 0 {
				select {
				case <-first.ended:
				case <-time.After(30 * time.Second):
					t.Fatal("the agent goes on with the deleted comment")
				}
			}
			for i, text := range texts {
				if i == c.gone {
					continue
				}
				r := first
				if i > 0 {
					r = next()
				}
				if !strings.Contains(r.prompt, "\n"+text+"\n") {
					t.Fatalf("asked %q, want %s", r.prompt, text)
				}
				r.answer <- "Did " + text
				runOf(t, id, tids[i], isDone)
			}
			sendsIdle(t)
			ts, err := artifact.Threads(id)
			if err != nil || len(ts) != 2 {
				t.Fatalf("%d threads, %v", len(ts), err)
			}
			for _, th := range ts {
				if !isDone(th.Run) || len(th.Comments) != 2 {
					t.Errorf("%q: %+v, %d comments, want done, with its answer", th.Comments[0].Text, th.Run, len(th.Comments))
				}
			}
		})
	}
}

// What is sent in a thread while its agent is at work was posted, marked as
// sent and never done: the agent had read the thread before. It goes next,
// and all of it at once.
func TestReplyWhileItsAgentIsAtWork(t *testing.T) {
	h := artifacts(t)
	id, shell, next := fakeAgent(t, h)
	tid, _ := said(t, h, id, shell, map[string]any{"op": "create", "text": "Bigger title", "send": true})
	other, _ := said(t, h, id, shell, map[string]any{"op": "create", "text": "Another place", "send": true})
	r := next()
	for _, text := range []string{"Blue too", "And centred"} {
		said(t, h, id, shell, map[string]any{"op": "reply", "thread": tid, "text": text, "send": true})
	}
	if run := runOf(t, id, tid, func(r *artifact.Run) bool { return r != nil }); run.State != "working" {
		t.Errorf("the thread's run is %+v, want working", run)
	}
	r.answer <- "It is bigger."
	r = next()
	sofar, latest, ok := strings.Cut(r.prompt, "The latest comments, 2 of them, each to be done:")
	if !ok || !strings.Contains(sofar, "- Person: Bigger title\n- You: It is bigger.\n") ||
		!strings.Contains(latest, "Comment 1:\nBlue too\n") || !strings.Contains(latest, "Comment 2:\nAnd centred\n") || strings.Contains(latest, "Bigger title") {
		t.Fatalf("asked %q", r.prompt)
	}
	r.answer <- "Blue, and centred."
	if r = next(); !strings.Contains(r.prompt, "\nAnother place\n") {
		t.Fatalf("asked %q", r.prompt)
	}
	r.answer <- "Done there."
	sendsIdle(t)
	for want, tid := range map[int]string{5: tid, 2: other} {
		if th, err := artifact.GetThread(id, tid); err != nil || !isDone(th.Run) || len(th.Comments) != want {
			t.Errorf("%v %+v, with %d comments, want done, with %d", err, th.Run, len(th.Comments), want)
		}
	}
	// the thread goes on as before: only what is new is asked
	said(t, h, id, shell, map[string]any{"op": "reply", "thread": tid, "text": "Thanks, green now", "send": true})
	if r = next(); !strings.Contains(r.prompt, "The latest comment:\n\nThanks, green now\n") || strings.Contains(r.prompt, "Comment 1:") {
		t.Errorf("asked %q", r.prompt)
	}
	r.answer <- "Green."
	sendsIdle(t)
}

// Sending a thread twice does it once.
func TestSentTwiceRunsOnce(t *testing.T) {
	h := artifacts(t)
	id, shell, next := fakeAgent(t, h)
	tid, _ := said(t, h, id, shell, map[string]any{"op": "create", "text": "Bigger title", "send": true})
	r := next()
	said(t, h, id, shell, map[string]any{"op": "send", "thread": tid})
	r.answer <- "" // it fails
	sendsIdle(t)
	if run := runOf(t, id, tid, func(*artifact.Run) bool { return true }); run == nil || run.State != "failed" {
		t.Errorf("the thread's run is %+v, want failed, once", run)
	}
}

// Stop stops what was sent meanwhile too.
func TestStopStopsWhatWasSentMeanwhile(t *testing.T) {
	h := artifacts(t)
	id, shell, next := fakeAgent(t, h)
	tid, _ := said(t, h, id, shell, map[string]any{"op": "create", "text": "Bigger title", "send": true})
	r := next()
	said(t, h, id, shell, map[string]any{"op": "reply", "thread": tid, "text": "Blue too", "send": true})
	said(t, h, id, shell, map[string]any{"op": "stop", "thread": tid})
	select {
	case <-r.ended:
	case <-time.After(30 * time.Second):
		t.Fatal("its agent is still at work")
	}
	sendsIdle(t)
	if th, err := artifact.GetThread(id, tid); err != nil || th.Run != nil || len(th.Comments) != 2 {
		t.Errorf("%v %+v, %d comments, want no run", err, th.Run, len(th.Comments))
	}
}

// Of a thread's comments a run is doing, one deleted leaves the run to do
// the others; the last of them deleted ends it.
func TestDeletedReplyEndsOnlyItsOwnRun(t *testing.T) {
	h := artifacts(t)
	lookOften(t)
	id, shell, next := fakeAgent(t, h)
	tid, first := said(t, h, id, shell, map[string]any{"op": "create", "text": "Bigger title", "send": true})
	next().answer <- "" // it fails, so both are to do
	runOf(t, id, tid, func(r *artifact.Run) bool { return r != nil && r.State == "failed" })
	_, second := said(t, h, id, shell, map[string]any{"op": "reply", "thread": tid, "text": "Blue too", "send": true})
	r := next()
	if !strings.Contains(r.prompt, "Comment 1:\nBigger title\n") || !strings.Contains(r.prompt, "Comment 2:\nBlue too\n") {
		t.Fatalf("asked %q", r.prompt)
	}
	said(t, h, id, shell, map[string]any{"op": "delete", "thread": tid, "comment": first})
	select {
	case <-r.ended:
		t.Fatal("its agent was stopped with a comment left to do")
	case <-time.After(20 * goneLook):
	}
	r.answer <- "Blue."
	runOf(t, id, tid, isDone)
	_, third := said(t, h, id, shell, map[string]any{"op": "reply", "thread": tid, "text": "No, red", "send": true})
	r = next()
	said(t, h, id, shell, map[string]any{"op": "delete", "thread": tid, "comment": third})
	select {
	case <-r.ended:
	case <-time.After(30 * time.Second):
		t.Fatal("its agent goes on with the deleted comment")
	}
	sendsIdle(t)
	th, err := artifact.GetThread(id, tid)
	if err != nil || th.Run != nil || len(th.Comments) != 2 || th.Comments[0].ID != second {
		t.Errorf("%v %+v, %d comments, want no run, and what was done before", err, th.Run, len(th.Comments))
	}
}

// A thread whose run can't start, or whose end couldn't be written, reads as
// failed and can be sent again; it isn't at work for good.
func TestLostRunCanBeSentAgain(t *testing.T) {
	h := artifacts(t)
	id, shell, next := fakeAgent(t, h)
	one, _ := said(t, h, id, shell, map[string]any{"op": "create", "text": "First", "send": true})
	two, _ := said(t, h, id, shell, map[string]any{"op": "create", "text": "Second", "send": true})
	r := next()
	meta := filepath.Join(artifact.Dir(), id, "meta.json")
	whole, err := os.ReadFile(meta)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(meta, whole[:len(whole)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	r.answer <- "Done."
	sendsIdle(t)
	if err := os.WriteFile(meta, whole, 0o600); err != nil {
		t.Fatal(err)
	}
	if run := runOf(t, id, two, func(*artifact.Run) bool { return true }); run == nil || run.State != "failed" || run.Error == "" {
		t.Errorf("the waiting thread's run is %+v, want failed", run)
	}
	// a run nobody has, as one whose end couldn't be saved leaves
	if err := artifact.SetRun(id, one, &artifact.Run{Agent: "claude", State: "working", At: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if run := runOf(t, id, one, func(*artifact.Run) bool { return true }); run == nil || run.State != "failed" || run.Error != artifact.QuitEarly {
		t.Errorf("a run nobody has is %+v, want failed", run)
	}
	for _, tid := range []string{one, two} {
		said(t, h, id, shell, map[string]any{"op": "send", "thread": tid})
		next().answer <- "Done now."
		runOf(t, id, tid, isDone)
	}
}

// A run whose end can't be saved, on a full disk, reads as failed at once,
// and the page's viewers are told to look.
func TestRunWhoseEndCannotBeSaved(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a folder that can't be written to takes a mode, and not being root")
	}
	h := artifacts(t)
	id, shell, next := fakeAgent(t, h)
	tid, _ := said(t, h, id, shell, map[string]any{"op": "create", "text": "Bigger title", "send": true})
	r := next()
	folder := filepath.Join(artifact.Dir(), id)
	if err := os.Chmod(folder, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(folder, 0o700) })
	changes, stop := artifact.Watch(id)
	defer stop()
	r.answer <- "It is bigger."
	select {
	case c := <-changes:
		if !c.Comments {
			t.Errorf("told %+v, want the comments", c)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the page's viewers weren't told")
	}
	if th, err := artifact.GetThread(id, tid); err != nil || th.Run == nil || th.Run.State != "failed" {
		t.Errorf("%v, the thread's run is %+v, want failed", err, th.Run)
	}
	if err := os.Chmod(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	said(t, h, id, shell, map[string]any{"op": "send", "thread": tid})
	next().answer <- "Done now."
	runOf(t, id, tid, isDone)
	sendsIdle(t)
}

// A thread read just as its run ends reads as it ended, to its viewer and to
// an agent, not as one whose magpie quit (#11343).
func TestRunReadAsItEnds(t *testing.T) {
	var look atomic.Pointer[func()]
	here, every := artifact.RunHere, goneLook
	t.Cleanup(func() { artifact.RunHere, goneLook = here, every })
	artifact.RunHere = func(id, tid string) bool {
		if f := look.Swap(nil); f != nil {
			(*f)()
		}
		return here(id, tid)
	}
	goneLook = time.Hour // only what is read below looks for the run
	h := artifacts(t)
	id, shell, next := fakeAgent(t, h)
	for who, read := range map[string]func() []byte{
		"its viewer": func() []byte {
			code, out := commentCall(h, id, map[string]any{"t": shell, "op": "list"})
			if code != http.StatusOK {
				t.Fatalf("list: %d %v", code, out)
			}
			b, _ := json.Marshal(out)
			return b
		},
		"an agent": func() []byte {
			said, isErr := artifactsCall(t, h, artifactCommentsTool, map[string]any{"id": id, "action": "read"})
			if isErr {
				t.Fatal(said)
			}
			return []byte(said)
		},
	} {
		tid, _ := said(t, h, id, shell, map[string]any{"op": "create", "text": "Bigger title", "send": true})
		r := next()
		ends := func() {
			r.answer <- "It is bigger."
			sendsIdle(t)
		}
		look.Store(&ends)
		var got struct {
			Threads []struct {
				ID  string
				Run *artifact.Run
			}
		}
		if err := json.Unmarshal(read(), &got); err != nil {
			t.Fatal(err)
		}
		if look.Load() != nil {
			t.Fatalf("%s: nothing looked for the run", who)
		}
		found := false
		for _, th := range got.Threads {
			if th.ID == tid {
				if found = true; !isDone(th.Run) {
					t.Errorf("%s reads %+v, want done", who, th.Run)
				}
			}
		}
		if !found {
			t.Errorf("%s: the thread isn't there: %+v", who, got.Threads)
		}
		said(t, h, id, shell, map[string]any{"op": "delete", "thread": tid})
	}
}

// A waiting thread that is stopped waits until its file says it doesn't: it
// is off the queue before, and read as failed meanwhile.
func TestStoppedWhileItWaits(t *testing.T) {
	h := artifacts(t)
	id, shell, next := fakeAgent(t, h)
	said(t, h, id, shell, map[string]any{"op": "create", "text": "First", "send": true})
	r := next()
	tid, _ := said(t, h, id, shell, map[string]any{"op": "create", "text": "Second", "send": true})
	unlock, held := filelock.Lock(filepath.Join(artifact.Dir(), ".lock"), filelock.Wait)
	if !held {
		t.Fatal("the store's lock is taken")
	}
	stopped := make(chan int, 1)
	go func() {
		code, _ := commentCall(h, id, map[string]any{"t": shell, "op": "stop", "thread": tid})
		stopped <- code
	}()
	soon(t, "the thread off the queue", func() bool {
		sends.Lock()
		defer sends.Unlock()
		return len(sends.queue[id]) == 0
	})
	th, err := artifact.GetThread(id, tid)
	unlock()
	if err != nil || th.Run != nil && th.Run.State != "waiting" {
		t.Errorf("%v, as it is stopped its run is %+v, want waiting", err, th.Run)
	}
	if code := <-stopped; code != http.StatusOK {
		t.Errorf("stop: %d", code)
	}
	if th, err := artifact.GetThread(id, tid); err != nil || th.Run != nil {
		t.Errorf("%v, stopped, its run is %+v, want none", err, th.Run)
	}
	sends.Lock()
	n := len(sends.off)
	sends.Unlock()
	if n != 0 {
		t.Errorf("%d threads are still kept as stopping", n)
	}
	r.answer <- "Done."
	sendsIdle(t)
}

// A magpie that quits as a run gets its answer says that what was sent
// meanwhile wasn't done.
func TestQuitSaysWhatWasSentMeanwhile(t *testing.T) {
	h := artifacts(t)
	a, shell, tid := sentThread(t, h, func(ctx context.Context) ([]byte, []byte, error) {
		<-ctx.Done()
		return madeBigger(ctx)
	})
	said(t, h, a.ID, shell, map[string]any{"op": "reply", "thread": tid, "text": "Blue too", "send": true})
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:0")
	stop, done := listening(t, New())
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	th, err := artifact.GetThread(a.ID, tid)
	if err != nil {
		t.Fatal(err)
	}
	if th.Run == nil || th.Run.State != "failed" || th.Run.Error != artifact.QuitEarly || len(th.Comments) != 3 {
		t.Errorf("the thread's run is %+v, with %d comments, want failed, with its answer", th.Run, len(th.Comments))
	}
}

// An agent stopped halfway through writing the page leaves its last whole
// version, and nothing in the way of the next.
func TestStoppedHalfwayThroughWritingThePage(t *testing.T) {
	h := artifacts(t)
	srv := httptest.NewServer(h)
	defer srv.Close()
	id := publishFor(t, h, nil)
	before, err := os.ReadFile(filepath.Join(artifact.Dir(), id, "v1", artifact.Page))
	if err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(map[string]any{"id": id, "html": "<!doctype html><title>Board</title><h1>" + strings.Repeat("Bigger ", 40<<10) + "</h1>"})
	call := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + artifactPublishTool + `","arguments":` + string(args) + `,"_meta":{"magpie/roots":[]}}}`
	// publish sends the call, or its first half and then no more until the
	// agent ends
	publish := func(ctx context.Context, whole bool, halfway func()) error {
		c, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			return err
		}
		defer c.Close()
		fmt.Fprintf(c, "POST %s HTTP/1.1\r\nHost: %s\r\nContent-Type: application/json\r\nAccept: application/json, text/event-stream\r\nContent-Length: %d\r\n\r\n", ArtifactsMCPPath, srv.Listener.Addr(), len(call))
		if !whole {
			if _, err := io.WriteString(c, call[:len(call)/2]); err != nil {
				return err
			}
			halfway()
			<-ctx.Done()
			return ctx.Err()
		}
		if _, err := io.WriteString(c, call); err != nil {
			return err
		}
		res, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != http.StatusOK || strings.Contains(string(b), `"isError":true`) {
			return fmt.Errorf("%s %s %v", res.Status, b, err)
		}
		return nil
	}
	keepSends(t)
	sendLook = func(ag string) string { return "/fake/" + ag }
	sendSessions = func() []sessions.Session { return nil }
	halfway := make(chan struct{})
	sendRun = func(ctx context.Context, _, _ string, _ []string, _ string, _ ...string) ([]byte, []byte, error) {
		return nil, nil, publish(ctx, false, func() { close(halfway) })
	}
	shell, err := artifact.ShellToken(id)
	if err != nil {
		t.Fatal(err)
	}
	tid, _ := said(t, h, id, shell, map[string]any{"op": "create", "text": "Bigger title", "send": true})
	select {
	case <-halfway:
	case <-time.After(30 * time.Second):
		t.Fatal("the agent wrote nothing")
	}
	said(t, h, id, shell, map[string]any{"op": "stop", "thread": tid})
	if run := runOf(t, id, tid, func(r *artifact.Run) bool { return r == nil }); run != nil {
		t.Error(run)
	}
	sendsIdle(t)
	check := func(want int) {
		t.Helper()
		a, err := artifact.Get(id)
		if err != nil || a.Latest().N != want {
			t.Fatalf("%v, version %+v, want %d", err, a.Latest(), want)
		}
		des, err := os.ReadDir(filepath.Join(artifact.Dir(), id))
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, de := range des {
			if strings.HasPrefix(de.Name(), ".v") {
				t.Errorf("%s was left", de.Name())
			}
			if de.IsDir() && strings.HasPrefix(de.Name(), "v") {
				n++
			}
		}
		if n != want {
			t.Errorf("%d versions' folders, want %d", n, want)
		}
	}
	check(1)
	if now, err := os.ReadFile(filepath.Join(artifact.Dir(), id, "v1", artifact.Page)); err != nil || string(now) != string(before) {
		t.Errorf("version 1 changed: %v", err)
	}
	if w := pageGet(h, ArtifactPagePath+id+"/", "Sec-Fetch-Dest", "iframe"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "<h1 id=top>Plan</h1>") {
		t.Errorf("the page: %d %.300s", w.Code, w.Body)
	}
	// the very same call, whole, publishes the next
	if err := publish(context.Background(), true, nil); err != nil {
		t.Fatal(err)
	}
	check(2)
}
