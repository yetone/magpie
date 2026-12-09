package provider

// agy's usage of the account agy is on, read by magpie itself where agy
// has its own read-only `agy usage` (agy 1.5.22, run by agy-cli 0.1.204
// and later). Before it the only read was `agy -p /usage`, agy's print
// mode: the way of running agy Google can tell from its own TUI, which
// developers said puts an account at risk (xuanwo on X), so it was made
// only when the user asked (agy_asked.go). `agy usage` is a subcommand
// agy ships for scripts to read the quota, no model turn and no print
// mode, and Orca and T3 Code read it on their own (dasungta_zhang and
// lzyinori on X). So where it is there, agy-cli's card reads the account
// agy is signed in to every agyAutoReadEvery, as agy's own TUI reads its
// status line's quota by itself.
//
// Only that account. It is the one the user runs agy on, and Switch
// automatically already reads it every five minutes when on. Every other
// agy-cli account, and every agy-tui one, stays read only when asked:
// Google banned an account that had only been added in magpie (askedOnly),
// and an idle account read on a timer is that again. Each read is still
// about twelve calls agy makes to Google, so it is every ten minutes, not
// on the Usage page's minute. Nothing reads it where any of these isn't
// so: agy 1.5.22 or later (an agy-cli that declares usageCmdOnly checks it
// on the agy it actually runs, its own copy in magpie-agy-cli included,
// #9577; for one that doesn't, AgyVersion checks the agy on PATH here,
// unknown counting as not), agy-cli 0.1.204 or later, the Antigravity app's
// gateway off in ~/.gemini/config/config.json (agy-cli reads through
// `agy -p /usage --gemini_dir` there, `agy usage` taking no folder),
// allowances not set to "When I ask" (#1518), and the account's sign-in
// not refused (Lapsed): such a reading can't renew it, only a refresh the
// user asks for can (plugins#1923).

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/update"
)

// agyUsageCmdMin is the first agy with `agy usage`.
const agyUsageCmdMin = "1.5.22"

// agyCLIUsageCmdMin is the first agy-cli that reads with `agy usage` on
// an agy that has it (plugins#1935).
const agyCLIUsageCmdMin = "0.1.204"

// agyAutoReadEvery is how often magpie reads the usage of the account agy
// is on by itself: a kept reading this new, or a read tried this recently,
// waits.
const agyAutoReadEvery = 10 * time.Minute

// AgyVersion is the version of the user's agy on PATH or in UserBinDirs,
// "" when unknown; the agent package sets it (its --version, kept per
// binary). Asked only for an agy-cli that doesn't declare usageCmdOnly
// (agyPluginJudgesUsage): agy-cli may run another agy, its own copy in
// magpie-agy-cli included, which this never sees (#9577).
var AgyVersion func() string

// agyAppGatewayOn says the Antigravity app's gateway is on in agy's
// ~/.gemini/config/config.json, as agy-cli judges it (appGatewayOn): a
// file that can't be read as JSON counts as on. agy-cli then reads with
// `agy -p /usage`, which magpie makes only when asked.
var agyAppGatewayOn = func() bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return true // unknown: as on
	}
	b, err := os.ReadFile(filepath.Join(home, ".gemini", "config", "config.json"))
	if os.IsNotExist(err) {
		return false
	}
	if err != nil {
		return true
	}
	var c struct {
		Gateway *struct {
			Enabled any `json:"enabled"`
		} `json:"gateway"`
	}
	if json.Unmarshal(b, &c) != nil {
		return true
	}
	return c.Gateway != nil && c.Gateway.Enabled == true
}

// agyHasUsageCmd says the installed agy has `agy usage`: one of unknown
// version doesn't.
func agyHasUsageCmd() bool {
	if AgyVersion == nil {
		return false
	}
	v := AgyVersion()
	// an answer that isn't a version is unknown: Newer is false for it
	return update.Newer(v, "0.0.0") && !update.Newer(agyUsageCmdMin, v)
}

// agyPluginJudgesUsage says pp, agy-cli, declares usageCmdOnly: it checks
// the agy it runs itself, and answers NotRead with no command run where
// that agy has no `agy usage`. Its declaration, not a version number: an
// agy-cli that doesn't know the option would take the read for a
// printOnly one and run `agy -p /usage` on an agy before 1.5.22.
func agyPluginJudgesUsage(pp plugin.Provider) bool { return pp.UsageCmdOnly }

// agyAuto is what magpie's own reads of the account agy is on left: when
// each account was last tried, the reading of one that failed (shown until
// the next is due), and whether one is under way.
var agyAuto struct {
	sync.Mutex
	busy   bool
	tried  map[string]time.Time
	failed map[string]SubscriptionQuota
}

// agyAutoAsked notes a refresh of user the user asked for, made at at:
// magpie's own next read waits agyAutoReadEvery from it, and what its own
// last one failed with is no longer shown.
func agyAutoAsked(user string, at time.Time) {
	agyAuto.Lock()
	defer agyAuto.Unlock()
	if agyAuto.tried == nil {
		agyAuto.tried = map[string]time.Time{}
	}
	agyAuto.tried[strings.ToLower(user)] = at
	delete(agyAuto.failed, strings.ToLower(user))
}

// agyReadsItself says magpie may read the usage of the account agy is on,
// on, by itself with ctx: every condition above but the version of agy,
// which agyHasUsageCmd asks once the read is due.
func agyReadsItself(ctx context.Context, pp plugin.Provider, on Login) bool {
	v := agyPluginVersion(pp)
	return on.User != "" && on.Lapsed == "" && !heldRead(ctx) &&
		v != "" && !update.Newer(agyCLIUsageCmdMin, v)
}

// agyAutoShown is the card of the account agy is on, on, as magpie's own
// reads left it, reading nothing: the reading kept, or one of those reads
// that failed since.
func agyAutoShown(on Login) SubscriptionQuota {
	kept := keptAgyReading(on)
	agyAuto.Lock()
	tried := agyAuto.tried[strings.ToLower(on.User)]
	failed, ok := agyAuto.failed[strings.ToLower(on.User)]
	agyAuto.Unlock()
	return agyAutoFailed(kept, failed, ok, tried)
}

// agyAutoFailed is kept, the reading kept of an account, with a failure
// of magpie's own read tried at tried, if there is one since kept was
// read: a failure in passing says why on the reading kept; another
// stands in its place, as a refresh's does.
func agyAutoFailed(kept, failed SubscriptionQuota, ok bool, tried time.Time) SubscriptionQuota {
	if !ok || kept.AsOf != nil && !kept.AsOf.Before(tried) {
		return kept
	}
	if kept.AsOf != nil && failed.AsOf != nil {
		kept.ReadWhenAsked = false
		kept.ReadError, kept.ReadDeferred = failed.ReadError, failed.ReadDeferred
		return kept
	}
	return failed
}

// agyAutoReading is the card of the account agy is on, on, between the
// readings the user asks for: read now (printOnly, not asked: agy renews
// nothing for it) when the last reading kept and the last one tried are
// both agyAutoReadEvery old, else agyAutoShown. A read under way already
// isn't waited for.
func agyAutoReading(ctx context.Context, pp plugin.Provider, on Login) SubscriptionQuota {
	if !agyReadsItself(ctx, pp, on) {
		return agyAutoShown(on)
	}
	kept := keptAgyReading(on)
	user := strings.ToLower(on.User)
	now := time.Now()
	agyAuto.Lock()
	tried := agyAuto.tried[user]
	failed, hasFailed := agyAuto.failed[user]
	keptNew := kept.AsOf != nil && now.Sub(*kept.AsOf) < agyAutoReadEvery && !kept.AsOf.After(now)
	triedNew := now.Sub(tried) < agyAutoReadEvery && !tried.After(now)
	if agyAuto.busy || keptNew || triedNew {
		agyAuto.Unlock()
		return agyAutoFailed(kept, failed, hasFailed, tried)
	}
	agyAuto.busy = true
	agyAuto.Unlock()
	defer func() {
		agyAuto.Lock()
		agyAuto.busy = false
		agyAuto.Unlock()
	}()
	// asked only once it is due: the version may run agy --version, and
	// the gateway's is a file read
	pluginJudges := agyPluginJudgesUsage(pp)
	if agyAppGatewayOn() || (!pluginJudges && !agyHasUsageCmd()) {
		return agyAutoFailed(kept, failed, hasFailed, tried)
	}
	rctx := agySwitchReading(ctx) // printOnly, and not asked
	if pluginJudges {
		rctx = agyAutoReadCtx(ctx) // printOnly and usageCmdOnly, not asked
	}
	q := readNow(namedFor(on, pluginLoginQuota(rctx, on)))
	if q.notRead {
		agyAuto.Lock()
		if agyAuto.tried == nil {
			agyAuto.tried = map[string]time.Time{}
		}
		agyAuto.tried[user] = now
		delete(agyAuto.failed, user)
		agyAuto.Unlock()
		return kept
	}
	forgetLoginReading(on)
	agyAskedRoom(pp, on.User, q)
	q = keepReading(rctx, q, on.User)
	agyAuto.Lock()
	if agyAuto.tried == nil {
		agyAuto.tried = map[string]time.Time{}
	}
	if agyAuto.failed == nil {
		agyAuto.failed = map[string]SubscriptionQuota{}
	}
	agyAuto.tried[user] = now
	if q.Error != "" || q.ReadError != "" || q.ReadDeferred {
		agyAuto.failed[user] = q
	} else {
		delete(agyAuto.failed, user)
	}
	agyAuto.Unlock()
	return q
}
