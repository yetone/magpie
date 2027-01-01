package sessions

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/dirent"
)

// ccMaxDepth is how many folders deep a Claude Code project folder, and a
// session's subagents/ folder, are read: a folder linked into itself is
// read no deeper.
const ccMaxDepth = 8

// everySession is eachCCFile's subs for a listing of every session.
func everySession(string) bool { return true }

// eachCCFile calls fn with each transcript in root, a project folder of an
// agent that keeps its sessions as Claude Code does, at any depth, as
// ccusage reads them (projects/**/*.jsonl; shangyuan0818 on X: sessions in
// a folder below a project's were read by neither Usage nor Sessions):
//
//   - a session's own <id>.jsonl (main), in the project's folder or in a
//     folder of the user's own below it;
//   - its subagents' in <id>/subagents/: any .jsonl there, and an agent's
//     agent-*.jsonl at any depth below it. Claude Code files an agent in a
//     folder its run names (setAgentTranscriptSubdir: a workflow's agents
//     in workflows/<run>/, beside the run's journal.jsonl, which isn't a
//     transcript) and lists them reading subagents/ recursively.
//
// A session's subagents are looked for when subs says so. Every folder is
// read through readDirectory, kept until its mtime changes: a session's
// folder costs a stat of its subagents/, as it did before, and a folder of
// the user's own one of itself. Tool results, of which a long session has
// hundreds, are never read.
func eachCCFile(agent, root string, subs func(sid string) bool, fn func(dir, name, sid string, main bool)) {
	ccWalk(bridgedIn(agent), root, 0, subs, fn)
}

func ccWalk(bridged func(id string) bool, dir string, depth int, subs func(string) bool, fn func(dir, name, sid string, main bool)) {
	entries := readDirectory(dir)
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() && strings.HasSuffix(name, ".jsonl") {
			if sid := strings.TrimSuffix(name, ".jsonl"); !bridged(sid) {
				fn(dir, name, sid, true)
			}
			continue
		}
		if name == "tool-results" || bridged(name) || !dirent.IsFolder(dir, e) {
			continue
		}
		path := filepath.Join(dir, name)
		switch {
		case name == "subagents" && depth > 0:
			// the subagents of the folder they are in, a session whose
			// own file is gone or kept elsewhere
			if sid := filepath.Base(dir); subs(sid) {
				ccSubagents(path, sid, 0, fn)
			}
		case ccSessionFolder(name, entries):
			if subs(name) {
				ccSubagents(filepath.Join(path, "subagents"), name, 0, fn)
			}
		case depth < ccMaxDepth:
			ccWalk(bridged, path, depth+1, subs, fn)
		}
	}
}

// ccSubagents calls fn with each subagent transcript in dir, a session's
// subagents/ folder (depth 0) or a folder below it.
func ccSubagents(dir, sid string, depth int, fn func(dir, name, sid string, main bool)) {
	for _, e := range readDirectory(dir) {
		name := e.Name()
		switch {
		case !e.IsDir() && strings.HasSuffix(name, ".jsonl"):
			// below subagents/ itself, an agent's own file alone
			if depth == 0 || strings.HasPrefix(name, "agent-") {
				fn(dir, name, sid, false)
			}
		case depth < ccMaxDepth && dirent.IsFolder(dir, e):
			ccSubagents(filepath.Join(dir, name), sid, depth+1, fn)
		}
	}
}

// ccSessionFolder says whether name, a folder among entries, is a
// session's (its subagents and tool results): its name is a session id
// Claude Code makes (a UUID), or a session's file of that name is beside
// it. entries are sorted by name, as os.ReadDir gives them.
func ccSessionFolder(name string, entries []os.DirEntry) bool {
	if ccSessionID(name) {
		return true
	}
	want := name + ".jsonl"
	_, found := slices.BinarySearchFunc(entries, want, func(e os.DirEntry, t string) int { return strings.Compare(e.Name(), t) })
	return found
}

// ccSessionID says whether s is shaped as Claude Code's session ids are:
// a UUID, 8-4-4-4-12 hex digits.
func ccSessionID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F') {
				return false
			}
		}
	}
	return true
}

// ccSubagentSession is the session whose subagents/ folder p, a Claude Code
// file, is in, at any depth below it (eachCCFile): the folder the nearest
// subagents/ above p is in. Looked for up to the project's folder (the one
// in a projects/ folder); a subagents/ folder of the project's own is no
// session's.
func ccSubagentSession(p string) (string, bool) {
	d := filepath.Dir(p)
	for range 2*ccMaxDepth + 2 {
		up := filepath.Dir(d)
		if filepath.Base(d) == "subagents" {
			if filepath.Base(filepath.Dir(up)) == "projects" {
				return "", false
			}
			return filepath.Base(up), true
		}
		if up == d || filepath.Base(up) == "projects" {
			return "", false
		}
		d = up
	}
	return "", false
}
