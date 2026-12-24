package skydive

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"slices"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/skydive/record"
	"github.com/yetone/magpie/internal/skydive/turn"
)

// EngineCommand is the hidden subcommand of magpie's binary that is the engine.
const EngineCommand = "skydive-engine"

// OwnApp is the engine's own app in magpie.app's Contents, and its program
// (./app, make app).
const OwnApp = "Helpers/magpie Skydive.app/Contents/MacOS/magpie-skydive"

// AppID is magpie.app's bundle identifier.
const AppID = "com.yetone.magpie"

// Reply is what the gateway answered a session's offer.
type Reply struct {
	Status  int
	Body    string
	Account string // the account the session is on, "" when it isn't said
}

// Process is the engine's process as its client holds it.
type Process struct {
	In  io.WriteCloser
	Out io.Reader
	// Wait returns once the process has ended; it is called after Out has
	Wait func() error
	// Kill ends one that doesn't end by itself
	Kill func()

	over chan struct{} // closed once it has ended
}

const (
	// closeIn is how long the process has to end once its orders have:
	// longer than it gives itself (childEnd)
	closeIn = 5 * time.Second
	// answerIn is how long it has to answer after a stop: longer than macOS
	// is given to start a capture, which an order may be waiting for
	answerIn = 6 * time.Second
)

// View is a session as the composer shows it.
type View struct {
	Seq    int64  `json:"seq"` // grows with every change
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	Error  string `json:"error,omitempty"`
	Label  string `json:"label,omitempty"` // what the model says it is doing
	Voice  bool   `json:"voice"`
	Muted  bool   `json:"muted"`
	Shows  bool   `json:"shows"` // drawings are on the screen
	// Trouble is something that went wrong with the session going on: the
	// microphone, or an event the model's side refused
	Trouble  string `json:"trouble,omitempty"`
	TroubleS string `json:"troubleSaid,omitempty"`
	// ReviewMS is how long is left to call off what is being reviewed
	ReviewMS float64 `json:"reviewMs,omitempty"`
	// Checking is OpenAI's own safety check of what the model is about to
	// do; Checked is how the last one ended ("allowed", "blocked"), and
	// CheckedS why, in the check's words
	Checking bool   `json:"checking"`
	Checked  string `json:"checked,omitempty"`
	CheckedS string `json:"checkedSaid,omitempty"`
	// Used is the fuller of the account's windows, in percent, -1 while
	// it isn't known; Notice is the tenth it last passed, for a line that
	// says so
	Used     float64   `json:"used"`
	Notice   int       `json:"notice,omitempty"`
	Account  string    `json:"-"`
	Displays []Display `json:"displays"`
	Grants   []Grant   `json:"grants"`
	reviewTo time.Time
}

// Live says a session is on, or being connected.
func (v View) Live() bool { return v.State != Idle && v.State != Ended && v.State != "" }

// The usage pause: at half of a window the session is paused until the
// user says to go on, as ChatGPT's own client does.
const (
	usagePause = 50
	usageEvery = time.Minute
)

// Client is magpie's side of the engine: it starts the engine's process,
// has the gateway take its offers and keeps the View of its session.
type Client struct {
	// Spawn starts the engine's process.
	Spawn func() (Process, error)
	// Offer sends a session's offer to the gateway.
	Offer func(ctx context.Context, body string) Reply
	// Used is how much of the account's fullest window is used, in
	// percent; false when it isn't known.
	Used func(ctx context.Context, account string) (float64, bool)
	// Trace is told every event of a session started with Config.Trace.
	Trace func(event, body string)
	// Forgets says the next session won't know what was said in this one.
	Forgets func() bool
	// Through has magpie's own window let the pointer through, or take it
	// again. It mustn't wait.
	Through func(on bool)
	// Loud shows how loud the user is heard, 0 to 1. It mustn't wait.
	Loud func(level float64)

	// Record is what happened, for a report of a problem.
	Record record.Log

	every time.Duration // usageEvery, for tests

	mu      sync.Mutex
	view    View
	proc    *Process
	send    chan Order // the process's orders, written in turn
	changed chan struct{}
	over    context.CancelFunc // ends what goes on beside a session
	going   bool               // the user said to go on past usagePause
	pausing bool               // a pause for that is on its way, and not shown yet
	reading *float64           // what used was before the session was asked for
	early   []Order            // a session's orders until its offer, for afresh
	heard   int                // the notes of the process so far
	conf    Config             // what the session was started with, and set to since
	words   string             // and the last it was asked for in words
	begun   bool               // which it has worked on
	window  Order              // the last there was to say of magpie's own window
	through bool               // that lets the pointer through
	rested  time.Time          // since when it has had nothing to do
	lost    bool               // it is paused, and ChatGPT has ended it: going on begins another
	stated  string             // the last status the record has
	stood   string             // and the last state

	closeIn, answerIn time.Duration // for tests
}

// Do gives the engine an order, starting its process when there is none.
func (c *Client) Do(o Order) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ordered(o)
	switch o.Do {
	case "composer":
		c.window = o
	case "speed":
		c.conf.Speed = o.Speed
	case "display":
		c.conf.Display = o.ID
	}
	if c.lost {
		if done, err := c.regain(o); done {
			return err
		}
	}
	return c.do(o)
}

// do is Do with mu held.
func (c *Client) do(o Order) error {
	if c.proc == nil {
		if o.Do == "end" || o.Do == "unasked" || o.Do == "composer" {
			return nil // nothing to end, or to say it to
		}
		if err := c.spawn(); err != nil {
			return err
		}
	}
	switch o.Do {
	case "start":
		if c.view.Live() {
			return nil // one session at a time
		}
		c.session()
		c.early, c.conf, c.words = []Order{}, Config{}, ""
		if o.Config != nil {
			c.conf = *o.Config
		}
	case "ahead":
		if c.view.Live() && !c.lost {
			return nil
		}
	case "unasked": // ends what was connected ahead, never what the user asked for
		if c.view.Live() && !c.lost {
			return nil
		}
		o.Do = "end"
	case "resume", "text", "voice":
		if c.view.State == Paused && c.view.Reason == "usage" {
			c.going = true
		}
	}
	if c.pausing { // the user hasn't seen it, so what they do doesn't call it off
		switch o.Do {
		case "text":
			o.Reason = "usage"
		case "voice":
			defer c.order(Order{Do: "pause", Reason: "usage"})
		}
	}
	if o.Do == "text" {
		c.words, c.begun = o.Text, c.view.State == Working
	}
	if r := c.reading; r != nil && (o.Do == "text" || o.Do == "start" && o.Config != nil && o.Config.Voice) {
		c.reading = nil
		if o.Do == "text" && *r >= usagePause {
			o.Reason = "usage" // or they were said before the pause came
		}
		defer c.take(*r)
	}
	if c.early != nil {
		c.early = append(c.early, o)
	}
	if (o.Do == "stop" || o.Do == "end") && c.view.Live() {
		defer c.answered()
	}
	select {
	case c.send <- o:
		return nil
	default:
		return errors.New("the engine takes no more orders")
	}
}

// restEnds is how long a session has had nothing to do when ChatGPT ends it
// for that, which it does a minute after the last picture.
var restEnds = 50 * time.Second

// ended is what becomes of a session the model's side closed, with mu held.
// ChatGPT closes one it has been shown nothing of for a minute, as an error
// of its own. One the user paused is still theirs to go on with, and one with
// nothing to do is over as any other that waited too long.
func (c *Client) ended(n *Note) (kept bool) {
	v := &c.view
	if n.Reason != "closed" {
		return false
	}
	switch {
	case v.State == Paused:
		c.lost, c.early = true, nil
		v.Trouble, v.TroubleS, v.Checking = "", "", false
		c.done()
		return true
	case v.State == Ready && (!v.Voice || v.Muted) && time.Since(c.rested) >= restEnds:
		v.Trouble, v.TroubleS = "", ""
		n.Reason, n.Error = "idle", ""
	}
	return false
}

// regain is an order to a paused session that ChatGPT has ended, with mu
// held: what has it go on begins another, which is told to. It is false for
// one that is the engine's all the same.
func (c *Client) regain(o Order) (bool, error) {
	conf, words := c.conf, c.words
	conf.Voice, conf.Muted = c.view.Voice, c.view.Muted
	resumed := o.Do == "resume"
	switch o.Do {
	case "ahead", "unasked", "composer", "status", "ask":
		return false, nil
	case "end":
		c.lost = false
		c.view.State, c.view.Reason, c.view.Error = Ended, o.Reason, ""
		c.tell()
		return true, nil
	case "voice":
		if !o.On {
			c.view.Voice, c.view.Muted = false, false
			c.tell()
			return true, nil
		}
		conf.Voice, conf.Muted = true, false
	case "mute":
		if c.view.Voice && c.view.Muted != o.On {
			c.view.Muted = o.On
			c.tell()
		}
		return true, nil
	case "resume":
		switch o = (Order{Do: "text", Text: turn.GoOnText}); {
		case words == "":
		case !c.begun: // it was never told
			o.Text = words
		case c.Forgets != nil && c.Forgets():
			o.Text = words + againText
		}
	case "text":
	default: // it is stopped already
		return true, nil
	}
	going := c.going || c.view.Reason == "usage"
	c.lost = false
	c.view.State, c.view.Reason = Ended, ""
	if err := c.do(Order{Do: "start", Config: &conf}); err != nil {
		c.tell()
		return true, err
	}
	c.going = going
	if c.window.Do != "" {
		_ = c.do(c.window)
	}
	if o.Do == "voice" {
		return true, nil
	}
	err := c.do(o)
	if resumed {
		c.words = words
	}
	return true, err
}

// againText follows what the user had asked for, told to a session that
// doesn't know the one before.
const againText = "\n\n(This was begun and then paused. See what is done already, and go on from there.)"

// answered sees that a process told to stop is there to hear it, with mu
// held: one that says nothing more is ended, and the session with it.
func (c *Client) answered() {
	p, heard := c.proc, c.heard
	c.order(Order{Do: "status"}) // which it answers whatever its state
	time.AfterFunc(cmp.Or(c.answerIn, answerIn), func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.proc != p || c.heard != heard {
			return
		}
		log.Println("skydive: the engine didn't answer")
		c.Record.Add("the engine didn't answer, and is ended")
		c.part(0)
		if c.view.Live() {
			c.view.State, c.view.Reason, c.view.Error = Ended, "crashed", "the engine didn't answer"
		}
		c.tell()
	})
}

// part lets the process go, with mu held: its orders end, and it is killed
// if it is still there after the time given.
func (c *Client) part(within time.Duration) {
	p, spawn := c.proc, c.Spawn
	c.lets(false)
	close(c.send)
	c.proc, c.send, c.early = nil, nil, nil
	c.done()
	go func() {
		t := time.NewTimer(within)
		defer t.Stop()
		select {
		case <-p.over:
		case <-t.C:
			if p.Kill != nil {
				p.Kill()
				<-p.over
				letGo(spawn)
			}
		}
	}()
}

// lets has magpie's window let the pointer through or take it again, with mu
// held. Asked to once more it is told once more: it may be another window.
func (c *Client) lets(through bool) {
	if (through || c.through) && c.Through != nil {
		c.Through(through)
	}
	c.through = through
}

// letGo has a new process let go of the keys and buttons that one which
// ended in the middle of something may have left down: macOS would hold them
// for good.
func letGo(spawn func() (Process, error)) {
	p, err := spawn()
	if err != nil {
		log.Println("skydive:", err)
		return
	}
	if p.Kill != nil {
		defer time.AfterFunc(closeIn, p.Kill).Stop()
	}
	_ = json.NewEncoder(p.In).Encode(Order{Do: "letgo"})
	p.In.Close()
	_, _ = io.Copy(io.Discard, p.Out)
	if p.Wait != nil {
		_ = p.Wait()
	}
}

// spawn starts the process, with mu held.
func (c *Client) spawn() error {
	p, err := c.Spawn()
	if err != nil {
		c.Record.Add("the engine didn't start%s", record.Because("", err.Error()))
		return err
	}
	c.Record.Add("the engine started")
	c.stated, c.stood = "", ""
	p.over = make(chan struct{})
	send := make(chan Order, 256)
	c.proc, c.send = &p, send
	go func() {
		enc := json.NewEncoder(p.In)
		for o := range send {
			if enc.Encode(o) != nil {
				break // gone: read's end says so
			}
		}
		p.In.Close()
		for range send { // until read has seen the end
		}
	}()
	go c.read(&p)
	return nil
}

// afresh starts a session that got no picture of the screen once more, in
// a new process, with mu held. macOS now and then drops a process's
// connection to its screen recorder as the picture starts, and that process
// is never answered again.
func (c *Client) afresh() bool {
	early := c.early
	c.early = nil
	if len(early) == 0 {
		return false
	}
	c.Record.Add("no picture of the screen came: once more in a new engine")
	c.part(c.within())
	if c.spawn() != nil {
		return false
	}
	for _, o := range early {
		c.order(o)
	}
	return true
}

// read takes the process's notes until it ends.
func (c *Client) read(p *Process) {
	s := bufio.NewScanner(p.Out)
	s.Buffer(nil, 16<<20)
	for s.Scan() {
		var n Note
		if json.Unmarshal(s.Bytes(), &n) == nil {
			c.note(p, n)
		}
	}
	err := s.Err()
	if p.Wait != nil {
		if e := p.Wait(); err == nil {
			err = e
		}
	}
	close(p.over)
	c.mu.Lock()
	defer c.mu.Unlock()
	how := ""
	if err != nil {
		how = record.Because("", err.Error())
	}
	c.Record.Add("the engine ended%s", how)
	if c.proc != p {
		return // closed, or another has taken its place
	}
	c.lets(false)
	close(c.send)
	c.proc, c.send = nil, nil
	c.done()
	if c.view.Live() && !c.lost {
		go letGo(c.Spawn)
		c.view.State, c.view.Reason, c.view.Error = Ended, "crashed", "the engine stopped"
		if err != nil {
			c.view.Error += ": " + err.Error()
		}
		c.tell()
	}
}

// session clears the View for a new session, with mu held. What goes on
// beside one connected ahead goes on: it is likely this one, and another
// brings an offer of its own.
func (c *Client) session() {
	c.going, c.pausing = false, false
	v := &c.view
	was := *v
	*v = View{Seq: v.Seq, State: Connecting, Used: -1, Displays: v.Displays, Grants: v.Grants}
	if c.over != nil {
		v.Account = was.Account
	}
	c.tell()
}

// done ends what goes on beside a session, with mu held.
func (c *Client) done() {
	if c.over != nil {
		c.over()
		c.over = nil
	}
	c.reading = nil
}

// tell says the View changed, with mu held.
func (c *Client) tell() {
	c.view.Seq++
	if c.changed != nil {
		close(c.changed)
		c.changed = nil
	}
}

// Touch has Wait answer again, for what is shown beside the View.
func (c *Client) Touch() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tell()
}

func (c *Client) note(p *Process, n Note) {
	if n.Note == "trace" {
		if c.Trace != nil {
			c.Trace(n.Event, n.Body)
		}
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.proc != p {
		return
	}
	if n.Note == "fact" { // one goes out by the clock, so it is no sign that orders are heard
		c.Record.Add("%s", n.Body)
		return
	}
	if n.Note == "through" { // nor is this
		c.lets(n.On)
		return
	}
	if n.Note == "loud" { // nor this
		if c.Loud != nil {
			c.Loud(n.Level)
		}
		return
	}
	c.heard++
	v := &c.view
	c.noted(n)
	switch n.Note {
	case "status":
		v.Displays, v.Grants = n.Displays, n.Grants
	case "ahead": // it ended, and nobody had asked for it
		if n.Error != "" {
			log.Println("skydive: connecting ahead:", n.Reason, n.Error)
		}
		if !c.view.Live() || c.lost { // it wasn't asked for meanwhile
			c.done()
		}
		return
	case "offer":
		c.done()
		ctx, over := context.WithCancel(context.Background())
		c.over = over
		go c.offer(ctx, p, n.Body)
		return
	case "state":
		if n.State == Ended {
			if n.Reason == "capture" && c.afresh() {
				return
			}
			if c.ended(&n) {
				c.tell()
				return
			}
			c.early = nil
		}
		if n.State == Working {
			c.begun = true
		}
		if n.State == Paused || n.State == Ended {
			c.pausing = false
		}
		if n.State == Ready && v.State != Ready {
			c.rested = time.Now()
		}
		if n.State == Ready || n.State == Working {
			c.early = nil // it has its picture
		}
		if n.State != Reviewing {
			v.reviewTo = time.Time{}
		}
		v.State, v.Reason, v.Error, v.Label = n.State, n.Reason, n.Error, n.Label
		v.Voice, v.Muted, v.Shows = n.Voice, n.Muted, n.Shows
		if n.State == Working || n.State == Connecting {
			v.Trouble, v.TroubleS = "", ""
		}
		if n.State == Ended {
			v.Checking = false
			c.done()
		}
	case "review":
		v.reviewTo = time.Now().Add(time.Duration(n.MS * float64(time.Millisecond)))
	case "safety":
		v.Checking = n.State == "started"
		v.Checked, v.CheckedS = n.Reason, n.Error
	case "error":
		switch n.Reason {
		case "invalid_event", "unsupported_event", "limit_exceeded":
			// magpie's own fault, or the model asked for more at once than
			// it may: the session goes on, and there is nothing the user
			// could do about it
			log.Println("skydive:", n.Reason, n.Error)
			return
		}
		v.Trouble, v.TroubleS = n.Reason, n.Error
	default:
		return
	}
	c.tell()
}

// offer has the gateway take the session's offer, then watches how much of
// the account is used until the session is over.
func (c *Client) offer(ctx context.Context, p *Process, body string) {
	r := c.Offer(ctx, body)
	c.mu.Lock()
	c.Record.Add("the gateway answered HTTP %d", r.Status)
	if ctx.Err() != nil || c.proc != p {
		c.mu.Unlock()
		return
	}
	c.view.Account = r.Account
	c.order(Order{Do: "answer", Status: r.Status, Body: r.Body})
	c.mu.Unlock()
	if r.Status/100 != 2 || c.Used == nil || r.Account == "" {
		return
	}
	every := c.every
	if every == 0 {
		every = usageEvery
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if used, ok := c.Used(ctx, r.Account); ok && ctx.Err() == nil {
			c.used(p, used)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// order writes one more order to the process, with mu held.
func (c *Client) order(o Order) {
	if c.send != nil {
		select {
		case c.send <- o:
		default:
		}
	}
}

// used takes a reading of the account's use: each tenth passed is said
// once, and at half of it the session is paused until the user says to go
// on.
func (c *Client) used(p *Process, used float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.proc != p {
		return
	}
	if !c.view.Live() {
		c.reading = &used
		return
	}
	c.take(used)
}

// take is used with mu held.
func (c *Client) take(used float64) {
	v := &c.view
	was := v.Used
	v.Used = used
	if n := int(used) / 10 * 10; was >= 0 && n > int(was)/10*10 {
		v.Notice = n
	}
	if used >= usagePause && !c.going && v.State != Paused {
		c.pausing = true
		c.order(Order{Do: "pause", Reason: "usage"})
	}
	if was != used {
		c.tell()
	}
}

// View is the session as it is now.
func (c *Client) View() View {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.shown()
}

func (c *Client) shown() View {
	v := c.view
	if v.State == "" {
		v.State, v.Used = Idle, -1
	}
	if !v.reviewTo.IsZero() {
		v.ReviewMS = max(1, float64(time.Until(v.reviewTo).Milliseconds()))
	}
	v.Displays, v.Grants = slices.Clone(v.Displays), slices.Clone(v.Grants)
	return v
}

// Wait is the View once it is another than the one numbered seen, or as it
// is when ctx ends.
func (c *Client) Wait(ctx context.Context, seen int64) View {
	c.mu.Lock()
	for c.view.Seq == seen && ctx.Err() == nil {
		if c.changed == nil {
			c.changed = make(chan struct{})
		}
		ch := c.changed
		c.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
		}
		c.mu.Lock()
	}
	defer c.mu.Unlock()
	return c.shown()
}

// Close ends the session, if one is on, and the engine's process, which
// closes both cleanly when its orders end, and is killed when it doesn't.
func (c *Client) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.proc == nil && !c.lost {
		return
	}
	if c.proc != nil {
		c.part(c.within())
	}
	c.lost = false
	if c.view.Live() {
		c.view.State, c.view.Reason, c.view.Error = Ended, "", ""
	}
	c.tell()
}

func (c *Client) within() time.Duration { return cmp.Or(c.closeIn, closeIn) }
