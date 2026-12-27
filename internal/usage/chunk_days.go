package usage

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/sessions"
)

// The days a chunk's rows lie on, each with a digest of its rows, so a page
// can tell which days changed (page_days.go) without opening the history. A
// session file's are kept on disk by its serial, as its whole digest is in
// heat-digests.bin; the gateway's few blocks are read each time.

// dayZone tells the days of a zone apart. A day is named by dayNumber and
// is the instants from its midnight to the next one's.
type dayZone struct {
	loc    *time.Location
	day    int32
	lo, hi time.Time // of day, the last one asked for
}

// start is the midnight day begins at.
func (z *dayZone) start(day int32) time.Time {
	return time.Date(1970, 1, 1+int(day), 0, 0, 0, 0, z.loc)
}

// of is the day t is on.
func (z *dayZone) of(t time.Time) int32 {
	if !z.hi.IsZero() && !t.Before(z.lo) && t.Before(z.hi) {
		return z.day
	}
	day := dayNumber(t.In(z.loc))
	lo, hi := z.start(day), z.start(day+1)
	// a midnight the clocks skip lies in the day before or after it
	for t.Before(lo) {
		day--
		lo, hi = z.start(day), lo
	}
	for !t.Before(hi) {
		day++
		lo, hi = hi, z.start(day+1)
	}
	z.day, z.lo, z.hi = day, lo, hi
	return day
}

// name is the zone by where its days begin, 2020 to 2039: time.Local keeps
// its name when the computer moves to another zone.
func (z *dayZone) name() string {
	h := sha256.New()
	var b [8]byte
	last := dayNumber(time.Date(2040, 1, 1, 0, 0, 0, 0, time.UTC))
	for day := dayNumber(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)); day < last; day++ {
		binary.LittleEndian.PutUint64(b[:], uint64(z.start(day).Unix()))
		h.Write(b[:])
	}
	return fmt.Sprintf("%x", h.Sum(nil)[:8])
}

// chunkDay is a chunk's rows on one day by their digest.
type chunkDay struct {
	day int32
	sum [sha256.Size]byte
}

// chunkDays is the days of the chunks a page is of.
type chunkDays struct {
	zone  *dayZone
	kept  chunkDaysFile
	made  map[uint64][]chunkDay // of session files, not in kept
	asked map[uint64]struct{}
	sums  string // the file of the rows' digests, once one is asked for
}

// of is c's days, in order.
func (d *chunkDays) of(c *rowChunk, rows *chunkRows) []chunkDay {
	source := c.Source.Path != "" && c.serial != 0
	if !source {
		read := c
		if c.raw != nil {
			read = c.raw // as logged: the price is in the page's key
		}
		return d.read(read, rows, nil, func(io.Writer) {})
	}
	d.asked[c.serial] = struct{}{}
	days, ok := d.kept.get(c.serial)
	if !ok {
		days, ok = d.made[c.serial]
	}
	whole := func() [sha256.Size]byte {
		if d.sums == "" {
			d.sums = sourceDigestsPath()
		}
		return sourceDigest(c, rows, d.sums)
	}
	if !ok {
		days = d.read(c, rows, whole, func(w io.Writer) {
			io.WriteString(w, c.Source.Agent+"\x00"+c.Source.Key+"\x00")
		})
		d.made[c.serial] = days
	} else if len(days) == 1 {
		// the file keeps the day alone: the digest is heat-digests.bin's
		days[0].sum = whole()
	}
	return days
}

// read opens c for its days. whole, when given, is the digest of all its
// rows, what a chunk of one day has: name begins each digest as it does
// whole's, so a day's stays when the session goes on for another.
func (d *chunkDays) read(c *rowChunk, rows *chunkRows, whole func() [sha256.Size]byte, name func(io.Writer)) []chunkDay {
	var days []chunkDay
	openedIn(rows, c, func(open *rowChunk) {
		at := make([]int32, len(open.Rows))
		var first time.Time
		for i := range open.Rows {
			t := open.Rows[i].Time()
			at[i] = d.zone.of(t)
			if first.IsZero() || t.Before(first) {
				first = t
			}
		}
		if whole != nil {
			// what coldSpans asks next: the chunk isn't opened for it again
			firsts.Lock()
			if firsts.by != nil {
				firsts.by[c.serial] = chunkFirst{at: first, turn: firsts.turn}
			}
			firsts.Unlock()
		}
		each := slices.Clone(at)
		slices.Sort(each)
		each = slices.Compact(each)
		if len(each) == 1 && whole != nil {
			days = []chunkDay{{day: each[0]}} // summed below: whole opens it too
			return
		}
		part := *open
		var own []packedRow
		for _, day := range each {
			from := slices.Index(at, day)
			to := from + 1
			for to < len(at) && at[to] == day {
				to++
			}
			part.Rows = open.Rows[from:to]
			if slices.Contains(at[to:], day) { // not in the order of time
				own = own[:0]
				for i := from; i < len(at); i++ {
					if at[i] == day {
						own = append(own, open.Rows[i])
					}
				}
				part.Rows = own
			}
			h := sha256.New()
			name(h)
			hashRows(h, &part)
			of := chunkDay{day: day}
			copy(of.sum[:], h.Sum(nil))
			days = append(days, of)
		}
	})
	if len(days) == 1 && whole != nil {
		days[0].sum = whole()
	}
	return days
}

const (
	chunkDaysMagic = "magpie-chunk-days-1\n"
	// chunkDaysKept is about how many files' days are kept that no page now
	// is of, beside those one is.
	chunkDaysKept = 1 << 15
)

func chunkDaysPath() string {
	return appdir.Join(filepath.Dir(sessions.CachePath()), "chunk-days.bin")
}

// chunkDaysFile is chunk-days.bin as read, with where each serial's record
// is: serial, how many days, then the day (one) or each day and its digest.
type chunkDaysFile struct {
	b  []byte
	at map[uint64]uint32
}

const chunkDaySize = 4 + sha256.Size

// recordSize is a record's bytes past its serial and count.
func recordSize(days int) int {
	if days == 1 {
		return 4
	}
	return days * chunkDaySize
}

func (f *chunkDaysFile) record(serial uint64) []byte {
	at, ok := f.at[serial]
	if !ok {
		return nil
	}
	n := int(binary.LittleEndian.Uint32(f.b[at+8:]))
	return f.b[at : int(at)+12+recordSize(n)]
}

func (f *chunkDaysFile) get(serial uint64) ([]chunkDay, bool) {
	b := f.record(serial)
	if b == nil {
		return nil, false
	}
	days := make([]chunkDay, binary.LittleEndian.Uint32(b[8:]))
	b = b[12:]
	for i := range days {
		days[i].day = int32(binary.LittleEndian.Uint32(b))
		b = b[4:]
		if len(days) > 1 {
			b = b[copy(days[i].sum[:], b):]
		}
	}
	return days, true
}

func appendChunkDays(b []byte, serial uint64, days []chunkDay) []byte {
	b = binary.LittleEndian.AppendUint64(b, serial)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(days)))
	for i := range days {
		b = binary.LittleEndian.AppendUint32(b, uint32(days[i].day))
		if len(days) > 1 {
			b = append(b, days[i].sum[:]...)
		}
	}
	return b
}

func chunkDaysHead(zone string) string {
	return chunkDaysMagic + requestDiskBinary() + "\n" + zone + "\n"
}

// chunkDaysRead is the file as zone's days, empty when it is another
// zone's or build's, or damaged.
func chunkDaysRead(zone string) chunkDaysFile {
	b, err := os.ReadFile(chunkDaysPath())
	head := chunkDaysHead(zone)
	if err != nil || len(b) < len(head)+4 || string(b[:len(head)]) != head {
		return chunkDaysFile{}
	}
	end := len(b) - 4
	if crc32.ChecksumIEEE(b[:end]) != binary.LittleEndian.Uint32(b[end:]) {
		return chunkDaysFile{}
	}
	f := chunkDaysFile{b: b[:end], at: map[uint64]uint32{}}
	for at := len(head); at < end; {
		if end-at < 12 {
			return chunkDaysFile{}
		}
		n := binary.LittleEndian.Uint32(b[at+8:])
		if uint64(n)*chunkDaySize > uint64(end) || end-at-12 < recordSize(int(n)) {
			return chunkDaysFile{}
		}
		f.at[binary.LittleEndian.Uint64(b[at:])] = uint32(at)
		at += 12 + recordSize(int(n))
	}
	return f
}

// save writes the days made since the file was read, before those it has:
// all of the pages' files, and of others as many as chunkDaysKept.
func (d *chunkDays) save(zone string) {
	if len(d.made) == 0 {
		return
	}
	b := []byte(chunkDaysHead(zone))
	for serial, days := range d.made {
		b = appendChunkDays(b, serial, days)
	}
	others := 0
	for serial := range d.kept.at {
		if _, ok := d.asked[serial]; !ok {
			if others++; others > chunkDaysKept {
				continue
			}
		}
		b = append(b, d.kept.record(serial)...)
	}
	b = binary.LittleEndian.AppendUint32(b, crc32.ChecksumIEEE(b))
	writeFileRenamed(chunkDaysPath(), b)
}

// daySum is what the rows of a day are, whatever order their chunks come
// in: the sum of a digest of each chunk's.
type daySum [4]uint64

func (s *daySum) add(sum [sha256.Size]byte) {
	for i := range s {
		s[i] += binary.LittleEndian.Uint64(sum[8*i:])
	}
}

// name is 32 hex digits.
func (s *daySum) name() string {
	var b [sha256.Size]byte
	for i := range s {
		binary.LittleEndian.PutUint64(b[8*i:], s[i])
	}
	sum := sha256.Sum256(b[:])
	return fmt.Sprintf("%x", sum[:16])
}

// daySpan is the days a chunk's rows are from and to, both within.
type daySpan struct{ from, to int32 }

// dayNames is each day's rows by name, a day without any left out, and the
// days each chunk is of. A chunk's part in a day is its rows then, where it
// is from, and who the Codex threads it names are (codexIdentityRow).
func dayNames(d *chunkDays, sets [3][]*rowChunk, identities map[string]sessions.CodexIdentity) (map[int32]string, map[*rowChunk]daySpan) {
	sums := map[int32]*daySum{}
	spans := map[*rowChunk]daySpan{}
	rows := lentRows()
	defer rows.release()
	defer holdGiants()()
	h := sha256.New()
	for k, set := range sets {
		for _, c := range set {
			if c.Latest.IsZero() {
				continue // no row a pairing by days has (chunkFirsts)
			}
			days := d.of(c, &rows)
			if len(days) == 0 {
				continue
			}
			spans[c] = daySpan{from: days[0].day, to: days[len(days)-1].day}
			h.Reset()
			fmt.Fprintf(h, "%d\x00%s\x00%s\x00", k, c.Computer, c.Source.Path)
			hashActors(h, c.codexActors.names, identities)
			var whose [sha256.Size]byte
			h.Sum(whose[:0])
			for i := range days {
				if sums[days[i].day] == nil {
					sums[days[i].day] = new(daySum)
				}
				sums[days[i].day].add(sha256.Sum256(append(whose[:sha256.Size:sha256.Size], days[i].sum[:]...)))
			}
		}
	}
	names := make(map[int32]string, len(sums))
	for day, sum := range sums {
		names[day] = sum.name()
	}
	return names, spans
}

// hashActors writes who each of a chunk's Codex threads is, and whose.
func hashActors(h hash.Hash, actors []string, identities map[string]sessions.CodexIdentity) {
	for _, actor := range actors {
		if actor == "" {
			continue
		}
		id := identities[actor]
		parent := identities[id.ParentSession]
		fmt.Fprintf(h, "%q %q %q %q %q %q %q\x00", actor, id.ID, id.Role, id.ParentSession, id.RootSession, parent.ID, parent.Role)
	}
}
