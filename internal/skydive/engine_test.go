package skydive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// box is a Host that keeps what was asked of it.
type box struct {
	desk
	grants       [3]Grant
	screens      []Rect
	hidden       []uint32
	screen       bool
	mic          bool
	micErr       error
	tap          bool
	over         bool                          // the pointer is over the composer
	composer     Rect                          // or where that is
	wide         uint32                        // a window that is wherever the pointer is
	through      bool                          // it lets the pointer through
	deaf         bool                          // it never does
	pressed      int                           // how often the model's pointer got to the composer
	picture      func([]byte, bool, time.Time) // takes a whole picture when asked for one
	noScreen     []error                       // what the next captures fail with
	letGo        int
	opening      func(what string) // runs as the capture or the microphone opens
	asked        func()            // runs as macOS asks for the microphone
	looked       func()            // runs once, as the displays are asked for
	asks         int
	arranged     []Display // the displays, nil for the usual two
	rate         int       // the bitrate the capture was last started at
	stills       int       // how many pictures were asked for one by one
	still        func() ([]byte, time.Time, error)
	closer       func(Frame) ([]byte, time.Time, error)
	keys         int // how often a whole picture was asked for
	frame        Frame
	beside       []Thumb // with the picture, and with the last one taken closer
	besideCloser []Thumb
	reads        bool     // something aloud
	said         []string // all it was told to
	mute         error    // it has no voice
}

// only is the shot of a display that is the only one.
func only(r Rect) shot { return shot{Display: Display{Rect: r}, frame: FrameFor(r)} }

func (b *box) begins(what string) {
	defer b.lock()()
	if f := b.opening; f != nil {
		b.opening = nil
		b.desk.mu.Unlock()
		f(what)
		b.desk.mu.Lock()
	}
}

func (b *box) lock() func() { b.desk.mu.Lock(); return b.desk.mu.Unlock }

func (b *box) Displays() []Display {
	defer b.lock()()
	if f := b.looked; f != nil {
		b.looked = nil
		b.desk.mu.Unlock()
		f()
		b.desk.mu.Lock()
	}
	if b.arranged != nil {
		return slices.Clone(b.arranged)
	}
	return []Display{{ID: 1, Name: "Built-in", Main: true, Rect: Rect{0, 0, 1920, 1080}}, {ID: 2, Name: "Side", Rect: Rect{1920, 0, 1000, 2000}}}
}
func (b *box) Permission(p Permission, ask bool) Grant {
	defer b.lock()()
	if f := b.asked; ask && p == Microphone {
		if b.asks++; f != nil {
			b.desk.mu.Unlock()
			f()
			b.desk.mu.Lock()
		}
	}
	if ask && b.grants[p] == NotAsked {
		b.grants[p] = Granted
	}
	return b.grants[p]
}
func (b *box) StartScreen(d Display, f Frame, beside []Thumb, _, rate int, hide []uint32) error {
	b.begins("screen")
	defer b.lock()()
	b.rate = rate
	if len(b.noScreen) > 0 {
		err := b.noScreen[0]
		b.noScreen = b.noScreen[1:]
		return err
	}
	b.screens, b.screen, b.hidden = append(b.screens, d.Rect), true, hide
	b.frame, b.beside = f, beside
	return nil
}
func (b *box) StopScreen() { defer b.lock()(); b.screen = false }
func (b *box) Keyframe() {
	b.desk.mu.Lock()
	b.keys++
	f := b.picture
	b.desk.mu.Unlock()
	if f != nil {
		f(nil, true, time.Now())
	}
}
func (b *box) Bitrate(r int) { defer b.lock()(); b.rate = r }
func (b *box) Still(context.Context, time.Duration, time.Duration) ([]byte, time.Time, error) {
	b.desk.mu.Lock()
	b.stills++
	f := b.still
	b.desk.mu.Unlock()
	return f()
}
func (b *box) Inspect(f Frame, beside []Thumb) ([]byte, time.Time, error) {
	b.desk.mu.Lock()
	take := b.closer
	b.besideCloser = beside
	b.desk.mu.Unlock()
	return take(f)
}
func (b *box) taken() int        { defer b.lock()(); return b.stills }
func (b *box) Hide(ids []uint32) { defer b.lock()(); b.hidden = ids }
func (b *box) StartMic() error {
	b.begins("mic")
	defer b.lock()()
	b.mic = b.micErr == nil
	return b.micErr
}
func (b *box) StopMic() { defer b.lock()(); b.mic = false }
func (b *box) Speak(n int, text string) error {
	defer b.lock()()
	b.reads, b.said = true, append(b.said, text)
	return b.mute
}
func (b *box) Hush()           { defer b.lock()(); b.reads = false }
func (b *box) StartTap() error { defer b.lock()(); b.tap = true; return nil }
func (b *box) StopTap()        { defer b.lock()(); b.tap = false }
func (b *box) LetGo()          { defer b.lock()(); b.letGo++ }
func (b *box) Over(x, y float64, ids []uint32) bool {
	defer b.lock()()
	return b.over || b.composer.Contains(x, y) || b.wide != 0 && slices.Contains(ids, b.wide)
}
func (b *box) Under(x, y float64, ids []uint32) bool {
	over := b.Over(x, y, ids)
	defer b.lock()()
	return over && !b.through
}

// passes has the composer do as the engine says.
func (b *box) passes(on bool) { defer b.lock()(); b.through = on && !b.deaf }
func (b *box) gets(x, y float64) {
	if b.composer.W > 0 && b.Under(x, y, nil) {
		defer b.lock()()
		b.pressed++
	}
}
func (b *box) Button(s string, down bool, x, y float64, n int, m Mod) error {
	if down {
		b.gets(x, y)
	}
	return b.desk.Button(s, down, x, y, n, m)
}
func (b *box) Scroll(dx, dy float64, m Mod) error {
	b.gets(b.Cursor())
	return b.desk.Scroll(dx, dy, m)
}

func (b *box) arrange(ds ...Display)                 { defer b.lock()(); b.arranged = append([]Display{}, ds...) }
func (b *box) fails(with ...error)                   { defer b.lock()(); b.noScreen = with }
func (b *box) takes(f func([]byte, bool, time.Time)) { defer b.lock()(); b.picture = f }
func (b *box) shots() []Rect                         { defer b.lock()(); return slices.Clone(b.screens) }

func (b *box) running() string {
	defer b.lock()()
	return fmt.Sprintf("screen %v mic %v tap %v", b.screen, b.mic, b.tap)
}

// wire is a Link to a model the test plays.
type wire struct {
	on LinkEvents

	mu     sync.Mutex
	sent   []map[string]any
	video  string
	closed bool
	audio  string // each packet
	up     bool   // answered
	ending func() // runs as it is closed
	made   func() // runs as its offer is made
}

func (w *wire) Offer(context.Context) (string, error) {
	if w.made != nil {
		w.made()
	}
	return "v=0 offer", nil
}
func (w *wire) Answer(sdp string) error {
	if !strings.HasPrefix(sdp, "v=0 answer") {
		return fmt.Errorf("answered with %q", sdp)
	}
	w.on.Keyframe() // connected, as far as the engine sees
	w.mu.Lock()
	defer w.mu.Unlock()
	w.up = true
	return nil
}
func (w *wire) answered() bool { w.mu.Lock(); defer w.mu.Unlock(); return w.up }
func (w *wire) Send(b []byte) error {
	var v map[string]any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.sent = append(w.sent, v)
	return nil
}
func (w *wire) Video(b []byte, _ time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.video += string(b)
	return true
}
func (w *wire) Audio(b []byte, _ time.Time) { w.mu.Lock(); defer w.mu.Unlock(); w.audio += string(b) }
func (w *wire) heard() string               { w.mu.Lock(); defer w.mu.Unlock(); return w.audio }
func (w *wire) Close() {
	w.mu.Lock()
	w.closed = true
	f := w.ending
	w.mu.Unlock()
	if f != nil {
		f()
	}
}

func (w *wire) all(typ string) []map[string]any {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []map[string]any
	for _, v := range w.sent {
		if v["type"] == typ {
			out = append(out, v)
		}
	}
	return out
}

func (w *wire) texts() string {
	var out []string
	for _, v := range w.all("input.text.append") {
		out = append(out, v["text"].(string))
	}
	return strings.Join(out, "|")
}

// play is an engine with a session of the test's.
type play struct {
	*testing.T
	*Engine
	box  *box
	wire *wire

	mu    sync.Mutex
	at    time.Time
	notes []Note
	seq   int
}

func (p *play) clock() time.Time { p.mu.Lock(); defer p.mu.Unlock(); return p.at }
func (p *play) pass(d time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.at = p.at.Add(d)
}

func (p *play) last(note string) Note {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := len(p.notes) - 1; i >= 0; i-- {
		if p.notes[i].Note == note {
			return p.notes[i]
		}
	}
	return Note{}
}

// until waits for ok, which is about to be.
func (p *play) until(what string, ok func() bool) {
	p.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.Fatalf("not %s; notes %+v; did %q", what, p.notes, strings.Join(p.box.log, " "))
		}
	}
}

func (p *play) state(want string) {
	p.Helper()
	p.until(want, func() bool { return p.last("state").State == want })
}

// any says a note like that was given.
func (p *play) any(like func(Note) bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.ContainsFunc(p.notes, like)
}

func newPlay(t *testing.T) *play {
	p := &play{T: t, box: &box{grants: [3]Grant{Granted, Granted, NotAsked}}, wire: &wire{}, at: time.Unix(1_800_000_000, 0)}
	p.Engine = &Engine{Host: p.box, now: p.clock,
		NewLink: func(on LinkEvents) (Link, error) { p.wire.on = on; return p.wire, nil },
		Tell: func(n Note) {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.notes = append(p.notes, n)
			if n.Note == "through" {
				p.box.passes(n.On)
			}
		}}
	p.box.picture = p.Picture
	t.Cleanup(func() { p.end("", nil) })
	return p
}

func started(t *testing.T, c Config) *play {
	t.Helper()
	p := newPlay(t)
	p.Do(Order{Do: "start", Config: &c})
	p.until("offered", func() bool { return p.last("offer").Body != "" })
	p.Do(Order{Do: "answer", Status: 201, Body: `{"session":{"id":"s"},"transport":{"type":"webrtc","sdp":"v=0 answer"}}`})
	p.until("answered", p.wire.answered)
	p.wire.on.Message([]byte(`{"type":"session.created","session":{"id":"s"}}`))
	p.state(Ready)
	return p
}

// send has the model ask for commands it decided on seeing the picture of
// now, and returns their ids.
func (p *play) model(cmds ...string) []string { return p.modelAt(p.clock(), cmds...) }

// modelAt is that of the picture of at.
func (p *play) modelAt(at time.Time, cmds ...string) []string {
	var ups, ids []string
	for _, c := range cmds {
		p.seq++
		id := fmt.Sprintf("c%d", p.seq)
		ids = append(ids, id)
		ups = append(ups, fmt.Sprintf(`{"op":"ready","command_id":%q,"input_video_capture_ntp_ms":%f,"command":%s}`, id, unixMS(at)+ntpEpoch, c))
	}
	p.wire.on.Message([]byte(`{"type":"computer.commands","batch_seq":1,"updates":[` + strings.Join(ups, ",") + `]}`))
	return ids
}

// result is what the model was told came of id: "succeeded", or the code.
func (p *play) result(id string) string {
	p.Helper()
	var got string
	p.until("told of "+id, func() bool {
		for _, v := range p.wire.all("computer.command.results") {
			for _, r := range v["results"].([]any) {
				if r := r.(map[string]any); r["command_id"] == id {
					if got = r["status"].(string); got != "succeeded" {
						got = r["code"].(string)
					}
					return true
				}
			}
		}
		return false
	})
	return got
}

func TestSession(t *testing.T) {
	p := started(t, Config{Model: ModelFastest, Display: 1, Instructions: "Speak briefly.", Folder: "/tmp/x", Speed: Fast, Composer: []uint32{9}})
	body := p.last("offer").Body
	for _, want := range []string{ModelFastest, "Speak briefly.", "/tmp/x", "1280 by 720", "v=0 offer"} {
		if !strings.Contains(body, want) {
			t.Errorf("the offer lacks %q: %s", want, body)
		}
	}
	// what goes to the vendor doesn't name this app
	if strings.Contains(strings.ToLower(body), "magpie") {
		t.Errorf("the offer names magpie: %s", body)
	}
	if !slices.Equal(p.box.hidden, []uint32{9}) {
		t.Errorf("the composer is in the picture: %v", p.box.hidden)
	}
	p.Do(Order{Do: "text", Text: " Open Notes "})
	if got := p.wire.texts(); got != "Open Notes" {
		t.Errorf("said %q", got)
	}
	ids := p.model(`{"type":"computer.click","x":640,"y":360}`, `{"type":"computer.press","key":"nokey"}`)
	if a, b := p.result(ids[0]), p.result(ids[1]); a != "succeeded" || b != "unsupported_key" {
		t.Errorf("told %s, %s", a, b)
	}
	if got := p.box.take(); got != "left+1@960,540 left-1@960,540" {
		t.Errorf("did %q", got)
	}
	p.state(Working)
	p.wire.on.Message([]byte(`{"type":"computer.label.updated","label":"Opening Notes"}`))
	p.until("labelled", func() bool { return p.last("state").Label == "Opening Notes" })

	p.model(`{"type":"computer.hold","key":"shift"}`)
	p.until("holding", func() bool { return p.box.held() == 1 })
	p.Do(Order{Do: "end"})
	p.state(Ended)
	if p.box.held() != 0 || p.box.running() != "screen false mic false tap false" || !p.wire.closed || len(p.wire.all("session.close")) != 1 {
		t.Errorf("left behind: %v, %s, closed %v", p.box.down, p.box.running(), p.wire.closed)
	}
}

// The user's hand comes first: what the model decided before it is not
// done, nor anything while it moves, and then the model goes on.
func TestTakeover(t *testing.T) {
	p := started(t, Config{Speed: Fast})
	p.model(`{"type":"hold","key":"cmd"}`)
	p.until("holding", func() bool { return p.box.held() == 1 })
	before := p.clock()
	p.pass(100 * time.Millisecond)
	p.Input(UserInput{Kind: UserMoved, X: 5, Y: 5})
	p.state(Yielding)
	if p.box.held() != 0 {
		t.Error("a key stays held under the user's hand")
	}
	p.box.take()
	if got := p.result(p.model(`{"type":"click"}`)[0]); got != "user_input" {
		t.Errorf("a click while the user moves the mouse: %s", got)
	}
	// waiting and drawing go on meanwhile
	if got := p.result(p.model(`{"type":"line","x1":0,"y1":0,"x2":9,"y2":9}`)[0]); got != "succeeded" {
		t.Errorf("a drawing: %s", got)
	}
	p.pass(5 * time.Second)
	// one decided from a picture older than the user's move
	p.wire.on.Message([]byte(fmt.Sprintf(`{"type":"computer.commands","updates":[{"command_id":"old","input_video_capture_ntp_ms":%f,"command":{"type":"click"}}]}`, unixMS(before)+ntpEpoch)))
	if got := p.result("old"); got != "stale_context" {
		t.Errorf("a click decided before the takeover: %s", got)
	}
	p.box.take()
	if got := p.result(p.model(`{"type":"click"}`)[0]); got != "succeeded" || p.box.take() == "" {
		t.Errorf("once the user is done: %s", got)
	}
	p.until("back at work", func() bool { s := p.last("state").State; return s == Ready || s == Working })
	// what was there already is given up with the one being done
	ids := p.model(`{"type":"sleep","ms":20000}`, `{"type":"click"}`)
	p.state(Working)
	p.pass(100 * time.Millisecond)
	p.Input(UserInput{Kind: UserMoved, X: 6, Y: 6})
	if a, b := p.result(ids[0]), p.result(ids[1]); a != "user_input" || b != "user_input" {
		t.Errorf("given up: %s, %s", a, b)
	}
}

// The user's hand takes from the model only what it is at. In a game played by
// keys the model stopped, and let go of them all, at each nudge of the mouse.
func TestUserTakesWhatTheyAreAt(t *testing.T) {
	const (
		d     = `{"type":"hold","character":"d"}`
		shift = `{"type":"hold","key":"shift"}`
		left  = `{"type":"hold","button":"left"}`
		nap   = `{"type":"sleep","ms":300}`
		press = `{"type":"press","key":"left"}`
		click = `{"type":"click"}`
		move  = `{"type":"move","x":9,"y":9}`
	)
	for name, c := range map[string]struct {
		holds []string
		does  string // before and as the user steps in
		user  UserKind
		still int    // held after it
		first string // what came of the one being done,
		then  string // of the one decided on with it
		next  string // and of one decided on just after it
		do    string // which is this
		state string
	}{
		"the mouse moved, at keys":         {[]string{d}, press, UserMoved, 1, "succeeded", "succeeded", "succeeded", press, Working},
		"the wheel, at keys":               {[]string{d}, press, UserScrolled, 1, "succeeded", "succeeded", "succeeded", press, Working},
		"the mouse moved, then a click":    {[]string{d}, press, UserMoved, 1, "succeeded", "succeeded", "user_input", click, Working},
		"the mouse moved, shift held":      {[]string{shift, d}, press, UserMoved, 0, "user_input", "user_input", "user_input", press, Yielding},
		"a click of theirs, at keys":       {[]string{d}, press, UserClicked, 0, "user_input", "user_input", "user_input", press, Yielding},
		"a key of theirs, at keys":         {[]string{d}, press, UserTyped, 0, "user_input", "user_input", "user_input", press, Yielding},
		"a key of theirs, at a move":       {[]string{d}, move, UserTyped, 0, "succeeded", "succeeded", "succeeded", move, Working},
		"a key of theirs, then a click":    {[]string{d}, move, UserTyped, 0, "succeeded", "succeeded", "user_input", click, Working},
		"a key of theirs, at a click":      {[]string{d}, click, UserTyped, 0, "user_input", "user_input", "user_input", click, Yielding},
		"a key of theirs, a button held":   {[]string{left}, `{"type":"move","x":9,"y":9}`, UserTyped, 1, "succeeded", "succeeded", "user_input", press, Working},
		"the mouse moved, at the mouse":    {[]string{d}, click, UserMoved, 1, "user_input", "user_input", "user_input", click, Yielding},
		"the mouse moved, a button held":   {[]string{left}, `{"type":"move","x":9,"y":9}`, UserMoved, 0, "user_input", "user_input", "user_input", click, Yielding},
		"the mouse moved, keys afterwards": {nil, click, UserMoved, 0, "user_input", "user_input", "succeeded", press, Yielding},
	} {
		t.Run(name, func(t *testing.T) {
			p := started(t, Config{Speed: Fast})
			p.Do(Order{Do: "text", Text: "go"})
			for _, raw := range append(c.holds, c.does) {
				if got := p.result(p.model(raw)[0]); got != "succeeded" {
					t.Fatalf("%s: %s", raw, got)
				}
			}
			ids := p.model(nap, c.does)
			p.until("at it", func() bool { p.Engine.mu.Lock(); defer p.Engine.mu.Unlock(); return p.Engine.work != nil })
			p.pass(10 * time.Millisecond)
			p.Input(UserInput{Kind: c.user, X: 5, Y: 5})
			if n := p.box.held(); n != c.still {
				t.Errorf("%d held, want %d", n, c.still)
			}
			if got := p.last("state").State; got != c.state {
				t.Errorf("says it is %s, want %s", got, c.state)
			}
			// decided on by a picture from after it
			p.pass(10 * time.Millisecond)
			next := p.model(c.do)[0]
			if a, b := p.result(ids[0]), p.result(ids[1]); a != c.first || b != c.then {
				t.Errorf("came to %s, %s, want %s, %s", a, b, c.first, c.then)
			}
			if got := p.result(next); got != c.next {
				t.Errorf("the next came to %s, want %s", got, c.next)
			}
		})
	}
	// what it types is for the field it was to click first
	t.Run("a click refused", func(t *testing.T) {
		p := started(t, Config{Speed: Fast})
		p.result(p.model(press)[0])
		p.box.take()
		seen := p.clock()
		p.pass(10 * time.Millisecond)
		p.Input(UserInput{Kind: UserMoved, X: 5, Y: 5})
		p.pass(10 * time.Millisecond)
		ids := p.modelAt(seen, click, `{"type":"text","text":"rm"}`)
		if a, b := p.result(ids[0]), p.result(ids[1]); a != "stale_context" || b != "stale_context" || p.box.take() != "" {
			t.Errorf("came to %s, %s", a, b)
		}
	})
	t.Run("a click refused while they move it", func(t *testing.T) {
		p := started(t, Config{Speed: Fast})
		p.Input(UserInput{Kind: UserMoved, X: 5, Y: 5})
		p.pass(10 * time.Millisecond)
		seen := p.clock()
		p.pass(10 * time.Millisecond)
		ids := p.modelAt(seen, click, `{"type":"text","text":"rm"}`)
		if a, b := p.result(ids[0]), p.result(ids[1]); a != "user_input" || b != "user_input" || p.box.take() != "" {
			t.Errorf("came to %s, %s", a, b)
		}
	})
	t.Run("a wait given up", func(t *testing.T) {
		p := started(t, Config{Speed: Fast})
		p.result(p.model(click)[0])
		p.box.take()
		ids := p.model(nap, `{"type":"text","text":"rm"}`)
		p.until("at it", func() bool { p.Engine.mu.Lock(); defer p.Engine.mu.Unlock(); return p.Engine.work != nil })
		p.pass(10 * time.Millisecond)
		p.Input(UserInput{Kind: UserMoved, X: 5, Y: 5})
		if a, b := p.result(ids[0]), p.result(ids[1]); a != "user_input" || b != "user_input" || p.box.take() != "" {
			t.Errorf("came to %s, %s", a, b)
		}
	})
}

// What the user is writing isn't sent elsewhere by a click of the model's: it
// presses nothing until they have stopped for a while, in the composer too.
func TestNoPressAsTheyType(t *testing.T) {
	const click, text = `{"type":"click"}`, `{"type":"text","text":"rm"}`
	presses := []string{click, `{"type":"drag","x":9,"y":9}`, `{"type":"hold","button":"left"}`}
	moves := []string{`{"type":"move","x":9,"y":9}`, `{"type":"scroll","dy":10}`}
	key := UserInput{Kind: UserTyped, Code: 0}
	for _, composer := range []bool{false, true} {
		t.Run(fmt.Sprintf("in the composer %v", composer), func(t *testing.T) {
			p := started(t, Config{Speed: Fast, Composer: []uint32{9}})
			p.Do(Order{Do: "composer", On: composer})
			for _, raw := range presses {
				p.Input(key)
				p.pass(keyedRest - 2*time.Millisecond)
				seen := p.clock()
				p.pass(time.Millisecond)
				p.box.take()
				ids := p.modelAt(seen, raw, text)
				if a, b := p.result(ids[0]), p.result(ids[1]); a != "user_input" || b != "user_input" || p.box.take() != "" {
					t.Errorf("%s: %s, and the text after it %s", raw, a, b)
				}
				p.pass(time.Millisecond)
				if got := p.result(p.model(raw)[0]); got != "succeeded" {
					t.Errorf("%s once they stopped: %s", raw, got)
				}
				p.result(p.model(`{"type":"release"}`)[0])
			}
			p.Input(key)
			for _, raw := range moves {
				if got := p.result(p.model(raw)[0]); got != "succeeded" {
					t.Errorf("%s: %s", raw, got)
				}
			}
		})
	}
	t.Run("as it goes there", func(t *testing.T) {
		p := started(t, Config{Speed: Fast, Composer: []uint32{9}})
		p.Do(Order{Do: "composer", On: true})
		ids := p.model(`{"type":"click","x":500,"y":300,"speed":1}`)
		p.until("at it", func() bool { p.Engine.mu.Lock(); defer p.Engine.mu.Unlock(); return p.Engine.work != nil })
		p.Input(key)
		if got := p.result(ids[0]); got != "user_input" || strings.Contains(p.box.take(), "left") {
			t.Errorf("came to %s", got)
		}
	})
	// what they wrote is sent, or the keyboard is another app's again
	for name, done := range map[string]Order{
		"sent":      {Do: "text", Text: "go"},
		"let go of": {Do: "composer"},
	} {
		t.Run(name, func(t *testing.T) {
			p := started(t, Config{Speed: Fast, Composer: []uint32{9}})
			p.Do(Order{Do: "composer", On: true})
			p.Input(key)
			p.Do(done)
			if got := p.result(p.model(click)[0]); got != "succeeded" {
				t.Errorf("the model's first click: %s", got)
			}
		})
	}
}

// A button of the user's that is down keeps the model off until they let go,
// however still they hold it: its move would drag what they have elsewhere.
func TestUserHoldsAButton(t *testing.T) {
	p := started(t, Config{Speed: Fast})
	const move = `{"type":"move","x":9,"y":9}`
	p.Input(UserInput{Kind: UserClicked, X: 5, Y: 5})
	p.pass(3 * time.Second)
	for _, raw := range []string{move, `{"type":"press","key":"left"}`} {
		if got := p.result(p.model(raw)[0]); got != "user_input" {
			t.Errorf("%s with their button down: %s", raw, got)
		}
	}
	p.Input(UserInput{Kind: UserLetGo, X: 5, Y: 5})
	p.pass(UserLetGo.quiet() - time.Millisecond)
	if got := p.result(p.model(move)[0]); got != "user_input" {
		t.Errorf("at once: %s", got)
	}
	p.pass(time.Millisecond)
	if got := p.result(p.model(move)[0]); got != "succeeded" {
		t.Errorf("once they let go: %s", got)
	}
	// of a press the model was never kept off for
	p.Input(UserInput{Kind: UserLetGo, X: 5, Y: 5})
	if got := p.result(p.model(move)[0]); got != "succeeded" {
		t.Errorf("a button let go in the composer: %s", got)
	}
}

// The model is told of the user's own hand while they are at it: at what,
// since when, and not at every step of the pointer. One that was asked
// nothing isn't told what they do.
func TestUserAtHand(t *testing.T) {
	p := started(t, Config{Speed: Fast})
	var up atomic.Int64
	p.up = func() time.Duration { return time.Duration(up.Load()) * time.Millisecond }
	move := func() { p.Input(UserInput{Kind: UserMoved, X: 5, Y: 5}) }
	told := func(lines ...string) {
		t.Helper()
		var got map[string]any
		p.until("told "+strings.Join(lines, ", "), func() bool {
			all := p.wire.all("computer.input.nack")
			if len(all) > 0 {
				got = all[len(all)-1]
			}
			return len(all) > 0 && got["nack"] == "NACK user-input "+strings.Join(lines, "\nNACK user-input ")
		})
		if fmt.Sprint(got["held_modifiers"]) != "[]" {
			t.Errorf("%v", got)
		}
	}
	quiet := func(when string) {
		t.Helper()
		n := len(p.wire.all("computer.input.nack"))
		move()
		time.Sleep(2 * handTold)
		if len(p.wire.all("computer.input.nack")) != n {
			t.Errorf("told %s", when)
		}
	}
	up.Store(90_000)
	quiet("with nothing asked")
	p.pass(time.Second)
	p.Do(Order{Do: "text", Text: "go"})
	p.model(`{"type":"hold","key":"cmd"}`)
	p.until("holding", func() bool { return p.box.held() == 1 })
	up.Store(100_500)
	move()
	told("scope=pointer since=100.500000 latest=100.500000")
	up.Store(101_000)
	began := time.Now()
	for range 100 {
		move()
		time.Sleep(time.Millisecond)
	}
	p.Input(UserInput{Kind: UserClicked})
	told("scope=pointer since=100.500000 latest=101.000000", "scope=all since=101.000000 latest=101.000000")
	if n, d := len(p.wire.all("computer.input.nack")), time.Since(began); n > 3+int(d/handTold) {
		t.Errorf("told %d times in %v", n, d)
	}
	up.Store(102_300)
	p.Input(UserInput{Kind: UserScrolled})
	told("scope=pointer since=102.300000 latest=102.300000")
	up.Store(103_600)
	p.Input(UserInput{Kind: UserTyped})
	told("scope=keyboard since=103.600000 latest=103.600000")
	p.Do(Order{Do: "stop"})
	quiet("once it was stopped")
}

func TestComposerIsNoTakeover(t *testing.T) {
	p := started(t, Config{Speed: Fast, Composer: []uint32{9}})
	p.box.over = true
	p.Input(UserInput{Kind: UserClicked})
	if got := p.result(p.model(`{"type":"click"}`)[0]); got != "succeeded" {
		t.Errorf("after a click on the composer: %s", got)
	}
	p.Do(Order{Do: "composer", On: true})
	p.Input(UserInput{Kind: UserTyped, Code: 0})
	if got := p.result(p.model(`{"type":"scroll","dy":10}`)[0]); got != "succeeded" {
		t.Errorf("the pointer while a follow-up is typed: %s", got)
	}
	// but the model's keys mustn't land in what the user is writing
	for _, raw := range []string{`{"type":"text","text":"x"}`, `{"type":"hold","key":"a"}`, `{"type":"hold","character":"1"}`} {
		if got := p.result(p.model(raw)[0]); got != "user_input" || p.box.held() != 0 {
			t.Errorf("%s while a follow-up is typed: %s, %d held", raw, got, p.box.held())
		}
	}
}

// The composer's shadow is left out of the model's picture as it is, but the
// pointer goes through it: beside the composer the user is in another app.
func TestComposersShadow(t *testing.T) {
	p := started(t, Config{Speed: Fast, Composer: []uint32{9}, Shades: []uint32{10}})
	hides := func(want ...uint32) {
		t.Helper()
		defer p.box.lock()()
		if !slices.Equal(p.box.hidden, want) {
			t.Errorf("%v left out, not %v", p.box.hidden, want)
		}
	}
	hides(9, 10)
	p.Do(Order{Do: "composer", IDs: []uint32{9}, Shades: []uint32{11}})
	hides(9, 11)
	p.Do(Order{Do: "composer", On: true}) // only that it has the keyboard
	p.Do(Order{Do: "composer"})
	hides(9, 11)
	p.Do(Order{Do: "text", Text: "Open Notes"})
	p.state(Working)
	p.box.wide = 11
	p.Input(UserInput{Kind: UserClicked})
	p.state(Yielding)
}

// The composer is over the other apps and not in the model's picture: what the
// model does there gets to the app under it, and never to its buttons.
func TestReachesUnderTheComposer(t *testing.T) {
	const at = `"x":576,"y":328` // 960, 540 of the desktop
	under := func(t *testing.T, c Config) *play {
		c.Speed, c.Composer = Fast, []uint32{9}
		p := started(t, c)
		p.box.composer = Rect{900, 500, 300, 100}
		return p
	}
	through := func(p *play) bool { defer p.box.lock()(); return p.box.through }
	never := func(p *play) {
		p.Helper()
		defer p.box.lock()()
		if p.box.pressed != 0 {
			p.Errorf("the composer was pressed %d times", p.box.pressed)
		}
	}
	for name, c := range map[string]struct{ do, did string }{
		"a click":          {`{"type":"click",` + at + `}`, "left+1@960,540 left-1@960,540"},
		"a press held":     {`{"type":"hold","button":"left",` + at + `}`, "left+1@960,540"},
		"the wheel":        {`{"type":"scroll","dy":10,` + at + `}`, "scroll0,16"},
		"a drag that ends": {`{"type":"drag",` + at + `}`, "left+1@0,0 left-1@960,540"},
		"the pointer":      {`{"type":"move",` + at + `}`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			p := under(t, Config{})
			if got := p.result(p.model(c.do)[0]); got != "succeeded" {
				t.Fatal(got)
			}
			if got := p.box.take(); got != c.did {
				t.Errorf("did %q", got)
			}
			if !through(p) {
				t.Error("the composer took the pointer again with the model's there")
			}
			never(p)
		})
	}
	t.Run("where the pointer is already", func(t *testing.T) {
		p := under(t, Config{})
		p.box.x, p.box.y = 960, 540
		for _, c := range []string{`{"type":"click"}`, `{"type":"scroll","dy":10}`} {
			p.Do(Order{Do: "composer"}) // nothing new
			p.box.passes(false)         // as another window in its place is
			if got := p.result(p.model(c)[0]); got != "succeeded" {
				t.Errorf("%s: %s", c, got)
			}
		}
		never(p)
	})
	t.Run("elsewhere", func(t *testing.T) {
		p := under(t, Config{})
		p.result(p.model(`{"type":"click","x":10,"y":10}`)[0])
		if n := p.last("through"); n.Note != "" {
			t.Errorf("asked to let the pointer through: %+v", n)
		}
		p.result(p.model(`{"type":"click",` + at + `}`)[0])
		p.result(p.model(`{"type":"click","x":10,"y":10}`)[0])
		if through(p) {
			t.Error("it still lets the pointer through")
		}
		never(p)
	})
	t.Run("it doesn't", func(t *testing.T) {
		p := under(t, Config{})
		p.box.deaf = true
		ids := p.model(`{"type":"move",`+at+`}`, `{"type":"click"}`)
		if a, b := p.result(ids[0]), p.result(ids[1]); a != "execution_failed" || b != "execution_failed" {
			t.Errorf("%s, %s", a, b)
		}
		if got := p.box.take(); got != "" {
			t.Errorf("did %q", got)
		}
	})
	t.Run("in the picture", func(t *testing.T) {
		p := under(t, Config{SeeComposer: true})
		if got := p.result(p.model(`{"type":"click",` + at + `}`)[0]); got != "execution_failed" || p.box.take() != "" {
			t.Error(got)
		}
		if n := p.last("through"); n.Note != "" {
			t.Errorf("asked to let the pointer through: %+v", n)
		}
	})
	// the user has their buttons back at once
	for name, c := range map[string]struct {
		then func(*play)
		to   string
	}{
		"the user's hand": {func(p *play) { p.Input(UserInput{Kind: UserMoved, X: 961, Y: 540}) }, Yielding},
		"their click":     {func(p *play) { p.Input(UserInput{Kind: UserClicked, X: 960, Y: 540}) }, Yielding},
		"a stop":          {func(p *play) { p.Do(Order{Do: "stop"}) }, Paused},
		"a review":        {func(p *play) { p.model(`{"type":"confirm",` + at + `,"ms":20000}`) }, Reviewing},
		"the end":         {func(p *play) { p.Do(Order{Do: "end"}) }, Ended},
	} {
		t.Run(name, func(t *testing.T) {
			p := under(t, Config{})
			p.result(p.model(`{"type":"click",` + at + `}`)[0])
			if !through(p) {
				t.Fatal("it doesn't let the pointer through")
			}
			c.then(p)
			p.state(c.to)
			if through(p) {
				t.Error("it still lets the pointer through")
			}
			never(p)
		})
	}
	t.Run("given up as it is waited for", func(t *testing.T) {
		was := reachMost
		t.Cleanup(func() { reachMost = was })
		reachMost = time.Hour
		p := under(t, Config{})
		p.box.deaf = true
		id := p.model(`{"type":"click",` + at + `}`)[0]
		p.until("asked", func() bool { return p.last("through").On })
		p.Input(UserInput{Kind: UserMoved, X: 10, Y: 10})
		if got := p.result(id); got != "user_input" || p.box.take() != "" {
			t.Error(got)
		}
		if p.last("through").On {
			t.Error("it was left to let the pointer through")
		}
	})
}

func TestStop(t *testing.T) {
	esc := UserInput{Kind: UserTyped, Code: 53}
	for name, stop := range map[string]func(*play){
		"button":      func(p *play) { p.Do(Order{Do: "stop"}) },
		"Esc twice":   func(p *play) { p.Input(esc); p.pass(300 * time.Millisecond); p.Input(esc) },
		"Cmd+Shift+.": func(p *play) { p.Input(UserInput{Kind: UserTyped, Code: 47, Mods: ModCmd | ModShift}) },
	} {
		t.Run(name, func(t *testing.T) {
			p := started(t, Config{Speed: Fast})
			ids := p.model(`{"type":"sleep","ms":20000}`, `{"type":"click"}`)
			p.state(Working)
			began := time.Now()
			stop(p)
			p.state(Paused)
			if a, b := p.result(ids[0]), p.result(ids[1]); a != "user_input" || b != "user_input" {
				t.Errorf("stopped: %s, %s", a, b)
			}
			if d := time.Since(began); d > 10*time.Second {
				t.Errorf("stopping took %v", d)
			}
			if !strings.HasPrefix(p.wire.texts(), "Stop.") {
				t.Errorf("the model wasn't told: %q", p.wire.texts())
			}
			p.pass(time.Minute)
			if got := p.result(p.model(`{"type":"click"}`)[0]); got != "user_input" {
				t.Errorf("a click after the stop: %s", got)
			}
			if p.box.take() != "" {
				t.Error("something was done after the stop")
			}
			p.Do(Order{Do: "text", Text: "Now this"})
			p.pass(time.Second)
			if got := p.result(p.model(`{"type":"click"}`)[0]); got != "succeeded" {
				t.Errorf("after the user's next word: %s", got)
			}
		})
	}
	// What it decided on before the stop doesn't hold up what comes after,
	// long waits least of all.
	t.Run("what was waiting", func(t *testing.T) {
		p := started(t, Config{Speed: Fast})
		wait, draw := `{"type":"sleep","ms":20000}`, `{"type":"circle","center":[9,9],"radius":4}`
		old := p.model(wait, wait, draw)
		p.state(Working)
		began := time.Now()
		p.pass(time.Second)
		p.Do(Order{Do: "stop"})
		held := p.model(wait, draw)
		for _, id := range held {
			if got := p.result(id); got != "user_input" {
				t.Errorf("while it was stopped: %s", got)
			}
		}
		p.pass(time.Second)
		p.Do(Order{Do: "resume"})
		if got := p.result(p.model(`{"type":"click"}`)[0]); got != "succeeded" {
			t.Errorf("after it: %s", got)
		}
		for _, id := range old {
			if got := p.result(id); got != "user_input" {
				t.Errorf("from before it: %s", got)
			}
		}
		if d := time.Since(began); d > 10*time.Second {
			t.Errorf("the next thing was done after %v", d)
		}
	})
	t.Run("Esc twice slowly", func(t *testing.T) {
		p := started(t, Config{Speed: Fast})
		p.Input(esc)
		p.pass(1200 * time.Millisecond)
		p.Input(esc)
		if p.last("state").State == Paused {
			t.Error("two Escs 1.2 seconds apart stopped it")
		}
	})
}

// The server takes in only so many events telling of a failure at once, and
// what it refuses the model never knows.
func TestManyResults(t *testing.T) {
	p := started(t, Config{Speed: Fast})
	many := slices.Repeat([]string{`{"type":"sleep","ms":20000}`}, 59)
	ids := p.model(many...)
	p.state(Working)
	p.Do(Order{Do: "stop"})
	for _, id := range ids {
		if got := p.result(id); got != "user_input" {
			t.Fatalf("%s: %s", id, got)
		}
	}
	if n := len(p.wire.all("computer.command.results")); n > 6 {
		t.Errorf("told in %d events", n)
	}

	// what failed is told before the next is done, however long that takes
	p.Do(Order{Do: "resume"})
	p.pass(time.Second)
	ids = p.model(`{"type":"computer.press","key":"nokey"}`, `{"type":"sleep","ms":20000}`)
	if got := p.result(ids[0]); got != "unsupported_key" {
		t.Errorf("a key it hasn't: %s", got)
	}

	// more than are kept waiting at all
	before := len(p.wire.all("computer.command.results"))
	ids = p.model(slices.Repeat([]string{`{"type":"sleep","ms":20000}`}, 300)...)
	if got := p.result(ids[299]); got != "execution_failed" {
		t.Errorf("the last of too many: %s", got)
	}
	if n := len(p.wire.all("computer.command.results")) - before; n > 4 {
		t.Errorf("too many told in %d events", n)
	}
}

func TestReview(t *testing.T) {
	confirm := `{"type":"confirm","x":10,"y":10,"ms":20000}`
	p := started(t, Config{Speed: Fast})
	ids := p.model(confirm, `{"type":"click"}`)
	p.state(Reviewing)
	if n := p.last("review"); n.MS != 20000 {
		t.Errorf("shown for %v ms", n.MS)
	}
	p.Do(Order{Do: "approve"})
	if a, b := p.result(ids[0]), p.result(ids[1]); a != "succeeded" || b != "succeeded" {
		t.Errorf("let go on: %s, %s", a, b)
	}
	p.box.take()
	ids = p.model(confirm, `{"type":"click"}`)
	p.state(Reviewing)
	p.pass(time.Second)
	p.Do(Order{Do: "reject"})
	if a, b := p.result(ids[0]), p.result(ids[1]); a != "review_cancelled" || b != "review_cancelled" || p.box.take() != "" {
		t.Errorf("called off: %s, %s", a, b)
	}
	// left alone it goes on by itself
	if got := p.result(p.model(`{"type":"confirm","ms":30}`)[0]); got != "succeeded" {
		t.Errorf("left alone: %s", got)
	}
	if got := p.result(p.model(`{"type":"confirm","ms":0}`)[0]); got != "invalid_command" {
		t.Errorf("a review of no time: %s", got)
	}
}

func TestVoice(t *testing.T) {
	p := started(t, Config{})
	if p.box.grants[Microphone] != NotAsked {
		t.Fatal("the microphone was asked for before it was used")
	}
	listening := func(want bool) {
		t.Helper()
		p.until(fmt.Sprintf("listening %v", want), func() bool { return strings.Contains(p.box.running(), fmt.Sprintf("mic %v", want)) })
	}
	p.Do(Order{Do: "voice", On: true})
	listening(true)
	if s := p.last("state"); !s.Voice || s.Muted {
		t.Errorf("shown as %+v", s)
	}
	p.Do(Order{Do: "mute", On: true})
	listening(false)
	p.Do(Order{Do: "mute"})
	listening(true)
	// a pause for usage stops the listening too, which costs
	p.Do(Order{Do: "pause", Reason: "usage"})
	listening(false)
	if s := p.last("state"); s.State != Paused || s.Reason != "usage" {
		t.Errorf("paused as %+v", s)
	}
	p.Do(Order{Do: "resume"})
	listening(true)
	p.Do(Order{Do: "voice"})
	listening(false)

	func() { defer p.box.lock()(); p.box.grants[Microphone] = Denied }()
	p.Do(Order{Do: "voice", On: true})
	p.until("told of the microphone", func() bool { n := p.last("error"); return n.Reason == "permission" && n.Error == "microphone" })
	if p.last("state").Voice {
		t.Errorf("without leave: %+v", p.last("state"))
	}
}

// macOS's question about the microphone may stand for minutes: Stop is heard
// meanwhile, the question is asked once, and a yes after the stop opens
// nothing until the user goes on.
func TestMicrophoneQuestionStands(t *testing.T) {
	p := started(t, Config{Speed: Fast})
	answer := make(chan struct{})
	p.box.asked = func() { <-answer }
	did := make(chan struct{})
	go func() {
		defer close(did)
		p.Do(Order{Do: "voice", On: true})
		p.Do(Order{Do: "stop"})
		p.Do(Order{Do: "voice", On: true})
		p.Do(Order{Do: "stop"})
	}()
	select {
	case <-did:
	case <-time.After(20 * time.Second):
		close(answer)
		t.Fatal("nothing is heard while macOS asks")
	}
	p.state(Paused)
	close(answer)
	p.until("answered", func() bool { p.Engine.mu.Lock(); defer p.Engine.mu.Unlock(); return !p.asking })
	if s := p.box.running(); s != "screen true mic false tap true" {
		t.Errorf("stopped, and then allowed: %s", s)
	}
	if func() int { defer p.box.lock()(); return p.box.asks }() != 1 {
		t.Errorf("asked %d times at once", p.box.asks)
	}
	p.Do(Order{Do: "resume"})
	p.until("listening", func() bool { return p.box.running() == "screen true mic true tap true" })
}

func TestStartFails(t *testing.T) {
	t.Run("no leave", func(t *testing.T) {
		p := newPlay(t)
		p.box.grants[Accessibility] = Denied
		p.Do(Order{Do: "start", Config: &Config{}})
		p.state(Ended)
		if n := p.last("state"); n.Reason != "permission" || n.Error != "accessibility" || p.last("offer").Body != "" {
			t.Errorf("%+v", n)
		}
	})
	t.Run("refused", func(t *testing.T) {
		p := newPlay(t)
		p.Do(Order{Do: "start", Config: &Config{}})
		p.until("offered", func() bool { return p.last("offer").Body != "" })
		p.Do(Order{Do: "answer", Status: 403, Body: `{"detail":"Not on this plan"}`})
		p.state(Ended)
		if n := p.last("state"); n.Reason != "refused" || n.Error != "HTTP 403: Not on this plan" {
			t.Errorf("%+v", n)
		}
		if p.box.running() != "screen false mic false tap false" {
			t.Error(p.box.running())
		}
		// and another can be started after it
		p.Do(Order{Do: "start", Config: &Config{}})
		p.state(Connecting)
	})
}

// What the user says or does right behind the start counts, though nothing is
// connected yet.
func TestRightBehindTheStart(t *testing.T) {
	p := newPlay(t)
	hold := make(chan struct{})
	made := p.NewLink
	p.NewLink = func(on LinkEvents) (Link, error) { <-hold; return made(on) }
	p.Do(Order{Do: "start", Config: &Config{}})
	p.Do(Order{Do: "text", Text: "open Notes"})
	p.Do(Order{Do: "display", ID: 2})
	close(hold)
	p.until("offered", func() bool { return p.last("offer").Body != "" })
	p.Do(Order{Do: "answer", Status: 201, Body: `{"transport":{"sdp":"v=0 answer"}}`})
	p.until("answered", p.wire.answered)
	p.wire.on.Message([]byte(`{"type":"session.created"}`))
	p.until("told", func() bool { return strings.HasSuffix(p.wire.texts(), "open Notes") })
	if s := p.box.shots(); s[len(s)-1].X != 1920 {
		t.Errorf("shows %v, not the display chosen", s)
	}
}

// A task is about the screen, so it waits until the model was sent one.
func TestTaskWaitsForThePicture(t *testing.T) {
	p := newPlay(t)
	p.box.takes(nil)
	p.Do(Order{Do: "start", Config: &Config{}})
	p.Do(Order{Do: "text", Text: "open Notes"})
	p.until("offered", func() bool { return p.last("offer").Body != "" })
	p.Do(Order{Do: "answer", Status: 201, Body: `{"transport":{"sdp":"v=0 answer"}}`})
	p.until("answered", p.wire.answered)
	p.wire.on.Message([]byte(`{"type":"session.created"}`))
	p.Picture([]byte("a"), false, p.clock())
	time.Sleep(20 * time.Millisecond)
	if s := p.wire.texts(); s != "" || p.last("state").State != Connecting {
		t.Errorf("%s, and told %q before it was shown the screen", p.last("state").State, s)
	}
	p.Picture([]byte("A"), true, p.clock())
	p.state(Working)
	p.until("told", func() bool { return p.wire.texts() == "open Notes" })
	// it was never said to be ready for a task with one waiting
	if p.any(func(n Note) bool { return n.State == Ready }) {
		t.Error("ready for a task while it had one")
	}
}

// Nothing goes on seeing or hearing the user after a session that ended
// while that was opening.
func TestEndedWhileOpening(t *testing.T) {
	t.Run("the screen", func(t *testing.T) {
		p := newPlay(t)
		ended := make(chan struct{})
		p.box.opening = func(string) {
			go func() { p.Do(Order{Do: "end"}); close(ended) }()
			select {
			case <-ended: // it didn't wait for the capture
			case <-time.After(50 * time.Millisecond):
			}
		}
		p.Do(Order{Do: "start", Config: &Config{}})
		p.state(Ended)
		if p.last("offer").Body != "" {
			t.Error("a session was asked for after the end")
		}
		p.until("all off", func() bool { return len(p.box.shots()) == 1 && p.box.running() == "screen false mic false tap false" })
	})
	t.Run("the microphone", func(t *testing.T) {
		p := started(t, Config{})
		p.box.opening = func(string) {
			go p.Do(Order{Do: "end"})
			p.until("ending", func() bool { p.Engine.mu.Lock(); defer p.Engine.mu.Unlock(); return p.gone == nil })
		}
		p.Do(Order{Do: "voice", On: true})
		p.state(Ended)
		p.until("all off", func() bool { return p.box.running() == "screen false mic false tap false" })
	})
}

func TestUsageRunsOut(t *testing.T) {
	p := started(t, Config{})
	p.wire.on.Message([]byte(`{"type":"error","error":{"code":"rate_limit_exceeded","message":"Out of usage"}}`))
	p.state(Ended)
	if n := p.last("state"); n.Reason != "usage" || n.Error != "Out of usage" {
		t.Errorf("%+v", n)
	}
}

// What the window words by itself has a reason of its own, not just an error.
func TestLinkLost(t *testing.T) {
	p := started(t, Config{})
	p.wire.on.Down("ice failed")
	p.state(Ended)
	if n := p.last("state"); n.Reason != "connection" || n.Error != "ice failed" {
		t.Errorf("%+v", n)
	}
}

// A session paused for the user to come back to sends nothing of the screen;
// it goes on with a whole picture, as the ones between are missing. One that
// is stopped is the same.
func TestPausedShowsNoScreen(t *testing.T) {
	p := started(t, Config{})
	p.box.takes(nil) // the pictures are the test's
	p.Do(Order{Do: "text", Text: "go"})
	show := func(s string) {
		for _, c := range s {
			p.Picture([]byte(string(c)), c < 'a', p.clock())
		}
	}
	show("Aa")
	p.Do(Order{Do: "pause", Reason: "usage"})
	show("Bb")
	p.Do(Order{Do: "resume"})
	show("cDd")
	p.Do(Order{Do: "stop"})
	show("Ee")
	p.Do(Order{Do: "resume"})
	show("fGg")
	p.wire.mu.Lock()
	defer p.wire.mu.Unlock()
	if p.wire.video != "AaDdGg" {
		t.Errorf("sent %q", p.wire.video)
	}
}

// shows hands the engine the pictures of s, a capital being a whole one, and
// says which of them the model was sent.
func (p *play) shows(s string) string {
	p.wire.mu.Lock()
	p.wire.video = ""
	p.wire.mu.Unlock()
	for _, c := range s {
		p.Picture([]byte(string(c)), c < 'a', p.clock())
	}
	p.wire.mu.Lock()
	defer p.wire.mu.Unlock()
	return p.wire.video
}

// A session that is only open shows the model nothing of what the user does,
// and is ready all the same. What they ask for has a whole picture taken at
// once and waits for it, and the model's stop is the end of the looking.
func TestNothingAskedNothingShown(t *testing.T) {
	defer func(d time.Duration) { pictureIn = d }(pictureIn)
	pictureIn = time.Hour
	p := newPlay(t)
	var whole atomic.Int32 // pictures asked for
	p.box.takes(func([]byte, bool, time.Time) { whole.Add(1) })
	p.Do(Order{Do: "start", Config: &Config{Speed: Fast}})
	p.until("offered", func() bool { return p.last("offer").Body != "" })
	p.Do(Order{Do: "answer", Status: 201, Body: `{"transport":{"sdp":"v=0 answer"}}`})
	p.until("answered", p.wire.answered)
	p.wire.on.Message([]byte(`{"type":"session.created"}`))
	p.state(Ready)
	none := func(when string) {
		t.Helper()
		if got := p.shows("Aa"); got != "" || p.Watched() {
			t.Errorf("%s it is sent %q", when, got)
		}
	}
	ask := func(say string) {
		t.Helper()
		n := whole.Load()
		p.Do(Order{Do: "text", Text: say})
		if whole.Load() == n || strings.Contains(p.wire.texts(), say) {
			t.Errorf("%s: %d pictures asked for, told %q before one", say, whole.Load()-n, p.wire.texts())
		}
		if got := p.shows("bCd"); got != "Cd" {
			t.Errorf("%s: it is sent %q", say, got)
		}
		p.until("told", func() bool { return strings.HasSuffix(p.wire.texts(), say) })
	}
	stop := func(seen time.Time) {
		t.Helper()
		p.seq++
		id := fmt.Sprintf("c%d", p.seq)
		p.wire.on.Message(fmt.Appendf(nil, `{"type":"computer.commands","batch_seq":1,"updates":[{"op":"ready","command_id":%q,"input_video_capture_ntp_ms":%f,"command":{"type":"computer.stop"}}]}`, id, unixMS(seen)+ntpEpoch))
		if got := p.result(id); got != "succeeded" {
			t.Fatalf("its stop: %s", got)
		}
	}
	none("only open")
	ask("open Notes")
	if got := p.result(p.model(`{"type":"click"}`)[0]); got != "succeeded" {
		t.Error(got)
	}
	p.pass(time.Second)
	stop(p.clock())
	p.state(Ready)
	none("done")
	ask("and Mail")
	// it said that before it saw the user ask for more
	stop(p.clock().Add(-time.Second))
	stop(p.clock().Add(-time.Second)) // whatever the first did is done
	if got := p.shows("Ef"); got != "Ef" {
		t.Errorf("asked for more as it stopped, it is sent %q", got)
	}
	stop(p.clock())
	p.state(Ready)
	ask("and Maps") // with no picture between, as of a screen that stands still
	stop(p.clock())
	p.state(Ready)
	none("done again")
	// one that goes on by itself sees what it does
	n := whole.Load()
	if got := p.result(p.model(`{"type":"click"}`)[0]); got != "succeeded" || whole.Load() == n || p.shows("gHi") != "Hi" {
		t.Errorf("going on by itself: %s, %d pictures asked for", got, whole.Load()-n)
	}
}

// One that listens sees what the user talks about, and no longer than that.
func TestListeningIsShown(t *testing.T) {
	p := started(t, Config{Speed: Fast})
	is := func(want bool, when string) {
		t.Helper()
		if got := p.Watched(); got != want {
			t.Errorf("%s: shown %v", when, got)
		}
	}
	is(false, "only open")
	p.Do(Order{Do: "voice", On: true})
	is(true, "listening")
	if got := p.result(p.model(`{"type":"stop"}`)[0]); got != "succeeded" {
		t.Error(got)
	}
	p.state(Ready)
	is(true, "done, and still listening")
	p.Do(Order{Do: "mute", On: true})
	is(false, "muted")
	p.Do(Order{Do: "mute"})
	is(true, "not muted any more")
	p.model(`{"type":"sleep","ms":20000}`)
	p.state(Working)
	p.Do(Order{Do: "voice"})
	is(true, "at work on what it heard")

	p = started(t, Config{Voice: true})
	is(true, "opened with voice")
	p.Do(Order{Do: "voice"})
	is(false, "voice turned off")
	// "go on" is no task where there was none
	p.Do(Order{Do: "pause", Reason: "usage"})
	p.Do(Order{Do: "resume"})
	p.state(Ready)
	if s := p.wire.texts(); s != "" || p.Watched() {
		t.Errorf("told %q, shown %v", s, p.Watched())
	}
}

// A display chosen while nothing is asked is told of with the next task: a
// word by itself would begin one.
func TestDisplayChangesWhileNothingIsAsked(t *testing.T) {
	p := started(t, Config{Speed: Fast})
	p.Do(Order{Do: "display", ID: 2})
	p.until("taken", func() bool { return len(p.box.shots()) == 2 })
	p.Arranged() // waits for the change to be over
	if s := p.wire.texts(); s != "" {
		t.Errorf("told %q unasked", s)
	}
	p.Do(Order{Do: "text", Text: "go"})
	if s := p.wire.texts(); !strings.Contains(s, "640 by 1280.|go") {
		t.Errorf("told %q", s)
	}
}

// What the user says after a stop is about the screen as it is now, so it
// goes behind the picture of that; one that doesn't come holds it up for a
// second, not for good.
func TestWordsWaitForThePicture(t *testing.T) {
	p := started(t, Config{})
	p.box.takes(nil)
	p.Do(Order{Do: "stop"})
	p.Picture([]byte("A"), true, p.clock())
	p.Do(Order{Do: "text", Text: "this one"})
	p.Do(Order{Do: "text", Text: "and that"})
	p.Picture([]byte("b"), false, p.clock())
	time.Sleep(20 * time.Millisecond)
	if s := p.wire.texts(); s != "" {
		t.Errorf("told %q before the picture", s)
	}
	p.Picture([]byte("C"), true, p.clock())
	p.until("told in order", func() bool { return p.wire.texts() == "this one|and that" })
	p.Do(Order{Do: "stop"})
	p.Picture([]byte("D"), true, p.clock())
	p.Do(Order{Do: "text", Text: "no picture"})
	p.until("told without one", func() bool { return strings.HasSuffix(p.wire.texts(), "|no picture") })
}

// A task that was stopped before it was sent isn't sent with the next one.
func TestStoppedWhileConnecting(t *testing.T) {
	for say, want := range map[string]string{"open Mail": "open Mail", "": "open Notes"} {
		p := newPlay(t)
		p.Do(Order{Do: "start", Config: &Config{}})
		p.Do(Order{Do: "text", Text: "open Notes"})
		p.Do(Order{Do: "stop"})
		if say != "" {
			p.Do(Order{Do: "text", Text: say})
		} else {
			p.Do(Order{Do: "resume"})
		}
		p.until("offered", func() bool { return p.last("offer").Body != "" })
		p.Do(Order{Do: "answer", Status: 201, Body: `{"transport":{"sdp":"v=0 answer"}}`})
		p.until("answered", p.wire.answered)
		p.wire.on.Message([]byte(`{"type":"session.created"}`))
		p.until("told", func() bool { return p.wire.texts() != "" })
		if got := p.wire.texts(); got != want {
			t.Errorf("then %q: told %q, not %q", say, got, want)
		}
	}
}

// The far side's events come on the connection's own thread, which closing
// the connection waits for.
func TestBeginningMayEndIt(t *testing.T) {
	p := newPlay(t)
	p.Do(Order{Do: "start", Config: &Config{}})
	p.until("offered", func() bool { return p.last("offer").Body != "" })
	p.Do(Order{Do: "display", ID: 2})
	p.Do(Order{Do: "answer", Status: 201, Body: `{"transport":{"sdp":"v=0 answer"}}`})
	p.until("answered", p.wire.answered)
	p.box.fails(errors.New("no screen"))
	heard := make(chan struct{})
	p.wire.mu.Lock()
	p.wire.ending = func() {
		select {
		case <-heard:
		case <-time.After(5 * time.Second):
			t.Error("it closes the connection on the connection's thread")
		}
	}
	p.wire.mu.Unlock()
	p.wire.on.Message([]byte(`{"type":"session.created"}`))
	close(heard)
	p.state(Ended)
	if r := p.last("state").Reason; r != "capture" {
		t.Errorf("ended for %q", r)
	}
}

func TestStopStaysAStop(t *testing.T) {
	p := started(t, Config{})
	p.Do(Order{Do: "stop"})
	p.Do(Order{Do: "pause", Reason: "usage"})
	if n := p.last("state"); n.State != Paused || n.Reason != "stopped" {
		t.Errorf("%+v", n)
	}
}

// Nobody is to see the screen, or use it, once the user has locked it.
func TestAway(t *testing.T) {
	p := started(t, Config{Speed: Fast})
	p.model(`{"type":"hold","key":"cmd"}`)
	p.until("holding", func() bool { return p.box.held() == 1 })
	p.Away()
	p.state(Ended)
	if n := p.last("state"); n.Reason != "away" || p.box.held() != 0 || p.box.running() != "screen false mic false tap false" {
		t.Errorf("%+v, holding %d, %s", n, p.box.held(), p.box.running())
	}
}

func TestEndSaysWhy(t *testing.T) {
	p := started(t, Config{})
	p.Do(Order{Do: "end", Reason: "idle"})
	p.state(Ended)
	if r := p.last("state").Reason; r != "idle" {
		t.Errorf("ended for %q", r)
	}
}

func TestDrawingsCleared(t *testing.T) {
	p := started(t, Config{Speed: Fast})
	p.result(p.model(`{"type":"circle","center":[9,9],"radius":4}`)[0])
	p.box.take()
	p.until("shown", func() bool { return p.last("state").Shows })
	p.Cleared()
	p.until("gone", func() bool { return !p.last("state").Shows })
	if p.box.take() != "cleared" {
		t.Error("the drawings are still there")
	}
	if len(p.wire.all("annotations.clear")) != 0 {
		t.Error("sent an event the server answers with an error")
	}
}

func TestInkShown(t *testing.T) {
	p := started(t, Config{Speed: Fast})
	ink := func(raw string, shows bool) {
		t.Helper()
		if got := p.result(p.model(raw)[0]); got != "succeeded" {
			t.Errorf("%s: %s", raw, got)
		}
		p.until("told", func() bool { return p.last("state").Shows == shows })
	}
	ink(`{"type":"ink","tool":"eraser","points":["9,9"]}`, false)
	ink(`{"type":"ink","tool":"bg","gesture":"on","color":"red"}`, false)
	ink(`{"type":"ink","tool":"pen","points":["9,9","20,20"]}`, true)
	ink(`{"type":"ink","tool":"eraser","points":["9,9"]}`, true)
	ink(`{"type":"ink","tool":"selection","gesture":"copy"}`, true)
	ink(`{"type":"annotations.clear"}`, false)
	ink(`{"type":"ink","tool":"selection","gesture":"paste","points":["9,9"]}`, true)
	if got := p.box.take(); strings.Count(got, "draw(ink)") != 6 || !strings.Contains(got, "cleared") {
		t.Error(got)
	}
	if o := p.last("offer").Body; !strings.Contains(o, `"supported":["ink","annotations.clear"]`) {
		t.Errorf("offered %s", o)
	}
}

func TestOtherDisplay(t *testing.T) {
	p := started(t, Config{Speed: Fast})
	p.Do(Order{Do: "text", Text: "go"})
	p.Do(Order{Do: "display", ID: 2})
	p.until("told", func() bool { return strings.Contains(p.wire.texts(), "640 by 1280") })
	p.pass(time.Second)
	if got := p.result(p.model(`{"type":"click","x":320,"y":640}`)[0]); got != "succeeded" {
		t.Error(got)
	}
	if got := p.box.take(); !strings.Contains(got, "@2420,1000") {
		t.Errorf("clicked %s", got)
	}
}

// A display that changes under the session is taken again, or every click
// would be off; nothing is done by the old picture meanwhile.
func TestDisplaysChange(t *testing.T) {
	p := started(t, Config{Speed: Fast})
	click := func() string {
		p.pass(time.Second)
		if got := p.result(p.model(`{"type":"click","x":0,"y":0}`)[0]); got != "succeeded" {
			t.Error(got)
		}
		return p.box.take()
	}
	p.Do(Order{Do: "text", Text: "go"})
	p.Arranged()
	if n := len(p.box.shots()); n != 1 || p.wire.texts() != "go" {
		t.Errorf("nothing changed, and it was taken %d times and told %q", n, p.wire.texts())
	}
	// the other side is the main one now: this one is left of it, smaller
	side := Display{ID: 2, Name: "Side", Main: true, Rect: Rect{0, 0, 1000, 2000}}
	p.box.arrange(Display{ID: 1, Name: "Built-in", Rect: Rect{-1600, 0, 1600, 900}}, side)
	var during string
	p.box.opening = func(string) { during = p.result(p.model(`{"type":"click"}`)[0]) }
	p.box.take()
	p.Arranged()
	if during != "stale_context" {
		t.Errorf("a click by the old picture: %s", during)
	}
	if s := p.wire.texts(); !strings.HasPrefix(s, "go|The display changed.") {
		t.Errorf("told %q", s)
	}
	if got := click(); !strings.Contains(got, "@-1600,0") {
		t.Errorf("clicked %s", got)
	}
	if ds := p.last("status").Displays; len(ds) != 2 || ds[0].Rect.X != -1600 {
		t.Errorf("the window knows of %+v", ds)
	}
	p.box.arrange(side) // unplugged
	p.Arranged()
	if got := click(); !strings.Contains(got, "left+1@0,0") {
		t.Errorf("clicked %s", got)
	}
	p.box.arrange()
	p.Arranged()
	p.state(Ended)
	if r := p.last("state").Reason; r != "capture" {
		t.Errorf("ended for %q", r)
	}
}

// macOS may take seconds to start a display's picture.
func TestStopWhileTheDisplayChanges(t *testing.T) {
	p := started(t, Config{})
	opened := make(chan struct{})
	p.box.opening = func(string) { <-opened }
	did := make(chan struct{})
	go func() {
		defer close(did)
		p.Do(Order{Do: "display", ID: 2})
		p.Do(Order{Do: "stop"})
	}()
	select {
	case <-did:
	case <-time.After(20 * time.Second):
		t.Error("Stop waits for the picture")
	}
	close(opened)
	<-did
	p.state(Paused)
}

func TestNextBitrate(t *testing.T) {
	if b := nextBitrate(1_000_000, .2, 0); b >= 1_000_000 {
		t.Errorf("losing packets: %d", b)
	}
	if b := nextBitrate(1_000_000, 0, 2*time.Second); b >= 1_000_000 {
		t.Errorf("a slow link: %d", b)
	}
	if b := nextBitrate(1_000_000, 0, 100*time.Millisecond); b <= 1_000_000 {
		t.Errorf("a clear link: %d", b)
	}
	if nextBitrate(maxBitrate, 0, 0) != maxBitrate || nextBitrate(minBitrate, 1, 0) != minBitrate {
		t.Error("out of its bounds")
	}
}

// What the model is told beside the picture is about the user's screen and
// wishes, and names no product.
func TestContext(t *testing.T) {
	at := time.Date(2026, 12, 23, 15, 4, 0, 0, time.UTC)
	got := contextText(Config{Folder: "/Users/a/Desktop", Instructions: " Use British spelling. "}, only(Rect{0, 0, 1920, 1080}), at)
	for _, want := range []string{"Wednesday, December 23, 2026", "15:04 UTC", "1280 by 720", "/Users/a/Desktop", "Use British spelling.\n", "ask them with a label on the screen",
		"Pointer speed: balanced as", "balanced 5200 points a second, deliberate 2600"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if strings.Contains(strings.ToLower(got), "magpie") {
		t.Errorf("names magpie:\n%s", got)
	}
	if got := contextText(Config{}, only(Rect{0, 0, 16, 16}), at); strings.Contains(got, "folder") || strings.Contains(got, "instructions") || strings.Contains(got, "inspect") {
		t.Errorf("tells what the user never set:\n%s", got)
	}
}
