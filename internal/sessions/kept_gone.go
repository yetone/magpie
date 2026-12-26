package sessions

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"hash/fnv"
	"hash/maphash"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// The calls of a session file that went on its own: Claude Code's cleanup
// of sessions older than cleanupPeriodDays, a session removed in the agent
// or by hand. The call cache still holds what magpie read of it (its shard,
// or its section of a pack), and the sweep would take that with it, and
// what it spent out of Usage. Before it does, the calls' numbers are kept
// as Delete keeps them (kept_calls.go), untagged. Nothing is read again
// from the agent's files: only what magpie read before is kept.
//
// A file counts as gone only when it surely is (surelyGone): not there
// (ErrNotExist, not another error), in a folder that can be read, and not
// in a WSL distro, whose files can be out of reach for a while (a stopped
// distro, Settings' Detect agents in WSL turned off). A session that is a
// row in a file of many (OpenCode, Cursor's editor, ...) counts as gone only
// with its file. Any doubt keeps nothing.
//
// The same call listed again from a live file (a file moved, archived, put
// back) is dropped from the kept ones as soon as it is seen (dropRelisted,
// withKept), so it never counts twice.

// goneSeen are the packed sessions judged since the packs were read: each
// is looked at once (the sweep comes every minute), and one whose calls
// are kept on no later start either (goneIsKept). Guarded by goneMu.
var (
	goneMu   sync.Mutex
	goneSeen = map[string]bool{}
)

// forgetGoneSeen lets go of the sessions judged: another HOME's, or a
// Reset.
func forgetGoneSeen() {
	goneMu.Lock()
	goneSeen = map[string]bool{}
	goneMu.Unlock()
}

// keepGone keeps the calls of the cached sessions not listed (on) whose
// files are surely gone: each orphan shard in root (unlistedShards) and
// each packed session. It gives the orphan shards and the packs
// whose calls couldn't be kept, by name, for the sweep to leave until the
// next: a pack swept with them took the only copy (#9585, ManTouMT).
func keepGone(root string, on map[string]struct{}, orphans []string) (hold map[string]bool) {
	type gone struct {
		path, agent, shard, pack string
		size                     int64 // of its section, packed
	}
	var all []gone
	for _, name := range orphans {
		if !strings.HasSuffix(name, ".gob") {
			continue
		}
		path, agent := shardHead(filepath.Join(root, name))
		if _, listed := on[path]; path == "" || listed {
			continue
		}
		if surelyGone(path, agent) {
			all = append(all, gone{path: path, agent: agent, shard: name})
		}
	}
	callPacks.Lock()
	packsFor(root)
	var packed []gone
	goneMu.Lock()
	for p, r := range callPacks.byPath {
		if _, listed := on[p]; !listed && !goneSeen[p] {
			goneSeen[p] = true
			if !goneIsKept(p, r.size()) {
				packed = append(packed, gone{path: p, pack: r.file, size: r.size()})
			}
		}
	}
	goneMu.Unlock()
	pruneGoneMarks(callPacks.byPath)
	callPacks.Unlock()
	for _, g := range packed {
		b, ok := packedCalls(g.path)
		if !ok {
			continue
		}
		if _, agent := frameHead(bytes.NewReader(b)); surelyGone(g.path, agent) {
			g.agent = agent
			all = append(all, g)
		}
	}
	if len(all) == 0 {
		return nil
	}
	var calls []Call
	kept := map[string]int64{}
	for _, g := range all {
		// written by an older parser of its agent too: a raise since it
		// was read can't read the file again (loadGoneCalls)
		if st := loadGoneCalls(file{path: g.path, agent: g.agent}); st != nil {
			calls = append(calls, st.Calls...)
			if g.shard == "" {
				kept[g.path] = g.size
			}
		}
	}
	if _, err := keepCallNumbers(calls, ""); err == nil {
		markGoneKept(kept)
	} else {
		log.Printf("sessions: keeping the calls of %d session files gone: %v", len(all), err)
		hold = map[string]bool{}
		goneMu.Lock()
		for _, g := range all {
			if g.shard != "" {
				hold[g.shard] = true
			} else {
				delete(goneSeen, g.path) // tried again on the next sweep
				if g.pack != "" {
					hold[filepath.Base(g.pack)] = true // and read from its pack then
				}
			}
		}
		goneMu.Unlock()
	}
	return hold
}

// surelyGone says whether the session file at path, of agent, is surely
// not there any more: see the top of this file.
func surelyGone(path, agent string) bool {
	if agent == "" || !Reads(agent) || inWSL(path) {
		return false
	}
	if i := strings.LastIndex(path, "#"); i > 0 {
		if _, err := os.Lstat(path); err == nil {
			return false
		}
		path = path[:i] // a row of a file of many: gone with its file only
	}
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	// its folder, or the one that held it, can be read: not a drive that
	// isn't mounted, or a folder the user can't read now
	for dir, n := filepath.Dir(path), 0; n < 2; dir, n = filepath.Dir(dir), n+1 {
		d, err := os.Open(dir)
		if err == nil {
			_, err = d.Readdirnames(1)
			d.Close()
			return err == nil || err == io.EOF
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return false
		}
	}
	return false
}

// inWSL says whether path is in a WSL distro: on its share, or under the
// home of one listed.
func inWSL(path string) bool {
	if onWSLShare(path) {
		return true
	}
	wslSess.Lock()
	defer wslSess.Unlock()
	for _, l := range wslSess.lists {
		if l != nil && l.Home != "" && under(path, l.Home) {
			return true
		}
	}
	return false
}

// shardHead is the session file and agent a shard's first frame names.
func shardHead(name string) (path, agent string) {
	f, err := os.Open(name)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	return frameHead(f)
}

// frameHead is the session file and agent the first frame in names.
func frameHead(in io.Reader) (path, agent string) {
	var header [8]byte
	if _, err := io.ReadFull(in, header[:]); err != nil {
		return "", ""
	}
	size := binary.LittleEndian.Uint32(header[:4])
	if size == 0 || size > 256<<20 {
		return "", ""
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(in, data); err != nil || crc32.ChecksumIEEE(data) != binary.LittleEndian.Uint32(header[4:]) {
		return "", ""
	}
	k := frameBuffers.Get().(*frameBuffer)
	defer func() {
		k.frame()
		frameBuffers.Put(k)
	}()
	frame := k.frame()
	if decodeFrame(data, frame) != nil {
		return "", ""
	}
	return frame.State.Path, frame.State.Agent
}

// dropRelisted drops the kept calls a listed file (fs) has again: a file
// moved or put back, read under its new name. Only the files of a session
// some kept call is of are read, and each only until it has been matched
// against the kept calls as they are (relistedSeen), on a later start too
// (kept_marks.go). A file's calls are let go of before the next is read,
// all but those that are kept: every one of a session of thousands of
// calls in hundreds of files, a copy for each page asking at once, was
// most of a 1.35 GB peak (#2278).
func dropRelisted(fs []file) {
	// the page and the heatmap ask at once: the second finds the files
	// matched by the first
	relistTurn.Lock()
	defer relistTurn.Unlock()
	months := keptMonthFiles()
	idx := keptSessionsIn(months)
	if len(idx) == 0 {
		return
	}
	loadKeptMarks(callCacheDir())
	stamp := keptStamp(months)
	var live []Call // of the listed files, and kept
	var read []file
	var want map[uint64]struct{}
	var key []byte
	of := 0 // the files of a session some kept call is of
	for _, f := range fs {
		ss, sid := idx[f.agent], strings.TrimPrefix(f.key, f.agent+":")
		if ss == nil || f.cold || sid == "" || sid == f.key || !ss[sid] {
			continue
		}
		of++
		if relistedSeen.has(f, stamp) {
			continue
		}
		callsMu.Lock()
		_, cached := callCache[f.path]
		callsMu.Unlock()
		st := readRelisted(f, !cached)
		if want == nil {
			want = keptWanted(months)
		}
		for i := range st.Calls {
			key = appendKeptKey(key[:0], &st.Calls[i])
			if _, ok := want[maphash.Bytes(keptSeed, key)]; ok {
				live = append(live, numbersOnly(st.Calls[i]))
			}
		}
		if st.Size == f.size && st.Mod == f.mod.UnixNano() {
			read = append(read, f)
		}
		if !cached {
			// read for this match only: the Requests page keeps its own
			// copy of them (ReadCallSource lets go of its read too)
			letGoCalls(f.path, st)
		}
	}
	if len(read) == 0 && len(live) == 0 {
		return
	}
	// a file is marked only when nothing but this drop changed the kept
	// calls since they were listed: no file going meanwhile
	if left, only := keptDrop(live, stamp); only {
		relistedSeen.mark(read, stamp, left)
		relistedSeen.prune(fs, of)
	}
	writeKeptMarks()
}

// relistTurn is held by the one dropRelisted that reads and drops.
var relistTurn sync.Mutex

var readRelisted = readCallsFor // the tests count the reads

// keptStamp is the kept month files as listed: their paths, sizes and
// times, any of which a change to the kept calls changes.
func keptStamp(months []keptListed) uint64 {
	h := fnv.New64a()
	var b [16]byte
	for _, m := range months {
		h.Write([]byte(m.path))
		binary.LittleEndian.PutUint64(b[:8], uint64(m.size))
		binary.LittleEndian.PutUint64(b[8:], uint64(m.mod.UnixNano()))
		h.Write(b[:])
	}
	return h.Sum64()
}
