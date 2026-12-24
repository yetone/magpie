package skydive

import (
	"errors"
	"slices"
	"testing"
	"time"
)

// many is a play whose every session has a wire of its own.
type many struct {
	*play
	wires []*wire
}

func ahead(t *testing.T, c Config) *many {
	t.Helper()
	m := &many{play: newPlay(t)}
	m.NewLink = func(on LinkEvents) (Link, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.wire = &wire{on: on}
		m.wires = append(m.wires, m.wire)
		return m.wire, nil
	}
	m.Do(Order{Do: "ahead", Config: &c})
	return m
}

// offers waits for the nth session to be offered, and has it answered.
func (m *many) offers(n int) *wire {
	m.Helper()
	m.until("offered", func() bool { return m.count("offer") == n })
	m.Do(Order{Do: "answer", Status: 201, Body: `{"transport":{"sdp":"v=0 answer"}}`})
	m.mu.Lock()
	w := m.wires[n-1]
	m.mu.Unlock()
	m.until("answered", w.answered)
	return w
}

func (m *many) created(w *wire) {
	w.on.Message([]byte(`{"type":"session.created","session":{"id":"s"}}`))
}

func (p *play) count(note string) (n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, v := range p.notes {
		if v.Note == note {
			n++
		}
	}
	return n
}

func short(t *testing.T, v *time.Duration, to time.Duration) {
	was := *v
	*v = to
	t.Cleanup(func() { *v = was })
}

// A session connected before it is asked for sees and hears nothing, says
// nothing and is told to nobody; the start takes it over.
func TestAhead(t *testing.T) {
	m := ahead(t, Config{Instructions: "Be brief."})
	w := m.offers(1)
	m.created(w)
	for _, do := range []string{"text", "voice", "stop", "pause", "resume"} {
		m.Do(Order{Do: do, Text: "too early", On: true, Reason: "usage"})
	}
	w.on.Message([]byte(`{"type":"computer.commands","updates":[{"op":"ready","command_id":"c","command":{"type":"computer.click","x":1,"y":1}}]}`))
	w.on.Message([]byte(`{"type":"error","error":{"code":"x","message":"y"}}`))
	m.Picture([]byte("A"), true, m.clock())
	time.Sleep(20 * time.Millisecond)
	if s := m.box.running(); s != "screen false mic false tap false" || len(m.box.shots()) != 0 {
		t.Errorf("before it was asked for: %s, %d captures", s, len(m.box.shots()))
	}
	if m.count("state") != 0 || m.count("error") != 0 || len(w.sent) != 0 || w.video != "" {
		t.Errorf("told %+v; sent %v and the picture %q", m.notes, w.sent, w.video)
	}

	m.Do(Order{Do: "start", Config: &Config{Instructions: "Be brief."}})
	m.Do(Order{Do: "text", Text: "open Notes"})
	m.state(Working)
	m.until("told", func() bool { return w.texts() == "open Notes" })
	if s := m.box.running(); s != "screen true mic false tap true" {
		t.Errorf("asked for, %s", s)
	}
	if n := m.count("offer"); n != 1 {
		t.Errorf("%d offers", n)
	}
	// Between the two it is ready, where what the user asks comes later than
	// the capture is up.
	var states []string
	m.mu.Lock()
	for _, n := range m.notes {
		if n.Note == "state" && n.State != Ready {
			states = append(states, n.State)
		}
	}
	m.mu.Unlock()
	if !slices.Equal(slices.Compact(states), []string{Connecting, Working}) {
		t.Errorf("it was said to be %v", states)
	}
}

// Asked for while it still connects, it is the same one that goes on.
func TestAheadStillConnecting(t *testing.T) {
	m := ahead(t, Config{})
	m.until("offered", func() bool { return m.count("offer") == 1 })
	m.Do(Order{Do: "start", Config: &Config{Voice: true}})
	m.state(Connecting)
	w := m.offers(1)
	m.created(w)
	m.state(Ready)
	m.until("listening", func() bool { return m.box.running() == "screen true mic true tap true" })
	if !m.last("state").Voice {
		t.Error("it doesn't listen")
	}
}

// It isn't begun before the screen is taken, whatever macOS takes for that:
// until then a capture that fails is tried again with the same words.
func TestAheadWaitsForTheCapture(t *testing.T) {
	short(t, &pictureIn, time.Millisecond)
	m := ahead(t, Config{})
	w := m.offers(1)
	m.created(w)
	hold := make(chan struct{})
	m.box.mu.Lock()
	m.box.opening = func(string) { <-hold }
	m.box.mu.Unlock()
	m.Do(Order{Do: "start", Config: &Config{}})
	m.Do(Order{Do: "text", Text: "open Notes"})
	time.Sleep(30 * time.Millisecond)
	if s := m.last("state").State; s != Connecting || w.texts() != "" {
		t.Errorf("%s, and told %q", s, w.texts())
	}
	close(hold)
	m.until("told", func() bool { return w.texts() == "open Notes" })
}

// One nobody asks for ends by itself, and says so to the client alone.
func TestAheadUnasked(t *testing.T) {
	short(t, &aheadFor, 30*time.Millisecond)
	m := ahead(t, Config{})
	w := m.offers(1)
	m.until("ended", func() bool { return m.count("ahead") == 1 })
	if w.mu.Lock(); !w.closed {
		t.Error("the connection is still open")
	}
	w.mu.Unlock()
	if n := m.last("ahead"); n.Error != "" || m.count("state") != 0 {
		t.Errorf("told %+v", m.notes)
	}
	m.Do(Order{Do: "start", Config: &Config{}})
	m.created(m.offers(2))
	m.state(Ready)
	time.Sleep(60 * time.Millisecond)
	if s := m.last("state").State; s != Ready {
		t.Errorf("the one asked for is %s", s)
	}
}

// Asked for as its time runs out, there is always one session, the one asked
// for.
func TestAheadAskedAtTheEnd(t *testing.T) {
	short(t, &aheadFor, time.Millisecond)
	for i := range 50 {
		m := ahead(t, Config{})
		time.Sleep(time.Duration(i%4) * 500 * time.Microsecond)
		m.Do(Order{Do: "start", Config: &Config{}})
		time.Sleep(3 * time.Millisecond)
		m.Engine.mu.Lock()
		on, s := m.gone != nil && m.ahead == nil, m.Engine.state
		m.Engine.mu.Unlock()
		if !on || s != Connecting {
			t.Fatalf("round %d: on %v, %s", i, on, s)
		}
	}
}

// Asked for as its connection breaks, it isn't the one that goes on.
func TestAheadAskedAsItBreaks(t *testing.T) {
	m := ahead(t, Config{})
	w := m.offers(1)
	m.created(w)
	m.life.Lock() // both wait for it, the start first
	go m.Do(Order{Do: "start", Config: &Config{}})
	time.Sleep(20 * time.Millisecond)
	go w.on.Down("the network went")
	m.until("broken", func() bool { m.Engine.mu.Lock(); defer m.Engine.mu.Unlock(); return m.Engine.ctx.Err() != nil })
	m.life.Unlock()
	m.created(m.offers(2))
	m.state(Ready)
}

// What the model was told as it connected has to be so still.
func TestAheadOfAnother(t *testing.T) {
	was := Config{Model: ModelDefault, Display: 1, Instructions: "Be brief.", Folder: "/tmp/a", Speed: Balanced}
	for name, c := range map[string]struct {
		change func(*Config)
		same   bool
	}{
		"the same":          {func(c *Config) {}, true},
		"one that is gone":  {func(c *Config) { c.Display = 7 }, true}, // the main one for it
		"the composer":      {func(c *Config) { c.Composer, c.Voice = []uint32{4}, true }, true},
		"another model":     {func(c *Config) { c.Model = ModelFastest }, false},
		"another display":   {func(c *Config) { c.Display = 2 }, false},
		"all displays":      {func(c *Config) { c.Display = 0 }, false},
		"other words":       {func(c *Config) { c.Instructions = "Be exact." }, false},
		"another folder":    {func(c *Config) { c.Folder = "/tmp/b" }, false},
		"another drawing":   {func(c *Config) { c.Drawing = []string{"none"} }, false},
		"one of the stills": {func(c *Config) { c.Model = "openai/gpt-6.2" }, false},
	} {
		t.Run(name, func(t *testing.T) {
			m := ahead(t, was)
			w := m.offers(1)
			m.created(w)
			next := was
			c.change(&next)
			m.Do(Order{Do: "start", Config: &next})
			if !c.same {
				m.until("a session of its own", func() bool { return m.count("offer") == 2 })
			}
			m.until("taken", func() bool { return len(m.box.shots()) == 1 })
			w.mu.Lock()
			defer w.mu.Unlock()
			if w.closed == c.same || m.count("offer") == 2 == c.same {
				t.Errorf("closed %v, %d offers", w.closed, m.count("offer"))
			}
		})
	}
	// and ahead again: the one there is stays, or is made way for
	m := ahead(t, was)
	m.offers(1)
	m.Do(Order{Do: "ahead", Config: &was})
	other := was
	other.Folder = "/tmp/b"
	m.Do(Order{Do: "ahead", Config: &other})
	m.offers(2)
	m.Do(Order{Do: "end"})
	if m.count("ahead") != 2 || m.count("state") != 0 {
		t.Errorf("told %+v", m.notes)
	}
}

// One that fails is nobody's trouble, and isn't tried again at once. The one
// asked for is.
func TestAheadFails(t *testing.T) {
	m := ahead(t, Config{})
	m.until("offered", func() bool { return m.count("offer") == 1 })
	m.Do(Order{Do: "answer", Status: 403, Body: `{"error":{"message":"no"}}`})
	m.until("over", func() bool { return m.count("ahead") == 1 })
	if m.last("ahead").Error == "" || m.count("state") != 0 {
		t.Errorf("told %+v", m.notes)
	}
	m.Do(Order{Do: "ahead", Config: &Config{}})
	m.pass(aheadAgain - time.Second)
	m.Do(Order{Do: "ahead", Config: &Config{}})
	if m.gone != nil {
		t.Error("tried again at once")
	}
	m.pass(time.Second)
	m.Do(Order{Do: "ahead", Config: &Config{}})
	m.until("offered", func() bool { return m.count("offer") == 2 })
	m.Do(Order{Do: "answer", Status: 403, Body: `{}`})
	m.until("over", func() bool { return m.count("ahead") == 2 })
	m.Do(Order{Do: "start", Config: &Config{}})
	m.until("offered", func() bool { return m.count("offer") == 3 })
}

// It asks macOS for nothing, and a model that is asked by its own requests
// has nothing to connect to.
func TestAheadOfNothing(t *testing.T) {
	for name, c := range map[string]struct {
		grants [3]Grant
		model  string
	}{
		"no screen":  {[3]Grant{NotAsked, Granted, NotAsked}, ""},
		"no pointer": {[3]Grant{Granted, NotAsked, NotAsked}, ""},
		"by stills":  {[3]Grant{Granted, Granted, NotAsked}, "openai/gpt-6.2"},
	} {
		p := newPlay(t)
		p.box.grants = c.grants
		p.Do(Order{Do: "ahead", Config: &Config{Model: c.model}})
		if p.gone != nil || p.box.grants != c.grants {
			t.Errorf("%s: connected, or asked macOS: %v", name, p.box.grants)
		}
	}
}

// A display that changes meanwhile begins nothing.
func TestAheadDisplayChanges(t *testing.T) {
	m := ahead(t, Config{})
	w := m.offers(1)
	m.created(w)
	m.box.arrange(Display{ID: 9, Main: true, Rect: Rect{0, 0, 800, 600}})
	m.Arranged()
	m.Do(Order{Do: "composer", IDs: []uint32{7}, On: true})
	if len(m.box.shots()) != 0 || len(w.sent) != 0 || m.box.hidden != nil {
		t.Errorf("%d captures, sent %v, hid %v", len(m.box.shots()), w.sent, m.box.hidden)
	}
	m.Do(Order{Do: "start", Config: &Config{}})
	m.until("one of that display", func() bool { return m.count("offer") == 2 && len(m.box.shots()) == 1 })
}

// The page hears of a session once it is asked for, and then has what was
// found out before: whose it is, and that half its week is gone.
func TestClientAhead(t *testing.T) {
	d := newDuo(t)
	d.used(70)
	seq := d.View().Seq
	d.order(Order{Do: "ahead", Config: &Config{}})
	d.until("the answer", d.wire.answered)
	d.until("a reading", func() bool { d.Client.mu.Lock(); defer d.Client.mu.Unlock(); return d.reading != nil })
	d.wire.on.Message([]byte(`{"type":"session.created","session":{"id":"s"}}`))
	if v := d.View(); v.Live() || v.Used >= 0 && v.Used == 70 {
		t.Errorf("told of it: %+v (from %d)", v, seq)
	}
	d.order(Order{Do: "start", Config: &Config{}})
	if v := d.View(); v.State != Connecting || v.Account != "one" {
		t.Errorf("begun as %+v", v)
	}
	d.order(Order{Do: "text", Text: "tidy the desktop"})
	d.state(Paused, "usage")
	time.Sleep(20 * time.Millisecond)
	if s := d.wire.texts(); s != "" {
		t.Errorf("sent %q", s)
	}
	d.order(Order{Do: "resume"})
	d.state(Working, "")
	d.until("the words", func() bool { return d.wire.texts() == "tidy the desktop" })
	if len(d.offers) != 1 {
		t.Errorf("%d offers", len(d.offers))
	}
	d.order(Order{Do: "end"})
	d.state(Ended, "")
}

// The screen that isn't answered as one connected ahead is asked for is had
// by a new process, with the words.
func TestClientAheadNoPicture(t *testing.T) {
	d := newDuo(t)
	d.order(Order{Do: "ahead", Config: &Config{}})
	d.until("the answer", d.wire.answered)
	d.wire.on.Message([]byte(`{"type":"session.created","session":{"id":"s"}}`))
	d.box.fails(errors.New("the screen didn't answer"))
	d.order(Order{Do: "start", Config: &Config{}})
	d.order(Order{Do: "text", Text: "open the door"})
	d.until("another", func() bool { d.mu.Lock(); defer d.mu.Unlock(); return len(d.offers) == 2 })
	d.until("the capture", func() bool { return len(d.box.shots()) == 1 })
	d.until("the task", func() bool {
		d.wire.on.Message([]byte(`{"type":"session.created","session":{"id":"s"}}`))
		return d.wire.texts() == "open the door"
	})
}

// With a session on, there is nothing to connect, and nothing to say again
// to the process that takes over from one whose screen didn't answer.
func TestClientAheadWhileLive(t *testing.T) {
	d := newDuo(t)
	d.order(Order{Do: "start", Config: &Config{}})
	d.order(Order{Do: "ahead", Config: &Config{}})
	d.Client.mu.Lock()
	defer d.Client.mu.Unlock()
	if len(d.early) != 1 {
		t.Errorf("kept %+v", d.early)
	}
}

// One that ends as its offer is being written is offered to nobody: told
// after the end, the offer had the gateway open a session no one was in.
func TestEndsBeforeItsOffer(t *testing.T) {
	for _, do := range []string{"ahead", "start"} {
		p := newPlay(t)
		ended := make(chan struct{})
		p.wire.made = func() {
			defer p.box.lock()()
			p.box.looked = func() { // the offer says what there is to see
				defer close(ended)
				if do == "start" {
					p.end("stop", nil)
					return
				}
				p.life.Lock()
				defer p.life.Unlock()
				p.unused(p.Engine.ahead)
			}
		}
		p.Do(Order{Do: do, Config: &Config{}})
		<-ended
		time.Sleep(20 * time.Millisecond)
		if n := p.last("offer"); n.Body != "" {
			t.Errorf("%s: offered after its end", do)
		}
		if n := p.last(map[string]string{"ahead": "ahead", "start": "state"}[do]); do == "ahead" && n.Note == "" || do == "start" && n.State != Ended {
			t.Errorf("%s: its end was told as %+v", do, n)
		}
	}
}

// One that ended by itself leaves nothing on, and nothing is said.
func TestClientAheadOver(t *testing.T) {
	short(t, &aheadFor, 20*time.Millisecond)
	d := newDuo(t)
	d.used(10)
	d.until("the end of it", func() bool {
		if d.offered() == 0 { // none yet, or it ended before its offer on a busy machine
			d.order(Order{Do: "ahead", Config: &Config{}})
			return false
		}
		d.Client.mu.Lock()
		defer d.Client.mu.Unlock()
		return d.over == nil
	})
	if v := d.View(); v.State != Idle || v.Error != "" {
		t.Errorf("told %+v", v)
	}
}

func (d *duo) offered() int { d.mu.Lock(); defer d.mu.Unlock(); return len(d.offers) }

// What a session connected ahead was offered with is no longer so: that one
// ends. One the user asked for in the same moment goes on.
func TestClientUnasked(t *testing.T) {
	d := newDuo(t)
	d.order(Order{Do: "unasked"})
	if d.spawns != 0 {
		t.Fatal("it started the engine")
	}
	d.used(10)
	d.order(Order{Do: "ahead", Config: &Config{}})
	reads := func(want bool) func() bool {
		return func() bool { d.Client.mu.Lock(); defer d.Client.mu.Unlock(); return (d.reading != nil) == want }
	}
	d.until("a reading", reads(true))
	d.order(Order{Do: "unasked"})
	d.until("the end of it", reads(false))
	d.order(Order{Do: "start", Config: &Config{}})
	d.order(Order{Do: "unasked"})
	d.order(Order{Do: "text", Text: "open the door"})
	d.until("another offer", func() bool { return d.offered() == 2 })
	d.until("the task", func() bool {
		d.wire.on.Message([]byte(`{"type":"session.created","session":{"id":"s"}}`))
		return d.wire.texts() == "open the door"
	})
	if v := d.View(); !v.Live() {
		t.Errorf("the session is %s", v.State)
	}
}
