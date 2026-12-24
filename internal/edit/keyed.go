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
	newMine                 // a new one, and a folder made for it, its user alone (Private)
	mineOnly                // and one there its user alone too (WritePrivate)
)

// keyMarks begin the keys magpie's gateway takes: its local key
// (gateway.LocalKey, an app's own of it) and the ones made for other
// computers (access.Prefix, and the older sk-magpie-). keyHex is how many
// hex digits come after.
var keyMarks = [][]byte{[]byte("local-"), []byte("sk-magpie-key-"), []byte("sk-magpie-")}

const keyHex = 48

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
	return false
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

// tighten takes the file at path, there as st says, from everyone but its
// user (ownMode). One that isn't this user's can't be, and stays.
func tighten(path string, st os.FileInfo) {
	if mode := ownMode(st); mode != st.Mode().Perm() {
		_ = os.Chmod(path, mode)
	}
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
	if !modes || path == "" || draftOf(path) != nil {
		return
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() || ownMode(st) == st.Mode().Perm() {
		return
	}
	at := lookedAt{st.ModTime(), st.Size()}
	if was, ok := looked.Load(path); ok && was == at {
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

// ownModeOf is ownMode of a file that holds data, its mode as it is when
// data has no key in it.
func ownModeOf(st os.FileInfo, data []byte) fs.FileMode {
	if holdsKey(data) {
		return ownMode(st)
	}
	return st.Mode().Perm()
}
