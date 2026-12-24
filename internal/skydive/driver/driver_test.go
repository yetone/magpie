package driver_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/skydive"
	"github.com/yetone/magpie/internal/skydive/driver"
	"github.com/yetone/magpie/internal/skydive/memory"
	"github.com/yetone/magpie/internal/skydive/turn"
)

// desk writes down what is done to the computer.
type desk struct {
	mu   sync.Mutex
	did  []string
	x, y float64
	ups  bool // keys let go are written down too
	down map[uint16]time.Time
	kept map[uint16]time.Duration // how long each key was down
}

func (d *desk) add(f string, a ...any) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.did = append(d.did, fmt.Sprintf(f, a...))
	return nil
}

func (d *desk) all() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.did)
}

func (d *desk) Cursor() (float64, float64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.x, d.y
}

func (d *desk) Move(x, y float64, button string, _ skydive.Mod) error {
	d.mu.Lock()
	d.x, d.y = x, y
	d.mu.Unlock()
	return d.add("move %.0f,%.0f %s", x, y, button)
}

func (d *desk) Button(b string, down bool, x, y float64, clicks int, m skydive.Mod) error {
	if !down {
		return d.add("up %s", b)
	}
	return d.add("down %s %.0f,%.0f x%d mods %d", b, x, y, clicks, m)
}
func (d *desk) Scroll(dx, dy float64, _ skydive.Mod) error { return d.add("scroll %.0f,%.0f", dx, dy) }
func (d *desk) Key(k skydive.Key, down bool, m skydive.Mod) error {
	d.mu.Lock()
	if d.down == nil {
		d.down, d.kept = map[uint16]time.Time{}, map[uint16]time.Duration{}
	}
	if down {
		d.down[k.Code] = time.Now()
	} else {
		d.kept[k.Code] = time.Since(d.down[k.Code])
	}
	d.mu.Unlock()
	if !down && d.ups {
		return d.add("key %d up", k.Code)
	}
	if !down {
		return nil
	}
	return d.add("key %d mods %d", k.Code, m)
}
func (d *desk) Press(k skydive.Key, _ skydive.Mod, s string) error {
	return d.add("press %d %s", k.Code, s)
}
func (d *desk) Type(s string) error                       { return d.add("type %s", s) }
func (d *desk) Layout(rune) (uint16, bool, bool)          { return 0, false, false }
func (d *desk) CmdQ(uint16) bool                          { return false }
func (d *desk) Draw(skydive.Command, skydive.Frame) error { return nil }
func (d *desk) ClearDrawings()                            {}

// mac is a client whose commands are done by the real executor.
type mac struct {
	*testing.T
	d    *driver.Driver
	desk *desk
	exec *skydive.Executor

	mu     sync.Mutex
	picks  []turn.Request // the pictures asked for
	labels []string
	said   chan string // what each task ended with
	seen   []time.Time
	refuse func(skydive.Command) error
	still  func(n int) turn.Still
	at     time.Time
	idle   bool // commands are said to be done, and aren't

	asks  chan driver.Ask
	reply func(ctx context.Context, n int, a driver.Ask) (driver.Reply, error)
	steps []driver.Step
}

func call(name, args string) driver.Call {
	return driver.Call{Name: name, Args: json.RawMessage(args)}
}

// act is one call for all of c, as the model is asked to make it.
func act(c ...driver.Call) driver.Call {
	var all []string
	for _, c := range c {
		one := `{"do":"` + c.Name + `"`
		if in := strings.Trim(string(c.Args), "{} "); in != "" {
			one += "," + in
		}
		all = append(all, one+"}")
	}
	return call("act", `{"actions":[`+strings.Join(all, ",")+`]}`)
}

func calls(c ...driver.Call) driver.Reply { return driver.Reply{Calls: c} }

func done(say string) driver.Reply {
	b, _ := json.Marshal(map[string]string{"say": say})
	return calls(driver.Call{Name: "done", Args: b})
}

// newMac is a session whose model answers with replies, one a step.
func newMac(t *testing.T, o driver.Options, replies ...driver.Reply) *mac {
	m := &mac{T: t, desk: &desk{}, said: make(chan string, 10), asks: make(chan driver.Ask, 500), at: time.UnixMilli(1_800_000_000_123)}
	frame := skydive.FrameFor(skydive.Rect{W: 2560, H: 1440}) // sent as 1280 by 720
	m.exec = &skydive.Executor{Desk: m.desk, Frame: func(time.Time) skydive.Frame { return frame }, Speed: func() skydive.Speed { return skydive.Fast },
		Allowed: func(u skydive.Update) error {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.seen = append(m.seen, u.Seen)
			if m.refuse != nil {
				return m.refuse(u.Command)
			}
			return nil
		}}
	m.reply = func(_ context.Context, n int, _ driver.Ask) (driver.Reply, error) {
		if n > len(replies) {
			return driver.Reply{}, errors.New("asked once too often")
		}
		return replies[n-1], nil
	}
	n := 0
	o.Model = func(ctx context.Context, a driver.Ask) (driver.Reply, error) {
		n++
		m.asks <- a
		return m.reply(ctx, n, a)
	}
	o.Tell = m.tell
	o.Note = func(s driver.Step) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.steps = append(m.steps, s)
	}
	m.d = driver.New(context.Background(), o)
	t.Cleanup(m.d.Close)
	return m
}

// tell takes an event as the client would, off the driver's own goroutine.
func (m *mac) tell(b []byte) error {
	ev, err := skydive.ParseEvent(b)
	if err != nil {
		m.Errorf("%s: %v", b, err)
		return nil
	}
	switch ev.Type {
	case turn.RequestEvent:
		r, err := turn.ParseRequest(b)
		if err != nil {
			m.Error(err)
		}
		m.mu.Lock()
		m.picks = append(m.picks, r)
		n := len(m.picks)
		s := turn.Still{Width: 1280, Height: 720, Type: turn.StillType, At: m.at.Add(time.Duration(n) * time.Second), Data: []byte(fmt.Sprintf("%d%s", n, strings.Repeat("jpeg", 20_000)))}
		if m.still != nil {
			s = m.still(n)
		}
		m.mu.Unlock()
		s.ID, s.Held = r.ID, m.exec.Down()
		go func() {
			for _, e := range s.Events() {
				m.d.Hear(e)
			}
		}()
	case "computer.commands":
		go func() {
			var out []skydive.Result
			for _, u := range ev.Updates {
				err := u.Err
				if err == nil && !m.idle {
					err = m.exec.Run(context.Background(), u)
				}
				out = append(out, skydive.ResultOf(u.ID, time.Second, err))
			}
			m.d.Hear(skydive.ResultsEvent(out, nil))
		}()
	case "computer.label.updated":
		m.mu.Lock()
		m.labels = append(m.labels, ev.Label)
		m.mu.Unlock()
	case turn.FinishedEvent:
		m.said <- turn.ParseFinished(b)
	default:
		m.Errorf("sent %s", b)
	}
	return nil
}

func (m *mac) types(text string) { m.d.Hear(skydive.TextEvent(text)) }

func (m *mac) ends(want string) {
	m.Helper()
	select {
	case got := <-m.said:
		if got != want {
			m.Fatalf("it ended with %q, want %q", got, want)
		}
	case <-time.After(30 * time.Second):
		m.Fatalf("it didn't end; %d steps, %v", len(m.steps), m.desk.all())
	}
}

func (m *mac) asked() driver.Ask {
	m.Helper()
	select {
	case a := <-m.asks:
		return a
	case <-time.After(30 * time.Second):
		m.Fatal("the model wasn't asked")
		return driver.Ask{}
	}
}

func (m *mac) did(want ...string) {
	m.Helper()
	if got := m.desk.all(); !slices.Equal(got, want) {
		m.Errorf("done:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func has(t *testing.T, s string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(s, w) {
			t.Errorf("it lacks %q:\n%s", w, s)
		}
	}
}

// A task goes from picture to picture until the model says it is done: each
// thing asked for is done by the picture it was decided on, and the next
// ask says what was.
func TestTask(t *testing.T) {
	m := newMac(t, driver.Options{Platform: "macOS", Context: "Date: today"},
		driver.Reply{Text: "Filling it in", Calls: []driver.Call{act(call("click", `{"x":640,"y":"360"}`), call("type", `{"text":"mei.lin+test@example.com"}`))}},
		done("Done: the address is in."))
	m.types("Type the address shown into the field")
	m.ends("Done: the address is in.")
	m.did("move 1280,720 ", "down left 1280,720 x1 mods 0", "up left", "type mei.lin+test@exa", "type mple.com")

	first, second := m.asked(), m.asked()
	has(t, first.System, "The computer runs macOS.", "Date: today")
	has(t, first.Before, "The user said: Type the address shown into the field\n")
	has(t, first.After, "1280 pixels wide and 720 high")
	if len(first.Tools) == 0 || !strings.HasPrefix(string(first.Picture), "1jpeg") || !strings.HasPrefix(string(second.Picture), "2jpeg") {
		t.Errorf("%d tools, pictures %.8q and %.8q", len(first.Tools), first.Picture, second.Picture)
	}
	if !strings.HasPrefix(second.Before, strings.TrimSuffix(first.Before, "\nThe screen now:")) || second.System != first.System {
		t.Errorf("the second ask doesn't begin as the first did:\n%s", second.Before)
	}
	has(t, second.Before, "You said: Filling it in\n", `You: click{"x":640,"y":"360"}`+"\n", `You: type{"text":"mei.lin+test@example.com"}`+"\n")

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.picks[0].Quiet != 0 || m.picks[1].Quiet == 0 || m.picks[1].Most == 0 {
		t.Errorf("pictures asked for: %+v", m.picks)
	}
	for _, s := range m.seen {
		if d := s.Sub(m.at.Add(time.Second)); d.Abs() > time.Millisecond {
			t.Errorf("a command says it was decided on %v off its picture", d)
		}
	}
	if !slices.Equal(m.labels, []string{"Filling it in"}) {
		t.Errorf("labels %q", m.labels)
	}
	if len(m.steps) != 2 || len(m.steps[0].Did) != 2 || m.steps[0].Look <= 0 || m.steps[1].Say == "" {
		t.Errorf("steps %+v", m.steps)
	}
}

// Every tool comes to what a hand would do.
func TestTools(t *testing.T) {
	for _, c := range []struct {
		name, args string
		want       []string
	}{
		{"click", `{"x":10,"y":20,"button":"right"}`, []string{"move 20,40 ", "down right 20,40 x1 mods 0", "up right"}},
		{"click", `{"x":10,"y":20,"count":2}`, []string{"move 20,40 ", "down left 20,40 x1 mods 0", "up left", "down left 20,40 x2 mods 0", "up left"}},
		{"click", `{"x":10,"y":20,"modifiers":["cmd"]}`, []string{"key 55 mods 1", "move 20,40 ", "down left 20,40 x1 mods 1", "up left"}},
		{"move", `{"x":1280,"y":720}`, []string{"move 2559,1439 "}},
		{"key", `{"keys":"cmd+a"}`, nil},
		{"key", `{"keys":"return","count":2}`, []string{"key 36 mods 0", "key 36 mods 0"}},
		{"type", `{"text":"a\nb"}`, []string{"type a", "key 36 mods 0", "type b"}},
		{"wait", `{"seconds":0}`, []string{}},
		{"drag", `{"x":10,"y":10,"to_x":20,"to_y":10}`, nil},
		{"scroll", `{"x":10,"y":20,"direction":"down","pages":0.1}`, nil},
		{"scroll", `{"x":10,"y":20,"direction":"up"}`, nil},
	} {
		m := newMac(t, driver.Options{}, calls(act(call(c.name, c.args))), done("ok"))
		m.types("go")
		m.ends("ok")
		m.mu.Lock()
		if s := m.steps[0].Did[0]; strings.Contains(s, "not ") {
			t.Errorf("%s%s: %s", c.name, c.args, s)
		}
		m.mu.Unlock()
		got := m.desk.all()
		if c.want != nil {
			if !slices.Equal(got, c.want) {
				t.Errorf("%s%s did %q, want %q", c.name, c.args, got, c.want)
			}
			continue
		}
		all := strings.Join(got, "; ")
		switch {
		case c.name == "key" && all != "key 55 mods 1; key 0 mods 1":
			t.Errorf("cmd+a did %q", all)
		case c.name == "drag" && !(strings.HasPrefix(all, "move 20,20 ; down left 20,20 ") && strings.HasSuffix(all, "move 40,20 left; up left")):
			t.Errorf("drag did %q", all)
		case c.name == "scroll":
			sum, sign := 0.0, 1.0
			for _, g := range got {
				var x, y float64
				if n, _ := fmt.Sscanf(g, "scroll %f,%f", &x, &y); n == 2 {
					sum += y
				}
			}
			if strings.Contains(c.args, "up") {
				sign = -1
			}
			if want := map[float64]float64{1: 144, -1: -720}[sign]; sum != want {
				t.Errorf("%s scrolled %v, want %v", c.args, sum, want)
			}
		}
	}
}

// A key held stays down through what is done after it, in this answer and
// the next, until it is let go, and the model is told that it is down.
func TestHold(t *testing.T) {
	m := newMac(t, driver.Options{},
		calls(act(call("hold", `{"keys":"1"}`), call("key", `{"keys":"2"}`))),
		calls(act(call("key", `{"keys":"left"}`), call("click", `{"x":10,"y":20,"modifiers":["cmd"]}`))),
		calls(act(call("release", `{"keys":"1"}`), call("hold", `{"keys":"shift+w"}`), call("release", ``))),
		calls(act(call("key", `{"keys":"d","seconds":0.2}`))),
		done("ok"))
	m.desk.ups = true
	m.types("play")
	m.ends("ok")
	m.did("key 18 mods 0", "key 19 mods 0", "key 19 up",
		"key 123 mods 0", "key 123 up", "key 55 mods 1", "move 20,40 ", "down left 20,40 x1 mods 1", "up left", "key 55 up",
		"key 18 up", "key 56 mods 2", "key 13 mods 2", "key 13 up", "key 56 up",
		"key 2 mods 0", "key 2 up")
	if d := m.desk.kept[2]; d < 200*time.Millisecond {
		t.Errorf("d was down for %v, not the 0.2 seconds asked for", d)
	}
	for i, held := range []bool{false, true, true, false, false} {
		if a := m.asked(); strings.Contains(a.After, "You are holding down 1.") != held {
			t.Errorf("ask %d: holding is told %v, want %v:\n%s", i+1, !held, held, a.After)
		}
	}
}

func TestKeysOfAChord(t *testing.T) {
	for in, want := range map[string][]string{
		"1": {"key 18 mods 0"}, "+": {"key 24 mods 0"}, "cmd++": {"key 55 mods 1", "key 24 mods 1"}, " cmd + a ": {"key 55 mods 1", "key 0 mods 1"},
	} {
		m := newMac(t, driver.Options{}, calls(act(call("hold", fmt.Sprintf(`{"keys":%q}`, in)))), done("ok"))
		m.types("go")
		m.ends("ok")
		if got := m.desk.all(); !slices.Equal(got, want) {
			t.Errorf("%q held %q, want %q", in, got, want)
		}
	}
}

// What can't be done is told to the model with why, and nothing after it is
// done: a text isn't typed when the click into its field failed.
func TestNotDone(t *testing.T) {
	for _, c := range []struct {
		first driver.Call
		why   string
		over  string
	}{
		{call("click", `{"x":10,"y":10}`), "(not done: the user is using the computer)", "user_input"},
		{call("click", `{"x":10,"y":10}`), "(not done: the screen has changed since", "stale_context"},
		{call("click", `{"x":10,"y":10}`), "(not done: the point is outside the picture", "execution_failed"},
		{call("click", `{"x":1300,"y":10}`), "(not done: the point is outside the picture)", ""},
		{call("click", `{"x":10}`), "(not done: it needs x and y)", ""},
		{call("click", `{"x":"left"}`), "is not a number)", ""},
		{call("click", ``), "its arguments can't be read", ""},
		{call("key", `{"keys":"nosuchkey"}`), "(not done: there is no such key)", ""},
		{call("hold", `{"keys":"nosuchkey"}`), "(not done: there is no such key)", ""},
		{call("hold", `{}`), "(not done: there is no key)", ""},
		{call("fly", `{}`), "(not done: there is no such action)", ""},
		{call("type", `{"text":"`+strings.Repeat("a", 9000)+`"}`), "type it in parts)", ""},
	} {
		m := newMac(t, driver.Options{}, calls(c.first, call("type", `{"text":"secret"}`)), done("ok"))
		if c.over != "" {
			m.refuse = func(skydive.Command) error { return &skydive.CommandError{Code: c.over} }
		}
		m.types("go")
		m.ends("ok")
		m.did()
		m.asked()
		has(t, m.asked().Before, c.why)
	}
}

// A form is filled in one answer: its actions are done in order, each told
// of by itself, and none after one that wasn't done. A call that isn't
// quite as asked for is still read.
func TestManyInOne(t *testing.T) {
	click, typed := []string{"move 20,20 ", "down left 20,20 x1 mods 0", "up left"}, "type <a&b>"
	for _, c := range []struct {
		name, args string
		want       []string
		told       string
	}{
		{"act", `{"actions":[{"do":"click","x":10,"y":10},{"do":"type","text":"<a&b>"}]}`, append(slices.Clone(click), typed),
			"You: click{\"x\":10,\"y\":10}\nYou: type{\"text\":\"<a&b>\"}\n"},
		{"act", `{"actions":"[{\"do\":\"type\",\"text\":\"<a&b>\"}]"}`, []string{typed}, "You: type{\"text\":\"<a&b>\"}\n"},
		{"act", `{"actions":{"do":"type","text":"<a&b>"}}`, []string{typed}, "You: type{\"text\":\"<a&b>\"}\n"},
		{"type", `{"text":"<a&b>"}`, []string{typed}, "You: type{\"text\":\"<a&b>\"}\n"},
		{"act", `{"actions":[{"do":"click","x":10,"y":10},{"do":"click","x":9999,"y":1},{"do":"type","text":"b"}]}`, click,
			"You: click{\"x\":9999,\"y\":1} (not done: the point is outside the picture)\n"},
		{"act", `{"actions":[{"text":"b"}]}`, nil, "(not done: it needs actions, each with what to do)\n"},
		{"act", `{"text":"b"}`, nil, "(not done: it needs actions, each with what to do)\n"},
		{"act", `{"actions":[]}`, nil, "(not done: it needs actions, each with what to do)\n"},
	} {
		m := newMac(t, driver.Options{}, calls(call(c.name, c.args)), done("ok"))
		m.types("go")
		m.ends("ok")
		m.did(c.want...)
		m.asked()
		has(t, m.asked().Before, c.told)
	}
}

// What the user says while the model thinks ends that step: the model is
// asked again with it, by a new picture.
func TestUserSpeaks(t *testing.T) {
	m := newMac(t, driver.Options{})
	m.reply = func(ctx context.Context, n int, a driver.Ask) (driver.Reply, error) {
		if n == 1 {
			<-ctx.Done()
			return calls(call("type", `{"text":"old"}`)), nil // too late
		}
		return done("ok"), nil
	}
	m.types("write old")
	m.asked()
	m.types("no, new")
	m.ends("ok")
	m.did()
	a := m.asked()
	has(t, a.Before, "The user said: write old\nThe user said: no, new\n")
	if !strings.HasPrefix(string(a.Picture), "2jpeg") {
		t.Errorf("asked by the picture %.8q", a.Picture)
	}
}

// A stop ends the task without a word from the model, and what the user
// says next begins from there.
func TestStop(t *testing.T) {
	m := newMac(t, driver.Options{})
	out := make(chan struct{})
	m.reply = func(ctx context.Context, n int, _ driver.Ask) (driver.Reply, error) {
		if n == 1 {
			<-ctx.Done()
			close(out)
			return driver.Reply{}, ctx.Err()
		}
		return done("ok"), nil
	}
	m.types("write a letter")
	m.asked()
	m.types(turn.StopText)
	<-out
	m.types("only the date")
	m.ends("ok")
	has(t, m.asked().Before, "The user said: write a letter\n", "The user said: only the date\n")
	select {
	case s := <-m.said:
		t.Errorf("the stop was answered with %q", s)
	case a := <-m.asks:
		t.Errorf("asked once more: %s", a.Before)
	default:
	}
}

// A later session's model is told what was asked before, and how it went.
func TestRemembers(t *testing.T) {
	past := memory.OpenTasks("")
	m := newMac(t, driver.Options{Memory: past}, driver.Reply{Calls: []driver.Call{call("click", `{"x":1,"y":1}`)}}, done("It is sent."))
	m.types("write to Ann")
	m.ends("It is sent.")
	if a := m.asked(); strings.Contains(a.Before, "earlier sessions") {
		t.Errorf("a first session's model is asked %s", a.Before)
	}
	m.reply = func(ctx context.Context, n int, _ driver.Ask) (driver.Reply, error) {
		if n == 3 {
			return driver.Reply{}, errors.New("claude: out of credit")
		}
		<-ctx.Done()
		return driver.Reply{}, ctx.Err()
	}
	m.types("and to Bob")
	m.ends("claude: out of credit")
	m.asked()
	m.asked()
	m.types("and to Cid")
	m.asked()
	m.types(turn.StopText)
	for range 1000 {
		if len(past.Last(time.Now())) == 3 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	m.types("then to Dee")
	m.asked()
	m.d.Close()

	n := newMac(t, driver.Options{Memory: past}, done("ok"))
	n.types("again")
	n.ends("ok")
	a := n.asked()
	has(t, a.Before, " the user said: write to Ann\nYou said: It is sent.\n", " the user said: and to Bob\nIt wasn't finished: it failed: claude: out of credit.\n",
		" the user said: and to Cid\nIt wasn't finished: the user stopped it.\n", " the user said: then to Dee\nIt wasn't finished: the session ended first.\n")
	if strings.Index(a.Before, "Dee") > strings.Index(a.Before, "The user said: again") {
		t.Errorf("what was asked before comes after:\n%s", a.Before)
	}
}

// A paused client gives no picture, so nothing is asked of the model until
// the user goes on.
func TestPaused(t *testing.T) {
	m := newMac(t, driver.Options{}, done("ok"))
	paused := make(chan struct{})
	m.still = func(n int) turn.Still {
		if n == 1 {
			close(paused)
			return turn.Still{Code: turn.Paused}
		}
		return turn.Still{Width: 1280, Height: 720, At: m.at, Data: []byte("jpeg")}
	}
	m.types("go")
	<-paused
	m.types(turn.GoOnText)
	m.ends("ok")
	has(t, m.asked().Before, "The user said: go\nThe user said: "+turn.GoOnText)
}

// What ends a task early is told to the user, who can go on from it.
func TestFails(t *testing.T) {
	m := newMac(t, driver.Options{})
	m.reply = func(_ context.Context, n int, _ driver.Ask) (driver.Reply, error) {
		switch n {
		case 1:
			return driver.Reply{}, errors.New("claude: out of credit")
		case 2, 3, 4:
			return driver.Reply{Text: " "}, nil
		}
		return driver.Reply{Text: "It is a mail."}, nil
	}
	m.types("what is this")
	m.ends("claude: out of credit")
	m.types("again")
	m.ends("the model answered nothing")
	m.types("again")
	m.ends("It is a mail.") // words alone are an answer
	m.still = func(int) turn.Still { return turn.Still{Code: turn.Failure, Message: "screen recording is off"} }
	m.types("again")
	m.ends("no picture of the screen: screen recording is off")
	m.did()
}

// done beside other calls comes too early: the model looks at what they did
// first.
func TestDoneTooEarly(t *testing.T) {
	m := newMac(t, driver.Options{}, calls(call("type", `{"text":"a"}`), done("typed").Calls[0]), done("it is there"))
	m.types("type a")
	m.ends("it is there")
	m.did("type a")
}

// A screen a step didn't change is said to be the same.
func TestSameScreen(t *testing.T) {
	m := newMac(t, driver.Options{}, calls(call("wait", `{"seconds":0}`)), done("ok"))
	m.still = func(int) turn.Still { return turn.Still{Width: 1280, Height: 720, At: m.at, Data: []byte("jpeg")} }
	m.types("go")
	m.ends("ok")
	const same = "exactly as it did before"
	if a := m.asked().After; strings.Contains(a, same) {
		t.Errorf("the first picture: %s", a)
	}
	has(t, m.asked().After, same)
}

// A task that doesn't end asks the user after so many steps, and what each
// step costs stops growing.
func TestLongTask(t *testing.T) {
	m := newMac(t, driver.Options{})
	m.idle = true
	m.reply = func(_ context.Context, n int, _ driver.Ask) (driver.Reply, error) {
		return calls(call("type", fmt.Sprintf(`{"text":"%d %s"}`, n, strings.Repeat("x", 2000)))), nil
	}
	m.types("go on for ever")
	m.ends("I've taken 100 steps and am not done. Shall I go on?")
	if n := len(m.asks); n != 100 {
		t.Errorf("%d steps", n)
	}
	const log = 60 * 700 // the steps it keeps, each cut
	same, last := 0, ""
	for range 100 {
		a := m.asked()
		if len(a.Before) > log {
			t.Fatalf("a step is told %d bytes", len(a.Before))
		}
		has(t, a.Before, "The user said: go on for ever")
		if last != "" && strings.HasPrefix(a.Before, last) {
			same++
		}
		last = strings.TrimSuffix(a.Before, "\nThe screen now:")
	}
	if same < 95 {
		t.Errorf("only %d steps begin as the one before did", same)
	}
	for i := range 50 {
		m.reply = func(context.Context, int, driver.Ask) (driver.Reply, error) { return done("ok"), nil }
		m.types(fmt.Sprintf("%d %s", i, strings.Repeat("y", 2000)))
		m.ends("ok")
		if a := m.asked(); len(a.Before) > 26<<10+log || !strings.Contains(a.Before, fmt.Sprintf("The user said: %d y", i)) {
			t.Fatalf("after %d more words it is told %d bytes", i, len(a.Before))
		}
	}
}

// A model that places points on a grid clicks where it means to.
func TestGrid(t *testing.T) {
	m := newMac(t, driver.Options{Grid: driver.GridOf("gemini/gemini-3-pro")}, calls(call("click", `{"x":500,"y":250}`)), done("ok"))
	m.types("go")
	m.ends("ok")
	m.did("move 1280,360 ", "down left 1280,360 x1 mods 0", "up left")
	a := m.asked()
	has(t, a.After, "to 1000 at its right")
	if strings.Contains(a.After+a.System, "pixels") {
		t.Errorf("it is told of pixels too: %s", a.After)
	}
	for id, want := range map[string]int{
		"claude/claude-opus-5-6": 0, "codex/gpt-6": 0, "grok/grok-5": 0, "": 0, "alibaba/qwen2.5-vl-72b": 0, "x/qwen-max": 0,
		"google/gemini-3-flash": 1000, "openrouter/google/gemini-3-pro": 1000, "qwen/qwen3-vl-plus": 1000, "qwen/Qwen3.5-397B": 1000,
		"zai/glm-4.6v": 1000, "zai/GLM-5V-Turbo": 1000, "zai/glm-5.3": 0, "zai/glm-5.3-flash": 0,
	} {
		if got := driver.GridOf(id); got != want {
			t.Errorf("%s: %d, want %d", id, got, want)
		}
	}
}

// What goes to every vendor names no product.
func TestNamesNobody(t *testing.T) {
	m := newMac(t, driver.Options{Platform: "macOS"}, done("ok"))
	m.types("go")
	m.ends("ok")
	a := m.asked()
	b, _ := json.Marshal(a.Tools)
	all := strings.ToLower(a.System + a.Before + a.After + string(b))
	for _, w := range []string{"magpie", "skydive", "chatgpt", "openai", "claude", "anthropic", "gemini"} {
		if strings.Contains(all, w) {
			t.Errorf("the model is told of %s", w)
		}
	}
	for _, l := range a.Tools {
		if !json.Valid(l.Schema) {
			t.Errorf("%s: %s", l.Name, l.Schema)
		}
	}
}

// Close leaves nothing running, whatever it was waiting for.
func TestClose(t *testing.T) {
	for _, at := range []string{"idle", "look", "think", "act"} {
		there := make(chan struct{}, 1)
		var d *driver.Driver
		d = driver.New(context.Background(), driver.Options{
			Model: func(ctx context.Context, _ driver.Ask) (driver.Reply, error) {
				if at == "act" {
					return calls(call("type", `{"text":"a"}`)), nil
				}
				there <- struct{}{}
				<-ctx.Done()
				return driver.Reply{}, ctx.Err()
			},
			Tell: func(b []byte) error {
				r, err := turn.ParseRequest(b)
				if err != nil || at == "look" {
					there <- struct{}{} // and no answer comes
					return nil
				}
				go func() {
					for _, e := range (turn.Still{ID: r.ID, Width: 10, Height: 10, At: time.Now(), Data: []byte("jpeg")}).Events() {
						d.Hear(e)
					}
				}()
				return nil
			}})
		if at != "idle" {
			d.Hear(skydive.TextEvent("go"))
			<-there
		}
		d.Close()
	}
}

// What was said aloud is told from what was typed: it may be misheard, or
// not meant for the computer at all.
func TestSaidAloud(t *testing.T) {
	m := newMac(t, driver.Options{}, done("Done."), done(""))
	m.d.Hear([]byte(`{"type":"input.text.append","text":"open the male","source":"spoken"}`))
	m.ends("Done.")
	m.types("No, the mail")
	m.ends("")
	first, second := m.asked(), m.asked()
	has(t, first.Before, "The user said aloud: open the male\n")
	has(t, first.System, "What the user said aloud was written down by a machine")
	has(t, second.Before, "The user said aloud: open the male\n", "The user said: No, the mail\n")
}

// A window that knows no Markdown is told the words without its marks, and
// so is the model: one that sees them in what it said marks the next too.
func TestSaysPlain(t *testing.T) {
	m := newMac(t, driver.Options{},
		driver.Reply{Text: "Looking at the **score**", Calls: []driver.Call{act(call("key", `{"keys":"up"}`))}},
		done("It is **4**."),
		driver.Reply{Text: "Still **4**."})
	m.types("Press up")
	m.ends("It is 4.")
	m.types("And now?")
	m.ends("Still 4.")
	m.asked()
	has(t, m.asked().Before, "You said: Looking at the score\n")
	has(t, m.asked().Before, "You said: It is 4.\n")
	m.mu.Lock()
	defer m.mu.Unlock()
	if !slices.Equal(m.labels, []string{"Looking at the score"}) {
		t.Errorf("labels %q", m.labels)
	}
}
