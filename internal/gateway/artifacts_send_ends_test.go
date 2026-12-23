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
