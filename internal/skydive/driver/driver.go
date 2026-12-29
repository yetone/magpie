// Package driver has a model that works in turns do what ChatGPT's own does
// over a Skydive session: it is the session's far end. ChatGPT's watches a
// video and talks while it works; any other model that can see is shown a
// picture, says what to do, has it done on the user's computer, and is
// shown the next.
//
// A turn begins with the user's words (input.text.append) and goes
//
//	computer.still.request → computer.still → the model → computer.commands
//	→ computer.command.results → computer.still.request → …
//
// until the model says it is done (computer.turn.finished). The shapes of
// what ChatGPT's protocol has no event for are in package turn.
//
// Every ask of the model stands on its own: the words of what happened so
// far, and the newest picture. So a long task costs no more a step than a
// short one, and nothing a vendor holds a conversation to is broken by
// leaving its old pictures out.
package driver

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/skydive/contain"
	"github.com/yetone/magpie/internal/skydive/memory"
	"github.com/yetone/magpie/internal/skydive/turn"
)

// Ask is what the model is asked at one step.
type Ask struct {
	System string
	// Before and After are the words around the picture.
	Before, After string
	Picture       []byte // a JPEG
	Tools         []Tool
}

// Tool is one the model may call; Schema is its arguments' JSON schema.
type Tool struct {
	Name, Description string
	Schema            json.RawMessage
}

// Call is one the model made.
type Call struct {
	Name string
	Args json.RawMessage
}

// Reply is what the model answered: its words, and what it wants done.
type Reply struct {
	Text  string
	Calls []Call
}

// Options are a session's.
type Options struct {
	// Context is what the client says of the computer and its user, from
	// the session's offer.
	Context string
	// Platform is the computer's system, as its user calls it: "macOS".
	Platform string
	// Grid is the side of the grid the model places a point on, over the
	// picture's width and height alike; 0 for one that places it in pixels
	// (GridOf).
	Grid int
	// Model asks the model.
	Model func(context.Context, Ask) (Reply, error)
	// Tell gives the client an event.
	Tell func([]byte) error
	// Note, when set, is told of each step.
	Note func(Step)
	// Memory, when set, is what the model was asked in earlier sessions,
	// which it is told, and where what it is asked now is kept.
	Memory *memory.Tasks
	// Keeps, when set, says whether a task that is over now may be added
	// to it.
	Keeps func() bool
}

// Step is how one step went, and how long each part of it took: the screen
// being taken, the model, and what it asked for being done.
type Step struct {
	N                int
	Look, Think, Act time.Duration
	Did              []string // each action, with why it wasn't done
	Say              string
	Err              error
}

const (
	// steps is the most one task takes before the user is asked whether to
	// go on.
	steps = 100
	// blanks is how many times in a row the model may answer nothing.
	blanks = 2
	// quiet is how long the screen keeps still before a picture is taken
	// of what a step did, and settle the longest that is waited for.
	quiet  = 150 * time.Millisecond
	settle = 1200 * time.Millisecond
	// kept is how many lines of what was done the model is told; the
	// user's own words are all kept, up to words bytes.
	kept  = 60
	words = 24 << 10
	// typed is the longest text typed at once, and shortest what a line of
	// the history keeps of one.
	typed    = 8 << 10
	shortest = 600
	// labels is the longest line shown to the user while the model works.
	labels = 300
	// codes is the longest of a client's codes for why it did nothing.
	codes = 100
)

// lookWait is how long a picture is waited for: as long as the client may
// keep it while the user has the mouse (5 minutes), and then some. doneWait
// is how long a command's result is, once nothing more is heard.
var (
	lookWait = 6 * time.Minute
	doneWait = 60 * time.Second
)

// Driver is one session's.
type Driver struct {
	o      Options
	ctx    context.Context
	cancel context.CancelFunc
	over   chan struct{}
	wake   chan struct{}

	mu      sync.Mutex
	texts   []line // the user's, not yet read: no more than the history keeps
	unread  int    // their bytes
	halt    bool   // they said to stop
	turning context.CancelCauseFunc
	join    turn.Joiner
	asked   string // the picture waited for
	still   chan *turn.Still
	waits   map[string]bool // commands not answered yet
	failed  string          // why the first of them wasn't done
	heard   chan struct{}

	// run's own
	log   []line
	past  []memory.Task // earlier sessions'
	asks  []string      // the user's words for the task being done
	shown []byte
	batch int
}

// line is one of the history's: the user's words, or what was done.
type line struct {
	user  bool
	aloud bool // said, and written down by a transcriber
	text  string
}

// New starts a session's driver. It is over with ctx, or Close.
func New(ctx context.Context, o Options) *Driver {
	d := &Driver{o: o, over: make(chan struct{}), wake: make(chan struct{}, 1), still: make(chan *turn.Still, 1), heard: make(chan struct{}, 1)}
	d.ctx, d.cancel = context.WithCancel(ctx)
	if o.Memory != nil {
		d.past = o.Memory.Last(time.Now())
	}
	go d.run()
	return d
}

// Close ends it, and returns once nothing of it is left.
func (d *Driver) Close() {
	d.cancel()
	<-d.over
}

// errSaid ends an ask of the model for what the user says while it thinks.
var errSaid = errors.New("the user said something")

// Hear takes an event of the client's. It never waits.
func (d *Driver) Hear(msg []byte) {
	var v struct {
		Type    string `json:"type"`
		Text    string `json:"text"`
		Source  string `json:"source"`
		Results []struct {
			ID     string `json:"command_id"`
			Status string `json:"status"`
			Code   string `json:"code"`
		} `json:"results"`
	}
	if json.Unmarshal(msg, &v) != nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	switch v.Type {
	case "input.text.append":
		text := strings.TrimSpace(v.Text)
		if text == "" {
			return
		}
		if text == turn.StopText {
			d.texts, d.unread, d.halt = nil, 0, true
		} else {
			d.texts, d.halt = append(d.texts, line{user: true, aloud: v.Source == turn.Spoken, text: text}), false
			d.unread += len(text)
			for len(d.texts) > 1 && d.unread > words {
				d.unread -= len(d.texts[0].text)
				d.texts = d.texts[1:]
			}
		}
		if d.turning != nil {
			d.turning(errSaid)
		}
		poke(d.wake)
	case turn.StillEvent:
		s, err := d.join.Add(msg)
		if err != nil {
			s = &turn.Still{ID: d.asked, Code: turn.Failure, Message: err.Error()}
		}
		if s != nil && s.ID == d.asked && d.asked != "" {
			d.asked = ""
			d.still <- s // room for the one asked for
		}
	case "computer.command.results":
		for _, r := range v.Results {
			if !d.waits[r.ID] {
				continue
			}
			delete(d.waits, r.ID)
			if r.Status != "succeeded" && d.failed == "" {
				if d.failed = cut(r.Code, codes); d.failed == "" {
					d.failed = "execution_failed"
				}
			}
		}
		poke(d.heard)
	}
}

func poke(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

func (d *Driver) run() {
	defer close(d.over)
	for {
		select {
		case <-d.ctx.Done():
			return
		case <-d.wake:
		}
		if contain.Try("a task", d.task) {
			contain.Try("a task's end", func() { d.fail(Step{}, contain.ErrBroke) })
		}
	}
}

// read moves what the user said since into the history, and says whether
// there is anything to do.
func (d *Driver) read(first bool) bool {
	defer d.trim() // here, as the model may not be asked for a long while
	stopped := false
	defer func() {
		if stopped { // written down with nothing locked: Hear never waits
			d.keep("", "the user stopped it")
		}
	}()
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.halt {
		d.halt, stopped = false, true
		d.log = append(d.log, line{user: true, text: turn.StopText})
		return false
	}
	some := len(d.texts) > 0
	for _, t := range d.texts {
		d.log = append(d.log, t)
		d.asks = append(d.asks, t.text)
	}
	d.texts, d.unread = nil, 0
	return some || !first
}

// said tells whether the user said something since read.
func (d *Driver) said() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.halt || len(d.texts) > 0
}

// task does what the user asked, until it is done, they stop it, or it
// can't go on.
func (d *Driver) task() {
	defer func() {
		if d.ctx.Err() != nil {
			d.keep("", "the session ended first")
		}
	}()
	blank := 0
	for n := 1; d.read(n == 1); n++ {
		if n > steps {
			d.finish("", fmt.Sprintf("I've taken %d steps and am not done. Shall I go on?", steps))
			return
		}
		step := Step{N: n}
		at := time.Now()
		s, err := d.look(n == 1)
		step.Look = time.Since(at)
		switch {
		case d.ctx.Err() != nil:
			return
		case d.said():
			continue
		case err == errPaused:
			return // their next words begin again
		case err != nil:
			d.fail(step, fmt.Errorf("no picture of the screen: %w", err))
			return
		}
		at = time.Now()
		r, err := d.think(s)
		step.Think = time.Since(at)
		switch {
		case d.ctx.Err() != nil:
			return
		case d.said():
			continue
		case err != nil:
			d.fail(step, err)
			return
		}
		if len(r.Calls) == 0 && r.Text == "" {
			if blank++; blank > blanks {
				d.fail(step, errors.New("the model answered nothing"))
				return
			}
			d.note(step)
			continue
		}
		blank = 0
		at = time.Now()
		say, done := d.act(s, r, &step)
		step.Act, step.Say = time.Since(at), say
		d.note(step)
		if d.ctx.Err() != nil {
			return
		}
		if done && !d.said() {
			d.finish("", say)
			return
		}
	}
}

func (d *Driver) note(s Step) {
	if d.o.Note != nil {
		d.o.Note(s)
	}
}

// fail ends the task for err, which the user is told: they may say to go
// on.
func (d *Driver) fail(s Step, err error) {
	s.Err = err
	d.note(s)
	d.finish("it failed: "+err.Error(), err.Error())
}

// finish ends the task with say, the model's last words to the user. why
// is why it wasn't done, "" when it was.
func (d *Driver) finish(why, say string) {
	if why == "" {
		d.keep(say, "")
	} else {
		d.keep("", why)
	}
	if say != "" {
		d.log = append(d.log, line{text: "You said: " + cut(say, shortest)})
	}
	_ = d.o.Tell(turn.Finished(newID(), say))
}

// keep has the task that is over be told of in later sessions. It is the
// user's words that make it one.
func (d *Driver) keep(said, why string) {
	asked := strings.Join(d.asks, "\n")
	d.asks = nil
	if asked == "" || d.o.Memory == nil || d.o.Keeps != nil && !d.o.Keeps() {
		return
	}
	if err := d.o.Memory.Add(memory.Task{At: time.Now(), Asked: asked, Said: said, Ended: why}); err != nil {
		log.Printf("skydive: a task isn't kept for the next session: %v", err)
	}
}

// errPaused: the user holds the session, so there is no picture.
var errPaused = errors.New("paused")

// look is the screen as it is now: at once for a new task, and once it has
// settled after a step.
func (d *Driver) look(now bool) (*turn.Still, error) {
	r := turn.Request{ID: newID(), Quiet: quiet, Most: settle}
	if now {
		r.Quiet, r.Most = 0, 0
	}
	d.mu.Lock()
	d.asked = r.ID
	select {
	case <-d.still: // one that came after it was given up
	default:
	}
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		d.asked = ""
		d.mu.Unlock()
	}()
	if err := d.o.Tell(r.JSON()); err != nil {
		return nil, err
	}
	t := time.NewTimer(lookWait)
	defer t.Stop()
	for {
		select {
		case <-d.ctx.Done():
			return nil, d.ctx.Err()
		case <-t.C:
			return nil, errors.New("the client sent none")
		case s := <-d.still:
			switch s.Code {
			case "":
				return s, nil
			case turn.Paused:
				return nil, errPaused
			}
			if s.Message == "" {
				s.Message = s.Code
			}
			return nil, errors.New(s.Message)
		}
	}
}

// think asks the model what to do about s. What the user says meanwhile
// ends it.
func (d *Driver) think(s *turn.Still) (Reply, error) {
	ctx, cancel := context.WithCancelCause(d.ctx)
	defer cancel(nil)
	d.mu.Lock()
	d.turning = cancel
	said := d.halt || len(d.texts) > 0
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		d.turning = nil
		d.mu.Unlock()
	}()
	if said {
		return Reply{}, errSaid
	}
	same := d.shown != nil && bytes.Equal(d.shown, s.Data)
	d.shown = s.Data
	r, err := d.o.Model(ctx, d.ask(s, same))
	r.Text, r.Calls = turn.Plain(r.Text), unfold(r.Calls)
	return r, err
}

// act has r's calls done, one after another, each once the one before it
// was: a text isn't typed when the click into its field failed. say is what
// the user is told, and done that the task is.
func (d *Driver) act(s *turn.Still, r Reply, step *Step) (say string, done bool) {
	if len(r.Calls) == 0 {
		return r.Text, true // it only answers
	}
	did := func(c Call, how string) {
		l := cut(c.Name+string(compact(c.Args)), shortest)
		step.Did = append(step.Did, l+how)
		d.log = append(d.log, line{text: "You: " + l + how})
	}
	if r.Text != "" && r.Calls[0].Name != doneTool {
		say := cut(r.Text, labels)
		d.log = append(d.log, line{text: "You said: " + say})
		_ = d.o.Tell(event("computer.label.updated", map[string]any{"label": say}))
	}
	for i, c := range r.Calls {
		if c.Name == doneTool {
			if i > 0 {
				// it hasn't seen what came of the rest
				return "", false
			}
			var a struct {
				Say string `json:"say"`
			}
			_ = json.Unmarshal(c.Args, &a)
			if a.Say = turn.Plain(a.Say); a.Say == "" {
				a.Say = r.Text
			}
			return a.Say, true
		}
		cmds, err := commands(c, s.Width, s.Height, d.o.Grid)
		if err != nil {
			did(c, " (not done: "+err.Error()+")")
			return "", false
		}
		why, err := d.do(cmds, s.At)
		switch {
		case err != nil:
			did(c, " (not known whether it was done: "+err.Error()+")")
			return "", false
		case why != "":
			did(c, " (not done: "+reason(why)+")")
			return "", false
		}
		did(c, "")
		if d.said() {
			return "", false
		}
	}
	return "", false
}

// reason is why a command wasn't done, by the client's code for it.
func reason(code string) string {
	switch code {
	case "user_input":
		return "the user is using the computer"
	case "stale_context":
		return "the screen has changed since the picture you saw"
	case "execution_failed":
		return "the point is outside the picture, the key is held down already, or the computer couldn't do it"
	case "unsupported_key", "unsupported_hotkey":
		return "there is no such key"
	}
	return strings.ReplaceAll(code, "_", " ")
}

// atOnce is the most commands sent before their results are waited for: a
// client refuses those it has no room for.
const atOnce = 16

// do sends cmds, decided on by the screen as it was at at, and waits until
// each is answered. why is the client's code for the first not done.
func (d *Driver) do(cmds []map[string]any, at time.Time) (why string, err error) {
	for len(cmds) > 0 && why == "" && err == nil {
		n := min(atOnce, len(cmds))
		why, err = d.send(cmds[:n], at)
		cmds = cmds[n:]
	}
	return why, err
}

func (d *Driver) send(cmds []map[string]any, at time.Time) (why string, err error) {
	d.batch++
	updates := make([]map[string]any, len(cmds))
	d.mu.Lock()
	d.waits, d.failed = map[string]bool{}, ""
	for i, c := range cmds {
		id := newID()
		d.waits[id] = true
		updates[i] = map[string]any{"op": "ready", "command_id": id, "input_video_capture_ntp_ms": turn.NTP(at), "command": c}
	}
	d.mu.Unlock()
	if err := d.o.Tell(event("computer.commands", map[string]any{"batch_seq": d.batch, "updates": updates})); err != nil {
		return "", err
	}
	t := time.NewTimer(doneWait)
	defer t.Stop()
	for {
		d.mu.Lock()
		left, failed := len(d.waits), d.failed
		d.mu.Unlock()
		if left == 0 {
			return failed, nil
		}
		select {
		case <-d.ctx.Done():
			return "", d.ctx.Err()
		case <-d.heard:
			t.Reset(doneWait)
		case <-t.C:
			return "", errors.New("the computer didn't answer")
		}
	}
}

func compact(b json.RawMessage) []byte {
	var out bytes.Buffer
	if json.Compact(&out, b) != nil {
		return []byte("{}")
	}
	return out.Bytes()
}

func event(typ string, fields map[string]any) []byte {
	fields["type"], fields["event_id"] = typ, newID()
	b, _ := json.Marshal(fields)
	return b
}

// newID is a random id.
func newID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
