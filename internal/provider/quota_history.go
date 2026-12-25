package provider

// What was left of each window over time (#651): each reading of an
// account's windows that magpie makes anyway (the subscriptions', a minute
// apart at most while something asks; the plans' bought with a key) is kept
// as a point — when it was read, the percent left, when the window started
// and when it starts again — so the Usage page can draw the cycle's curve
// against an even burn, and the tray its current cycle's line.
//
// Kept in quota-history.json, by provider and account name, and by window:
// the figures only — no token, no prompt, nothing else of the vendor's. A
// reading kept from before (AsOf) or failed isn't a new one; a window with no
// limit, or one told as its text alone, has nothing to draw — aside is for
// routing. Points come at least
// quotaHistGap apart within a cycle (a nearer one moves the last instead),
// and a run of the same figure is its first and last point only. A cycle
// ends where the window starts again: its reset passed, or moved further
// than the time between two readings (a rolling window's moves with it).
// A fixed deadline's refill also starts a cycle, even if the reset stays.
// A reading the next one takes back (a blip: 75% → 100% → 75% left with
// the reset unchanged, or a reset untold once between two that tell the
// same) starts none: it is left out as it is read, and from a history
// kept before, so a break it made heals for every user.
// Points older than quotaHistKept go, and a window keeps quotaHistMax.
//
// Other computers' points come in through the usage sync (davsync), merged
// by MergeQuotaHistory: the union of both, sorted, a point within
// quotaHistSame of the next one dropped for it.

import (
	"encoding/json"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/lazyre"
)

const (
	quotaHistKept = 45 * 24 * time.Hour
	quotaHistMax  = 6000
	quotaHistGap  = 5 * time.Minute
	quotaHistSame = 30 * time.Second
	// a reset moved this much past the time between two readings is a
	// window started again, not a reset read a little differently
	quotaHistSlack = 5 * time.Minute
)

// QuotaPoint is one reading of a window: at At, Left percent was left;
// the window began at Start and starts again at ResetsAt, when told.
// Limit is the window's whole in its unit, kept for a window with no
// reset that tells one: a pool of credits topped up by grants (Raccoon's
// Daily pool, a Meoo account's daily login) changes its whole as it
// goes, so a percent of one reading isn't one of the next, and what is
// left in credits (Left of Limit) is what carries across a grant.
type QuotaPoint struct {
	At       time.Time  `json:"at"`
	Left     float64    `json:"left"`
	Start    *time.Time `json:"start,omitempty"`
	ResetsAt *time.Time `json:"resetsAt,omitempty"`
	Limit    float64    `json:"limit,omitempty"`
}

// StartsCycleAfter uses the same observed reset boundaries that history
// sampling preserves, including refills with an unchanged deadline.
func (p QuotaPoint) StartsCycleAfter(previous QuotaPoint) bool { return newCycle(previous, p) }

// QuotaLine is one window's points, oldest first.
type QuotaLine struct {
	Name   string       `json:"name"`
	Points []QuotaPoint `json:"points"`
}

// QuotaHistory is one account's windows over time. User is lowercased.
type QuotaHistory struct {
	Provider string      `json:"provider"`
	User     string      `json:"user"`
	Lines    []QuotaLine `json:"lines"`
	// Misses are the account's stretches with no new reading and why
	// (quota_misses.go): given by WithQuotaMisses, for the Usage page.
	Misses []QuotaMiss `json:"misses,omitempty"`
}

// quotaHist is the file: account ("provider|user") → window → points.
type quotaHist map[string]map[string][]QuotaPoint

var quotaHistMu sync.Mutex

// lastNoted is each account's newest noted reading's time, kept per history
// file and in memory only: a batch whose readings are all older notes
// nothing new for that file (#1358).
var (
	lastNoted     = map[string]time.Time{}
	lastNotedPath string
)

func quotaHistPath() string { return filepath.Join(filepath.Dir(Path()), "quota-history.json") }

func parseQuotaHist(b []byte) (quotaHist, error) {
	h := quotaHist{}
	if err := json.Unmarshal(b, &h); err != nil || h == nil {
		return quotaHist{}, nil
	}
	h.monthStarts()
	h.withoutBlips()
	h.shareTimes()
	return h, nil
}

// shareTimes has the points of a window that tell the same start or reset
// tell it with one time, and those times side by side. The file gives each
// point two of its own, 24 bytes apiece kept for as long as magpie runs,
// and most of a cycle's say the same.
func (h quotaHist) shareTimes() {
	var room keptTimes
	for _, ws := range h {
		for _, pts := range ws {
			var start, resets *time.Time
			for i := range pts {
				start = room.keep(pts[i].Start, start)
				resets = room.keep(pts[i].ResetsAt, resets)
				pts[i].Start, pts[i].ResetsAt = start, resets
			}
		}
	}
}

// keptTimes is times kept in blocks.
type keptTimes struct{ room []time.Time }

// keep is t, as last when that is the same time told the same way.
func (k *keptTimes) keep(t, last *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	if last != nil && *t == *last {
		return last
	}
	if len(k.room) == cap(k.room) {
		k.room = make([]time.Time, 0, min(max(2*cap(k.room), 16), 256))
	}
	k.room = append(k.room, *t)
	return &k.room[len(k.room)-1]
}

// withoutBlips leaves out each window's blips, kept before addPoint left
// them out as they came.
func (h quotaHist) withoutBlips() {
	for _, ws := range h {
		for name, pts := range ws {
			ws[name] = withoutBlips(pts)
		}
	}
}

// monthStarts sets each kept month's start a month before its reset, as
// pointOf keeps it now. pointOf kept it 30 days before, so a cycle that
// reset on January 1 began on December 2, and the Usage page's curve and
// pace dropped December 1 (skytechfyh, plugins#1845: Kiro's credits "run
// out December 15" from a morning's use, a month at 4.5% in two days).
func (h quotaHist) monthStarts() {
	for _, ws := range h {
		for _, pts := range ws {
			for i, p := range pts {
				if p.Start != nil && p.ResetsAt != nil && p.ResetsAt.Sub(*p.Start) == 30*24*time.Hour {
					s := p.ResetsAt.AddDate(0, -1, 0)
					pts[i].Start = &s
				}
			}
		}
	}
}

// readQuotaHist is the history file's read; tests count the reads.
var readQuotaHist = func() quotaHist {
	if b, err := os.ReadFile(quotaHistPath()); err == nil {
		h, _ := parseQuotaHist(b)
		return h
	}
	return quotaHist{}
}

func writeQuotaHist(h quotaHist) {
	b, err := marshalQuotaHist(h)
	if err != nil {
		return
	}
	path := quotaHistPath()
	// parseQuotaHist reads a file that doesn't parse as no history: it is
	// kept aside before it is written over, and not written over when it
	// can't be. What this process wrote last parsed, and is still there.
	if wrote, _ := quotaHistWrote(path); !wrote && lastgood.KeepUnparsed(path, lastgood.Into[quotaHist]) != nil {
		return
	}
	quotaHistOwn = quotaHistMine{}
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	if writeFileAtomic(path, b) != nil {
		return
	}
	if quotaHistWaiting.path == path {
		quotaHistWaiting.h = nil // this write is the one that waited
	}
	if fi, err := os.Stat(path); err == nil {
		quotaHistOwn = quotaHistMine{path, fi, h}
	}
}

// quotaHistOwn is the history as this process last wrote it, under
// quotaHistMu. A Codex or Claude account's windows are read a minute apart
// while something asks, and each new reading read the whole file again,
// parsed it, parsed it once more to see it could be written over, and
// wrote it: with a 500 KB history, 1.9 GB of the 33 GB a live magpie
// allocated in 53 minutes. While the file is the one written, the history
// written is used instead; another process's write (the usage sync's on
// another computer reaches this one through MergeQuotaHistory, not the
// file) moves its time, size or inode, and the file is read again.
var quotaHistOwn quotaHistMine

type quotaHistMine struct {
	path string
	fi   os.FileInfo
	h    quotaHist
}

// quotaHistWrote reports whether path is still the file this process
// wrote last, and gives what it wrote; called under quotaHistMu.
func quotaHistWrote(path string) (bool, quotaHist) {
	o := quotaHistOwn
	if o.fi == nil || o.path != path {
		return false, nil
	}
	fi, err := os.Stat(path)
	if err != nil || !os.SameFile(fi, o.fi) || fi.Size() != o.fi.Size() || !fi.ModTime().Equal(o.fi.ModTime()) {
		return false, nil
	}
	return true, o.h
}

// heldQuotaHist is the history to change and write back, under
// quotaHistMu: the one waiting to be written, else the one this process
// wrote while the file is still it, else the file's.
func heldQuotaHist() quotaHist {
	path := quotaHistPath()
	if h := waitingQuotaHist(path); h != nil {
		return h
	}
	if ok, h := quotaHistWrote(path); ok {
		return h
	}
	return readQuotaHist()
}

// quotaHistFlushAfter is how long a changed history waits in memory before
// the file is written: what changes meanwhile goes in the same write.
// Every reading of every account's windows (each source's batch a minute
// apart, each card read again on its own) wrote the whole file, fsynced,
// and a history kept 45 days of many accounts is megabytes: abcd___1 on
// Discord measured 303 GB written in 17 days by a `magpie serve`, its
// 4.2 MB quota-history.json about three times a minute. The history is
// drawn at quotaHistGap's points, so a crash loses a point or two of the
// curve; FlushQuotaHistory, as magpie ends, loses nothing. In a test
// binary it is 0, the file written at once, as it was (writeBehind).
var quotaHistFlushAfter = writeBehind(10 * time.Minute)

// quotaHistWaiting is the history noted and not yet written, and whether
// quota-misses.json waits too, under quotaHistMu: what this process reads
// meanwhile (QuotaHistories, QuotaHistoryData, the next reading) is it.
var quotaHistWaiting quotaHistLate

type quotaHistLate struct {
	path   string
	h      quotaHist   // nil when no history waits
	base   os.FileInfo // the file h was read from or written as, nil when none was
	misses bool        // quotaMisses has stretches not yet written
	timer  *time.Timer // the flush set to run, nil when none is
}

// waitingQuotaHist is the history waiting to be written to path, or nil;
// called under quotaHistMu.
func waitingQuotaHist(path string) quotaHist {
	if w := &quotaHistWaiting; w.path == path {
		return w.h
	}
	return nil
}

// keepQuotaHist has h, changed, written to the file within
// quotaHistFlushAfter; called under quotaHistMu.
func keepQuotaHist(h quotaHist) {
	if quotaHistFlushAfter <= 0 {
		writeQuotaHist(h)
		return
	}
	path := quotaHistPath()
	w := quotaHistLater(path)
	if w.h == nil {
		// h is the file's, read or written by this process, as it is now
		w.base, _ = os.Stat(path)
	}
	w.h = h
}

// quotaHistLater is what waits for the files beside path, with a flush set
// to write it; called under quotaHistMu. What waited for another folder (a
// test's HOME before this one's) isn't written: that isn't magpie's now.
func quotaHistLater(path string) *quotaHistLate {
	w := &quotaHistWaiting
	if w.path != path {
		flushQuotaHistLocked()
		w.path = path
	}
	if w.timer == nil {
		w.timer = time.AfterFunc(quotaHistFlushAfter, func() { flushQuotaHistAt(path) })
	}
	return w
}

// sameQuotaHistFile is whether fi is still the file base was, as read or
// written: no other process wrote it since.
func sameQuotaHistFile(base, fi os.FileInfo) bool {
	return base != nil && os.SameFile(base, fi) && base.ModTime().Equal(fi.ModTime()) && base.Size() == fi.Size()
}

// FlushQuotaHistory writes the history and the stretches with no reading
// that wait to be written: as magpie ends, so the next start, the usage
// sync and a backup have them.
func FlushQuotaHistory() {
	quotaHistMu.Lock()
	defer quotaHistMu.Unlock()
	flushQuotaHistLocked()
}

// flushQuotaHistAt is the flush set for the files beside path: one set for
// another folder writes nothing here.
func flushQuotaHistAt(path string) {
	quotaHistMu.Lock()
	defer quotaHistMu.Unlock()
	if quotaHistWaiting.path == path {
		flushQuotaHistLocked()
	}
}

// flushQuotaHistLocked writes what waits; called under quotaHistMu. A file
// another process wrote since this one's last write (a CLI command beside
// the app) has the waiting history merged into it, not written over.
func flushQuotaHistLocked() {
	w := &quotaHistWaiting
	if w.timer != nil {
		w.timer.Stop() // this is the write it was set for
		w.timer = nil
	}
	if w.path == "" || w.path != quotaHistPath() {
		w.h, w.misses = nil, false
		return
	}
	if h := w.h; h != nil {
		if fi, err := os.Stat(w.path); err == nil && !sameQuotaHistFile(w.base, fi) {
			on := readQuotaHist()
			mergeQuotaHist(on, h)
			h = on
			h.prune(time.Now())
		}
		writeQuotaHist(h)
		w.h, w.base = nil, nil
	}
	if w.misses {
		w.misses = false
		writeQuotaMisses(time.Now())
	}
}

var spanWords = lazyre.New(`(?i)(\d+)\s*-?\s*(h|hr|hour|d|day|w|wk|week|month)s?\b`)

// spanWordsCJK is a length told with a number in Chinese or Japanese
// ("5 小时", "7 天", "1 个月", "5時間"). A bare 日 or 月 after a number
// is a date ("12月31日"), not a length, so it is left out.
var spanWordsCJK = lazyre.New(`(\d+)\s*(小时|小時|時間|天|日間|周|週|星期|个月|個月|か月|ヶ月|ヵ月|カ月)`)

// spanBare is a window named for its period alone, with no number:
// "Month", "Per day", "Hourly", "每月", "本周", "今月" (ilren3km18ao on X:
// a plugin's month named so had no start, so no Pace).
var spanBare = lazyre.New(`(?i)\b(hour|hourly|day|week|month)\b|(每小时|每小時|毎時)|(每天|每日|毎日|今日|今天|当日|當日)|(每周|每週|毎週|本周|本週|今週|每星期)|(每月|毎月|本月|今月|当月|當月|月度|月間)`)

// spanUnits are the lengths spanWordsCJK's and spanBare's words say.
var spanUnits = map[string]time.Duration{
	"小时": time.Hour, "小時": time.Hour, "時間": time.Hour, "hour": time.Hour, "hourly": time.Hour,
	"天": 24 * time.Hour, "日間": 24 * time.Hour, "day": 24 * time.Hour,
	"周": 7 * 24 * time.Hour, "週": 7 * 24 * time.Hour, "星期": 7 * 24 * time.Hour, "week": 7 * 24 * time.Hour,
	"个月": 30 * 24 * time.Hour, "個月": 30 * 24 * time.Hour, "か月": 30 * 24 * time.Hour, "ヶ月": 30 * 24 * time.Hour,
	"ヵ月": 30 * 24 * time.Hour, "カ月": 30 * 24 * time.Hour, "month": 30 * 24 * time.Hour,
}

// WindowSpan is how long w runs, as windowSpan says: for the gateway,
// which tells a window's length to a reader that asks it by seconds.
func WindowSpan(w QuotaWindow) time.Duration { return windowSpan(w) }

// windowSpan is how long a window runs: as its vendor said, else as its
// name says ("5 hours", "7d", "Weekly", "Month", "5 小时", "每月"), else
// 0, not known.
func windowSpan(w QuotaWindow) time.Duration {
	if w.Span > 0 {
		return w.Span
	}
	unit := map[string]time.Duration{"h": time.Hour, "hr": time.Hour, "hour": time.Hour, "d": 24 * time.Hour, "day": 24 * time.Hour,
		"w": 7 * 24 * time.Hour, "wk": 7 * 24 * time.Hour, "week": 7 * 24 * time.Hour, "month": 30 * 24 * time.Hour}
	if m := spanWords.FindStringSubmatch(w.Name); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
			return time.Duration(n) * unit[strings.ToLower(m[2])]
		}
	}
	switch n := strings.ToLower(w.Name); {
	case strings.Contains(n, "daily"):
		return 24 * time.Hour
	case strings.Contains(n, "weekly"):
		return 7 * 24 * time.Hour
	case strings.Contains(n, "monthly"):
		return 30 * 24 * time.Hour
	}
	if m := spanWordsCJK.FindStringSubmatch(w.Name); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
			return time.Duration(n) * spanUnits[m[2]]
		}
	}
	if m := spanBare.FindStringSubmatch(w.Name); m != nil {
		if m[1] != "" {
			return spanUnits[strings.ToLower(m[1])]
		}
		// the group that matched says hour, day, week or month
		for i, s := range []time.Duration{time.Hour, 24 * time.Hour, 7 * 24 * time.Hour, 30 * 24 * time.Hour} {
			if m[2+i] != "" {
				return s
			}
		}
	}
	return 0
}

// newCycle says whether b, read after a, is of a window started again.
func newCycle(a, b QuotaPoint) bool {
	if a.ResetsAt == nil && b.ResetsAt == nil {
		return b.Left > a.Left+5 // filled again
	}
	if a.ResetsAt == nil || b.ResetsAt == nil { // begun, or over
		return true
	}
	// its reset has passed, unless b tells that reset still to come, read a
	// little differently: Codex tells a window's reset up to minutes later
	// from one reading to the next, Claude at :59:00 and then :00:00, and a
	// reading between the two is of the same cycle (shangyuan0818 on
	// Discord: taken for a new one, a 5-hour window's run of readings drew
	// as a dot and hours of nothing)
	if !a.ResetsAt.After(b.At) && !(b.ResetsAt.After(b.At) && b.ResetsAt.Sub(*a.ResetsAt).Abs() <= quotaHistSlack) {
		return true
	}
	moved := b.ResetsAt.Sub(*a.ResetsAt)
	// A manual or vendor reset can refill a fixed window without changing
	// its deadline. Small corrections aren't a refill; a rolling deadline
	// moving with the reading isn't a fixed window's reset either.
	rolling := moved > 0 && (moved-b.At.Sub(a.At)).Abs() <= quotaHistSlack
	if !rolling && moved.Abs() <= quotaHistSlack && b.Left > a.Left+5 {
		return true
	}
	return moved > b.At.Sub(a.At)+quotaHistSlack || moved < -quotaHistSlack
}

// blip says whether b, read between a and c, is a reading c took back:
// b starts a cycle after a with a's reset or none told, but c is of a's
// cycle (Norethcy on X: Devin's day read 75%, 100%, then 75% left within
// minutes with its reset unchanged, and WorkBuddy's credits came once
// with no reset; each broke the curve and the cycle's spend). A refill
// that stays, a reset moved on and one that stays untold still break, as
// c is of b's cycle then, not a's. A reset told elsewhere for one reading
// is no blip: a stale replica's is quota_stale.go's to judge, by vendor.
// Nor is a rise in a window with no reset: a pool topped up by a grant
// and spent from goes up and down so (window_spend.go's topUp).
func blip(a, b, c QuotaPoint) bool {
	if a.ResetsAt == nil || c.ResetsAt == nil || b.ResetsAt != nil && b.ResetsAt.Sub(*a.ResetsAt).Abs() > quotaHistSlack {
		return false
	}
	return newCycle(a, b) && !newCycle(a, c)
}

// withoutBlips is pts with each blip left out, judged against the point
// kept before it; pts itself when there is none.
func withoutBlips(pts []QuotaPoint) []QuotaPoint {
	var out []QuotaPoint // made at the first blip
	for i, p := range pts {
		if i > 0 && i+1 < len(pts) {
			prev := pts[i-1]
			if out != nil {
				prev = out[len(out)-1]
			}
			if blip(prev, p, pts[i+1]) {
				if out == nil {
					out = append(make([]QuotaPoint, 0, len(pts)-1), pts[:i]...)
				}
				continue
			}
		}
		if out != nil {
			out = append(out, p)
		}
	}
	if out == nil {
		return pts
	}
	return out
}

// pointOf is what w, read at at, says, if it is something to draw; a
// reset told in seconds counts from now, when the windows were made.
// Aside is for routing, not history: a measured window is drawn though
// using it up wouldn't stop the account, as a pool's window always was
// (max2020 on Discord: an Antigravity card had no curve and no "runs
// out" line; chowyuan1314, #4612: the Cursor plugin's Weekly and Grok
// Bot are aside and had no curve). A window told as its text alone has
// no share to draw, and neither has one set aside whose Used is 0 for
// want of a share said (noShare, #4825).
func pointOf(w QuotaWindow, at, now time.Time) (QuotaPoint, bool) {
	// a window started again since its reading (NotReadSince) has no share read
	if w.Unlimited || w.Text || w.noShare || w.NotReadSince != nil || w.Family != "" || w.Name == "" || math.IsNaN(w.Used) {
		return QuotaPoint{}, false
	}
	p := QuotaPoint{At: at.UTC().Truncate(time.Second), Left: math.Round(max(0, min(100, 100-w.Used))*100) / 100}
	reset := w.ResetsAt
	if reset == nil && w.ResetSecs > 0 {
		r := now.Add(time.Duration(w.ResetSecs) * time.Second)
		reset = &r
	}
	if reset == nil && w.Limit > 0 && !math.IsInf(w.Limit, 0) {
		p.Limit = w.Limit
	}
	if reset != nil {
		r := reset.UTC().Truncate(time.Second)
		p.ResetsAt = &r
		// the start Bounds gives, a month's on the same day a month before
		if span := windowSpan(w); span > 0 {
			s := cycleStart(reset.Truncate(time.Second), span).UTC()
			p.Start = &s
		}
	}
	return p, true
}

// addPoint puts n after pts, the last moved to it when near or the same.
func addPoint(pts []QuotaPoint, n QuotaPoint) []QuotaPoint {
	k := len(pts)
	if k > 0 && !n.At.After(pts[k-1].At) {
		return pts // not newer than what is kept
	}
	if k >= 2 && blip(pts[k-2], pts[k-1], n) {
		pts, k = pts[:k-1], k-1 // n takes the last reading back
	}
	if k >= 2 {
		p1, p2 := pts[k-2], pts[k-1]
		// p2 goes for n, so p1 and n are of one cycle too
		if !newCycle(p1, p2) && !newCycle(p2, n) && !newCycle(p1, n) {
			// a grant that changed the whole changed what is left too
			flat := math.Abs(n.Left-p2.Left) < 0.05 && math.Abs(p2.Left-p1.Left) < 0.05 && n.Limit == p2.Limit && p2.Limit == p1.Limit
			if flat || n.At.Sub(p1.At) < quotaHistGap {
				pts[k-1] = n
				return pts
			}
		}
	}
	if k >= 1 && n.At.Sub(pts[k-1].At) < quotaHistSame && !newCycle(pts[k-1], n) {
		pts[k-1] = n
		return pts
	}
	return append(pts, n)
}

// prune drops what is older than kept and what is past quotaHistMax.
func (h quotaHist) prune(now time.Time) {
	cut := now.Add(-quotaHistKept)
	for key, ws := range h {
		for name, pts := range ws {
			i, _ := slices.BinarySearchFunc(pts, cut, func(p QuotaPoint, t time.Time) int { return p.At.Compare(t) })
			pts = pts[i:]
			if len(pts) > quotaHistMax {
				pts = pts[len(pts)-quotaHistMax:]
			}
			if len(pts) == 0 {
				delete(ws, name)
			} else {
				ws[name] = slices.Clip(pts)
			}
		}
		if len(ws) == 0 {
			delete(h, key)
		}
	}
}

func quotaHistKey(provider, user string) string { return provider + "|" + strings.ToLower(user) }

// noteQuotaHistory keeps what each window among qs says, at when it was
// read (ReadAt), or now: a reading handed back again from a cache (a
// Claude account's, kept until Claude Code tells it again) keeps its time
// and so isn't taken for a new one. A stale replica's window
// (quota_stale.go) isn't kept, and its card in qs is set to the later
// window, so call it before the cards are cached.
func noteQuotaHistory(qs []SubscriptionQuota, now time.Time) {
	quotaHistMu.Lock()
	defer quotaHistMu.Unlock()
	noteQuotaMisses(qs, now)
	path := quotaHistPath()
	if lastNotedPath != path {
		// another history file: the noted times say nothing about it
		lastNoted, lastNotedPath = map[string]time.Time{}, path
	}
	// A batch of cached readings notes nothing new: every reading's time is
	// no newer than what was last noted for its account, so the file need
	// not be read and parsed for that batch again (#1358).
	skip := true
	for _, q := range qs {
		if q.Error != "" || q.AsOf != nil || q.Provider == "" {
			continue // a reading kept from before isn't a new one
		}
		at := now
		if q.ReadAt != nil && !q.ReadAt.After(now) {
			at = *q.ReadAt
		}
		key := quotaHistKey(q.Provider, q.User)
		if lastNoted[key].Before(at) {
			lastNoted[key] = at
			skip = false
		}
	}
	if skip {
		return
	}
	var h quotaHist
	changed := false
	for i, q := range qs {
		if q.Error != "" || q.AsOf != nil || q.Provider == "" {
			continue // a reading kept from before isn't a new one
		}
		at := now
		if q.ReadAt != nil && !q.ReadAt.After(now) {
			at = *q.ReadAt
		}
		var current []QuotaWindow // q's windows, a stale replica's as the later window (quota_stale.go)
		for j, w := range q.Windows {
			p, ok := pointOf(w, at, now)
			if !ok {
				continue
			}
			if h == nil {
				h = heldQuotaHist()
			}
			key := quotaHistKey(q.Provider, q.User)
			if h[key] == nil {
				h[key] = map[string][]QuotaPoint{}
			}
			name := w.LineName() // Antigravity's pools each have a 5-hour window
			before := h[key][name]
			if kept := withoutStale(q.Provider, before); staleWindowVendors[q.Provider] && len(kept) > 0 {
				if cw, stale := currentWindow(w, p, kept[len(kept)-1]); stale {
					if current == nil {
						current = slices.Clone(q.Windows)
					}
					current[j] = cw
					for m, f := range q.Windows {
						if sameBucket(f, w) {
							current[m].Used, current[m].ResetsAt, current[m].ResetSecs, current[m].StartsAt = cw.Used, cw.ResetsAt, 0, nil
						}
					}
					continue // not kept: a window already replaced
				}
			}
			k := len(before)
			var last QuotaPoint
			if k > 0 {
				last = before[k-1]
			}
			after := addPoint(before, p)
			if len(after) != k || k > 0 && after[k-1] != last {
				changed = true
			}
			h[key][name] = after
		}
		if current != nil {
			qs[i].Windows = current
		}
	}
	if !changed {
		return
	}
	h.prune(now)
	keepQuotaHist(h)
}

// mergeQuotaHist puts b's points into a: the union of both, a point within
// quotaHistSame of the next one (of the same cycle) dropped for it.
func mergeQuotaHist(a, b quotaHist) (changed bool) {
	for key, ws := range b {
		if a[key] == nil {
			a[key] = map[string][]QuotaPoint{}
		}
		for name, pts := range ws {
			old := a[key][name]
			all := slices.Concat(old, pts)
			slices.SortStableFunc(all, func(x, y QuotaPoint) int { return x.At.Compare(y.At) })
			out := all[:0:0]
			for i, p := range all {
				if i+1 < len(all) && all[i+1].At.Sub(p.At) < quotaHistSame && !newCycle(p, all[i+1]) {
					continue // the newer of two near the same
				}
				out = append(out, p)
			}
			// a blip either computer kept, or one between their readings
			out = withoutBlips(out)
			if !slices.EqualFunc(old, out, samePoint) {
				a[key][name] = out
				changed = true
			}
		}
	}
	return changed
}

func samePoint(x, y QuotaPoint) bool {
	eq := func(a, b *time.Time) bool { return a == nil && b == nil || a != nil && b != nil && a.Equal(*b) }
	return x.At.Equal(y.At) && x.Left == y.Left && eq(x.Start, y.Start) && eq(x.ResetsAt, y.ResetsAt)
}

// QuotaHistoryData is this computer's history as kept, for the usage sync
// to share.
func QuotaHistoryData() []byte {
	quotaHistMu.Lock()
	defer quotaHistMu.Unlock()
	if h := waitingQuotaHist(quotaHistPath()); h != nil {
		if b, err := marshalQuotaHist(h); err == nil {
			return slices.Clone(b) // marshalQuotaHist's buffer is used again
		}
	}
	b, _ := os.ReadFile(quotaHistPath())
	return b
}

// MergeQuotaHistory merges another computer's history (as QuotaHistoryData
// gave it there) into this one's.
func MergeQuotaHistory(data []byte, now time.Time) error {
	var b quotaHist
	if err := json.Unmarshal(data, &b); err != nil {
		return err
	}
	b.monthStarts() // another computer's, kept by an older magpie
	quotaHistMu.Lock()
	defer quotaHistMu.Unlock()
	h := heldQuotaHist()
	if !mergeQuotaHist(h, b) {
		return nil
	}
	h.prune(now)
	keepQuotaHist(h)
	return nil
}

// QuotaHistories is every account's windows' points since since, the
// accounts and windows in name order; provider and user, when given, pick
// one provider's, or one account's.
func QuotaHistories(since time.Time, provider, user string) []QuotaHistory {
	// the history waiting to be written is the newest: read under the lock
	// its next reading changes it under
	quotaHistMu.Lock()
	if h := waitingQuotaHist(quotaHistPath()); h != nil {
		defer quotaHistMu.Unlock()
		return quotaHistories(h, since, provider, user)
	}
	quotaHistMu.Unlock()
	h, err := filememo.Read("quota-history", quotaHistPath(), parseQuotaHist)
	if err != nil {
		return []QuotaHistory{}
	}
	return quotaHistories(h, since, provider, user)
}

// quotaHistories is QuotaHistories of the history h.
func quotaHistories(h quotaHist, since time.Time, provider, user string) []QuotaHistory {
	out := []QuotaHistory{}
	for _, key := range slices.Sorted(maps.Keys(h)) {
		p, u, _ := strings.Cut(key, "|")
		if provider != "" && p != provider || user != "" && u != strings.ToLower(user) {
			continue
		}
		a := QuotaHistory{Provider: p, User: u, Lines: []QuotaLine{}}
		for _, name := range slices.Sorted(maps.Keys(h[key])) {
			// a stale replica's readings, kept before they were known as one
			pts := withoutStale(p, h[key][name])
			i, _ := slices.BinarySearchFunc(pts, since, func(p QuotaPoint, t time.Time) int { return p.At.Compare(t) })
			if i > 0 {
				i-- // the one before, so a line reaches the range's edge
			}
			if i < len(pts) {
				a.Lines = append(a.Lines, QuotaLine{Name: name, Points: slices.Clone(pts[i:])})
			}
		}
		if len(a.Lines) > 0 {
			out = append(out, a)
		}
	}
	return out
}

// QuotaHistorySince is the start of a range days long (as a query gives
// it) to now: all that is kept when not a number of days.
func QuotaHistorySince(days string, now time.Time) time.Time {
	n, err := strconv.ParseFloat(days, 64)
	if err != nil || n <= 0 || n*24*float64(time.Hour) > float64(quotaHistKept) {
		return now.Add(-quotaHistKept)
	}
	return now.Add(-time.Duration(n * 24 * float64(time.Hour)))
}
