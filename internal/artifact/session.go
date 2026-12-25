package artifact

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/edit"
)

// Persistent per-artifact AI session threads for claude.use("session").
// Stored in <artifact>/sessions.json beside meta.json and comments.json.

const (
	sessionsName        = "sessions.json"
	MaxSessionThreads   = 32
	MaxSessionMessages  = 200
	MaxSessionMsgBytes  = 64 << 10
	maxSessionThreadLen = 64
)

// SessionMessage is one turn in an artifact's persistent AI session.
type SessionMessage struct {
	ID     string    `json:"id"`
	Thread string    `json:"thread,omitempty"`
	Role   string    `json:"role"` // "user" | "assistant"
	Text   string    `json:"text"`
	At     time.Time `json:"at"`
	// Status is "done", "streaming", "stopped", or "error".
	Status string `json:"status,omitempty"`
	Error  string `json:"error,omitempty"`
	// By is the magpie that writes it, while it is streaming (atwork.go)
	By string `json:"by,omitempty"`
}

var (
	sessionMu       sync.Mutex
	sessionWatchMu  sync.Mutex
	sessionWatchers = map[string]map[chan struct{}]struct{}{}
)

func sessionsPath(id string) string { return filepath.Join(folder(id), sessionsName) }

// SessionWatch returns a channel notified whenever artifact id's session
// messages change, and a stop function.
func SessionWatch(id string) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	sessionWatchMu.Lock()
	if sessionWatchers[id] == nil {
		sessionWatchers[id] = map[chan struct{}]struct{}{}
	}
	sessionWatchers[id][ch] = struct{}{}
	sessionWatchMu.Unlock()
	return ch, func() {
		sessionWatchMu.Lock()
		if m := sessionWatchers[id]; m != nil {
			delete(m, ch)
			if len(m) == 0 {
				delete(sessionWatchers, id)
			}
		}
		sessionWatchMu.Unlock()
	}
}

func notifySession(id string) {
	sessionWatchMu.Lock()
	for ch := range sessionWatchers[id] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	sessionWatchMu.Unlock()
}

// readSessionMessages is the artifact's sessions, a turn whose magpie is
// gone stopped.
func readSessionMessages(id string) ([]SessionMessage, error) {
	ms, gone, err := sure(func() ([]SessionMessage, error) { return savedSessionMessages(id) }, func(ms []SessionMessage) (gone map[string]string) {
		for _, m := range ms {
			if m.Status == "streaming" && !atWork(m.By, m.At) {
				gone = leftOut(gone, m.ID, m.By, m.At)
			}
		}
		return gone
	})
	for i, m := range ms {
		if _, ok := gone[m.ID]; ok {
			ms[i].Status = "stopped"
		}
	}
	return ms, err
}

// savedSessionMessages is the sessions as their file has them.
func savedSessionMessages(id string) ([]SessionMessage, error) {
	if !ValidID(id) {
		return nil, ErrNotFound
	}
	b, err := os.ReadFile(sessionsPath(id))
	if errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Stat(filepath.Join(folder(id), metaName)); err != nil {
			return nil, ErrNotFound
		}
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f struct {
		Messages []SessionMessage `json:"messages"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", sessionsPath(id), err)
	}
	return f.Messages, nil
}

func writeSessionMessages(id string, msgs []SessionMessage) error {
	if msgs == nil {
		msgs = []SessionMessage{}
	}
	for i, m := range msgs {
		switch {
		case m.Status != "streaming":
			msgs[i].By = ""
		case m.By == "":
			msgs[i].By = me()
		}
	}
	b, err := json.MarshalIndent(map[string]any{"messages": msgs}, "", "  ")
	if err != nil {
		return err
	}
	if err := edit.WriteAtomic(sessionsPath(id), b); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(folder(id), metaName)); errors.Is(err, fs.ErrNotExist) {
		// deleted while this was written, which made its folder again
		os.Remove(sessionsPath(id))
		os.Remove(folder(id))
		return ErrNotFound
	}
	_ = os.Chmod(sessionsPath(id), 0o600)
	notifySession(id)
	return nil
}

// SessionMessages returns all session messages for artifact id (filtered to
// thread when thread != "").
func SessionMessages(id, thread string) ([]SessionMessage, error) {
	sessionMu.Lock()
	defer sessionMu.Unlock()
	all, err := readSessionMessages(id)
	if err != nil {
		return nil, err
	}
	for i := range all {
		all[i].By = "" // the store's own
	}
	if thread == "" {
		return all, nil
	}
	out := make([]SessionMessage, 0, len(all))
	for _, m := range all {
		if m.Thread == thread {
			out = append(out, m)
		}
	}
	return out, nil
}

// SessionAppend validates and appends a message to artifact id's sessions.
func SessionAppend(id string, msg SessionMessage) (SessionMessage, error) {
	if len(msg.Thread) > maxSessionThreadLen || strings.ContainsFunc(msg.Thread, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return SessionMessage{}, fmt.Errorf("%w: invalid thread name", ErrInvalid)
	}
	if msg.Role != "user" && msg.Role != "assistant" {
		return SessionMessage{}, fmt.Errorf("%w: invalid role %q", ErrInvalid, msg.Role)
	}
	if !utf8.ValidString(msg.Text) || len(msg.Text) > MaxSessionMsgBytes {
		return SessionMessage{}, fmt.Errorf("%w: message exceeds %d bytes", ErrInvalid, MaxSessionMsgBytes)
	}
	if msg.ID == "" {
		msg.ID = randomID()
	}
	if msg.At.IsZero() {
		msg.At = time.Now().UTC()
	}
	if msg.Status == "" {
		msg.Status = "done"
	}

	sessionMu.Lock()
	defer sessionMu.Unlock()
	all, err := readSessionMessages(id)
	if err != nil {
		return SessionMessage{}, err
	}
	threads := map[string]int{}
	for _, m := range all {
		threads[m.Thread]++
	}
	if _, exists := threads[msg.Thread]; !exists && len(threads) >= MaxSessionThreads {
		return SessionMessage{}, fmt.Errorf("%w: at most %d session threads", ErrInvalid, MaxSessionThreads)
	}
	if threads[msg.Thread] >= MaxSessionMessages {
		return SessionMessage{}, fmt.Errorf("%w: at most %d messages per thread", ErrInvalid, MaxSessionMessages)
	}
	all = append(all, msg)
	if err := writeSessionMessages(id, all); err != nil {
		return SessionMessage{}, err
	}
	return msg, nil
}

// SessionUpdate updates an existing session message in place.
func SessionUpdate(id, msgID string, fn func(*SessionMessage)) error {
	sessionMu.Lock()
	defer sessionMu.Unlock()
	all, err := readSessionMessages(id)
	if err != nil {
		return err
	}
	idx := slices.IndexFunc(all, func(m SessionMessage) bool { return m.ID == msgID })
	if idx < 0 {
		return ErrNotFound
	}
	fn(&all[idx])
	if len(all[idx].Text) > MaxSessionMsgBytes {
		// cut between characters, not in one
		all[idx].Text = strings.ToValidUTF8(all[idx].Text[:MaxSessionMsgBytes], "")
	}
	return writeSessionMessages(id, all)
}
