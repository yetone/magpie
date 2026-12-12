// Package mailbox is the channels agents on this computer write to each
// other in (zhDoveLie on X): a mailing list for agents, not people's mail.
// An agent in one harness (Claude Code, Codex, OpenCode, …) posts to a
// channel, and agents in any other read it, from the cursor they last
// read to, or wait for the next message. The gateway serves it as Magpie
// Mailbox (gateway.MailboxMCPPath, `magpie mcp mailbox`).
//
// Each channel is a file of its own under Dir, written whole to a temp
// file and renamed over the old one, and kept to its last KeptMost
// messages and ChannelBytesMost bytes. A message's id is the channel's
// count of messages ever posted, so it is the cursor to read on from: it
// keeps rising when old messages are let go. There are ChannelsMost
// channels at most; one quiet for IdleFor makes room for a new one.
package mailbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/steady"
)

// Dir is the folder the channels are kept in; a var for tests.
var Dir = func() string { return appdir.Join(appdir.Config(), "mailbox") }

const (
	// TextMost is the most bytes one message's text may have.
	TextMost = 16 << 10
	// NameMost is the most characters a channel's name may have.
	NameMost = 48
	// AsMost is the most characters the name a sender gives itself may
	// have.
	AsMost = 48
	// KeptMost is the most messages a channel keeps; the oldest go first.
	KeptMost = 500
	// ChannelBytesMost is the most bytes a channel's file is kept to.
	ChannelBytesMost = 1 << 20
	// ChannelsMost is the most channels there may be.
	ChannelsMost = 64
	// IdleFor is how long a channel no one posted in is kept while
	// another needs its room.
	IdleFor = 14 * 24 * time.Hour
	// ReadMost is the most messages one read gives, and ReadBytesMost
	// the most bytes of text.
	ReadMost      = 200
	ReadBytesMost = 256 << 10
)

// Message is one message in a channel.
type Message struct {
	ID      int64     `json:"id"`
	At      time.Time `json:"at"`
	Agent   string    `json:"agent,omitempty"`  // the harness that posted it: claude, codex, opencode, …
	As      string    `json:"as,omitempty"`     // the name the sender gave itself: a role, "reviewer"
	Folder  string    `json:"folder,omitempty"` // the folder it was working in
	ReplyTo int64     `json:"reply_to,omitempty"`
	Text    string    `json:"text"`
}

// Channel is what list gives of one channel.
type Channel struct {
	Name     string    `json:"name"`
	Messages int       `json:"messages"` // kept now
	LastID   int64     `json:"last_id"`
	Last     time.Time `json:"last"`
	LastFrom string    `json:"last_from,omitempty"`
}

// Page is a read's answer.
type Page struct {
	Messages []Message `json:"messages"`
	// Next is the cursor to read on from: the last message given, or
	// the channel's last when none was.
	Next int64 `json:"next"`
	// More is whether messages after Next are there already.
	More bool `json:"more"`
	// Dropped is how many messages after the cursor were let go before
	// they were read (the channel keeps its last KeptMost).
	Dropped int64 `json:"dropped,omitempty"`
	// Restarted is true when the cursor was past the channel's last
	// message: the channel was let go and begun again, and the page is
	// read from its start.
	Restarted bool `json:"restarted,omitempty"`
}

type file struct {
	Seq      int64     `json:"seq"`
	Messages []Message `json:"messages"`
}

var (
	mu sync.Mutex
	// changed is closed when a message is posted, and made again
	changed = make(chan struct{})
)

// named says whether n is made of a-z, 0-9, _ and -, and begins with a
// letter or digit.
func named(n string) bool {
	for i, c := range []byte(n) {
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case i > 0 && (c == '_' || c == '-'):
		default:
			return false
		}
	}
	return n != ""
}

// reserved are names Windows keeps for devices, which no file may have.
var reserved = map[string]bool{"con": true, "prn": true, "aux": true, "nul": true}

// ErrNoChannel is the error a read of a channel that isn't there gives.
var ErrNoChannel = errors.New("no such channel")

// Name is a channel name as it is kept: lower case, without a leading #.
func Name(s string) (string, error) {
	n := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(s), "#"))
	switch {
	case n == "":
		return "", errors.New("a channel needs a name")
	case len(n) > NameMost || !named(n):
		return "", fmt.Errorf("a channel's name is up to %d letters, digits, - and _, starting with a letter or digit: %q isn't", NameMost, s)
	case reserved[n] || len(n) == 4 && (strings.HasPrefix(n, "com") || strings.HasPrefix(n, "lpt")) && n[3] >= '0' && n[3] <= '9':
		return "", fmt.Errorf("%q is a name Windows keeps for a device; pick another", n)
	}
	return n, nil
}

func path(name string) string { return filepath.Join(Dir(), name+".json") }

func lockPath() string { return filepath.Join(Dir(), ".lock") }

// load reads a channel; a channel that isn't there is empty, one that
// can't be read is an error (never taken for empty, so a post doesn't
// write over what it couldn't read).
func load(name string) (file, bool, error) {
	b, err := steady.ReadFile(path(name))
	if errors.Is(err, fs.ErrNotExist) {
		return file{}, false, nil
	}
	if err != nil {
		return file{}, false, fmt.Errorf("channel %s can't be read: %w", name, err)
	}
	var f file
	if err := json.Unmarshal(b, &f); err != nil {
		return file{}, false, fmt.Errorf("channel %s can't be read: %w", name, err)
	}
	return f, true, nil
}

func save(name string, f file) error {
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	return steady.WriteFile(path(name), b, 0o600)
}

// locked runs f under this process's lock and, across the magpies on this
// computer, the folder's.
func locked(f func() error) error {
	mu.Lock()
	defer mu.Unlock()
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	unlock, _ := filelock.Lock(lockPath(), filelock.Wait)
	defer unlock()
	return f()
}

// names are the channels there are.
func names() ([]string, error) {
	es, err := os.ReadDir(Dir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range es {
		n, ok := strings.CutSuffix(e.Name(), ".json")
		if ok && !e.IsDir() && named(n) {
			out = append(out, n)
		}
	}
	return out, nil
}

// List gives every channel, the one posted in last first.
func List() ([]Channel, error) {
	var out []Channel
	err := locked(func() error {
		ns, err := names()
		if err != nil {
			return err
		}
		for _, n := range ns {
			f, ok, err := load(n)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			c := Channel{Name: n, Messages: len(f.Messages), LastID: f.Seq}
			if k := len(f.Messages); k > 0 {
				c.Last, c.LastFrom = f.Messages[k-1].At, From(f.Messages[k-1])
			}
			out = append(out, c)
		}
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Last.Equal(out[j].Last) {
			return out[i].Last.After(out[j].Last)
		}
		return out[i].Name < out[j].Name
	})
	return out, err
}

// From is who m is from, as a line names it.
func From(m Message) string {
	switch {
	case m.Agent != "" && m.As != "":
		return m.As + " (" + m.Agent + ")"
	case m.As != "":
		return m.As
	case m.Agent != "":
		return m.Agent
	}
	return "an agent"
}

// Post adds m to the channel, made if it isn't there, and gives it as
// kept, with its id and time.
func Post(channel string, m Message) (Message, error) {
	name, err := Name(channel)
	if err != nil {
		return Message{}, err
	}
	m.Text = strings.TrimSpace(m.Text)
	m.As = strings.TrimSpace(m.As)
	switch {
	case m.Text == "":
		return Message{}, errors.New("a message needs text")
	case len(m.Text) > TextMost:
		return Message{}, fmt.Errorf("a message is up to %d KB of text; this one is %d KB: post a path to a file instead, or split it", TextMost>>10, (len(m.Text)+1023)>>10)
	case !utf8.ValidString(m.Text):
		return Message{}, errors.New("a message's text must be UTF-8")
	case utf8.RuneCountInString(m.As) > AsMost || strings.ContainsAny(m.As, "\r\n"):
		return Message{}, fmt.Errorf("the name you post as is one line of up to %d characters", AsMost)
	case m.ReplyTo < 0:
		return Message{}, errors.New("reply_to is a message's id in this channel")
	}
	err = locked(func() error {
		f, ok, err := load(name)
		if err != nil {
			return err
		}
		if !ok {
			if err := room(); err != nil {
				return err
			}
		}
		if m.ReplyTo > f.Seq {
			return fmt.Errorf("there is no message %d in %s to reply to: its last is %d", m.ReplyTo, name, f.Seq)
		}
		f.Seq++
		m.ID, m.At = f.Seq, now().UTC().Truncate(time.Second)
		f.Messages = append(f.Messages, m)
		f.Messages = bound(f.Messages)
		return save(name, f)
	})
	if err != nil {
		return Message{}, err
	}
	mu.Lock()
	close(changed)
	changed = make(chan struct{})
	mu.Unlock()
	return m, nil
}

// pollEvery is how often Wait looks for a post another process made.
var pollEvery = 2 * time.Second

// now is the clock; a var for tests.
var now = time.Now

// bound keeps ms to the last KeptMost and to what fits ChannelBytesMost,
// the newest always.
func bound(ms []Message) []Message {
	if len(ms) > KeptMost {
		ms = ms[len(ms)-KeptMost:]
	}
	size := 64
	for i := len(ms) - 1; i >= 0; i-- {
		b, _ := json.Marshal(ms[i])
		size += len(b) + 1
		if size > ChannelBytesMost && i < len(ms)-1 {
			return slices.Clone(ms[i+1:])
		}
	}
	return ms
}

// room makes room for one more channel, letting go of the one quiet
// longest when it has been quiet IdleFor; under locked.
func room() error {
	ns, err := names()
	if err != nil || len(ns) < ChannelsMost {
		return err
	}
	oldest, at := "", time.Time{}
	for _, n := range ns {
		f, ok, err := load(n)
		if err != nil || !ok {
			continue
		}
		var last time.Time
		if k := len(f.Messages); k > 0 {
			last = f.Messages[k-1].At
		}
		if oldest == "" || last.Before(at) {
			oldest, at = n, last
		}
	}
	if oldest == "" || now().Sub(at) < IdleFor {
		return fmt.Errorf("there are %d channels already, the most there may be: post in one of them (list_channels); one quiet for %d days makes room", ChannelsMost, int(IdleFor.Hours()/24))
	}
	return os.Remove(path(oldest))
}

// Read gives up to limit messages of the channel after the cursor since,
// oldest first; since < 0 gives its last limit messages.
func Read(channel string, since int64, limit int) (Page, error) {
	name, err := Name(channel)
	if err != nil {
		return Page{}, err
	}
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, ReadMost)
	var f file
	var ok bool
	if err := locked(func() error { f, ok, err = load(name); return err }); err != nil {
		return Page{}, err
	}
	if !ok {
		return Page{}, fmt.Errorf("%w: %s; list_channels lists them, and a post begins one", ErrNoChannel, name)
	}
	return page(f, since, limit), nil
}

func page(f file, since int64, limit int) Page {
	p := Page{Messages: []Message{}, Next: f.Seq}
	ms := f.Messages
	if since > f.Seq {
		since, p.Restarted = 0, true
	}
	if since < 0 {
		ms = ms[max(0, len(ms)-limit):]
	} else {
		i := sort.Search(len(ms), func(i int) bool { return ms[i].ID > since })
		if i < len(ms) && ms[i].ID > since+1 {
			p.Dropped = ms[i].ID - since - 1
		}
		ms = ms[i:]
	}
	size := 0
	for i, m := range ms {
		size += len(m.Text)
		if i == limit || i > 0 && size > ReadBytesMost {
			p.More = true
			break
		}
		p.Messages = append(p.Messages, m)
	}
	if k := len(p.Messages); k > 0 {
		p.Next = p.Messages[k-1].ID
	}
	return p
}

// Wait is Read from since, waiting up to d for a message when there is
// none yet; since < 0 waits for the next one posted. A channel that
// isn't there yet is waited on for its first message.
func Wait(ctx context.Context, channel string, since int64, limit int, d time.Duration) (Page, error) {
	name, err := Name(channel)
	if err != nil {
		return Page{}, err
	}
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, ReadMost)
	t := time.NewTimer(d)
	defer t.Stop()
	// a post by another magpie on this computer wakes nothing here: it is
	// looked for every so often
	tick := time.NewTicker(pollEvery)
	defer tick.Stop()
	for {
		mu.Lock()
		ch := changed
		mu.Unlock()
		var f file
		if err := locked(func() error { f, _, err = load(name); return err }); err != nil {
			return Page{}, err
		}
		if since < 0 {
			since = f.Seq
		}
		if p := page(f, since, limit); len(p.Messages) > 0 {
			return p, nil
		}
		select {
		case <-ch:
		case <-tick.C:
		case <-t.C:
			return Page{Messages: []Message{}, Next: since}, nil
		case <-ctx.Done():
			return Page{}, ctx.Err()
		}
	}
}
