package skydive

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/skydive/turn"
)

// inTurns is a session with a model that asks for its pictures.
func inTurns(t *testing.T, c Config) *play {
	return inTurnsBy(t, c, `v=0 answer\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111\r\na=recvonly\r\n`)
}

func inTurnsBy(t *testing.T, c Config, sdp string) *play {
	t.Helper()
	c.Model = "claude/some-model"
	p := newPlay(t)
	p.box.still = func() ([]byte, time.Time, error) { return []byte(strings.Repeat("jpeg", 30_000)), p.clock(), nil }
	p.Do(Order{Do: "start", Config: &c})
	p.until("offered", func() bool { return p.last("offer").Body != "" })
	p.Do(Order{Do: "answer", Status: 201, Body: `{"session":{"id":"s"},"transport":{"type":"webrtc","sdp":"` + sdp + `"}}`})
	p.until("answered", p.wire.answered)
	p.wire.on.Message([]byte(`{"type":"session.created","session":{"id":"s"}}`))
	p.state(Ready)
	return p
}

func (p *play) wants(id string) {
	p.wire.on.Message(turn.Request{ID: id, Quiet: 150 * time.Millisecond, Most: time.Second}.JSON())
}

// given is the picture id asked for, nil when none came yet.
func (p *play) given(id string) *turn.Still {
	var j turn.Joiner
	for _, v := range p.wire.all(turn.StillEvent) {
		b, _ := json.Marshal(v)
		if s, err := j.Add(b); err != nil {
			p.Fatal(err)
		} else if s != nil && s.ID == id {
			return s
		}
	}
	return nil
}

func (p *play) gives(id string) *turn.Still {
	p.Helper()
	p.until("given "+id, func() bool { return p.given(id) != nil })
	return p.given(id)
}

// A model that works in turns is given no video, but each
// picture it asks for, and is at work until it says it is done.
func TestTurns(t *testing.T) {
	p := inTurns(t, Config{Display: 1})
	body := p.last("offer").Body
	for _, want := range []string{`"stills":{"types":["image/jpeg"]}`, `"model":"claude/some-model"`, "ask them and wait"} {
		if !strings.Contains(body, want) {
			t.Errorf("the offer lacks %s: %s", want, body)
		}
	}
	if strings.Contains(body, "1280 by 720") {
		t.Error("the offer says how big the picture is, which each picture says itself")
	}
	if got := p.box.running(); got != "screen true mic false tap true" || p.box.rate != 0 {
		t.Errorf("%s at %d", got, p.box.rate)
	}
	p.Do(Order{Do: "text", Text: "Open Notes"})
	p.state(Working)
	p.wants("one")
	s := p.gives("one")
	if s.Width != 1280 || s.Height != 720 || s.Type != "image/jpeg" || len(s.Data) != 120_000 || !s.At.Equal(p.clock()) {
		t.Errorf("%d by %d, %s, %d bytes at %v", s.Width, s.Height, s.Type, len(s.Data), s.At)
	}
	if p.wire.video != "" {
		t.Error("video was sent")
	}
	ids := p.model(`{"type":"computer.click","x":640,"y":360}`)
	if got := p.result(ids[0]); got != "succeeded" {
		t.Errorf("told %s", got)
	}
	p.quality(.5, 2*time.Second)
	if p.box.rate != 0 {
		t.Error("a bad link gave it video")
	}
	p.wire.on.Message(turn.Finished("e1", "Notes is open"))
	p.state(Ready)
	if got := p.last("state").Label; got != "Notes is open" {
		t.Errorf("says %q", got)
	}
	// and what it said of the last isn't said of the next
	p.Do(Order{Do: "text", Text: "Close it"})
	p.state(Working)
	if got := p.last("state").Label; got != "" {
		t.Errorf("still says %q", got)
	}
	// talked to in the middle of it
	p.Do(Order{Do: "voice", On: true})
	p.micOn(true)
	if n := p.last("state"); !n.Voice {
		t.Errorf("doesn't listen: %+v", n)
	}
}

// A key the model holds stays down from one picture to the next, which say
// so, and is let go when it is done: nothing else would let it go.
func TestTurnsHoldAKey(t *testing.T) {
	p := inTurns(t, Config{})
	p.Do(Order{Do: "text", Text: "Play"})
	p.state(Working)
	p.wants("one")
	if s := p.gives("one"); len(s.Held) != 0 {
		t.Errorf("holds %q before it did anything", s.Held)
	}
	if got := p.result(p.model(`{"type":"computer.hold","key":"1"}`)[0]); got != "succeeded" {
		t.Fatalf("told %s", got)
	}
	p.wants("two")
	if s := p.gives("two"); strings.Join(s.Held, " ") != "1" || p.box.held() != 1 {
		t.Errorf("the next picture says it holds %q; %d down", s.Held, p.box.held())
	}
	p.wire.on.Message(turn.Finished("e1", "Won"))
	p.state(Ready)
	if n := p.box.held(); n != 0 {
		t.Errorf("%d keys still down after it was done", n)
	}
}

// ChatGPT's own models are told of no still pictures and given none.
func TestTurnsNotForChatGPT(t *testing.T) {
	p := started(t, Config{})
	if body := p.last("offer").Body; strings.Contains(body, "still") || !strings.Contains(body, "ask them with a label on the screen and wait") {
		t.Errorf("the offer: %s", body)
	}
	if p.box.rate != maxBitrate {
		t.Errorf("at %d", p.box.rate)
	}
	p.Do(Order{Do: "text", Text: "Open Notes"})
	p.state(Working)
	p.wants("one")
	p.wire.on.Message(turn.Finished("e1", "done"))
	ids := p.model(`{"type":"computer.click","x":640,"y":360}`)
	p.result(ids[0])
	if n := p.box.taken(); n != 0 || len(p.wire.all(turn.StillEvent)) != 0 {
		t.Errorf("%d pictures taken", n)
	}
	if n := p.last("state"); n.State != Working || n.Label != "" {
		t.Errorf("%+v", n)
	}
}

// Paused or stopped, the screen isn't shown.
func TestTurnsPaused(t *testing.T) {
	p := inTurns(t, Config{})
	p.Do(Order{Do: "text", Text: "Open Notes"})
	for _, how := range []string{"pause", "stop"} {
		p.Do(Order{Do: how})
		p.state(Paused)
		p.wants(how)
		if s := p.gives(how); s.Code != turn.Paused || len(s.Data) != 0 {
			t.Errorf("%s: %q, %d bytes", how, s.Code, len(s.Data))
		}
		p.Do(Order{Do: "resume"})
	}
	if n := p.box.taken(); n != 0 {
		t.Errorf("%d taken", n)
	}
	// paused while it is being taken
	opened, go_on := make(chan bool), make(chan bool)
	p.box.still = func() ([]byte, time.Time, error) { opened <- true; <-go_on; return []byte("secret"), p.clock(), nil }
	p.wants("late")
	<-opened
	p.Do(Order{Do: "pause"})
	go_on <- true
	if s := p.gives("late"); s.Code != turn.Paused || len(s.Data) != 0 {
		t.Errorf("late: %q, %q", s.Code, s.Data)
	}
}

// Stop is heard while the model thinks, however long it takes.
func TestTurnsStop(t *testing.T) {
	p := inTurns(t, Config{})
	p.Do(Order{Do: "stop"}) // nothing to stop: it isn't told
	if got := p.wire.texts(); got != "" {
		t.Errorf("told %q", got)
	}
	p.Do(Order{Do: "text", Text: "Open Notes"})
	p.wants("one")
	p.gives("one")
	p.Input(UserInput{Kind: UserMoved})
	p.state(Yielding)
	p.pass(time.Minute)
	p.state(Working) // the user's hand is off, and it isn't done
	p.Do(Order{Do: "stop"})
	p.state(Paused)
	if got := p.wire.texts(); got != "Open Notes|"+turn.StopText {
		t.Errorf("told %q", got)
	}
	// and once it thought for so long that the window says it is ready
	p = inTurns(t, Config{})
	p.Do(Order{Do: "text", Text: "Open Notes"})
	p.state(Working)
	p.Engine.mu.Lock()
	p.idle.Reset(0) // as after atWorkInTurns
	p.Engine.mu.Unlock()
	p.state(Ready)
	p.Do(Order{Do: "stop"})
	if got := p.wire.texts(); got != "Open Notes|"+turn.StopText {
		t.Errorf("after a long thought, told %q", got)
	}
}

// Another display is told of by its picture alone: a word would begin a
// task.
func TestTurnsDisplay(t *testing.T) {
	p := inTurns(t, Config{})
	p.wants("one")
	was := p.gives("one")
	p.Do(Order{Do: "display", ID: 2})
	p.until("shown", func() bool { s := p.box.shots(); return s[len(s)-1].X == 1920 })
	p.wants("two")
	if s := p.gives("two"); s.Width*was.Height == was.Width*s.Height || s.Code != "" {
		t.Errorf("%d by %d after %d by %d, %q", s.Width, s.Height, was.Width, was.Height, s.Code)
	}
	if got := p.wire.texts(); got != "" {
		t.Errorf("told %q", got)
	}
}

// What was paused is over, so a stop then has nothing to say of it.
func TestTurnsHeldIsOver(t *testing.T) {
	p := inTurns(t, Config{})
	p.Do(Order{Do: "text", Text: "Open Notes"})
	p.state(Working)
	p.Do(Order{Do: "pause"})
	p.state(Paused)
	p.Do(Order{Do: "stop"})
	if got := p.wire.texts(); got != "Open Notes" {
		t.Errorf("told %q", got)
	}
}

// While the user has the mouse the model is given no picture: it would
// decide on something that isn't done.
func TestTurnsYield(t *testing.T) {
	p := inTurns(t, Config{})
	p.Do(Order{Do: "text", Text: "Open Notes"})
	p.Input(UserInput{Kind: UserClicked})
	p.wants("one")
	time.Sleep(100 * time.Millisecond)
	if n := p.box.taken(); n != 0 {
		t.Fatalf("%d taken in the user's hands", n)
	}
	p.pass(time.Minute)
	if s := p.gives("one"); s.Code != "" || !s.At.Equal(p.clock()) {
		t.Errorf("%q at %v", s.Code, s.At)
	}
	// input while it is being taken: taken again
	n := 0
	p.box.still = func() ([]byte, time.Time, error) {
		at := p.clock()
		if n++; n == 1 {
			p.pass(time.Second)
			p.Input(UserInput{Kind: UserClicked})
			p.pass(time.Minute)
		}
		return []byte("shot"), at, nil
	}
	p.wants("two")
	if s := p.gives("two"); s.Code != "" || n != 2 {
		t.Errorf("%q after %d", s.Code, n)
	}
}

func TestTurnsNoPicture(t *testing.T) {
	p := inTurns(t, Config{})
	p.box.still = func() ([]byte, time.Time, error) { return nil, time.Time{}, errors.New("no screen") }
	p.wants("one")
	if s := p.gives("one"); s.Code != turn.Failure || s.Message != "no screen" {
		t.Errorf("%+v", s)
	}
}

func TestSettled(t *testing.T) {
	ctx := context.Background()
	begun := time.Now()
	took := func(quiet, most time.Duration, still func() time.Duration) (time.Duration, error) {
		begun = time.Now()
		err := settled(ctx, quiet, most, still)
		return time.Since(begun), err
	}
	long := func() time.Duration { return time.Hour }
	// a screen long the same is looked at for a while all the same: what a
	// click opens comes after it
	if d, err := took(100*time.Millisecond, 10*time.Second, long); err != nil || d < 100*time.Millisecond || d > 5*time.Second {
		t.Errorf("the same: %v, %v", d, err)
	}
	if d, err := took(0, 10*time.Second, long); err != nil || d > 5*time.Second {
		t.Errorf("at once: %v, %v", d, err)
	}
	// one that never keeps still
	if d, err := took(100*time.Millisecond, 200*time.Millisecond, func() time.Duration { return 0 }); err != nil || d < 200*time.Millisecond {
		t.Errorf("a video: %v, %v", d, err)
	}
	// one that changes until 150 ms in
	still := func() time.Duration { return max(0, time.Since(begun)-150*time.Millisecond) }
	if d, err := took(100*time.Millisecond, 10*time.Second, still); err != nil || d < 250*time.Millisecond {
		t.Errorf("a window opening: %v, %v", d, err)
	}
	if _, err := took(0, 0, func() time.Duration { return -1 }); err == nil {
		t.Error("no picture, and no error")
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if err := settled(gone, time.Hour, time.Hour, long); err == nil {
		t.Error("waits for a session that is over")
	}
}
