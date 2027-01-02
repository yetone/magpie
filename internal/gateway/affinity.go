package gateway

// Affinity: a conversation stays with the key or account that answered it,
// so that what the vendor cached of it — the whole conversation so far, on
// every request — is read again rather than sent afresh to someone else
// and paid for in full. Routing still decides who goes first when nobody
// has answered yet, and whenever the one that did is resting or all but
// used up.
//
// How long it stays is the provider's or group's affinity: for the whole
// session; within a turn only — while the agent sends tool results back,
// until the user speaks again; never; or, by default, worked out from the
// conversation itself: within a turn always, and across turns while what
// the vendor said it read from its cache the last time, or wrote to it, is
// worth keeping and not yet gone cold. Written counts as read: a first
// turn reads nothing and writes the whole prompt, which the next turn
// reads if it stays (vilicvane on Discord: the second turn moved, and the
// cache just built was thrown away). A vendor that keeps a prompt cached
// without reporting it — OpenAI's automatic prefix cache, Gemini — says
// neither of a turn that read nothing, and what its cache holds then is
// the prompt that turn was sent: that counts as written too, so its next
// turn stays rather than building the cache afresh elsewhere.
//
// Who answered is kept on disk as well (affinity.json, next to the
// providers), so a restart — an update's included — doesn't hand a
// conversation to whoever routing puts first while the vendor still has
// it cached at the one before (vincentzhang on Discord).

import (
	"bufio"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/steady"
)

const (
	// cacheWorth is how many tokens read from the vendor's cache, or
	// written to it — or, from a vendor that reports neither, sent — make
	// a conversation worth keeping where it is across turns.
	cacheWorth = 1024
	// cacheCold is how long a vendor keeps a prompt cached without it being
	// read: five minutes at Anthropic and at OpenAI, the shortest there is.
	cacheCold = 5 * time.Minute
	// chatGPTCold is how long the ChatGPT backend keeps a Codex
	// conversation's prompt cached without it being read. Measured on a
	// real account (10-27, gpt-5.6-terra), a Codex thread left 7, 12, 25,
	// 45 and 60 minutes read back from cache all it had sent before (79–99%
	// of each request), so it is
	// held for the hour measured, not cacheCold's five minutes.
	// Moving a conversation between two ChatGPT accounts after five
	// minutes sent its whole context to the other uncached, and the
	// reasoning the first had sealed was refused there (leelantao on X:
	// two Plus accounts' allowance spent 90% in a day).
	chatGPTCold = time.Hour
	// deepseekCold is how long DeepSeek's own API keeps a conversation's
	// prefix cached without it being read. Its context caching guide
	// (api-docs.deepseek.com/guides/kv_cache, read 10-31) says an unused
	// cache is cleared "usually within a few hours to a few days", and a
	// real Claude Code conversation on deepseek-v4-pro (10-31) read back
	// 98–99% of its prompt after 7 and 26 minutes idle. Moving it to
	// another DeepSeek key after five minutes sent it all again uncached.
	deepseekCold = time.Hour
	// cacheHour is how long Anthropic keeps what was written with
	// cache_control's ttl "1h" (cache_creation's ephemeral_1h_input_tokens)
	// without it being read, as Claude Code asks of a subscription (#2302)
	cacheHour = time.Hour
	// stickKeep is how long a conversation's last answerer is remembered,
	// counted from its last answer: a binding in use is renewed by every
	// answer. A long task is often picked up again after a weekend or a
	// week, and a binding gone by then moves it to another provider, which
	// refuses the reasoning the first sealed (invalid_encrypted_content;
	// npikng161274 on X).
	stickKeep = 30 * 24 * time.Hour
	// sticksKept is how many conversations, the latest, are kept on disk,
	// and what each in-memory stickKeep map trims back to past sticksMost.
	sticksKept = 4096
	// sticksMost bounds the in-memory stickKeep maps: past it, entries
	// older than stickKeep go, and then the oldest down to sticksKept, so
	// eviction runs at most once every sticksKept new conversations
	// (trimMap, #10395).
	sticksMost = sticksKept * 2
)

// coldAfter is how long p's vendor keeps a prompt cached without it being
// read: cacheCold, chatGPTCold for a ChatGPT account, or deepseekCold on
// DeepSeek's own API.
func coldAfter(p *provider.Provider) time.Duration {
	if p.Account != nil && p.Account.Agent == "codex" {
		return chatGPTCold
	}
	if p.VendorHost() == deepseekHost {
		return deepseekCold
	}
	return cacheCold
}

// cacheOutlastsTurns says p's vendor documents keeping a prompt cache
// unread for hours, so In turn, which goes round at each message the user
// sends, keeps a conversation where its cache is until it goes cold
// (coldAfter): DeepSeek's own API, whose context caching guide
// (api-docs.deepseek.com/guides/kv_cache, read 12-22) clears an unused
// cache "usually within a few hours to a few days". Not the ChatGPT
// backend, whose hour (chatGPTCold) was measured, not documented, on a
// plan whose allowance In turn is picked to spread, nor Anthropic's hour,
// which the agent asks for one write at a time (hourCache): there In turn
// goes round as the user picked it to.
func cacheOutlastsTurns(p *provider.Provider) bool {
	return p.VendorHost() == deepseekHost
}

// Affinity is what the trace tells of a request's conversation and whether
// it stayed with who answered it last.
type Affinity struct {
	Mode       string    `json:"mode"`             // the provider's or group's: "", session, turn, off
	Turn       int       `json:"turn"`             // the user's turns in the conversation so far
	Within     bool      `json:"within,omitempty"` // the agent sending tool results back: mid-turn
	Last       string    `json:"last,omitempty"`   // who answered the conversation last
	LastTurn   int       `json:"lastTurn,omitempty"`
	At         time.Time `json:"at,omitempty"`         // when
	CacheRead  int       `json:"cacheRead,omitempty"`  // tokens that answer read from the vendor's cache
	CacheWrite int       `json:"cacheWrite,omitempty"` // and wrote to it, or was sent where none is
	Kept       bool      `json:"kept,omitempty"`       // Last was put first for it
	// Why it was kept — "session", "turn", "cache" — or not: "off", "first"
	// (nobody has answered it yet), "new-turn", "no-cache" (the vendor
	// read and wrote too little of its cache to keep, or was sent too
	// little for a cache it keeps without saying so), "cold" (too long
	// ago), "resting", "spent", "gone" (no longer one to route to),
	// "main" (a provider's fallback answered it, and the provider's own
	// model is ready again: backToMain), "order" (a later member of a
	// group routed In order answered it, and a member ahead is ready
	// again at a new turn: backToFirst), "back" (a member of a group
	// routed any other way stood in for one listed ahead of it that
	// couldn't take the conversation, and a member ahead is ready first
	// at a new turn: backFromStandIn), "hours" (a group's rule by hours
	// sent its last turn there and they are over: RuleHit.Ended),
	// "credits" (a Codex account gone
	// onto its credits answered it, set to spend them only after
	// everything else, and one not on its credits leads: lastBehind),
	// "busy" (its plugin says the model is busier than settings.BusyLoad
	// and one that isn't leads, at a new turn: busyBehind), "window" (its
	// provider's window of requests is used up, and one with room leads,
	// within a turn too: windowBehind),
	// "strict" (Stays: Strict, kept whatever it is), "lead" (put with the
	// key or account its session's main conversation is on: withSession),
	// "probe" (a group or keys routed Speed first gave its turn to one not
	// measured lately, at a new turn: probeLead), "measured" (that probe
	// answered the last turn, and routing puts another first now),
	// "share" (routed by weight, the one that answered it has run more
	// than weightSlack requests further over its share than the round's
	// pick, at a new turn: weightedAhead), "compacted" (it goes on from a
	// plain summary, and stays on the ChatGPT account it is on where
	// routing would have put another first: stayCompacted), "compaction"
	// (its agent compacted it since it was last answered, and routing puts
	// another first now: resummed).
	Why string `json:"why"`
	// summed is which compaction the conversation goes on from (summedOf)
	summed uint64
	// compacted: it goes on from a plain summary on the ChatGPT account
	// put first, whatever Why it is there for (stayCompacted)
	compacted bool
	// pin is the account the gone one named by X-Magpie-Account, for the
	// refusal of a strict group set to refuse it (goneError)
	pin string
	// Spread is, for a new conversation ("first") a session kept whole put
	// on the key or account the fewest others are on (leastHeld), how many
	// were ahead of it: the order's next Spread, passed over for the
	// conversations they hold, which the Routing page says on their rows.
	Spread int `json:"spread,omitempty"`
	// Main is, for a conversation kept strictly on a provider's fallback,
	// the provider's own key or account that is ready again: it would have
	// gone back to it ("main") but for Stays: Strict, which the Routing
	// page says.
	Main *Weighed `json:"main,omitempty"`
	// LeadModel is, for Why "lead", the model of the session's main
	// conversation, whose key or account this call went to (withSession).
	LeadModel string `json:"leadModel,omitempty"`
	// Forked is, for Why "strict", that the conversation is a fork of
	// another nobody had answered under its own id yet, kept on the
	// account the one it branched from is on (forkOf); for "compacted",
	// that it is the summary of another, on that one's account
	Forked bool `json:"forked,omitempty"`
}

type stick struct {
	rest   string
	who    string // the key or account, however many were on
	model  string // the model it answered as: a group may have several on one account
	effort string // the effort the group's member it answered as is fixed at
	turn   int
	at     time.Time
	// turnFor is how long before at the turn it answered began: the user's
	// change of who goes first made since then, while the turn ran, waits
	// for the next one (placed). 0 from a file written before it was kept
	turnFor    time.Duration
	cacheRead  int
	cacheWrite int
	hour       hourCache
	// stoodIn: it answered while a member the group lists ahead of its
	// own couldn't take the conversation (standsInFor), or answered it
	// on after one that had: a stand-in, given back at a new turn once a
	// member ahead is ready (backFromStandIn). Kept on disk too
	stoodIn bool
	// probed: it answered as a Speed first probe put it first, to be
	// measured (probeLead), or answered on within that turn: at the next
	// turn the conversation goes where routing puts first, whatever it
	// cached ("measured"). Kept on disk too
	probed bool
	// pin is the account its member named on another magpie by its own
	// X-Magpie-Account header when it answered (pinOf): under Stays:
	// Strict the member pinned to another since is that account gone,
	// not the same one (Anifalak on Discord). Kept on disk too
	pin string
	// summed is which compaction's summary the conversation went on from
	// when it was answered (summedOf): notSummed for none yet, 0 where it
	// isn't known. Kept on disk too
	summed uint64
	// moved: another key or account answered it before the one that did
	// last. Kept on disk too
	moved bool
	// mixed: moved as the file had it, by a magpie that ran before, so not
	// all the conversation has sealed is that one's, nor known whose
	// (attributeSeals)
	mixed bool
}

// resummed says whether the agent compacted the conversation since st
// answered it: summed, the compaction it goes on from now, is another one.
func (st stick) resummed(summed uint64) bool {
	return st.summed != 0 && summed != 0 && summed != st.summed
}

// placed is when routing last had a say in where the conversation goes:
// as the turn it was last answered in began. An order or a routing the
// user chose after that hasn't counted for it yet.
func (st stick) placed() time.Time { return st.at.Add(-st.turnFor) }

// among is which of cs answered it last, -1 for none that ok takes: the
// account and the model that answered. A group with Opus and Sonnet both
// on one Claude account, a rule sending the turn to Opus, had the turn's
// next request kept to the account and so to Sonnet, its first member
// there; the account alone when the model is gone, and behind a remote
// magpie the provider there alone (sameVendor).
func (st stick) among(cs []candidate, ok func(*candidate) bool) int {
	for _, same := range []func(*candidate) bool{
		func(c *candidate) bool { return c.who() == st.who && c.model == st.model && c.effort == st.effort },
		func(c *candidate) bool { return c.who() == st.who && c.model == st.model },
		func(c *candidate) bool { return c.sameVendor(st.who, st.model) },
	} {
		if i := indexOf(cs, func(c *candidate) bool { return same(c) && ok(c) }); i >= 0 {
			return i
		}
	}
	return -1
}

// hourCache is the part of a conversation's prompt the vendor said it keeps
// for an hour: Anthropic's ephemeral_1h_input_tokens, with what was read
// before them, since its 1-hour breakpoints come before any 5-minute one.
// It stays warm past cacheCold, until an hour after it was last written or
// read (#2302: Stays: Auto moved a conversation as "cold" 5 minutes after
// a 1-hour write). Vendors that report no 1-hour write never have one.
type hourCache struct {
	tokens int
	at     time.Time
}

// after is what is kept for an hour once a reply with usage u came at now.
// A reply that wrote for an hour keeps all it read and that; one that read
// the whole of what was kept refreshes it; one that read less no longer
// starts with it (moved, compacted), and it is gone.
func (h hourCache) after(u Usage, now time.Time) hourCache {
	switch {
	case u.CacheWrite1h > 0:
		return hourCache{tokens: u.CacheRead + u.CacheWrite1h, at: now}
	case h.tokens > 0 && now.Sub(h.at) <= cacheHour && u.CacheRead >= h.tokens:
		return hourCache{tokens: h.tokens, at: now}
	}
	return hourCache{}
}

// warm is whether enough is still kept at now to stay for.
func (h hourCache) warm(now time.Time) bool {
	return h.tokens >= cacheWorth && now.Sub(h.at) <= cacheHour
}

var sticks = struct {
	sync.Mutex
	m map[string]stick // scope|conversation → who answered it last
	// opening: scope|conversation → who a conversation that nobody has
	// answered yet was sent to, while its first request is out. In turn,
	// leastHeld counts them with those answered, so a burst of new
	// conversations spreads rather than all going to the one holding the
	// fewest a moment before (#1342)
	opening map[string]stick
	// forks: scope|historyID → the stick key of the conversation that
	// history was last sent under, for a fork to find it by (forkOf)
	forks map[string]string
	// the file as last read or written: another magpie's writes (the one
	// handing over to this one) are read again when a conversation is missed
	from string
	mod  time.Time
	// when m and forks are trimmed (trimMap)
	bound, forksBound mapBound
}{m: map[string]stick{}, opening: map[string]stick{}, forks: map[string]string{}}

// sticksSaving keeps one write of the file at a time, the latest last.
var sticksSaving sync.Mutex

// sticksFlushAfter is how long a conversation answered waits before the
// file is written: what is answered meanwhile goes in the same write, so a
// gateway answering many requests a second writes it once in a while, not
// once a request (up to 512 conversations marshalled, written and renamed
// on every answer, each after the last). A crash loses the last
// sticksWindow's; flushSticks, as the gateway ends, loses nothing. In a
// test binary it is 0, the file written at once, as it was: a write left
// waiting would outlive the test and write into its temp folder as it is
// removed.
var sticksFlushAfter = func() time.Duration {
	if testing.Testing() {
		return 0
	}
	return sticksWindow
}()

// sticksWindow is sticksFlushAfter outside a test binary. Every answer
// moves its conversation's time, so a busy gateway has a write waiting
// always, and the window is how often the whole file is written: at two
// seconds, a gateway keeping 812 KB of conversations wrote it 30 times a
// minute, about 24 MB (abcd___1 on Discord: 303 GB written in 17 days).
// A conversation answered in the last minute before a crash may go to
// another key after the restart: one cache built again, not lost answers.
const sticksWindow = time.Minute

// sticksFlush is the write noteSticks has waiting, for the file at path.
var sticksFlush struct {
	sync.Mutex
	pending bool
	path    string
}

// noteSticks has the file written within sticksFlushAfter: what this
// magpie answered is in memory at once.
func noteSticks() {
	if sticksFlushAfter <= 0 {
		saveSticks()
		return
	}
	path := sticksPath()
	sticksFlush.Lock()
	if sticksFlush.pending && sticksFlush.path == path {
		sticksFlush.Unlock()
		return
	}
	sticksFlush.pending, sticksFlush.path = true, path
	sticksFlush.Unlock()
	time.AfterFunc(sticksFlushAfter, func() { flushSticksAt(path) })
}

// flushSticks writes what noteSticks has waiting: the gateway calls it as
// it ends, so the magpie it hands over to, or the next start, reads it.
// What a group's rules kept of each conversation, what the user's turns
// said of each model, how fast each answered and the requests counted
// against each window go with it.
func flushSticks() {
	flushSticksAt(sticksPath())
	flushRulesAt(rulesPath())
	learned.flush()
	speeds.flush()
	flushWindows()
}

// FlushSticks is flushSticks, for magpie ending on a signal before the
// gateway's own end.
func FlushSticks() { flushSticks() }

// flushSticksAt writes the file at path when a write for it is waiting:
// one waiting for another (a test's HOME before this one's) is dropped.
func flushSticksAt(path string) {
	sticksFlush.Lock()
	if !sticksFlush.pending || sticksFlush.path != path {
		sticksFlush.Unlock()
		return
	}
	sticksFlush.pending = false
	sticksFlush.Unlock()
	if path == sticksPath() {
		saveSticks()
	}
}

// savedStick is a stick as the file has it.
type savedStick struct {
	Rest      string    `json:"rest"`
	Who       string    `json:"who"`
	Model     string    `json:"model,omitempty"`
	Effort    string    `json:"effort,omitempty"`
	Turn      int       `json:"turn,omitempty"`
	At        time.Time `json:"at"`
	CacheRead int       `json:"cacheRead,omitempty"`
	// CacheWrite is absent from a file written before it was kept, and
	// reads as 0: such a stick is judged by what was read, as it was then
	CacheWrite int `json:"cacheWrite,omitempty"`
	// CacheHour and CacheHourAt are its hourCache, absent where none was
	// written for an hour
	CacheHour   int       `json:"cacheHour,omitempty"`
	CacheHourAt time.Time `json:"cacheHourAt,omitzero"`
	// StoodIn is its stoodIn, absent from a file written before it was
	// kept: such a stick is no stand-in, kept by its cache as it was
	StoodIn bool `json:"stoodIn,omitempty"`
	// Pin is its pin, absent where its member pinned no account, and
	// from a file written before it was kept: such a stick is judged as
	// it was, by its key alone
	Pin string `json:"pin,omitempty"`
	// Probed is its probed, absent from a file written before it was
	// kept: such a stick was no probe's, kept by its cache as it was
	Probed bool `json:"probed,omitempty"`
	// TurnFor is its turnFor, in nanoseconds, absent from a file written
	// before it was kept: such a stick was placed as it was answered
	TurnFor time.Duration `json:"turnFor,omitempty"`
	// Summed is its summed, absent from a file written before it was
	// kept: whether such a stick's conversation was compacted since isn't
	// known, and it is kept as it was
	Summed uint64 `json:"summed,omitempty,string"`
	// Moved is its moved, absent from a file written before it was kept:
	// what such a stick's conversation has sealed counts as its answerer's
	Moved bool `json:"moved,omitempty"`
}

func sticksPath() string { return filepath.Join(filepath.Dir(provider.Path()), "affinity.json") }

// stickOf is who answered key last, read from the file again when it isn't
// known here and the file changed since: after a restart, or written by
// the magpie that handed over. Called with sticks held.
func stickOf(key string) (stick, bool) {
	if st, ok := sticks.m[key]; ok {
		return st, true
	}
	path := sticksPath()
	fi, err := os.Stat(path)
	if err != nil || path == sticks.from && fi.ModTime().Equal(sticks.mod) {
		return stick{}, false
	}
	sticks.from, sticks.mod = path, fi.ModTime()
	b, err := os.ReadFile(path)
	if err != nil {
		return stick{}, false
	}
	var saved map[string]savedStick
	if decodeJSON(b, &saved) != nil {
		return stick{}, false
	}
	for k, v := range saved {
		if time.Since(v.At) > stickKeep || v.Who == "" {
			continue
		}
		if st, ok := sticks.m[k]; ok && !st.at.Before(v.At) {
			continue
		}
		sticks.m[k] = stick{rest: v.Rest, who: v.Who, model: v.Model, effort: v.Effort, turn: v.Turn, at: v.At, cacheRead: v.CacheRead, cacheWrite: v.CacheWrite,
			hour: hourCache{tokens: v.CacheHour, at: v.CacheHourAt}, stoodIn: v.StoodIn, pin: v.Pin, probed: v.Probed, turnFor: v.TurnFor, summed: v.Summed, moved: v.Moved, mixed: v.Moved}
	}
	// read before the trim: the file's may be the oldest of them all, and
	// it is what this request asked for
	st, ok := sticks.m[key]
	trimSticks(time.Now())
	return st, ok
}

// convAnswered is whether key's conversation was answered while its
// stick is kept.
func convAnswered(key string) bool {
	sticks.Lock()
	defer sticks.Unlock()
	st, had := stickOf(key)
	return had && time.Since(st.at) <= stickKeep
}

// saveSticks writes the latest conversations' answerers to the file, only
// for this user to read.
func saveSticks() {
	sticksSaving.Lock()
	defer sticksSaving.Unlock()
	sticksFlush.Lock()
	if sticksFlush.path == sticksPath() {
		sticksFlush.pending = false // this write is the one waiting
	}
	sticksFlush.Unlock()
	now := time.Now()
	// only each conversation's key and time are copied to sort by: a
	// whole copy of each, and a map of them for json.Marshal, came to
	// about 4 MB a write (2.7 GB of a live magpie's 111 GB in 10 hours)
	sticks.Lock()
	ks := make([]keptStick, 0, len(sticks.m))
	for k, st := range sticks.m {
		if now.Sub(st.at) <= stickKeep {
			ks = append(ks, keptStick{k, stickOrder(st.at)})
		}
	}
	sticks.Unlock()
	slices.SortFunc(ks, func(a, b keptStick) int { return cmp.Compare(b.at, a.at) })
	ks = ks[:min(len(ks), sticksKept)]
	path := sticksPath()
	if os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	path, err := edit.Target(path) // a symlink stays, its target written
	if err != nil {
		return
	}
	tmp := path + ".magpie-tmp"
	if writeSticks(tmp, ks) != nil {
		os.Remove(tmp)
		return
	}
	if steady.Rename(tmp, path) != nil {
		os.Remove(tmp)
		return
	}
	if fi, err := os.Stat(path); err == nil {
		sticks.Lock()
		// what this magpie wrote isn't read back as another's
		sticks.from, sticks.mod = sticksPath(), fi.ModTime()
		sticks.Unlock()
	}
}

// keptStick is a conversation a write of the file keeps, and when it was
// answered, to sort by: as stickOrder gives it, 8 bytes where a time.Time
// is 24, 74 KB less a write of 4,596 conversations.
type keptStick struct {
	key string
	at  int64
}

// stickOrderMaxSec is the first Unix second whose every nanosecond an
// int64 no longer holds.
const stickOrderMaxSec = math.MaxInt64 / 1_000_000_000

// stickOrder is t to sort conversations by, newest first: its Unix
// nanoseconds, or the largest for a time past what they hold (the year
// 2262), so a time a hand-edited file holds there still sorts newest, as
// Time.Compare sorts it. A time before 1678 never reaches it: stickKeep
// leaves out what is more than 30 days old. The wall clock is compared,
// not the monotonic reading Time.Compare uses when both times have one;
// the two differ only after the clock is set, and then only in which
// conversations of the same few seconds sort first.
func stickOrder(t time.Time) int64 {
	if t.Unix() >= stickOrderMaxSec {
		return math.MaxInt64
	}
	return t.UnixNano()
}

// writeSticks writes the conversations ks names to path as one JSON
// object, key to savedStick, streamed a conversation at a time: each is
// read as it is now, under sticks a moment, and one gone since is left
// out. Each is written by appendSavedStick, as encoding/json would: up to
// 4,096 conversations, every 2 seconds a busy gateway answers, went
// through json's reflection twice each.
func writeSticks(path string, ks []keptStick) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(f, 64<<10)
	one := make([]byte, 0, 512)
	w.WriteByte('{')
	first := true
	for _, k := range ks {
		sticks.Lock()
		st, ok := sticks.m[k.key]
		sticks.Unlock()
		if !ok {
			continue
		}
		one = one[:0]
		if !first {
			one = append(one, ',')
		}
		one = appendJSONString(one, k.key)
		one = append(one, ':')
		if one, err = appendSavedStick(one, &st); err != nil {
			f.Close()
			return err
		}
		first = false
		w.Write(one)
	}
	w.WriteByte('}')
	if err := w.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// appendSavedStick appends st as encoding/json writes its savedStick:
// the same fields in the same order, the same omitted, strings escaped
// and times written as json does, and an error for a time json can't
// write (a year past 9999), as json gives one.
func appendSavedStick(b []byte, st *stick) ([]byte, error) {
	var err error
	b = append(b, `{"rest":`...)
	b = appendJSONString(b, st.rest)
	b = append(b, `,"who":`...)
	b = appendJSONString(b, st.who)
	if st.model != "" {
		b = append(b, `,"model":`...)
		b = appendJSONString(b, st.model)
	}
	if st.effort != "" {
		b = append(b, `,"effort":`...)
		b = appendJSONString(b, st.effort)
	}
	if st.turn != 0 {
		b = append(b, `,"turn":`...)
		b = strconv.AppendInt(b, int64(st.turn), 10)
	}
	b = append(b, `,"at":`...)
	if b, err = appendJSONTime(b, st.at); err != nil {
		return b, err
	}
	if st.cacheRead != 0 {
		b = append(b, `,"cacheRead":`...)
		b = strconv.AppendInt(b, int64(st.cacheRead), 10)
	}
	if st.cacheWrite != 0 {
		b = append(b, `,"cacheWrite":`...)
		b = strconv.AppendInt(b, int64(st.cacheWrite), 10)
	}
	if st.hour.tokens != 0 {
		b = append(b, `,"cacheHour":`...)
		b = strconv.AppendInt(b, int64(st.hour.tokens), 10)
	}
	if !st.hour.at.IsZero() {
		b = append(b, `,"cacheHourAt":`...)
		if b, err = appendJSONTime(b, st.hour.at); err != nil {
			return b, err
		}
	}
	if st.stoodIn {
		b = append(b, `,"stoodIn":true`...)
	}
	if st.pin != "" {
		b = append(b, `,"pin":`...)
		b = appendJSONString(b, st.pin)
	}
	if st.probed {
		b = append(b, `,"probed":true`...)
	}
	if st.turnFor != 0 {
		b = append(b, `,"turnFor":`...)
		b = strconv.AppendInt(b, int64(st.turnFor), 10)
	}
	if st.summed != 0 {
		b = append(b, `,"summed":"`...)
		b = strconv.AppendUint(b, st.summed, 10)
		b = append(b, '"')
	}
	if st.moved {
		b = append(b, `,"moved":true`...)
	}
	return append(b, '}'), nil
}

// appendJSONTime appends t as its MarshalJSON writes it.
func appendJSONTime(b []byte, t time.Time) ([]byte, error) {
	b = append(b, '"')
	b, err := t.AppendText(b)
	if err != nil {
		return b, err
	}
	return append(b, '"'), nil
}

// turnOf counts the user's turns in a request's conversation, and says
// whether it is the agent handing tool results back within one.
func turnOf(from provider.Protocol, body []byte) (turn int, within bool) {
	f := factsOf(from, body)
	return f.turn, f.within
}

// turnIn is turnOf for a request already parsed. The last of the user's
// messages tells whether the turn goes on: an agent may put its own notes
// after it (Claude Code a system message after the tool results).
//
// A turn begins with what the user said (userSaid) or an image or file of
// theirs. A user message the agent wrote alone — a task notification, a
// todo nudge, an agent list, Codex's context — begins none: after an
// answer it carries the turn on, and right after the user's own message
// it leaves that as it was.
//
// An image beside the turn's tool results, with no words of the user's,
// is the result's, as the bridge tells it (match, toolsImages): a client
// whose tool messages hold text only sends it in a user message after
// (pi's "Attached image(s) from tool result:").
// It carries the turn on, a turn of the user's own begun none (#5767):
// counted one, the router re-decided the conversation's account at every
// image result, and the bridge let the waiting run go under the other
// owner ("tool results account changed"), a new Claude Code told the
// whole conversation, the prompt cache rewritten each time.
func turnIn(req *Request) (turn int, within bool) {
	turn, within, _ = turnBegun(req)
	return turn, within
}

// turnAt is where in a request's messages its user's turn began: the
// message, and the part of it (a message mergeTurns joined after tool
// results begins at its opens part).
type turnAt struct{ msg, part int }

// turnBegun is turnIn, and where the turn the request is in began: the
// zero turnAt when the user said nothing yet.
func turnBegun(req *Request) (turn int, within bool, at turnAt) {
	var f turnFold
	for n, m := range req.Messages {
		f.add(n, m)
	}
	return f.turn, f.within, f.at
}

// turnFold is turnBegun of the messages added.
type turnFold struct {
	turn   int
	within bool
	at     turnAt
	// answered: the model spoke last; results: a tool did, and the user
	// hasn't since
	answered, results bool
	// begun is told where each turn begins, in order, by whoever asks
	begun func(turnAt)
}

// add reads m, message n of the request.
func (f *turnFold) add(n int, m Message) {
	read := func(m Message, here turnAt) {
		said, result := saysAnything(m), false
		for _, p := range m.Parts {
			switch p.Kind {
			case Image, File:
				said = true
			case ToolResult:
				result = true
			}
		}
		switch {
		case result:
			f.within = true
			f.results = true
		case f.results && toolsImages(m):
			// a tool's images, with no words but pi's heading, as match
			// reads them; the user's words, with images or without,
			// begin a turn (saidWithResults)
			f.within = true
		case said:
			f.turn++
			f.within = false
			f.at = here
			if f.begun != nil {
				f.begun(here)
			}
		case f.answered:
			f.within = f.turn > 0
		}
		f.answered = false
	}
	if m.Role == "assistant" {
		f.answered = true
		f.results = false
		return
	}
	if m.Role != "user" {
		return
	}
	// a message of its own the parse joined after the results (opens)
	// is read as the message it was: Codex's next message after a turn
	// that ended on its tool results, read as one with them, was the
	// tool loop going on, and the user's new turn was kept where the
	// old one was, its rules never asked (zyh6036 on X)
	from := 0
	for i, p := range m.Parts {
		if p.opens && i > from {
			readBoth(read, m, n, from, i)
			from = i
		}
	}
	readBoth(read, m, n, from, len(m.Parts))
}

// readBoth reads m's parts from from to end, one message as the agent had it:
// as two when the user's next message is in it, after tool results
// (nextSaid).
func readBoth(read func(Message, turnAt), m Message, n, from, end int) {
	if i := nextSaid(m.Parts[from:end]); i > 0 {
		read(Message{Role: m.Role, Parts: m.Parts[from : from+i]}, turnAt{n, from})
		from += i
	}
	read(Message{Role: m.Role, Parts: m.Parts[from:end]}, turnAt{n, from})
}

// interruptedNote heads what Claude Code tells its model of a turn the
// user stopped: "[Request interrupted by user]", "[Request interrupted by
// user for tool use]".
const interruptedNote = "[Request interrupted by user"

// nextSaid is where in parts, one user message, the user's next message
// begins after tool results, 0 when they hold none. Claude Code sends the
// two as one when the turn before was cut short: stopped with Esc while a
// tool ran, or broken off by an error (magpie restarted, a lost
// connection) once the tool had answered. Read as tool results alone, that
// next turn was the old one going on: it stayed on the model the group had
// before it was edited, its rules never asked (missdeerme on X).
//
// Words after the note of an interruption are the user's. Without one, only
// a text that can't be the agent's is: Claude Code puts its own notices,
// a skill's text and a message sent mid-turn beside results too
// (besideResults), and a turn is not to begin in the middle of one.
func nextSaid(parts []Part) int {
	last := -1
	for i := len(parts) - 1; i >= 0; i-- {
		if parts[i].Kind == ToolResult {
			last = i
			break
		}
	}
	if last < 0 || last == len(parts)-1 {
		return 0
	}
	at, stopped, said := 0, false, false
	for i := last + 1; i < len(parts); i++ {
		switch p := parts[i]; p.Kind {
		case Image, File:
			// a picture of the user's, if words of theirs come with it
			at = cmp.Or(at, i)
		case Text:
			t := strings.TrimSpace(p.Text)
			switch {
			case strings.HasPrefix(t, interruptedNote):
				at, stopped, said = 0, true, false
			case t == "" || t[0] == '<' || agentNotice(t) || midTurnHead.MatchString(t):
			case stopped || !besideResults(t):
				at, said = cmp.Or(at, i), true
			}
		}
	}
	if !said {
		return 0
	}
	return at
}

// notesBeside are how the texts Claude Code puts beside tool results
// begin, besides the notices agentNotice knows: a sub-agent's or another
// session's message, its asks to go on after a reply cut short, a skill
// loaded before, what a fork is asked.
var notesBeside = []string{
	"The coordinator sent a message", "Another Claude session sent a message",
	"The previous response ", "Your previous response ", "Your response above ",
	"Your claude.ai usage limit ", "Skill /", "Tool loaded.", "Caveat: ",
	"Describe your ", "Stop hook feedback:", "Continue from where you left off.",
}

// besideResults says text, beside tool results and with no note of an
// interruption before it, may be the agent's: a note in brackets, a skill's
// or an instruction's heading, one of notesBeside, or an ask for a summary
// of the conversation. In doubt it is, and the turn goes on as it did.
func besideResults(text string) bool {
	if text[0] == '[' || text[0] == '#' {
		return true
	}
	for _, lead := range notesBeside {
		if strings.HasPrefix(text, lead) {
			return true
		}
	}
	return asksSummary(text)
}

// opened is the user message a turn began with, by where it did.
func (at turnAt) opened(req *Request) Message {
	m := req.Messages[at.msg]
	parts := m.Parts[at.part:]
	if i := slices.IndexFunc(parts[min(1, len(parts)):], func(p Part) bool { return p.opens }); i >= 0 {
		parts = parts[:i+1]
	}
	return Message{Role: m.Role, Parts: parts}
}

// turnSaid is what the user began the request's turn with, as a short
// hash of it, and which of the request's turns begun with the same words
// this one is, from 1: "continue" sent again and again is a turn each time.
// It tells a turn from another where how many came before it can't, as an
// agent drops or sums up the conversation's older messages in the middle
// of a turn. A message of images or files alone goes by how many there are
// and how long. "" and 0 when the user said nothing yet.
func turnSaid(req *Request) (said string, nth int) {
	var words []string
	f := turnFold{begun: func(at turnAt) {
		m := at.opened(req)
		w := userSaid(m)
		if w == "" {
			var files strings.Builder
			for _, p := range m.Parts {
				if p.Kind == Image || p.Kind == File {
					files.WriteString("\x00" + p.MediaType + " " + strconv.Itoa(len(p.Data)+len(p.URL)))
				}
			}
			w = files.String()
		}
		words = append(words, w)
	}}
	for n, m := range req.Messages {
		f.add(n, m)
	}
	if len(words) == 0 {
		return "", 0
	}
	last := words[len(words)-1]
	for _, w := range words {
		if w == last {
			nth++
		}
	}
	h := sha256.Sum256([]byte(last))
	return hex.EncodeToString(h[:12]), nth
}

// strictKeep is, for a conversation that stays strictly where it is
// (provider.AffinityStrict, #1797), the account that answered it brought
// back when the plan left it out at a usage cap: the cap set on it keeps
// new conversations off it, and one already on it goes on there, up to
// the vendor's own limit. One left out only as it won't spend its credits
// isn't brought back, the user's own setting, and the conversation doesn't
// move either: held is it, for the request to be refused as held. Neither
// for another mode, nor for a conversation nobody has answered yet.
func strictKeep(scope, mode string, in http.Header, body, written []byte, cs []candidate, pl planned) ([]candidate, planned, []Weighed) {
	if mode != provider.AffinityStrict {
		return cs, pl, nil
	}
	return strictKeepAt(scope, stickKey(scope, in, body), in, written, cs, pl)
}

// strictKeepAt is strictKeep of the conversation kept under key in scope.
func strictKeepAt(scope, key string, in http.Header, written []byte, cs []candidate, pl planned) ([]candidate, planned, []Weighed) {
	st, had, _ := strictStick(scope, in, key, written)
	if !had || time.Since(st.at) > stickKeep || someOf(cs, st.on) {
		return cs, pl, nil
	}
	// the left's line for c, as it was left out
	leftAt := func(c candidate) int {
		return slices.IndexFunc(pl.left, func(w Weighed) bool {
			return w.ID == c.rest && w.Model == c.model && w.Fixed == c.effort && w.Capped > 0
		})
	}
	var back []candidate
	var order []Weighed
	for _, c := range pl.capped {
		if !st.on(&c) {
			continue
		}
		i := leftAt(c)
		if i < 0 {
			continue
		}
		w := pl.left[i]
		w.Unlisted, w.Capped, w.CapBack = false, 0, nil
		w.CapAmount, w.CapCount, w.CapUnit = 0, 0, ""
		w.CapWindow, w.CapOwn, w.CapSpends, w.CapPace, w.CapSome = "", false, "", false, false
		pl.left = slices.Delete(slices.Clone(pl.left), i, i+1)
		back, order = append(back, c), append(order, w)
	}
	if len(back) > 0 {
		pl.capped = lessThose(pl.capped, st.on)
		return append(back, cs...), planned{order: append(order, pl.order...), left: pl.left, held: pl.held, capped: pl.capped, turned: pl.turned, routing: pl.routing, grouped: pl.grouped}, nil
	}
	var held []Weighed
	for _, c := range pl.held {
		if !st.on(&c) {
			continue
		}
		if i := slices.IndexFunc(pl.left, func(w Weighed) bool { return w.ID == c.rest && w.NoCredits }); i >= 0 {
			held = append(held, pl.left[i])
		}
	}
	if len(held) > 0 {
		// only its own reset, should it spend one by itself, brings it back
		pl.held = lessThose(pl.held, func(c *candidate) bool { return !st.on(c) })
		return nil, planned{order: nil, left: pl.left, held: pl.held, capped: pl.capped, turned: pl.turned, routing: pl.routing, grouped: pl.grouped}, held[:1]
	}
	return cs, pl, nil
}

// strictStick is who answered the conversation key is for, as Stays:
// Strict keeps it, and whether that is the one it is a fork of (forkOf):
// a conversation nobody has answered under its own id that carries the
// history of one answered under another. Claude Code's /branch and
// --fork-session send the conversation so far, the parent's whole history,
// under a new x-claude-code-session-id; routed as a session of its own it
// went to the account the fewest others were on, or routing's first, and
// the session ran on two accounts (galaxy_huage on X). Its history is the
// parent's, read and written in the parent's cache: it goes on there.
// written is the request as the agent wrote it.
func strictStick(scope string, in http.Header, key string, written []byte) (stick, bool, bool) {
	sticks.Lock()
	defer sticks.Unlock()
	st, had := stickOf(key)
	if had && time.Since(st.at) > stickKeep {
		had = false
	}
	if strings.Contains(key, "|agent:") || !sessionNamed(in) {
		// a subagent goes with its lead (withLead); a conversation known
		// by its body's hash is its history's already
		return st, had, false
	}
	hid := historyID(written)
	if hid == "" {
		return st, had, false
	}
	at := scope + "|" + hid
	if had {
		if from, ok := sticks.forks[at]; !ok || from == key {
			keepFork(at, key, time.Now())
		} else if pst, ok := stickOf(from); !ok || time.Since(pst.at) > stickKeep {
			keepFork(at, key, time.Now()) // the one it was is gone
		}
		return st, had, false
	}
	from, ok := sticks.forks[at]
	if !ok || from == key {
		return st, had, false
	}
	pst, ok := stickOf(from)
	if !ok || time.Since(pst.at) > stickKeep {
		return st, had, false
	}
	return pst, true, true
}

// strictCounts keeps of cs, a token count's keys or accounts, the one a
// conversation kept strictly is on (strictStick), nobody where that one
// isn't among them: the count is then the local estimate. A conversation
// nobody has answered is counted as before.
func strictCounts(scope string, in http.Header, body []byte, cs []candidate) []candidate {
	st, had, _ := strictStick(scope, in, stickKey(scope, in, body), nil)
	if !had {
		return cs
	}
	return lessThose(cs, func(c *candidate) bool { return !st.on(c) })
}

// pinOf is the account p names on another magpie by its own
// X-Magpie-Account header (a Remote Magpie provider added once per
// account there), "" where it names none.
func pinOf(p provider.Provider) string {
	for k, v := range p.Headers {
		if http.CanonicalHeaderKey(k) == AccountHeader {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// pinned is whether c names the account st was answered on, as far as
// its X-Magpie-Account header says: a member pinned to another account
// since is that account gone under Stays: Strict, not the same one
// (Anifalak on Discord: a key's member re-pinned from an expired account
// went on with its conversations on the new one). A stick kept before
// the pin was, or a member pinning none, is judged by its key alone.
func (st stick) pinned(c *candidate) bool { return st.pin == "" || pinOf(c.p) == st.pin }

// on is whether c is the key or account st, a conversation kept strictly,
// is on: the same vendor (sameVendor), pinned to the same account.
func (st stick) on(c *candidate) bool { return c.sameVendor(st.who, st.model) && st.pinned(c) }

// goneError is what the agent is told when a conversation a group keeps
// strictly, set to be refused once its key or account is gone
// (provider.Group.NoReroute), comes back to a group without it.
func goneError(group string, a *Affinity) string {
	who := provider.RestShown(a.Last)
	if a.pin != "" {
		who += " (" + AccountHeader + ": " + a.pin + ")"
	}
	return "This conversation stays on " + who + " (Stays: Strict), which is no longer in " + group +
		": switched off, deleted, signed out, taken out of the group, or pinned to another account. magpie doesn't move the conversation to another account, as the group is set to refuse it. Start a new conversation to go on; a new one is routed as usual."
}

// historyID is the hash of how a conversation's history begins: its turns
// up to and through the first that isn't the user's (an answer, a call, a
// reasoning item), the agent's own system or developer messages passed
// over, each read as writeOpening reads it (no cache mark, a content of one
// text part as its text). It names a conversation that has been answered
// at least once, whoever sends it on: two conversations that open with the
// same words differ by what was answered. "" for one with no answer in it.
func historyID(body []byte) string {
	var m struct {
		Messages json.RawMessage `json:"messages"`
		Input    json.RawMessage `json:"input"`
	}
	if decodeJSONView(body, &m) != nil {
		return ""
	}
	// the turns are walked to the opening's end, not listed whole first
	list := m.Messages
	if !hasElements(list) {
		list = m.Input
	}
	if !hasElements(list) {
		return ""
	}
	h := sha256.New()
	w := bufio.NewWriterSize(h, 512)
	n, id := 0, ""
	eachElement(list, func(it []byte) bool {
		var r struct {
			Role string `json:"role"`
		}
		if decodeJSONView(it, &r) != nil {
			return false
		}
		if r.Role == "system" || r.Role == "developer" {
			return true
		}
		if n > 0 {
			w.WriteByte('\n')
		}
		n++
		writeOpening(w, it)
		if r.Role != "user" {
			if n > 1 { // with n 1, a history cut by its client: no opening to name
				w.Flush()
				id = "magpie-history-" + hex.EncodeToString(h.Sum(nil)[:12])
			}
			return false
		}
		return true
	})
	return id
}

// strictOnly leaves of cs, for a conversation kept strictly, the key or
// account cs[at] alone: first as it answered, then its other models a
// group has on it, which a rule may still pick between. Nobody else is
// asked, nor a reset spent elsewhere: its error is the agent's.
func strictOnly(cs []candidate, pl planned, at int) ([]candidate, planned) {
	who, model := cs[at].who(), cs[at].model
	keep := []int{at}
	for i, c := range cs {
		if i != at && c.sameVendor(who, model) {
			keep = append(keep, i)
		}
	}
	out := make([]candidate, 0, len(keep))
	order := make([]Weighed, 0, len(keep))
	for _, i := range keep {
		out = append(out, cs[i])
		if i < len(pl.order) {
			w := pl.order[i]
			w.Turn = false
			order = append(order, w)
		}
	}
	pl.order = order
	pl.held = lessThose(pl.held, func(c *candidate) bool { return !c.sameVendor(who, model) })
	return out, pl
}

// notAmong is what of cs isn't in kept, in cs's order: the candidates
// strictOnly left out.
func notAmong(cs, kept []candidate) []candidate {
	var out []candidate
	for _, c := range cs {
		if !someOf(kept, func(k *candidate) bool {
			return k.who() == c.who() && k.model == c.model && k.effort == c.effort
		}) {
			out = append(out, c)
		}
	}
	return out
}

// stickKey is the conversation a stick is kept for: scope's, by the
// conversation's id, and a Claude Code subagent's apart from its lead's.
// Claude Code sends its session's id with every request of the session,
// its subagents' too, which say only by x-claude-code-agent-id that they
// are one (subagentOf). Under the session's key, a subagent's answer took
// the lead's stick over: the lead's next turn was judged by the cache of
// the subagent's conversation, moved to another account as "no-cache" or
// "cold" or to wherever the subagent had gone, and the lead's whole
// conversation written to that account's cache again (slkassinthehood on
// X: two Pro accounts' 5 hours spent in ten minutes). The lead's key is
// the session's as before, so what is kept of it, and Codex's leadFirst,
// which reads a lead's stick by its thread id, are as they were.
func stickKey(scope string, in http.Header, body []byte) string {
	return stickKeyOf(scope, in, affinityID(in, body))
}

// stickKeyOf is stickKey of a conversation whose affinityID is id.
func stickKeyOf(scope string, in http.Header, id string) string {
	key := scope + "|" + id
	if sub := subOf(in); sub != "" {
		key += "|agent:" + sub
	}
	return key
}

// affine puts first whoever answered the conversation last, while its
// affinity says to keep it there. Its turn is counted in written, the body
// as the agent wrote it, which the turn's folder is read from too
// (dirOf): one parse of a held body serves both (factsOf), where counting
// it in the masked body parsed the conversation a second time, ~27 MB
// more for each 4 MB Codex request in flight. inOrder: the request is to
// a routing group, or a provider's keys or accounts, set to In order,
// whose order the user chose (backToFirst).
func affine(scope, mode string, rotate, spread, inOrder, hoursOver bool, in http.Header, from provider.Protocol, body, written []byte, cs []candidate, pl planned) ([]candidate, planned, *Affinity, string) {
	return affineAt(stickKey(scope, in, body), scope, mode, rotate, spread, inOrder, hoursOver, in, from, written, cs, pl)
}

// affineAt is affine of the conversation stickKey names key.
func affineAt(key, scope, mode string, rotate, spread, inOrder, hoursOver bool, in http.Header, from provider.Protocol, written []byte, cs []candidate, pl planned) ([]candidate, planned, *Affinity, string) {
	a := &Affinity{Mode: mode}
	facts := factsOf(from, written)
	a.Turn, a.Within, a.summed = facts.turn, facts.within, facts.summed
	var st stick
	var had bool
	if mode == provider.AffinityStrict {
		st, had, a.Forked = strictStick(scope, in, key, written)
	} else {
		sticks.Lock()
		st, had = stickOf(key)
		sticks.Unlock()
	}
	if had && time.Since(st.at) > stickKeep {
		had = false
	}
	if had && mode == "" && !a.Within && (reorderedSince(st, cs) || reroutedSince(scope, st, cs)) {
		// the user put the accounts in another order after this
		// conversation's last turn began: the order they chose counts at
		// its next turn, whatever the old answerer cached (Richyisaflower
		// on X: B moved above A, the conversation went on to A); or
		// changed the group's routing (#6708), or put another model ahead
		// of the one it is on (missdeerme on X). Session and Strict, the
		// user's own, and a turn under way keep it
		had = false
	}
	if had {
		a.Last, a.LastTurn, a.At, a.CacheRead, a.CacheWrite = st.rest, st.turn, st.at, st.cacheRead, st.cacheWrite
	}
	at := -1
	if had {
		if at = st.among(cs, func(c *candidate) bool { return mode != provider.AffinityStrict || st.pinned(c) }); at >= 0 {
			a.Last = cs[at].rest // as it goes by now
		}
	}
	switch {
	case mode == provider.AffinityOff:
		a.Why = "off"
	case !had:
		a.Why = "first"
	case at < 0:
		a.Why, a.pin = "gone", st.pin
	case signedOutBehind(pl.order, at):
		// its sign-in is gone (signed_out.go), and another can answer:
		// it would only refuse the conversation, under Strict too, whose
		// next turn ended at its 401 until the account was turned off by
		// hand (gaubeebangeel on X)
		a.Why, a.pin = "gone", st.pin
	case mode == provider.AffinityStrict:
		// whatever it is — resting, all but used up, past its cap
		// (strictKeep) — it is the one asked (#1797)
		a.Why = "strict"
		if !a.Within && backToMain(pl.order, at) {
			// a fallback the user's own Strict keeps the conversation on,
			// the provider ready again: said, not overridden
			m := pl.order[0]
			a.Main = &m
		}
	case pl.order[at].Rest != nil:
		// before "reserve": a kept account that rests is made a reserve
		// for it (keepAtOnce), and the conversation it answered, going
		// to the reserve now, read "reserve", as if the reserve kept it
		// (NiroD721 on X)
		a.Why = "resting"
	case windowBehind(pl.order, at):
		// its window of requests is used up (request_window.go), and one
		// with room leads: it goes there within a turn too, as the next
		// request here would be turned away, and stays there, by its cache,
		// once this one has room again. Before "reserve", as a rest is: its
		// seat is the next one's meanwhile
		a.Why = "window"
	case at < len(pl.order) && pl.order[at].Reserve > 0:
		// held back, its provider's accounts at once taken by those
		// before it (keepAtOnce): asked when they all failed, it keeps no
		// conversation, which goes back to them whatever it cached
		// (01huadalang on Discord: a third ZCode account in use at once
		// had the address banned). Strict, the user's own, keeps it
		a.Why = "reserve"
	case lastBehind(pl.order, at):
		// a Codex account gone onto its credits, which the user set to
		// spend only after everything else (creditsLast): whatever it
		// has cached, the conversation goes to one not on its credits,
		// within a turn too, as that is what the credits would pay for
		a.Why = "credits"
	case !a.Within && busyBehind(pl.order, at):
		// its plugin says the model is busy past the user's BusyLoad,
		// and one that isn't leads: the next turn goes there rather than
		// wait in the vendor's queue (axelburks on Discord). Within a
		// turn it stays, on the reasoning it sealed for the tool loop
		a.Why = "busy"
	case !a.Within && backToMain(pl.order, at):
		// a provider's fallback is its emergency path, not a place a
		// conversation stays: once one of the provider's own keys or
		// accounts is ready again (its rest over, its quota back) the
		// user's next turn goes to it, whatever the fallback has cached
		// (01huadalang on Discord). Within a turn it stays where it is:
		// the turn's tool loop runs on the reasoning the fallback sealed
		// for it, which the provider can't read, and the whole prompt is
		// sent afresh to the provider at the next turn all the same
		a.Why = "main"
	case !a.Within && inOrder && mode == "" && pl.order[at].PlanPeak == nil && backToFirst(cs, pl.order, at, !strings.HasPrefix(scope, provider.GroupPrefix)) && (strings.HasPrefix(scope, provider.GroupPrefix) || cacheHolds(st, cs[at].p)):
		// a group set to In order tries its members in the order the user
		// put them in: a conversation that went to a later member while
		// the first couldn't take it (a 429, a 5xx, a rest) goes back to
		// the first at its next turn once that one is ready, whatever the
		// later one cached, as a provider's fallback gives it back (main).
		// Kept by its cache, a Claude Code session stayed on the later
		// member for good after one failure of the first (yyhhyyyyyy on
		// Discord: an API key first, a Claude subscription second, 8 of 10
		// requests on the subscription). Within a turn it stays, on the
		// reasoning the later member sealed; Stays: Session or Strict,
		// the user's own, keep it where it is. A provider's own keys or
		// accounts routed In order do the same (CryptoSarom on X); only
		// a cache that would keep it is overridden, so one gone cold or
		// never written is still told as that. One the first is ahead of
		// only for its plan's peak hours (peak.go) isn't moved off its
		// cache: sending the whole prompt again to the other plan costs
		// more than the hours save
		a.Why = "order"
	case !a.Within && !inOrder && !rotate && mode == "" && st.stoodIn && backFromStandIn(cs, pl.order, at):
		// a member listed after another, in a group routed Smart or any
		// way but In order (whose order is the list's: backToFirst) or
		// In turn (whose next turn goes round), that took the
		// conversation only as the ones ahead couldn't (a 429, a rest,
		// an allowance used up: standsInFor) gives it back at its next
		// turn once routing puts a member ahead of it first again,
		// whatever it cached: kept by its cache, a Codex session that
		// fell over to the group's backup in an outage stayed on the
		// backup after Codex was back (01huadalang on Discord). One
		// routing put first on its own merits, not standing in, keeps
		// its cache as before; within a turn it stays, and Stays:
		// Session or Strict, the user's own, keep it where it is
		a.Why = "back"
	case !a.Within && hoursOver && !rotate && mode == "" && at > 0:
		// a rule's hours sent the conversation's last turn here, and they
		// are over (RuleHit.Ended; MinglunZhu on X: a cheaper provider at
		// night, the usual one by day): the new turn goes where the group
		// routes it, whatever this one cached, or a conversation begun at
		// night stayed on the night's provider all day by its cache.
		// Within a turn it stays; Stays: Session and Strict, the user's
		// own, keep it where it is
		a.Why = "hours"
	case !a.Within && !rotate && mode == "" && at > 0 && probeLead(&cs[0]) && pl.order[0].fresh():
		// Speed first gives one request in routes.ProbeEvery of those it
		// decides to one not measured lately, and a new turn is one: kept
		// for its cache, an agent's session never had another tried at
		// all, every request after its first kept for its cache or its
		// turn (lileo on Discord, twice). The turn goes to the probe's,
		// sent the conversation afresh; its tool rounds stay on it, and
		// the next turn goes where routing puts first ("measured").
		// Within a turn it stays, and the probe's turn goes to the next
		// request (speedKept); Stays: Session or Strict, the user's own,
		// keep it where it is
		a.Why = "probe"
	case !a.Within && !rotate && mode == "" && at > 0 && st.probed && pl.order[0].fresh() && !pl.order[0].Aside:
		// a probe's turn answered it, so its member is measured now: the
		// turn after goes where routing puts first by speed, as it would
		// have gone but for the probe, not kept on the probe's cache
		a.Why = "measured"
	case at > 0 && pl.order[at].Known && pl.order[at].Used >= provider.SpentShareOf(cs[at].p.Routing) && !pl.order[at].CreditsFirst:
		// all but used up, and put behind another: first still — the
		// one key or account it has (#1016), or every one used up — it
		// doesn't move
		a.Why = "spent"
	case !a.Within && !rotate && mode == "" && at > 0 && pl.order[0].fresh() && !pl.order[0].Aside && weightedAhead(&cs[0], &cs[at]):
		// routed by weight, the one that kept it has run more than
		// weightSlack requests further over its share than the round's
		// pick: the new turn goes to the pick, sent the conversation
		// afresh, or one cached conversation took every request while
		// accounts weighted alike sat idle (gaubeebangeel on X). Within
		// a turn it stays; Stays: Session or Strict, the user's own,
		// keep it where it is
		a.Why = "share"
	case !rotate && mode == "" && at > 0 && st.resummed(a.summed) && pl.order[0].fresh() && !pl.order[0].Aside:
		// its agent compacted the conversation since: of what the vendor
		// cached only the tools and the system prompt are of use still, so
		// moving costs little here, within a turn too. An agent left to work by itself
		// is one turn for hours: in a group whose first model has the
		// smaller context, the conversation went to the larger one when it
		// outgrew the first and never came back, its allowance unused
		// until it expired (Goodwu on Discord). Among ChatGPT accounts it
		// stays on the one it is on (stayCompacted); Stays: Within a turn,
		// Session or Strict, the user's own, keep it where it is
		a.Why = "compaction"
	case mode == provider.AffinitySession:
		a.Why = "session"
	case a.Within:
		a.Why = "turn"
	case rotate && mode == "" && cacheOutlastsTurns(&cs[at].p) && st.cacheRead+st.cacheWrite >= cacheWorth && time.Since(st.at) <= coldAfter(&cs[at].p):
		// In turn sends each message the user sends to the next key, a
		// move costing what the vendor cached. DeepSeek's own API keeps
		// an unused cache for hours, so going round there sent the whole
		// conversation again uncached at every turn while the last key
		// still held it (danuonuo365 on X: the key changed after one
		// turn, inside five minutes, and the cache was lost each time).
		// With Stays on Auto, a DeepSeek conversation stays while its
		// cache is warm and goes round once it is cold; every other
		// vendor, and Within a turn, Session and Off, go round as before
		a.Why = "cache"
	case mode == provider.AffinityTurn, rotate:
		a.Why = "new-turn"
	case st.cacheRead+st.cacheWrite < cacheWorth:
		// what it wrote counts with what it read: the cache a first turn
		// built is there for the next to read
		a.Why = "no-cache"
	case time.Since(st.at) > coldAfter(&cs[at].p) && !st.hour.warm(time.Now()):
		// past what the vendor keeps unread (five minutes, longer at
		// the ChatGPT backend), kept still where the vendor said it
		// keeps enough for an hour (#2302)
		a.Why = "cold"
	default:
		a.Why = "cache"
	}
	switch a.Why {
	case "session", "turn", "cache":
		a.Kept = true
		if a.Why != "cache" || probedOrder(cs) {
			// a new turn kept for its cache is a request Speed first
			// counts, as it may move one ("probe"); a probe's turn that
			// falls on one kept all the same goes to the next
			speedKept(cs)
		}
		if at > 0 {
			weightedKept(&cs[0], &cs[at])
			cs, pl.order = firstTo(cs, at), firstTo(pl.order, at)
		}
		for j := range pl.order {
			pl.order[j].Turn = false // kept, whoever's turn it was
		}
	case "strict":
		a.Kept = true
		speedKept(cs)
		if at > 0 {
			weightedKept(&cs[0], &cs[at])
		}
		cs, pl = strictOnly(cs, pl, at)
	case "new-turn":
		if rotate {
			cs, pl = after(cs, pl, at)
		}
	case "first":
		switch {
		case rotate:
			cs, pl = leastHeld(scope, key, cs, pl, false)
		case (spread || mode == provider.AffinityStrict) && strings.Contains(key, "|agent:"):
			// a subagent goes with its session's account, not to another
			// as a session of its own: under Strict whatever the routing,
			// its compaction included (Claude Code compacts a subagent's
			// conversation under its agent id)
			cs, pl = withLead(key, cs, pl)
		case spread:
			cs, pl, a.Spread = leastHeldAt(scope, key, cs, pl, true)
		}
	}
	if !rotate {
		cs, pl = withSession(scope, key, sessionNamed(in), a, st, had, cs, pl)
	}
	return cs, pl, a, key
}

// backToMain says whether the one that answered last, order[at], is a
// provider's fallback while the provider's own model stands first, ready:
// restLast puts a resting one behind every ready one, so the first is the
// provider's own only when it can take the request. A routing group's
// members are never fallbacks, so its own affinity is as it was.
func backToMain(order []Weighed, at int) bool {
	return at > 0 && at < len(order) && order[at].Fallback && !order[0].Fallback && order[0].fresh()
}

// backToFirst says whether, in a group routed In order, the one ready
// first, order[0], is a member of the group ahead of the member that
// answered last, cs[at]: another member, not another key or account of
// the same one (a provider's keys, a group in the group, keep their own
// affinity). accounts: a provider's own keys or accounts routed In order,
// where the first is another key or account of the provider's own, not a
// fallback. restLast puts a resting one behind every ready one, so the
// first is ready only when it isn't resting.
func backToFirst(cs []candidate, order []Weighed, at int, accounts bool) bool {
	if at <= 0 || at >= len(order) || at >= len(cs) || !order[0].fresh() || order[0].Aside {
		return false
	}
	if accounts {
		return !order[0].Fallback && !order[at].Fallback && cs[0].who() != cs[at].who()
	}
	member := func(i int) string {
		if len(order[i].Via) > 0 {
			return provider.GroupPrefix + order[i].Via[0]
		}
		return cs[i].p.ID + "/" + provider.WithMemberEffort(cs[i].model, cs[i].effort)
	}
	return member(0) != member(at)
}

// backFromStandIn says whether, in a group, the one ready first,
// order[0], is of a member the group lists ahead of the member of the
// one that answered last, cs[at]: not another key or account of the same
// member, nor of one listed after it. restLast puts a resting one behind
// every ready one, so the first is ready only when it isn't resting.
func backFromStandIn(cs []candidate, order []Weighed, at int) bool {
	if at <= 0 || at >= len(order) || at >= len(cs) || !order[0].fresh() || order[0].Aside {
		return false
	}
	return cs[0].place > 0 && cs[0].place < cs[at].place
}

// standsInFor says whether c, which answered, did so standing in for a
// member of its group listed ahead of its own: one of the plan's (cs and
// order, as planned for the request) was resting, or all but used up, as
// it answered. A failure that has a try go on to the next rests the one
// that failed (restAfter), so a member ahead that failed this request is
// resting by then. A member routing put first while the ones ahead of it
// were ready and had room is no stand-in, whatever the order.
//
// cs may be only those with a place (listedAt): nothing is asked of the rest.
func standsInFor(c *candidate, cs []candidate, order []Weighed) bool {
	if c.place <= 1 {
		return false
	}
	for _, o := range cs {
		if o.place <= 0 || o.place >= c.place {
			continue
		}
		if _, resting := o.resting(); resting {
			return true
		}
		for _, w := range order {
			if w.ID == o.rest && w.Model == o.model && w.Fixed == o.effort {
				if !w.fresh() || w.Known && w.Used >= provider.SpentShareOf(o.p.Routing) && !w.CreditsFirst {
					return true
				}
				break
			}
		}
	}
	return false
}

// listedAt is a copy of those of cs that have a place in their group's
// list, for standsInFor to look at once the tries have moved cs about: nil,
// and nothing copied, for a provider asked by its own name.
func listedAt(cs []candidate) []candidate {
	var out []candidate
	for i := range cs {
		if cs[i].place > 0 {
			if out == nil {
				out = make([]candidate, 0, len(cs)-i)
			}
			out = append(out, cs[i])
		}
	}
	return out
}

// heldFor is how long after its last answer a conversation still counts as
// holding the one that answered it: a session whose user is reading or
// typing is still going.
const heldFor = 30 * time.Minute

// leastHeld puts first, for a conversation nobody has answered yet, the
// one in turn that the fewest other conversations in scope are held on
// (#946): in turn counts requests, not conversations, so a second session
// started after the first had sent an even number of them went to the
// model the first was kept on. Of those held on as few, routing's order
// stands. A conversation whose first request is still out counts where it
// was sent (sticks.opening, under key until opened ends it): many started
// at once all went to the one holding the fewest before any of them was
// answered (#1342: 24 requests at once over 5 accounts). A fallback is
// none of those while the provider's own leads (standsIn): held by nobody,
// it was the one held on fewest.
//
// ready is for a conversation kept for the whole session (spreadsSessions):
// it goes only to one routing would put a new conversation on as well —
// not a fallback while the provider's own model leads, nor one used past
// lowShare, which Smart puts behind for new conversations — and routing's
// order is otherwise as it was, its turn marks too.
func leastHeld(scope, key string, cs []candidate, pl planned, ready bool) ([]candidate, planned) {
	cs, pl, _ = leastHeldAt(scope, key, cs, pl, ready)
	return cs, pl
}

// leastHeldAt is leastHeld, which also says how many were ahead of the
// one it put first (0 when it moved none): order[1:n+1] after it, the
// ones a new conversation passed over for the others they are on.
func leastHeldAt(scope, key string, cs []candidate, pl planned, ready bool) ([]candidate, planned, int) {
	if len(cs) < 2 || len(pl.order) < len(cs) {
		return cs, pl, 0
	}
	if strings.HasPrefix(scope, provider.GroupPrefix) {
		if g, ms, ok := provider.FindGroup(scope); ok {
			if pl.grouped { // as it was planned: by the calling key's routing, it may be
				g.Routing = pl.routing
			}
			for _, m := range ms {
				// a group in the group, or a provider routed its own way:
				// its own routing orders its models or keys (#576)
				if len(m.Path) > 1 || ownRouting(m.Provider, g) {
					return cs, pl, 0
				}
			}
		}
	}
	now := time.Now()
	// in turn spreads over the members, each model its own (#946); a
	// session kept whole spreads over what is spent: members on one key
	// or account, drawing on one allowance, are one, and a new
	// conversation stays on the first of them (Dazzle_sys on X: GPT-6.2
	// Sol and GPT-6 Luna on one Codex account, a second session went to
	// Luna)
	member := func(who, model, effort string) string { return who + "/" + provider.WithMemberEffort(model, effort) }
	spent := map[string]string{}
	if ready {
		for _, c := range cs {
			spent[c.who()+"/"+c.model] = c.who() + "/" + spendsOn(&c)
		}
	}
	seatOf := func(who, model, effort string) string {
		if s, ok := spent[who+"/"+model]; ok {
			return s
		}
		return member(who, model, effort)
	}
	behind := spentBehind(cs, now)
	held := map[string]int{}
	sticks.Lock()
	defer sticks.Unlock()
	for _, m := range []map[string]stick{sticks.m, sticks.opening} {
		for k, st := range m {
			if strings.HasPrefix(k, scope+"|") && now.Sub(st.at) <= heldFor && !(ready && strings.Contains(k, "|agent:")) {
				held[seatOf(st.who, st.model, st.effort)]++
			}
		}
	}
	defer func() {
		// counted from now until it is answered or ends
		sticks.opening[key] = stick{rest: cs[0].rest, who: cs[0].who(), model: cs[0].model, effort: cs[0].effort, at: now, pin: pinOf(cs[0].p)}
	}()
	if len(held) == 0 {
		return cs, pl, 0
	}
	seat := func(c candidate) string { return seatOf(c.who(), c.model, c.effort) }
	best := -1
	for i, c := range cs {
		if pl.order[i].Rest != nil || pl.order[i].Aside || standsIn(pl.order, i) || lastBehind(pl.order, i) || busyBehind(pl.order, i) || windowBehind(pl.order, i) || behind[i] || ready && i > 0 && !readyForNew(pl.order, i) {
			continue
		}
		if best < 0 || held[seat(c)] < held[seat(cs[best])] {
			best = i
		}
	}
	if best <= 0 {
		return cs, pl, 0
	}
	cs = append(append([]candidate{cs[best]}, cs[:best]...), cs[best+1:]...)
	pl.order = append(append([]Weighed{pl.order[best]}, pl.order[:best]...), pl.order[best+1:]...)
	if !ready {
		for j := range pl.order {
			pl.order[j].Turn = j == 0
		}
	}
	return cs, pl, best
}

// spendsOn names the part of its key's or account's allowance a
// candidate's model draws on: "" for the whole of it, the model's own
// windows when the account counts the model apart (Opus's own week,
// Antigravity's per-model quota), and the model itself for a free
// OpenRouter model, rate limited on its own.
func spendsOn(c *candidate) string {
	if c.isOpenRouterFree() {
		return c.model
	}
	if c.p.Account == nil {
		return ""
	}
	return allowances(c.p.Account.UsageAgent())[c.p.Account.User].PoolOf(c.windowsModel())
}

// readyForNew says whether order[i], behind order[0], is one routing would
// put a new conversation on: not resting, nor a key for another protocol,
// nor a fallback while the provider's own model leads, nor used past
// lowShare unless it spends its credits first (Weighed.CreditsFirst) or
// is that low on its week alone, which Smart and Use before expiry keep
// with those that have room (Weighed.WeekLow), nor a key nothing is read
// of while one whose allowance is known leads (unreadBehind).
func readyForNew(order []Weighed, i int) bool {
	w := order[i]
	return w.Rest == nil && !w.Aside && !standsIn(order, i) && !(w.Known && w.Used >= lowShare && !w.CreditsFirst && !(w.WeekLow && w.Used < usedShare)) && !lastBehind(order, i) && !busyBehind(order, i) && !windowBehind(order, i) && !unreadBehind(order, i)
}

// unreadBehind says whether order[i] is a key (a relay, an API key: no
// account) that tells nothing of what it has left, while order[0] is one
// whose allowance is known: routing put it behind (Smart and Use before
// expiry keep one not known after those known, Least used first one with
// no share after those with room), as what a subscription has left is
// lost at its reset and a pay-as-you-go key's balance keeps. Spreading
// sessions (leastHeld) took it as one more seat, the one nobody was on, so
// under Stays: Session every other new conversation went to a relay while
// a Codex account had its week to spend (wangtufly on X). Keys alike, none
// read, still spread among themselves, as connor_yang's did.
func unreadBehind(order []Weighed, i int) bool {
	return i > 0 && i < len(order) && order[i].Kind != "account" && !order[i].Known && order[0].Known
}

// standsIn says whether order[i] is a provider's fallback while one of the
// provider's own keys or accounts leads, ready: restLast puts a resting
// one behind every ready one, so a fallback leads only when none of the
// provider's own can take the request. A fallback is the provider's
// emergency path, never a seat a round or a spread goes to: In turn's
// next turn (after) and its new conversation (leastHeld) took it for one
// more key, and sent every other turn to it, with the provider ready
// (01huadalang on Discord, 10-31).
func standsIn(order []Weighed, i int) bool {
	return i < len(order) && order[i].Fallback && !order[0].Fallback
}

// busyBehind says whether order[i] is a model its plugin says is busy
// (Weighed.Busy) while one that isn't leads: restLast put it behind the
// ready ones, and spreading conversations or taking turns never brings
// it forward past them.
func busyBehind(order []Weighed, i int) bool {
	return i > 0 && i < len(order) && order[i].Busy > 0 && order[0].Busy == 0
}

// spentBehind says, of each of cs, whether it has a window used up
// (candidate.full: any of them, the week as much as the five hours) while
// cs[0] has room: behindOthers put it behind every one with room, and
// spreading a conversation or taking a turn never brings it forward past
// them (gaubeebangeel on X: In turn gave an Open Design account its turn
// with its 7 days used up, and Open Design answered it on the wallet).
// Read before a lock is taken: full reads the allowances and Claude's
// limits file.
func spentBehind(cs []candidate, now time.Time) []bool {
	out := make([]bool, len(cs))
	if len(cs) < 2 || cs[0].usedUp(now) {
		return out
	}
	for i := 1; i < len(cs); i++ {
		out[i] = cs[i].usedUp(now)
	}
	return out
}

// lastBehind says whether order[i] is a Codex account on its credits set
// to spend them last (Weighed.CreditsLast) while one that isn't leads:
// restLast put it behind every such one, and spreading a conversation or
// taking a turn never brings it forward past them.
func lastBehind(order []Weighed, i int) bool {
	// and one signed out, behind them all, the same (signedOutBehind)
	return i > 0 && i < len(order) && order[i].CreditsLast && !order[0].CreditsLast || signedOutBehind(order, i)
}

// withLead puts first, for a subagent's conversation nobody has answered
// yet (a key stickKey gave "|agent:"), the key or account its session's
// lead is on, while that one is readyForNew: under spreadsSessions the
// session keeps its account, subagents included, rather than a subagent
// counted as a session of its own and sent to another.
func withLead(key string, cs []candidate, pl planned) ([]candidate, planned) {
	lead, _, _ := strings.Cut(key, "|agent:")
	sticks.Lock()
	st, ok := stickOf(lead)
	sticks.Unlock()
	if !ok || time.Since(st.at) > heldFor || len(pl.order) < len(cs) {
		return cs, pl
	}
	for i := 1; i < len(cs); i++ {
		if cs[i].who() == st.who && cs[i].model == st.model && cs[i].effort == st.effort && readyForNew(pl.order, i) {
			cs = append(append([]candidate{cs[i]}, cs[:i]...), cs[i+1:]...)
			pl.order = append(append([]Weighed{pl.order[i]}, pl.order[:i]...), pl.order[i+1:]...)
			break
		}
	}
	return cs, pl
}

// withSession puts first, for a conversation of a session whose main
// conversation is with another model, the key or account that main
// conversation is on (#5655, jerrychoi; iamnil on Discord): Claude
// Desktop's own Sonnet calls beside an Opus chat (desktop-beside), Claude
// Code's auto mode classifier, a title. A model's conversation is kept
// apart from the session's other models' (scope), so such a call was
// routed as a session of its own: put by leastHeld, or by Smart's order
// once its cache was cold, on the account the fewest others were on, it
// ran the session on two accounts at once, and the second one's 5 hours
// drained on calls the user never made there. One session is billed to
// one account, as a user who picked one in the menu expects, and as the
// vendor sees one client.
//
// The session's main conversation is its largest under another model's
// scope (what its vendor read and wrote of it), answered within heldFor,
// by the session's own id: a subagent (withLead) and a conversation known
// only by its body's hash have none (sessionNamed), since two unrelated
// conversations that open alike share a hash. A main conversation with
// less than cacheWorth kept has no cache to stay for, and goes where its
// own next turn is sent: it leads nothing. It leads only while larger than this
// one's, so the two never take turns following each other. It is
// followed while this conversation isn't held where it is otherwise:
// Stays: Strict, mid-turn on the reasoning one account sealed, or a
// rest, a reserve, credits a fallback routing put first for its own
// reason; and only to one routing would put a new conversation on
// (readyForNew), as the model routing put first. A conversation it moves
// off its own cache writes that once, where the session goes on reading
// it.
func withSession(scope, key string, named bool, a *Affinity, own stick, had bool, cs []candidate, pl planned) ([]candidate, planned) {
	switch a.Why {
	case "first", "gone", "cold", "no-cache", "cache", "session":
	default:
		return cs, pl
	}
	if !named || a.Within && a.Kept || len(cs) < 2 || len(pl.order) < len(cs) || strings.Contains(key, "|agent:") {
		return cs, pl
	}
	id := strings.TrimPrefix(key, scope+"|")
	if id == key || id == "" {
		return cs, pl
	}
	size := 0
	if had {
		size = own.cacheRead + own.cacheWrite
	}
	now := time.Now()
	sticks.Lock()
	defer sticks.Unlock()
	var lead stick
	found := false
	for k, st := range sticks.m {
		if k == key || !strings.HasSuffix(k, "|"+id) || strings.Contains(k, "|agent:") || isNestedStick(k) || now.Sub(st.at) > heldFor {
			continue
		}
		if n := st.cacheRead + st.cacheWrite; n >= cacheWorth && n > size && (!found || n > lead.cacheRead+lead.cacheWrite) {
			lead, found = st, true
		}
	}
	if !found {
		return cs, pl
	}
	// of the model routing put first: in a group, another member on the
	// lead's account is another model, which following never picks
	i := indexOf(cs, func(c *candidate) bool {
		return c.who() == lead.who && c.model == cs[0].model && c.effort == cs[0].effort
	})
	if i < 0 || i > 0 && !readyForNew(pl.order, i) {
		return cs, pl
	}
	if i > 0 {
		cs = append(append([]candidate{cs[i]}, cs[:i]...), cs[i+1:]...)
		pl.order = append(append([]Weighed{pl.order[i]}, pl.order[:i]...), pl.order[i+1:]...)
		for j := range pl.order {
			pl.order[j].Turn = false
		}
		if _, opening := sticks.opening[key]; opening {
			sticks.opening[key] = stick{rest: cs[0].rest, who: cs[0].who(), model: cs[0].model, effort: cs[0].effort, at: now, pin: pinOf(cs[0].p)}
		}
	}
	if a.Kept && i == 0 || !a.Kept && i == 0 && !pl.order[0].fresh() {
		return cs, pl // where it is already
	}
	a.Kept, a.Why, a.LeadModel, a.Spread = false, "lead", lead.model, 0
	return cs, pl
}

// sessionNamed reports whether the request names its session in a header
// (sessionHeaders or X-Magpie-Session), where affinityID would otherwise
// be the hash of how the conversation opens.
func sessionNamed(in http.Header) bool {
	for _, h := range sessionHeaders {
		if sessionIn(in, h) != "" {
			return true
		}
	}
	return strings.TrimSpace(in.Get(SessionHeader)) != ""
}

// spreadsSessions says whether new conversations kept for the whole
// session (Stays: Session or Strict) go to the key, account or member the
// fewest others are on (leastHeld), under a routing that picks by what
// each has left: Smart, Least used first, Use before expiry. Several sessions
// started side by side then each keep an account of their own until its
// allowance runs out, as a user picking the mode with several accounts
// expects (connor_yang on Discord: three sessions on two of three
// accounts). In order, By weight, Free first, Speed first, Cheapest,
// Free, then cheapest, Small context first, Manual and a plugin's routing
// pick for their own reasons, and keep their order; In turn spreads on
// its own.
func spreadsSessions(mode, routing string) bool {
	if mode != provider.AffinitySession && mode != provider.AffinityStrict {
		return false
	}
	switch routingOf(routing) {
	case "", provider.LeastUsed, provider.Pace:
		return true
	}
	return false
}

// after puts first the one after cs[at], round from the end, that isn't
// resting, nor a fallback while the provider's own leads (standsIn), nor
// used up while cs[0] has room (spentBehind).
func after(cs []candidate, pl planned, at int) ([]candidate, planned) {
	behind := spentBehind(cs, time.Now())
	for d := 1; d < len(cs); d++ {
		i := (at + d) % len(cs)
		if pl.order[i].Rest != nil || pl.order[i].Aside || standsIn(pl.order, i) || lastBehind(pl.order, i) || busyBehind(pl.order, i) || windowBehind(pl.order, i) || behind[i] {
			continue // a turn goes round the keys routed over only
		}
		if i > 0 {
			cs = append(append([]candidate{cs[i]}, cs[:i]...), cs[i+1:]...)
			pl.order = append(append([]Weighed{pl.order[i]}, pl.order[:i]...), pl.order[i+1:]...)
		}
		for j := range pl.order {
			pl.order[j].Turn = j == 0 // its turn after the last's, not by the count
		}
		break
	}
	return cs, pl
}

// answered remembers who answered a conversation, and what it read from
// the vendor's cache and wrote to it doing so — u. A vendor that keeps a
// prompt cached without reporting it — OpenAI's automatic prefix cache,
// Gemini — says neither of a turn that read none: what its cache holds
// then is the prompt that turn was sent, and that stands for the write, so
// the next turn stays to read it rather than moving as no-cache and
// building it afresh elsewhere. A reply that reports no usage at all
// (Input 0) counts as no cache, as it did.
func answered(key string, c *candidate, turn int, u Usage) {
	answeredStanding(key, c, turn, u, false, false, time.Now(), 0)
}

// answeredStanding is answered, with whether c stood in for a member
// listed ahead of its own (standsInFor), whether the request was within a
// turn (Affinity.Within), which a probe's mark lasts through, and when it
// was asked: the turn's beginning (stick.placed), unless within one c has
// answered already, and which compaction it goes on from (summedOf), 0 for
// none: a side question that holds none of the conversation leaves what it
// was as it was.
func answeredStanding(key string, c *candidate, turn int, u Usage, stoodIn, within bool, asked time.Time, summed uint64) {
	probed := probeLead(c)
	cacheRead, cacheWrite := u.CacheRead, u.CacheWrite
	if cacheRead == 0 && cacheWrite == 0 {
		cacheWrite = u.Input
	}
	now := time.Now()
	sticks.Lock()
	var hour hourCache
	st, had := sticks.m[key]
	if summed == 0 {
		summed = notSummed
		if had {
			summed = st.summed
		}
	}
	if had && st.who == c.who() && st.model == c.model {
		hour = st.hour // a cache is the account's, of the model
		// a stand-in that answers the conversation on is a stand-in
		// still: the member it stood in for, back and put behind it
		// meanwhile by routing, is given it once routing puts it first
		stoodIn = stoodIn || st.stoodIn
		// a probe's turn's tool rounds are the probe's still
		probed = probed || within && st.probed
		if within {
			asked = st.placed()
		}
	}
	hour = hour.after(u, now)
	keepStick(key, stick{rest: c.rest, who: c.who(), model: c.model, effort: c.effort, turn: turn, at: now, cacheRead: cacheRead, cacheWrite: cacheWrite, hour: hour, stoodIn: stoodIn, probed: probed, pin: pinOf(c.p), turnFor: max(now.Sub(asked), 0), summed: summed,
		moved: had && (st.moved || !c.sameVendor(st.who, st.model)), mixed: had && st.mixed}, now)
	delete(sticks.opening, key)
	sticks.Unlock()
	noteSticks()
}

// unanswered forgets that c answered a conversation, when its reply to it
// broke off (#733): the agent's retry goes by routing again, not back to
// the one that just failed it. The account alone is enough: affine's
// widest match keeps a conversation on an account whose answerer's model
// has since left the group, so a stick that only matched by its model
// would leave the next request kept on the account that just broke off.
// opened ends a request's part in leastHeld's count of conversations being
// opened, however it ended.
func opened(key string) {
	sticks.Lock()
	delete(sticks.opening, key)
	sticks.Unlock()
}

func unanswered(key string, c *candidate) {
	sticks.Lock()
	st, ok := stickOf(key)
	ok = ok && c.sameVendor(st.who, st.model)
	if ok {
		delete(sticks.m, key)
	}
	sticks.Unlock()
	if ok {
		noteSticks()
	}
}

// foreignReasoning is how a vendor refuses reasoning another account (or
// organization, or vendor) sealed: OpenAI's "The encrypted content for
// item rs_… could not be verified", invalid_encrypted_content, and for a
// web search another ChatGPT account ran "Encrypted content could not be
// decrypted or parsed." (#3887); xAI's
// (Grok's API and a SuperGrok account alike) "Could not decrypt the
// provided encrypted_content. Ensure the value is the unmodified
// encrypted_content from a previous response."; Azure's (through a relay
// in front of a deployment, snowshadow) "invalid encrypted summary",
// which names no item and spells it with spaces; xAI's compaction-blob
// refusal, as a key relay that proxies Grok hands it back for the
// reasoning item Codex writes with "content": null beside its
// encrypted_content (zminds #4412) — "Could not decode the compaction
// blob", which names no item and says nothing of encrypted content,
// where the #3392 shaping (xaiBody's) never runs because the relay's
// host isn't api.x.ai. Azure's next resource also says an item was created
// under a different Azure OpenAI resource; masking may replace Azure with ***.
// OpenAI-compatible Responses relays also reject foreign reasoning with
// "invalid encrypted reasoning" (#10206) or "encrypted reasoning was created
// for a different account or provider" (#10212). Mistral, which seals
// none of its own, refuses every seal: "Reasoning items with
// encrypted_content are not supported" (jtbbtnt54249 on X); its own API is
// sent none (mistralPlainReasoning), a relay in front of it is asked again.
var foreignReasoning = lazyre.New(`(?i)invalid_encrypted_content|reasoning[ _]items[ _]with[ _]encrypted[ _]content[ _]are[ _]not[ _]supported|invalid[ _]encrypted[ _](summary|content|reasoning)|encrypted[ _]content.{0,80}could not be (verified|decrypted)|could not (decrypt|verify).{0,40}encrypted[ _]content|encrypted[ _]reasoning.{0,80}created[ _]for[ _]a[ _]different[ _](account|provider|organization)|could not (decode|decrypt).{0,20}compaction[ _]blob|requested[ _]item.{0,80}created[ _]under[ _]a[ _]different[ _](azure|\*\*\*)[ _]openai[ _]resource`)

// refusedSeals remembers, per conversation and the key or account that
// refused it, what another one sealed: its reasoning, and the sealed copy
// output token replay keeps of each message, call and web search (#3887).
// Codex hands every earlier turn's items back on each request, so once a
// conversation has moved, what was sealed before it moved is left out of
// its later requests there up front, rather than refused and asked again
// each turn. What the one it moved to sealed itself still goes along, for
// its cache and its train of thought, and so does what it sealed before,
// when the conversation comes back to it (sealedWho).
var refusedSeals = struct {
	sync.Mutex
	m     map[string]sealsRefused // scope|conversation|who → what it refused
	bound mapBound                // when m is trimmed (trimMap)
}{m: map[string]sealsRefused{}}

type sealsRefused struct {
	at   time.Time
	used time.Time // when a request last went by it (lastUsed)
	conv string    // the conversation, whose turn under way keeps it (keepRefused)
	// seals is never written once it is here: a request reads it with
	// refusedSeals' lock let go, as another of the same conversation is
	// refused some more (noteRefused puts a new one in its place)
	seals map[[sha256.Size]byte]bool
}

// A conversation's refused seals are its caller's own bytes, so they are
// kept up to a number: refusedSealsMost of one conversation, more than any
// carries, and refusedSealsKept of all of them. One that is let go is
// refused, and left out of the retry, once more.
const (
	refusedSealsMost = 1 << 14
	refusedSealsKept = 1 << 19
)

// sealedItem is what's read of an input item to tell what it has sealed.
type sealedItem struct {
	Type    string          `json:"type"`
	Enc     string          `json:"encrypted_content"`
	Content json.RawMessage `json:"content"`
}

// sealedKinds are the input items a vendor seals for itself: its
// reasoning, and the compaction a conversation's earlier turns were
// folded into (OpenAI's, when Codex compacts on its own models; magpie's
// own is text by the time a request is sent). Refused, they go whole;
// any other item loses its sealed copy alone (withoutItemSeal).
var sealedKinds = map[string]bool{"reasoning": true, "compaction": true, "compaction_summary": true, "context_compaction": true}

var compactionKinds = []string{"compaction", "compaction_summary"}

// sealedCompactionKinds are the compactions Codex keeps a seal on
// (keepsSeal), what withoutRefusedCompaction takes out.
var sealedCompactionKinds = append(slices.Clone(compactionKinds), "context_compaction")

// seals are what is sealed (encrypted_content) in a Responses request's
// input, item by item (including sealed parts inside agent_message items).
func seals(body []byte) [][sha256.Size]byte {
	var q struct {
		Input []sealedItem `json:"input"`
	}
	if decodeJSON(body, &q) != nil {
		return nil
	}
	var out [][sha256.Size]byte
	for _, it := range q.Input {
		if it.Enc != "" {
			out = append(out, sha256.Sum256([]byte(it.Enc)))
		}
		if it.Type == "agent_message" {
			for _, content := range elementsOf(trimJSON(it.Content)) {
				var part struct {
					Type             string `json:"type"`
					EncryptedContent string `json:"encrypted_content"`
				}
				if decodeJSON(content, &part) == nil && part.Type == "encrypted_content" && part.EncryptedContent != "" {
					out = append(out, sha256.Sum256([]byte(part.EncryptedContent)))
				}
			}
		}
	}
	return out
}

// refused notes, in the conversation key names, that who turned away the
// seals taken out of sent, the request it refused, to make left, the one
// asked in its place.
func refused(key, who string, sent, left []byte) {
	kept := map[[sha256.Size]byte]bool{}
	for _, s := range seals(left) {
		kept[s] = true
	}
	noteRefused(key, who, slices.DeleteFunc(seals(sent), func(s [sha256.Size]byte) bool { return kept[s] }))
}

// noteRefused notes that who turned away the sealed items of these hashes
// in the conversation key.
func noteRefused(key, who string, ss [][sha256.Size]byte) {
	if len(ss) == 0 {
		return
	}
	now := time.Now()
	refusedSeals.Lock()
	defer refusedSeals.Unlock()
	k := key + "|" + who
	r := refusedSeals.m[k]
	// this request's first, the last of them if not all: they are what the
	// conversation's next one carries
	seals := make(map[[sha256.Size]byte]bool, min(len(r.seals)+len(ss), refusedSealsMost))
	for _, s := range ss[max(0, len(ss)-refusedSealsMost):] {
		seals[s] = true
	}
	for s := range r.seals {
		if len(seals) >= refusedSealsMost {
			break
		}
		seals[s] = true
	}
	r.seals, r.at, r.conv = seals, now, key
	keepRefused(k, r, now)
	trimSeals(k)
}

// trimSeals lets go of the conversations longest unused but k till no more
// than refusedSealsKept seals are remembered. Called with refusedSeals'
// lock held.
func trimSeals(k string) {
	n := 0
	for _, r := range refusedSeals.m {
		n += len(r.seals)
	}
	if n <= refusedSealsKept {
		return
	}
	others := slices.SortedFunc(maps.Keys(refusedSeals.m), func(a, b string) int {
		return refusedSeals.m[a].lastUsed().Compare(refusedSeals.m[b].lastUsed())
	})
	for _, o := range others {
		if n <= refusedSealsKept {
			return
		}
		if o != k {
			n -= len(refusedSeals.m[o].seals)
			delete(refusedSeals.m, o)
		}
	}
}

// withoutRefused takes out of a Responses request what who already
// refused in this conversation: sealed reasoning and compactions whole,
// any other item's sealed copy alone; the rest stays as it is.
func withoutRefused(key, who string, body []byte) ([]byte, bool) {
	k := key + "|" + who
	refusedSeals.Lock()
	r, ok := refusedSeals.m[k]
	if ok && time.Since(r.at) > stickKeep {
		delete(refusedSeals.m, k)
		ok = false
	}
	if ok {
		keepRefused(k, r, time.Now())
	}
	refusedSeals.Unlock()
	if !ok {
		return nil, false
	}
	return withoutTheseSeals(body, r.seals)
}

// withoutTheseSeals takes the items sealed as in gone out of a Responses
// request, as withoutRefused does.
func withoutTheseSeals(body []byte, gone map[[sha256.Size]byte]bool) ([]byte, bool) {
	var q map[string]json.RawMessage
	if decodeJSONView(body, &q) != nil {
		return nil, false
	}
	items, isList := inputList(q["input"])
	if !isList {
		return nil, false
	}
	kept, changed := items[:0:0], false
	for _, it := range items {
		var t sealedItem
		if decodeJSONView(it, &t) == nil {
			if t.Enc != "" && gone[sha256.Sum256([]byte(t.Enc))] {
				if sealedKinds[t.Type] {
					changed = true
					continue
				}
				if b, ok := withoutItemSeal(it); ok {
					it, changed = b, true
				}
			}
			if t.Type == "agent_message" {
				if b, ok := withoutSealedAgentMessage(it, func(c string) bool {
					return gone[sha256.Sum256([]byte(c))]
				}); ok {
					it, changed = b, true
				}
			}
		}
		kept = append(kept, it)
	}
	if !changed {
		return nil, false
	}
	q["input"], _ = json.Marshal(kept)
	b, err := marshalJSON(q)
	return b, err == nil
}

// sealedWho remembers who sealed each sealed item magpie has seen a
// conversation carry: the key or account (candidate.vendor) whose reply
// it came in. A conversation that moves comes back to an account with
// that account's own seals in it beside another's, and only the other's
// are what it refuses (@WestLinkin on X: Hermes on three ChatGPT
// accounts in turn, its cache read from the opening alone each time a
// conversation came back, as everything sealed was left out, the
// account's own too). A carried seal is noted as its reply comes
// (carryReasoning); a Responses client's, when the next request of the
// conversation carries it, by who answered that conversation last
// (attributeSeals). One not known is anybody's, so it goes when refused.
var sealedWho = struct {
	sync.Mutex
	m map[[sha256.Size]byte]sealing
}{m: map[[sha256.Size]byte]sealing{}}

type sealing struct {
	who string
	at  time.Time
}

// sealedWhoMost bounds sealedWho: past it, those not seen for stickKeep go,
// then any.
const sealedWhoMost = 1 << 16

// noteSealed notes that who sealed ss; a seal already known keeps its
// sealer, and is seen again now.
func noteSealed(who string, ss [][sha256.Size]byte) {
	if who == "" || len(ss) == 0 {
		return
	}
	now := time.Now()
	sealedWho.Lock()
	defer sealedWho.Unlock()
	for _, h := range ss {
		sg, ok := sealedWho.m[h]
		if !ok {
			sg.who = who
		}
		sg.at = now
		sealedWho.m[h] = sg
	}
	if len(sealedWho.m) <= sealedWhoMost {
		return
	}
	for h, sg := range sealedWho.m {
		if now.Sub(sg.at) > stickKeep {
			delete(sealedWho.m, h)
		}
	}
	for h := range sealedWho.m {
		if len(sealedWho.m) <= sealedWhoMost*3/4 {
			break
		}
		delete(sealedWho.m, h)
	}
}

// othersSeals is ss without what who is known to have sealed: what
// another sealed, or nobody known.
func othersSeals(who string, ss [][sha256.Size]byte) [][sha256.Size]byte {
	sealedWho.Lock()
	defer sealedWho.Unlock()
	return slices.DeleteFunc(slices.Clone(ss), func(h [sha256.Size]byte) bool {
		sg, ok := sealedWho.m[h]
		return ok && sg.who == who
	})
}

// attributeSeals notes, of a Responses request in the conversation key,
// the seals not known yet as sealed by who answered the conversation
// last, of cands: they came in its reply. Of one that moved before
// magpie started (stick.mixed), those before that reply may be another's,
// and stay unknown. Only a conversation more than one key or account may
// answer is read for them.
func attributeSeals(key string, cands []candidate, body []byte) {
	if len(cands) < 2 || !bodyHas(body, "encrypted_content") {
		return
	}
	sticks.Lock()
	st, ok := stickOf(key)
	sticks.Unlock()
	if !ok {
		return
	}
	i := indexOf(cands, func(c *candidate) bool { return c.who() == st.who && c.model == st.model })
	if i < 0 {
		i = indexOf(cands, func(c *candidate) bool { return c.who() == st.who })
	}
	if i < 0 {
		return
	}
	if st.mixed {
		body = lastReply(body)
	}
	noteSealed(cands[i].vendor(), seals(body))
}

// lastReply is a Responses request with no input but the reply it goes on
// from: the items the model gave last, before what the agent answered them
// with.
func lastReply(body []byte) []byte {
	given := func(it gjson.Result) bool {
		switch kind := it.Get("type").String(); kind {
		case "", "message":
			return it.Get("role").String() == "assistant"
		case "agent_message":
			return false
		default:
			return !strings.HasSuffix(kind, "_output")
		}
	}
	items := topGet(body, "input").Array()
	end := len(items)
	for end > 0 && !given(items[end-1]) {
		end--
	}
	b := []byte(`{"input":[`)
	start := end
	for start > 0 && given(items[start-1]) {
		start--
	}
	for i, it := range items[start:end] {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(b, it.Raw...)
	}
	return append(b, "]}"...)
}

// refuseOthers notes, when who refused sent in the conversation key as
// sealed elsewhere, what withoutSeals would take out of it that who
// didn't seal itself, as refused there; true when there was any, for
// sent to be asked again without it (withoutRefused) and the account's
// own seals still in, for its cache and its train of thought; all, when
// that was all withoutSeals takes out, so asking without every seal
// would ask the same again.
func refuseOthers(key, who string, sent []byte) (any, all bool) {
	out := sealsOut(sent)
	ss := othersSeals(who, out)
	noteRefused(key, who, ss)
	return len(ss) > 0, len(ss) > 0 && len(ss) == len(out)
}

// sealsOut are the seals withoutSeals would take out of sent.
func sealsOut(sent []byte) [][sha256.Size]byte {
	left, ok := withoutSeals(sent)
	if !ok {
		return nil
	}
	kept := map[[sha256.Size]byte]bool{}
	for _, h := range seals(left) {
		kept[h] = true
	}
	return slices.DeleteFunc(seals(sent), func(h [sha256.Size]byte) bool { return kept[h] })
}

// foreignSeals are the seals to leave out of sent, a request from a client
// of from in the conversation key, when who turned it away without saying
// why (unnamedRefusal): each that who isn't known to have sealed. There are
// none unless the conversation is known to carry another's: one whose
// sealer is known (sealedWho), or one of a conversation others answered
// too before magpie started (stick.mixed).
func foreignSeals(key, who string, from provider.Protocol, sent []byte) map[[sha256.Size]byte]bool {
	ss := sealsOut
	if from != provider.Responses {
		ss = func(sent []byte) [][sha256.Size]byte { return carriedSeals(from, sent) }
	}
	out := map[[sha256.Size]byte]bool{}
	for _, h := range othersSeals(who, ss(sent)) {
		out[h] = true
	}
	if len(out) == 0 {
		return nil
	}
	sticks.Lock()
	st, ok := stickOf(key)
	sticks.Unlock()
	if ok && st.mixed {
		return out
	}
	sealedWho.Lock()
	defer sealedWho.Unlock()
	for h := range out {
		if _, known := sealedWho.m[h]; known {
			return out
		}
	}
	return nil
}

// withoutSeals takes out of a Responses request's input what is sealed,
// but a compaction, for one that can't read what another account sealed:
// the sealed reasoning, the model's private notes to itself, the sealed
// copy output token replay keeps of each item answered, a message, a call
// or a web search (#3887, hheei: the reasoning alone went, and the web
// search another ChatGPT account ran was refused again), and sealed
// agent_message MESSAGE items (#7830, leaving NEW_TASK intact). What was
// said and done stays.
func withoutSeals(body []byte) ([]byte, bool) {
	var q map[string]json.RawMessage
	if decodeJSONView(body, &q) != nil {
		return nil, false
	}
	items, isList := inputList(q["input"])
	if !isList {
		return nil, false
	}
	kept, changed := items[:0:0], false
	for _, it := range items {
		var t struct {
			Type string `json:"type"`
		}
		if decodeJSONView(it, &t) == nil && t.Type == "reasoning" {
			changed = true
			continue
		}
		if b, ok := withoutItemSeal(it); ok {
			it, changed = b, true
		}
		if t.Type == "agent_message" {
			if b, ok := withoutSealedAgentMessage(it, nil); ok {
				it, changed = b, true
			}
		}
		kept = append(kept, it)
	}
	if !changed {
		return nil, false
	}
	q["input"], _ = json.Marshal(kept)
	b, err := marshalJSON(q)
	return b, err == nil
}

// withoutItemSeal is an input item without its sealed copy
// (encrypted_content), every other byte as it came; false for one with
// nothing sealed, and for reasoning and a compaction (keepsSeal), whose
// seal is all there is of them.
func withoutItemSeal(it []byte) ([]byte, bool) {
	if keepsSeal[string(memberOrNil(it, "type"))] {
		return nil, false
	}
	if s, ok := stringBytes(memberOrNil(it, "encrypted_content")); !ok || len(s) == 0 {
		return nil, false
	}
	return withoutTopMember(it, "encrypted_content"), true
}

// withoutCompaction takes out of a Responses request's input the sealed
// compaction of its earlier turns — OpenAI's, which no other vendor or
// account can read (waroy: Grok's "Could not decrypt the provided
// encrypted_content" with the reasoning already gone). What the turns
// since said and did stays; the summary of those before goes.
func withoutCompaction(body []byte) ([]byte, bool) {
	return withoutCompactionOf(body, compactionKinds)
}

// withoutRefusedCompaction is withoutCompaction for a request refused
// for what it has sealed: a context_compaction goes too, which
// withoutSeals leaves as a compaction (keepsSeal), so a conversation
// holding one was refused to the end (#3934).
func withoutRefusedCompaction(body []byte) ([]byte, bool) {
	return withoutCompactionOf(body, sealedCompactionKinds)
}

func withoutCompactionOf(body []byte, kinds []string) ([]byte, bool) {
	var q struct {
		Input []sealedItem `json:"input"`
	}
	if decodeJSON(body, &q) != nil {
		return nil, false
	}
	for _, it := range q.Input {
		if slices.Contains(kinds, it.Type) && it.Enc != "" {
			return withoutKinds(body, kinds...)
		}
	}
	return nil, false
}

// overflowLearned remembers, per conversation and the provider's model
// that refused it, how large the request was when the model answered it
// too long (#3453: a rule sent every request of a conversation to a
// member whose bridge refused it as too long; another member answered,
// and the next request tried the first all over again — twice within one
// turn). An overflow says nothing is wrong with the account — the
// request was too long for the model — so nobody rests, and the memory
// is the conversation's, not the member's: another conversation, or a
// key or account of the model on it, goes to it as before. The next
// request of the same conversation, grown or unchanged, is refused the
// same way, the fallback each time spending the member's answer and the
// agent's wait.
var overflowLearned = struct {
	sync.Mutex
	m     map[string]map[string]refusedLong // conversation → provider\x00model → what it refused
	bound mapBound                          // when m is trimmed (trimMap)
}{m: map[string]map[string]refusedLong{}}

// refusedLong is a request a conversation's member refused as too long:
// its own bytes as they came, at the time it was refused. A conversation
// only grows — so what is remembered holds — until its agent compacts
// it, and one smaller than what was refused may hold now — so what is
// remembered yields.
type refusedLong struct {
	at    time.Time
	used  time.Time // when a request last went by it (keepOverflow)
	bytes int
}

// noteOverflow remembers that c's model refused this conversation as too
// long at size bytes.
func noteOverflow(key string, c *candidate, size int) {
	now := time.Now()
	overflowLearned.Lock()
	defer overflowLearned.Unlock()
	m := overflowLearned.m[key]
	if m == nil {
		m = map[string]refusedLong{}
	}
	m[c.p.ID+"\x00"+c.model] = refusedLong{at: now, bytes: size}
	keepOverflow(key, m, now)
}

// forgetOverflow drops what was remembered of c's model refusing this
// conversation: it has just answered it, whatever its size — the bridge
// that refused it a moment ago may take it now.
func forgetOverflow(key string, c *candidate) {
	overflowLearned.Lock()
	defer overflowLearned.Unlock()
	m := overflowLearned.m[key]
	if m == nil {
		return
	}
	delete(m, c.p.ID+"\x00"+c.model)
	if len(m) == 0 {
		delete(overflowLearned.m, key)
	}
}

// behindOverflow puts, of cs, the members whose models refused this very
// conversation as too long at no more than size — what it is now, or has
// grown to since — behind the others, so the member that answered last
// is asked first instead (#3453). The rule that sends the turn to one of
// them has been heard (ruleOver has run); the member is still asked when
// every other member has failed: it is put behind, not out, and when it
// answers the memory of its refusal is dropped. A request smaller than
// what was refused — the agent has compacted the conversation — leaves
// the member where it was.
func behindOverflow(key string, cs []candidate, pl planned, size int) ([]candidate, planned) {
	if len(cs) < 2 || len(pl.order) != len(cs) {
		return cs, pl
	}
	// the conversation's map is read under the lock: another request of
	// the same conversation may be noting or forgetting in it at once
	overflowLearned.Lock()
	noted := overflowLearned.m[key]
	var behind, ready []candidate
	var behindW, readyW []Weighed
	for i, c := range cs {
		if r, ok := noted[c.p.ID+"\x00"+c.model]; ok && size >= r.bytes {
			behind, behindW = append(behind, c), append(behindW, pl.order[i])
			continue
		}
		ready, readyW = append(ready, c), append(readyW, pl.order[i])
	}
	if noted != nil {
		keepOverflow(key, noted, time.Now())
	}
	overflowLearned.Unlock()
	if len(behind) == 0 || len(ready) == 0 {
		return cs, pl
	}
	pl.order = append(readyW, behindW...)
	return append(ready, behind...), pl
}

// withoutKinds is a Responses request without its input items of these
// types.
func withoutKinds(body []byte, kinds ...string) ([]byte, bool) {
	var q map[string]json.RawMessage
	if decodeJSONView(body, &q) != nil {
		return nil, false
	}
	items, isList := inputList(q["input"])
	if !isList {
		return nil, false
	}
	kept := items[:0:0]
	for _, it := range items {
		var t struct {
			Type string `json:"type"`
		}
		if decodeJSONView(it, &t) == nil && slices.Contains(kinds, t.Type) {
			continue
		}
		kept = append(kept, it)
	}
	if len(kept) == len(items) {
		return nil, false
	}
	q["input"], _ = json.Marshal(kept)
	b, err := marshalJSON(q)
	return b, err == nil
}

// keptAgain says whether c, having failed through hw, is asked once more
// after a moment before the request moves on, and how long that moment is:
// c is the key or account (and model) the conversation was kept on for
// what its vendor cached of it (aff.Kept: Stays Auto with a warm cache,
// Session, or within a turn), not asked again so already (asked), and the
// failure is one that may be gone a moment later (busy: overloaded, a 5xx
// that says nothing of quota, timed out) and not a rate limit, which rests
// and moves as before. Moved at once, the next one is sent the whole
// conversation uncached, and within a turn may refuse the reasoning the
// first sealed; a moment's wait costs far less. Strict needs none of it:
// its one is the last left, asked again as the last one is.
func keptAgain(aff *Affinity, c *candidate, hw *holdWriter, asked bool) (time.Duration, bool) {
	if asked || aff == nil || !aff.Kept || aff.Why == "strict" || c.rest != aff.Last || c.retryInPlaceOff() {
		return 0, false
	}
	if !hw.failed() || hw.turnedAway || hw.refused || hw.code() == http.StatusTooManyRequests || !busy(hw.code(), hw.errBody()) {
		return 0, false
	}
	// nor once the user's rules ask nothing again in place (#10287)
	return hw.retryRules().asksAgain(hw.code(), hw.header, hw.errBody(), 0, func(n int) (time.Duration, bool) {
		return passing(hw.code(), hw.header, hw.errBody(), n)
	})
}

// staysWithin keeps a tool-result request on the account holding its turn
// while its lane is full (#9058). QueueWait still bounds that wait; a new
// turn or a candidate reached after a failure gives way as before, but for
// a conversation that goes on from a plain summary (stayCompacted).
func staysWithin(aff *Affinity, c *candidate) bool {
	return aff != nil && aff.Kept && (aff.Within || aff.compacted) && c.rest == aff.Last
}

// cacheHolds says whether what the conversation has cached would keep it
// where it is: enough written or read (cacheWorth), and not gone cold
// (coldAfter, or kept for an hour: #2302). The "no-cache" and "cold"
// cases of affine read the same.
func cacheHolds(st stick, p provider.Provider) bool {
	return st.cacheRead+st.cacheWrite >= cacheWorth && (time.Since(st.at) <= coldAfter(&p) || st.hour.warm(time.Now()))
}

// reroutedSince says whether the user changed what answers the group
// scope is after the conversation's last turn began: its routing
// (Group.RoutedAt, #6708), or, for the member it is on, what is listed
// ahead of it, in the group or in one in it (candidate.rerouted). The new
// choice counts at its next turn, as a reorder does. An edit that puts
// nothing ahead of that member isn't one: its cache is kept.
func reroutedSince(scope string, st stick, cs []candidate) bool {
	gid, ok := strings.CutPrefix(scope, provider.GroupPrefix)
	if !ok {
		return false
	}
	if st.placed().Before(provider.GroupRoutedAt(gid)) {
		return true
	}
	i := st.among(cs, func(*candidate) bool { return true })
	return i >= 0 && st.placed().Before(cs[i].rerouted)
}

// reorderedSince: the user changed the order of the accounts of the
// provider that last answered st after that turn began. Only that
// provider's reorder counts: one of another provider's moves no
// conversation here.
func reorderedSince(st stick, cs []candidate) bool {
	for _, c := range cs {
		if c.who() == st.who {
			return st.placed().Before(provider.ReorderedAt(c.p.ID))
		}
	}
	return false
}
