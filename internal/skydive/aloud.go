package skydive

import (
	"strings"
	"time"
	"unicode"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/skydive/turn"
)

// What another model says once it is done is read to a user who talks to it:
// it has no voice of its own. The microphone hears that as well, so while it
// is read nothing of the microphone is sent. The user can speak all the same:
// a sound louder than the reading can be is somebody's, the reading stops
// then, and what they say is sent from its beginning.
//
// How loud the reading gets back into the microphone is learnt anew each
// time, as it is another for every speaker, volume and headphone.

const (
	// echoFor is how long what was played may still be heard: what the way
	// out, the room and the way in take, a wireless speaker's too.
	echoFor = 500 * time.Millisecond
	// echoLearn is how much of the reading is listened to before anything is
	// told apart from it.
	echoLearn = 500 * time.Millisecond
	// echoOver is how many times louder than the reading somebody is, and
	// overFor how long they have to be, or it is a knock.
	echoOver = 2
	overFor  = 200 * time.Millisecond
	// afterFor is how long somebody who seemed to speak over the reading has
	// to be heard without it, from when its echo is gone at goneIn. One who
	// isn't was the reading itself, louder than before.
	goneIn   = 300 * time.Millisecond
	afterFor = 400 * time.Millisecond
	// overKept is how much of the sound from before they were noticed is
	// theirs.
	overKept = overFor + 150*time.Millisecond
	// pauseFor is how long the user has to be quiet to be read to.
	pauseFor = 700 * time.Millisecond
	// lostFor is how long a reading is waited for that makes no sound, and
	// goneQuiet one that made some.
	lostFor   = 5 * time.Second
	goneQuiet = 2 * time.Second

	// audible is the least a voice has, near the microphone, and played the
	// least of a reading that says how it is heard; both a root mean square.
	audible, audibly = 0.006, 0.01
	// roomMost is the loudest a room's own noise is taken for.
	roomMost = 0.01
)

// The states of an aloud.
const (
	notReading = iota // everything heard is sent
	reading
	readOut // it is over, and may still be heard
	spokenOver
)

type heardSound struct {
	b  []byte
	at time.Time
	in time.Duration
}

type playedLevel struct {
	at  time.Duration
	rms float64
}

// aloud is the reading and the microphone that hears it, by the engine's own
// clock and with its mu held.
type aloud struct {
	state  int
	begun  time.Duration
	ended  time.Duration
	played []playedLevel // of the last echoFor
	last   time.Duration // when any was played
	gain   float64       // how loud the microphone has it, to how loud it is played
	known  time.Duration // how much of it that is by
	loudAs float64       // that of the sound that seemed to be somebody
	over   time.Duration // how long somebody was louder
	after  time.Duration // and how long once it had stopped
	heard  time.Duration // when the microphone last was
	voiced time.Duration // and when it had a voice
	any    bool          // voiced holds
	room   float64       // how loud it is with nobody speaking
	held   []heardSound
}

// may says the user can be read to: they aren't speaking.
func (a *aloud) may(now time.Duration) bool {
	return !a.any || now-a.voiced >= pauseFor
}

func (a *aloud) begin(now time.Duration) {
	*a = aloud{state: reading, begun: now, last: now, heard: a.heard, room: a.room, gain: a.gain / 2}
}

// on says it is being read.
func (a *aloud) on() bool { return a.state == reading }

// deaf says what the microphone hears isn't taken for the user's. Somebody who
// seems to speak over the reading is shown that they are heard at once.
func (a *aloud) deaf() bool { return a.state == reading || a.state == readOut }

// end is the reading being over, or stopped.
func (a *aloud) end(now time.Duration) {
	if a.state == reading {
		a.state, a.ended = readOut, now
	}
}

// plays is a moment of the reading, by its root mean square.
func (a *aloud) plays(now time.Duration, rms float64) {
	if a.state != reading {
		return
	}
	a.played = append(a.played, playedLevel{now, rms})
	if rms > 0 {
		a.last = now
	}
}

// echo is the loudest of what may still be heard of the reading.
func (a *aloud) echo(now time.Duration) (most float64) {
	n := 0
	for _, p := range a.played {
		if now-p.at <= echoFor {
			a.played[n], most = p, max(most, p.rms)
			n++
		}
	}
	a.played = a.played[:n]
	return most
}

// voice is the least that is somebody speaking.
func (a *aloud) voice() float64 { return max(audible, 3*a.room) }

// hears is a moment of the microphone, by its root mean square. It is true
// when somebody speaks over the reading, which is to stop.
func (a *aloud) hears(now time.Duration, rms float64) (stop bool) {
	step := min(max(now-a.heard, 0), 100*time.Millisecond)
	a.heard = now
	if a.state == notReading {
		a.room = min(rms, a.room*(1+step.Seconds()/10), roomMost)
		if a.room = max(a.room, audible/20); rms > a.voice() {
			a.voiced, a.any = now, true
		}
		return false
	}
	if a.state == spokenOver {
		since := now - a.ended
		if since > goneIn && rms > a.voice() {
			if a.after += step; a.after >= 2*overFor/5 {
				a.state = notReading // held goes with the next sound
				a.voiced, a.any = now, true
				return false
			}
		}
		if since > goneIn+afterFor {
			a.gain = max(a.gain, 2*a.loudAs) // the next one begins with half of it
			a.state, a.held = notReading, nil
		}
		return false
	}
	echo := a.echo(now)
	is := a.gain * echo * echoOver // as loud as the reading can be
	if rms > max(is, a.voice()) && (echo == 0 || a.known >= echoLearn) {
		a.over += step
		if echo > 0 {
			a.loudAs = max(a.loudAs, rms/echo)
		}
	} else {
		if a.over = max(a.over-step, 0); a.over == 0 {
			a.loudAs = 0
		}
		if echo >= audibly {
			a.known += step
			back := max(rms-2*a.room, 0) // the room's own noise isn't the reading
			a.gain = max(a.gain*(1-step.Seconds()/8), back/echo)
		}
	}
	switch {
	case a.over >= overFor:
		stop = a.state == reading
		if stop {
			a.ended = now
		}
		a.state, a.after = spokenOver, 0
		for len(a.held) > 0 && now-a.held[0].in > overKept {
			a.held = a.held[1:]
		}
		if is <= a.voice() { // the reading is hardly heard: it isn't that
			a.state, a.voiced, a.any = notReading, now, true
		}
	case a.over > 0: // it is seen first whether somebody speaks
	case a.state == readOut && now-a.ended > echoFor:
		a.state = notReading
		for len(a.held) > 0 && a.held[0].in < a.ended+goneIn {
			a.held = a.held[1:] // the rest may be an answer's beginning
		}
	case a.state == reading && (now-a.last > lostFor || a.last > a.begun && now-a.last > goneQuiet):
		a.state, a.held, stop = notReading, nil, true
	}
	return stop
}

// sound takes one packet of the microphone's and gives back what is to be
// sent now.
func (a *aloud) sound(s heardSound) []heardSound {
	out := append(a.held, s)
	if a.state == notReading {
		a.held = nil
		return out
	}
	most := overKept
	if a.state == spokenOver {
		most += goneIn + afterFor
	}
	for s.in-out[0].in > most {
		out = out[1:]
	}
	a.held = out
	return nil
}

var (
	linkWords = lazyre.New(`!?\[([^\]\n]*)\]\([^)\s]*\)`)
	listMarks = lazyre.New(`(?m:^[ \t]*[-+*>][ \t]+)`)
)

// readable is what is read of a model's words: not the marks that lay them
// out, nor marks alone.
func readable(s string) string {
	s = turn.Plain(linkWords.ReplaceAllString(s, "$1"))
	if s = strings.TrimSpace(listMarks.ReplaceAllString(s, "")); !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) {
		return ""
	}
	return s
}

// readAloud has say read to a user who talks to the model, with mu held.
func (e *Engine) readAloud(say string) {
	now := e.awake()
	if say = readable(say); say == "" || !e.mic || !e.listens() || !e.aloud.may(now) {
		return
	}
	e.aloud.begin(now)
	e.readings++
	n := e.readings
	e.fact("what it says is read aloud")
	go func() {
		e.reader.Lock()
		defer e.reader.Unlock()
		e.mu.Lock()
		on := e.readings == n && e.aloud.on()
		e.mu.Unlock()
		if !on {
			return // stopped before it began
		}
		if err := e.Host.Speak(n, say); err != nil {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.fact("it couldn't be read aloud")
			if e.readings == n {
				e.aloud.end(e.awake())
			}
		}
	}()
}

// hush stops the reading.
func (e *Engine) hush() {
	e.mu.Lock()
	on := e.aloud.on()
	e.aloud.end(e.awake())
	e.mu.Unlock()
	if on {
		e.stopReading()
	}
}

func (e *Engine) stopReading() {
	e.reader.Lock()
	defer e.reader.Unlock()
	e.Host.Hush()
}

// Played is a moment of what is read, by its root mean square.
func (e *Engine) Played(rms float64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.aloud.plays(e.awake(), rms)
}

// Spoken is reading n having come to its end by itself.
func (e *Engine) Spoken(n int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.readings == n {
		e.aloud.end(e.awake())
	}
}
