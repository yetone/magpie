package artifact

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/artifact/linktest"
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

// A run that ends between the read of its thread and the look for it reads
// as it ended, not as lost (#11343); one sent again meanwhile, as at work.
// One nobody has any more is still told as failed.
func TestRunThatEndsWhileItIsRead(t *testing.T) {
	sandbox(t)
	site := linktest.New(t)
	a, link := invited(t, site)
	th, err := StartThread(a.ID, NewThread{Version: 1, Author: "viewer", Text: "make it bigger"})
	if err != nil {
		t.Fatal(err)
	}
	visitors := site.Say(link, "", "Ada", "Two, please")
	pull(a)

	here, started := RunHere, startedAt
	defer func() { RunHere, startedAt = here, started }()
	began := time.Now().Add(-time.Minute).Round(time.Millisecond)
	by := map[string]string{"this magpie's": me(), "another's": fmt.Sprintf("%d@%d", os.Getppid(), began.UnixMilli())}
	save := map[string]func(*Run) error{
		th.ID: func(r *Run) error {
			return changeThreads(a.ID, func(ts []Thread) ([]Thread, error) {
				ts[threadAt(ts, th.ID)].Run = r
				return ts, nil
			})
		},
		visitors: func(r *Run) error {
			return changeVisitorRun(a.ID, visitors, func(f *visitorsFile) { f.Runs[visitors] = &visitorRun{Run: *r} })
		},
	}
	now := time.Now().UTC().Round(0) // as it is read back
	working := Run{Agent: "claude", State: "working", At: now}
	again := Run{Agent: "claude", State: "working", At: now.Add(time.Second)}
	done := func(n int) Run { return Run{Agent: "claude", State: "done", At: now.Add(time.Minute), Version: n} }
	for name, c := range map[string]struct {
		// meanwhile is what is saved by the first look for the run, by the
		// second, …, each of which finds it gone
		meanwhile [][]Run
		// had is whether the looks after those find it
		had  bool
		want Run
	}{
		"it ends":                        {[][]Run{{done(2)}}, false, done(2)},
		"it ends and is sent again":      {[][]Run{{done(2), again}}, true, again},
		"sent again, it ends once more":  {[][]Run{{done(2), again}, {done(3)}}, false, done(3)},
		"it is lost":                     {nil, false, Run{Agent: "claude", State: "failed", Error: QuitEarly, At: now}},
		"it ends, and the next is lost":  {[][]Run{{done(2), again}}, false, Run{Agent: "claude", State: "failed", Error: QuitEarly, At: again.At}},
		"it waits, starts and then ends": {[][]Run{{again}, {done(2)}}, false, done(2)},
		"saved as it was, it is lost":    {[][]Run{{working}}, false, Run{Agent: "claude", State: "failed", Error: QuitEarly, At: now}},
	} {
		for whose, by := range by {
			for where, tid := range map[string]string{"in the viewer's thread": th.ID, "in a visitor's": visitors} {
				put := func(r Run) {
					if r.unended() {
						r.By = by
					}
					if err := save[tid](&r); err != nil {
						t.Fatal(err)
					}
				}
				looks, saving := 0, true
				had := func() bool {
					if saving { // which reads the file, and looks too
						return true
					}
					if looks++; looks > len(c.meanwhile) {
						return c.had
					}
					saving = true
					for _, r := range c.meanwhile[looks-1] {
						put(r)
					}
					saving = false
					return false
				}
				RunHere = func(string, string) bool { return had() }
				startedAt = func(int) (time.Time, error) {
					if had() {
						return began, nil
					}
					return time.Time{}, errors.New("no such process")
				}
				if err := errors.Join(SetRun(a.ID, th.ID, nil), SetVisitorRun(a.ID, visitors, nil)); err != nil {
					t.Fatal(err)
				}
				put(working)
				saving = false
				if got := threadListed(t, a, tid).Run; got == nil || *got != c.want {
					t.Errorf("%s, %s, %s: %+v, want %+v", name, whose, where, got, c.want)
				}
			}
		}
	}
}

// As does a turn another magpie ends just before it quits.
func TestTurnThatEndsWhileItIsRead(t *testing.T) {
	a, err := PublishPage(Publish{Page: []byte("<!doctype html><title>Board</title><p>x")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Delete(a.ID) })
	save := func(m SessionMessage) {
		m.ID, m.Role, m.At = "m", "assistant", time.Now().UTC()
		b, err := json.Marshal(map[string]any{"messages": []SessionMessage{m}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(sessionsPath(a.ID), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	was := startedAt
	defer func() { startedAt = was }()
	startedAt = func(int) (time.Time, error) {
		save(SessionMessage{Status: "done", Text: "It is bigger."})
		return time.Time{}, errors.New("no such process")
	}
	save(SessionMessage{Status: "streaming", Text: "It is", By: fmt.Sprintf("%d@1", os.Getppid())})
	ms, err := SessionMessages(a.ID, "")
	if err != nil || len(ms) != 1 || ms[0].Status != "done" || ms[0].Text != "It is bigger." {
		t.Errorf("%v, the turn is %+v, want done, all of it", err, ms)
	}
}
