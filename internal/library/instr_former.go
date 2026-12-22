package library

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/edit"
)

// A former file is one an older magpie wrote an agent's part into and the
// agent still reads (Target.Former): Antigravity's ~/.gemini/config/
// GEMINI.md, before its part moved to the ~/.gemini/GEMINI.md that
// Antigravity, agy and Gemini CLI all read (MEGA_COOKING on X). Left there,
// the part is read a second time beside the one written now.
//
// Only magpie's part goes, and only while it is as magpie wrote it: the
// part last written for the agent or an agent sharing the former file (its
// applied hash, read before this sync writes anything), or the part it is
// given now. A part the user edited in the file is theirs and stays, said
// in the log; the user's own text around a part stays too, and a file left
// with nothing in it goes. Nothing is moved into the agent's file by hand:
// its part is written there as any agent's is, after what the user has
// written, never over it.

// formerOurs are the agent's former files holding a part of magpie's that
// is still as magpie wrote it, judged before the sync writes anything.
func (l *Library) formerOurs(t *Target, all []*Target) []string {
	if len(t.Former) == 0 {
		return nil
	}
	known := map[string]bool{}
	for _, o := range all {
		if o.Agent.ID != t.Agent.ID && !slices.ContainsFunc(o.Former, func(p string) bool { return slices.Contains(t.Former, p) }) {
			continue
		}
		if h := l.applied(o.Agent.ID).InstrHash; h != "" {
			known[h] = true
		}
		if w := l.plan(o.Agent.ID, all).part; w != "" {
			known[hash(w)] = true
		}
	}
	var out []string
	for _, p := range t.Former {
		if l.instrFile(p) == l.instrFile(t.Instructions) {
			continue // a link to the agent's own file
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			continue // not there, or unreadable: unknown, left alone
		}
		_, have, _, ok := split(strings.ReplaceAll(string(raw), "\r\n", "\n"))
		if !ok {
			continue
		}
		if !known[hash(have)] {
			log.Printf("library: %s: %s holds a part of magpie's edited since it was written: left as the user's", t.Agent.ID, p)
			continue
		}
		out = append(out, p)
	}
	return out
}

// leaveFormer takes magpie's part out of each of the files (formerOurs),
// once the agent's own file was written without a problem. A file read
// again here that changed since is left alone.
func leaveFormer(id string, files []string, b *backups, res *Result) {
	for _, p := range files {
		raw, err := os.ReadFile(p)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				res.fail(id, "instructions", err)
			}
			continue
		}
		file := strings.ReplaceAll(string(raw), "\r\n", "\n")
		if !strings.Contains(file, blockBegin) {
			continue
		}
		if err := b.keep(id, p); err != nil {
			res.fail(id, "instructions", err)
			continue
		}
		next := own(file)
		if next == "" {
			err = os.Remove(p)
		} else {
			err = edit.WriteAtomic(p, []byte(next+"\n"))
		}
		if err != nil {
			res.fail(id, "instructions", err)
			continue
		}
		res.changed(id)
	}
}

// formerDone says whether the agent's own file holds what it is given now,
// so that its part in a former file can go: when it is given nothing, or
// the file has a part of magpie's (written for it or for an agent reading
// the same file). A part another agent's sync couldn't write keeps the
// former one.
func (l *Library) formerDone(t *Target, all []*Target) bool {
	if l.plan(t.Agent.ID, all).part == "" {
		return true
	}
	raw, err := os.ReadFile(t.Instructions)
	if err != nil {
		return false
	}
	_, have, _, ok := split(strings.ReplaceAll(string(raw), "\r\n", "\n"))
	return ok && have != ""
}

// besideFormer are the sub-rules' files recorded in had that were written
// beside one of the former files: below its folder, links followed, as
// they are recorded (plan).
func besideFormer(had []SubagentFile, former []string) []SubagentFile {
	var out []SubagentFile
	for _, f := range had {
		for _, p := range former {
			if d := filepath.Dir(realBelow(p)); strings.HasPrefix(filepath.Clean(f.Path), d+string(filepath.Separator)) {
				out = append(out, f)
				break
			}
		}
	}
	return out
}
