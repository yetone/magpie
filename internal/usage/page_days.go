package usage

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// A page's settled counts, kept a day at a time. The page of a week or of 30
// days begins a day later each day, so the whole one kept for yesterday
// (page-v1.json) says nothing of today's, and a session taken up again after
// days changes what the whole one was counted from. Its days hardly change:
// each is kept with what the rows of it and of the days around it were, and
// a page counts only the days it has none of, or another of.

// pageDaysMagic names how a file of days is written.
const pageDaysMagic = "magpie-page-days-1"

const (
	// daysNear is how many days before and after a day its rows can be
	// paired with: heatReach, and one for the clocks' changes.
	daysNear = 3
	// dayFilesKept is how many files of days are kept: one a filter, and
	// Codex's effort's.
	dayFilesKept = 8
	// dayUnknown stands for a day the page it was counted for had no rows
	// of to see, dayEmpty for one with none.
	dayUnknown, dayEmpty = "-", "0"
)

// dayLine is one day as a file keeps it: what its rows and those around it
// were, and what they count to.
type dayLine struct {
	near [2*daysNear + 1]string
	body []byte
}

// dayFile is a file of days, and whether it says other than the disk's.
type dayFile struct {
	key   string
	days  map[int32]*dayLine
	dirty bool
}

func dayFileDir() string {
	return filepath.Join(filepath.Dir(sessions.CachePath()), "page-days")
}

func dayFilePath(key string) string { return filepath.Join(dayFileDir(), key[:16]+".txt") }

// dayFileRead is the file key names, empty when there is none or it is
// damaged.
func dayFileRead(key string) *dayFile {
	f := &dayFile{key: key, days: map[int32]*dayLine{}}
	b, err := os.ReadFile(dayFilePath(key))
	if err != nil {
		return f
	}
	head, rest, ok := bytes.Cut(b, []byte("\n"))
	if !ok || string(head) != dayFileHead(key, rest) {
		return f
	}
	for line := range bytes.Lines(rest) {
		var day int32
		at, body, _ := bytes.Cut(bytes.TrimSuffix(line, []byte("\n")), []byte("\t"))
		names, body, ok := bytes.Cut(body, []byte("\t"))
		near := strings.Fields(string(names))
		if _, err := fmt.Sscanf(string(at), "%d", &day); err != nil || !ok || len(near) != 2*daysNear+1 {
			continue
		}
		f.days[day] = &dayLine{near: [2*daysNear + 1]string(near), body: body}
	}
	return f
}

func dayFileHead(key string, rest []byte) string {
	return fmt.Sprintf("%s %s %08x", pageDaysMagic, key, crc32.ChecksumIEEE(rest))
}

// save writes f when it says something new, and drops the files past the
// dayFilesKept written last.
func (f *dayFile) save() {
	if !f.dirty {
		return
	}
	var b bytes.Buffer
	for _, day := range slices.Sorted(maps.Keys(f.days)) {
		line := f.days[day]
		fmt.Fprintf(&b, "%d\t%s\t", day, strings.Join(line.near[:], " "))
		b.Write(line.body)
		b.WriteByte('\n')
	}
	if err := os.MkdirAll(dayFileDir(), 0o700); err != nil {
		return
	}
	if !writeFileRenamed(dayFilePath(f.key), append([]byte(dayFileHead(f.key, b.Bytes())+"\n"), b.Bytes()...)) {
		return
	}
	f.dirty = false
	type written struct {
		path string
		at   time.Time
	}
	var all []written
	paths, _ := filepath.Glob(filepath.Join(dayFileDir(), "????????????????.txt"))
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil {
			all = append(all, written{p, st.ModTime()})
		}
	}
	slices.SortFunc(all, func(a, b written) int { return b.at.Compare(a.at) })
	for i := dayFilesKept; i < len(all); i++ {
		if all[i].path != dayFilePath(f.key) {
			_ = os.Remove(all[i].path)
		}
	}
}

// dayView is the days a page is of and what each one's rows are.
type dayView struct {
	from, to int32 // [from, to); from is the page's first, whatever it has
	all      bool  // the page has every day there is before to
	names    map[int32]string
}

// near is what the rows of day and of those around it are, as the page sees
// them.
func (v *dayView) near(day int32) (near [2*daysNear + 1]string) {
	for i := range near {
		d := day - daysNear + int32(i)
		switch name, ok := v.names[d]; {
		case d >= v.to || d < v.from && !v.all:
			near[i] = dayUnknown
		case ok:
			near[i] = name
		default:
			near[i] = dayEmpty
		}
	}
	return near
}

// holds reports whether what line counted is still so. A day after it that
// no page had then is taken as it is now, as pageAdvance takes it, and is
// told apart from then on; one before it, which the day may have been paired
// with, isn't.
func (v *dayView) holds(f *dayFile, day int32, line *dayLine) bool {
	near := v.near(day)
	kept := line.near
	for i := range near {
		switch {
		case near[i] == kept[i] || near[i] == dayUnknown:
		case kept[i] == dayUnknown && i > daysNear:
			kept[i] = near[i]
		default:
			return false
		}
	}
	if kept != line.near {
		line.near, f.dirty = kept, true
	}
	return true
}

// missing is the days of v that f has none of, or another of.
func (v *dayView) missing(f *dayFile, days []int32) []int32 {
	var out []int32
	for _, day := range days {
		if line := f.days[day]; line == nil || !v.holds(f, day, line) {
			out = append(out, day)
		}
	}
	return out
}

// dayCounts is what days count to: the page's cells, Codex's effort, or
// both.
type dayCounts struct {
	cells  *dayFile // nil: not asked for
	effort *dayFile
	pass   *cellPass
}

// dayCounting, when set (tests), is told each run of days counted.
var dayCounting func(from, to int32)

// count counts days, in order, and writes them into their files. It reports
// false when they can't be counted a few at a time.
func (n *dayCounts) count(v *dayView, zone *dayZone, days []int32, sets [3][]*rowChunk, spans map[*rowChunk]daySpan, identities map[string]sessions.CodexIdentity) bool {
	for len(days) > 0 {
		run := 1
		for run < len(days) && days[run] == days[run-1]+1 {
			run++
		}
		from, to := days[0], days[run-1]+1
		if dayCounting != nil {
			dayCounting(from, to)
		}
		var near [3][]*rowChunk
		for k, set := range sets {
			for _, c := range set {
				if s, ok := spans[c]; ok && s.to >= from-daysNear && s.from < to+daysNear {
					near[k] = append(near[k], c)
				}
			}
		}
		if !coldSpans(zone.start(from), zone.start(to), near, func(lo, hi time.Time, span [3][]*rowChunk) {
			ps := pairRowsIn(lo, hi, span[0], span[1], span[2], identities)
			if n.cells != nil {
				for day, part := range ps.cellsByDay(n.pass, zone, lo, hi) {
					n.cells.put(v, day, pageDiskOf("", time.Time{}, time.Time{}, part))
				}
			}
			if n.effort != nil {
				sums := map[int32]effortSums{}
				ps.visitActors(func(row *Row) {
					day := zone.of(row.Time)
					if sums[day] == nil {
						sums[day] = effortSums{}
					}
					sums[day].add(row)
				})
				for day, sum := range sums {
					n.effort.put(v, day, sum.values())
				}
			}
		}) {
			return false
		}
		// a day none of whose calls says an effort is counted too
		if n.effort != nil {
			for _, day := range days[:run] {
				if line := n.effort.days[day]; line == nil || line.near != v.near(day) {
					n.effort.put(v, day, map[string][]sessions.ModelEffort{})
				}
			}
		}
		days = days[run:]
	}
	return true
}

func (f *dayFile) put(v *dayView, day int32, counted any) {
	b, err := json.Marshal(counted)
	if err != nil {
		b = nil // read as damaged: counted again
	}
	f.days[day] = &dayLine{near: v.near(day), body: b}
	f.dirty = true
}

// cellsByDay is cellsBefore for the days of [from, to), each on its own.
func (ps *pairedRows) cellsByDay(pass *cellPass, zone *dayZone, from, to time.Time) map[int32]*chunkPart {
	rows := lentRows() // part keeps unique's handles
	defer rows.release()
	sums := map[int32]*cellSum{}
	var r Row
	var days []int32
	for _, c := range ps.all {
		days = days[:0]
		openedIn(&rows, c, func(open *rowChunk) {
			for i := range open.Rows {
				if t := open.Rows[i].Time(); !t.Before(from) && t.Before(to) {
					if day := zone.of(t); !slices.Contains(days, day) {
						days = append(days, day)
					}
				}
			}
		})
		for _, day := range days {
			one := *ps
			one.since, one.until = zone.start(day), zone.start(day+1)
			if sums[day] == nil {
				sums[day] = &cellSum{}
			}
			sums[day].add(pass.part(&one, &rows, c, &r))
		}
	}
	out := make(map[int32]*chunkPart, len(sums))
	for day, sum := range sums {
		out[day] = sum.done()
	}
	return out
}

// page is the days' cells together.
func (f *dayFile) page(days []int32) (*chunkPart, bool) {
	parts := make([]*chunkPart, len(days))
	for i, day := range days {
		var e pageDiskEntry
		if line := f.days[day]; line == nil || json.Unmarshal(line.body, &e) != nil {
			return nil, false
		}
		parts[i] = pageDiskPart(e)
	}
	if len(parts) == 0 {
		return &chunkPart{}, true
	}
	// neighbours first: each cell is copied once a round, not once a day
	for len(parts) > 1 {
		half := parts[:0]
		for i := 0; i < len(parts); i += 2 {
			if i+1 < len(parts) {
				half = append(half, addCells(parts[i], parts[i+1]))
			} else {
				half = append(half, parts[i])
			}
		}
		parts = half
	}
	return parts[0], true
}

// efforts is the days' effort together.
func (f *dayFile) efforts(days []int32) (map[string][]sessions.ModelEffort, bool) {
	all := effortSums{}
	for _, day := range days {
		var sums map[string][]sessions.ModelEffort
		if line := f.days[day]; line == nil || json.Unmarshal(line.body, &sums) != nil {
			return nil, false
		}
		internEffortNames(sums)
		for actor, list := range sums {
			for _, v := range list {
				all.addValue(actor, v)
			}
		}
	}
	return all.values(), true
}

// dayFileKey names a file of days: all a day's counts are made by but its
// rows, which near has.
func dayFileKey(what string, d heatDiskRef, zone string, f Filter, names bool) string {
	in := ""
	if f.Zone != nil {
		in = f.Zone.String()
		f.Zone = nil
	}
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%#v\x00%s\x00%t",
		pageDaysMagic, what, sessions.CallCacheVersion(), settledCountVersion, d.root, d.meta, zone, f, in, names)))
}

// byDays is what sets' rows before cut count to, from the days kept and
// those counted now: the page's cells (pass) and Codex's effort, whichever
// is asked for. It reports false when they can't be had so.
func byDays(d heatDiskRef, cut, since time.Time, f Filter, pass *cellPass, effort bool, identities map[string]sessions.CodexIdentity, sets [3][]*rowChunk) (*chunkPart, map[string][]sessions.ModelEffort, bool) {
	zone := &dayZone{loc: cut.Location()}
	v := &dayView{to: zone.of(cut), all: since.IsZero()}
	if !v.all {
		v.from = zone.of(since)
	}
	if d.root == "" || coldSpan <= 0 || pass != nil && pass.hours ||
		!zone.start(v.to).Equal(cut) || !v.all && !zone.start(v.from).Equal(since) {
		return nil, nil, false
	}
	name := zone.name()
	kept := &chunkDays{zone: zone, kept: chunkDaysRead(name), made: map[uint64][]chunkDay{}, asked: map[uint64]struct{}{}}
	var spans map[*rowChunk]daySpan
	v.names, spans = dayNames(kept, sets, identities)
	kept.save(name)
	kept.kept = chunkDaysFile{} // let go before anything is counted

	var days []int32
	for day := range v.names {
		if day < v.to && (v.all || day >= v.from) {
			days = append(days, day)
		}
	}
	slices.Sort(days)
	n := &dayCounts{pass: pass}
	var missing []int32
	if pass != nil {
		n.cells = dayFileRead(dayFileKey("cells", d, name, f, pass.names))
		missing = append(missing, v.missing(n.cells, days)...)
	}
	if effort {
		n.effort = dayFileRead(dayFileKey("effort", d, name, Filter{}, true))
		missing = append(missing, v.missing(n.effort, days)...)
	}
	slices.Sort(missing)
	if !n.count(v, zone, slices.Compact(missing), sets, spans, identities) {
		return nil, nil, false
	}
	var cells *chunkPart
	var sums map[string][]sessions.ModelEffort
	ok := true
	if pass != nil {
		saveAsks() // the asks its rows were made of first (catalogBase)
		n.cells.save()
		cells, ok = n.cells.page(days)
	}
	if effort {
		n.effort.save()
		if ok {
			sums, ok = n.effort.efforts(days)
		}
	}
	return cells, sums, ok
}

// pageDays is pageCold from the days kept: it counts those that are new or
// changed only.
func pageDays(d heatDiskRef, cut, since time.Time, f Filter, pass *cellPass, identities map[string]sessions.CodexIdentity, sets [3][]*rowChunk, key, effortKey string) (*chunkPart, bool) {
	effort := effortKey != "" && !effortDiskHas(effortKey)
	cells, sums, ok := byDays(d, cut, since, f, pass, effort, identities, sets)
	if !ok {
		return nil, false
	}
	_ = pageDiskWrite(key, cut, since, cells)
	if effort {
		_ = effortDiskWrite(effortKey, cut, since, sums)
	}
	return cells, true
}

// effortDays is effortCold so.
func effortDays(d heatDiskRef, cut, since, until time.Time, identities map[string]sessions.CodexIdentity, sets [3][]*rowChunk, key string, pass *cellPass, settledKey string) (map[string][]sessions.ModelEffort, bool) {
	pageKey := pageKeyOf(until, pass, settledKey)
	if _, found := pageDiskFind(pageKey); found || pass.hours {
		pass = nil
	}
	cells, sums, ok := byDays(d, cut, since, Filter{}, pass, true, identities, sets)
	if !ok {
		return nil, false
	}
	_ = effortDiskWrite(key, cut, since, sums)
	if pass != nil {
		_ = pageDiskWrite(pageKey, cut, since, cells)
	}
	return sums, true
}
