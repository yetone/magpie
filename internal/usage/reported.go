package usage

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// reported holds the request ids of the reported calls usage.jsonl already
// has (#1874), so a client that sends a call twice, or again after a
// restart, adds it once. It is read from the log itself, never kept apart:
// the log is what the page counts, so it is what says what was counted.
// Only reported rows are looked at, so the set is as big as what clients
// have reported, not as the gateway's history.
var reported struct {
	// ingest is held for a whole IngestReported: two posts of one rid at
	// once must not both find it new.
	ingest sync.Mutex
	path   string
	mark   logMark // how far the log was read, its parts first
	rids   map[string]bool
}

// reportedMark is how a reported row's line spells its source, which the
// scan looks for before it parses a line.
var reportedMark = []byte(`"source":"` + SourceReported + `"`)

// catchUpReported reads the lines written to the log since the last look
// and notes the request ids of the reported calls among them, the log's
// parts (usage-archive/) first. A log that is now another, or shorter, is
// read again from the start. Called with reported.ingest held.
func catchUpReported(path string) error {
	s, err := statLogStream(path)
	if err != nil {
		return err
	}
	if s.info == nil && len(s.parts) == 0 {
		reported.path, reported.mark, reported.rids = path, logMark{}, map[string]bool{}
		return nil
	}
	if reported.rids == nil || reported.path != path || !reported.mark.holds(s) {
		reported.path, reported.mark, reported.rids = path, logMark{}, map[string]bool{}
	}
	defer reported.mark.at(s)
	if reported.mark.off == s.size() {
		return nil
	}
	f, err := s.open(reported.mark.off)
	if err != nil {
		return err
	}
	defer f.Close()
	rd := bufio.NewReaderSize(f, 64<<10)
	for {
		line, err := rd.ReadBytes('\n')
		if err != nil {
			if err != io.EOF {
				return err // what was read stands; the rest is read next time
			}
			break // an unfinished last line is read again once it ends
		}
		reported.mark.read(line)
		if !bytes.Contains(line, reportedMark) {
			continue
		}
		var r struct {
			RID    string `json:"rid"`
			Source string `json:"source"`
		}
		if json.Unmarshal(line, &r) == nil && r.Source == SourceReported && r.RID != "" {
			reported.rids[r.RID] = true
		}
	}
	return nil
}

// IngestReported writes the calls a client reported (#1874) to the log
// the gateway writes its own to, under the same lock, each marked
// SourceReported. A call whose request id the log already has as reported,
// or that came earlier in recs, is skipped. It answers, for each record,
// whether it was written. The records must already be checked: each has
// a RequestID.
//
// Nothing else the gateway does on a call happens: no observer sees it
// (the call is the client's, which can send its own), and no caller key's
// budget is spent, since the call didn't go through magpie.
//
// Another computer's copy of a call written here is held back from then on
// (SettleShared, plugins#1835): this computer's row counts it.
func IngestReported(recs []Record) ([]bool, error) {
	took, err := ingestReported(recs)
	if err == nil && slices.Contains(took, true) {
		SettleShared()
		appended()
	}
	return took, err
}

func ingestReported(recs []Record) ([]bool, error) {
	reported.ingest.Lock()
	defer reported.ingest.Unlock()
	path := Path()
	// most of the catching up is done before the gateway's lock is taken,
	// so a long log doesn't hold its calls up; what it wrote meanwhile is
	// read under the lock below
	if err := catchUpReported(path); err != nil {
		return nil, err
	}
	mu.Lock()
	defer mu.Unlock()
	if err := catchUpReported(path); err != nil {
		return nil, err
	}
	took := make([]bool, len(recs))
	var buf []byte
	batch := map[string]bool{}
	for i, r := range recs {
		if r.RequestID == "" || reported.rids[r.RequestID] || batch[r.RequestID] {
			continue
		}
		r.Source = SourceReported
		r.CallerKeyID, r.CallerKeyName, r.CallerIssuerID = "", "", ""
		// its account and key name are labels: a key's spend is counted
		// by its id, which a reported row never carries
		r.ProviderKeyID = ""
		b, err := json.Marshal(r)
		if err != nil {
			return nil, err
		}
		buf = append(append(buf, b...), '\n')
		batch[r.RequestID] = true
		took[i] = true
	}
	if len(buf) == 0 {
		return took, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	before, _ := statLogHandle(f)
	if _, err := f.Write(buf); err != nil {
		// what part of it reached the file is read back by the next scan
		return nil, err
	}
	after, _ := statLogHandle(f)
	noteLogAppend(path, before, after)
	// the lines are the log's now: the next scan starts after them
	for rid := range batch {
		reported.rids[rid] = true
	}
	if m := &reported.mark; after != nil && m.info != nil && sameLogFile(m.info, after) && before != nil && m.off == m.base+before.Size() {
		m.info, m.off = after, m.base+after.Size()
		m.line = buf[bytes.LastIndexByte(buf[:len(buf)-1], '\n')+1:]
		m.at(&logStream{key: m.parts, base: m.base, info: after})
	}
	return took, nil
}
