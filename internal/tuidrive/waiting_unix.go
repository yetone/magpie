//go:build darwin || linux

package tuidrive

import (
	"cmp"
	"slices"
	"time"
)

// waitingLongest is how long Waiting waits for the look. What it says is
// written as the run ends, at its caller's deadline, and the caller hears
// it only in the seconds it kept for that (the gateway's oneOffMargin,
// 3s): past them the whole line is lost, not this part of it alone.
var waitingLongest = 2 * time.Second

// Waiting is what the agent is doing while it has drawn nothing: the
// commands it runs (its descendants, the longest-running first) and how
// much memory it holds. ok is false when the kernel doesn't say, or not
// in waitingLongest.
//
// The kernel is asked, of the agent's own processes, and no ps is run:
// `ps -A` reads every process there is, and where it answered too late the
// run ended saying only that nothing was drawn (#11233).
func (t *Term) Waiting() (cmds []Running, rssKiB int64, ok bool) {
	if t == nil || t.cmd == nil || t.cmd.Process == nil {
		return nil, 0, false
	}
	type seen struct {
		cmds []Running
		rss  int64
		err  error
	}
	done := make(chan seen, 1)
	go func(look func(int) ([]Running, int64, error), root int) {
		var s seen
		s.cmds, s.rss, s.err = look(root)
		done <- s
	}(lookUnder, t.cmd.Process.Pid)
	late := time.NewTimer(waitingLongest)
	defer late.Stop()
	select {
	case s := <-done:
		return s.cmds, s.rss, s.err == nil
	case <-late.C:
		return nil, 0, false
	}
}

// lookUnder reads what runs under root, the longest-running first, and
// root's resident memory in KiB. A var so a test can give its own.
var lookUnder = func(root int) ([]Running, int64, error) {
	rss, err := residentKiB(root)
	if err != nil {
		return nil, 0, err
	}
	all, err := processes()
	if err != nil {
		return nil, 0, err
	}
	var cmds []Running
	for _, p := range under(all, root) {
		args := arguments(p.pid)
		if args == "" {
			// another user's, or ended since the listing
			args = p.name
		}
		cmds = append(cmds, Running{max(p.age, 0), args})
	}
	slices.SortStableFunc(cmds, func(a, b Running) int { return cmp.Compare(b.Age, a.Age) })
	return cmds, rss, nil
}

// process is one the kernel lists: name is its program's, cut short (16
// bytes at most), age how long ago it started.
type process struct {
	pid, ppid int
	age       time.Duration
	name      string
}

// under is all's processes under root, root left out.
func under(all []process, root int) []process {
	var found []process
	in := map[int]bool{root: true}
	for grew := true; grew; {
		grew = false
		for _, p := range all {
			if in[p.ppid] && !in[p.pid] {
				in[p.pid] = true
				found = append(found, p)
				grew = true
			}
		}
	}
	return found
}
