package library

import (
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/edit"
)

// What a sync writes into an agent's file of a sub-rule is kept here too,
// by its hash, which the agent's record names. An agent's edit is told from
// the library's by the text both started from, and the library's own file
// may say something else by the time a sync sees the edit: without that
// text the two can't be told apart, and the agent's file was left as it was
// at every sync from then on (#12087).

// writtenDir is where those texts are, one a file.
func writtenDir() string { return filepath.Join(Dir(), ".written") }

// keepWritten keeps the texts the records are of, those not kept yet: a
// file written before magpie kept them has its text from the first sync
// that finds it as it should be.
func keepWritten(recs []SubagentFile, files []ownFile) {
	for _, r := range recs {
		i := slices.IndexFunc(files, func(w ownFile) bool { return w.path == r.Path })
		if i < 0 {
			continue
		}
		p := filepath.Join(writtenDir(), r.Hash)
		if _, err := os.Stat(p); err == nil {
			continue
		}
		body := files[i].body()
		if subagentHash(body) != r.Hash {
			continue // left as the agent has it: its text is an older one
		}
		if err := edit.WritePrivate(p, body); err != nil {
			log.Printf("library: the text written to %s can't be kept: %v", r.Path, err)
		}
	}
}

// pruneWritten removes the texts no record is of any more.
func (l *Library) pruneWritten() {
	es, err := os.ReadDir(writtenDir())
	if err != nil {
		return
	}
	named := map[string]bool{}
	for _, a := range l.Applied {
		if a == nil {
			continue
		}
		for _, f := range a.InstrFiles {
			named[f.Hash] = true
		}
	}
	for _, e := range es {
		if !named[e.Name()] && !e.IsDir() {
			os.Remove(filepath.Join(writtenDir(), e.Name()))
		}
	}
}

// wroteLast is the library's text an agent's file was written from, by the
// record's hash, and that text as the file had it; "" when neither is known
// any more. lib is the library's text of now.
func (x *instrSub) wroteLast(hash, lib string) (base, as string) {
	// one the library had, kept aside before it was changed: the file's own
	// name, or its folder's before it (backups.keep)
	name := filepath.Base(filepath.FromSlash(x.name))
	var kept []string
	for _, pat := range []string{name, filepath.Join("*", name)} {
		m, _ := filepath.Glob(filepath.Join(BackupDir(), "*", fileName("library"), pat))
		kept = append(kept, m...)
	}
	slices.Sort(kept)
	for _, p := range slices.Backward(kept) {
		raw, err := os.ReadFile(p)
		if err != nil || len(raw) > maxInstrEdit {
			continue
		}
		t := cleanText(string(raw))
		if as := x.render(t); subagentHash([]byte(as+"\n")) == hash {
			return t, as
		}
	}
	raw, err := os.ReadFile(filepath.Join(writtenDir(), hash))
	if err != nil || subagentHash(raw) != hash {
		return "", ""
	}
	as = cleanText(string(raw))
	lines, back := strings.Split(as, "\n"), strings.Split(x.back(as), "\n")
	if len(lines) != len(back) {
		return "", ""
	}
	// a line the library still has is as it has it, its links too
	now := strings.Split(lib, "\n")
	if own := strings.Split(x.render(lib), "\n"); len(own) == len(now) {
		has := map[string]string{}
		for i, n := range own {
			has[n] = now[i]
		}
		for i, n := range lines {
			if t, ok := has[n]; ok {
				back[i] = t
			}
		}
	}
	return strings.Join(back, "\n"), as
}
