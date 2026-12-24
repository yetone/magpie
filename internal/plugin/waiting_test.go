package plugin

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// A plugin whose registry sends nothing says whom it waits for, by its own
// name and as it was typed, once that has gone on a while; and then fails
// with the host and what to try, not Bun's words, which name neither
// (#11353). The version installed before stays.
func TestSilentInstallSaysWhom(t *testing.T) {
	forgetSilent(t)
	n := newStandNPM(t)
	n.has(t, "quiet", "1.0.0", nil)
	n.has(t, "quick", "1.0.0", nil)
	standSandbox(t, n, "4")
	old := waitTold
	t.Cleanup(func() { waitTold = old })
	waitTold = 700 * time.Millisecond
	host := strings.TrimPrefix(n.URL, "http://")
	said := logOf(t)
	ctx := ctxOf(t, 100*time.Second)

	n.silent("quiet")
	over := make(chan error, 1)
	go func() {
		_, err := Add(ctx, " npm:quiet ")
		over <- err
	}()
	n.waitAsked(t, ctx, "quiet")
	var got map[string]string
	for len(got) == 0 {
		select {
		case err := <-over:
			t.Fatalf("over before it said whom it waits for: %v", err)
		case <-time.After(20 * time.Millisecond):
		}
		got = WaitingFor()
	}
	for _, name := range []string{"quiet", "npm:quiet", "quiet@latest"} {
		if got[name] != host {
			t.Errorf("%q waits for %q, want %q (all: %v)", name, got[name], host, got)
		}
	}
	err := <-over
	var na *NoAnswerError
	if !errors.As(err, &na) || na.Host != host || !slices.Equal(na.Plugins, []string{"quiet"}) || na.Git {
		t.Fatalf("%v; want quiet not answered by %s", err, host)
	}
	if want := "quiet couldn't be downloaded: " + host + " didn't answer. Check the network or proxy, or set another npm registry (magpie plugin registry), then try again"; err.Error() != want {
		t.Errorf("says %q\nwant %q", err, want)
	}
	if l := said(); !strings.Contains(l, "Timeout downloading") {
		t.Errorf("Bun's own words aren't in the log: %s", l)
	}
	if w := WaitingFor(); len(w) != 0 {
		t.Errorf("still waiting once over: %v", w)
	}
	// one that comes before that is never said to wait
	waitTold = time.Hour
	go func() {
		_, err := Add(ctx, "npm:quick")
		over <- err
	}()
	for w := WaitingFor(); ; w = WaitingFor() {
		if len(w) != 0 {
			t.Fatalf("said to wait at once: %v", w)
		}
		select {
		case err := <-over:
			if err != nil {
				t.Fatal(err)
			}
			return
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// Update all says the plugins of one silent host together, any other's
// failure with its own name; and an Update of one says it too.
func TestUpdatesSayTheSilentHostOnce(t *testing.T) {
	storeSandbox(t)
	writeList(t, `{"plugins":[{"spec":"a"},{"spec":"b"},{"spec":"c"},{"spec":"git+http://git.test/o/d.git"}]}`)
	was := updateOne
	t.Cleanup(func() { updateOne = was })
	at := func(host string) error {
		return fmt.Errorf("install: %w", &silentAt{&bunRunError{out: "error: Timeout downloading package manifest a", err: errors.New("exit status 1")}, host})
	}
	updateOne = func(_ context.Context, spec string) error {
		switch spec {
		case "a", "c":
			return at("npm.test")
		case "b":
			return errors.New("no room")
		}
		return at("git.test")
	}
	err := Update(ctxOf(t, time.Minute))
	want := "a, c couldn't be downloaded: npm.test didn't answer. Check the network or proxy, or set another npm registry (magpie plugin registry), then try again\n" +
		"b: no room\n" +
		"git+http://git.test/o/d.git couldn't be downloaded: git.test didn't answer. Check the network or proxy, then try again"
	if err == nil || err.Error() != want {
		t.Errorf("%v\nwant %s", err, want)
	}
}
