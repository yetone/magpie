package provider

// Switching the WorkBuddy app's own sign-in (Kevendryr on X): magpie keeps
// a copy of each account the app has been signed in to, and puts one back
// when the user picks it, the way Only switch does for Claude Code and agy.
// It sends no request anywhere: nothing is renewed, checked or used by
// magpie. The app reads the swapped file itself, since it watches its auth
// folder.
//
// The copies are the app's own bytes, never decoded: a sealed field
// (credential protection on) is copied as the app sealed it, for the app on
// this computer to open. A file sealed whole, or with no account id, is
// neither copied nor written over.
//
// The swap takes the app's own lock and writes as the app does
// (credential-protection's writeCredentialFileAtomicallySync and
// FileAuthenticationStorage.store in WorkBuddy 5.5.6 and WorkBuddy AI
// 5.6.2): a mkdir lock at .<file>.workbuddy.lock, stale after 10s; a temp
// file renamed over the old one, with its mode kept; then the logout
// marker, <file>.logged-out, renamed away and removed, since the app reads
// no session while it is there.

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/steady"
)

// AppSignIn is one account an app has been signed in to, which magpie can
// sign it in to again.
type AppSignIn struct {
	User   string `json:"user"`
	UID    string `json:"uid"`
	Active bool   `json:"active,omitempty"`
	// Lapsed is a sign-in whose renewal has run out: the app asks to sign
	// in again after a switch to it
	Lapsed bool `json:"lapsed,omitempty"`
}

var (
	wbAppMu sync.Mutex
	// wbAppSeen is each auth file read already, by path, size and time,
	// so a read of the list copies nothing that hasn't changed
	wbAppSeen = map[string]string{}
	// wbLockWait is how long a switch waits for the app's lock, as long
	// as the app itself waits for it
	wbLockWait  = 2 * time.Second
	wbLockStale = 10 * time.Second
)

// wbAppSite is the WorkBuddy build an agent id is, nil for neither.
func wbAppSite(agent string) *wbSite {
	switch agent {
	case "workbuddy":
		return wbCN
	case "workbuddy-ai":
		return wbAI
	}
	return nil
}

// wbAppDir is where magpie keeps its copies of a build's sign-ins.
func wbAppDir(w *wbSite) string {
	return filepath.Join(settings.Dir(), "app-signins", w.authID)
}

func wbCopyPath(w *wbSite, uid string) string {
	h := sha256.Sum256([]byte(uid))
	return filepath.Join(wbAppDir(w), hex.EncodeToString(h[:8])+".info")
}

// wbForgottenPath holds the accounts the user forgot, each with the time
// of the newest copy it had then: an older backup of it is not taken again.
func wbForgottenPath(w *wbSite) string { return filepath.Join(wbAppDir(w), "forgotten.json") }

// wbSession is what magpie reads of a session file: its account id, the
// names when they are plain, and when its renewal runs out.
type wbSession struct {
	uid, user string
	lapsed    bool
}

// wbReadSession reads an auth file's bytes; ok is false for one sealed
// whole, not JSON, or with no account id.
func wbReadSession(b []byte) (wbSession, bool) {
	var s wbStoredSession
	if json.Unmarshal(b, &s) != nil || strings.TrimSpace(s.Account.UID) == "" {
		return wbSession{}, false
	}
	at := s.Auth.RefreshExpiresAt
	return wbSession{
		uid:    s.Account.UID,
		user:   wbWho(wbString(s.Account.Nickname), wbString(s.Account.PhoneNumber), s.Account.UID),
		lapsed: at > 0 && at < time.Now().UnixMilli(),
	}, true
}

// wbBackups are the app's sign-ins it put aside when signed out
// (<authID>.<time>.<pid>.<uuid>.info), the newest of each account last
// signed in to.
func wbBackups(w *wbSite) []string {
	dir := filepath.Dir(wbAuthPath(w))
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range es {
		n := e.Name()
		if e.Type().IsRegular() && strings.HasPrefix(n, w.authID+".") && strings.HasSuffix(n, ".info") && n != w.authID+".info" {
			out = append(out, filepath.Join(dir, n))
		}
	}
	return out
}

// wbCapture keeps a copy of each sign-in newer than the one kept: the
// app's file and its backups. Under wbAppMu.
func wbCapture(w *wbSite) {
	forgot := wbForgotten(w)
	for _, src := range append(wbBackups(w), wbAuthPath(w)) {
		fi, err := os.Stat(src)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() > 1<<20 {
			continue
		}
		key := fmt.Sprint(fi.Size(), fi.ModTime().UnixNano())
		if wbAppSeen[src] == key {
			continue
		}
		b, err := os.ReadFile(src)
		if err != nil {
			continue
		}
		wbAppSeen[src] = key
		s, ok := wbReadSession(b)
		if !ok {
			continue
		}
		if t, ok := forgot[s.uid]; ok && !fi.ModTime().After(time.Unix(0, t)) {
			continue
		}
		wbKeep(w, s.uid, b, fi.ModTime())
	}
}

// wbKeep writes b as uid's copy when it is newer than the one kept, with
// the time it was written by the app.
func wbKeep(w *wbSite, uid string, b []byte, at time.Time) {
	p := wbCopyPath(w, uid)
	if fi, err := os.Stat(p); err == nil && !at.After(fi.ModTime()) {
		return
	}
	if old, err := os.ReadFile(p); err == nil && bytes.Equal(old, b) {
		_ = os.Chtimes(p, at, at)
		return
	}
	if os.MkdirAll(filepath.Dir(p), 0o700) != nil || steady.WriteFile(p, b, 0o600) != nil {
		return
	}
	_ = os.Chtimes(p, at, at)
	if forgot := wbForgotten(w); forgot[uid] != 0 {
		delete(forgot, uid)
		wbSaveForgotten(w, forgot)
	}
}

func wbForgotten(w *wbSite) map[string]int64 {
	m := map[string]int64{}
	if b, err := os.ReadFile(wbForgottenPath(w)); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func wbSaveForgotten(w *wbSite, m map[string]int64) {
	b, _ := json.Marshal(m)
	_ = os.MkdirAll(wbAppDir(w), 0o700)
	_ = steady.WriteFile(wbForgottenPath(w), b, 0o600)
}

// wbCurrentUID is the account the app is signed in to now, "" for none:
// no file, one it can't read, or signed out (its logout marker).
func wbCurrentUID(w *wbSite) string {
	p := wbAuthPath(w)
	if _, err := os.Stat(p + ".logged-out"); err == nil {
		return ""
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	s, _ := wbReadSession(b)
	return s.uid
}

// AppSignIns is every sign-in of the agent's app magpie keeps, the one the
// app is signed in to marked: WorkBuddy's and WorkBuddy AI's, nil for any
// other agent. Reading it keeps a copy of a sign-in the app has now.
func AppSignIns(agent string) []AppSignIn {
	w := wbAppSite(agent)
	if w == nil {
		return nil
	}
	wbAppMu.Lock()
	defer wbAppMu.Unlock()
	return wbList(w)
}

// wbList is AppSignIns under wbAppMu.
func wbList(w *wbSite) []AppSignIn {
	wbCapture(w)
	es, err := os.ReadDir(wbAppDir(w))
	if err != nil {
		return nil
	}
	cur := wbCurrentUID(w)
	var out []AppSignIn
	for _, e := range es {
		if !strings.HasSuffix(e.Name(), ".info") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(wbAppDir(w), e.Name()))
		if err != nil {
			continue
		}
		if s, ok := wbReadSession(b); ok {
			out = append(out, AppSignIn{User: s.user, UID: s.uid, Active: s.uid == cur, Lapsed: s.lapsed})
		}
	}
	// two of one name told apart by the end of their ids
	seen := map[string]int{}
	for _, s := range out {
		seen[strings.ToLower(s.User)]++
	}
	for i, s := range out {
		if seen[strings.ToLower(s.User)] > 1 && s.User != s.UID {
			out[i].User += " (…" + s.UID[max(0, len(s.UID)-4):] + ")"
		}
	}
	slices.SortStableFunc(out, func(a, b AppSignIn) int { return strings.Compare(strings.ToLower(a.User), strings.ToLower(b.User)) })
	return out
}

// appSignIn finds a kept sign-in by its id or its name.
// Under wbAppMu.
func appSignIn(w *wbSite, who string) (AppSignIn, error) {
	ls := wbList(w)
	for _, l := range ls {
		if l.UID == who {
			return l, nil
		}
	}
	for _, l := range ls {
		if strings.EqualFold(l.User, who) {
			return l, nil
		}
	}
	return AppSignIn{}, fmt.Errorf("%s has no sign-in %q that magpie keeps", w.name, who)
}

// SwitchAppSignIn signs the agent's app in to one of its sign-ins magpie
// keeps, by its id or name. The app's sign-in now is kept first, as it is
// at this moment.
func SwitchAppSignIn(agent, who string) error {
	w := wbAppSite(agent)
	if w == nil {
		return fmt.Errorf("magpie doesn't switch %s's sign-in", agent)
	}
	wbAppMu.Lock()
	defer wbAppMu.Unlock()
	l, err := appSignIn(w, who)
	if err != nil {
		return err
	}
	want, err := os.ReadFile(wbCopyPath(w, l.UID))
	if err != nil {
		return err
	}
	p := wbAuthPath(w)
	return wbWithLock(p, func() error {
		if b, err := os.ReadFile(p); err == nil {
			s, ok := wbReadSession(b)
			if !ok {
				// sealed whole, or not a session magpie knows: written
				// over, it would be lost
				return fmt.Errorf("%s keeps its sign-in in a form magpie can't read, so it is left as it is", w.name)
			}
			if fi, err := os.Stat(p); err == nil {
				wbKeep(w, s.uid, b, fi.ModTime())
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := wbWriteLikeApp(p, want); err != nil {
			return err
		}
		if err := wbRetireMarker(p); err != nil {
			return err
		}
		if got, err := os.ReadFile(p); err != nil || !bytes.Equal(got, want) {
			return fmt.Errorf("%s's sign-in changed while it was switched; try again", w.name)
		}
		return nil
	})
}

// ForgetAppSignIn drops magpie's copy of one of the agent's app's sign-ins.
// The one the app is signed in to stays with the app.
func ForgetAppSignIn(agent, who string) error {
	w := wbAppSite(agent)
	if w == nil {
		return fmt.Errorf("magpie doesn't switch %s's sign-in", agent)
	}
	wbAppMu.Lock()
	defer wbAppMu.Unlock()
	l, err := appSignIn(w, who)
	if err != nil {
		return err
	}
	if l.Active {
		return fmt.Errorf("%s is signed in as %s now; sign out there, or switch to another first", w.name, l.User)
	}
	p := wbCopyPath(w, l.UID)
	fi, err := os.Stat(p)
	if err != nil {
		return err
	}
	forgot := wbForgotten(w)
	forgot[l.UID] = fi.ModTime().UnixNano()
	wbSaveForgotten(w, forgot)
	return os.Remove(p)
}

// wbWithLock runs f under the app's lock on p: proper-lockfile's folder,
// .<name>.workbuddy.lock beside it, taken over once it is stale.
func wbWithLock(p string, f func() error) error {
	lock := filepath.Join(filepath.Dir(p), "."+filepath.Base(p)+".workbuddy.lock")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	deadline := time.Now().Add(wbLockWait)
	for {
		err := os.Mkdir(lock, 0o777)
		if err == nil {
			break
		}
		if !errors.Is(err, os.ErrExist) {
			return err
		}
		if fi, serr := os.Stat(lock); serr == nil && time.Since(fi.ModTime()) > wbLockStale {
			_ = os.Remove(lock)
			continue
		}
		if time.Now().After(deadline) {
			return errors.New("WorkBuddy is writing its sign-in now; try again in a moment")
		}
		time.Sleep(50 * time.Millisecond)
	}
	defer os.Remove(lock)
	return f()
}

func wbUnique() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return strconv.Itoa(os.Getpid()) + "." + hex.EncodeToString(b)
}

// wbWriteLikeApp writes b to p as the app does: a temp file beside it, in
// p's mode (0600 when new), on the disk before it is renamed over p. The
// mode is set after the create, which the umask would narrow (#9390: a
// 0644 file left 0600 under umask 077), as steady.WriteFile sets its.
func wbWriteLikeApp(p string, b []byte) error {
	mode := os.FileMode(0o600)
	if fi, err := os.Stat(p); err == nil {
		mode = fi.Mode().Perm()
	}
	tmp := filepath.Join(filepath.Dir(p), "."+filepath.Base(p)+"."+wbUnique()+".tmp")
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, p)
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if d, err := os.Open(filepath.Dir(p)); err == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}

// wbRetireMarker takes away the app's logout marker as the app does when
// it signs in: renamed aside, then removed.
func wbRetireMarker(p string) error {
	m := p + ".logged-out"
	aside := m + ".retired." + wbUnique()
	if err := os.Rename(m, aside); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	_ = os.Remove(aside)
	return nil
}
