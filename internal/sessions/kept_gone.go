package sessions

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"hash/fnv"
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
// is looked at once (the sweep comes every minute). Guarded by goneMu.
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
// files are surely gone: each orphan shard in root (shards are the listed
// ones') and each packed session. It gives the orphan shards and the packs
// whose calls couldn't be kept, by name, for the sweep to leave until the
// next: a pack swept with them took the only copy (#9585, ManTouMT).
func keepGone(root string, on map[string]struct{}, shards map[string]bool) (hold map[string]bool) {
	type gone struct{ path, agent, shard, pack string }
	var all []gone
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".gob") || shards[e.Name()] {
			continue
		}
		path, agent := shardHead(filepath.Join(root, e.Name()))
		if _, listed := on[path]; path == "" || listed {
			continue
		}
		if surelyGone(path, agent) {
			all = append(all, gone{path: path, agent: agent, shard: e.Name()})
		}
	}
	callPacks.Lock()
	packsFor(root)
	var packed []gone
	goneMu.Lock()
	for p, r := range callPacks.byPath {
		if _, listed := on[p]; !listed && !goneSeen[p] {
			goneSeen[p] = true
			packed = append(packed, gone{path: p, pack: r.file})
		}
	}
	goneMu.Unlock()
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
	for _, g := range all {
		// written by an older parser of its agent too: a raise since it
		// was read can't read the file again (loadGoneCalls)
		if st := loadGoneCalls(file{path: g.path, agent: g.agent}); st != nil {
			calls = append(calls, st.Calls...)
		}
	}
	if _, err := keepCallNumbers(calls, ""); err != nil {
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
// against the kept calls as they are (relistedSeen).
func dropRelisted(fs []file) {
	months := keptMonthFiles()
	idx := keptSessionsIn(months)
	if len(idx) == 0 {
		return
	}
	stamp := keptStamp(months)
	var live []Call
	var read []file
	for _, f := range fs {
		ss, sid := idx[f.agent], strings.TrimPrefix(f.key, f.agent+":")
		if ss == nil || f.cold || sid == "" || sid == f.key || !ss[sid] || relistedSeen.has(f, stamp) {
			continue
		}
		callsMu.Lock()
		_, cached := callCache[f.path]
		callsMu.Unlock()
		st := readRelisted(f, !cached)
		live = append(live, st.Calls...)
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
	// a file is marked only when nothing changed the kept calls since they
	// were listed: neither this drop nor a file going meanwhile
	if keptDrop(live) && keptStamp(keptMonthFiles()) == stamp {
		relistedSeen.mark(read, stamp)
	}
}

var readRelisted = readCallsFor // the tests count the reads

// relistedSeen is each listed file dropRelisted matched against the kept
// calls and found none of to drop: its size and time then, while the kept
// month files are as they were (stamp). Every Requests page lists the call
// sources, and each listing read every such file's calls again, copied
// them and made a key of each call to look for: a session with calls
// kept from a file it was in before paid that on every page, and left
// its calls in the row cache beside Requests' own copy.
var relistedSeen relisted

type relisted struct {
	sync.Mutex
	stamp uint64
	files map[string][2]int64
}

func (r *relisted) has(f file, stamp uint64) bool {
	r.Lock()
	defer r.Unlock()
	at, ok := r.files[f.path]
	return ok && r.stamp == stamp && at == [2]int64{f.size, f.mod.UnixNano()}
}

func (r *relisted) mark(fs []file, stamp uint64) {
	r.Lock()
	defer r.Unlock()
	if r.stamp != stamp || r.files == nil || fs == nil {
		r.stamp, r.files = stamp, map[string][2]int64{}
	}
	for _, f := range fs {
		r.files[f.path] = [2]int64{f.size, f.mod.UnixNano()}
	}
}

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
