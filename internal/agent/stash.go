package agent

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/provider"
)

// The stash remembers what an agent's config said before magpie pointed it
// at the gateway, so switching back restores it instead of guessing.
//
// stash.json holds every agent's originals, so a change to it is read,
// changed and written under stashMu, and written whole (edit.WriteAtomic):
// two changes at once, or one cut short, never leave it half there, which
// the next change read as no stash and wrote back over every agent's. A
// file that doesn't parse (edited by hand, or half written by an older
// magpie) is copied aside before it is written over, so what it held can
// still be got back.
//
// stashMu holds stash.json's file lock too (filelock.Mutex): the gateway
// that runs all day and a magpie run from a terminal, a script or the
// GUI's own process each change the stash, and a process-local lock let
// the later whole-file write go out with what it had read before the
// other's change. The record of what magpie wrote went with it while the
// value stayed in the agent's config, which then read as the user's
// ever after: Claude Code's modelSettings rows held a 1M model at
// 272000 with claude.model_budgets gone (#4574).
//
// A look that writes nothing (peek, unstashPeek, avibeStashed) reads
// without it: stash.json is only ever replaced whole (edit.WriteAtomic),
// so a read sees one whole file, and the lock would make stash.json.lock
// where a generation for another computer must leave this one as it was
// (TestGenerateIsTheAdapters, #7002), and wait on another magpie for
// nothing.
var stashMu = filelock.Mutex{Path: func() string { return stashPath() + ".lock" }}

func stashPath() string { return filepath.Join(filepath.Dir(provider.Path()), "stash.json") }

// stashLoad is the stash as a map of the caller's own, to change and write
// back.
func stashLoad() map[string]string {
	m, _ := stashLoadChecked()
	return m
}

// stashLoadChecked is stashLoad with read and parse errors kept: a caller
// deciding whether recovery is finished must not take an unknown stash
// for an empty one. The caller holds stashMu when it writes the result.
func stashLoadChecked() (map[string]string, error) {
	m, err := stashReadChecked(filememo.ReadNow[map[string]string])
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	m = maps.Clone(m)
	if m == nil {
		m = map[string]string{}
	}
	genStashInto(m)
	return m, err
}

// stashShared is the stash for a look at its values: shared with every
// other look, so never changed. Each window poll looks at it hundreds of
// times, and a fresh read and parse for each was 35 MB of what twenty
// polls allocated.
func stashShared() map[string]string {
	m := stashRead(filememo.Read[map[string]string])
	if genStashHeld() {
		m = maps.Clone(m)
		if m == nil {
			m = map[string]string{}
		}
		genStashInto(m)
	}
	return m
}

func stashRead(read func(kind, path string, parse func([]byte) (map[string]string, error)) (map[string]string, error)) map[string]string {
	m, _ := stashReadChecked(read)
	return m
}

func stashReadChecked(read func(kind, path string, parse func([]byte) (map[string]string, error)) (map[string]string, error)) (map[string]string, error) {
	return read("stash", stashPath(), func(b []byte) (map[string]string, error) {
		out := map[string]string{}
		err := json.Unmarshal(b, &out)
		return out, err
	})
}

// stashWrite writes m as the stash, a file there that doesn't parse kept
// aside first. The caller holds stashMu.
func stashWrite(m map[string]string) error {
	// a generation's values (gen.go) are never written: they live in
	// memory for the run, and stash.json is left as it was. Skip rewriting
	// whenever valid stash.json on disk already matches m (#10459).
	m = withoutGen(m)
	if cur, err := stashReadChecked(filememo.ReadNow[map[string]string]); (err == nil || (errors.Is(err, fs.ErrNotExist) && genStashHeld())) && maps.Equal(m, cur) {
		return nil
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	p := stashPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	// stashLoad reads a file that doesn't unmarshal into the stash (a JSON
	// array too, not only one cut short) as empty: it is copied aside, and
	// one that can't be copied isn't written over
	if err := lastgood.KeepUnparsed(p, lastgood.Into[map[string]string]); err != nil {
		log.Printf("stash.json wasn't written over: %v", err)
		return err
	}
	// made 0600 first: WriteAtomic keeps a file's mode, and the stash holds
	// keys
	if f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err == nil {
		f.Close()
	} else if !errors.Is(err, fs.ErrExist) {
		return err
	}
	return edit.WriteAtomic(p, b)
}

func stash(kv map[string]string) {
	_ = stashSave(kv)
}

// stashSave lets callers abort before overwriting the original config.
func stashSave(kv map[string]string) error {
	if kv = genStash(kv); len(kv) == 0 {
		return nil
	}
	stashMu.Lock()
	defer stashMu.Unlock()
	m := stashLoad()
	for k, v := range kv {
		if v == "" {
			delete(m, k)
		} else {
			m[k] = v
		}
	}
	return stashWrite(m)
}

// onceThen is edit.Once for a change magpie records in the stash: what fn
// hands to then runs once the file is written, so a write that fails leaves
// no record of what isn't in the file.
func onceThen(path string, fn func(file string, then func(func())) error) error {
	var after []func()
	if err := edit.Once(path, func(file string) error {
		return fn(file, func(f func()) { after = append(after, f) })
	}); err != nil {
		return err
	}
	for _, f := range after {
		f()
	}
	return nil
}

// forget drops stashed values without restoring them.
func forget(keys ...string) {
	if keys = genForget(keys); len(keys) == 0 {
		return
	}
	stashMu.Lock()
	defer stashMu.Unlock()
	m := stashLoad()
	for _, k := range keys {
		delete(m, k)
	}
	stashWrite(m)
}

func unstash(key string) string {
	if isGenKey(key) {
		return genUnstash(key)
	}
	stashMu.Lock()
	defer stashMu.Unlock()
	m := stashLoad()
	v := m[key]
	if v != "" {
		delete(m, key)
		stashWrite(m)
	}
	return v
}

// peek reads stashed values without taking them out, for a change that
// writes the config first and only then takes the originals out of the
// stash (#4258): a write that fails leaves them stashed for the next try.
func peek(keys ...string) map[string]string { return peekIn(stashLoad(), keys) }

func peekIn(m map[string]string, keys []string) map[string]string {
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if v := m[k]; v != "" {
			out[k] = v
		}
	}
	return out
}

// forgetValues takes peeked values out of the stash once the write that
// replaces them has gone through, each only while it is still the one
// peeked: a value written since, here or by another magpie, stays stashed.
func forgetValues(peeked map[string]string) {
	if peeked = genForgetValues(peeked); len(peeked) == 0 {
		return
	}
	stashMu.Lock()
	defer stashMu.Unlock()
	m := stashLoad()
	dropped := false
	for k, v := range peeked {
		if m[k] == v {
			delete(m, k)
			dropped = true
		}
	}
	if dropped {
		stashWrite(m)
	}
}
