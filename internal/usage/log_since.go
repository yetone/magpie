package usage

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// An archived part that is broken for good says nothing of today: a call
// is written once it is made, so a part last written before a period began
// has none of the period's. A cap whose period began since then is held to
// the log without that part, read past it (readSince); one that may count
// a call of it needs the whole log (log_whole.go). A part written again
// later (gzipped, brought back from a backup) has the later time, which
// only holds more.

// logSinceSlack is what a file's time and a call's may be apart: two
// clocks, or a disk that keeps times to the second.
const logSinceSlack = time.Minute

// logSince is the log's end that was last read past a broken part, and why
// one couldn't be. Held with logWholeReads.
var logSince struct {
	path string
	got  *sinceRead

	fault *LogFault   // of a part read then, or of usage.jsonl
	was   os.FileInfo // as logWhole's
	until time.Time
}

// sinceRead is the log from the parts written to after from.
type sinceRead struct {
	from    time.Time
	stream  *logStream
	settled bool
	log     *logSnapshot // its blocks alone
	full    int          // how many of them are full
	off     int64        // where those end in stream
	last    []byte       // the line that ends there
}

// mayTellSince reports whether the file f is of may have a call made after
// from.
func (f *LogFault) mayTellSince(path string, from time.Time) bool {
	if filepath.Dir(f.File) != logArchiveDir(path) {
		return true // usage.jsonl, or the archive itself
	}
	info, err := statLogFile(f.File)
	return err != nil || info.ModTime().After(from)
}

// lasting: f is of what is in the file, which only a change of the file
// puts right, and not of the file being held or out of reach. usage.jsonl
// is written to all the time.
func (f *LogFault) lasting() bool {
	var p *fs.PathError
	return f.Archived() && !errors.As(f.Err, &p) && !errors.Is(f.Err, errLogMoving)
}

// readSince is the log at path, which can't be read whole for why, as far
// as a period from since asks: without the parts that have no call of it.
// The fault when one that may have can't be read. Called with
// logWholeReads held.
func readSince(path string, why *LogFault, since time.Time, wait bool) (*logSnapshot, *LogFault) {
	from := since.Add(-logSinceSlack)
	if since.IsZero() || why.mayTellSince(path, from) {
		return nil, why
	}
	k := &logSince
	if k.path != path {
		k.path, k.got, k.fault = path, nil, nil
	}
	if k.fault != nil && k.fault.stands(k.was, k.until) && k.fault.mayTellSince(path, from) {
		return nil, k.fault
	}
	began := time.Now()
	read := func() (*sinceRead, *LogFault) {
		// periods share the read of the one that began first
		if k.got != nil && k.got.from.Before(from) {
			r, err := k.got.next(path, k.got.from)
			if err == nil {
				return r, nil
			}
			if f := logFaultOf(path, err); f.mayTellSince(path, from) {
				return nil, f
			}
		}
		r, err := k.got.next(path, from)
		if err != nil {
			return nil, logFaultOf(path, err)
		}
		return r, nil
	}
	r, f := read()
	if f != nil {
		if wait {
			time.Sleep(logRetryWait)
		}
		r, f = read()
	}
	if f != nil {
		k.fault = f
		k.was, _ = statLogFile(f.File)
		k.until = time.Now().Add(f.rest(time.Since(began)))
		sayLogFault(path, f)
		return nil, f
	}
	k.got = r
	return r.log, nil
}

// next is the log at path from from on, read on from r when that is what r
// is of and it only grew.
func (r *sinceRead) next(path string, from time.Time) (*sinceRead, error) {
	began := logIndexNow()
	st, err := statLogStreamSince(path, from)
	if err != nil {
		return nil, err
	}
	n := &sinceRead{from: from, stream: st, settled: settledLogStamp(st.info, began), log: &logSnapshot{path: path, info: st.info}}
	if r != nil && r.from.Equal(from) && r.stream.path == path && r.stream.key == st.key {
		if r.settled && n.settled && sameLogInfo(r.stream.info, st.info) {
			return r, nil
		}
		if r.full > 0 && r.grewInto(st) {
			n.log.blocks, n.full, n.off, n.last = slices.Clone(r.log.blocks[:r.full]), r.full, r.off, r.last
		}
	}
	f, err := st.open(n.off)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	rd := bufio.NewReaderSize(f, 64<<10)
	var tail *rowChunk
	routes := routeRows{}
	var rec Record
	var long []byte
	for off, size := n.off, st.size(); off < size; {
		var b []byte
		b, long, err = readLine(rd, long)
		if err == io.EOF {
			break // the last line, half written
		}
		if err != nil {
			return nil, err
		}
		off += int64(len(b))
		rec = Record{}
		if json.Unmarshal(b, &rec) != nil || rec.IsProbe() {
			continue
		}
		if tail == nil {
			tail = &rowChunk{}
		}
		routes.handedOn(tail, &rec)
		tail.add(Row{Record: rec, Source: rec.Source}, "", off, false)
		routes.seen(tail, len(tail.Rows)-1)
		if len(tail.Rows) == logBlockRows {
			n.log.blocks = append(n.log.blocks, tail.freeze())
			tail = nil
			clear(routes)
			n.full, n.off, n.last = len(n.log.blocks), off, slices.Clone(b)
		}
	}
	// a gzipped part is checked at its end, past its last line
	if _, err := rd.Peek(1); err != nil && err != io.EOF {
		return nil, err
	}
	if tail != nil {
		n.log.blocks = append(n.log.blocks, tail.freeze())
	}
	return n, nil
}

// grewInto reports whether st, of the same parts as r, has what r read:
// usage.jsonl is appended to, and is the same file with the line r's full
// blocks end with where it was. A fingerprint of all before it, as the
// whole log's read takes, would read each part again for every call.
func (r *sinceRead) grewInto(st *logStream) bool {
	if st.info == nil || !sameLogFile(r.stream.info, st.info) || st.size() < r.stream.size() {
		return false
	}
	if r.off <= st.base {
		return true // in the parts, which are the same
	}
	last := make([]byte, len(r.last))
	return st.readAt(last, r.off-int64(len(last))) == nil && string(last) == string(r.last)
}
