package skydive

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/skydive/record"
)

// fact puts a line into the client's record.
func (e *Engine) fact(format string, a ...any) {
	e.Tell(Note{Note: "fact", Body: fmt.Sprintf(format, a...)})
}

// tally is what goes too fast for a line of its own: each picture and each
// event since the last line of it.
type tally struct {
	mu                   sync.Mutex
	since                time.Time
	sent, whole, dropped int
	bytes                int
	old                  time.Duration // of the pictures sent, from when they were taken
	oldest               time.Duration
	heard                map[string]int // the events, by type
	lost                 float64        // the worst the far side said
	rtt                  time.Duration
}

// tallyEvery is how often there is a line of it.
const tallyEvery = 10 * time.Second

// again begins it anew.
func (t *tally) again(now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.zero(now)
}

func (t *tally) zero(now time.Time) {
	t.since, t.sent, t.whole, t.dropped, t.bytes, t.old, t.oldest = now, 0, 0, 0, 0, 0, 0
	t.heard, t.lost, t.rtt = nil, 0, 0
}

// picture counts one of n bytes, taken old ago; went is that it was sent.
func (t *tally) picture(n int, whole, went bool, old time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !went {
		t.dropped++
		return
	}
	t.sent++
	t.bytes += n
	if whole {
		t.whole++
	}
	t.old += old
	t.oldest = max(t.oldest, old)
}

func (t *tally) event(kind string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.heard == nil {
		t.heard = map[string]int{}
	}
	t.heard[record.Word(kind)]++
}

func (t *tally) quality(lost float64, rtt time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lost, t.rtt = max(t.lost, lost), max(t.rtt, rtt)
}

// line is what there was since the last, and "" when that was nothing.
func (t *tally) line(now time.Time, bitrate int) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	defer t.zero(now)
	var said []string
	say := func(format string, a ...any) { said = append(said, fmt.Sprintf(format, a...)) }
	if t.sent > 0 {
		say("%d pictures sent, %d of them whole, %d KB, %d ms old on average and %d ms at most", t.sent, t.whole, t.bytes>>10,
			t.old.Milliseconds()/int64(t.sent), t.oldest.Milliseconds())
	}
	if t.dropped > 0 {
		say("%d pictures not sent, as there was no connection", t.dropped)
	}
	if t.rtt > 0 || t.lost > 0 {
		say("%.1f%% of packets lost, %d ms there and back at worst, %d kbit/s aimed at", 100*t.lost, t.rtt.Milliseconds(), bitrate/1000)
	}
	kinds := slices.SortedFunc(maps.Keys(t.heard), func(a, b string) int { return cmp.Or(t.heard[b]-t.heard[a], strings.Compare(a, b)) })
	if len(kinds) > 0 {
		s := "came"
		for i, k := range kinds {
			if i > 0 {
				s += ","
			}
			s += fmt.Sprintf(" %s ×%d", k, t.heard[k])
		}
		say("%s", s)
	}
	if len(said) == 0 {
		return ""
	}
	return fmt.Sprintf("in %.0f s: %s", now.Sub(t.since).Seconds(), strings.Join(said, "; "))
}

// count puts the tally into the record.
func (e *Engine) count() {
	e.mu.Lock()
	b := e.bitrate
	e.mu.Unlock()
	if s := e.tally.line(e.clock(), b); s != "" {
		e.fact("%s", s)
	}
}

// did is the line of a command: what kind, how it went and where its time
// went. at is when it was begun.
func (e *Engine) did(u Update, at time.Time, err error) {
	how := "done"
	if err != nil {
		how = "not done, " + record.Word(ResultOf("", 0, err).Code)
	}
	seen := "no picture named"
	if d := u.Got.Sub(u.Seen); d > 0 {
		seen = fmt.Sprintf("by a picture from %d ms before it came", d.Milliseconds())
	}
	e.fact("%s: %s; %s, waited %d ms, took %d ms", record.Word(cmp.Or(u.Command.Kind(), "a command")), how, seen,
		at.Sub(u.Got).Milliseconds(), e.clock().Sub(at).Milliseconds())
}

// sizeOf is a display's as the record has it.
func sizeOf(d Display) string {
	s := fmt.Sprintf("%.0f×%.0f", d.W, d.H)
	if d.Pixels > 0 {
		s += fmt.Sprintf(" at %g×", d.Pixels)
	}
	return s
}

// showing is the line of what the model is shown from now on.
func (e *Engine) showing(s shot) {
	ds := e.Host.Displays()
	n := 1 + slices.IndexFunc(ds, func(d Display) bool { return d.ID == s.ID })
	beside := ""
	if len(s.all) > 0 {
		beside = ", with small ones of all"
	}
	e.fact("it is shown display %d of %d, %s, as %d×%d%s", n, len(ds), sizeOf(s.Display), s.frame.W, s.frame.H, beside)
}

// asks are the orders the record has: the user's, and those that begin or end
// something. What a text says isn't in it.
var asks = map[string]string{
	"start": "asked to start", "ahead": "connects ahead", "end": "asked to end", "text": "asked for something",
	"stop": "asked to stop", "pause": "asked to pause", "resume": "asked to go on", "approve": "said to go on with it",
	"reject": "called it off", "display": "asked for another display", "speed": "asked for another speed",
	"clear": "asked for the drawings to go",
}

// ordered records an order, with mu held.
func (c *Client) ordered(o Order) {
	s := asks[o.Do]
	switch o.Do {
	case "voice":
		s = "asked for the voice " + onOff(o.On)
	case "mute":
		s = "asked for the microphone " + onOff(!o.On)
	}
	if s == "" {
		return
	}
	c.Record.Add("%s%s", s, record.Because(o.Reason, ""))
}

// noted puts a note of the engine's into the record, with mu held, but for
// what the model wrote and what was asked.
func (c *Client) noted(n Note) {
	add := c.Record.Add
	switch n.Note {
	case "status":
		s := fmt.Sprintf("screen recording %s, accessibility %s, microphone %s; displays:", grantOf(n.Grants, ScreenRecording), grantOf(n.Grants, Accessibility), grantOf(n.Grants, Microphone))
		for _, d := range n.Displays {
			s += " " + sizeOf(d)
			if d.Main {
				s += " (main)"
			}
		}
		if s != c.stated {
			c.stated = s
			add("%s", s)
		}
	case "ahead":
		add("the connection made ahead ended%s", because(n))
	case "offer":
		add("asks the gateway for a session")
	case "state":
		s := "now " + record.Word(n.State)
		if n.Voice {
			s += ", microphone " + onOff(!n.Muted)
		}
		if s += because(n); s != c.stood { // told for what it says it does, too
			c.stood = s
			add("%s", s)
		}
	case "review":
		add("asks first, for %.0f ms", n.MS)
	case "safety":
		add("safety check %s%s", record.Word(n.State), record.Because(n.Reason, "")) // why is about what was asked
	case "error":
		add("an error%s", because(n))
	}
}

// own are the reasons that come with this app's words, or macOS's.
var own = []string{"capture", "connection", "microphone", "permission", "error", "invalid_order"}

// because is why a note says so. Another's words may name an account, or
// give back what was asked, so of those there is only the code.
func because(n Note) string {
	switch {
	case slices.Contains(own, n.Reason):
		return record.Because(n.Reason, n.Error)
	case n.Reason == "refused": // begins with the gateway's code
		code, _, _ := strings.Cut(n.Error, ":")
		return record.Because(n.Reason, code)
	case n.Reason == "closed" && n.Error != "":
		return record.Because(n.Reason, record.Word(n.Error))
	}
	return record.Because(n.Reason, "")
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func grantOf(l []Grant, p Permission) string {
	if int(p) >= len(l) {
		return "unknown"
	}
	switch l[p] {
	case Granted:
		return "allowed"
	case Denied:
		return "refused"
	}
	return "not asked yet"
}
