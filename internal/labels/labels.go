// Package labels keeps the labels a user puts on sessions, in
// session-labels.json beside magpie's settings: which session (by its
// agent and id) has which labels, and when each was put on or taken off.
//
// The file goes to the user's other computers with shared usage (davsync)
// and in a backup's usage part (backup.WithUsage), and is merged there: for
// each session and label the later change stands, and of two at the same
// moment the label stays. A label taken off is kept as such for a year, so
// a computer that last synced before that doesn't bring it back.
package labels

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/filememo"
)

// MaxName is how long a label can be, in characters.
const MaxName = 40

// maxKey is the longest agent:id taken from another computer's file.
const maxKey = 512

// goneFor is how long a label taken off is remembered.
const goneFor = 365 * 24 * time.Hour

// longID is how long a session's id is for it to be matched by the id
// alone: the gateway and the agent's own files can name one conversation's
// agent differently, and a UUID is nobody else's. A short one ("1", a
// title) is only its own agent's.
const longID = 16

var mu = filelock.Mutex{Path: func() string { return Path() + ".lock" }}

// Path is session-labels.json, in this computer's config folder.
func Path() string { return appdir.Join(appdir.Config(), "session-labels.json") }

// Ref names a session: its agent's id and its own.
type Ref struct {
	Agent string `json:"agent"`
	ID    string `json:"id"`
}

func (r Ref) key() string { return r.Agent + ":" + r.ID }

// RefOf is the session a gateway key, "agent|id", names.
func RefOf(key string) (Ref, bool) {
	agent, id, ok := strings.Cut(key, "|")
	return Ref{agent, id}, ok && agent != "" && id != ""
}

// known is the id a session is matched by alone, "" for a short one, which
// only its own agent's name tells. ZCode's database gives an id a prefix
// its requests leave out (sessions.GatewayKeys).
func known(id string) string {
	bare, ok := strings.CutPrefix(id, "sess_subagent_agent_")
	if !ok {
		bare = strings.TrimPrefix(id, "sess_")
	}
	if len(bare) < longID {
		return ""
	}
	return bare
}

// change is a label put on a session, or taken off it.
type change struct {
	At   int64 `json:"at"` // Unix ms
	Gone bool  `json:"gone,omitempty"`
}

// file is session-labels.json: "agent:id" -> label -> its last change.
type file struct {
	Sessions map[string]map[string]change `json:"sessions"`
}

// Count is a label and how many sessions have it.
type Count struct {
	Name string `json:"name"`
	N    int    `json:"n"`
}

// View is the labels as they were read, for looking up. The zero View has
// none. It is shared: nothing of it is to be changed.
type View struct {
	of     map[string][]string // by agent:id
	byID   map[string][]string // by known(id) alone
	counts []Count
	stamp  string
}

// None is no label on any session.
func (v View) None() bool { return len(v.of) == 0 }

// Stamp changes when a label does, and is "" with none.
func (v View) Stamp() string { return v.stamp }

// Counts is each label and how many sessions have it, in name order.
func (v View) Counts() []Count { return v.counts }

// Of is the labels of the session agent knows as id, in name order.
func (v View) Of(agent, id string) []string {
	if len(v.of) == 0 || id == "" {
		return nil
	}
	if k := known(id); k != "" {
		return v.byID[k]
	}
	return v.of[Ref{agent, id}.key()]
}

// Has is whether the session agent knows as id has label.
func (v View) Has(agent, id, label string) bool {
	return slices.Contains(v.Of(agent, id), label)
}

// OfAny is the labels of the session known by any of refs, in name order.
func (v View) OfAny(refs ...Ref) []string {
	if len(v.of) == 0 {
		return nil
	}
	var out []string
	for _, r := range refs {
		for _, l := range v.Of(r.Agent, r.ID) {
			if !slices.Contains(out, l) {
				out = append(out, l)
			}
		}
	}
	slices.SortFunc(out, byName)
	return out
}

// Read is the labels now. A file that can't be read or parsed is an error,
// not no labels.
func Read() (View, error) {
	v, err := filememo.Read("session-labels", Path(), func(b []byte) (View, error) {
		f, err := parse(b)
		if err != nil {
			return View{}, err
		}
		return f.view(), nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return View{}, nil
	}
	return v, err
}

// Name is s as a label is kept: one line, trimmed, at most MaxName
// characters; "" when nothing of it is left.
func Name(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if !unicode.IsGraphic(r) && r != '\u200d' { // a joiner is part of an emoji
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > MaxName {
		s = strings.TrimSpace(string([]rune(s)[:MaxName]))
	}
	return s
}

// Set puts label on each of the sessions, or takes it off. Each session is
// given by every name it goes by, its own first: a label is put under that
// one, and taken off under all. A new label that differs from one there is
// only by case is that one. It gives back the label as kept.
func Set(sessions [][]Ref, label string, on bool) (string, error) {
	return set(sessions, label, on, time.Now())
}

func set(sessions [][]Ref, label string, on bool, now time.Time) (string, error) {
	label = Name(label)
	if label == "" {
		return "", errors.New("a label needs a name")
	}
	mu.Lock()
	defer mu.Unlock()
	f, err := read()
	if err != nil {
		return "", err
	}
	label = f.spelled(label)
	changed := false
	put := func(key string, gone bool) {
		was, had := f.Sessions[key][label]
		if had && was.Gone == gone || !had && gone {
			return
		}
		if f.Sessions[key] == nil {
			f.Sessions[key] = map[string]change{}
		}
		// after what it changes, whatever this computer's clock says: a
		// change made seeing the other always wins
		f.Sessions[key][label] = change{At: max(now.UnixMilli(), was.At+1), Gone: gone}
		changed = true
	}
	for _, refs := range sessions {
		if len(refs) == 0 || !validKey(refs[0].key()) {
			return "", errors.New("no such session")
		}
		keys := f.keysOf(refs)
		if on {
			if !slices.ContainsFunc(keys, func(k string) bool {
				c, had := f.Sessions[k][label]
				return had && !c.Gone
			}) {
				put(refs[0].key(), false)
			}
			continue
		}
		for _, k := range keys {
			put(k, true)
		}
	}
	if !changed {
		return label, nil
	}
	return label, f.write(now)
}

// Data is the labels to give another computer, nil with none. The same
// labels are the same bytes, on every computer.
func Data() ([]byte, error) {
	f, err := read()
	if err != nil {
		return nil, err
	}
	return f.data(time.Now())
}

// Merge takes in another computer's labels, as Data gave them there.
func Merge(b []byte) error { return merge(b, time.Now()) }

func merge(b []byte, now time.Time) error {
	theirs, err := parse(b)
	if err != nil {
		return err
	}
	theirs.tidy(now)
	mu.Lock()
	defer mu.Unlock()
	f, err := read()
	if err != nil {
		return err
	}
	changed := false
	for key, ls := range theirs.Sessions {
		for l, c := range ls {
			was, had := f.Sessions[key][l]
			if had && (was.At > c.At || was.At == c.At && (!was.Gone || c.Gone)) {
				continue
			}
			if f.Sessions[key] == nil {
				f.Sessions[key] = map[string]change{}
			}
			f.Sessions[key][l] = c
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return f.write(now)
}

func parse(b []byte) (file, error) {
	f := file{}
	if len(b) > 0 { // an empty file has no label to lose
		if err := json.Unmarshal(b, &f); err != nil {
			return f, fmt.Errorf("session labels: %w", err)
		}
	}
	if f.Sessions == nil {
		f.Sessions = map[string]map[string]change{}
	}
	return f, nil
}

// read is the file for a change, under mu. One there that can't be read or
// parsed is an error: written over, its labels would be lost.
func read() (file, error) {
	b, err := edit.Read(Path())
	if err != nil {
		return file{}, err
	}
	f, err := parse(b)
	if err != nil {
		return f, fmt.Errorf("%s: %w", Path(), err)
	}
	return f, nil
}

func (f file) data(now time.Time) ([]byte, error) {
	f.tidy(now)
	if len(f.Sessions) == 0 {
		return nil, nil
	}
	return json.Marshal(f)
}

func (f file) write(now time.Time) error {
	f.tidy(now)
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	return edit.WriteAtomic(Path(), b)
}

// tidy drops what isn't a session or a label, and the labels taken off
// longer ago than goneFor.
func (f file) tidy(now time.Time) {
	before := now.Add(-goneFor).UnixMilli()
	for key, ls := range f.Sessions {
		for l, c := range ls {
			if l == "" || Name(l) != l || c.Gone && c.At < before {
				delete(ls, l)
			}
		}
		if len(ls) == 0 || !validKey(key) {
			delete(f.Sessions, key)
		}
	}
}

func validKey(key string) bool {
	agent, id, ok := strings.Cut(key, ":")
	return ok && agent != "" && id != "" && len(key) <= maxKey && utf8.ValidString(key)
}

// keysOf is the keys the session refs name is in f under: each of its
// names, and those that end in the same long id.
func (f file) keysOf(refs []Ref) []string {
	var out []string
	add := func(k string) {
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	long := map[string]bool{}
	for _, r := range refs {
		if _, ok := f.Sessions[r.key()]; ok {
			add(r.key())
		}
		if k := known(r.ID); k != "" {
			long[k] = true
		}
	}
	if len(long) > 0 {
		for k := range f.Sessions {
			if _, id, _ := strings.Cut(k, ":"); long[known(id)] {
				add(k)
			}
		}
	}
	return out
}

// spelled is label as a session has it already, in another case perhaps.
func (f file) spelled(label string) string {
	found := ""
	for _, ls := range f.Sessions {
		if c, ok := ls[label]; ok && !c.Gone {
			return label
		}
		for l, c := range ls {
			if !c.Gone && strings.EqualFold(l, label) && (found == "" || l < found) {
				found = l
			}
		}
	}
	return cmp.Or(found, label)
}

func byName(a, b string) int {
	return cmp.Or(cmp.Compare(strings.ToLower(a), strings.ToLower(b)), cmp.Compare(a, b))
}

func (f file) view() View {
	f.tidy(time.Now())
	v := View{of: map[string][]string{}, byID: map[string][]string{}}
	n := map[string]map[string]bool{} // label -> its sessions, one of two agents' names counted once
	h := sha256.New()
	for _, key := range slices.Sorted(maps.Keys(f.Sessions)) {
		_, id, _ := strings.Cut(key, ":")
		long := known(id)
		who := cmp.Or(long, key)
		for l, c := range f.Sessions[key] {
			if c.Gone {
				continue
			}
			v.of[key] = append(v.of[key], l)
			if n[l] == nil {
				n[l] = map[string]bool{}
			}
			n[l][who] = true
			if long != "" && !slices.Contains(v.byID[long], l) {
				v.byID[long] = append(v.byID[long], l)
			}
		}
		slices.SortFunc(v.of[key], byName)
		slices.SortFunc(v.byID[long], byName)
		if len(v.of[key]) > 0 {
			fmt.Fprintf(h, "%q %q\n", key, v.of[key])
		}
	}
	for _, l := range slices.SortedFunc(maps.Keys(n), byName) {
		v.counts = append(v.counts, Count{l, len(n[l])})
	}
	if len(v.of) > 0 {
		v.stamp = hex.EncodeToString(h.Sum(nil)[:8])
	}
	return v
}
