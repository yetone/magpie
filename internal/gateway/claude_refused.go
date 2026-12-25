package gateway

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// A message Claude Code's interactive mode didn't take whole is asked
// again once as claude -p (unpastedCode). A long one costs a minute and a
// half before that is known, so the bridge remembers which it was, by its
// fingerprint, and the conversation's next requests aren't pasted it
// again. ccdcn on X: one message of 372,795 characters was pasted four
// times in one request, 374 seconds, and its client had given up at 300.

// refusedMost is how many such messages the bridge keeps, the oldest let
// go first.
const refusedMost = 256

// messageMark is the fingerprint of a conversation up to a message and of
// that message.
type messageMark struct {
	// all is the conversation's, as a run finds its next turn by
	// (hashMessages), for a client may send the turns before it back
	// spaced or split otherwise
	all [sha256.Size]byte
	// last is the message's own, to the letter: one edited or shortened
	// is another, and the interactive mode is given it
	last [sha256.Size]byte
}

// refusedText is a message of text the interactive mode of the Claude
// Code by didn't take, and when.
type refusedText struct {
	last [sha256.Size]byte
	by   string
	at   time.Time
}

// refusedMessages are those refused within unpastedFor, by the
// conversation up to them (messageMark.all): never their words.
type refusedMessages struct {
	mu sync.Mutex
	m  map[[sha256.Size]byte]refusedText
}

// add keeps that the Claude Code by didn't take the message of mark.
func (r *refusedMessages) add(mark messageMark, by string) {
	now := time.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.m == nil {
		r.m = map[[sha256.Size]byte]refusedText{}
	}
	r.m[mark.all] = refusedText{last: mark.last, by: by, at: now}
	for k, v := range r.m {
		if now.Sub(v.at) >= unpastedFor {
			delete(r.m, k)
		}
	}
	for len(r.m) > refusedMost {
		var oldest [sha256.Size]byte
		at := now
		for k, v := range r.m {
			if k != mark.all && !v.at.After(at) {
				oldest, at = k, v.at
			}
		}
		delete(r.m, oldest)
	}
}

// through is how many of msgs there are up to and with the last one the
// Claude Code by names didn't take in this conversation, 0 when it took
// them all as far as is known.
func (r *refusedMessages) through(msgs []Message, by func() string) int {
	r.mu.Lock()
	kept := len(r.m)
	r.mu.Unlock()
	if kept == 0 {
		return 0
	}
	said, of := asSaid(msgs)
	marks := make([][sha256.Size]byte, len(said))
	h := sha256.New()
	hashMessages(h, said, func(i int) { h.Sum(marks[i][:0]) })
	n, now := 0, time.Now()
	for i := len(said) - 1; i >= 0 && n == 0; i-- {
		r.mu.Lock()
		was, ok := r.m[marks[i]]
		r.mu.Unlock()
		if ok && now.Sub(was.at) < unpastedFor && was.last == exactly(said[i]) && was.by == by() {
			n = of[i] + 1
		}
	}
	return n
}

// messageMarkOf is the fingerprint of msgs' last message in its conversation.
func messageMarkOf(msgs []Message) (m messageMark) {
	said, _ := asSaid(msgs)
	h := sha256.New()
	hashMessages(h, said, nil)
	h.Sum(m.all[:0])
	if len(said) > 0 {
		m.last = exactly(said[len(said)-1])
	}
	return m
}

// asSaid is msgs with the user's messages mergeTurns joined into one apart
// again, and which of msgs each was in: a message refused is still in the
// conversation once the user has said "go on" after it.
func asSaid(msgs []Message) (said []Message, of []int) {
	for i, m := range msgs {
		from := 0
		for j, p := range m.Parts {
			if j > from && (p.starts || p.opens) {
				said, of = append(said, Message{Role: m.Role, Parts: m.Parts[from:j]}), append(of, i)
				from = j
			}
		}
		said, of = append(said, Message{Role: m.Role, Parts: m.Parts[from:]}), append(of, i)
	}
	return said, of
}

// exactly is a fingerprint of m's words and media as they are.
func exactly(m Message) (sum [sha256.Size]byte) {
	h := sha256.New()
	for _, p := range m.Parts {
		fmt.Fprintf(h, "%v %d %d %d\x00", p.Kind, len(p.Text), len(p.Data), len(p.URL))
		_, _ = h.Write([]byte(p.Text))
		_, _ = h.Write([]byte(p.Data))
		_, _ = h.Write([]byte(p.URL))
	}
	h.Sum(sum[:0])
	return sum
}

// id tells this Claude Code from another on the machine: what one doesn't
// take, another may.
func (c claudeCLI) id() string {
	if c.wsl != nil {
		return "wsl\x00" + c.wsl.Distro + "\x00" + c.wsl.Path
	}
	return c.path
}

// claudeFor is the id of the Claude Code a run for a is started with, ""
// when there is none.
func claudeFor(a newerAsk) string {
	if p := newerClaudeFor(a); p != "" {
		return claudeCLI{path: p}.id()
	}
	b, err := claudeBinary()
	if err != nil {
		return ""
	}
	return b.id()
}

// begunReply is a client's open stream, its reply's start and keepalives
// in it and nothing else, that a turn asked again goes on in.
type begunReply struct {
	sw  *sseWriter
	enc streamEncoder
}

// fail ends the stream with an error, noting the status it would have been
// answered with before the stream began, and is the status the client has.
func (b *begunReply) fail(w http.ResponseWriter, code int, said string) int {
	b.enc.event(Event{Kind: KError, Text: saysPassing(code, said), Status: code})
	noteSaidStatus(w, code)
	return http.StatusOK
}

// noteAskedTwice notes on a try's writer that its account was asked twice
// already, in one stream (askedTwiceHeader).
func noteAskedTwice(w http.ResponseWriter) {
	if h, ok := w.(*holdWriter); ok {
		h.note(askedTwiceHeader, "1")
	}
}
