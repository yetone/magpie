package skydive

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/skydive/turn"
)

// talk is a user at a computer that reads to them, a tenth of a second at a
// time: the microphone hears the room, them, and what is read a moment later.
type talk struct {
	a      aloud
	now    time.Duration
	gain   float64 // of the way from the speakers into the microphone
	played []float64
	sent   []time.Duration // when what was sent was heard
	stops  int
}

const tick = 100 * time.Millisecond

func newTalk(gain float64) *talk {
	k := &talk{gain: gain, now: time.Hour}
	for range 20 {
		k.step(0, 0)
	}
	k.sent = nil
	return k
}

// words is how loud speech is at its nth tenth of a second.
func words(n int) float64 {
	return []float64{.02, .11, .16, .07, .12, .2, .05, 0, 0, .09, .15, .03, .18, .1, 0, .06}[n%16]
}

func (k *talk) step(read, user float64) {
	k.now += tick
	k.a.plays(k.now, read)
	k.played = append(k.played, read)
	back := 0.
	if n := len(k.played); n > 2 {
		back = k.gain * (k.played[n-2] + k.played[n-3]) / 2
	}
	const room = .001
	if k.a.hears(k.now, math.Sqrt(back*back+user*user+room*room)) {
		k.stops++
	}
	for _, s := range k.a.sound(heardSound{in: k.now, at: time.UnixMilli(k.now.Milliseconds())}) {
		k.sent = append(k.sent, s.in)
	}
}

// from says what was sent is all there was since at.
func (k *talk) from(at time.Duration) error {
	if len(k.sent) == 0 {
		return errors.New("nothing was sent")
	}
	first := k.sent[0]
	for i, s := range k.sent {
		if s != first+time.Duration(i)*tick {
			return fmt.Errorf("%v is missing", first+time.Duration(i)*tick)
		}
	}
	if first > at || k.sent[len(k.sent)-1] != k.now {
		return fmt.Errorf("sent from %v to %v, not from %v to %v", first, k.sent[len(k.sent)-1], at, k.now)
	}
	return nil
}

// What is read aloud isn't sent as the user's words, however loud it gets
// back into the microphone, and isn't taken for somebody.
func TestAloudIsNotHeard(t *testing.T) {
	for _, gain := range []float64{0, .01, .1, .4, 1, 2} {
		k := newTalk(gain)
		k.a.begin(k.now)
		for i := range 80 {
			k.step(words(i), 0)
		}
		if len(k.sent) > 0 || k.stops > 0 {
			t.Errorf("at %v: %d sent, stopped %d times", gain, len(k.sent), k.stops)
		}
		k.a.end(k.now)
		over := k.now
		for range 10 {
			k.step(0, 0)
		}
		if err := k.from(over + time.Second); err != nil {
			t.Errorf("at %v, after it: %v", gain, err)
		} else if k.sent[0] < over+goneIn {
			t.Errorf("at %v: %v after its end was sent", gain, k.sent[0]-over)
		}
	}
}

// The user can speak over it: it stops, and what they say is sent from its
// beginning.
func TestAloudIsSpokenOver(t *testing.T) {
	for _, c := range []struct{ gain, user float64 }{{0, .03}, {.1, .1}, {.2, .2}, {.5, .4}} {
		k := newTalk(c.gain)
		k.a.begin(k.now)
		for i := range 30 {
			k.step(words(i), 0)
		}
		begins := k.now + tick
		for i := 0; k.stops == 0; i++ {
			if i == 5 {
				t.Fatalf("%v: it goes on", c)
			}
			k.step(words(30+i), c.user)
		}
		for range 12 {
			k.step(0, c.user)
		}
		if err := k.from(begins); err != nil || k.stops != 1 {
			t.Errorf("%v: %v, stopped %d times", c, err, k.stops)
		} else if k.sent[0] < begins-3*tick {
			t.Errorf("%v: sent from %v before", c, begins-k.sent[0])
		}
	}
}

// One short word is heard over a reading the microphone hardly hears.
func TestAloudAWord(t *testing.T) {
	k := newTalk(0)
	k.a.begin(k.now)
	for i := range 30 {
		k.step(words(i), 0)
	}
	begins := k.now + tick
	for i := range 3 {
		k.step(words(30+i), .03)
	}
	for range 10 {
		k.step(0, 0)
	}
	if err := k.from(begins); err != nil || k.stops != 1 {
		t.Errorf("%v, stopped %d times", err, k.stops)
	}
}

// Who answers as soon as it is read loses no word.
func TestAloudIsAnswered(t *testing.T) {
	for _, gain := range []float64{0, .1, .5} {
		k := newTalk(gain)
		k.a.begin(k.now)
		for i := range 30 {
			k.step(words(i), 0)
		}
		k.a.end(k.now)
		for range 3 {
			k.step(0, 0)
		}
		begins := k.now + tick
		for range 10 {
			k.step(0, .05)
		}
		if err := k.from(begins); err != nil {
			t.Errorf("at %v: %v", gain, err)
		}
	}
}

// A knock doesn't stop it. A volume turned up does, but it isn't sent as
// the user's words, and stops the next one no more.
func TestAloudGetsLouder(t *testing.T) {
	k := newTalk(.1)
	k.a.begin(k.now)
	for i := range 40 {
		user := 0.
		if i == 20 {
			user = .8
		}
		k.step(words(i), user)
	}
	if k.stops > 0 || len(k.sent) > 0 {
		t.Fatalf("a knock stopped it %d times, and %d were sent", k.stops, len(k.sent))
	}
	k.gain = .9
	at := k.now
	for i := 0; k.stops == 0 && i < 20; i++ {
		k.step(words(i), 0)
	}
	if k.stops != 1 {
		t.Fatal("nothing was made of it")
	}
	for range 12 {
		k.step(0, 0)
	}
	if len(k.sent) == 0 || k.sent[0] < at+goneIn {
		t.Errorf("what was read is sent: %v", k.sent)
	}
	k.sent = nil
	k.a.begin(k.now)
	for i := range 40 {
		k.step(words(i), 0)
	}
	if k.stops != 1 || len(k.sent) > 0 {
		t.Errorf("the next was stopped, or sent: %d, %d", k.stops, len(k.sent))
	}
}

// What stopped one reading by its own loudness doesn't stop the next, though
// it starts as softly.
func TestAloudIsLearnt(t *testing.T) {
	k := newTalk(.1)
	reads := func() {
		k.a.begin(k.now)
		for i := range 40 {
			if k.gain = .1; i >= 10 {
				k.gain = .9
			}
			if k.step(words(i), 0); !k.a.on() {
				break
			}
		}
		k.a.end(k.now)
		for range 12 {
			k.step(0, 0)
		}
	}
	reads()
	if k.stops != 1 {
		t.Fatalf("the first was stopped %d times", k.stops)
	}
	if reads(); k.stops != 1 {
		t.Error("the next was stopped too")
	}
}

// One that makes no sound any more doesn't leave the user unheard.
func TestAloudIsLost(t *testing.T) {
	for _, c := range []struct {
		read int
		in   time.Duration
	}{{0, lostFor}, {20, goneQuiet}} {
		k := newTalk(.1)
		k.a.begin(k.now)
		for i := range c.read {
			k.step(words(i), 0)
		}
		at := k.now
		for k.stops == 0 && k.now < at+time.Minute {
			k.step(0, 0)
		}
		if in := k.now - at; in < c.in || in > c.in+5*tick {
			t.Errorf("after %d, given up in %v", c.read, in)
		}
		if k.step(0, 0); len(k.sent) == 0 {
			t.Error("the user isn't heard")
		}
	}
}

// Nobody is read to while they speak.
func TestAloudWaitsForNobody(t *testing.T) {
	k := newTalk(0)
	if !k.a.may(k.now) {
		t.Error("a quiet user isn't read to")
	}
	k.step(0, .05)
	if k.step(0, 0); k.a.may(k.now) {
		t.Error("they were speaking")
	}
	for range 8 {
		k.step(0, 0)
	}
	if !k.a.may(k.now) {
		t.Error("they are done")
	}
	if len(k.sent) != 10 {
		t.Errorf("%d of 10 were sent", len(k.sent))
	}
}

func TestReadable(t *testing.T) {
	for in, want := range map[string]string{
		"Done.": "Done.",
		"## Done\n\n- **Two** `files` in [the folder](https://x.example/a_b)\n* 3 * 4 = 12": "Done\n\nTwo files in the folder\n3 * 4 = 12",
		"# 完成\n已保存":        "完成\n已保存",
		"***":              "",
		"2**8 is **256**.": "2**8 is 256.",
		"a - b":            "a - b",
	} {
		if got := readable(in); got != want {
			t.Errorf("%q is read %q, not %q", in, got, want)
		}
	}
}

// by has the engine go by a clock of awake time the test moves on.
func (p *play) by() func(time.Duration) {
	var up atomic.Int64
	up.Store(int64(time.Hour))
	p.Engine.mu.Lock()
	defer p.Engine.mu.Unlock()
	p.up = func() time.Duration { return time.Duration(up.Load()) }
	return func(d time.Duration) { up.Add(int64(d)) }
}

func (p *play) micOn(on bool) {
	p.Helper()
	p.until("the microphone", func() bool { return strings.Contains(p.box.running(), fmt.Sprintf("mic %v", on)) })
}

func (p *play) finishes(say string) { p.wire.on.Message(turn.Finished("f", say)) }

func (p *play) saidAloud() []string {
	defer p.box.lock()()
	return append([]string(nil), p.box.said...)
}
func (p *play) reading() bool { defer p.box.lock()(); return p.box.reads }

// Another model than ChatGPT's hears the user too, all the while it works:
// the microphone goes to the gateway, which has the words it makes of it
// shown, and what the model says at the end is read aloud.
func TestTurnsVoice(t *testing.T) {
	p := inTurns(t, Config{Display: 1, Voice: true})
	passes := p.by()
	p.micOn(true)
	p.Sound([]byte("a"), p.clock())
	p.wire.on.Message([]byte(`{"type":"` + turn.HeardEvent + `","text":"open my notes"}`))
	p.state(Working)
	if n := p.last("state"); n.Label != "“open my notes”" || !n.Voice {
		t.Errorf("shown %+v", n)
	}
	p.wants("one")
	p.gives("one")
	p.Sound([]byte("b"), p.clock())
	p.wire.on.Message([]byte(`{"type":"` + turn.HeardEvent + `","text":"no, the calendar"}`))
	p.until("the new words", func() bool { return p.last("state").Label == "“no, the calendar”" })
	if got := p.wire.heard(); got != "ab" {
		t.Errorf("sent %q", got)
	}
	p.finishes("The **calendar** is open.")
	p.state(Ready)
	p.until("read", p.reading)
	if got := fmt.Sprint(p.saidAloud()); got != "[The calendar is open.]" {
		t.Errorf("said %s", got)
	}
	level := p.last("loud").Level
	passes(time.Second)
	p.Loud(.1)
	p.Sound([]byte("c"), p.clock()) // the reading itself
	if got := p.last("loud").Level; got > 0 {
		t.Errorf("shown as the user's voice: %v, after %v", got, level)
	}
	if got := p.wire.heard(); got != "ab" {
		t.Errorf("sent %q", got)
	}
	p.Spoken(1)
	passes(time.Second)
	p.Loud(.001)
	p.Sound([]byte("d"), p.clock())
	if got := p.wire.heard(); got != "abd" {
		t.Errorf("sent %q", got)
	}
}

// The reading stops for whatever the user does about it.
func TestTurnsHush(t *testing.T) {
	for name, does := range map[string]func(p *play, passes func(time.Duration)){
		"types":  func(p *play, _ func(time.Duration)) { p.Do(Order{Do: "text", Text: "and now"}) },
		"mutes":  func(p *play, _ func(time.Duration)) { p.Do(Order{Do: "mute", On: true}) },
		"off":    func(p *play, _ func(time.Duration)) { p.Do(Order{Do: "voice"}) },
		"stops":  func(p *play, _ func(time.Duration)) { p.Do(Order{Do: "stop"}) },
		"pauses": func(p *play, _ func(time.Duration)) { p.Do(Order{Do: "pause"}) },
		"ends":   func(p *play, _ func(time.Duration)) { p.Do(Order{Do: "end"}) },
		"was heard": func(p *play, _ func(time.Duration)) {
			p.wire.on.Message([]byte(`{"type":"` + turn.HeardEvent + `","text":"and now"}`))
		},
		"speaks": func(p *play, passes func(time.Duration)) {
			for range 6 { // and it isn't audible
				passes(tick)
				p.Loud(.1)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := inTurns(t, Config{Display: 1, Voice: true})
			passes := p.by()
			p.micOn(true)
			p.finishes("Done.")
			p.until("read", p.reading)
			does(p, passes)
			p.until("quiet", func() bool { return !p.reading() })
		})
	}
}

// One stopped before it began isn't read.
func TestTurnsHushFirst(t *testing.T) {
	p := inTurns(t, Config{Display: 1, Voice: true})
	p.by()
	p.micOn(true)
	on := func() bool { p.Engine.mu.Lock(); defer p.Engine.mu.Unlock(); return p.aloud.on() }
	p.reader.Lock()
	p.finishes("Done.")
	p.until("to be read", on)
	go p.hush()
	p.until("stopped", func() bool { return !on() })
	p.reader.Unlock()
	time.Sleep(50 * time.Millisecond)
	if got := p.saidAloud(); len(got) > 0 {
		t.Errorf("said %q", got)
	}
}

// Only who talks to it is read to, and only by a model with no voice of its
// own.
func TestReadToWhoTalks(t *testing.T) {
	quiet := func(t *testing.T, p *play) {
		t.Helper()
		p.finishes("Done.")
		time.Sleep(50 * time.Millisecond)
		if got := p.saidAloud(); len(got) > 0 {
			t.Errorf("said %q", got)
		}
	}
	t.Run("typed", func(t *testing.T) { quiet(t, inTurns(t, Config{Display: 1})) })
	t.Run("muted", func(t *testing.T) { quiet(t, inTurns(t, Config{Display: 1, Voice: true, Muted: true})) })
	t.Run("ChatGPT", func(t *testing.T) {
		p := started(t, Config{Voice: true})
		p.micOn(true)
		quiet(t, p)
	})
	t.Run("speaking", func(t *testing.T) {
		p := inTurns(t, Config{Display: 1, Voice: true})
		p.by()
		p.micOn(true)
		p.Loud(.1)
		quiet(t, p)
	})
	t.Run("no voice", func(t *testing.T) { // of the Mac's: the user is heard all the same
		p := inTurns(t, Config{Display: 1, Voice: true})
		p.box.mute = errors.New("no voice for it")
		passes := p.by()
		p.micOn(true)
		p.finishes("Done.")
		p.until("tried", func() bool { return len(p.saidAloud()) > 0 })
		p.until("given up", func() bool { p.Engine.mu.Lock(); defer p.Engine.mu.Unlock(); return !p.aloud.on() })
		p.until("heard", func() bool {
			passes(tick)
			p.Loud(.001)
			p.Sound([]byte("x"), p.clock())
			return p.wire.heard() != ""
		})
	})
}

// With no model to write down what is said, the microphone isn't opened, and
// the user is told why. They can type.
func TestTurnsUnheard(t *testing.T) {
	p := inTurnsBy(t, Config{Display: 1, Voice: true}, `v=0 answer\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111\r\na=inactive\r\n`)
	p.until("told", func() bool { return p.last("error").Reason == "unheard" })
	if n := p.last("state"); n.Voice || p.box.asks > 0 {
		t.Errorf("%+v, asked %d times", n, p.box.asks)
	}
	n := len(p.notes)
	p.Do(Order{Do: "voice", On: true})
	p.until("told again", func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, m := range p.notes[n:] {
			if m.Note == "error" && m.Reason == "unheard" {
				return true
			}
		}
		return false
	})
	if got := p.box.running(); !strings.Contains(got, "mic false") {
		t.Error(got)
	}
	p.Do(Order{Do: "text", Text: "Open Notes"})
	p.state(Working)
}

// What the user said is in no trace, and a piece that couldn't be written
// down ends nothing.
func TestTurnsHeardIsNotTraced(t *testing.T) {
	p := inTurns(t, Config{Display: 1, Voice: true, Trace: true})
	p.micOn(true)
	p.wire.on.Message([]byte(`{"type":"` + turn.UnheardEvent + `","message":"no credit"}`))
	if n := p.last("error"); n.Reason != "unheard" || n.Error != "no credit" {
		t.Errorf("%+v", n)
	}
	p.wire.on.Message([]byte(`{"type":"` + turn.HeardEvent + `","text":"my secret"}`))
	p.state(Working)
	p.mu.Lock()
	defer p.mu.Unlock()
	traced := 0
	for _, n := range p.notes {
		if n.Note == "trace" {
			traced++
		}
		if n.Note != "state" && strings.Contains(fmt.Sprint(n), "my secret") {
			t.Errorf("%+v", n)
		}
	}
	if traced == 0 {
		t.Error("nothing was traced")
	}
}
