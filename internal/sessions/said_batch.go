package sessions

import (
	"context"
	"strings"
	"time"
)

// What is read of the sessions goes into the search's index several
// sessions at a time. A commit has FTS5 write what it holds as a segment
// of its own, merge it with those before it and wait for the disk, and
// with one a session that was two fifths of the CPU the first index took.

const (
	// saidBatchBytes is how many bytes of words are held before they are
	// written
	saidBatchBytes = 4 << 20
	// saidBatchTime is how long they are held at most, so that a search
	// made while the index is being filled finds what was just read
	saidBatchTime = 2 * time.Second
)

// saidWritten is what the index is given of one session.
type saidWritten struct {
	key, path, sig string
	upto           int64
	drop           bool       // what the index holds of it, another magpie's too, goes first
	chunks         []saidRead // its words, saidChunk of them in one
}

// saidSpan are the lines of a session's file from the byte lo to the one
// before hi; of no length for a session read whole (saidGrows).
type saidSpan struct{ lo, hi int64 }

// saidRead are the words of a row of the index, a space after each, and the
// lines they were read from.
type saidRead struct {
	words string
	at    saidSpan
}

// saidBatch are the sessions read and not written yet.
type saidBatch struct {
	db    saidConn
	wrote func(n int) // told how many sessions a write put in the index

	held  []saidWritten
	bytes int
	since time.Time // when the first of them was read
}

func (b *saidBatch) add(w saidWritten) {
	if len(b.held) == 0 {
		b.since = time.Now()
	}
	b.held = append(b.held, w)
	for _, c := range w.chunks {
		b.bytes += len(c.words)
	}
	if b.bytes >= saidBatchBytes || time.Since(b.since) >= saidBatchTime {
		b.flush()
	}
}

// flush writes what is held. A write that fails is made again a session
// at a time, so that one the database won't take keeps no other out.
func (b *saidBatch) flush() {
	if len(b.held) == 0 {
		return
	}
	n := len(b.held)
	if saidWrite(b.db, b.held) != nil {
		n = 0
		for i := range b.held {
			if len(b.held) > 1 && saidWrite(b.db, b.held[i:i+1]) == nil {
				n++
			}
		}
	}
	clear(b.held)
	b.held, b.bytes = b.held[:0], 0
	if n > 0 {
		b.wrote(n)
	}
}

// saidWrite puts what was read of the sessions into the index, all of it
// or none.
func saidWrite(db saidConn, all []saidWritten) error {
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	insChunk, err := tx.Prepare(`INSERT INTO chunks(key, lo, hi) VALUES(?, ?, ?)`)
	if err != nil {
		return err
	}
	defer insChunk.Close()
	insSaid, err := tx.Prepare(`INSERT INTO said(rowid, t) VALUES(?, ?)`)
	if err != nil {
		return err
	}
	defer insSaid.Close()
	insFile, err := tx.Prepare(`INSERT INTO files(key, path, sig, upto) VALUES(?, ?, ?, ?) ON CONFLICT(key) DO UPDATE SET path = excluded.path, sig = excluded.sig, upto = excluded.upto`)
	if err != nil {
		return err
	}
	defer insFile.Close()
	for i := range all {
		w := &all[i]
		if w.drop {
			if err := saidDropIn(tx, w.key); err != nil {
				return err
			}
		}
		for _, c := range w.chunks {
			r, err := insChunk.Exec(w.key, c.at.lo, c.at.hi)
			if err != nil {
				return err
			}
			id, err := r.LastInsertId()
			if err != nil {
				return err
			}
			if _, err := insSaid.Exec(id, c.words); err != nil {
				return err
			}
		}
		if _, err := insFile.Exec(w.key, w.path, w.sig, w.upto); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// saidWordSet are the words of a session read into the index, each once
// in a chunk. It is used again for the next session.
type saidWordSet struct {
	words  map[string]struct{}
	bytes  int // of the words, a space after each
	chunks []saidRead
	line   saidSpan // the one being read, its lineAt
	at     saidSpan // the lines the words gathered were read from
}

func (s *saidWordSet) lineAt(start, end int64) { s.line = saidSpan{start, end} }

func (s *saidWordSet) put(word []byte, _ saidKind) {
	if _, ok := s.words[string(word)]; ok {
		return
	}
	if s.words == nil {
		s.words = map[string]struct{}{}
	}
	s.words[string(word)] = struct{}{}
	s.bytes += len(word) + 1
}

// cut ends the chunk being gathered.
func (s *saidWordSet) cut() {
	if len(s.words) == 0 {
		return
	}
	var b strings.Builder
	b.Grow(s.bytes)
	for w := range s.words {
		b.WriteString(w)
		b.WriteByte(' ')
	}
	s.chunks = append(s.chunks, saidRead{b.String(), s.at})
	clear(s.words)
	s.bytes = 0
}

// take gives the chunks gathered and starts again.
func (s *saidWordSet) take() []saidRead {
	s.cut()
	out := s.chunks
	s.chunks, s.line = nil, saidSpan{}
	return out
}

// text gathers the words of a part.
func (s *saidWordSet) text(p Part) {
	if !indexed(p) {
		return
	}
	// a search reads all the lines of a row that has its words; a part's are
	// all in one row
	if s.line.lo > s.at.lo && s.line.hi-s.at.lo > saidRowBytes {
		s.cut()
	}
	if len(s.words) == 0 {
		s.at.lo = s.line.lo
	}
	s.at.hi = s.line.hi
	saidWords(p.Text, s.put)
	// and with its URL escapes undone: %2Fapi.example.com is
	// "2fapi" as written, and api.example.com found it not
	saidUnescaped(p.Text, func(plain string) { saidWords(plain, s.put) })
	if len(s.words) >= saidChunk {
		s.cut()
	}
}

// saidUnescaped hands each what lies between two spaces of text and has a
// URL escape, with it undone (urlUnescaped). A space ends a word, so with the
// words of text as written these are all that undoing the whole of it would
// say; a long answer with one link in it was copied and read again for it.
func saidUnescaped(text string, each func(plain string)) {
	const spaces = " \t\r\n"
	for {
		at := strings.IndexByte(text, '%')
		if at < 0 {
			return
		}
		lo, hi := strings.LastIndexAny(text[:at], spaces)+1, len(text)
		if n := strings.IndexAny(text[at:], spaces); n >= 0 {
			hi = at + n
		}
		if plain, escaped := urlUnescaped(text[lo:hi]); escaped {
			each(plain)
		}
		text = text[hi:]
	}
}
