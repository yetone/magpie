package gateway

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/artifact"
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
