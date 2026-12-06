//go:build !windows

package proc

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// rss reads the resident memory of the command and every process under
// it, with t.mu let go first: on macOS it asks ps, which Wait and Kill
// don't wait behind.
func (t *Tree) rss(cmd *exec.Cmd) (int64, bool) {
	pid := cmd.Process.Pid
	t.mu.Unlock()
	return treeRSS(pid)
}

// A resident is a process, its parent and the memory it holds resident,
// in bytes.
type resident struct {
	pid, ppid int
	bytes     int64
}

// treeRSS is the resident memory of pid and of every process started
// under it, at any depth. An interactive Claude Code run's command is
// `magpie claude-tui-helper`, and the claude that holds the memory runs
// under it: read alone, the helper's few MiB let a bloated claude be kept
// turn after turn (bbfatx on X). False when the listing can't be read or
// pid isn't in it.
//
// The listing is waited for rssLongest at most. It asks the system about
// other processes, and that can hang where nothing ends it: `ps -A` on a
// Mac with a stale NFS mount sat in the kernel past its kill, and its
// caller, the end of a Claude Code turn, held the request's slot for good
// (mayne_wong on X). One past its time is left to end in the background,
// and until it has, the memory is unknown at once.
func treeRSS(pid int) (int64, bool) {
	if rssStuck.Load() > 0 {
		return 0, false
	}
	list := residents // read here: a test's own is put back as it ends
	type listing struct {
		rows []resident
		err  error
	}
	done := make(chan listing, 1)
	go func() {
		rows, err := list(pid)
		done <- listing{rows, err}
	}()
	t := time.NewTimer(rssLongest)
	defer t.Stop()
	select {
	case l := <-done:
		if l.err != nil {
			return 0, false
		}
		return sumTree(l.rows, pid)
	case <-t.C:
		rssStuck.Add(1)
		go func() {
			<-done
			rssStuck.Add(-1)
		}()
		return 0, false
	}
}

// rssLongest is how long treeRSS waits for its listing.
var rssLongest = 5 * time.Second

// rssStuck is how many listings outlived rssLongest and haven't come back.
var rssStuck atomic.Int32

// residents lists pid and every process under it, each with its parent
// and resident memory, or more processes than those (osResidents). A var
// so a test can give its own.
var residents = osResidents

// procResidents reads root's <pid>/stat files. One a process that ended
// meanwhile took with it is left out.
func procResidents(root string, page int64) ([]resident, error) {
	ents, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var rows []resident
	for _, e := range ents {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, e.Name(), "stat"))
		if err != nil {
			continue
		}
		if r, ok := parseStat(b, page); ok {
			rows = append(rows, r)
		}
	}
	if len(rows) == 0 {
		return nil, errors.New("no process in " + root)
	}
	return rows, nil
}

// parseStat reads a /proc/<pid>/stat line: pid (comm) state ppid ... with
// rss, in pages, the 24th field. comm can hold spaces and parentheses, so
// the fields after it are counted from its last ')'.
func parseStat(b []byte, page int64) (resident, bool) {
	open := bytes.IndexByte(b, '(')
	end := bytes.LastIndexByte(b, ')')
	if open <= 0 || end < open {
		return resident{}, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b[:open])))
	if err != nil || pid <= 0 {
		return resident{}, false
	}
	f := strings.Fields(string(b[end+1:]))
	// f[0] is field 3 (state): ppid is field 4, rss field 24
	if len(f) < 22 {
		return resident{}, false
	}
	ppid, err1 := strconv.Atoi(f[1])
	pages, err2 := strconv.ParseInt(f[21], 10, 64)
	if err1 != nil || err2 != nil || pages < 0 {
		return resident{}, false
	}
	return resident{pid, ppid, pages * page}, true
}

// parseResidents reads ps's lines of "pid ppid rss", rss in KiB.
func parseResidents(out string) []resident {
	var rows []resident
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) != 3 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		kib, err3 := strconv.ParseInt(f[2], 10, 64)
		if err1 != nil || err2 != nil || err3 != nil || pid <= 0 || kib < 0 {
			continue
		}
		rows = append(rows, resident{pid, ppid, kib << 10})
	}
	return rows
}

// sumTree adds up root's resident memory and that of every process under
// it. False when root isn't listed, or the sum is 0: just after its exec,
// and under WSL2 on a first read, a process can say 0 kB, which isn't a
// reading (#4033).
func sumTree(rows []resident, root int) (int64, bool) {
	held := make(map[int]int64, len(rows))
	kin := make([]Kin, 0, len(rows))
	for _, r := range rows {
		held[r.pid] = r.bytes
		kin = append(kin, Kin{PID: r.pid, PPID: r.ppid})
	}
	total, ok := held[root]
	if !ok {
		return 0, false
	}
	for _, p := range under(kin, root) {
		total += held[p]
	}
	return total, total > 0
}

func parseKiB(s string) (int64, bool) {
	kb, err := strconv.ParseInt(s, 10, 64)
	if err != nil || kb <= 0 {
		return 0, false
	}
	return kb << 10, true
}
