package skydive

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/skydive/turn"
)

// Display is one screen of the Mac.
type Display struct {
	ID   uint32 `json:"id"`
	Name string `json:"name"`
	Main bool   `json:"main"`
	Rect `json:"rect"`
	// Pixels is how many of its own a point of it has across, 0 where the
	// Mac can't take a picture by them (before macOS 14).
	Pixels float64 `json:"-"`
}

// Permission is one of the system's leaves the engine needs.
type Permission int

const (
	ScreenRecording Permission = iota
	Accessibility
	Microphone
)

// Grant is whether a Permission is given.
type Grant int

const (
	Denied Grant = iota
	Granted
	NotAsked
)

// UserKind is what the user did with the mouse or the keyboard.
type UserKind int

const (
	UserMoved UserKind = iota
	UserScrolled
	UserClicked // or drags: a button of theirs is down
	UserTyped
	UserLetGo // of the button
)

// quiet is how long the user's own input keeps the model off what it is with
// after it: it goes on for as long as they do, and what the model does next
// must have been decided on by a picture from after it anyway.
func (k UserKind) quiet() time.Duration {
	switch k {
	case UserClicked:
		return 5 * time.Second // till they let go, should that go unheard
	case UserTyped:
		return 500 * time.Millisecond // between two keys of theirs
	}
	return 250 * time.Millisecond
}

// Hands are what a hand can be at: the mouse, the keyboard or both. The user's
// takes from the model's only what it is at: a mouse nudged as the model plays
// by keys doesn't stop it.
type Hands uint8

const (
	OnMouse Hands = 1 << iota
	OnKeys

	onBoth = OnMouse | OnKeys
)

// takes is what the user is at by an input of theirs. A click may change what
// the keyboard writes to.
func (k UserKind) takes() Hands {
	switch k {
	case UserMoved, UserScrolled:
		return OnMouse
	case UserTyped:
		return OnKeys
	}
	return onBoth
}

// needs is what the model is at by a command of its own, 0 for one that
// touches neither or only ever lets go. A press may change what the user's
// keys write to, as theirs may the model's.
func needs(c Command) Hands {
	switch {
	case !acts(c) || letsGo(c):
		return 0
	case presses(c):
		return onBoth
	case mouse(c):
		return OnMouse
	case keyboard(c):
		return OnKeys
	}
	return onBoth
}

// keyedRest is how long after a key of the user's the model presses no button:
// longer than between two keys, as they stop to think in the middle of a
// sentence, and the rest of it would go where the model clicked.
const keyedRest = 1500 * time.Millisecond

// hand is when the user was last at the mouse or the keyboard, and until when
// the model is kept off it.
type hand struct{ last, quiet time.Time }

// UserInput is one input of the user's own, never the engine's.
type UserInput struct {
	Kind UserKind
	X, Y float64
	Code uint16
	Mods Mod
}

// Host is the computer the engine runs on.
type Host interface {
	Desktop
	Displays() []Display
	Permission(p Permission, ask bool) Grant
	// StartScreen tells the engine's Picture of each picture. At a bitrate
	// of 0 there is no video: Picture is told of a whole one being there,
	// with nothing in it, and Still gives them. beside are the displays in
	// f's strip.
	StartScreen(d Display, f Frame, beside []Thumb, fps, bitrate int, hide []uint32) error
	StopScreen()
	Keyframe()
	Bitrate(b int)
	Hide(windows []uint32)
	// Still is the screen as it is once nothing on it has changed for quiet
	// since the call, or after most: a JPEG of the frame's size. A change as
	// small as a text cursor's blink doesn't count.
	Still(ctx context.Context, quiet, most time.Duration) ([]byte, time.Time, error)
	// Inspect is the screen being taken as it is now, once and at f's size:
	// one whole picture of H.264 (Annex B), without the hidden windows.
	Inspect(f Frame, beside []Thumb) ([]byte, time.Time, error)
	StartMic() error
	StopMic()
	// Speak reads text out, in a voice of its language; the engine is told
	// by Played how loud it is and by Spoken, with n, that it is over. Hush
	// stops it, and of one that was stopped nothing more is told.
	Speak(n int, text string) error
	Hush()
	StartTap() error
	StopTap()
	// Over says one of windows is at x, y, and Under that it is the one a
	// click there goes to.
	Over(x, y float64, windows []uint32) bool
	Under(x, y float64, windows []uint32) bool
	// LetGo lets go of every key and mouse button that is down, whoever
	// holds it.
	LetGo()
}

// Link is the connection to the model.
type Link interface {
	Offer(ctx context.Context) (string, error)
	Answer(sdp string) error
	Send(b []byte) error
	Video(annexB []byte, at time.Time) bool // whether it went out
	Audio(opus []byte, at time.Time)
	Close()
}

// LinkEvents are what a Link tells the engine.
type LinkEvents struct {
	Open     func()
	Message  func(b []byte)
	Keyframe func()
	// Quality is what the far side last said of the picture's packets
	Quality func(lost float64, rtt time.Duration)
	Down    func(why string)
}

// Config is what a session is started with.
type Config struct {
	Model        string   `json:"model"`
	Speed        Speed    `json:"speed"`
	Display      uint32   `json:"display"` // 0 for all of them, one at a time
	Voice        bool     `json:"voice"`
	Muted        bool     `json:"muted,omitempty"` // the voice begins with the microphone off
	Instructions string   `json:"instructions"`
	Folder       string   `json:"folder"`
	SeeComposer  bool     `json:"seeComposer"`
	Composer     []uint32 `json:"composer"` // its windows
	Shades       []uint32 `json:"shades"`   // the ones drawn under them, which let the pointer through
	Drawing      []string `json:"drawing"`
	Trace        bool     `json:"trace"`
	// Speech is what the user speaks, for a model that takes words.
	Speech turn.Speech `json:"speech,omitzero"`
}

// Order is what the engine is told, one JSON line each.
type Order struct {
	Do     string   `json:"do"`
	Config *Config  `json:"config,omitempty"`
	Text   string   `json:"text,omitempty"`
	On     bool     `json:"on,omitempty"`
	Speed  Speed    `json:"speed,omitempty"`
	ID     uint32   `json:"id,omitempty"`
	IDs    []uint32 `json:"ids,omitempty"`
	Shades []uint32 `json:"shades,omitempty"`
	Status int      `json:"status,omitempty"`
	Body   string   `json:"body,omitempty"`
	Reason string   `json:"reason,omitempty"`
	Which  int      `json:"which,omitempty"`
}

// The states of a session.
const (
	Idle       = "idle"
	Connecting = "connecting"
	Ready      = "ready"
	Working    = "working"
	Yielding   = "yielding" // the user has the mouse or keyboard
	Reviewing  = "reviewing"
	Paused     = "paused"
	Ended      = "ended"
)

// Note is what the engine tells, one JSON line each.
type Note struct {
	Note     string    `json:"note"`
	State    string    `json:"state,omitempty"`
	Reason   string    `json:"reason,omitempty"`
	Error    string    `json:"error,omitempty"`
	Label    string    `json:"label,omitempty"`
	Voice    bool      `json:"voice,omitempty"`
	Muted    bool      `json:"muted,omitempty"`
	MS       float64   `json:"ms,omitempty"`
	Body     string    `json:"body,omitempty"`
	Displays []Display `json:"displays,omitempty"`
	Grants   []Grant   `json:"grants,omitempty"`
	Shows    bool      `json:"shows,omitempty"`
	On       bool      `json:"on,omitempty"`
	Event    string    `json:"event,omitempty"`
	Level    float64   `json:"level,omitempty"` // how loud the user is heard, 0 to 1
}

const (
	fps        = 15
	maxBitrate = 2_500_000
	minBitrate = 300_000
)

// Engine runs one session at a time.
type Engine struct {
	Host    Host
	NewLink func(LinkEvents) (Link, error)
	Tell    func(Note)

	now  func() time.Time     // for tests
	up   func() time.Duration // likewise
	wait time.Duration        // likewise, for inspectWait
	exec *Executor
	// tally counts for the client's record what is too much for a line each
	tally tally

	// life is held while a session begins or ends and while the capture is
	// turned on, so none is left on by a session that ended meanwhile; sound
	// is the same for the microphone. Both are taken before mu.
	life, sound sync.Mutex
	// reader is held while a reading begins or is stopped, before mu too.
	reader sync.Mutex
	// turn is held while the picture goes to another display, words while
	// the user's are sent, one after another. Both are taken before those.
	turn, words sync.Mutex

	mu        sync.Mutex
	cfg       Config
	link      Link
	shot      shot // what is in the picture
	state     string
	reason    string
	label     string
	created   bool // session.created was heard
	sees      bool // the screen is being taken
	seen      bool // a whole picture was sent
	begun     bool // both: the model has what it needs for a task
	open      bool // and the picture is of the right display: it is given it
	mic       bool // the microphone runs
	asking    bool // macOS asks the user for the microphone
	voice     bool
	muted     bool
	loud      float64       // what the window was told of the microphone last,
	loudAt    time.Duration // and when
	peak      float64       // the loudest since
	aloud     aloud         // what it says, read to the user
	readings  int           // how many there were
	deaf      bool          // nobody there writes down what the user says
	drawn     bool          // drawings are on the screen
	typing    bool          // the composer has the keyboard
	through   bool          // and lets the pointer through
	hold      string
	dark      bool               // no picture is sent until the next whole one
	closer    *closeUp           // sent for the model to look at closer, until the video goes on
	closeUps  []*closeUp         // those commands may be decided on by
	wanted    bool               // something was asked of the model, or it listens
	told      time.Time          // when it was last told what the user typed
	aside     string             // what it is to know once something is asked of it
	gone      context.CancelFunc // ends the session's goroutines
	ctx       context.Context
	work      context.CancelFunc // ends the command being done
	queue     chan Update
	turning   bool      // the picture is going to another display
	texts     []string  // typed and not sent yet
	turned    time.Time // since when the picture has been of what it is of
	barrier   time.Time
	halted    time.Time // when the user last stopped or paused it
	barrierBy string
	// what the user is at, as the model is told; when it last was, and that
	// it is about to be
	hands   [len(userScopes)]atHand
	handAt  time.Time
	handing bool
	taken   [2]hand   // the mouse, the keyboard
	pressed bool      // a button of theirs is down
	keyed   time.Time // when they last typed, in the composer too
	doing   Hands     // what the command being done needs
	presses bool      // it presses a button
	lately  Hands     // what the last one that needed any did
	lastEsc time.Time
	review  chan bool
	bitrate int
	stills  bool        // the model works in turns: it asks for each picture
	ahead   *unasked    // nil once the session was asked for
	aheadTo time.Time   // none is connected ahead before
	atTurn  bool        // it was asked for something and isn't done
	taking  atomic.Bool // one is being taken
	idle    *time.Timer
	settle  *time.Timer
	answer  chan Order
}

// unasked is a session connected before the user asked for one, so that they
// don't wait for it: they are at the composer. Nothing is seen of the screen
// or of the user meanwhile, and nobody is told of it. The next start takes it
// over; without one it ends by itself.
type unasked struct {
	cfg Config
	on  shot
	end *time.Timer
}

// aheadFor is how long one waits to be asked for, and aheadAgain how long
// none is tried after one that failed.
var (
	aheadFor   = time.Minute
	aheadAgain = 5 * time.Minute
)

// awake is how long the computer has been awake, the clock the model is told
// moments by.
func (e *Engine) awake() time.Duration {
	if e.up != nil {
		return e.up()
	}
	return uptime()
}

func (e *Engine) clock() time.Time {
	if e.now != nil {
		return e.now()
	}
	return time.Now()
}

// pictureIn is how long a task waits for the first whole picture.
var pictureIn = 2 * time.Second

// Do carries out one order.
func (e *Engine) Do(o Order) {
	switch o.Do {
	case "text", "voice", "mute", "stop", "pause", "resume", "approve", "reject":
		e.mu.Lock()
		none := e.ahead != nil
		e.mu.Unlock()
		if none {
			return // about a session, and to the user there is none
		}
	}
	switch o.Do {
	case "status":
		e.status()
	case "ask": // macOS's question may stand for as long as the user likes
		go func() {
			e.Host.Permission(Permission(o.Which), true)
			e.status()
		}()
	case "start":
		if o.Config != nil {
			e.start(*o.Config)
		}
	case "ahead":
		if o.Config != nil {
			e.connectAhead(*o.Config)
		}
	case "answer":
		e.mu.Lock()
		ch := e.answer
		e.mu.Unlock()
		if ch != nil {
			select {
			case ch <- o:
			default:
			}
		}
	case "text":
		e.text(o.Text, o.Reason)
	case "voice":
		e.setVoice(o.On)
	case "mute":
		e.setMuted(o.On)
	case "stop":
		e.stop()
	case "pause":
		e.pause(first(o.Reason, "user"))
	case "resume":
		e.resume(true)
	case "approve":
		e.reviewed(true)
	case "reject":
		e.reviewed(false)
	case "clear":
		e.clearDrawings()
	case "speed":
		e.mu.Lock()
		e.cfg.Speed = o.Speed
		e.mu.Unlock()
	case "display":
		e.setDisplay(o.ID)
	case "composer":
		e.composer(o.IDs, o.Shades, o.On)
	case "end":
		e.end(o.Reason, nil)
	case "letgo": // after an engine that ended with something held
		e.Host.LetGo()
	default:
		e.Tell(Note{Note: "error", Reason: "invalid_order", Error: "no order " + o.Do})
	}
}

func (e *Engine) status() {
	e.Tell(Note{Note: "status", Displays: e.Host.Displays(), Grants: []Grant{
		e.Host.Permission(ScreenRecording, false), e.Host.Permission(Accessibility, false), e.Host.Permission(Microphone, false)}})
}

// tellState says where the session is, with mu held.
func (e *Engine) tellState() {
	e.Tell(Note{Note: "state", State: e.state, Reason: e.reason, Label: e.label, Voice: e.voice, Muted: e.muted, Shows: e.drawn})
}

func (e *Engine) to(state, reason string) {
	if state != Working {
		e.solid()
	}
	if e.state == state && e.reason == reason {
		return
	}
	e.state, e.reason = state, reason
	e.tellState()
}

// toSee is what the model is to be shown now: display want or, with 0, all of
// them beginning with on.
func (e *Engine) toSee(want, on uint32) (shot, bool) { return shotOf(e.Host.Displays(), want, on) }

// thumbAt is the display whose small picture is at a point of the picture
// taken at seen, 0 for none there. in is false for a point of the screen.
func (e *Engine) thumbAt(seen time.Time, x, y float64) (id uint32, in bool) {
	f := e.frameAt(seen)
	if !f.InStrip(x, y) {
		return 0, false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	id, _ = e.shot.thumbAt(f, y)
	return id, true
}

// turnTo shows the model display id, as it asked by a click on its small
// picture.
func (e *Engine) turnTo(id uint32) error {
	e.look(id, "")
	e.mu.Lock()
	defer e.mu.Unlock()
	switch {
	case e.gone == nil:
		return errInterrupted
	case e.shot.ID != id:
		return fails("execution_failed", "that display is gone")
	}
	return nil
}

// sview is what each picture says of the displays, nil when only one is
// shown.
func (e *Engine) sview() []byte {
	e.mu.Lock()
	s := e.shot
	e.mu.Unlock()
	if s.all == nil {
		return nil
	}
	return s.sview(e.Host.Cursor())
}

func (e *Engine) hidden() []uint32 {
	if e.cfg.SeeComposer {
		return nil
	}
	return slices.Concat(e.cfg.Composer, e.cfg.Shades)
}

// contextText is what the model is told beside the picture.
func contextText(c Config, s shot, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Date: %s\nTime: %s\n", now.Format("Monday, January 2, 2006"), now.Format("15:04 MST"))
	switch {
	case !turn.ByStills(c.Model):
		b.WriteString("Coordinates are pixels in the image" + s.sizes() + "\n")
		speed := cmp.Or(c.Speed, Balanced)
		fmt.Fprintf(&b, "Pointer speed: %s as the session begins. `move X,Y` goes at it (balanced %.0f points a second, deliberate %.0f, fast at once) and `move X,Y SPEED` at SPEED points a second. For a straight drag, hold the button, send one timed move to where it ends, such as `move X,Y %.0f`, and release: the way there is filled in. Send several moves for a curve. Be quick in games and with other controls that don't wait.\n",
			speed, Balanced.rate(), Deliberate.rate(), Balanced.rate())
	case s.all != nil: // each still comes with its own size
		b.WriteString("This Mac has several displays and you see one at a time. The black strip at the right edge of the screenshot shows all of them small, the one you see with a red line around it: click another there to see that one and work on it.\n")
	}
	if c.Folder != "" {
		fmt.Fprintf(&b, "Default save folder: %s\n", c.Folder)
	}
	ask := "ask them with a label on the screen"
	if turn.ByStills(c.Model) {
		ask = "ask them"
	}
	fmt.Fprintf(&b, "Before sending a message, paying real money or permanently deleting something the user didn't plainly ask for, %s and wait for the answer. What only counts inside a game needs no asking.\n", ask)
	if own := strings.TrimSpace(c.Instructions); own != "" {
		fmt.Fprintf(&b, "User's custom instructions:\n%s\n", own)
	}
	return b.String()
}

// sizes says how large the pictures are, for the model to give points in, or
// which displays they are of where it is several.
func (s shot) sizes() string {
	if s.all != nil {
		return ".\n" + strings.TrimSuffix(s.list(), "\n")
	}
	f := s.frame
	out := fmt.Sprintf(", which is %d by %d.", f.W, f.H)
	if c, more := InspectFor(s.Display, f); more {
		out += fmt.Sprintf(" Screen %d×%d, inspect %d×%d.", f.W, f.H, c.W, c.H)
	}
	return out
}

// start begins a session and connects it on its own goroutine. The session
// is there when start returns: a text or a pause right behind it counts.
func (e *Engine) start(cfg Config) {
	e.life.Lock()
	defer e.life.Unlock()
	e.mu.Lock()
	on, ahead := e.gone != nil, e.ahead
	e.mu.Unlock()
	if on && ahead == nil {
		return // one session at a time
	}
	if on {
		if s, ok := e.toSee(cfg.Display, 0); ok && ahead.fits(cfg, s) && e.asked(cfg, s) {
			return
		}
		e.unused(ahead)
	}
	e.openSession(cfg, nil)
}

// connectAhead connects a session as cfg has it, for the start that is likely
// to come. It never asks the user for anything, and what goes wrong with it is
// left for that start to say.
func (e *Engine) connectAhead(cfg Config) {
	if turn.ByStills(cfg.Model) || e.Host.Permission(ScreenRecording, false) != Granted || e.Host.Permission(Accessibility, false) != Granted {
		return
	}
	s, ok := e.toSee(cfg.Display, 0)
	if !ok {
		return
	}
	e.life.Lock()
	defer e.life.Unlock()
	e.mu.Lock()
	on, ahead, early := e.gone != nil, e.ahead, e.clock().Before(e.aheadTo)
	e.mu.Unlock()
	if early || on && (ahead == nil || ahead.fits(cfg, s)) {
		return
	}
	if on {
		e.unused(ahead)
	}
	cfg.Voice = false
	u := &unasked{cfg: cfg, on: s}
	u.end = time.AfterFunc(aheadFor, func() {
		e.life.Lock()
		defer e.life.Unlock()
		e.unused(u)
	})
	e.openSession(cfg, u)
}

// fits says a session as cfg has it, of s, would be offered as u was.
func (u *unasked) fits(cfg Config, s shot) bool {
	told := func(c Config) string { return contextText(c, s, time.Time{}) }
	return u.on.same(s) && u.cfg.Model == cfg.Model && slices.Equal(u.cfg.Drawing, cfg.Drawing) && told(u.cfg) == told(cfg)
}

// asked has the session connected ahead be the one the user asks for, as cfg
// has it, with life held: from here on the screen is seen. It is false when
// that one is ending.
func (e *Engine) asked(cfg Config, s shot) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ctx.Err() != nil {
		return false
	}
	e.ahead.end.Stop()
	e.ahead = nil
	if cfg.Display != 0 {
		cfg.Display = s.ID
	}
	e.cfg, e.wanted = cfg, cfg.Voice
	e.fact("the connection made ahead is used")
	e.to(Connecting, "")
	ctx, rate := e.ctx, e.bitrate
	go func() {
		if err := e.see(ctx, s, rate); err != nil && ctx.Err() == nil {
			e.end("", err)
		}
	}()
	return true
}

// unused ends u with life held, unless it was asked for or has ended.
func (e *Engine) unused(u *unasked) {
	e.mu.Lock()
	ctx, gone, on := e.ctx, e.gone, e.gone != nil && e.ahead == u
	e.mu.Unlock()
	if on {
		gone()
		e.close(ctx, "", nil)
	}
}

// openSession begins a session with life held, ahead when it wasn't asked for
// yet.
func (e *Engine) openSession(cfg Config, ahead *unasked) {
	e.mu.Lock()
	ctx, gone := context.WithCancel(context.Background())
	e.ctx, e.gone, e.ahead = ctx, gone, ahead
	e.cfg, e.voice, e.muted = cfg, false, false
	e.created, e.sees, e.seen, e.begun, e.open = false, false, false, false, false
	e.hold, e.label, e.drawn, e.dark, e.turning = "", "", false, false, false
	e.hands, e.handing, e.handAt = [len(e.hands)]atHand{}, false, time.Time{}
	e.barrier, e.halted, e.bitrate = time.Time{}, time.Time{}, maxBitrate
	e.taken, e.pressed, e.doing, e.lately = [2]hand{}, false, 0, 0
	e.turned = time.Time{}
	e.atTurn, e.told, e.aside = false, time.Time{}, ""
	if e.stills = turn.ByStills(cfg.Model); e.stills {
		e.bitrate = 0
	}
	e.aloud, e.deaf = aloud{}, false
	e.wanted = e.stills || e.cfg.Voice
	e.tally.again(e.clock())
	e.queue = make(chan Update, 256)
	e.answer = make(chan Order, 1)
	answer := e.answer
	e.exec = &Executor{Desk: e.Host, now: e.now,
		Frame: e.frameAt,
		Thumb: e.thumbAt, Turn: e.turnTo, Reach: e.reach,
		Speed:   func() Speed { e.mu.Lock(); defer e.mu.Unlock(); return e.cfg.Speed },
		Allowed: e.allowed, Review: e.ask,
		Hangup: func() { go e.end("hangup", nil) },
	}
	if e.closer, e.closeUps = nil, nil; !e.stills {
		e.exec.Inspect = e.inspect
	}
	if ahead == nil {
		e.to(Connecting, "")
	}
	e.mu.Unlock()
	go func() {
		if err := e.connect(ctx, cfg, answer, ahead == nil); err != nil && ctx.Err() == nil {
			e.end("", err)
		}
	}()
}

// connect connects the session of ctx; asked is that the user asked for it,
// so that the screen is seen meanwhile.
func (e *Engine) connect(ctx context.Context, cfg Config, answer chan Order, asked bool) error {
	for _, p := range []struct {
		p    Permission
		name string
	}{{ScreenRecording, "screen"}, {Accessibility, "accessibility"}} {
		if e.Host.Permission(p.p, false) != Granted {
			return &CommandError{Code: "permission", Message: p.name}
		}
	}
	s, ok := e.toSee(cfg.Display, 0)
	if !ok {
		return errors.New("no display")
	}
	link, err := e.NewLink(LinkEvents{
		Message:  e.message,
		Keyframe: e.whole,
		Quality:  e.quality,
		Down:     func(why string) { go e.end("", &CommandError{Code: "connection", Message: why}) },
	})
	if err != nil {
		return err
	}
	e.mu.Lock()
	if ctx.Err() != nil {
		e.mu.Unlock()
		link.Close()
		return ctx.Err()
	}
	e.link, e.shot = link, s
	stills, rate := e.stills, e.bitrate
	if cfg.Display != 0 && e.cfg.Display == cfg.Display { // no other chosen since
		e.cfg.Display = s.ID // this one, whatever is plugged in later
	}
	e.mu.Unlock()
	e.showing(s)
	// the picture comes before the offer: a screen that can't be had costs
	// no session. None of it is sent until the connection is up
	if asked {
		if err := e.see(ctx, s, rate); err != nil {
			return err
		}
	}
	sdp, err := link.Offer(ctx)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return err
	}
	offer := Offer{Model: cfg.Model, Context: contextText(cfg, s, e.clock()), Drawing: cfg.Drawing, SDP: sdp, Speech: cfg.Speech,
		Inspect: !stills && slices.ContainsFunc(e.Host.Displays(), func(d Display) bool { return d.Pixels > 0 })}
	if offer.Drawing == nil && !stills {
		offer.Drawing = DrawingNames()
	}
	body := string(offer.Body())
	// told with mu held, so that the session's end is told after it: one
	// offered after its end is opened by the gateway for nobody
	e.mu.Lock()
	if err := ctx.Err(); err != nil {
		e.mu.Unlock()
		return err
	}
	e.Tell(Note{Note: "offer", Body: body})
	e.mu.Unlock()
	var o Order
	select {
	case o = <-answer:
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(40 * time.Second):
		return errors.New("the session wasn't answered in 40 seconds")
	}
	if o.Status/100 != 2 {
		return &CommandError{Code: "refused", Message: refusal(o.Status, o.Body)}
	}
	var a Answer
	if err := json.Unmarshal([]byte(o.Body), &a); err != nil || a.Transport.SDP == "" {
		return errors.New("the session's answer has no connection in it")
	}
	if err := link.Answer(a.Transport.SDP); err != nil {
		return err
	}
	if stills && !turn.Hears(a.Transport.SDP) {
		e.unheard()
	}
	go e.run(ctx)
	go func() {
		for t := time.NewTicker(tallyEvery); ; {
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
				e.count()
			}
		}
	}()
	select {
	case <-ctx.Done():
	case <-time.After(30 * time.Second):
		e.mu.Lock()
		up := e.created
		e.mu.Unlock()
		switch {
		case !up && stills:
			return &CommandError{Code: "connection", Message: "no connection in 30 seconds"}
		case !up:
			return &CommandError{Code: "connection", Message: "no connection in 30 seconds: UDP 3478 or TCP 443 to OpenAI must be open"}
		}
	}
	return nil
}

// see starts what the session is to know of this Mac: the picture, and when
// the user has the mouse or the keyboard.
func (e *Engine) see(ctx context.Context, s shot, rate int) error {
	if err := e.shoot(ctx, s, rate); err != nil {
		return &CommandError{Code: "capture", Message: err.Error()}
	}
	if err := e.living(ctx, e.Host.StartTap); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ctx == ctx {
		e.sees = true
		e.arrived()
	}
	return nil
}

// living turns something on for the session of ctx, unless that has ended.
func (e *Engine) living(ctx context.Context, on func() error) error {
	e.life.Lock()
	defer e.life.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	return on()
}

// shoot starts the picture as s has it.
func (e *Engine) shoot(ctx context.Context, s shot, rate int) error {
	hidden := func() []uint32 { e.mu.Lock(); defer e.mu.Unlock(); return e.hidden() }
	return e.living(ctx, func() error {
		hide := hidden()
		if err := e.Host.StartScreen(s.Display, s.frame, s.thumbs(s.frame), fps, rate, hide); err != nil {
			return err
		}
		if now := hidden(); !slices.Equal(now, hide) { // the composer opened meanwhile
			e.Host.Hide(now)
		}
		return nil
	})
}

// refusal is what the user reads of a session that wasn't given.
func refusal(status int, body string) string {
	var v struct {
		Error  json.RawMessage `json:"error"`
		Detail json.RawMessage `json:"detail"`
	}
	_ = json.Unmarshal([]byte(body), &v)
	var m struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(v.Error, &m)
	msg := first(m.Message, str(v.Error), str(v.Detail))
	if msg == "" {
		return fmt.Sprintf("HTTP %d", status)
	}
	return fmt.Sprintf("HTTP %d: %s", status, msg)
}

// letGo has the session do nothing more, and lets go of all it holds. It
// waits for nothing that is being opened.
func (e *Engine) letGo() context.Context {
	e.mu.Lock()
	ctx, gone, held := e.ctx, e.gone, e.exec
	e.mu.Unlock()
	if gone == nil {
		return nil
	}
	gone()
	_ = held.ReleaseAll()
	return ctx
}

// end closes the session: everything held is let go, the screen and the
// microphone are given back.
func (e *Engine) end(reason string, err error) {
	ctx := e.letGo() // first: what is being opened holds life
	if ctx == nil {
		return
	}
	e.life.Lock()
	defer e.life.Unlock()
	e.close(ctx, reason, err)
}

// close is end for the session of ctx, with life held.
func (e *Engine) close(ctx context.Context, reason string, err error) {
	e.mu.Lock()
	link, ahead := e.link, e.ahead
	if e.gone == nil || e.ctx != ctx { // over, or another session
		e.mu.Unlock()
		return
	}
	e.gone, e.link, e.work, e.answer, e.turning, e.ahead = nil, nil, nil, nil, false, nil
	e.drawn, e.label = false, ""
	e.solid()
	e.texts = nil
	for _, t := range []*time.Timer{e.idle, e.settle} {
		if t != nil {
			t.Stop()
		}
	}
	e.mu.Unlock()
	e.Host.StopTap()
	e.Host.StopScreen()
	e.stillMic()
	e.Host.ClearDrawings()
	if link != nil {
		_ = link.Send(CloseEvent())
		link.Close()
	}
	n := Note{Note: "state", State: Ended, Reason: reason}
	if err != nil {
		n.Error = err.Error()
		var ce *CommandError
		if errors.As(err, &ce) {
			n.Reason, n.Error = ce.Code, ce.Message
		} else if reason == "" {
			n.Reason = "error"
		}
	}
	e.count()
	if ahead != nil { // nobody waits for it
		ahead.end.Stop()
		if err != nil {
			e.mu.Lock()
			e.aheadTo = e.clock().Add(aheadAgain)
			e.mu.Unlock()
		}
		n.Note, n.State = "ahead", ""
		e.Tell(n)
		return
	}
	e.mu.Lock()
	e.state, e.reason = Ended, n.Reason
	e.mu.Unlock()
	e.Tell(n)
}

// Picture and Sound hand what the Mac captured to the link.
func (e *Engine) Picture(b []byte, key bool, at time.Time) {
	if l := e.linked(); l != nil && e.shared(key, at) {
		old := e.clock().Sub(at)
		if len(b) > 0 {
			now := e.awake()
			b = timed(b, at, now-old, now, e.sview())
		}
		went := len(b) == 0 || l.Video(b, at)
		e.tally.picture(len(b), key, went, old)
		if went && key {
			e.pictured()
			go e.say(false)
		}
	}
}

// pictured opens the session when it waited for the first whole picture.
func (e *Engine) pictured() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.seen {
		e.seen = true
		e.fact("the first whole picture was sent")
		e.arrived()
	}
}

// begin opens the session and gives the model what was typed meanwhile.
func (e *Engine) begin(ctx context.Context) (begun bool) {
	e.mu.Lock()
	if e.begun || e.gone == nil || e.ctx != ctx {
		e.mu.Unlock()
		return false
	}
	e.begun = true
	e.mu.Unlock()
	e.Arranged() // chosen, or changed, while it was connecting
	e.mu.Lock()
	if e.gone == nil || e.ctx != ctx {
		e.mu.Unlock()
		return false
	}
	e.open = true
	if !e.voice && e.cfg.Voice {
		e.voice, e.muted = true, e.cfg.Muted
	}
	if e.hold != "" { // paused while it was connecting: resume begins it
		e.mu.Unlock()
		return true
	}
	asked, listen := len(e.texts) > 0, e.voice && !e.muted
	if e.state = Ready; asked {
		e.state = Working
	}
	e.tellState()
	e.mu.Unlock()
	if asked {
		e.working()
	}
	if listen {
		e.listen()
	}
	e.say(false)
	return true
}

// say sends what the user typed. After a pause it waits for the first whole
// picture, since what they say is about the screen as it is now, though not
// for ever: anyway is that wait's end.
func (e *Engine) say(anyway bool) {
	e.words.Lock()
	defer e.words.Unlock()
	e.mu.Lock()
	if !e.open || e.gone == nil || e.hold != "" || len(e.texts) == 0 {
		e.mu.Unlock()
		return
	}
	if ctx := e.ctx; e.dark && !anyway {
		time.AfterFunc(time.Second, func() {
			if ctx.Err() == nil {
				e.say(true)
			}
		})
		e.mu.Unlock()
		return
	}
	texts := e.texts
	e.texts, e.atTurn, e.told = nil, e.stills, e.clock()
	e.mu.Unlock()
	for _, t := range texts {
		e.send(TextEvent(t))
	}
}

// shared says whether this picture is sent. After a time without any it goes
// on with the next whole one, and so it does after one the model asked to see
// closer.
func (e *Engine) shared(key bool, at time.Time) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	c := e.closer
	if c != nil && !c.over {
		return false
	}
	if e.watched() && key {
		e.dark = false
	}
	if c != nil && !e.dark {
		c.to, e.closer = at.UnixMilli(), nil
	}
	return !e.dark
}

// Watched says whether the model is to see the screen now. It isn't shown it
// while the session is paused or stopped, nor while nothing is asked of it: a
// window that is only open sends no picture of what the user does meanwhile.
func (e *Engine) Watched() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.watched()
}

// watched is that with mu held.
func (e *Engine) watched() bool {
	if e.hold == "" && e.wanted {
		return true
	}
	e.dark = true
	return false
}

// wake has the model see the screen from here on: something is asked of it.
func (e *Engine) wake() {
	e.mu.Lock()
	if e.gone == nil || e.wanted {
		e.mu.Unlock()
		return
	}
	e.wanted, e.dark = true, true
	e.fact("pictures go again")
	aside, on := e.aside, e.hold == ""
	e.aside = ""
	e.mu.Unlock()
	if aside != "" {
		e.send(TextEvent(aside))
	}
	if on {
		e.Host.Keyframe()
	}
}

// rest ends that, with mu held, unless there is still something it is to do
// or to hear. One that is shown pictures one by one asks for each itself.
func (e *Engine) rest() {
	if !e.stills && e.hold == "" && !e.listens() && len(e.texts) == 0 && e.state != Working && e.state != Yielding && e.state != Reviewing {
		if e.wanted {
			e.fact("no picture goes, as nothing is asked of it")
		}
		e.wanted = false
	}
}

// over is the model's stop: it is done with what it was asked, unless it said
// so before it saw the user ask for more.
func (e *Engine) over(seen time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.gone == nil || e.state != Working || len(e.queue) > 0 || len(e.texts) > 0 || seen.Before(e.told) {
		return
	}
	e.to(Ready, "")
	e.rest()
}

func (e *Engine) Sound(b []byte, at time.Time) {
	e.mu.Lock()
	l, goes := e.link, e.aloud.sound(heardSound{b, at, e.awake()})
	e.mu.Unlock()
	if l != nil {
		for _, s := range goes {
			l.Audio(s.b, s.at)
		}
	}
}

func (e *Engine) linked() Link {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.link
}

// Failed is the capture or the microphone giving up under way.
func (e *Engine) Failed(what int, why string) {
	if what == 1 { // the microphone changed: the new one is opened
		go func() {
			e.sound.Lock()
			e.mu.Lock()
			on := e.mic
			e.mu.Unlock()
			var err error
			if on {
				e.Host.StopMic()
				err = e.Host.StartMic()
			}
			e.sound.Unlock()
			if err != nil {
				e.micFailed(err)
			}
		}()
		return
	}
	go e.end("", &CommandError{Code: "capture", Message: why})
}

func (e *Engine) send(b []byte) {
	if l := e.linked(); l != nil {
		if err := l.Send(b); err != nil {
			go e.end("", &CommandError{Code: "connection", Message: err.Error()})
		}
	}
}

// message is one event from the model.
func (e *Engine) message(b []byte) {
	ev, err := ParseEvent(b)
	if err != nil {
		return
	}
	e.mu.Lock()
	trace, ahead := e.cfg.Trace, e.ahead != nil
	e.mu.Unlock()
	if trace && ev.Type != turn.HeardEvent { // the user's own words
		e.Tell(Note{Note: "trace", Event: ev.Type, Body: string(b)})
	}
	e.tally.event(ev.Type)
	if ahead && ev.Type != "session.created" && ev.Type != "session.closed" && ev.Type != "error" {
		return // it was shown nothing to say or do anything about
	}
	switch ev.Type {
	case "session.created":
		e.mu.Lock()
		if e.created || e.gone == nil {
			e.mu.Unlock()
			return
		}
		defer e.mu.Unlock()
		e.created = true
		e.fact("connected")
		e.arrived()
	case "session.closed":
		var err error
		if ev.Reason != "" && ev.Reason != "client_closed" {
			err = &CommandError{Code: "closed", Message: ev.Reason}
		}
		go e.end("closed", err)
	case "computer.commands":
		e.mu.Lock()
		q, ctx := e.queue, e.ctx
		e.mu.Unlock()
		var over []Result
		for _, u := range ev.Updates {
			if u.Preview {
				continue
			}
			if u.Seen.IsZero() {
				u.Seen = e.clock()
			}
			u.Got = e.clock()
			select {
			case q <- u:
			case <-ctx.Done():
				return
			default:
				over = append(over, ResultOf(u.ID, e.awake(), fails("execution_failed", "too many commands at once")))
			}
		}
		e.report(over)
	case "computer.inspect.started":
		e.inspected(ev.Seen)
	case "computer.label.updated":
		e.mu.Lock()
		if e.label != ev.Label {
			e.label = ev.Label
			e.tellState()
		}
		e.mu.Unlock()
	case turn.RequestEvent:
		r, err := turn.ParseRequest(b)
		if err != nil {
			return
		}
		go e.still(r)
	case turn.FinishedEvent:
		e.finished(turn.ParseFinished(b))
	case turn.HeardEvent:
		e.heard(ev.Text)
	case turn.UnheardEvent:
		e.Tell(Note{Note: "error", Reason: "unheard", Error: ev.Message})
	case "computer.safety.started":
		e.Tell(Note{Note: "safety", State: "started"})
	case "computer.safety.finished":
		e.Tell(Note{Note: "safety", State: "finished", Reason: ev.Outcome, Error: ev.Why})
	case "error":
		if ev.Code == "rate_limit_exceeded" {
			go e.end("", &CommandError{Code: "usage", Message: ev.Message})
			return
		}
		if !ahead {
			e.Tell(Note{Note: "error", Reason: ev.Code, Error: ev.Message})
		}
	}
}

// arrived begins the session, with mu held, once it was created and the
// screen is being taken. A task is about the screen: one that was given waits
// for the first whole picture, though not for ever.
func (e *Engine) arrived() {
	ctx := e.ctx
	switch {
	case !e.created || !e.sees:
	case e.seen || !e.wanted:
		// not here: this may be the connection's own thread, and what
		// begins may have to close it
		go e.begin(ctx)
	default:
		time.AfterFunc(pictureIn, func() {
			if e.begin(ctx) {
				e.say(true)
			}
		})
	}
}

// stillWait is the longest a picture asked for waits for the user's hand to
// be off the mouse and keyboard, and for a display that is changing.
const stillWait = 5 * time.Minute

// still gives the model the picture it asked for. While the user has the
// mouse or the keyboard it waits: what it would decide on that picture
// wouldn't be done. Paused, there is none.
func (e *Engine) still(r turn.Request) {
	e.mu.Lock()
	ctx := e.ctx
	live := e.gone != nil && e.stills
	e.mu.Unlock()
	if !live {
		return
	}
	tell := func(s turn.Still) {
		s.ID = r.ID
		for _, b := range s.Events() {
			if ctx.Err() != nil {
				return
			}
			e.send(b)
		}
	}
	if !e.taking.CompareAndSwap(false, true) {
		tell(turn.Still{Code: turn.Busy})
		return
	}
	defer e.taking.Store(false)
	for end := time.Now().Add(stillWait); ; {
		e.mu.Lock()
		theirs := e.theirs(onBoth)
		held, wait, turning, f := e.hold != "", theirs.quiet.Sub(e.clock()), e.turning, e.shot.frame
		e.mu.Unlock()
		if held {
			tell(turn.Still{Code: turn.Paused})
			return
		}
		if wait <= 0 && !turning {
			e.working()
			b, at, err := e.Host.Still(ctx, r.Quiet, r.Most)
			e.mu.Lock()
			same, ex := e.hold == "" && !e.turning && e.shot.frame == f, e.exec
			after := !at.Before(e.barrier) && !at.Before(e.theirs(onBoth).last)
			e.mu.Unlock()
			switch {
			case ctx.Err() != nil:
				return
			case err != nil && same:
				tell(turn.Still{Code: turn.Failure, Message: err.Error()})
				return
			case same && after:
				s := turn.Still{Width: f.W, Height: f.H, Type: turn.StillType, At: at, Data: b}
				if ex != nil {
					s.Held = ex.Down()
				}
				tell(s)
				return
			}
		}
		if time.Now().After(end) {
			tell(turn.Still{Code: turn.Failure, Message: "the user is using the computer"})
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(min(max(wait, 20*time.Millisecond), 500*time.Millisecond)):
		}
	}
}

// settled waits until nothing has changed for quiet since the call, or for
// most. still is how long nothing has, less than 0 with no picture yet.
func settled(ctx context.Context, quiet, most time.Duration, still func() time.Duration) error {
	begun := time.Now()
	for {
		same, past := still(), time.Since(begun)
		if same >= 0 && (min(same, past) >= quiet || past >= most) {
			return nil
		}
		if same < 0 && past >= max(most, 2*time.Second) {
			return errors.New("the screen gave no picture")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(15 * time.Millisecond):
		}
	}
}

// finished is the model being done with what it was asked, or waiting for
// the user: say is its words to them. What it still holds down is let go,
// as nothing would until its next task.
func (e *Engine) finished(say string) {
	e.mu.Lock()
	ex, live := e.exec, e.gone != nil && e.stills
	e.mu.Unlock()
	if !live {
		return
	}
	if ex != nil {
		_ = ex.ReleaseAll()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.gone == nil {
		return
	}
	if e.idle != nil {
		e.idle.Stop()
	}
	e.atTurn = false
	if e.label = say; e.state == Working || e.state == Yielding {
		e.state, e.reason = Ready, ""
	}
	e.tellState()
	e.readAloud(say)
}

// heard is what the user said, as it was understood: the window shows them,
// and the model is at it already.
func (e *Engine) heard(text string) {
	e.mu.Lock()
	if e.gone == nil || !e.stills || e.hold != "" || text == "" {
		e.mu.Unlock()
		return
	}
	e.label, e.atTurn, e.told = "“"+text+"”", true, e.clock()
	if e.state == Working {
		e.tellState()
	}
	e.mu.Unlock()
	e.hush() // it is of the last
	e.working()
}

// atOnce is how many results go in one event. The server confirms each event
// that tells of a failure and refuses more than about 35 not yet confirmed,
// and a refused one is lost: the 59 commands waiting when the user pressed
// Stop, told one by one, left the model not knowing of 23.
const atOnce = 16

// report tells the model what came of its commands.
func (e *Engine) report(done []Result) {
	var held []string
	if e.exec != nil {
		held = e.exec.Held()
	}
	for len(done) > 0 {
		n := min(len(done), atOnce)
		e.send(ResultsEvent(done[:n], held))
		done = done[n:]
	}
}

// run does the commands of ctx's session one after another. The next session
// may start before it is back, so what it uses is its own.
func (e *Engine) run(ctx context.Context) {
	e.mu.Lock()
	queue, exec := e.queue, e.exec
	mine := e.ctx == ctx
	e.mu.Unlock()
	if !mine {
		return
	}
	var done []Result // not told yet
	for {
		select {
		case <-ctx.Done():
			return
		case u := <-queue:
			wctx, cancel := context.WithCancel(ctx)
			e.mu.Lock()
			if e.ctx == ctx {
				e.work, e.doing, e.presses = cancel, e.need(u.Command), presses(u.Command)
				if n := needs(u.Command); n != 0 {
					e.lately = n
				}
			}
			e.mu.Unlock()
			// told before it is checked: a command refused still shows
			// that the model is at work
			may := e.allowed(u) == nil
			if may {
				if u.Command.Kind() != "stop" {
					e.wake() // it doesn't work blind
				}
				e.working()
				e.report(done) // this one may take its time
				done = nil
			}
			at := e.clock()
			err := exec.Run(wctx, u)
			cancel()
			e.did(u, at, err)
			e.mu.Lock()
			if ctx.Err() != nil {
				e.mu.Unlock()
				return
			}
			e.work, e.doing, e.presses = nil, 0, false
			if on, known := shows(u.Command); err == nil && known && on != e.drawn {
				e.drawn = on
				e.tellState()
			}
			trace := e.cfg.Trace
			e.mu.Unlock()
			if trace {
				s := "ok"
				if err != nil {
					s = err.Error()
				}
				e.Tell(Note{Note: "trace", Event: "done " + u.Command.Type, Body: s})
			}
			r := ResultOf(u.ID, e.awake(), err)
			if exec.beside {
				r.At = 0 // nothing was done on the screen at any moment
			}
			done = append(done, r)
			if err == nil || len(queue) == 0 || len(done) == atOnce {
				e.report(done)
				done = nil
			}
			if may && u.Command.Kind() == "stop" {
				e.over(u.Seen)
			}
		}
	}
}

// atWork is how long the model is shown at work after a task or a command.
// A task's first command came within 1.5 seconds and the longest pause inside
// one, a safety check, was 5.3.
const atWork = 6 * time.Second

// atWorkInTurns is the same for a model that says itself when it is done:
// only for one that never does.
const atWorkInTurns = 3 * time.Minute

// working shows the model at work, until it has sent nothing for a while.
func (e *Engine) working() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.hold != "" || e.state == Reviewing || e.gone == nil {
		return
	}
	e.to(Working, "")
	if e.idle != nil {
		e.idle.Stop()
	}
	wait := atWork
	if e.stills {
		wait = atWorkInTurns
	}
	e.idle = time.AfterFunc(wait, func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.state == Working && e.work == nil {
			e.to(Ready, "")
		}
	})
}

// theirs is the user's own hand on any of h: when they were last at it, and
// until when it is theirs.
func (e *Engine) theirs(h Hands) (out hand) {
	for i, t := range e.taken {
		if h&(1<<i) == 0 {
			continue
		}
		if t.last.After(out.last) {
			out.last = t.last
		}
		if t.quiet.After(out.quiet) {
			out.quiet = t.quiet
		}
	}
	return out
}

// need is what c needs of the mouse and keyboard as one of those the model
// says together: a wait or a closer look is part of what it was doing.
func (e *Engine) need(c Command) Hands {
	n := needs(c)
	if n != 0 || IsDrawing(c) {
		return n
	}
	return cmp.Or(e.lately, onBoth)
}

// allowed says why a command seen at t isn't done now. The user's hand
// comes first: what they are at, the mouse or the keyboard, is left to them,
// and nothing is done with it from a picture older than their last input.
func (e *Engine) allowed(u Update) error {
	c := u.Command
	e.mu.Lock()
	defer e.mu.Unlock()
	if letsGo(c) {
		return nil
	}
	if e.hold != "" {
		return fails(byUser, "paused by the user")
	}
	// one that was here already is given up for what the user did; one that
	// comes after it was decided on by a picture from before
	before := func(t time.Time, by string) error {
		if u.Got.After(t) {
			by = tooOld
		}
		return fails(by, "decided on before the user stepped in")
	}
	if u.Seen.Before(e.halted) {
		return before(e.halted, byUser)
	}
	if e.turning {
		return fails(tooOld, "the display is changing")
	}
	if (IsDrawing(c) || mouse(c)) && u.Seen.Before(e.turned) {
		return fails(tooOld, "decided on before the display changed")
	}
	// a wait decided on before the user's input is given up with the rest:
	// waited out, it would hold back what the model decides on next
	if !IsDrawing(c) && u.Seen.Before(e.barrier) {
		return before(e.barrier, e.barrierBy)
	}
	theirs, now := e.theirs(e.need(c)), e.clock()
	if !IsDrawing(c) && u.Seen.Before(theirs.last) || acts(c) && now.Before(theirs.quiet) ||
		presses(c) && now.Before(e.keyed.Add(keyedRest)) {
		// nor what it said with this one: the text for a field it couldn't
		// click would go wherever the keyboard is
		e.barrierBy = byUser
		if e.barrier = theirs.last; u.Seen.Before(e.barrier) {
			return before(e.barrier, byUser)
		}
		e.barrier = now
		return fails(byUser, "the user is using the computer")
	}
	if e.typing && keyboard(c) {
		return fails(byUser, "the user is typing")
	}
	return nil
}

// letsGo says a command only ever lets go.
func letsGo(c Command) bool {
	switch c.Kind() {
	case "release", "stop", "hangup", "clear", "confirm.cancel":
		return true
	}
	return false
}

// acts says a command that does more than let go touches the mouse or
// keyboard, which waiting, looking closer and drawing don't.
func acts(c Command) bool {
	k := c.Kind()
	return k != "sleep" && k != "wait" && k != "inspect" && !IsDrawing(c)
}

// presses says whether c presses a button, which may bring another window to
// the front.
func presses(c Command) bool {
	return mouse(c) && c.Kind() != "move" && c.Kind() != "scroll"
}

// mouse says whether c is for the pointer. One without a point is for where the
// pointer is.
func mouse(c Command) bool {
	switch c.Kind() {
	case "move", "click", "drag", "scroll":
		return true
	case "hold":
		return c.Key == "" && c.Character == ""
	}
	return false
}

func keyboard(c Command) bool {
	switch c.Kind() {
	case "press", "key", "hotkey", "text", "type":
		return true
	case "hold":
		return c.Key != "" || c.Character != ""
	}
	return false
}

// drop gives up what the model is doing and every command it decided on
// before now; code is what it is told.
func (e *Engine) drop(code string) {
	e.mu.Lock()
	e.barrier, e.barrierBy = e.clock(), code
	work, ex := e.work, e.exec
	e.mu.Unlock()
	if work != nil {
		work()
	}
	if ex != nil {
		ex.aimAt(0) // the pointer is where the user has it
		if ex.Holding() {
			_ = ex.ReleaseAll()
		}
	}
}

// yield gives up what the model is doing with what the user is at now, and
// lets go of what it holds of that.
func (e *Engine) yield(h Hands) {
	e.mu.Lock()
	work, ex := e.work, e.exec
	if e.doing&h == 0 {
		work = nil
	}
	if work != nil {
		e.barrier, e.barrierBy = e.clock(), byUser
	}
	e.mu.Unlock()
	if work != nil {
		work()
	}
	if ex != nil {
		if h&OnMouse != 0 {
			ex.aimAt(0) // the pointer is where the user has it
		}
		if ex.Holding() {
			_ = ex.LetGo(h)
		}
	}
}

// Input is the user's own mouse or keyboard.
func (e *Engine) Input(u UserInput) {
	e.mu.Lock()
	if e.gone == nil {
		e.mu.Unlock()
		return
	}
	now := e.clock()
	if u.Kind == UserTyped {
		if u.Code == namedKeys["escape"] {
			twice := now.Sub(e.lastEsc) < time.Second
			e.lastEsc = now
			if twice {
				e.lastEsc = time.Time{}
				e.mu.Unlock()
				e.stop()
				return
			}
		}
		if u.Code == namedKeys["period"] && u.Mods == ModCmd|ModShift {
			e.mu.Unlock()
			e.stop()
			return
		}
		e.keyed = now
		if e.typing { // into the composer
			var work context.CancelFunc
			if e.presses {
				work, e.barrier, e.barrierBy = e.work, now, byUser
			}
			e.mu.Unlock()
			if work != nil {
				work()
			}
			return
		}
	}
	windows := e.cfg.Composer
	// asked again only once the last input's quiet is half over: the
	// pointer sends hundreds a second
	takes, fresh := u.Kind.takes(), false
	if e.exec != nil && e.exec.heldMods() != 0 {
		takes = onBoth // their click would be one with it, and what the model presses next one without
	}
	for i, t := range e.taken {
		fresh = fresh || takes&(1<<i) != 0 && t.quiet.Sub(now) < u.Kind.quiet()/2
	}
	through := e.through // the model's pointer is there, and theirs with it
	if u.Kind == UserLetGo {
		if !e.pressed {
			e.mu.Unlock()
			return // of the composer's
		}
		fresh, e.pressed, e.taken = false, false, [2]hand{}
	}
	e.mu.Unlock()
	if u.Kind != UserTyped && fresh && !through && len(windows) > 0 && e.Host.Over(u.X, u.Y, windows) {
		return // the composer's own buttons
	}
	e.mu.Lock()
	e.pressed = e.pressed || u.Kind == UserClicked
	for i := range e.taken {
		if t := &e.taken[i]; takes&(1<<i) != 0 {
			t.last = now
			if q := now.Add(u.Kind.quiet()); q.After(t.quiet) {
				t.quiet = q
			}
		}
	}
	wait := e.theirs(onBoth).quiet.Sub(now)
	// one at the keyboard goes on while the user moves the mouse
	mine := cmp.Or(e.doing|e.lately, onBoth)
	busy := e.state == Working || e.state == Reviewing || e.work != nil || e.atTurn
	if busy && e.hold == "" && mine&takes != 0 {
		e.to(Yielding, "")
	}
	if e.state == Yielding {
		if e.settle != nil {
			e.settle.Stop()
		}
		e.settle = time.AfterFunc(wait, func() {
			e.mu.Lock()
			defer e.mu.Unlock()
			switch {
			case e.state == Yielding && e.atTurn: // it looks again now
				e.to(Working, "")
			case e.state == Yielding:
				e.to(Ready, "")
			}
		})
	}
	e.mu.Unlock()
	if fresh {
		e.yield(takes)
	}
	e.atHand(u.Kind)
}

// A user who does nothing for handRest isn't at it any more, and the model
// is told no oftener than every handTold that they are.
const (
	handRest = 1200 * time.Millisecond
	handTold = 100 * time.Millisecond
)

// atHand tells the model of a task that the user is using the computer, as
// they do: it needn't decide on what would be refused.
func (e *Engine) atHand(k UserKind) {
	switch k {
	case UserScrolled:
		k = UserMoved
	case UserLetGo:
		k = UserClicked
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.stills || !e.open || e.hold != "" || !e.wanted {
		return
	}
	now, h := e.awake(), &e.hands[k]
	if h.last == 0 || now-h.last > handRest {
		h.since = now
	}
	h.last = now
	if e.handing {
		return
	}
	e.handing = true
	ctx := e.ctx
	tell := func() {
		e.mu.Lock()
		if e.handing = false; e.ctx != ctx || e.gone == nil {
			e.mu.Unlock()
			return
		}
		at, held := e.hands, e.exec.Held()
		for i := range at {
			if e.awake()-at[i].last > handRest {
				at[i] = atHand{}
			}
		}
		e.handAt = e.clock()
		e.mu.Unlock()
		e.send(NackEvent(at, held))
	}
	time.AfterFunc(e.handAt.Add(handTold).Sub(e.clock()), tell)
}

// ask shows the user what is about to be done and waits the time the model
// gave. They may let it go on at once or call it off; doing nothing lets
// it go on, as the model said it would.
func (e *Engine) ask(ctx context.Context, c Command) error {
	ms := 5000.0
	if c.MS != nil {
		ms = *c.MS
	} else if c.Duration != nil {
		ms = *c.Duration
	}
	if !(ms > 0) || ms > 60000 {
		return fails("invalid_command", "a review's time is between 0 and 60 seconds")
	}
	ch := make(chan bool, 1)
	e.mu.Lock()
	e.review = ch
	e.to(Reviewing, "")
	e.Tell(Note{Note: "review", MS: ms})
	e.mu.Unlock()
	t := time.NewTimer(time.Duration(ms * float64(time.Millisecond)))
	defer t.Stop()
	ok := true
	select {
	case ok = <-ch:
	case <-t.C:
	case <-ctx.Done():
		ok = false
	}
	e.mu.Lock()
	e.review = nil
	if e.state == Reviewing {
		e.to(Working, "")
	}
	e.mu.Unlock()
	if !ok {
		e.mu.Lock()
		e.barrier, e.barrierBy = e.clock(), byReview
		e.mu.Unlock()
		return fails(byReview, "the user called it off")
	}
	return nil
}

func (e *Engine) reviewed(ok bool) {
	e.mu.Lock()
	ch := e.review
	e.mu.Unlock()
	if ch != nil {
		select {
		case ch <- ok:
		default:
		}
	}
}

func (e *Engine) text(s, hold string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return
	}
	if hold != "" {
		e.pause(hold)
	}
	e.wake()
	if hold == "" {
		e.resume(false)
	}
	e.mu.Lock()
	if e.gone == nil {
		e.mu.Unlock()
		return
	}
	e.texts, e.keyed = append(e.texts, s), time.Time{}
	if e.stills {
		e.label = "" // what it said of the last
	}
	open := e.open && hold == ""
	e.mu.Unlock()
	e.hush()
	if open {
		e.working()
		e.say(false)
	}
}

// stop ends what the model is doing now. The session goes on, and waits
// for the user's next word.
func (e *Engine) stop() {
	e.mu.Lock()
	if e.gone == nil || e.hold == "stopped" {
		e.mu.Unlock()
		return
	}
	busy := e.state == Working || e.state == Yielding || e.state == Reviewing || e.work != nil || e.atTurn
	e.hold, e.halted = "stopped", e.clock()
	e.atTurn = false // it is told, and waits
	e.to(Paused, "stopped")
	e.mu.Unlock()
	e.drop(byUser)
	if busy {
		e.send(TextEvent(turn.StopText))
	}
	e.stillMic()
}

// pause holds the model off until resume, and stops listening.
func (e *Engine) pause(reason string) {
	e.mu.Lock()
	if e.gone == nil || e.hold == "stopped" { // a stop is the stronger one
		e.mu.Unlock()
		return
	}
	e.hold, e.halted = reason, e.clock()
	e.atTurn = false // it is refused its next picture, and waits
	e.to(Paused, reason)
	e.mu.Unlock()
	e.drop(byUser)
	e.stillMic()
}

// resume lets the model go on. told says so to it as well, when the user
// only asked to go on and said nothing else. What was typed and not sent
// before a stop goes with that; anything else the user says is instead of it.
func (e *Engine) resume(told bool) {
	e.mu.Lock()
	was := e.hold
	if e.gone == nil || was == "" {
		e.mu.Unlock()
		return
	}
	e.hold = ""
	if was == "stopped" && !told {
		e.texts = nil
	}
	if e.open && told && len(e.texts) == 0 && e.wanted {
		e.texts = []string{turn.GoOnText}
	}
	asked := len(e.texts) > 0
	switch {
	case !e.open:
		e.to(Connecting, "")
	case !asked:
		e.to(Ready, "")
	}
	listen, open := e.voice && !e.muted, e.open
	e.mu.Unlock()
	if open && asked {
		e.working()
	}
	e.Host.Keyframe()
	if listen {
		e.listen()
	}
	e.say(false)
}

func (e *Engine) setVoice(on bool) {
	e.mu.Lock()
	if e.gone == nil {
		e.mu.Unlock()
		return
	}
	e.voice = on
	if on {
		e.muted = false
	}
	e.tellState()
	e.rest()
	e.mu.Unlock()
	if on {
		e.wake()
		e.resume(false)
		e.listen()
		return
	}
	e.stillMic()
}

func (e *Engine) setMuted(on bool) {
	e.mu.Lock()
	if e.gone == nil || !e.voice || e.muted == on {
		e.mu.Unlock()
		return
	}
	e.muted = on
	e.tellState()
	e.rest()
	e.mu.Unlock()
	if on {
		e.stillMic()
	} else {
		e.wake()
		e.listen()
	}
}

// listen opens the microphone, asking for leave the first time. Nothing
// waits for it: macOS's question stands until the user answers, and Stop is
// heard meanwhile.
func (e *Engine) listen() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.mic || e.asking || !e.listens() {
		return
	}
	e.asking = true
	go func() {
		e.mu.Lock()
		deaf := e.deaf
		e.mu.Unlock()
		may := !deaf && e.Host.Permission(Microphone, true) == Granted
		e.mu.Lock()
		e.asking = false
		on := e.listens()
		e.mu.Unlock()
		var err error
		switch {
		case !on: // muted, paused or ended meanwhile
		case deaf:
			err = errUnheard
		case may:
			err = e.openMic()
		default:
			err = &CommandError{Code: "permission", Message: "microphone"}
		}
		if err != nil {
			e.micFailed(err)
		}
	}()
}

// listens says the microphone is to be open now, with mu held.
func (e *Engine) listens() bool {
	return e.gone != nil && e.voice && !e.muted && e.hold == ""
}

func (e *Engine) openMic() error {
	e.sound.Lock()
	defer e.sound.Unlock()
	e.mu.Lock()
	open := e.listens() && !e.mic
	e.mu.Unlock()
	if !open {
		return nil
	}
	if err := e.Host.StartMic(); err != nil {
		return err
	}
	e.mu.Lock()
	e.mic = e.listens()
	keep := e.mic
	e.mu.Unlock()
	if !keep {
		e.Host.StopMic()
	}
	return nil
}

// errUnheard is a voice that would reach nobody: no model is there to write
// it down for one that only reads.
var errUnheard = &CommandError{Code: "unheard"}

// unheard is the session having nobody who hears.
func (e *Engine) unheard() {
	e.mu.Lock()
	e.deaf = true
	on := e.voice
	e.mu.Unlock()
	if on {
		e.stillMic()
		e.micFailed(errUnheard)
	}
}

// stillMic closes the microphone, and nothing is read to a user who doesn't
// talk.
func (e *Engine) stillMic() {
	e.hush()
	e.sound.Lock()
	defer e.sound.Unlock()
	e.mu.Lock()
	was := e.mic
	e.mic = false
	e.silent()
	e.mu.Unlock()
	if was {
		e.Host.StopMic()
	}
}

func (e *Engine) micFailed(err error) {
	e.mu.Lock()
	e.voice, e.mic = false, false
	e.silent()
	e.tellState()
	e.rest()
	e.mu.Unlock()
	n := Note{Note: "error", Reason: "microphone", Error: err.Error()}
	var ce *CommandError
	if errors.As(err, &ce) {
		n.Reason, n.Error = ce.Code, ce.Message
	}
	e.Tell(n)
}

// clearDrawings takes the model's drawings off the screen.
//
// The model isn't told: annotations.clear, by its name alone, is answered with
// invalid_event, and what else it holds isn't known. The next picture shows
// the screen without them.
func (e *Engine) clearDrawings() {
	e.Host.ClearDrawings()
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.drawn {
		e.drawn = false
		e.tellState()
	}
}

// Cleared is the X over the drawings.
func (e *Engine) Cleared() { go e.clearDrawings() }

// Arranged is the displays being others than they were, or elsewhere.
func (e *Engine) Arranged() {
	e.look(0, "The display changed.")
	e.status()
}

// Away is the user gone from this Mac's screen: it is locked, it sleeps or it
// is another user's. The session ends, for its picture would be of that.
func (e *Engine) Away() { go e.end("away", nil) }

// setDisplay shows the model another display. It doesn't wait for the
// picture, which macOS may take seconds to start: Stop is heard meanwhile.
func (e *Engine) setDisplay(id uint32) {
	e.mu.Lock()
	e.cfg.Display = id
	e.mu.Unlock()
	go e.look(0, "You now see another display.")
}

// look takes the picture again when it isn't of what it is to be of, or that
// is elsewhere now, by which every click would be off. told is what the model
// is told of it, and to the display it chose itself, 0 for none: then it
// knows, and what it is doing goes on.
func (e *Engine) look(to uint32, told string) {
	e.turn.Lock()
	defer e.turn.Unlock()
	e.mu.Lock()
	want, was := e.cfg.Display, e.shot
	begun, ctx, rate := e.begun && e.gone != nil, e.ctx, e.bitrate
	e.mu.Unlock()
	if !begun {
		return // begin comes here then
	}
	s, ok := e.toSee(want, cmp.Or(to, was.ID))
	if ok && s.same(was) {
		return
	}
	fail := func(why string) {
		if ctx.Err() == nil {
			e.end("", &CommandError{Code: "capture", Message: why})
		}
	}
	if !ok {
		fail("no display")
		return
	}
	e.mu.Lock()
	if e.ctx != ctx || e.gone == nil {
		e.mu.Unlock()
		return
	}
	if want != 0 && e.cfg.Display == want {
		e.cfg.Display = s.ID
	}
	e.turning = true // no click lands by the old picture
	e.mu.Unlock()
	if to == 0 {
		e.drop(tooOld)
	}
	e.Host.ClearDrawings()
	// every picture from here on is the new one's
	if e.living(ctx, func() error { e.Host.StopScreen(); return nil }) != nil {
		return
	}
	e.mu.Lock()
	if e.ctx != ctx || e.gone == nil {
		e.mu.Unlock()
		return
	}
	e.shot, e.turned = s, e.clock()
	e.closer, e.closeUps = nil, nil // of the one before
	if to == 0 {
		e.barrier = e.turned
	}
	e.mu.Unlock()
	if err := e.shoot(ctx, s, rate); err != nil {
		fail(err.Error())
		return
	}
	e.mu.Lock()
	if e.ctx != ctx || e.gone == nil {
		e.mu.Unlock()
		return
	}
	e.drawn, e.turning = false, false
	stills := e.stills
	if told != "" {
		told += " Coordinates are pixels in its image" + s.sizes()
		if !e.wanted {
			e.aside = told
			told = ""
		}
	}
	e.mu.Unlock()
	e.showing(s)
	if stills || told == "" {
		return // the next picture says it; a word here would begin a turn
	}
	e.send(TextEvent(told))
}

// composer says which windows are the client's own and whether one has the
// keyboard.
func (e *Engine) composer(ids, shades []uint32, typing bool) {
	e.mu.Lock()
	same := slices.Equal(ids, e.cfg.Composer) && slices.Equal(shades, e.cfg.Shades)
	if ids != nil {
		e.cfg.Composer, e.cfg.Shades = ids, shades
	}
	if e.typing && !typing {
		e.keyed = time.Time{} // they wrote it, and the keyboard is elsewhere
	}
	e.typing = typing
	hide, on := e.hidden(), e.link != nil && e.ahead == nil
	e.mu.Unlock()
	if !same && ids != nil && on {
		e.Host.Hide(hide)
	}
}

// reachMost is how long the composer is given to let the pointer through. It
// takes it a few milliseconds.
var reachMost = time.Second

// reach has what the model does with the pointer at x, y get to the app
// there. The composer is over the other apps and left out of the model's
// picture, so the model would press its buttons unawares, and the one that
// says yes to what it asks leave for is among them. It lets the pointer
// through for as long as the model is at work there.
func (e *Engine) reach(ctx context.Context, x, y float64) error {
	e.mu.Lock()
	windows, sees, through := e.cfg.Composer, e.cfg.SeeComposer, e.through
	e.mu.Unlock()
	if len(windows) == 0 {
		return nil
	}
	if !e.Host.Under(x, y, windows) {
		if through && !e.Host.Over(x, y, windows) {
			e.mu.Lock()
			e.solid()
			e.mu.Unlock()
		}
		return nil
	}
	if sees {
		return fails("execution_failed", "that window is for the user alone")
	}
	e.mu.Lock()
	if err := ctx.Err(); err != nil || e.state != Working {
		e.mu.Unlock()
		return cmp.Or(err, error(errInterrupted))
	}
	e.through = true
	e.Tell(Note{Note: "through", On: true})
	e.mu.Unlock()
	most, again := time.NewTimer(reachMost), time.NewTicker(2*time.Millisecond)
	defer most.Stop()
	defer again.Stop()
	for e.Host.Under(x, y, windows) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-most.C:
			return fails("execution_failed", "another window is over that point")
		case <-again.C:
		}
	}
	return nil
}

// solid has the composer take the pointer again, with mu held.
func (e *Engine) solid() {
	if e.through {
		e.through = false
		e.Tell(Note{Note: "through"})
	}
}

// quality fits the picture to the link.
func (e *Engine) quality(lost float64, rtt time.Duration) {
	e.mu.Lock()
	if e.stills {
		e.mu.Unlock()
		return
	}
	e.tally.quality(lost, rtt)
	b := nextBitrate(e.bitrate, lost, rtt)
	same := b == e.bitrate
	e.bitrate = b
	e.mu.Unlock()
	if !same {
		e.Host.Bitrate(b)
	}
}

// nextBitrate goes down fast when packets are lost or wait long, and up
// slowly when they don't.
func nextBitrate(now int, lost float64, rtt time.Duration) int {
	switch {
	case lost > .1 || rtt > 900*time.Millisecond:
		now = now * 7 / 10
	case lost < .02 && rtt < 500*time.Millisecond:
		now = now * 108 / 100
	}
	return max(minBitrate, min(now, maxBitrate))
}
