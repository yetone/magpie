package bare

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// unkillable has every Ask's command start and then never be waited for,
// as a process in an uninterruptible wait in the kernel isn't ended by the
// kill its time running out sends (ps -A on a Mac with a stale NFS mount,
// mayne_wong on X), until the test ends. It counts the commands asked.
func unkillable(t *testing.T) *int {
	t.Helper()
	hang := make(chan struct{})
	n := new(int)
	old := askRun
	askRun = func(cmd *exec.Cmd) ([]byte, error) {
		asks.Lock()
		*n++
		asks.Unlock()
		<-hang
		return nil, nil
	}
	t.Cleanup(func() {
		askRun = old
		close(hang)
	})
	return n
}

// A tool whose time ran out and that doesn't end doesn't hold its caller,
// and the same question isn't asked of another while it hangs.
func TestAskReturnsPastAToolThatDoesntEnd(t *testing.T) {
	n := unkillable(t)
	for i := range 3 {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		done := make(chan error, 1)
		go func() {
			_, err := AskWith(ctx, exec.CommandContext, "ps", "-A", "-o", "pid=")
			done <- err
		}()
		select {
		case err := <-done:
			if err == nil {
				t.Fatalf("ask %d: a tool that never ended answered", i)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("ask %d hasn't returned in 20s past its 200ms", i)
		}
		cancel()
	}
	asks.Lock()
	defer asks.Unlock()
	if *n != 1 {
		t.Fatalf("the same question was asked %d times while the first hung", *n)
	}
}

// Once the stuck tool has ended, its question is asked again; another
// question was never held back by it.
func TestAskAgainOnceTheStuckOneEnds(t *testing.T) {
	hang := make(chan struct{})
	old := askRun
	askRun = func(cmd *exec.Cmd) ([]byte, error) {
		if cmd.Args[len(cmd.Args)-1] == "stuck" {
			<-hang
		}
		return []byte("ok"), nil
	}
	t.Cleanup(func() { askRun = old })
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	first := make(chan error, 1)
	go func() {
		_, err := AskWith(ctx, exec.CommandContext, "echo", "stuck")
		first <- err
	}()
	select {
	case err := <-first:
		if err == nil {
			t.Fatal("a tool that never ended answered")
		}
	case <-time.After(20 * time.Second):
		close(hang)
		t.Fatal("the stuck ask hasn't returned in 20s past its 100ms")
	}
	if out, err := AskWith(context.Background(), exec.CommandContext, "echo", "other"); err != nil || string(out) != "ok" {
		t.Fatalf("another question waited behind the stuck one: %q %v", out, err)
	}
	if _, err := AskWith(context.Background(), exec.CommandContext, "echo", "stuck"); err == nil || !strings.Contains(err.Error(), "hasn't ended") {
		t.Fatalf("asked again while the first hung: %v", err)
	}
	close(hang)
	for end := time.Now().Add(10 * time.Second); ; {
		out, err := AskWith(context.Background(), exec.CommandContext, "echo", "stuck")
		if err == nil && string(out) == "ok" {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("not asked again once the stuck one ended: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A real tool answers through Ask as through Output.
func TestAskRunsTheTool(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	out, err := AskWith(context.Background(), exec.CommandContext, sh, "-c", "echo hi")
	if err != nil || strings.TrimSpace(string(out)) != "hi" {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := AskWith(context.Background(), exec.CommandContext, sh, "-c", "exit 1"); err == nil {
		t.Fatal("a tool that failed didn't say so")
	}
}
