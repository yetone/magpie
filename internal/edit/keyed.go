package edit

import (
	"bytes"
	"io/fs"
	"os"
	"sync"
	"time"
)

// An agent's config holds the key the agent sends magpie's gateway. While
// a key is asked of this computer's callers too (gateway.KeyHere), or the
// gateway is another computer's, that key is a secret: whoever reads it
// spends the user's subscriptions. A new file is 0644 and most agents make
// theirs so, and on a Mac every account is in the group of every other's
// home folder, so another account read the key out of the config the
// setting was turned on to keep it from. So a file written with a key in
// it is its user's alone.

// privacy is who may read a file writeAtomic writes.
type privacy int

const (
	asItIs   privacy = iota // a new one everyone, one there who could before
	newMine                 // a new one, and a folder made for it, its user alone (Private, WriteNewPrivate)
	mineOnly                // and one there its user alone too (WritePrivate)
)

// keyMarks begin the keys magpie's gateway takes: its local key
// (gateway.LocalKey, an app's own of it) and the ones made for other
// computers (access.Prefix, and the older sk-magpie-). keyHex is how many
// hex digits come after.
var keyMarks = [][]byte{[]byte("local-"), []byte("sk-magpie-key-"), []byte("sk-magpie-")}

const keyHex = 48

// ownKeys is the keys KnowKey was told of: a key to the gateway whose text
// the user chose, which no mark begins.
var ownKeys sync.Map // string to struct{}

// KnowKey has key, which an agent is given to reach magpie's gateway with,
// known as one wherever a file holds it (holdsKey).
func KnowKey(key string) {
	if len(key) < 8 || holdsKey([]byte(key)) { // the gateway takes none shorter
		return
	}
	if _, was := ownKeys.LoadOrStore(key, struct{}{}); !was {
		looked.Clear() // files looked in before for other keys
	}
}

// holdsKey says data has a key magpie's gateway takes in it.
func holdsKey(data []byte) bool {
	for _, mark := range keyMarks {
		for rest := data; ; {
			_, after, ok := bytes.Cut(rest, mark)
			if !ok {
				break
			}
			if hexRun(after) >= keyHex {
				return true
			}
			rest = after
		}
	}
	found := false
	ownKeys.Range(func(k, _ any) bool {
		found = bytes.Contains(data, []byte(k.(string)))
		return !found
	})
	return found
}

// hexRun is how many of b's first bytes are lower-case hex digits, keyHex
// at most.
func hexRun(b []byte) int {
	n := 0
	for n < len(b) && n < keyHex && (b[n] >= '0' && b[n] <= '9' || b[n] >= 'a' && b[n] <= 'f') {
		n++
	}
	return n
}

// WritePrivate is WriteAtomic for a file of magpie's own with secrets in
// it: it, and a folder made for it, are the user's alone to read, and one
// there that others could read no longer is.
func WritePrivate(path string, data []byte) error {
	_, err := writeReap(path, data, mineOnly)
	return err
}

// WriteNewPrivate is WriteAtomic for an app's file that may have secrets in
// it: a new one, and a folder made for it, are the user's alone to read, as
// the app makes them. One that is there stays as open as it is.
func WriteNewPrivate(path string, data []byte) error {
	_, err := writeReap(path, data, newMine)
	return err
}

// looked is the files KeepKeyed found no key in, as they were then.
var looked sync.Map // path to lookedAt

type lookedAt struct {
	mod  time.Time
	size int64
}

// KeepKeyed makes the file at path its user's alone when it holds a key
// magpie's gateway takes: one an older magpie wrote, or that the agent has
// written again since as anyone's to read.
func KeepKeyed(path string) {
	if path == "" || draftOf(path) != nil {
		return
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return
	}
	at := lookedAt{st.ModTime(), st.Size()}
	if was, ok := looked.Load(path); ok && was == at || !othersRead(path, st) {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	if !holdsKey(b) {
		looked.Store(path, at)
		return
	}
	tighten(path, st)
}

// secretFiles is the files HoldsSecret was told of, links followed.
var secretFiles sync.Map // path to struct{}

// HoldsSecret says magpie writes a secret of the user's into the agent's
// file at path: a variable or an MCP server's header from the Library, a
// proxy's password, a vendor's key. Nothing in such a text tells it from
// any other, as holdsKey tells magpie's own keys, so whoever writes one
// says so first. The file is then the user's alone whenever magpie writes
// it, and one that is there is made so now: an older magpie, or the agent,
// wrote it as anyone's to read.
func HoldsSecret(path string) {
	if path == "" {
		return
	}
	if d := draftOf(path); d != nil {
		path = d.path
	}
	to, err := Target(path)
	if err != nil {
		return // writing it fails the same way
	}
	secretFiles.Store(to, struct{}{})
	if st, err := os.Stat(to); err == nil && st.Mode().IsRegular() && othersRead(to, st) {
		tighten(to, st)
	}
}

// keyed says the file at path is its user's alone when data is in it: data
// has a key in it, or the file was given a secret.
func keyed(path string, data []byte) bool {
	if to, err := Target(path); err == nil {
		if _, ok := secretFiles.Load(to); ok {
			return true
		}
	}
	return holdsKey(data)
}

// ownModeOf is ownMode of the file at path that holds data, its mode as it
// is when neither has a key in it.
func ownModeOf(path string, st os.FileInfo, data []byte) fs.FileMode {
	if keyed(path, data) {
		return ownMode(st)
	}
	return st.Mode().Perm()
}
