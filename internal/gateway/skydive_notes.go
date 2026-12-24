package gateway

// What a Skydive session the gateway reads (skydive_open.go) said, kept
// as text for the pages that show a call's bodies: what the user typed,
// each thing the model did, its labels, its safety checks and how it
// ended. The picture and the sound are never kept.

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/skydive/record"
	"github.com/yetone/magpie/internal/skydive/turn"
)

// skydiveNoteMost is the longest one value is written out: a drag names
// every point it passes.
const skydiveNoteMost = 2000

// skydiveNotes are one session's. The zero value counts and keeps no text.
type skydiveNotes struct {
	mu    sync.Mutex
	start time.Time
	keep  bool // its text, and not only how much there was
	// by is who works the screen, "" for ChatGPT
	by   string
	text []byte
	cut  bool
	// typed is how many messages the user typed, said how many they said
	// aloud and were written down, and did how many commands the model
	// gave, by kind
	typed int
	said  int
	did   map[string]int
}

// Text is what was noted so far, and whether there was more than is kept.
func (n *skydiveNotes) Text() (string, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return string(n.text), n.cut
}

// forget lets go of the text, and keeps no more: Show request content is
// off.
func (n *skydiveNotes) forget() {
	if n == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.keep, n.text, n.cut = false, nil, false
}

// done says how much there was, for the log, which has none of the words:
// "2 messages, 14 commands (9 click, 5 type)".
func (n *skydiveNotes) done() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	kinds := make([]string, 0, len(n.did))
	all := 0
	for k, c := range n.did {
		kinds, all = append(kinds, k), all+c
	}
	slices.SortFunc(kinds, func(a, b string) int {
		if d := n.did[b] - n.did[a]; d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	out := fmt.Sprintf("%d messages typed, ", n.typed)
	if n.said > 0 {
		out += fmt.Sprintf("%d said, ", n.said)
	}
	out += fmt.Sprintf("%d commands", all)
	if len(kinds) > 8 {
		kinds = append(kinds[:8], "more")
	}
	for i, k := range kinds {
		if c := n.did[k]; c > 0 {
			kinds[i] = strconv.Itoa(c) + " " + record.Word(k)
		}
	}
	if all > 0 {
		out += " (" + strings.Join(kinds, ", ") + ")"
	}
	return out
}

// say notes a line, with how far into the session it was.
func (n *skydiveNotes) say(line string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.sayLocked(line)
}

func (n *skydiveNotes) sayLocked(line string) {
	if !n.keep || n.cut {
		return
	}
	at := time.Since(n.start)
	line = fmt.Sprintf("%d:%02d.%d  %s\n", int(at.Minutes()), int(at.Seconds())%60, at.Milliseconds()/100%10, line)
	if len(n.text)+len(line) > callBodyLimit {
		n.cut = true
		return
	}
	n.text = append(n.text, line...)
}

// up notes a message of the client's, as it goes to ChatGPT.
func (n *skydiveNotes) up(msg []byte) {
	switch gjson.GetBytes(msg, "type").Str {
	case "input.text.append":
		n.mu.Lock()
		how := "typed: "
		if gjson.GetBytes(msg, "source").Str == turn.Spoken {
			how = "said: "
			n.said++
		} else {
			n.typed++
		}
		n.sayLocked(how + skydiveCut(gjson.GetBytes(msg, "text").String()))
		n.mu.Unlock()
	case "computer.command.results":
		// one that was done needs no line of its own
		gjson.GetBytes(msg, "results").ForEach(func(_, r gjson.Result) bool {
			if st := r.Get("status").Str; st != "succeeded" {
				n.say(strings.TrimSpace("not done (" + st + "): " + r.Get("code").Str))
			}
			return true
		})
	case "session.close":
		n.say("the client closed the session")
	}
}

// down notes a message of ChatGPT's, as it came.
func (n *skydiveNotes) down(msg []byte) {
	switch gjson.GetBytes(msg, "type").Str {
	case "computer.commands":
		gjson.GetBytes(msg, "updates").ForEach(func(_, u gjson.Result) bool {
			// any other is a command still being written, or taken back
			if op := u.Get("op").Str; op == "" || op == "ready" {
				n.did1(u.Get("command"))
			}
			return true
		})
	case "computer.label.updated":
		label := gjson.GetBytes(msg, "label")
		if label.Str == "" {
			label = gjson.GetBytes(msg, "text")
		}
		if label.Str != "" {
			n.say("label: " + skydiveCut(label.Str))
		}
	case "computer.safety.finished":
		got := gjson.GetManyBytes(msg, "outcome", "status", "explanation")
		how := got[0].String()
		if how == "" {
			how = got[1].String()
		}
		n.say(strings.TrimSuffix("safety check: "+how+": "+skydiveCut(strings.Join(strings.Fields(got[2].String()), " ")), ": "))
	case "error":
		e := gjson.GetBytes(msg, "error")
		if !e.IsObject() {
			e = gjson.ParseBytes(msg)
		}
		n.say(strings.TrimSpace(n.whose() + "'s error: " + e.Get("code").String() + " " + skydiveCut(e.Get("message").String())))
	case turn.FinishedEvent:
		n.say(strings.TrimSpace("finished: " + skydiveCut(turn.ParseFinished(msg))))
	case "session.created":
		n.say(strings.TrimSpace("the session began: " + gjson.GetBytes(msg, "session.id").String()))
	case "session.closed":
		n.say(strings.TrimSpace(n.whose() + " closed the session: " + gjson.GetBytes(msg, "reason").String()))
	}
}

func (n *skydiveNotes) whose() string { return cmp.Or(n.by, "ChatGPT") }

// did1 notes one command: its kind, then what it was given, in the order
// it came ("click x 400 y 300").
func (n *skydiveNotes) did1(c gjson.Result) {
	kind := strings.TrimPrefix(c.Get("type").Str, "computer.")
	if kind == "" || len(kind) > 40 {
		kind = "unnamed"
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.did == nil {
		n.did = map[string]int{}
	}
	if n.did[kind] > 0 || len(n.did) < 100 {
		n.did[kind]++
	}
	if !n.keep || n.cut {
		return
	}
	line := []byte(kind)
	c.ForEach(func(k, v gjson.Result) bool {
		switch {
		case k.Str == "type" || k.Str == "timestamp" || v.Type == gjson.Null:
		case v.Type == gjson.String:
			line = strconv.AppendQuote(append(append(append(line, ' '), k.Str...), ' '), skydiveCut(v.Str))
		default:
			line = append(append(append(append(line, ' '), k.Str...), ' '), skydiveCut(v.Raw)...)
		}
		return len(line) < 4*skydiveNoteMost
	})
	n.sayLocked(string(line))
}

func skydiveCut(s string) string {
	if len(s) <= skydiveNoteMost {
		return s
	}
	return strings.ToValidUTF8(s[:skydiveNoteMost], "") + "…"
}
