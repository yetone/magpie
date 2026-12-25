package plugin

// Moving sign-ins off this computer. A plugin whose vendor spends a
// refresh token once (rotating) can't have its sign-in copied: two
// computers holding one token race to renew it, and the vendor turns the
// loser away for good (#5583). It can be moved: an export with "move the
// sign-ins" takes them into the file and this computer lets them go, so
// only the computer that imports the file holds the token (EKvan on
// Discord, dozens of accounts whose sign-in needs someone else's SMS code).
//
// Three things keep this computer off a token it gave away:
//
//   - the move holds each account's renewal lock (host.js lockRenew's file,
//     taken the same way) from reading the sign-in until it is gone from
//     plugin-auth.json: a renewal under way is waited for, and none starts
//     meanwhile, so the file holds the token the vendor holds;
//   - the sign-in is removed from plugin-auth.json once the file is
//     written, so no request, renewal or keep-alive finds it again;
//   - its tokens are listed, as hashes, in plugin-auth.moved.json, and
//     every host's fetch turns away a request that carries one (host.js
//     movedTokens). A request already under way holds its sign-in in the
//     plugin's memory, and a plugin that renews inside it (WorkBuddy, when
//     the renewal lock gives it no stored sign-in) would spend the token
//     the other computer now holds.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// renewLockStale is host.js's RENEW_LOCK_STALE: a renewal lock whose holder
// can't be judged here (another computer's, a magpie's from before it named
// its start) and is older is taken over by anyone, and one waited for twice
// as long is taken whatever it says.
const renewLockStale = 60 * time.Second

// renewLockWait is how long a host's renewal waits for the lock before it
// goes on without one, and renewLockTick how often it looks at one held
// (host.js lockWait, lockTick). Vars for tests.
var (
	renewLockWait = 35 * time.Second
	renewLockTick = 5 * time.Second
)

// renewLockPath is host.js lockRenew's lock file of the account at key.
func renewLockPath(key string) string {
	s := sha256.Sum256([]byte(key))
	return AuthPath() + ".renew-" + hex.EncodeToString(s[:])[:16] + ".lock"
}

// renewHost is host.js's renewHost: where this process's pid means
// something.
var renewHost = sync.OnceValue(func() string {
	h, _ := os.Hostname()
	ns, _ := os.Readlink("/proc/self/ns/pid")
	return strings.TrimSpace(h + " " + ns)
})

// bornHere is this process's start (proc.StartStamp).
var bornHere = sync.OnceValue(func() string { return proc.StartStamp(os.Getpid()) })

// pidAlive says whether pid runs here. On Windows it isn't asked: a lock
// whose process is gone is judged by its age there, which only waits longer.
func pidAlive(pid int) bool {
	if runtime.GOOS == "windows" {
		return true
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = p.Signal(syscall.Signal(0))
	return err == nil || errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EPERM)
}

type renewLockBody struct {
	Pid  int    `json:"pid"`
	Host string `json:"host"`
	// Born is when the process Pid names started, so another one given its
	// pid isn't taken for it
	Born string `json:"born,omitempty"`
	At   int64  `json:"at"`
	N    string `json:"n"`
}

// renewLock is one renewal lock held here, its file's content as last
// written by this process.
type renewLock struct {
	path string
	me   []byte
	n    string
}

func newRenewLock(key string) *renewLock {
	b := make([]byte, 16)
	rand.Read(b)
	return &renewLock{path: renewLockPath(key), n: hex.EncodeToString(b)}
}

func (l *renewLock) body() []byte {
	b, _ := json.Marshal(renewLockBody{Pid: os.Getpid(), Host: renewHost(), Born: bornHere(), At: time.Now().UnixMilli(), N: l.n})
	return b
}

// take waits for the lock as lockRenew does: one whose holder runs still is
// left to it, one whose holder is gone is taken over, and one that can't be
// judged is once it is older than renewLockStale, or was waited for twice as
// long.
func (l *renewLock) take(deadline time.Time) error {
	start := time.Now()
	wait := 10 * time.Millisecond
	for {
		me := l.body()
		f, err := os.OpenFile(l.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, werr := f.Write(me)
			cerr := f.Close()
			if werr != nil || cerr != nil {
				os.Remove(l.path)
				return cmpErr(werr, cerr)
			}
			l.me = me
			return nil
		}
		if !errors.Is(err, fs.ErrExist) && !errors.Is(err, fs.ErrPermission) {
			return err
		}
		raw, rerr := os.ReadFile(l.path)
		if rerr == nil {
			var h struct {
				Pid  *int    `json:"pid"`
				Host *string `json:"host"`
				Born string  `json:"born"`
				At   int64   `json:"at"`
			}
			over := time.Since(start) > 2*renewLockStale
			if json.Unmarshal(raw, &h) == nil && h.Pid != nil {
				over = over || time.Since(time.UnixMilli(h.At)) > renewLockStale
				if h.Host == nil || *h.Host == renewHost() {
					if !pidAlive(*h.Pid) {
						over = true
					} else if b := proc.StartStamp(*h.Pid); h.Born != "" && b != "" {
						over = b != h.Born
					}
				}
			} else if fi, err := os.Stat(l.path); err == nil {
				over = over || time.Since(fi.ModTime()) > renewLockStale
			}
			if over && l.takeOver(raw) {
				continue
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("a renewal of the sign-in is still under way")
		}
		time.Sleep(wait)
		wait = min(wait*2, 500*time.Millisecond)
	}
}

// takeOver removes the lock while it still holds raw, true when it did, one
// process at a time (host.js takeOver, the same .take file).
func (l *renewLock) takeOver(raw []byte) bool {
	guard := l.path + ".take"
	f, err := os.OpenFile(guard, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if fi, err := os.Stat(guard); err == nil && time.Since(fi.ModTime()).Abs() > 10*time.Second {
			os.Remove(guard) // left by one that died at it
		}
		return false
	}
	f.Close()
	defer os.Remove(guard)
	now, err := os.ReadFile(l.path)
	return err == nil && string(now) == string(raw) && os.Remove(l.path) == nil
}

func cmpErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

// refresh writes the lock again with the time now, while it is still this
// process's: a move slower than renewLockStale isn't taken from it.
func (l *renewLock) refresh() {
	if now, err := os.ReadFile(l.path); err != nil || string(now) != string(l.me) {
		return
	}
	me := l.body()
	if os.WriteFile(l.path, me, 0o600) == nil {
		l.me = me
	}
}

// release removes the lock while it is still this process's.
func (l *renewLock) release() {
	if now, err := os.ReadFile(l.path); err == nil && string(now) == string(l.me) {
		os.Remove(l.path)
	}
}

// Move is sign-ins being moved off this computer (StartMove): their
// renewal locks held, as they were read under them.
type Move struct {
	mu      sync.Mutex
	locks   []*renewLock
	entries map[string]json.RawMessage
	stop    chan struct{}
	done    bool
}

// moveWait bounds how long StartMove waits for a renewal under way.
var moveWait = 2*renewLockStale + 10*time.Second

// StartMove holds the renewal locks of the sign-ins at keys and reads them
// under the locks: what Entries gives is what the vendor holds now, and
// nothing renews them until Finish. Keys not signed in are left out.
func StartMove(keys []string) (*Move, error) {
	keys = slices.Clone(keys)
	slices.Sort(keys) // one order for every mover: two never wait on each other
	keys = slices.Compact(keys)
	if err := os.MkdirAll(filepath.Dir(AuthPath()), 0o700); err != nil {
		return nil, err
	}
	m := &Move{stop: make(chan struct{})}
	deadline := time.Now().Add(moveWait)
	for _, k := range keys {
		l := newRenewLock(k)
		if err := l.take(deadline); err != nil {
			m.releaseLocks()
			return nil, fmt.Errorf("%s: %w", k, err)
		}
		m.locks = append(m.locks, l)
	}
	all, err := AuthEntries()
	if err != nil {
		m.releaseLocks()
		return nil, err
	}
	m.entries = map[string]json.RawMessage{}
	for _, k := range keys {
		if raw, ok := all[k]; ok {
			m.entries[k] = raw
		}
	}
	go m.keepHeld()
	return m, nil
}

func (m *Move) keepHeld() {
	t := time.NewTicker(renewLockStale / 3)
	defer t.Stop()
	for {
		select {
		case <-m.stop:
			return
		case <-t.C:
			m.mu.Lock()
			if !m.done {
				for _, l := range m.locks {
					l.refresh()
				}
			}
			m.mu.Unlock()
		}
	}
}

func (m *Move) releaseLocks() {
	for _, l := range m.locks {
		l.release()
	}
}

// Entries are the sign-ins being moved, by key, as read under their locks.
func (m *Move) Entries() map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(m.entries))
	for k, v := range m.entries {
		out[k] = slices.Clone(v)
	}
	return out
}

// Finish ends the move. gone true: the sign-ins went where they were
// moved to (the file is written), so their tokens are listed as moved and
// they are removed here, each one still as it was read (one signed in to
// again meanwhile stays); it gives the keys removed. gone false: nothing
// here changes. The locks are let go either way.
func (m *Move) Finish(gone bool) ([]string, error) {
	m.mu.Lock()
	if m.done {
		m.mu.Unlock()
		return nil, errors.New("the move has finished")
	}
	m.done = true
	m.mu.Unlock()
	close(m.stop)
	defer m.releaseLocks()
	if !gone || len(m.entries) == 0 {
		return nil, nil
	}
	// the tokens are turned away first: a host that reads the sign-ins as
	// removed reads them as moved too
	// a value another sign-in here holds too (a client id, a shared
	// endpoint's key) is that one's as well, and isn't turned away
	all, err := AuthEntries()
	if err != nil {
		return nil, err
	}
	shared := map[string]bool{}
	for k, raw := range all {
		if _, moving := m.entries[k]; !moving {
			for _, s := range stringsOf(raw) {
				shared[s] = true
			}
		}
	}
	var toks []string
	for _, raw := range m.entries {
		for _, t := range secretsOf(raw) {
			if !shared[t] {
				toks = append(toks, t)
			}
		}
	}
	if err := addMoved(toks); err != nil {
		return nil, err
	}
	var removed []string
	err = EditAuth(func(all map[string]json.RawMessage) (bool, error) {
		removed = nil
		for k, raw := range m.entries {
			if now, ok := all[k]; ok && sameJSON(now, raw) {
				delete(all, k)
				removed = append(removed, k)
			}
		}
		return len(removed) > 0, nil
	})
	// what stays here (not removed, or the removal failed) is used here
	// still, so its tokens come off the list again
	if err != nil {
		Unmoved(m.entries)
		return nil, err
	}
	kept := map[string]json.RawMessage{}
	for k, raw := range m.entries {
		if !slices.Contains(removed, k) {
			kept[k] = raw
		}
	}
	// the removed ones are gone either way, so the file must stay: a
	// failure here leaves a sign-in signed in to again meanwhile turned
	// away until it renews
	Unmoved(kept)
	slices.Sort(removed)
	return removed, nil
}

func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return string(a) == string(b)
	}
	ja, _ := json.Marshal(x)
	jb, _ := json.Marshal(y)
	return string(ja) == string(jb)
}

// secretsOf are the tokens a sign-in holds: every string under a field
// named like one (refresh, access, a token, a secret, a key, a cookie,
// a password), at any depth, long enough not to be found by chance in
// a request it wasn't sent in.
func secretsOf(raw json.RawMessage) []string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	var out []string
	var walk func(name string, v any)
	walk = func(name string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, c := range x {
				walk(k, c)
			}
		case []any:
			for _, c := range x {
				walk(name, c)
			}
		case string:
			if len(x) >= minMovedToken && secretField(name) && !strings.ContainsAny(x, " \t\r\n") && !strings.Contains(x, "://") {
				out = append(out, x)
			}
		}
	}
	walk("", v)
	slices.Sort(out)
	return slices.Compact(out)
}

// stringsOf is every string a sign-in holds, at any depth.
func stringsOf(raw json.RawMessage) []string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	var out []string
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for _, c := range x {
				walk(c)
			}
		case []any:
			for _, c := range x {
				walk(c)
			}
		case string:
			out = append(out, x)
		}
	}
	walk(v)
	return out
}

// minMovedToken is the shortest string taken for a token.
const minMovedToken = 16

func secretField(name string) bool {
	n := strings.ToLower(name)
	if n == "key" || n == "sk" || n == "ak" {
		return true
	}
	for _, w := range []string{"refresh", "access", "token", "secret", "apikey", "api_key", "cookie", "password", "session"} {
		if strings.Contains(n, w) {
			return true
		}
	}
	return false
}

// MovedPath is plugin-auth.moved.json: the tokens of sign-ins moved off
// this computer, which no request from here carries again.
func MovedPath() string { return filepath.Join(filepath.Dir(AuthPath()), "plugin-auth.moved.json") }

// movedCopyPath is a second copy of the moved list, written after it and
// removed before it. A list that is there but doesn't read (damaged on
// disk, edited by hand) is read from here, by readMoved and host.js
// movedTokens alike, since reading it as empty would let a moved token be
// spent here (#9744). Only the list's absence means nothing moved.
func movedCopyPath() string {
	return filepath.Join(filepath.Dir(AuthPath()), "plugin-auth.moved.copy.json")
}

// movedToken is one token, as host.js movedTokens finds it in a request:
// its first characters, its length and its hash. The token itself isn't
// kept: it is the other computer's now.
type movedToken struct {
	Head string `json:"head"`
	Len  int    `json:"len"`
	Sha  string `json:"sha"`
	At   int64  `json:"at"`
}

type movedFile struct {
	Tokens []movedToken `json:"tokens"`
}

const movedHead = 8

// movedKept is how long a moved token is turned away: past it, a vendor
// has long since spent or expired it.
const movedKept = 400 * 24 * time.Hour

func movedOf(tok string) movedToken {
	s := sha256.Sum256([]byte(tok))
	return movedToken{Head: tok[:min(movedHead, len(tok))], Len: len(tok), Sha: hex.EncodeToString(s[:])}
}

// readMoved reads the moved list. Not there is nothing moved; there but
// not readable is its copy, and with neither readable an error, never an
// empty list: an edit written over it would forget every earlier move.
func readMoved() (movedFile, error) {
	f, err := readMovedAt(MovedPath())
	if errors.Is(err, fs.ErrNotExist) {
		return movedFile{}, nil
	}
	if err == nil {
		return f, nil
	}
	if c, cerr := readMovedAt(movedCopyPath()); cerr == nil {
		return c, nil
	}
	return movedFile{}, fmt.Errorf("the list of sign-ins moved off this computer (%s) can't be read: %w", MovedPath(), err)
}

func readMovedAt(p string) (movedFile, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return movedFile{}, err
	}
	var f struct {
		Tokens *[]movedToken `json:"tokens"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return movedFile{}, err
	}
	if f.Tokens == nil {
		return movedFile{}, errors.New("no tokens list")
	}
	for _, t := range *f.Tokens {
		if t.Head == "" || t.Len < len(t.Head) || len(t.Sha) != sha256.Size*2 {
			return movedFile{}, errors.New("a token that isn't whole")
		}
	}
	return movedFile{Tokens: *f.Tokens}, nil
}

func writeMoved(f movedFile) error {
	if len(f.Tokens) == 0 {
		for _, p := range []string{movedCopyPath(), MovedPath()} {
			if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		return nil
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := writeWhole(MovedPath(), b); err != nil {
		return err
	}
	return writeWhole(movedCopyPath(), b)
}

// editMoved changes plugin-auth.moved.json under plugin-auth.json's lock.
func editMoved(f func(*movedFile) bool) error {
	if err := os.MkdirAll(filepath.Dir(AuthPath()), 0o700); err != nil {
		return err
	}
	unlock := lockAuth()
	defer unlock()
	m, err := readMoved()
	if err != nil {
		return err
	}
	n := len(m.Tokens)
	cut := time.Now().Add(-movedKept).UnixMilli()
	m.Tokens = slices.DeleteFunc(m.Tokens, func(t movedToken) bool { return t.At > 0 && t.At < cut })
	if !f(&m) && len(m.Tokens) == n {
		return nil
	}
	return writeMoved(m)
}

func addMoved(toks []string) error {
	if len(toks) == 0 {
		return nil
	}
	now := time.Now().UnixMilli()
	return editMoved(func(m *movedFile) bool {
		for _, t := range toks {
			mt := movedOf(t)
			if slices.ContainsFunc(m.Tokens, func(o movedToken) bool { return o.Sha == mt.Sha }) {
				continue
			}
			mt.At = now
			m.Tokens = append(m.Tokens, mt)
		}
		return true
	})
}

// Unmoved takes the tokens of sign-ins put back here (a moved file
// imported on the computer it was moved from) off the moved list, so they
// are used here again.
func Unmoved(entries map[string]json.RawMessage) error {
	shas := map[string]bool{}
	for _, raw := range entries {
		for _, t := range secretsOf(raw) {
			shas[movedOf(t).Sha] = true
		}
	}
	if len(shas) == 0 {
		return nil
	}
	if _, err := os.Stat(MovedPath()); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return editMoved(func(m *movedFile) bool {
		n := len(m.Tokens)
		m.Tokens = slices.DeleteFunc(m.Tokens, func(t movedToken) bool { return shas[t.Sha] })
		return len(m.Tokens) != n
	})
}
