package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gitaddr"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/steady"
)

// WithoutUser is spec as plugins.json and bun keep it: a git+https:// (or
// https://, git+http://) address without the user part a token can be
// typed as (git+https://ghp_…@host/x.git is git+https://host/x.git), and
// anything else as it is (#8194, the library's #8178). plugins.json is
// shown on the Plugins page and carried by sync and backups, and bun
// writes the spec as given into package.json, bun.lock and its cache's
// clone. bun's git signs in with its credential helper or an SSH key
// without it. An SSH address keeps its user.
func WithoutUser(spec string) string {
	if !strings.Contains(spec, "://") {
		return spec
	}
	return gitaddr.WithoutUser(spec)
}

// sameSpec is whether two specs name the same thing once neither has a
// user part: a dependency bun added from a spec an older version kept
// with its token is still the plugin's.
func sameSpec(a, b string) bool { return a == b || WithoutUser(a) == WithoutUser(b) }

// errSpecPassword is a spec typed with a password: refused, as the
// library refuses one (it was meant to sign in with, and would be kept
// where the token is kept). It doesn't name the address.
var errSpecPassword = errors.New("leave the password or token out of the plugin's address: bun runs your own git, which signs in with its credential helper or your SSH key")

// keptSpec is the spec typed, as it is installed and kept (WithoutUser),
// or an error for one with a password.
func keptSpec(spec string) (string, error) {
	spec = strings.TrimSpace(spec)
	if strings.Contains(spec, "://") && gitaddr.HasPassword(spec) {
		return "", errSpecPassword
	}
	return WithoutUser(spec), nil
}

// userLeftOut is err from installing what the user typed, saying so when
// the address's user part (a token, perhaps) was left out of the install.
func userLeftOut(typed string, err error) error {
	typed = strings.TrimSpace(typed)
	if err == nil || errors.Is(err, errSpecPassword) || WithoutUser(typed) == typed {
		return err
	}
	return fmt.Errorf("%w (the user name or token in the address isn't used or kept: magpie keeps the plugin's address in plugins.json, which is shown and backed up, so bun's git signs in with its credential helper or an SSH key)", err)
}

// EntriesWithoutUsers is es with each spec WithoutUser, one that becomes
// the same as an earlier one's dropped: what a backup or a sync from a
// magpie before #8194 carries is never installed, kept or sent on with
// its token.
func EntriesWithoutUsers(es []Entry) []Entry {
	l := List{Plugins: es}
	if !leaveUsersOut(&l) {
		return es
	}
	return l.Plugins
}

// leaveUsersOut takes the user part out of every spec l keeps: each
// plugin's, and the ones Prefer names. A plugin whose spec becomes the
// same as an earlier one's is the same plugin, and the earlier stays.
// changed is whether anything was. l's own slices are replaced, never
// written into, so a list shared with readers stays as it was.
func leaveUsersOut(l *List) (changed bool) {
	if slices.ContainsFunc(l.Plugins, func(e Entry) bool { return WithoutUser(e.Spec) != e.Spec }) {
		changed = true
		out := make([]Entry, 0, len(l.Plugins))
		for _, e := range l.Plugins {
			e.Spec = WithoutUser(e.Spec)
			if slices.ContainsFunc(out, func(x Entry) bool { return x.Spec == e.Spec }) {
				continue
			}
			out = append(out, e)
		}
		l.Plugins = out
	}
	if slices.ContainsFunc(slices.Collect(maps.Values(l.Prefer)), func(s string) bool { return WithoutUser(s) != s }) {
		changed = true
		p := make(map[string]string, len(l.Prefer))
		for id, s := range l.Prefer {
			p[id] = WithoutUser(s)
		}
		l.Prefer = p
	}
	return changed
}

// listHasUser is whether plugins.json's bytes, b, keep a spec with a user
// part. The cheap look first: a list with no address with a user part in
// it anywhere isn't parsed.
func listHasUser(b []byte) bool {
	if !bytes.Contains(b, []byte("://")) || !bytes.Contains(b, []byte("@")) {
		return false
	}
	var l List
	if json.Unmarshal(b, &l) != nil {
		return false
	}
	return leaveUsersOut(&l)
}

// leaveUsersOutOfBak writes plugins.json's last good generation again
// without a user part, when it has one: the first save of a list an
// older version kept with a token makes that list the .bak.
func leaveUsersOutOfBak() {
	bak := lastgood.Bak(listPath())
	b, err := os.ReadFile(bak)
	if err != nil || !listHasUser(b) {
		return
	}
	var l List
	if json.Unmarshal(b, &l) != nil {
		return
	}
	leaveUsersOut(&l)
	if nb, err := json.MarshalIndent(l, "", "  "); err == nil {
		_ = steady.WriteFile(bak, nb, 0o600)
	}
}

// leaveUsersOutOfList saves plugins.json without a user part in its
// specs, when an older version (or an edit by hand) kept one: what is
// read of it never has one (readList), and this has the file and its
// .bak follow.
func leaveUsersOutOfList() {
	if b, err := os.ReadFile(listPath()); err != nil || !listHasUser(b) {
		if b, err := os.ReadFile(lastgood.Bak(listPath())); err == nil && listHasUser(b) {
			listFileMu.Lock()
			listMu.Lock()
			leaveUsersOutOfBak()
			listMu.Unlock()
			listFileMu.Unlock()
		}
		return
	}
	listFileMu.Lock()
	listMu.Lock()
	defer listMu.Unlock()
	defer listFileMu.Unlock()
	l, err := LoadNow()
	if err != nil {
		return
	}
	// the same plugins, so the host's inputs are what they were
	_ = saveUnseen(l)
}

// leaveUsersOutOfBun takes a spec's user part out of what bun keeps of
// it: plugins/package.json's dependencies and bun.lock (bun writes a
// spec into both as given), and its cache's clone of the repository,
// whose origin has the token too. The clone is made again from the
// address without it at the next install. installMu held.
func leaveUsersOutOfBun() {
	pj := filepath.Join(Dir(), "package.json")
	if b, err := os.ReadFile(pj); err == nil && bytes.Contains(b, []byte("@")) {
		var p struct {
			Dependencies map[string]string `json:"dependencies"`
		}
		if json.Unmarshal(b, &p) == nil {
			var olds []string
			for _, v := range p.Dependencies {
				if WithoutUser(v) != v {
					olds = append(olds, v)
				}
			}
			// the longest first, so one that starts another is never
			// replaced inside it
			slices.SortFunc(olds, func(a, b string) int { return len(b) - len(a) })
			if len(olds) > 0 && leaveUsersOutOfLock(olds) {
				nb := b
				for _, old := range olds {
					nb = bytes.ReplaceAll(nb, quoted(old), quoted(WithoutUser(old)))
				}
				if !bytes.Equal(nb, b) && json.Valid(nb) {
					_ = edit.WriteAtomic(pj, nb)
				}
			}
		}
	}
	es, err := os.ReadDir(installCacheDir())
	if err != nil {
		return
	}
	for _, e := range es {
		if !e.IsDir() || !strings.HasSuffix(e.Name(), ".git") {
			continue
		}
		dir := filepath.Join(installCacheDir(), e.Name())
		if u := cloneOrigin(dir); u != "" && WithoutUser(u) != u {
			_ = os.RemoveAll(dir)
		}
	}
}

// leaveUsersOutOfLock is bun.lock with each of olds (a dependency's spec
// as package.json has it) in place of the spec without its user part:
// false when the lock couldn't be written, and package.json is left as
// it is to be tried again with it.
func leaveUsersOutOfLock(olds []string) bool {
	lock := filepath.Join(Dir(), "bun.lock")
	b, err := os.ReadFile(lock)
	if err != nil {
		return true // none to change
	}
	nb := b
	for _, old := range olds {
		nb = bytes.ReplaceAll(nb, []byte(old), []byte(WithoutUser(old)))
	}
	if bytes.Equal(nb, b) {
		return true
	}
	return edit.WriteAtomic(lock, nb) == nil
}

// quoted is s as a JSON string, as bun writes it (no HTML escapes).
func quoted(s string) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return bytes.TrimRight(buf.Bytes(), "\n")
}

// LeaveUsersOut has what an older version kept of a plugin's address
// with its user part (a token, #8194) kept without it: plugins.json and
// its .bak, package.json, bun.lock and bun's cache. The gateway runs it
// as it starts; every bun command does the bun part first too.
func LeaveUsersOut() {
	leaveUsersOutOfList()
	installMu.Lock()
	defer installMu.Unlock()
	leaveUsersOutOfBun()
}
