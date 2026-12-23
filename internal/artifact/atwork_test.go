package artifact

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// A run and a turn read as over once the magpie that has them is gone, and
// go on while it is there, this one or another.
func TestAtWorkOnlyWhileItsMagpieIs(t *testing.T) {
	a, err := PublishPage(Publish{Page: []byte("<!doctype html><title>Board</title><p>x")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Delete(a.ID) })
	th, err := StartThread(a.ID, NewThread{Version: 1, Author: "viewer", Text: "make it bigger"})
	if err != nil {
		t.Fatal(err)
	}

	exited := exec.Command(os.Args[0], "-test.run=^$")
	if err := exited.Run(); err != nil {
		t.Fatal(err)
	}
	began, err := proc.Started(os.Getppid())
	if errors.Is(err, proc.ErrNoStart) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Round(0) // as it is read back
	for _, c := range []struct {
		name, by string
		at       time.Time
		going    bool
	}{
		{"this one's", me(), now.Add(-3 * time.Hour), true},
		{"another's", fmt.Sprintf("%d@%d", os.Getppid(), began.UnixMilli()), now, true},
		{"one that quit", fmt.Sprintf("%d@%d", exited.Process.Pid, now.Add(-time.Minute).UnixMilli()), now, false},
		{"one that quit, its pid another process's now", fmt.Sprintf("%d@%d", os.Getppid(), began.Add(-time.Hour).UnixMilli()), now, false},
		{"one that quit, its pid this one's now", fmt.Sprintf("%d@%d", os.Getpid(), now.Add(-time.Hour).UnixMilli()), now, false},
		{"an older magpie's, under way", "", now.Add(-19 * time.Minute), true},
		{"an older magpie's, left when it quit", "", now.Add(-30 * time.Minute), false},
	} {
		for _, state := range []string{"working", "waiting"} {
			if err := changeThreads(a.ID, func(ts []Thread) ([]Thread, error) {
				ts[0].Run = &Run{Agent: "claude", State: state, At: c.at, By: c.by}
				return ts, nil
			}); err != nil {
				t.Fatal(err)
			}
			got, err := GetThread(a.ID, th.ID)
			if err != nil {
				t.Fatal(err)
			}
			want := Run{Agent: "claude", State: state, At: c.at}
			if !c.going {
				want.State, want.Error = "failed", QuitEarly
			}
			if got.Run == nil || *got.Run != want {
				t.Errorf("%s, %s: %+v, want %+v", c.name, state, got.Run, want)
			}
		}
		// as that magpie wrote it: a write here would say it is this one's
		b, err := json.Marshal(map[string]any{"messages": []SessionMessage{{ID: "m", Role: "assistant", Status: "streaming", At: c.at, By: c.by}}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(sessionsPath(a.ID), b, 0o600); err != nil {
			t.Fatal(err)
		}
		ms, err := SessionMessages(a.ID, "")
		if err != nil || len(ms) != 1 {
			t.Fatalf("%v, %d messages", err, len(ms))
		}
		want := "streaming"
		if !c.going {
			want = "stopped"
		}
		if ms[0].Status != want || ms[0].By != "" {
			t.Errorf("%s: the turn is %+v, want %s", c.name, ms[0], want)
		}
	}
}

// SetRun says whose the run is while it goes on, and no longer once it ends.
func TestSetRunSaysWhoseItIs(t *testing.T) {
	a, err := PublishPage(Publish{Page: []byte("<!doctype html><title>Board</title><p>x")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Delete(a.ID) })
	th, err := StartThread(a.ID, NewThread{Version: 1, Author: "viewer", Text: "make it bigger"})
	if err != nil {
		t.Fatal(err)
	}
	for state, by := range map[string]string{"waiting": me(), "working": me(), "done": "", "failed": ""} {
		if err := SetRun(a.ID, th.ID, &Run{Agent: "claude", State: state, At: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
		ts, err := readThreads(a.ID)
		if err != nil || ts[0].Run == nil || ts[0].Run.By != by {
			t.Errorf("%s: %v %+v, want by %q", state, err, ts[0].Run, by)
		}
	}
}
