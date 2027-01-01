package provider

// The last allowance each account reported, kept on disk, so a vendor
// turning the usage endpoint away for a while (Anthropic's 429s) or not
// answering shows what was last read, not an error — across restarts too.
// A reading that comes back replaces it at once.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
)

var lastQuotas lastQuotasT

type lastQuotasT struct {
	sync.Mutex
	m      map[string]lastQuota // provider/user
	loaded bool
}

type lastQuota struct {
	At time.Time         `json:"at"`
	Q  SubscriptionQuota `json:"quota"`
	// what the windows' json leaves out, for routing
	Spans []lastWindow `json:"spans,omitempty"`
}

type lastWindow struct {
	Span  time.Duration `json:"span,omitempty"`
	Model string        `json:"model,omitempty"`
	Aside bool          `json:"aside,omitempty"`
	// the models a plugin's window counts, or those it doesn't: agy-cli's
	// pools ("Claude & GPT"), so one is kept and read back as it was told
	Models    []string `json:"models,omitempty"`
	NotModels []string `json:"notModels,omitempty"`
	Part      float64  `json:"part,omitempty"` // QuotaWindow.part
}

func lastQuotasPath() string { return filepath.Join(filepath.Dir(Path()), "quotas.json") }

// passing is an error that says nothing about the account: the vendor
// rate limiting, failing or out of reach, or a Claude account's usage not
// read this time (errClaudeNotAsked, errClaudeSaved), or one a setup-token
// can't read at all (errClaudeSetupToken). A sign-in gone bad
// is not one. agy-cli reads its quota through agy alone and says three of
// its own: agy isn't run while its sign-in is due to be renewed (an hour
// after agy last ran), agy is still reading past magpie's wait, and agy's
// read ran out of time and is asked again (usage.mjs's DUE_FOR_RENEWAL,
// STILL_READING and its timeouts). Its quota showed nothing at all an
// hour after a chat (punk2sang on X). A connection the path dropped is
// out of reach in Go's words too: "server closed idle connection" (one
// closed as it was dialled, before the request went out), a broken pipe,
// "transport connection broken". A lost network is read in each
// system's words: Windows refuses with "connectex: … actively refused
// it" (#5341) and closes a reset with "wsarecv: An existing connection
// was forcibly closed by the remote host.", which carries no WSA code
// for ECONN[A-Z]+ to find; neither matched, so the row lost its last
// reading there. Their siblings are read on both too: a connection
// aborted ("software caused connection abort", Windows' "connection was
// aborted by the software in your host machine"), a host out of reach
// ("no route to host", Windows' "unreachable network" and "unreachable
// host"), and Windows' connect timeout ("did not properly respond after
// a period of time"), which is "connection timed out" elsewhere and
// passes there. windowsLost in the tests holds Windows' words.
var passing = lazyre.New(`(?i)ClinePass limits couldn't be read|is due to be renewed|is still reading|asked again in a minute|not read yet|a setup-token can't read|doesn't read a saved account|rate.?limit|too many requests|429|internal server error|bad gateway|service unavailable|gateway timeout|deadline exceeded|timeout|timed out|connection (was )?(refused|reset|abort)|connectex:.*actively refused it|forcibly closed|no route to host|unreachable (network|host)|did not properly respond after a period of time|server closed idle connection|broken pipe|transport connection broken|no such host|network is unreachable|EOF|asks again|fetch failed|unable to connect|ECONN[A-Z]+|ENOTFOUND|EAI_AGAIN|socket hang up|HTTP 5\d\d`)

// keyTag names a key's card among the last readings, by what it is (a
// plan's windows, a balance) and a digest of the key, never the key: a
// key's card has no user to go by.
func keyTag(kind, key string) string {
	sum := sha256.Sum256([]byte(key))
	return kind + " " + hex.EncodeToString(sum[:8])
}

// keepLast is q, or the last reading of its account when q failed in
// passing; a good reading is kept for next time.
func keepLast(q SubscriptionQuota, user string) SubscriptionQuota {
	q = soundCard(q)
	if user == "" {
		user = q.User
	}
	if user == "" || q.Provider == "" {
		return q
	}
	key := q.Provider + "/" + strings.ToLower(user)
	c := &lastQuotas
	c.Lock()
	defer c.Unlock()
	c.load()
	if q.Error == "" {
		if kept := c.m[key].Q; q.readSeq != 0 && kept.readSeq > q.readSeq {
			kept.Name, kept.Icon, kept.User = q.Name, q.Icon, q.User
			return kept
		}
		if len(q.Windows) == 0 && q.Balance == "" {
			return q
		}
		e := lastQuota{At: time.Now(), Q: q}
		for _, w := range q.Windows {
			if w.matches != nil && w.models == nil && w.notModels == nil {
				return q // a pool that can't be written down isn't kept
			}
			e.Spans = append(e.Spans, lastWindow{w.Span, w.Model, w.Aside, w.models, w.notModels, w.part})
		}
		e.Q.Error = ""
		e.Q.AsOf = nil
		e.Q.ReadDeferred = false
		e.Q.ReadError = ""
		// a stand-in for a failed reading shows no plugin card actions:
		// the plugin names them again on its next reading
		e.Q.Actions = nil
		if c.m == nil {
			c.m = map[string]lastQuota{}
		}
		c.m[key] = e
		if b, err := json.Marshal(c.m); err == nil {
			os.MkdirAll(filepath.Dir(lastQuotasPath()), 0o700)
			writeFileAtomic(lastQuotasPath(), b)
		}
		return q
	}
	if q.Provider == "claude" && claudeDenied(q.Error) {
		return q
	}
	claudeUnavailable := q.Provider == "claude" && claudeUsageUnknown.MatchString(q.Error)
	if !claudeUnavailable && !passing.MatchString(q.Error) {
		return q
	}
	read := c.reading
	if claudeUnavailable {
		read = c.reported // keep the reported values, even after their reset
	}
	out, ok := read(key)
	if !ok {
		return q
	}
	out.ReadDeferred = readDeferred(q.Error)
	if !out.ReadDeferred {
		out.ReadError = q.Error
	}
	out.Name, out.Icon, out.User = q.Name, q.Icon, q.User
	if out.Name == "" {
		out.Name, out.Icon = c.m[key].Q.Name, c.m[key].Q.Icon
	}
	return out
}

// hadReading is whether a good reading of provider's account (or key
// tag) user is kept: the account or key was read with windows or a
// balance before.
func hadReading(provider, user string) bool {
	if provider == "" || user == "" {
		return false
	}
	c := &lastQuotas
	c.Lock()
	defer c.Unlock()
	c.load()
	_, ok := c.m[provider+"/"+strings.ToLower(user)]
	return ok
}

// readDeferred is whether err says no read was made this time (allowances
// read only when asked, agy-cli's and agy-tui's alike, a Claude account's
// /usage not run) rather than a read that failed. A read held back by
// holdUnasked fails inside the vendor's HTTP call, so its error carries
// errNotAsked wrapped: "Get \"https://…\": not read yet: …".
func readDeferred(err string) bool {
	for _, e := range []error{errNotAsked, errClaudeNotAsked, errClaudeSaved, errLeftAlone, errAgyNotAsked, errAgyTUINotAsked, errBalanceNotDue} {
		if strings.Contains(err, e.Error()) {
			return true
		}
	}
	return false
}

// load reads the last readings from disk, the first time. Called with c
// held.
func (c *lastQuotasT) load() {
	if !c.loaded {
		c.loaded = true
		if b, err := os.ReadFile(lastQuotasPath()); err == nil {
			json.Unmarshal(b, &c.m)
		}
	}
}

// reading is the last reading kept under key, its windows as they stand
// now. Called with c held.
func (c *lastQuotasT) reading(key string) (SubscriptionQuota, bool) {
	out, ok := c.reported(key)
	if ok {
		now := time.Now()
		if holdEnded(out, time.Time{}, now) {
			out.Held = false
		}
		out.Windows = elapsed(out.Windows, *out.AsOf, now)
	}
	return out, ok
}

// holdEnded is whether q's hold, read at read, is over at now: one that
// came with a window used up ends when that window starts again. One with
// no window used up stands till a fresh read. A kept reading, on disk
// (reading) or in memory (loginUsageEntry.asOf), says nothing of a window
// that started again since it was read. A zero read is the reading as the
// vendor gave it, every window as it was then.
func holdEnded(q SubscriptionQuota, read, now time.Time) bool {
	return q.Held && usedUp(q, read) && !usedUp(q, now)
}

// reported is the dated snapshot, without treating a passed reset as a
// newly read zero. Called with c held.
func (c *lastQuotasT) reported(key string) (SubscriptionQuota, bool) {
	e, ok := c.m[key]
	if !ok {
		return SubscriptionQuota{}, false
	}
	out := e.Q
	out.Windows = make([]QuotaWindow, len(e.Q.Windows))
	copy(out.Windows, e.Q.Windows)
	for i := range out.Windows {
		if i < len(e.Spans) {
			sp := e.Spans[i]
			out.Windows[i].Span, out.Windows[i].Model, out.Windows[i].Aside, out.Windows[i].part = sp.Span, sp.Model, sp.Aside, sp.Part
			out.Windows[i].matches, out.Windows[i].models, out.Windows[i].notModels = windowMatches(sp.Models, sp.NotModels)
		}
	}
	at := e.At
	out.AsOf = &at
	return out, true
}

// lastAllowances is each of an agent's accounts' allowance as it last
// read, kept on disk: what routing goes by while the first reading since
// magpie started is still out, rather than by none — with none, every
// account counts as unused and the first in order went first, until the
// reading came back and put another first, taking conversations off the
// account that had them cached (vincentzhang on Discord).
func lastAllowances(agent string) map[string]Allowance {
	now := time.Now()
	out := map[string]Allowance{}
	if kept := keptForRouting(agent); kept != nil {
		for user, q := range kept {
			if a, ok := routedAllowance(agent, user, q, now); ok {
				out[user] = a
			}
		}
		return out
	}
	logins, ok := usageLogins(agent)
	if !ok {
		return nil
	}
	c := &lastQuotas
	c.Lock()
	defer c.Unlock()
	c.load()
	for _, l := range logins {
		q, ok := c.reading(loginProvider(l) + "/" + strings.ToLower(l.User))
		if !ok || len(q.Windows) == 0 {
			continue
		}
		if a, ok := routedAllowance(agent, l.User, q, now); ok {
			out[l.User] = a
		}
	}
	return out
}
