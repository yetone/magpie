package skydive

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/skydive/turn"
)

// duo is a Client with a whole engine behind it, on a box and a wire of
// the test's, as the process would be: only the pipes between them.
type duo struct {
	*testing.T
	*Client
	box  *box
	wire *wire

	mu     sync.Mutex
	offers []string
	reply  Reply
	use    float64
	spawns int
	ended  int
}

func newDuo(t *testing.T) *duo {
	d := &duo{T: t, use: -1, reply: Reply{201, `{"transport":{"type":"webrtc","sdp":"v=0 answer"}}`, "one"},
		box: &box{desk: desk{}, grants: [3]Grant{Granted, Granted, NotAsked}}, wire: &wire{}}
	d.Client = &Client{
		every: 5 * time.Millisecond,
		Spawn: func() (Process, error) {
			or, ow := io.Pipe()
			nr, nw := io.Pipe()
			out := newNotes(nw)
			e := &Engine{Host: d.box, Tell: out.put, NewLink: func(on LinkEvents) (Link, error) {
				d.wire.on = on
				return d.wire, nil
			}}
			d.box.takes(e.Picture)
			done := make(chan struct{})
			go func() {
				defer close(done)
				e.Orders(or, nil)
				e.end("", nil)
				out.flush(time.Second)
				nw.Close()
				d.mu.Lock()
				defer d.mu.Unlock()
				d.ended++
			}()
			d.mu.Lock()
			d.spawns++
			d.mu.Unlock()
			return Process{In: ow, Out: nr, Wait: func() error { <-done; return nil }}, nil
		},
		Offer: func(_ context.Context, body string) Reply {
			d.mu.Lock()
			defer d.mu.Unlock()
			d.offers = append(d.offers, body)
			return d.reply
		},
		Used: func(_ context.Context, account string) (float64, bool) {
			d.mu.Lock()
			defer d.mu.Unlock()
			return d.use, account == "one" && d.use >= 0
		},
	}
	t.Cleanup(func() {
		d.Close()
		d.until("the engine's end", func() bool { d.mu.Lock(); defer d.mu.Unlock(); return d.ended == d.spawns })
	})
	return d
}

func (d *duo) until(what string, ok func() bool) {
	d.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			d.Fatalf("no %s: %+v", what, d.View())
		}
	}
}

func (d *duo) state(want, reason string) {
	d.Helper()
	d.until("state "+want+" "+reason, func() bool { v := d.View(); return v.State == want && v.Reason == reason })
}

func (d *duo) order(o Order) {
	d.Helper()
	if err := d.Do(o); err != nil {
		d.Fatal(err)
	}
}

func (d *duo) used(u float64) { d.mu.Lock(); defer d.mu.Unlock(); d.use = u }

// up starts a session and has the model's side say it is created.
func (d *duo) up() {
	d.Helper()
	d.order(Order{Do: "start", Config: &Config{Model: ModelDefault}})
	d.until("an offer", func() bool { d.mu.Lock(); defer d.mu.Unlock(); return len(d.offers) == 1 })
	d.until("the answer", d.wire.answered)
	d.wire.on.Message([]byte(`{"type":"session.created","session":{"id":"s"}}`))
	d.until("up", func() bool { s := d.View().State; return s == Ready || s == Working })
}

func TestClientSession(t *testing.T) {
	d := newDuo(t)
	if v := d.View(); v.State != Idle || v.Used != -1 || v.Live() {
		t.Fatalf("before anything: %+v", v)
	}
	d.order(Order{Do: "end"})
	if d.spawns != 0 {
		t.Fatal("an end with no session started the engine")
	}
	d.order(Order{Do: "status"})
	d.until("status", func() bool { return len(d.View().Displays) == 2 })
	if g := d.View().Grants; !slices.Equal(g, []Grant{Granted, Granted, NotAsked}) {
		t.Errorf("grants %v", g)
	}
	d.up()
	var o struct {
		Session struct{ Model string }
	}
	if json.Unmarshal([]byte(d.offers[0]), &o); o.Session.Model != ModelDefault {
		t.Errorf("offered %s", d.offers[0])
	}
	d.order(Order{Do: "start", Config: &Config{}}) // one at a time
	d.order(Order{Do: "text", Text: "open the notes"})
	d.until("the text", func() bool { return d.wire.texts() == "open the notes" })
	d.wire.on.Message([]byte(`{"type":"computer.label.updated","label":"Opening Notes"}`))
	d.until("the label", func() bool { return d.View().Label == "Opening Notes" })
	d.wire.on.Message([]byte(`{"type":"computer.safety.started","check_id":"k"}`))
	d.until("the check", func() bool { return d.View().Checking })
	d.wire.on.Message([]byte(`{"type":"computer.safety.finished","check_id":"k","outcome":"blocked","explanation":"Reason: It can't be undone."}`))
	d.until("its end", func() bool {
		v := d.View()
		return !v.Checking && v.Checked == "blocked" && v.CheckedS == "It can't be undone."
	})
	d.order(Order{Do: "end"})
	d.state(Ended, "")
	if len(d.offers) != 1 || d.spawns != 1 {
		t.Errorf("%d offers, %d processes", len(d.offers), d.spawns)
	}
	if v := d.View(); len(v.Displays) != 2 {
		t.Errorf("the displays are gone after a session: %+v", v)
	}
}

func TestClientRefused(t *testing.T) {
	d := newDuo(t)
	d.reply = Reply{Status: 403, Body: `{"error":{"message":"Skydive is off"}}`}
	d.order(Order{Do: "start", Config: &Config{}})
	d.state(Ended, "refused")
	if e := d.View().Error; e != "HTTP 403: Skydive is off" {
		t.Errorf("said %q", e)
	}
}

func TestClientWait(t *testing.T) {
	d := newDuo(t)
	d.order(Order{Do: "status"})
	v := d.Wait(t.Context(), 0)
	if v.Seq == 0 || len(v.Displays) != 2 {
		t.Fatalf("woke with %+v", v)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if again := d.Wait(ctx, v.Seq); again.Seq != v.Seq {
		t.Errorf("changed with nothing done: %+v", again)
	}
}

// What is shown beside the View changed: Wait answers though it is the same.
func TestClientTouch(t *testing.T) {
	d := newDuo(t)
	seen := d.View().Seq
	got := make(chan int64)
	go func() { got <- d.Wait(context.Background(), seen).Seq }()
	d.Touch()
	select {
	case n := <-got:
		if n == seen {
			t.Error("the same Seq")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Wait still waits")
	}
}

func TestClientReview(t *testing.T) {
	d := newDuo(t)
	d.up()
	d.wire.on.Message([]byte(`{"type":"computer.commands","batch_seq":1,"updates":[{"op":"ready","command_id":"c","command":{"type":"computer.confirm","ms":30000,"x":10,"y":10}}]}`))
	d.state(Reviewing, "")
	d.until("the time left", func() bool { ms := d.View().ReviewMS; return ms > 20000 && ms <= 30000 })
	d.order(Order{Do: "approve"})
	d.state(Working, "")
	if ms := d.View().ReviewMS; ms != 0 {
		t.Errorf("%v ms left of a review that is over", ms)
	}
}

// What the server says of the session is shown. That it couldn't read an
// event of ours isn't: the session goes on, and the user can't mend it.
func TestClientServerErrors(t *testing.T) {
	d := newDuo(t)
	d.up()
	d.wire.on.Message([]byte(`{"type":"error","error":{"code":"invalid_event","message":"Expected a valid computer-profile event."}}`))
	d.wire.on.Message([]byte(`{"type":"error","error":{"code":"limit_exceeded","message":"Too many desktop commands are awaiting results."}}`))
	d.wire.on.Message([]byte(`{"type":"error","error":{"code":"task_state_conflict","message":"Busy."}}`))
	d.until("the third", func() bool { return d.View().Trouble != "" })
	d.wire.on.Message([]byte(`{"type":"error","error":{"code":"unsupported_event","message":"Unsupported."}}`))
	d.wire.on.Message([]byte(`{"type":"computer.safety.started","check_id":"c"}`))
	d.until("the check", func() bool { return d.View().Checking })
	if v := d.View(); v.Trouble != "task_state_conflict" || v.TroubleS != "Busy." {
		t.Errorf("shows %q %q", v.Trouble, v.TroubleS)
	}
}

// At half of a window the session is paused once, and goes on when the
// user says so.
func TestClientUsagePause(t *testing.T) {
	d := newDuo(t)
	d.used(38)
	d.up()
	d.until("a reading", func() bool { return d.View().Used == 38 })
	if n := d.View().Notice; n != 0 {
		t.Errorf("a notice of %d%% that wasn't passed", n)
	}
	d.used(41)
	d.until("a notice", func() bool { return d.View().Notice == 40 })
	if s := d.View().State; s != Ready {
		t.Errorf("%s at 41%%", s)
	}
	d.order(Order{Do: "text", Text: "tidy the desktop"})
	d.used(50)
	d.state(Paused, "usage")
	d.order(Order{Do: "resume"})
	d.state(Working, "")
	d.until("a word to the model", func() bool { return d.wire.texts() == "tidy the desktop|Go on." })
	d.used(63)
	d.until("a notice", func() bool { return d.View().Notice == 60 })
	time.Sleep(30 * time.Millisecond) // several readings
	if v := d.View(); v.State != Working {
		t.Errorf("paused again: %+v", v)
	}
}

// An account past half already is asked about before the session's first
// words are sent.
func TestClientPausedWhileConnecting(t *testing.T) {
	d := newDuo(t)
	d.order(Order{Do: "start", Config: &Config{}})
	d.order(Order{Do: "text", Text: "tidy the desktop"})
	d.used(70) // now: words said once the pause shows are to go on
	d.state(Paused, "usage")
	d.until("the answer", d.wire.answered)
	d.wire.on.Message([]byte(`{"type":"session.created","session":{"id":"s"}}`))
	time.Sleep(20 * time.Millisecond)
	if s := d.wire.texts(); s != "" || d.View().State != Paused {
		t.Fatalf("sent %q, %+v", s, d.View())
	}
	d.order(Order{Do: "resume"})
	d.state(Working, "")
	d.until("the words", func() bool { return d.wire.texts() == "tidy the desktop" })
}

// What the user does as the pause is on its way, and they can't have seen it,
// doesn't call it off.
func TestClientPauseOnItsWay(t *testing.T) {
	for name, o := range map[string]Order{
		"words":     {Do: "text", Text: "tidy the desktop"},
		"the voice": {Do: "voice", On: true},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDuo(t)
			d.up()
			d.Client.mu.Lock()
			d.take(70)
			err := d.do(o)
			d.Client.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			d.state(Paused, "usage")
			time.Sleep(20 * time.Millisecond)
			if s, v := d.wire.texts(), d.View(); s != "" || v.State != Paused || v.Reason != "usage" {
				t.Fatalf("sent %q, %+v", s, v)
			}
			d.order(Order{Do: "resume"}) // that is seen
			d.until("on again", func() bool { return d.View().State != Paused })
			if o.Text != "" {
				d.until("the words", func() bool { return d.wire.texts() == o.Text })
			}
		})
	}
}

// shuts has the model's side end the session as ChatGPT does one it has seen
// nothing of for a minute.
func (d *duo) shuts() {
	d.wire.on.Message([]byte(`{"type":"error","error":{"type":"service_unavailable_error","code":"internal_error","message":"The service is temporarily unavailable."}}`))
	d.wire.on.Message([]byte(`{"type":"session.closed","reason":"server_closed"}`))
}

// gone says ChatGPT has ended the paused session.
func (d *duo) gone() bool { d.Client.mu.Lock(); defer d.Client.mu.Unlock(); return d.lost }

// asked is how many sessions there have been.
func (d *duo) asked() int { d.mu.Lock(); defer d.mu.Unlock(); return len(d.offers) }

// again waits for the nth session and has it created.
func (d *duo) again(n int) (offer struct{ Session map[string]any }) {
	d.Helper()
	d.until("another offer", func() bool { return d.asked() == n })
	d.mu.Lock()
	_ = json.Unmarshal([]byte(d.offers[n-1]), &offer)
	d.mu.Unlock()
	d.until("the answer", d.wire.answered)
	d.wire.on.Message([]byte(`{"type":"session.created","session":{"id":"s"}}`))
	return offer
}

// A session the user paused is theirs to go on with after ChatGPT has ended
// it, in another that is told to.
func TestClientPausedTooLong(t *testing.T) {
	for name, c := range map[string]struct {
		forgets bool
		usage   bool
		say     []Order // what the user does then
		told    string  // and the new session is
	}{
		"go on":              {say: []Order{{Do: "resume"}}, told: "Go on."},
		"other words":        {say: []Order{{Do: "text", Text: "no, the notes"}}, told: "no, the notes"},
		"stopped twice":      {say: []Order{{Do: "stop"}, {Do: "mute", On: true}, {Do: "resume"}}, told: "Go on."},
		"nothing remembered": {forgets: true, say: []Order{{Do: "resume"}}, told: "tidy the desktop" + againText},
		"half used":          {usage: true, say: []Order{{Do: "resume"}}, told: "Go on."},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDuo(t)
			d.Forgets = func() bool { return c.forgets }
			d.up()
			d.order(Order{Do: "composer", IDs: []uint32{7}})
			d.order(Order{Do: "text", Text: "tidy the desktop"})
			d.state(Working, "")
			d.until("the words", func() bool { return d.wire.texts() == "tidy the desktop" })
			why, had := "stopped", "tidy the desktop"
			if c.usage {
				why = "usage"
				d.used(55)
				d.until("a reading", func() bool { return d.View().Used == 55 })
			} else {
				d.order(Order{Do: "stop"})
				had += "|" + turn.StopText
			}
			d.state(Paused, why)
			d.until("the model told", func() bool { return d.wire.texts() == had }) // after the user is
			seq := d.View().Seq
			d.shuts()
			d.until("the end", func() bool { return d.gone() && d.View().Seq > seq })
			if v := d.View(); v.State != Paused || v.Reason != why || v.Trouble != "" || v.Error != "" || !v.Live() {
				t.Fatalf("after ChatGPT ended it: %+v", v)
			}
			for _, o := range c.say {
				if v := d.View(); v.State != Paused || d.asked() != 1 {
					t.Fatalf("before %s: %+v", o.Do, v)
				}
				d.order(o)
			}
			d.again(2)
			d.until("the words", func() bool { return d.wire.texts() == had+"|"+c.told })
			d.state(Working, "")
			time.Sleep(20 * time.Millisecond) // several readings
			d.until("the window kept out of the picture", func() bool { defer d.box.lock()(); return slices.Equal(d.box.hidden, []uint32{7}) })
			if v := d.View(); v.State != Working || d.spawns != 1 {
				t.Errorf("after going on: %+v, %d processes", v, d.spawns)
			}
			d.Client.mu.Lock()
			defer d.Client.mu.Unlock()
			want := "tidy the desktop"
			if c.say[len(c.say)-1].Do == "text" {
				want = "no, the notes"
			}
			if d.words != want {
				t.Errorf("what was asked for is now %q", d.words)
			}
		})
	}
}

// What was typed and never told, as the pause came first, is told as it is.
func TestClientPausedUntold(t *testing.T) {
	d := newDuo(t)
	d.order(Order{Do: "start", Config: &Config{Speed: Fast}})
	d.order(Order{Do: "text", Text: "tidy the desktop"})
	d.used(70) // now: words said once the pause shows are to go on
	d.state(Paused, "usage")
	d.again(1)
	d.order(Order{Do: "speed", Speed: Deliberate})
	d.shuts()
	d.until("the end", d.gone)
	d.order(Order{Do: "resume"})
	d.again(2)
	d.until("the words", func() bool { return d.wire.texts() == "tidy the desktop" })
	d.state(Working, "")
	d.Client.mu.Lock()
	defer d.Client.mu.Unlock()
	if d.conf.Speed != Deliberate {
		t.Errorf("it went on as it was set at first: %+v", d.conf)
	}
}

// With the voice on it goes on listening, muted if it was.
func TestClientPausedVoice(t *testing.T) {
	for _, c := range []struct{ was, muted bool }{{}, {true, true}, {false, true}, {true, false}} {
		muted := c.muted
		d := newDuo(t)
		d.up()
		d.order(Order{Do: "voice", On: true})
		d.until("the voice", func() bool { return d.View().Voice })
		d.order(Order{Do: "mute", On: c.was})
		d.order(Order{Do: "stop"})
		d.state(Paused, "stopped")
		d.until("muted", func() bool { return d.View().Muted == c.was })
		d.shuts()
		d.until("the end", d.gone)
		d.order(Order{Do: "mute", On: muted})
		var opened atomic.Bool
		d.until("the microphone shut", func() bool { return strings.Contains(d.box.running(), "mic false") })
		var watch func(what string)
		watch = func(what string) {
			defer d.box.lock()()
			opened.Store(opened.Load() || what == "mic")
			d.box.opening = watch
		}
		watch("")
		d.order(Order{Do: "resume"})
		seq := d.View().Seq
		d.again(2)
		d.until("a word to the model", func() bool { return strings.HasSuffix(d.wire.texts(), "Go on.") })
		d.until("the voice again", func() bool { v := d.View(); return v.Voice && v.Muted == muted && v.Seq > seq })
		if muted {
			time.Sleep(20 * time.Millisecond)
		} else {
			d.until("the microphone", opened.Load)
		}
		if opened.Load() == muted {
			t.Errorf("%+v: the microphone was opened: %v", c, !muted)
		}
	}
}

// One paused that ChatGPT has ended is over when the user, or the time it
// may wait, says so, and a crash of the engine takes nothing from it.
func TestClientPausedEnds(t *testing.T) {
	d := newDuo(t)
	d.up()
	d.order(Order{Do: "text", Text: "tidy the desktop"})
	d.state(Working, "")
	d.order(Order{Do: "stop"})
	d.state(Paused, "stopped")
	d.shuts()
	d.until("the end", d.gone)
	d.order(Order{Do: "end", Reason: "idle"})
	d.state(Ended, "idle")
	d.order(Order{Do: "resume"})
	time.Sleep(20 * time.Millisecond)
	if v := d.View(); v.State != Ended || d.asked() != 1 {
		t.Errorf("a session that was over went on: %+v", v)
	}
}

// Its engine is let go meanwhile, as it is with no session on: another goes
// on with it.
func TestClientPausedWithoutEngine(t *testing.T) {
	for _, over := range []bool{false, true} {
		d := newDuo(t)
		d.up()
		d.order(Order{Do: "text", Text: "tidy the desktop"})
		d.state(Working, "")
		d.order(Order{Do: "stop"})
		d.state(Paused, "stopped")
		d.shuts()
		d.until("the end", d.gone)
		d.Client.mu.Lock()
		p := d.proc
		p.In.Close()
		d.Client.mu.Unlock()
		<-p.over
		d.until("no engine", func() bool { d.Client.mu.Lock(); defer d.Client.mu.Unlock(); return d.proc == nil })
		if v := d.View(); v.State != Paused || v.Reason != "stopped" || v.Error != "" {
			t.Fatalf("with its engine gone: %+v", v)
		}
		if over {
			d.Close()
			d.state(Ended, "")
			continue
		}
		had := d.wire.texts()
		d.order(Order{Do: "resume"})
		d.again(2)
		d.until("the words", func() bool { return d.wire.texts() == had+"|Go on." })
		d.state(Working, "")
	}
}

// ChatGPT's end of one that has had nothing to do for that long is no
// failure; any other end is said.
func TestClientClosedAtRest(t *testing.T) {
	defer func(d time.Duration) { restEnds = d }(restEnds)
	for _, c := range []struct {
		rests  time.Duration
		voice  bool
		reason string
	}{{0, false, "idle"}, {time.Hour, false, "closed"}, {0, true, "closed"}} {
		restEnds = c.rests
		d := newDuo(t)
		d.up()
		d.state(Ready, "")
		if c.voice {
			d.order(Order{Do: "voice", On: true})
			d.until("the voice", func() bool { return d.View().Voice })
		}
		d.shuts()
		d.state(Ended, c.reason)
		if v := d.View(); c.reason == "idle" && (v.Error != "" || v.Trouble != "") || c.reason == "closed" && v.Error == "" {
			t.Errorf("%+v: %+v", c, v)
		}
	}
}

// The screen that isn't answered is asked for once more by a new process,
// with what was typed meanwhile, and before any session is asked for.
func TestClientNoPicture(t *testing.T) {
	none := errors.New("the screen didn't answer")
	d := newDuo(t)
	d.box.fails(none)
	d.order(Order{Do: "start", Config: &Config{}})
	d.order(Order{Do: "text", Text: "open the door"})
	d.up()
	d.until("the task", func() bool { return d.wire.texts() == "open the door" })
	d.mu.Lock()
	spawns, offers := d.spawns, len(d.offers)
	d.mu.Unlock()
	if spawns != 2 || offers != 1 {
		t.Errorf("%d processes and %d offers, not 2 and 1", spawns, offers)
	}
	d.order(Order{Do: "end"})
	d.state(Ended, "")

	d.box.fails(none, none)
	d.order(Order{Do: "start", Config: &Config{}})
	d.state(Ended, "capture")
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.spawns != 3 || len(d.offers) != 1 {
		t.Errorf("%d processes and %d offers, not 3 and 1", d.spawns, len(d.offers))
	}
}

func TestClientEngineCrashes(t *testing.T) {
	var spawns atomic.Int32
	again := make(chan string, 1)
	or, ow := io.Pipe()
	nr, nw := io.Pipe()
	go io.Copy(io.Discard, or)
	c := &Client{Spawn: func() (Process, error) {
		if spawns.Add(1) == 2 { // which lets go of what the first held
			r, w := io.Pipe()
			go func() { b, _ := io.ReadAll(r); again <- string(b) }()
			return Process{In: w, Out: strings.NewReader("")}, nil
		}
		return Process{In: ow, Out: nr, Wait: func() error { return errors.New("signal: trace trap") }}, nil
	}}
	if err := c.Do(Order{Do: "start", Config: &Config{}}); err != nil {
		t.Fatal(err)
	}
	v := c.View()
	nw.Close()
	for v.Live() {
		v = c.Wait(t.Context(), v.Seq)
	}
	if v.Reason != "crashed" || !strings.Contains(v.Error, "trace trap") {
		t.Errorf("said %+v", v)
	}
	if got := <-again; got != `{"do":"letgo"}`+"\n" {
		t.Errorf("then ordered %q", got)
	}
	c.Spawn = func() (Process, error) { return Process{}, errors.New("no engine") }
	if err := c.Do(Order{Do: "status"}); err == nil || err.Error() != "no engine" {
		t.Errorf("a new process wasn't asked for: %v", err)
	}
}

// stuck is a Client whose engine does what it is told to by the test: each
// process it starts keeps the orders it got.
type stuck struct {
	mu   sync.Mutex
	got  [][]string
	kill int
}

func (s *stuck) orders(i int) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i >= len(s.got) {
		return nil
	}
	return slices.Clone(s.got[i])
}

// spawn starts a process that takes orders and answers with say. It ends
// when its orders do, unless it hangs: then only a kill ends it.
func (s *stuck) spawn(hangs func(i int) bool, say func(i int, do string) string) func() (Process, error) {
	return func() (Process, error) {
		or, ow := io.Pipe()
		nr, nw := io.Pipe()
		s.mu.Lock()
		i := len(s.got)
		s.got = append(s.got, []string{})
		s.mu.Unlock()
		dead := make(chan struct{})
		var once sync.Once
		die := func() { once.Do(func() { nw.Close(); close(dead) }) }
		go func() {
			dec := json.NewDecoder(or)
			for {
				var o Order
				if dec.Decode(&o) != nil {
					break
				}
				s.mu.Lock()
				s.got[i] = append(s.got[i], o.Do)
				s.mu.Unlock()
				if line := say(i, o.Do); line != "" {
					_, _ = io.WriteString(nw, line+"\n")
				}
			}
			if !hangs(i) {
				die()
			}
		}()
		return Process{In: ow, Out: nr, Wait: func() error { <-dead; return nil }, Kill: func() {
			s.mu.Lock()
			s.kill++
			s.mu.Unlock()
			die()
		}}, nil
	}
}

// An engine that hangs is killed: after a stop it doesn't answer, or when
// its orders end and it doesn't. What it held is let go of by another.
func TestClientEngineHangs(t *testing.T) {
	soon := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("not " + what)
			}
		}
	}
	first := func(i int) bool { return i == 0 }
	t.Run("a stop", func(t *testing.T) {
		s := &stuck{}
		c := &Client{answerIn: 30 * time.Millisecond, closeIn: time.Minute,
			Spawn: s.spawn(first, func(int, string) string { return "" })}
		if err := c.Do(Order{Do: "start", Config: &Config{}}); err != nil {
			t.Fatal(err)
		}
		if err := c.Do(Order{Do: "stop"}); err != nil {
			t.Fatal(err)
		}
		soon("said to be over", func() bool { v := c.View(); return v.State == Ended && v.Reason == "crashed" })
		soon("let go of", func() bool { return slices.Equal(s.orders(1), []string{"letgo"}) })
		if s.kill != 1 {
			t.Errorf("killed %d", s.kill)
		}
	})
	t.Run("one that answers", func(t *testing.T) {
		s := &stuck{}
		c := &Client{answerIn: 200 * time.Millisecond, closeIn: time.Minute,
			Spawn: s.spawn(first, func(_ int, do string) string {
				if do == "status" {
					return `{"note":"status"}`
				}
				return ""
			})}
		_ = c.Do(Order{Do: "start", Config: &Config{}})
		_ = c.Do(Order{Do: "stop"})
		soon("asked", func() bool { return slices.Contains(s.orders(0), "status") })
		time.Sleep(400 * time.Millisecond)
		if v := c.View(); !v.Live() || s.kill != 0 {
			t.Errorf("killed %d, %+v", s.kill, v)
		}
		c.closeIn = time.Millisecond
		c.Close()
		soon("killed", func() bool { return len(s.orders(1)) == 1 })
	})
	t.Run("one that ends", func(t *testing.T) {
		s := &stuck{}
		c := &Client{closeIn: 200 * time.Millisecond,
			Spawn: s.spawn(func(int) bool { return false }, func(int, string) string { return "" })}
		_ = c.Do(Order{Do: "start", Config: &Config{}})
		c.Close()
		time.Sleep(400 * time.Millisecond)
		if len(s.got) != 1 || s.kill != 0 {
			t.Errorf("killed %d, %v", s.kill, s.got)
		}
	})
}

// However an engine that has magpie's window let the pointer through ends,
// the window takes it again.
func TestClientThrough(t *testing.T) {
	for name, c := range map[string]struct {
		ends func(c *Client, nw *io.PipeWriter)
	}{
		"told":    {func(_ *Client, nw *io.PipeWriter) { _, _ = io.WriteString(nw, `{"note":"through"}`+"\n") }},
		"crashed": {func(_ *Client, nw *io.PipeWriter) { nw.Close() }},
		"closed":  {func(c *Client, _ *io.PipeWriter) { c.Close() }},
	} {
		t.Run(name, func(t *testing.T) {
			told := make(chan bool, 9)
			nr, nw := io.Pipe()
			t.Cleanup(func() { nw.Close() })
			first := true
			cl := &Client{closeIn: time.Millisecond, Through: func(on bool) { told <- on }, Spawn: func() (Process, error) {
				or, ow := io.Pipe()
				go io.Copy(io.Discard, or)
				if !first {
					return Process{In: ow, Out: strings.NewReader("")}, nil
				}
				first = false
				return Process{In: ow, Out: nr, Kill: func() { nw.Close() }}, nil
			}}
			if err := cl.Do(Order{Do: "start", Config: &Config{}}); err != nil {
				t.Fatal(err)
			}
			next := func() bool {
				t.Helper()
				select {
				case on := <-told:
					return on
				case <-time.After(20 * time.Second):
					t.Fatal("the window wasn't told")
					return false
				}
			}
			// it may be another window by the second time
			for range 2 {
				_, _ = io.WriteString(nw, `{"note":"through","on":true}`+"\n")
				if !next() {
					t.Fatal("told to take the pointer")
				}
			}
			c.ends(cl, nw)
			if next() {
				t.Error("told to let the pointer through")
			}
		})
	}
}
