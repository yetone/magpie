package plugin

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"
)

// Update all says how far it has gone, in plugins, while it runs: the
// page fills its banner's bottom edge with it (chen on Discord, nine
// plugins and only "Updating…" to go on). updatesAtOnce are begun at once,
// in the list's order, each of the rest when one is done and counted, and
// none runs once Update has returned.
func TestUpdateSaysHowFarItHasGone(t *testing.T) {
	offSandbox(t)
	writeList(t, `{"plugins":[{"spec":"p1"},{"spec":"p2"},{"spec":"p3"},{"spec":"p4"},{"spec":"p5"},{"spec":"p6"}]}`)
	began, goOn := make(chan string, 10), make(chan struct{})
	old := newestOf
	t.Cleanup(func() { newestOf = old })
	newestOf = func(_ context.Context, name string) string {
		done, total := UpdateProgress()
		began <- fmt.Sprintf("%s %d/%d", name, done, total)
		<-goOn
		return "" // npm not answering: each is installed again as its spec says
	}
	if done, total := UpdateProgress(); done != 0 || total != 0 {
		t.Fatalf("before Update: %d of %d, want 0 of 0", done, total)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	over := make(chan struct{})
	go func() {
		defer close(over)
		_ = Update(ctx) // what the fake bun installs is not what this is about
	}()
	next := func() string {
		select {
		case s := <-began:
			return s
		case <-ctx.Done():
			t.Fatal("no other plugin was begun")
			return ""
		}
	}
	first := []string{next(), next(), next(), next()}
	slices.Sort(first) // begun side by side
	if want := []string{"p1 0/6", "p2 0/6", "p3 0/6", "p4 0/6"}; !slices.Equal(first, want) {
		t.Errorf("progress as the first plugins began = %q, want %q", first, want)
	}
	select {
	case s := <-began:
		t.Errorf("begun beside the first %d: %s", updatesAtOnce, s)
	case <-time.After(300 * time.Millisecond):
	}
	for _, want := range []string{"p5 1/6", "p6 2/6"} {
		goOn <- struct{}{}
		if got := next(); got != want {
			t.Errorf("progress as the next plugin began = %q, want %q", got, want)
		}
	}
	close(goOn)
	<-over
	if done, total := UpdateProgress(); done != 0 || total != 0 {
		t.Fatalf("after Update: %d of %d, want 0 of 0", done, total)
	}
}
