package usage

import (
	"errors"
	"log"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// What a cap is held to is a sum of the log's calls, and one summed from
// part of the log is too small: it lets through what should be held. The
// pages show what could be read; a cap asks for the log whole, or is told
// that it can't be read and which file of it (LogFault). An archived part
// that has no call of the cap's period doesn't matter to it (log_since.go).

const (
	// logFaultRest is how long a log that couldn't be read isn't tried
	// again, at least: every request for a key with a cap asks.
	logFaultRest = 5 * time.Second
	// and at most, for a long log whose reading takes a while before it
	// breaks off, and one that is broken for good
	logFaultRestMost = 5 * time.Minute
)

// logRetryWait is how long after the log couldn't be read it is read once
// more: another program (a backup, a virus scanner) holds a file for less.
var logRetryWait = 100 * time.Millisecond

// logWhole is what is known of the log being unreadable, so that the
// requests asked meanwhile needn't each find it out, and it is said once.
var logWhole struct {
	sync.Mutex
	path  string
	fault *LogFault   // nil when it was last read whole
	was   os.FileInfo // its file then, nil when that couldn't be looked at
	until time.Time   // not tried again before, unless its file changes
	said  []string    // the files told of since it was last read whole
}

// stands: the fault found of a file that was as was needn't be looked for
// again until until, or until the file changes.
func (f *LogFault) stands(was os.FileInfo, until time.Time) bool {
	if !time.Now().Before(until) {
		return false
	}
	// put right meanwhile: whoever did it needn't wait
	now, _ := statLogFile(f.File)
	return now == nil && was == nil || sameLogInfo(now, was)
}

// rest is how long f stands, after a read of took: what is wrong in the
// file itself lasts until the file changes.
func (f *LogFault) rest(took time.Duration) time.Duration {
	if f.lasting() {
		return logFaultRestMost
	}
	return min(max(logFaultRest, 20*took), logFaultRestMost)
}

// logFaultNow is the fault that stands, nil when the log is to be read.
func logFaultNow(path string) *LogFault {
	logWhole.Lock()
	defer logWhole.Unlock()
	if logWhole.path != path || logWhole.fault == nil || !logWhole.fault.stands(logWhole.was, logWhole.until) {
		return nil
	}
	return logWhole.fault
}

// noteLogWhole keeps what reading the log at path came to, after took.
func noteLogWhole(path string, fault *LogFault, took time.Duration) {
	logWhole.Lock()
	if logWhole.path != path {
		logWhole.path, logWhole.said = path, nil
	}
	logWhole.fault = fault
	if fault == nil {
		if logWhole.said != nil {
			logWhole.said = nil
			log.Printf("usage: the usage log can be read again")
		}
		logWhole.Unlock()
		return
	}
	logWhole.was, _ = statLogFile(fault.File)
	logWhole.until = time.Now().Add(fault.rest(took))
	logWhole.Unlock()
	sayLogFault(path, fault)
}

// sayLogFault tells magpie's log of fault, once until the log at path is
// read whole again.
func sayLogFault(path string, fault *LogFault) {
	logWhole.Lock()
	defer logWhole.Unlock()
	if logWhole.path != path || slices.Contains(logWhole.said, fault.File) {
		return
	}
	logWhole.said = append(logWhole.said, fault.File)
	const held = "what was last read of it, and the calls since, are what spend caps and key limits are held to"
	if fault.Archived() {
		at := ""
		if info, err := statLogFile(fault.File); err == nil {
			at = ", " + info.ModTime().Format("2006-01-02 15:04")
		}
		log.Printf("usage: %v; %s, but for those that count from after the file was last written%s; moved out of %s, the rest is read without it", fault, held, at, logArchiveName)
		return
	}
	log.Printf("usage: %v; %s", fault, held)
}

// logWholeReads has the log read whole by one at a time: what one finds is
// what those waiting would.
var logWholeReads sync.Mutex

// wholeLog is the log read to its end, for a sum of its calls from since;
// a last line half written isn't in it yet. When it can't be read it is
// tried once more, after logRetryWait if wait, and then not for a while
// (LogFault.rest); what is read past a broken part will do when that has
// no call from since on (readSince).
func wholeLog(wait bool, since time.Time) (*logSnapshot, *LogFault) {
	path := Path()
	logWholeReads.Lock()
	defer logWholeReads.Unlock()
	f := logFaultNow(path)
	if f == nil {
		began := time.Now()
		var s *logSnapshot
		if s, f = readLog(true); f != nil {
			if wait {
				time.Sleep(logRetryWait)
			}
			s, f = readLog(true)
		}
		noteLogWhole(path, f, time.Since(began))
		if f == nil {
			logSince.got, logSince.fault = nil, nil
			return s, nil
		}
	}
	return readSince(path, f, since, wait)
}

// WholeLog reads the log, twice if need be, so that VisitWhole has it at
// hand, and is why the calls from since on can't all be read, nil when they
// can; the zero time asks for all of the log. It may wait between the two:
// it is asked before a lock is taken, VisitWhole with one held.
func WholeLog(since time.Time) *LogFault {
	_, f := wholeLog(true, since)
	return f
}

// VisitWhole is Visit of a log whose calls from since on can all be read;
// of one whose can't, fn is given nothing, and the fault says why.
func VisitWhole(since time.Time, fn func(Record)) *LogFault {
	s, f := wholeLog(false, since)
	if f == nil {
		visitBlocks(s.blocks, since, fn)
	}
	return f
}

// visitWhole is VisitFrom of a log whose calls from since on can all be
// read; an error, a *LogFault, when they can't.
func visitWhole(since time.Time, cur Cursor, reset func(), settled, tail func(Record)) (Cursor, error) {
	s, f := wholeLog(true, since)
	if f != nil {
		return cur, f
	}
	return s.visitFrom(since, cur, reset, settled, tail), nil
}

// logOwnSince reports whether nothing but this process has written to the
// log since at; false when that can't be told. It holds mu, so that a call
// is written and noted, or not begun.
func logOwnSince(at time.Time) bool {
	mu.Lock()
	defer mu.Unlock()
	path := Path()
	info, err := statLogFile(path)
	logOwn.Lock()
	defer logOwn.Unlock()
	return err == nil && logOwn.path == path && !logOwn.since.IsZero() && !logOwn.since.After(at) && sameLogContent(info, logOwn.last)
}

// OwnCallsSince is logOwnSince for the budgets of gateway keys, which keep
// sums of their own (package budget).
func OwnCallsSince(at time.Time) bool { return logOwnSince(at) }

// UnreadFileOf is the file err is of, for the owner's pages; nil when it is
// no LogFault.
func UnreadFileOf(err error) *provider.UnreadFile {
	var f *LogFault
	if !errors.As(err, &f) || f == nil {
		return nil
	}
	return &provider.UnreadFile{File: f.Where(), Why: f.Why(), Archived: f.Archived()}
}
