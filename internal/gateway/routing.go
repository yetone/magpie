package gateway

// Routing spreads a provider's requests over the keys or accounts it has
// on (see provider.Provider.Routing): smartly, in order, in turn, or the
// least used first. Whichever goes first, a key that suits the request
// still goes before one that doesn't, and one resting after a failure
// waits at the back for as long as its failure says: out of credit for
// half an hour, out of quota until it says it resets — or, for a
// subscription, until the window it filled does — rate limited until it
// says to try again, and otherwise a minute, longer each time it fails
// again. A rest's length and what set it go into the trace as they are, so
// what the Routing page says is when the account really comes back.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/egress"
	"github.com/yetone/magpie/internal/lazy"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/routes"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// usageHalfLife is how fast the tokens a key served stop counting against
// it when choosing by use: half of them after an hour.
const usageHalfLife = time.Hour

var routed = struct {
	sync.Mutex
	used     map[string]tokenUse // candidate restKey → tokens it served
	calls    map[string]tokenUse // candidate restKey → media requests it answered (servedMedia)
	failures map[string]int      // candidate restKey → failures since it last answered
	slow     map[string]slowRun  // candidate restID → its slow starts since it last answered (restSlow)
	// candidate restID → its overloads in a row since it last answered
	// (restOverload)
	overloads map[string]slowRun
	answered  map[string]time.Time // provider ID → when one of its candidates last answered (answeringLately)
}{used: map[string]tokenUse{}, calls: map[string]tokenUse{}, failures: map[string]int{}, slow: map[string]slowRun{}, overloads: map[string]slowRun{}, answered: map[string]time.Time{}}

// slowRun is a model's slow starts in a row on one account or key, and
// when the last of them was.
type slowRun struct {
	n  int
	at time.Time
}

type tokenUse struct {
	n  float64
	at time.Time
}

func (u tokenUse) now(t time.Time) float64 {
	return u.n * math.Exp2(-t.Sub(u.at).Seconds()/usageHalfLife.Seconds())
}

// served counts what a candidate just answered against it, by who it is:
// rest for a key, an account by its user whichever the agent is signed in
// to (restKey, as key is), so a switch doesn't hand one account's count to
// another (#209).
func served(rest, key string, tokens int) {
	if tokens <= 0 {
		tokens = 1 // it answered, whether or not it said how much
	}
	now := time.Now()
	routed.Lock()
	routed.used[rest] = tokenUse{routed.used[rest].now(now) + float64(tokens), now}
	delete(routed.failures, rest)
	routed.Unlock()
	clearRest(key)
	xaiServed(rest)
	probeAnswered(key)
}

// servedMedia counts a media request (an image, a video, speech, a
// transcription, an embedding, a rerank, a realtime call) c answered, for
// Least used first to spread them by: they are charged by the picture,
// the second or the character and tell no tokens, so a pool of them had
// nothing to go by and its first took every request (cheez_ai on X). The
// requests are kept apart from the tokens chats use (served): a key's
// chats say nothing of how many pictures it drew. Only the order reads
// it; limits, budgets and Usage read the usage log.
func servedMedia(c *candidate) {
	now := time.Now()
	routed.Lock()
	routed.calls[c.restKey()] = tokenUse{routed.calls[c.restKey()].now(now) + 1, now}
	routed.Unlock()
}

// servedCandidate records an answer and ends both the provider's rest and,
// when it has one, the candidate's model-specific rest.
func servedCandidate(c *candidate, tokens int) {
	served(c.restKey(), c.restKey(), tokens)
	routed.Lock()
	routed.answered[c.p.ID] = time.Now()
	routed.Unlock()
	provider.NoteServed(c.p, time.Now())
	noteHas(c, time.Now())
	provider.Unretire(c.p.ID, c.model) // back in service, if it was said retired
	if id := c.restID(); id != c.restKey() {
		routed.Lock()
		delete(routed.failures, id)
		delete(routed.slow, id)
		delete(routed.overloads, id)
		routed.Unlock()
		clearRest(id)
	}
}

// forbidden is a plain 403, or a plain 5xx (plainUnavailable), one
// request was given, and the rest it took: what forbiddenAlike and
// unforbid read.
type forbidden struct {
	c     candidate
	rest  Rest
	try   int    // its index in the route's Tries, -1 untraced
	words string // a 5xx's status and words (refusalWords); "" for a 403
}

// plainForbidden says a reply is a 403 that says nothing of why: no
// quota, credit, rate, verification, restriction, a model not served, nor
// the vendor too busy (vendorOverloaded), whose 403 every account meets.
// Such a 403 may be the key's or the request's.
func plainForbidden(c *candidate, status int, body []byte) bool {
	return status == http.StatusForbidden && failureOf(c, status, body) == failOther &&
		!vendorOverloaded(status, body) && !modelRefused(status, body) && !codeAssistModelMissing(c.p, status, body)
}

// plainUnavailable says a reply is a 500, 502 or 503 that says nothing
// the account is at fault for, nor that the vendor is busy: no quota,
// credit, rate, overload (vendorOverloaded), no proxy down, not ChatGPT's
// reset (codexReset) or its protection refusal, each read on its own
// path. Such a 5xx may be an outage or the request's: an upstream, or a
// plugin putting its upstream's error in its own words, refusing a
// request it will always refuse (mycf_711 on Discord: 127 of one
// provider's 128 503s, "AIError AI服务异常" word for word, were one
// agent's request with an empty tool schema, and each walked every
// account into backoff). forbiddenAlike tells them apart: the same words
// from two accounts, while the provider answers other requests. A request
// that got no reply at all (unansweredWords) isn't one: its words are Go's
// about the connection, the same from every account whatever went wrong.
func plainUnavailable(c *candidate, status int, body []byte) bool {
	switch carriedStatus(status, body) {
	case http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable:
	default:
		return false
	}
	_, refused := policyRefusal(body)
	return failureOf(c, status, body) == failOther && !vendorOverloaded(status, body) &&
		!modelRefused(status, body) && !codexReset(status, body) && !protectionRefused(status, body) && !refused &&
		!bodyHas(body, didNotStream) && !bodyHas(body, tooLongToHold) && !unansweredWords.Match(body) && refusalWords(status, body) != ""
}

// unansweredWords are the error Go's client gives a request that had no reply
// at all, as magpie writes it in a 502 (`<provider>: Post "<url>": EOF`):
// the connection closed or reset before a byte of a reply, or wasn't
// made. Two accounts' read word for word alike, the URL being the
// provider's, but say nothing of the request: two ChatGPT accounts'
// "Codex: Post …/backend-api/codex/responses: EOF" were taken for a 5xx
// the request gets (sameRefusal), and a Cindy subagent's turn was told
// the 502 after 1.7s, its last account not asked again after a moment
// as for any other 502 that passes (Zanghaihuase6m on X). The quote may
// come escaped, in the JSON of the error.
var unansweredWords = lazyre.New(`\b(?:Post|Get|Put|Patch|Delete|Head) \\?"[a-z][a-z0-9+.-]*://[^"\s]*\\?": `)

// idRun is a run in an error's words that differs from one try to the
// next: a request or trace id, a timestamp.
var idRun = lazyre.New(`[0-9a-fA-F][0-9a-fA-F-]{11,}|\d{6,}`)

// refusalWords is a 5xx's status and the words it said, ids left out
// (idRun), for two tries' to be compared; "" when it said nothing, as a
// bare 502 from a proxy down does, which proves nothing alike.
func refusalWords(status int, body []byte) string {
	w := strings.Join(strings.Fields(string(wordsOf(body))), " ")
	if w == "" {
		return ""
	}
	w = idRun.ReplaceAllString(w, "#")
	if len(w) > 512 {
		w = w[:512]
	}
	return strconv.Itoa(carriedStatus(status, body)) + " " + w
}

// answeringLately is how recently a provider must have answered a request
// for the same 5xx from two of its accounts to read as the request's: a
// provider answering others is up. One that answered nothing in it may be
// down, and rests as before, so an outage is backed off once this has
// passed since its last answer.
const answeringLately = 5 * time.Minute

// answeredLately says one of provider id's candidates answered a request
// within answeringLately.
func answeredLately(id string) bool {
	routed.Lock()
	at := routed.answered[id]
	routed.Unlock()
	return !at.IsZero() && time.Since(at) < answeringLately
}

// forbiddenAlike is the plain 403s of c's mates earlier in the request:
// another key or account of its provider, asked the same model at the
// same reasoning. Two of them refusing one request alike, it is the
// request that is refused, not each account (plugins#243,
// zygs1083-dotcom: Factory's 403 for a Claude Code wrapper it refused
// rested every account in turn, and the next requests found them all in
// backoff). A plain 5xx (words, refusalWords) is alike only to one of
// the same status and words; a 403 (words "") only to a 403.
// The rest of seen is returned beside them, for the request to keep.
func forbiddenAlike(seen []forbidden, c *candidate, words string) (alike, others []forbidden) {
	for _, f := range seen {
		if f.c.p.ID == c.p.ID && f.c.model == c.model && f.c.effort == c.effort && f.c.who() != c.who() && f.words == words {
			alike = append(alike, f)
		} else {
			others = append(others, f)
		}
	}
	return alike, others
}

// unforbid takes back the rest a plain 403 took and the failures it
// counted, when a mate's alike 403 said the request was what was refused.
// A rest taken since, which isn't this one, stays.
func unforbid(f *forbidden) {
	if f.rest.By == "off" || f.rest.Key == "" {
		return // it neither rested nor counted
	}
	routed.Lock()
	for _, k := range []string{f.c.restKey(), f.c.restID()} {
		if n := routed.failures[k]; n > 1 {
			routed.failures[k] = n - 1
		} else {
			delete(routed.failures, k)
		}
		if f.c.model == "" {
			break // restID is restKey: counted once
		}
	}
	routed.Unlock()
	restingUntil.Lock()
	if until, ok := restingUntil.m[f.rest.Key]; ok && until.Equal(f.rest.Until) {
		delete(restingUntil.m, f.rest.Key)
		delete(restingUntil.note, f.rest.Key)
	}
	restingUntil.Unlock()
}

// clearRest wakes a candidate that just answered, whether it was tried after
// a provider rest or after a model-specific rest.
func clearRest(key string) {
	restingUntil.Lock()
	kept := keptRest(restingUntil.note[key])
	delete(restingUntil.m, key)
	delete(restingUntil.note, key)
	delete(restingUntil.askedResting, key) // back, it is handed requests again
	restingUntil.Unlock()
	forgetLacks(key, false) // it answered the model (lacking)
	if kept {
		saveRests() // its rung starts over after a restart too
	}
	clearNotice(key) // it answered: its limit is over
}

// How long a candidate sits out, by why it failed.
const (
	creditRest  = 30 * time.Minute // out of credit: until someone tops it up
	quotaRest   = 15 * time.Minute // out of quota, with no word of when it resets
	longestWait = time.Hour        // the most a vendor's own "try again at" is trusted
	// chatgptCreditRest is how long a ChatGPT account out of its credits
	// sits out when neither the refusal nor its reading says when it can
	// answer again: its credits come with the plan, by the month, and its
	// own allowance is back as its five hours renew (PaulT on Discord: a
	// credits-only account was asked every half hour, 402 each time)
	chatgptCreditRest = 5 * time.Hour
	// longestQuota is the most an account out of quota, or failing with a
	// window full, sits out, when it says when it's back: a week's window,
	// and a day over
	longestQuota = 8 * 24 * time.Hour
	longestRetry = 10 * time.Minute // failing again and again
	// longestKeyAuth is the longest backoff after repeated 401 refusals on an
	// API key: the first four failures stay on the short ladder (1m, 2m, 4m,
	// 8m) so a transient relay glitch recovers quickly, then a dead or revoked
	// key climbs up to a day instead of failing every 10 minutes all day
	// (#10949). Editing the key changes its KeyID (fresh immediately), Try now
	// lifts the rest at once, and an explicit provider RestCap still caps it.
	longestKeyAuth = 24 * time.Hour
	// overloadRestMost: a vendor too busy for the request
	// (vendorOverloaded) rests the model on that account overloadRest()
	// the first time, twice as long each time it is overloaded again
	// once that rest is over, up to this, each a fifth either way at
	// random so a pool's accounts aren't all back in the same second; a
	// Retry-After longer than that is honoured up to this too
	// (restOverload). Its own ladder, never a step on the account's
	// backoff ladder
	overloadRestMost = 10 * time.Minute
	// overloadForget: an overload this long after the last one is a new
	// spell, overloadRest again
	overloadForget = 30 * time.Minute
	// longestRateRest is the most a rate limit that keeps coming back as
	// soon as its rest is over is waited out, when the vendor says nothing
	// of when (rateRest)
	longestRateRest = 30 * time.Minute
	// rateForget: a rate limit this long after the last one's rest ended
	// is a new one, a minute again
	rateForget = 30 * time.Minute
	// verifyRest: an account Google wants verified (#152) is out until
	// someone does, or lifts its rest in the app
	verifyRest = 30 * time.Minute
	// verifyHold is how long the last one left, refused for verification,
	// is answered that way by magpie without asking again: an agent's
	// reconnects don't all land on the account Google has stopped
	verifyHold = time.Minute
	// restrictedRest: an account its vendor restricted (WorkBuddy's 403
	// 11140, #1849) is out until the vendor lifts it, which takes an
	// appeal, not a wait: hours, not the minutes of a backoff, so a group
	// stops walking every restricted account on every request. Two hours
	// costs one refused request per account every two hours, and a
	// restriction lifted (or a refusal read wrong) is back the same
	// afternoon without anyone acting; the Routing page lifts it at once
	// (Unrest) for a user whose appeal went through
	restrictedRest = 2 * time.Hour
	// disabledRest: an account its vendor disabled for its terms, pending
	// an appeal (Google's "disabled in this account for violation of
	// Terms of Service", googleSuspended), is out until the user acts:
	// Check again on its row (Unrest), or removes it. An appeal takes
	// days, and two hours had it asked again, and refused, all day, with
	// nothing left on its row between (canlee886 on X, 12-05: two agy-cli
	// accounts, one banned, and no row said which). A month, kept over a
	// restart (rest_store.go), bounds a misread
	disabledRest = 30 * 24 * time.Hour
	// slowRests is how many slow starts in a row (restSlow) rest a model
	// on an account or key, and slowForget how long after the last one
	// the next starts a new run
	slowRests  = 2
	slowForget = 30 * time.Minute
)

// creditLadder is how long a key its vendor says is out of money sits
// out, by how many times in a row it was refused so (creditBackoff): a
// balance spent, or a spend limit reached, comes back when someone tops
// it up or raises the limit, or when a month's limit turns, not in half
// an hour (PaulT on Discord: an OpenAI key's 402 had it asked, and
// refused, every 30 minutes). The first rest is creditRest still, as a
// relay's 402 can be its own moment's; each refusal after a rest ended
// rests it longer, up to a week. "Try now" lifts it whenever the user
// has topped it up, and an answer clears the count.
var creditLadder = []time.Duration{creditRest, 2 * time.Hour, 8 * time.Hour, 24 * time.Hour, 3 * 24 * time.Hour, 7 * 24 * time.Hour}

// creditSoon: an out-of-credit refusal that says it can pass soon, or
// that a smaller request would: OpenRouter's in-flight budget (a 402
// with Retry-After, "a wait-and-retry case", openrouter.ai/docs/
// api-reference/errors), its "requires more credits, or fewer
// max_tokens … can only afford N" (the request's size, not the balance
// spent), and a vendor's "try again in 30 seconds" or "1 分钟后重试".
// These rest creditRest, as before; they don't climb creditLadder.
var creditSoon = lazyre.New(`(?i)openrouter_in_flight_budget|can only afford|fewer max_tokens|(?:try again|retry)(?: after| in)?\s*\d|\d+\s*(?:秒|分钟|小时)[后後]`)

// creditBackoff is the rest of a key (c, no subscription account) out of
// credit, rested by id: the vendor's own time when it names one (a
// Retry-After, a reset in its body or headers), creditRest when it says
// it can pass soon (creditSoon), else the next rung of creditLadder —
// the same rung while the last rest still runs (the lone key asked all
// the same), one up once it has ended. n is the rung, 0 off the ladder.
func creditBackoff(id string, header http.Header, body []byte, now time.Time) (d time.Duration, by string, n int, guessed bool) {
	if w := resetsAt(body, now); w > 0 {
		return min(w, longestMonthly), "resets", 0, false
	}
	if w := resetsNoted(header, now); w > 0 {
		return min(w, longestMonthly), "resets", 0, false
	}
	if retryAfter(header, now) > 0 || creditSoon.Match(wordsOf(body)) {
		return creditRest, "credit", 0, true
	}
	n = 1
	restingUntil.Lock()
	if prev, ok := restingUntil.note[id]; ok && prev.Why == failCredit && prev.Failures > 0 {
		// its rest gone rather than ended (lifted) starts a new run
		if until, had := restingUntil.m[id]; had && now.Before(until) {
			n = prev.Failures
		} else if had {
			n = prev.Failures + 1
		}
	}
	restingUntil.Unlock()
	return creditLadder[min(n, len(creditLadder))-1], "credit", n, true
}

// pointsSpent: AStudio's 429 for an account whose points are spent,
// "Astron points exhausted": the account's money, as a wallet's balance is
// (creditWords, brokeWords). provider.PointsSpent owns the words.
const pointsSpent = provider.PointsSpent

// allowanceSpent: words saying an allowance is used up, in either order
// ("You've used this period's free allowance", "allowance exhausted"),
// for usedUpWords and plannedWords. "Allowance" alone is no refusal: a
// reply's word for what a plan includes.
const allowanceSpent = `(?:used|exhausted|exceeded|reached|spent|run out of)\b[^.]{0,40}\ballowance|\ballowance\b[^.]{0,24}\b(?:used|exhausted|exceeded|reached|spent|run out|depleted)`

var (
	// creditWords: the account or key has no money left.
	creditWords = lazyre.New(`(?i)insufficient.?(balance|credit|fund)|balance|credit|billing|payment|arrear|overdue|suspended|` + pointsSpent + `|余额|欠费|充值|账户.*(不足|停)`)
	// brokeWords: a 429 that says the balance itself is spent, as Zhipu
	// answers a GLM Coding Plan's key at the pay-as-you-go endpoint (1113
	// "余额不足或无可用资源包，请充值") — out of credit, not a rate limit;
	// WorkBuddy's 429 14018 "Credits exhausted. Please visit the link
	// below to purchase add-on packs…" too (Creat.wu on Discord), and
	// OpenAI's 429 credit_balance_exhausted for an organization whose
	// prepaid API credits are spent: its underscores kept "credits
	// exhausted" from matching, so it read as a rate limit and the same
	// key was asked again rather than the next account. AStudio's model
	// gateway (iFlytek) answers 429 "Astron points exhausted" for an
	// account whose points (通用积分, or 星火积分 for Spark) are spent
	// (pointsSpent)
	brokeWords = lazyre.New(`(?i)insufficient.?(balance|credit|fund)|\bcredits? (are )?exhausted\b|credit.?balance.?exhausted|` + pointsSpent + `|余额不足|欠费|请充值`)
	// quotaWords: it has used up what its plan allows for now. The budget's
	// words needn't sit beside each other: LiteLLM's spent key answers 429
	// "Budget has been exceeded! Key=… (sk-…), Current cost: …, Max budget:
	// …" (#5111, wuxiaoqiang12) — its "has been" broke the pair, and read
	// as a plain rate limit the key was asked again every half an hour, the
	// user's quota-rest never read
	usedUpWords = lazyre.New(`(?i)quota|usage.?limit|out of budget|budget.{0,32}(exceeded|exhausted)|limit.?reached|(?:hit|reached) your .*limit|limit.{0,24}resets|exceeded.*(plan|limit)|` + allowanceSpent + `|额度|用量|套餐|上限`)
	// rateWords: a 429 that is a short rate limit — requests or tokens per
	// minute — which usedUpWords took for a used-up plan ("Rate limit
	// exceeded", "reached"): as magpie words an upstream error, with
	// "rate_limit_error" for its type, every such 429 was, and rested a
	// quarter of an hour rather than a minute (#153).
	// "Frequency limit" is the English of 频率 (zoecats on Discord).
	// A rate said exceeded, with no "limit" beside the word, is one too:
	// DevEco's "New session request rate exceeded. Please retry later …"
	// is typed UserSessionLimitExceeded, and usedUpWords' "exceeded.*limit"
	// ran from the message into the type (plugins#3109).
	rateWords = lazyre.New(`(?i)rate.?limit|\brate (?:is |was |has been )?exceeded|exceed(?:ed|s|ing)? (?:the |your )?(?:\w+ ){0,2}rate\b|frequency.?limit|too many requests|per.?(second|sec|minute|min)\b|\b[rt]pm\b|频率|太频繁|过于频繁|速率`)
	// concurrentWords: an upstream's refusal for too many requests in flight
	// at once, not a plan's usage window spent. Kimi Code answers 403
	// access_terminated_error "You've reached your concurrent request limit.
	// Please wait for your ongoing requests to finish and try again.", whose
	// "reached your … limit" matched usedUpWords and rested the account for
	// quotaRest (15 minutes) instead of retrying or failing over as a rate
	// limit once an in-flight request finishes.
	concurrentWords = lazyre.New(`(?i)concurrent.?(?:requests?|calls?|connections?).?limit|concurrency.?limit|too many concurrent|并发(?:请求|数)?(?:过多|过高|超限|达到上限|限制)`)
	// concurrentLongWords: explicit quota or longer-window phrases beside a
	// refusal that mean a plan window rather than an in-flight concurrency
	// cap (without "(?:hit|reached) your .*limit", which concurrent request
	// limit messages themselves contain).
	concurrentLongWords = lazyre.New(`(?i)usage.?limit|limit.{0,24}resets|per.?(hour|day|week|month)|\bhours?\b|hourly|daily|weekly|monthly|\b[rt]p[dh]\b|quota|allowance|额度|用量|套餐|限额已用完|小时|每天|每日|每周|每月`)
	// plannedWords: a 429 that says the plan's own allowance is used, rate
	// words or not — a day's free requests, say, or a sub2api key's own
	// 5-hour, day or 7-day limit ("api key 7天限额已用完", sent as
	// rate_limit_exceeded). 使用上限 is "usage limit" in Chinese: Zhipu's
	// 1308 and 1310 say "已达到 5 小时的使用上限", "已达到每周/每月使用上限"
	// under rate_limit_error (#3013).
	// An allowance said used up is one too (allowanceSpent): Token
	// Harbor's free model answers 429 "You've used this period's free
	// allowance. Your next rolling 7-day period starts on 8 Dec 2026 at
	// 12:56 UTC." (Boss_Xiaoyin on X), which named no quota and read as a
	// minute's rate limit, the key asked again every minute for a week.
	plannedWords = lazyre.New(`(?i)quota|usage.?limit|(?:hit|reached) your .*limit|limit.{0,24}resets|per.?(day|week|month)|daily|weekly|monthly|` + allowanceSpent + `|额度|用量|使用上限|套餐|限额已用完`)
	// shortBurstWords: a 429 saying usage or traffic spiked over a short
	// span — SenseTime Raccoon's 200113 "短时间内使用量较高，请稍后再试"
	// (#10845). Its "使用量" carries the substring "用量", which
	// plannedWords and usedUpWords read as a plan's allowance used up,
	// resting the account 15 minutes as out of quota and skipping the
	// same-account 429 backoff retry (passing/busy).
	shortBurstWords = lazyre.New(`短时间(?:内)?(?:使用量|用量|调用量?|请求量?)(?:较高|过高|过多|过大|太大|频繁)`)
	// minuteWords: a 429 that names a window of a minute or less, or the
	// rate itself — tokens or requests per minute, TPM, RPM — which some
	// vendors call a quota all the same: Gemini's "You exceeded your
	// current quota … quotaId GenerateContentPaidTierInputTokensPerModel
	// PerMinute … Please retry in 33s", Vertex's "Quota exceeded for
	// …requests_per_minute_per_project…", Azure's "exceeded token rate
	// limit". Read as a used-up plan, each rested the quarter of an hour
	// of a quota that says nothing of when, with balance left
	// (monater.114514 on Discord). A longer window named beside it
	// (longWords) is still the plan's.
	minuteWords = lazyre.New(`(?i)per.?(second|minute)|per.?(sec|min)\b|\b[rt]p[ms]\b|(token|call|request) rate limit|每分钟|每秒`)
	// longWords: a window longer than a minute, or a plan's own limit,
	// named in a 429 — what minuteWords' rate limit is not.
	longWords = lazyre.New(`(?i)usage.?limit|(?:hit|reached) your .*limit|limit.{0,24}resets|per.?(hour|day|week|month)|\bhours?\b|hourly|daily|weekly|monthly|\b[rt]p[dh]\b|额度已用|用量|套餐|限额已用完|小时|每天|每日|每周|每月`)
	// urlWords: a link in an error, whose words are its path, not what the
	// vendor said: Azure's rate limit points to aka.ms/oai/quotaincrease
	urlWords = lazyre.New(`https?://\S+`)
	// resetsWords: Claude Code's "usage limit reached|<when it resets>".
	resetsWords = lazyre.New(`(?i)limit reached\|(\d{10})\b`)
	// resetsWhen: a 429 that says in words when the account is back, as
	// WorkBuddy's do in both its builds (#1669): "将在 2026-10-11 20:16:02
	// UTC+8重置", "your usage will reset at 2026-10-11 12:37:53 UTC+8, ...".
	// Volcengine Ark's monthly one writes its time as Go prints one, the
	// offset as four digits and the zone's name after it (#3251 CNife,
	// #3276 wyx1818): "It will reset at 2026-10-25 23:59:59 +0800 CST.";
	// the offset is read, the name (CST is more than one zone) isn't.
	// Only the reset phrasing right beside a whole date and time with its
	// offset is read, and the offset must be followed by what follows it
	// there (重置, or a comma or full stop), so a refusal cut short after
	// "UTC", "UTC+" or Ark's "+0800" isn't read as UTC: another vendor's
	// date in passing ("deprecated on …"), or one with no offset, is not a
	// reset time. The offset may sit in brackets, as WorkBuddy's China
	// build writes it since November (taoxiaoxin on Discord: "将在
	// 2026-11-06 17:13:04 (UTC+8) 重置"): unread, the refusal rested the
	// whole account a quarter of an hour as out of quota.
	resetsWhen = lazyre.New(`(?i)(?:\bresets? at|将在|将于)\s*(\d{4})-(\d{1,2})-(\d{1,2})[ T](\d{1,2}):(\d{2}):(\d{2})\s*[(（]?\s*(?:(?:UTC|GMT)([+-])(\d{1,2})(?::?(\d{2}))?|([+-])(\d{2})(\d{2}) (?-i:[A-Z]{2,5}))\s*[)）]?(?:\s*(?:重置|[,.;，。；]))`)
	// resetsDated: a refusal that writes when it is back as a date and a
	// time of day in UTC, the date in words or as digits: Token Harbor's
	// "Your next rolling 7-day period starts on 8 Dec 2026 at 12:56 UTC"
	// (Boss_Xiaoyin on X), "resets on December 8, 2026 at 12:56 UTC",
	// "renews on 2026-12-08 12:56 UTC". Only beside a word for coming
	// back (resets, renews, refreshes, or a period, window, allowance,
	// quota, limit or cycle that starts or begins), and only with UTC,
	// GMT or Z after the time, with or without an offset after it: a date
	// in passing, or a time with no zone, is no reset (resetsWhen). Like
	// resetsWhen, the zone must be followed by something (a full stop, a
	// quote), so a refusal cut short after "UTC" or in "UTC+8" is not read
	// as UTC.
	resetsDated = lazyre.New(`(?i)\b(?:resets?|renews?|refresh(?:es)?|(?:period|window|allowance|quota|limit|cycle)\s+(?:starts?|begins?))\s+(?:on|at)\s+(?:(?:mon|tue|wed|thu|fri|sat|sun)[a-z]*\.?,?\s+)?(?:(\d{1,2})\s+([a-z]{3,9})\.?,?\s+(\d{4})|([a-z]{3,9})\.?\s+(\d{1,2})(?:st|nd|rd|th)?,?\s+(\d{4})|(\d{4})-(\d{1,2})-(\d{1,2}))(?:\s*,?\s*at\s+|\s*,\s*|\s+|T)(\d{1,2}):(\d{2})(?::(\d{2}))?\s*(?:UTC|GMT|Z)\b(?:\s*([+-])(\d{1,2})(?::?(\d{2}))?)?[^\w+\-:]`)
	// monthlyWords: a refusal that says the allowance it used up is a
	// month's, as Ark's does ("You have exceeded the monthly usage quota")
	// and Zhipu's 1310 ("Weekly/Monthly Limit Exhausted"): the reset time
	// it writes can honestly be weeks off (longestSaid).
	monthlyWords = lazyre.New(`(?i)\bmonthly\b|月度|每月|本月`)
	// otherModels: a refusal that says the account's other models still
	// answer ("切换其他模型", "switch to the other models"): its limit is
	// the model's, and the model alone rests
	claudeFamilyWords = lazyre.New(`(?:hit|reached) your ([a-z][a-z0-9.]*) limit`)
	otherModels       = lazyre.New(`(?i)switch(?:ing)? to (?:the )?other models?|切换(?:到)?其他模型`)
	// paidModelOffered: a refusal of a free model's allowance that points
	// to the paid one on the same key: Token Harbor's "Use the paid model
	// 'deepseek-v4.1-flash' to keep going" (Boss_Xiaoyin on X). The free
	// model's allowance is spent, not the key: the free model alone rests.
	paidModelOffered = lazyre.New(`(?i)\b(?:use|switch to|try) (?:the|a) paid model\b`)
	// words of a window that counts every model of a Claude account
	claudeWindowWords = lazyre.New(`5.?hour|five.?hour|session|weekly|7.?day|seven.?day|usage limit|your limit|organization|overage|extra usage`)
	// modelCooling is a relay that pools credentials per model saying
	// those of the requested model cooled down: CLIProxyAPI's 429
	// model_cooldown, "All credentials for model model-a are cooling down
	// via provider upstream" (#3039, Welkon's relay), or OmniRoute's "All
	// credentials for the requested model are cooling down"
	modelCooling = lazyre.New(`(?i)credentials for (?:the requested )?model .{0,200}?cooling down`)
	// poolSpent is a relay whose key router has no account left for the
	// model, its allowance first among the reasons: a 503 "auth_unavailable:
	// key-router: no primary or access account of user "XXX" is available
	// for model gpt-6.2-sol (quota exhausted, cooling down or disabled)"
	// (CyberCaius on Discord). Read as an outage, Codex was told to ask
	// again, and did, for an allowance used up. It is the quota refusal its
	// 429 would be (carriedStatus), and the model's alone. A pool with no
	// account that says nothing of a quota stays an outage.
	poolSpent = lazyre.New(`(?i)\bno (?:[^\n(]{0,200} )?accounts?\b[^\n(]{0,200}? available for model [^\s"(]{1,120} \([^)\n]{0,80}?\bquota exhausted`)
	// clineFreeLimit: Cline's refusal of a free model whose day's allowance
	// is used up, 429 "Daily free limit reached on model deepseek/deepseek-
	// v4-flash. Try again in 23h 59m", as its own clients read it (cline/
	// cline sdk/packages/llms/src/providers/errors.ts,
	// isClineFreeModelLimitMessage, which tells the user to pick another
	// model): the limit is that model's, and the model alone rests
	// (#1398, wuasakura)
	clineFreeLimit = lazyre.New(`(?i)free limit reached on model`)
	// tryAgainIn: how long Cline's free-model refusal says until it is
	// back ("Try again in 23h 59m"), in the units resetsInWords reads
	tryAgainIn = lazyre.New(`(?i)\btry again in (?:(\d+)\s*d(?:ays?)?\b\s*)?(?:(\d+)\s*h(?:ours?|rs?)?\b\s*)?(?:(\d+)\s*m(?:in(?:utes?|s)?)?\b)?`)
	// quotaCodes: a vendor's own code for a used-up allowance, which alone
	// makes a server error (5xx) one over the quota: Claude Code's resets
	// line, the ChatGPT backend's usage_limit_reached, Google's
	// RESOURCE_EXHAUSTED. A 5xx's words don't: a relay's 500 "当前模型 …
	// 负载已经达到上限，请稍后重试" is its load's limit, not the plan's (#1418).
	quotaCodes = lazyre.New(`(?i)limit reached\|\d{10}\b|usage_limit_reached|RESOURCE_EXHAUSTED`)
	// demandWords: a vendor saying it is too busy for anyone just now, in
	// whatever words and under whatever status: AutoClaw's 403 "We're
	// experiencing high demand right now. Please try again shortly, or
	// upgrade to a monthly subscription for priority access." (煮酒 on
	// Discord, 12-07), a model "at capacity", a server "busy" or
	// "overloaded", 服务器繁忙, 负载过高. Its moment passes; the account
	// isn't out of anything (demanded). Antigravity's "exhausted your
	// capacity on this model" is its quota, so capacity alone isn't one.
	demandWords = lazyre.New(`(?i)high demand|(?:heavy|high|unusually high|increased) (?:load|traffic|volume)|experiencing (?:high|heavy|unusually high|increased) (?:demand|load|traffic|volume)|(?:at|over) capacity|capacity (?:issues?|constraints?)|(?:servers?|service|system|model) (?:is |are )?(?:currently |temporarily )?(?:busy|overloaded)|\boverloaded\b|try again shortly|服务器?(?:繁忙|忙碌)|系统繁忙|负载(?:过高|较高|已满)|访问(?:量|人数)?过(?:多|大)`)
	// originGuess: a CDN's guess, in its own error page, at why the server
	// behind it failed: Cloudflare's 502 "The origin web server returned an
	// invalid or incomplete response to Cloudflare. This typically
	// indicates the origin is overloaded or misconfigured." (HeavenZhi on
	// X, #10287, a relay's DeepSeek behind it). The relay's server broke a
	// reply once; no vendor said it is too busy. Read as an overload, the
	// lone provider wasn't asked again in place, rested on the overload
	// ladder, and the requests after it were answered "(overloaded: not
	// asked again before …)" without one try (overloadHeld). Not words
	// that say overloaded (demanded, saidOverloaded): the 502 is a busy
	// moment as any other's (busyStatus)
	originGuess = lazyre.New(`(?i)\bthe origin(?: web)?(?: server)? (?:is|was|may be|might be|could be|seems to be|appears to be) (?:\w+ )?overloaded\b`)
	// spentSaidWords say an account is out of what it pays for: its balance
	// (brokeWords) or its allowance used up, which a moment doesn't mend,
	// busy words beside them or not
	spentSaidWords = lazyre.New(`(?i)quota|usage.?limit|limit.?reached|(?:hit|reached) your .*limit|limit.{0,24}resets|out of budget|budget.{0,32}(exceeded|exhausted)|` + allowanceSpent + `|额度|用量|套餐|限额|使用上限`)
	// cutWords: a plugin's own error for the turn its upstream's stream
	// died mid-call: the model wrote its tool call as text, the text
	// stopped before the call was whole, and the plugin ends the turn as a
	// failure "the gateway can retry or fail over" — its words, shared by
	// the plugins that read text-form calls (magpie-community/plugins#38,
	// packages/trae and packages/qoder's CUT_SHORT; #2873). The Qoder
	// plugin's NAMELESS is one too: qfmodel began a native tool call and
	// never named it, twice, before anything of the reply was given — the
	// model's glitch, not the account's, and asked again it mostly answers
	// (magpie-community/plugins#579)
	cutWords = lazyre.New(`(?i)tool call, written as text, was cut short|native tool call has no name; it is not sent on as a tool`)
)

// Why a candidate failed, as rest tells it.
const (
	failCredit = "credit"
	failQuota  = "quota"
	failRate   = "rate"
	failOther  = "other"
	failAuth   = "auth"
	// failCanceled: the agent went away before the answer came
	failCanceled = "canceled"
	// failForeign: the conversation's reasoning, or another item's sealed
	// copy, was sealed by another account, and is sent again without it
	failForeign = "foreign"
	// failFloor: the request asked for a shorter reply than the provider
	// gives, and is sent again asking for the least it takes
	failFloor = "floor"
	// failSight: the model turned an image away (imageRefused), and is
	// asked again with the request's images described (refuseSight), or
	// with a tool's or an earlier turn's omitted, or the next is asked
	failSight = "sight"
	// failToolImages: the model turned away an image in a tool's output
	// (toolImageRefused), and is asked again with the tool's images in a
	// user turn after it (refuseToolImages)
	failToolImages = "toolimages"
	// failUpdate: the upstream turned away the configuration_update items
	// a changed effort went as (#617), and the request is sent again
	// without them
	failUpdate = "update"
	// failVerify: the account must be verified with its vendor (Google's
	// VALIDATION_REQUIRED) before it is served again
	failVerify = "verify"
	// failRefused: the vendor's safety filter refused the request before
	// anything was said (#248) — the next one is asked, and nobody rests
	failRefused = "refused"
	// failShape: the vendor couldn't read the request's shape (#350) — the
	// next one is asked, and nobody rests
	failShape = "shape"
	// failPrompt: the vendor turns away the agent's system prompt, as
	// WorkBuddy's "unapproved channel" does Claude Code's — the next one is
	// asked, its own mates last, and nobody rests
	failPrompt = "prompt"
	// failEffort: the account's plan doesn't take the reasoning level
	// asked for (#520) — another account is asked, and nobody rests
	failEffort = "effort"
	// failProxy: the proxy magpie sends through (its own setting, the
	// *_PROXY variables, the system's) didn't take the connection (#381),
	// the network closed each new connection before the request went
	// out (errClosedUnsent), or a box between mangled the TLS stream
	// under it (recordWords) —
	// nothing reached the vendor, so the next one is asked, and nobody rests
	failProxy = "proxy"
	// failOffline: this computer had no network (offline.go) — nothing
	// reached the vendor, so the next one is asked, and nobody rests
	failOffline = "offline"
	// failUnreached: a subscription account's request got no reply, its
	// connection to the vendor's host broken or never made (unreached.go)
	// — the way there failed, not the account, so nobody rests; the same
	// one is asked again once, then those that go another way
	failUnreached = "unreached"
	// failOverflow: the conversation is too long for the member's model
	// (#700) — another member, with room for it, is asked, and nobody rests
	failOverflow = "overflow"
	// failRoom: the window held the prompt but not the reply asked for
	// with it — the same one is asked again for the reply the window has
	// left, and nobody rests — or the reply asked for had no room for more
	// than its reasoning, and it is asked again for more (voidTurn)
	failRoom = "room"
	// failSlow: the member hadn't begun its reply when its group's
	// FirstToken ran out, nothing of it sent — the next is asked. Once,
	// nobody rests, as a long prompt is slow anywhere; again and again on
	// one account's model, that model rests there (restSlow)
	failSlow = "slow"
	// failLoop: the reply was ended stuck in a loop (#1359) — the agent
	// is told, and nobody rests, as the model, not the account, looped
	failLoop = "loop"
	// failRestricted: the vendor restricted the account itself (WorkBuddy's
	// 403 11140, "账号存在异常行为，已被限制使用", #1849) — the next is
	// asked, and it rests restrictedRest, until the vendor lifts it. A
	// 403 that says the account is not active is read so (accountInactive)
	failRestricted = "restricted"
	// failCut: a plugin ended the turn on purpose — its upstream's stream
	// died mid-call, and the tool call it was reading, written as text,
	// can't go on as the answer (plugins#38: the turn ends as an error
	// "the gateway can retry or fail over"). The cut isn't the account's
	// doing: the request is asked again, and nobody rests (#2873)
	failCut = "cut"
	// failLocalCapacity: magpie's own local plugin host could not admit the
	// call within its wait because all local call/stream slots were occupied
	// (#10946) — nothing reached the provider, so nobody rests
	failLocalCapacity = "local_capacity"
	// failRuntime: the Bun magpie's plugins run on isn't on this computer
	// yet, still downloading or its download failed (plugin.BunNotReadyError,
	// #11615) — nothing reached the provider, so nobody rests
	failRuntime = "plugin_runtime"
	// failUnsafe: the plugin installed has a hole a message could run a
	// command through (plugin.UnsafeError), and is sent nothing until it is
	// updated — nothing reached the provider, so nobody rests
	failUnsafe = "plugin_unsafe"
	// failHeld: the provider's plugin holds this conversation back itself
	// (conversationHeld): WorkBuddy's, once two accounts' sign-ins were
	// ended in it within minutes (plugins#2156) — nothing reached the
	// provider, so nobody rests
	failHeld = "conversation_held"
	// failNotLoaded: the plugin host runs without the provider's plugin,
	// which failed as it loaded or couldn't be read (plugin.NotLoadedError,
	// #11746) — nothing left this computer, so nobody rests
	failNotLoaded = "plugin_not_loaded"
	// failStuck: a plugin, this provider's or another's, held the host they
	// all run in, and magpie ended it (plugin.ErrHostStuck) — nobody rests,
	// and no other plugin's account is asked the same at once: what the
	// request says may be what a plugin was held by
	failStuck = "plugin_stuck"
)

// pluginHostNoRoom reports whether a failed reply is magpie's own local plugin
// host refusing admission (plugin.ErrTooManyCalls, #10946): never the
// provider's fault, never triggers a provider cooldown or overload rest.
func pluginHostNoRoom(status int, body []byte) bool {
	return status == http.StatusServiceUnavailable && bodyHas(body, plugin.ErrTooManyCalls.Error())
}

// pluginHostFail is why magpie's own plugin host didn't take a call, "" for
// any other failed reply: no slot free (failLocalCapacity), no Bun to run
// on yet (failRuntime), a version of the plugin with a hole (failUnsafe),
// a plugin that didn't load (failNotLoaded), or the host ended because a
// plugin held it (failStuck).
// Every account of it would have met the same, and it is no vendor's word,
// so none rests for it.
//
// Read as the account's own 502, a Bun being downloaded again rested each
// WorkBuddy account in turn, and they were still set aside once it was there
// (#11615: ~/.cache cleared, the download at 35 KB/s).
func pluginHostFail(status int, body []byte) string {
	switch {
	case pluginHostNoRoom(status, body):
		return failLocalCapacity
	case status == http.StatusServiceUnavailable && bodyHas(body, plugin.BunNotReadyWords):
		return failRuntime
	case status == http.StatusServiceUnavailable && bodyHas(body, plugin.UnsafeWords):
		return failUnsafe
	case status == http.StatusServiceUnavailable && bodyHas(body, plugin.NotLoadedWords):
		return failNotLoaded
	case status == http.StatusServiceUnavailable && bodyHas(body, plugin.ErrHostStuck.Error()):
		return failStuck
	}
	return ""
}

// pluginHostErr is pluginHostFail for the error itself, before it is a reply.
func pluginHostErr(err error) bool {
	var noBun *plugin.BunNotReadyError
	return errors.Is(err, plugin.ErrTooManyCalls) || errors.Is(err, plugin.ErrHostStuck) || errors.As(err, &noBun) || pluginAloneErr(err)
}

// pluginAloneErr is pluginHostErr for a fault of one plugin's: a hole it is
// held back for, or a load that failed.
func pluginAloneErr(err error) bool {
	var unsafe *plugin.UnsafeError
	var notLoaded *plugin.NotLoadedError
	return errors.As(err, &unsafe) || errors.As(err, &notLoaded)
}

// pastHost is who of the candidates left may still answer after magpie's
// plugin host didn't take c's call for why: any but a plugin's, as they
// share the host, or, for a plugin with a hole or one that didn't load
// (failUnsafe, failNotLoaded), any but c's own provider's.
func pastHost(why string, left []candidate, c *candidate) []candidate {
	if why == failUnsafe || why == failNotLoaded {
		return elsewhere(left, c)
	}
	return nonPluginCandidates(left)
}

// loopErrType is the usage log's ErrType for a reply ended for looping
// (#1359), told apart from what vendors call their errors.
const loopErrType = usage.LoopErrType

// reloopedError is a try's error once its reasoning was found stuck in a
// loop before it said anything, and it was let go for the request to ask
// again (#2436).
const reloopedError = "the model's reasoning was stuck in a loop before it said anything; asked again"

// proxyDown is the error Go gives when the proxy itself can't be reached,
// over HTTP (proxyconnect) or SOCKS (socks connect).
var proxyDown = lazyre.New(`proxyconnect |socks connect `)

// recordWords are Go's TLS words for a stream a box between mangled: a
// record that fails its MAC, or a header that is no record's. The connection
// is dead, and the vendor never read a request it could answer. netproxy's
// recordError reads the same words from an error to speak HTTP/1.1 to the
// host after one.
//
// A plugin's fetch says the same in Bun's words: from Bun 1.4.4 any TLS
// error on a connection, a record mangled mid-reply as much as a server
// that doesn't speak TLS, is "EPROTO: The TLS handshake failed. Does the
// server speak TLS on this port?", where 1.4.3 said ECONNRESET. A Devin
// reply broken off so (buaoye on Discord) rested the account as its own
// failure. Node says EPROTO for a TLS record error too; Go never does, so
// recordError needs no such word.
var recordWords = lazyre.New(`bad record MAC|received record with version|oversized record received|\bEPROTO\b`)

// errScanCap bounds how much of an oversized failed reply error
// classifiers scan (#10841): a plain 24MB error body spent ~13s in
// failure()'s regexes (demanded/demandRefused and the rest). Real
// upstream errors put their message, code, or trailing summary near the
// start or end; keeping the first and last half preserves both without
// scanning megabytes of filler. Bodies up to errScanCap are returned as
// is, with zero allocation.
const errScanCap = 16 << 10

func errScanBytes(b []byte) []byte {
	if len(b) <= errScanCap {
		return b
	}
	half := errScanCap / 2
	head := b[:half]
	for trim := 0; trim < utf8.UTFMax-1 && len(head) > 0; trim++ {
		r, sz := utf8.DecodeLastRune(head)
		if r != utf8.RuneError || sz != 1 {
			break
		}
		head = head[:len(head)-1]
	}
	tail := b[len(b)-half:]
	for trim := 0; trim < utf8.UTFMax-1 && len(tail) > 0 && !utf8.RuneStart(tail[0]); trim++ {
		tail = tail[1:]
	}
	out := make([]byte, 0, len(head)+1+len(tail))
	out = append(out, head...)
	out = append(out, '\n')
	out = append(out, tail...)
	return out
}

// appendDecodedUnicode appends a \uXXXX-decoded view of b when b was cut
// by errScanBytes and therefore may no longer be valid JSON for
// catalog.Words. Handles surrogate pairs too.
func appendDecodedUnicode(b []byte) []byte {
	if !bytes.Contains(b, []byte(`\u`)) {
		return b
	}
	out := make([]byte, len(b), len(b)*2+1)
	copy(out, b)
	out = append(out, '\n')
	hex4 := func(s []byte) (rune, bool) {
		if len(s) < 4 {
			return 0, false
		}
		var v rune
		for i := range 4 {
			c := s[i]
			switch {
			case c >= '0' && c <= '9':
				v = v*16 + rune(c-'0')
			case c >= 'a' && c <= 'f':
				v = v*16 + rune(c-'a'+10)
			case c >= 'A' && c <= 'F':
				v = v*16 + rune(c-'A'+10)
			default:
				return 0, false
			}
		}
		return v, true
	}
	for i := 0; i < len(b); {
		if b[i] == '\\' && i+6 <= len(b) && b[i+1] == 'u' {
			if r1, ok := hex4(b[i+2 : i+6]); ok {
				i += 6
				if utf16.IsSurrogate(r1) && i+6 <= len(b) && b[i] == '\\' && b[i+1] == 'u' {
					if r2, ok := hex4(b[i+2 : i+6]); ok {
						if dec := utf16.DecodeRune(r1, r2); dec != utf8.RuneError {
							r1 = dec
							i += 6
						}
					}
				}
				out = utf8.AppendRune(out, r1)
				continue
			}
		}
		out = append(out, b[i])
		i++
	}
	return out
}

// stripURLs removes URLs before matching error words, avoiding regex
// allocation when no URL scheme separator is present.
func stripURLs(b []byte) []byte {
	if !bytes.Contains(b, []byte("://")) {
		return b
	}
	return urlWords.ReplaceAll(b, nil)
}

// hasFoldASCII reports whether b contains the lowercase ASCII needle in
// any ASCII case, with zero allocation.
func hasFoldASCII(b []byte, needle string) bool {
	n := len(needle)
	if n == 0 {
		return true
	}
	if len(b) < n {
		return false
	}
	// lo and up are the next place of each case of its first letter, looked
	// for again only once passed: from every place anew, a body of the one
	// case and none of the other was read to its end at every byte
	starts := b[:len(b)-n+1]
	next := func(c byte, from int) int {
		if k := bytes.IndexByte(starts[from:], c); k >= 0 {
			return from + k
		}
		return len(starts)
	}
	first, upper := needle[0], needle[0]
	lo, up := next(first, 0), len(starts)
	if first >= 'a' && first <= 'z' {
		upper = first - 'a' + 'A'
		up = next(upper, 0)
	}
	for {
		i := min(lo, up)
		if i == len(starts) {
			return false
		}
		if foldIs(b[i:i+n], needle) {
			return true
		}
		if i == lo {
			lo = next(first, i+1)
		} else {
			up = next(upper, i+1)
		}
	}
}

// foldIs says b is w (lower case ASCII) in any case.
func foldIs(b []byte, w string) bool {
	if len(b) != len(w) {
		return false
	}
	for k := range len(w) {
		if c := b[k] | 0x20; c != w[k] {
			return false
		}
	}
	return true
}

// wordsOfCapped is wordsOf on an already-unechoed body bounded by errScanBytes
// (cut reports whether errScanBytes trimmed it).
func wordsOfCapped(raw []byte, cut bool) []byte {
	var w []byte
	if !cut {
		w = catalog.Words(raw)
	} else {
		w = appendDecodedUnicode(raw)
	}
	if bytes.Contains(w, pluginGloss) {
		w = bytes.ReplaceAll(w, pluginGloss, nil)
	}
	return w
}

// wordsOfUnechoed is wordsOf on a body that unechoed has already run on.
func wordsOfUnechoed(body []byte) []byte {
	return wordsOfCapped(errScanBytes(body), len(body) > errScanCap)
}

// wordsOf is catalog.Words: an error body as its words are matched, with
// the strings of a JSON body that escapes what isn't ASCII decoded (#1669),
// bounded to errScanCap when oversized (#10841), and without what a plugin
// adds of its own (pluginGloss) or the request a relay echoes (provider.Unechoed).
func wordsOf(body []byte) []byte {
	return wordsOfUnechoed(provider.Unechoed(body))
}

// pluginGloss is what the AutoClaw plugin says of its own after AutoClaw's
// words, in a 401 or 403 whose sign-in it found good on the wallets route
// (magpie-community/plugins packages/autoclaw, keptRefusal): how it
// checked, not why AutoClaw refused. Its "credits" read as the account
// out of credit (creditWords) whatever AutoClaw had said: "We're
// experiencing high demand right now" rested each of 煮酒's three accounts
// half an hour "until someone tops it up", 4,618 credits left (Discord,
// 12-07). The words are matched without it; the error is shown whole.
var pluginGloss = []byte("while the credits route takes the same sign-in, so the account is not signed out")

// carriedStatus is the status an error a reply carried under a success
// status stands for: an `error` event, or a `{"error":{…}}` body, sent
// with HTTP 200, is read as streamStatus reads an error in a stream, so
// it fails as the same error would with its real status. Read as the
// 200 it came with, OpenAI's "Rate limit reached for gpt-6.1-sol … on
// tokens per min (TPM) … Please try again in 6ms." held usedUpWords'
// "limit reached" and rested the account as out of quota (monater on
// Discord), where its 429 is a minute's rate limit. The status the error
// object names for itself comes first (#4855: a plugin's in-stream frame
// is the only place its runtime can say one); words streamStatus doesn't
// know (its 502) keep the 200, and read as before; any other status is
// the reply's own, but for a relay's 5xx saying its accounts' allowance is
// used up (poolSpent), which is a 429, and a 400 refusing the API key
// (keyRefused), which is a 401.
func carriedStatus(status int, body []byte) int {
	if status >= 500 && poolSpent.Match(wordsOf(body)) {
		return http.StatusTooManyRequests
	}
	if keyRefused(status, body) {
		return http.StatusUnauthorized
	}
	if status < 200 || status >= 400 {
		return status
	}
	cut := errScanBytes(body)
	if said := namedStatus(cut); said != 0 {
		return said
	}
	if said := streamStatus(string(wordsOf(cut))); said != http.StatusBadGateway {
		return said
	}
	return status
}

// failure says why a reply failed, from what the vendor said: never from
// the request a relay echoes in its error (provider.Unechoed).
func failure(status int, body []byte) string {
	body = provider.Unechoed(body)
	status = carriedStatus(status, body)
	raw := errScanBytes(body)
	return failureWords(status, raw, wordsOfCapped(raw, len(body) > errScanCap))
}

func failureWords(status int, raw, body []byte) string {
	if why := pluginHostFail(status, raw); why != "" {
		return why
	}
	if status == http.StatusBadGateway && (proxyDown.Match(raw) || recordWords.Match(raw) || bodyHas(raw, closedUnsentWords) || bodyHas(raw, stalledWords) || bodyHas(raw, egress.HeldWords) || bodyHas(raw, visitorHeldWords)) {
		// the proxy didn't take the connection, the network closed each new
		// one before the request was sent (errClosedUnsent), or a box
		// between mangled the TLS stream under it (recordWords): nothing
		// the vendor could read reached it, and the account is as good as
		// it was. Read as the account's failure, it rested ChatGPT accounts
		// whose window was full till the window renewed, days off, shown as
		// "502 · 失败" (dealyang_ on X). A Claude request magpie held for
		// its way out's region (egress.Hold) never left either, nor one of a
		// visitor's comment held from a subscription (heldFromVisitors)
		return failProxy
	}
	if _, ok := provider.Verification(raw); ok && (status == 401 || status == 403) {
		return failVerify
	}
	switch {
	case status >= 400 && historyRefusedWords.Match(body):
		// the request's history turned away as not the one the vendor
		// signed (historyRefused): whatever else the body says, it is no
		// account's credit, quota or rate. Read after the credit words,
		// the bridge's 500 with ~590KB of the session echoed in it read as
		// out of credit on the Routing page (_iryssss on X, v0.1.6858)
		return failOther
	case bodyHas(body, claudeTUIErrLead):
		// magpie's own error for Claude Code's interactive mode refusing
		// or failing to start: its quoted TUI screen can mention a usage
		// limit (such as the cold-resume dialog's "5-hour usage limit"),
		// which is not an account out of quota, credit, or rate-limited
		return failOther
	case cutWords.Match(body):
		// a plugin ended the turn on purpose: its upstream's stream died
		// mid-call, and the call it was reading isn't the answer
		// (plugins#38). The cut is transient and nobody's fault — the next
		// answer mostly isn't one — so the request is asked again, and
		// nobody rests (#2873)
		return failCut
	case restrictedSaid(status, body):
		return failRestricted
	case overflowed(status, body):
		// Kimi's "exceeded model token limit" is the conversation's
		// length, not the plan's
		return failOther
	case demandRefused(status, body):
		// the vendor too busy for anyone just now, whatever else it says
		// ("or upgrade to a monthly subscription for priority access"):
		// its moment, not the account out of credit or quota (煮酒 on
		// Discord, 12-07). A 429 is a rate limit's short rest; any other
		// status rests the model a moment (vendorOverloaded)
		if status == http.StatusTooManyRequests {
			return failRate
		}
		return failOther
	case status == 402 && usedUpWords.Match(body) && !creditWords.Match(body) && !bodyHas(body, "insufficient_quota"):
		// a 402 that says a usage limit and nothing of money is out of
		// quota, not of credit: Factory's "You've reached your weekly
		// standard usage limit (resets in …). Switch to Droid Core …" is
		// Standard's pool, which counts some models only, and read as the
		// account out of credit it rested Droid Core with it (#1979)
		return failQuota
	case status == 402, creditWords.Match(body) && (status != 429 || brokeWords.Match(body)),
		bodyHas(body, "insufficient_quota") && !minuteRate(body):
		return failCredit
	case status == 429 && (resetsWhen.Match(body) || zhipuResets.Match(body) || resetsDated.Match(body)):
		// out until the time it names, in whichever language it said so:
		// WorkBuddy's Chinese refusal read as out of quota (用量), its
		// English one as a rate limit, and each rested its own fallback
		// (#1669). Zhipu's 1308 and 1310 name theirs without a zone
		// (zhipuResets): through its Anthropic endpoint, typed
		// rate_limit_error, "[1308][已达到 5 小时的使用上限。您的限额将在 …
		// 重置。]" read as a rate limit, so no reading of the key's windows
		// lifted it, and a window reset on Zhipu's side was refused here
		// till the old time (#3013, ColinWOoOOooo on X). A date written
		// in words too (resetsDated): Token Harbor's "period starts on 8 Dec
		// 2026 at 12:56 UTC" read as a minute's rate limit (Boss_Xiaoyin)
		return failQuota
	case concurrentLimitWords(status, body):
		// too many requests in flight at once (such as Kimi Code's 403
		// access_terminated_error "You've reached your concurrent request
		// limit…"): transient like a rate limit, not a plan's quota spent
		return failRate
	case status == 429 && minuteRate(body):
		// a limit per minute, whatever it calls itself: back in a
		// minute, not a plan used up (minuteWords)
		return failRate
	case status == 429 && shortBurstRate(body):
		// a short-window usage/traffic spike ("短时间内使用量较高，请稍后再试",
		// #10845): its "使用量" contains "用量" (plannedWords/usedUpWords), but
		// with no reset time, balance or plan-limit words beside it, it is a
		// transient rate limit, not an exhausted quota
		return failRate
	case status == 429 && !creditWords.Match(body) && backSoon(body):
		// back within a wait a provider's patience can cover, as it says
		// itself, whatever else it says: a LAN aggregator's "Usage has
		// exceeded the frequency limit. … Your usage limit for the
		// original model will reset in 1 minutes." read as a plan used up
		// ("usage limit") and went to the agent at once, never waited
		// for (zoecats on Discord). A limit that says it is back in
		// hours stays out of quota below
		return failRate
	case status == 429 && rateWords.Match(body) && !plannedWords.Match(stripURLs(body)):
		return failRate
	case status >= 500 && quotaCodes.Match(body), status < 500 && usedUpWords.Match(body), status == 429 && plannedWords.Match(body):
		return failQuota
	case status == 429:
		return failRate
	case accountInactive(status, raw):
		// the account's, not the request's, so a mate saying it too takes
		// back no rest (forbiddenAlike). Read last: a body that also says
		// its credit, quota or rate is that, as before
		return failRestricted
	}
	return failOther
}

// concurrentLimit says a 403 or 429 refusal is a concurrency cap on
// in-flight requests (concurrentWords), not a longer usage window or a
// spent balance.
func concurrentLimit(status int, body []byte) bool {
	if status != http.StatusForbidden && status != http.StatusTooManyRequests {
		return false
	}
	return concurrentLimitWords(status, wordsOf(body))
}

func concurrentLimitWords(status int, w []byte) bool {
	if status != http.StatusForbidden && status != http.StatusTooManyRequests {
		return false
	}
	w = stripURLs(w)
	return concurrentWords.Match(w) && !creditWords.Match(w) && !brokeWords.Match(w) &&
		!resetsWhen.Match(w) && !zhipuResets.Match(w) && !resetsDated.Match(w) &&
		!concurrentLongWords.Match(w)
}

// minuteRate says a 429's words name a limit per minute or less
// (minuteWords), and nothing longer or spent beside it: no longer window
// (longWords), no balance spent (brokeWords). Words in a link don't
// count. A body carrying the quota code insufficient_quota reads here
// too when its words say a rate: SenseNova's token-plan gateway answers
// its throttle with the code beside the type rate_limit_error and the
// message "inference exceeds tpm/rpm limit" over a pool half up — read
// from its body it was out of credit, from the words magpie gave the
// agent a rate limit, and the same text was both the same day (#5006).
// The code is the gateway's throttle code, not its balance: OpenAI's own
// out-of-credit (its message names no rate) reads credit as before.
func minuteRate(body []byte) bool {
	body = stripURLs(body)
	return minuteWords.Match(body) && !longWords.Match(body) && !brokeWords.Match(body)
}

// shortBurstRate says a 429's words name a short-window usage or traffic
// spike (shortBurstWords), not a balance spent or a plan's allowance used
// up. The phrase itself is stripped before checking plan/long words so its
// "使用量" isn't mistaken for a plan's "用量", while any real quota, reset
// or balance wording beside it still wins.
func shortBurstRate(body []byte) bool {
	if !shortBurstWords.Match(body) {
		return false
	}
	rest := shortBurstWords.ReplaceAll(stripURLs(body), nil)
	return !brokeWords.Match(rest) && !creditWords.Match(rest) && !plannedWords.Match(rest) && !longWords.Match(rest)
}

// dashScopeTokenRate: DashScope's (Model Studio's) 429 for the tokens
// per minute or second its account is allowed, which it words as a
// quota: Throttling.AllocationQuota "Allocated quota exceeded, please
// increase your quota limit.", or in OpenAI's shape insufficient_quota
// "You exceeded your current quota, please check your plan and billing
// details." — both "超出TPM/TPS限制" in its error-code list
// (help.aliyun.com/zh/model-studio/error-code). Its free allowance used
// up ("Free allocated quota exceeded."), its Coding Plan's hour, week or
// month ("hour allocated quota exceeded") and arrears (400 Arrearage) are
// worded otherwise. OpenAI's own insufficient_quota is out of credit, so
// this is DashScope's alone.
var dashScopeTokenRate = lazyre.New(`Allocated quota exceeded, please increase your quota limit|"(?:code|type)"\s*:\s*"insufficient_quota"`)

// dashScopeRate says p is DashScope and its 429 is a rate per minute or
// second (dashScopeTokenRate), not its free allowance or a plan's window.
func dashScopeRate(p provider.Provider, status int, body []byte) bool {
	if status != http.StatusTooManyRequests || !dashScope(p) {
		return false
	}
	w := wordsOf(body)
	if bodyHas(bytes.ToLower(w), "free allocated quota") || longWords.Match(stripURLs(w)) {
		return false
	}
	return dashScopeTokenRate.Match(w)
}

// failureOf says why c's reply failed: a Claude account's sign-in that
// Anthropic refused is told as one (provider/claude_auth.go), passed over
// till it is signed in again; another vendor saying the same words fails
// as failure says, and rests as before.
func failureOf(c *candidate, status int, body []byte) string {
	body = provider.Unechoed(body)
	status = carriedStatus(status, body)
	raw := errScanBytes(body)
	w := wordsOfCapped(raw, len(body) > errScanCap)
	if status >= 400 && historyRefusedWords.Match(w) {
		return failOther // the request's history, before any vendor's own words (failure)
	}
	if status >= 400 && c.p.Account != nil && c.p.Account.Agent == "claude" && provider.ClaudeSignInRequired(string(raw)) {
		return failAuth
	}
	// a subscription's sign-in its vendor revoked (#1793): no wait mends it
	if provider.RevokedAccount(c.p.Account) && provider.SignInRevoked(status, raw) {
		return failAuth
	}
	// an account its own code marks signed out, refused (signed_out.go):
	// its plugin, GitHub or a refused refresh said so, so no wait mends it
	if signedOutRefused(c, status) {
		return failAuth
	}
	if restrictedRefused(c.p, status, raw) {
		return failRestricted
	}
	if wbQueued(c.p, status, raw) {
		return failOther // the model's queue, not the account's limit
	}
	if dashScopeRate(c.p, status, raw) {
		return failRate
	}
	if arkAccountOut(c.p, status, raw) {
		// Volcengine Ark's plan expired or its balance overdue: the
		// account's money, not the model or the request (ark_subscription.go)
		return failCredit
	}
	if grokBalanceOut(c.p, status, raw) || copilotQuotaOut(c.p, status, raw) || vercelPassOut(c.p, status, raw) != "" {
		return failQuota
	}
	f := failureWords(status, raw, w)
	if f == failCredit && status == 429 && antigravityPoolSpent(c, failQuota, raw) && !brokeWords.Match(w) {
		// agy-tui puts the code insufficient_quota on a pool used up too, so
		// the code alone read as the account out of credit and rested its
		// other pool until this one's reset (#11935). The refusal is the
		// model's pool, straight or through a relay, unless its words are of
		// money
		return failQuota
	}
	if f == failOther && unreached(c, status, raw) {
		// no reply from the account's host: the way there, not the
		// account (unreached.go)
		return failUnreached
	}
	return f
}

// Grok Build's 402 for a plan's allowance spent says "Grok Build usage
// balance exhausted". Its "balance" reads as money (creditWords), but the
// allowance is a window that renews, and the usage card knows when.

// grokBalanceOut says p, a Grok account (the plugin's, either id), was
// refused with a 402 because its allowance is used up. That rests as out of
// quota, until the window it filled renews (restAfter), not as out of
// credit for half an hour (@justacati on X). Another vendor's 402 is its own.
func grokBalanceOut(p provider.Provider, status int, body []byte) bool {
	if status != http.StatusPaymentRequired || p.Account == nil {
		return false
	}
	switch p.Account.UsageAgent() {
	case "plugin:grok", "plugin:grok-plugin":
		return bytes.Contains(bytes.ToLower(wordsOf(body)), []byte("usage balance exhausted"))
	}
	return false
}

// copilotQuotaOut says p is a Copilot account (magpie's own sign-in) and
// GitHub refused it with a 402. GitHub's own client reads every 402 from
// Copilot as its quota exceeded (vscode-copilot-chat's chatMLFetcher:
// ChatFailKind.QuotaExceeded, "Free tier quota exceeded" when the body
// says nothing more; getQuotaHitMessage words it as the monthly chat
// messages, or the premium requests, used up until the allowance
// renews), never as money owed. Read as out of credit by its "payment"
// word, a Copilot account refused so rested half an hour, and alone
// left it was asked on every request all the same, refused "402
// Payment Required: payment required" after 6 to 12 seconds each, a
// Codex turn's WebSocket first (AlanOpsLab, plugins#2123). Out of quota
// it rests until the window renews, as its reading says, else
// copilotQuotaLadder, and is held (quotaHeld, copilotHeld). Another
// vendor's 402 is its own.
func copilotQuotaOut(p provider.Provider, status int, body []byte) bool {
	return status == http.StatusPaymentRequired && copilotAccount(p)
}

// Vercel AI Gateway's refusals of a key scoped to Vercel Token Pass
// (vercel.com/docs/ai-gateway/token-pass, Errors, as of 2026-12-17):
// a 429 rate_limit_exceeded "Your Vercel Token Pass 5-hour limit is used
// up." with the reset time in UTC after it and Retry-After the seconds
// till then, and a 403 no_providers_available "Your Vercel Token Pass
// credits are used up until your next billing cycle." Both are the
// pass's allowance spent, not the key's sign-in, nor a rate (justacati
// on X).
var (
	vercelWindowWords = lazyre.New(`(?i)token pass 5-hour limit is used up`)
	vercelSpentWords  = lazyre.New(`(?i)token pass credits are used up`)
)

// vercelWindow is how long a Token Pass's window runs: a Retry-After it
// sends is trusted up to this, past longestWait's hour.
const vercelWindow = 5 * time.Hour

// vercelPassOut says p, a key at Vercel AI Gateway, was refused because
// its Token Pass is used up: "window" for the 5-hour limit (a 429),
// "month" for the credits until the next billing cycle (a 403); "" for
// any other reply, or another vendor's same words. Out of quota either
// way: the window's rests until the time it names, else its Retry-After
// (up to vercelWindow); the month's names no day the key can read (a
// scoped key is refused /v1/credits, where the pass's resets_at is told),
// so it climbs copilotQuotaLadder, asked again at most a day after the
// cycle renews. Read as out of credit before, the month's rested half an
// hour "until someone tops it up", which no top-up does for a scoped key;
// the window's Retry-After was cut to an hour when its words named no
// time magpie reads, and it was asked again and refused each hour.
func vercelPassOut(p provider.Provider, status int, body []byte) string {
	if p.Account != nil || !catalog.VercelGateway(p.Base(provider.Chat)) {
		return ""
	}
	w := wordsOf(body)
	switch {
	case status == http.StatusTooManyRequests && vercelWindowWords.Match(w):
		return "window"
	case status == http.StatusForbidden && vercelSpentWords.Match(w):
		return "month"
	}
	return ""
}

// copilotQuotaLadder is how long a Copilot account refused 402 sits out
// when neither GitHub (Retry-After, a reset) nor its reading (a window
// full) says when it is back (copilotBackoff): its allowance is a
// month's, renewed on its quota_reset_date, so each refusal after a rest
// ended rests it longer, up to a day. A reading that finds the window
// renewed lifts it (renewed), and so does "Try now".
var copilotQuotaLadder = []time.Duration{quotaRest, time.Hour, 4 * time.Hour, 12 * time.Hour, 24 * time.Hour}

// copilotBackoff is the rest of c, a Copilot account refused 402 with no
// time named (or a Vercel key its Token Pass's month used up,
// vercelPassOut), and its rung on copilotQuotaLadder: the same rung while
// the last rest still runs, one up once it has ended, kept under the
// account or its model alike. An answer, or "Try now", starts it over.
func copilotBackoff(c *candidate, now time.Time) (time.Duration, int) {
	n := 1
	restingUntil.Lock()
	for _, id := range []string{c.restKey(), c.restID()} {
		prev, ok := restingUntil.note[id]
		if !ok || prev.Why != failQuota || prev.By != "quota" || prev.Failures == 0 {
			continue
		}
		if until, had := restingUntil.m[id]; had && now.Before(until) {
			n = max(n, prev.Failures)
		} else if had {
			n = max(n, prev.Failures+1)
		}
	}
	restingUntil.Unlock()
	n = min(n, len(copilotQuotaLadder))
	return copilotQuotaLadder[n-1], n
}

// restrictedSaid says an error is one magpie already put in words as an
// account its vendor restricted: WorkBuddy's 11140 as the built-in
// translates it, or as the plugin does, both ending in
// provider.WBRestrictedHint, ZCode's Start Plan 3012 as the ZCode
// plugin puts it (provider.ZCodeRestrictedHint, plugins#348), and GitHub
// turning a Copilot account away under its terms (provider.CopilotToSHint,
// yidasanqian on X), an account its vendor says it suspended
// (provider.SuspendedHint), and xAI's denying one its chat endpoint
// (provider.XAIDeniedHint). magpie's own words, which no vendor says, so
// they are read whoever answered.
func restrictedSaid(status int, body []byte) bool {
	return status >= 400 && (bodyHas(body, provider.WBRestrictedHint) || bodyHas(body, provider.ZCodeRestrictedHint) || bodyHas(body, provider.CopilotToSHint) ||
		provider.SaysSuspended(body) || bodyHas(body, provider.XAIDeniedHint))
}

// restrictedRefused says p's vendor restricted the account: magpie's words
// for it (restrictedSaid), or WorkBuddy's own answer as it came — its code
// 11140 or its displayMsg's words — from a WorkBuddy account, the
// built-in's or the plugin's. Another vendor's code 11140 is its own, and
// isn't read so. Nor is another vendor's "suspended", which is credit's
// most often (creditWords): those whose own words for a suspended account
// are known are read from their accounts alone (provider.SuspendedBy).
func restrictedRefused(p provider.Provider, status int, body []byte) bool {
	w := wordsOf(body)
	if restrictedSaid(status, w) {
		return true
	}
	return isWorkBuddy(p) && provider.WBRestricted(status, w) || googleSuspended(p, status, body) || claudeAccountOff(p, status, body) || siwcNotEligible(p, status, body) ||
		p.TurnedAway(status, body)
}

// siwcNotEligible says OpenAI won't let p, a ChatGPT API account, share
// its ChatGPT plan through the API (provider.SIWCNotEligible: 403
// subscription_sharing_user_not_eligible, "The ChatGPT user is not
// eligible for subscription sharing.", zyh6036 on X). A ruling on the
// account, by OpenAI's plan or policy, that no model or request changes:
// read as any 403 it rested a minute, doubling to ten, and was asked, and
// refused, every ten minutes for good, which OpenAI says not to do. It
// rests as ineligible until the user checks it again (disabledRest), and
// the request goes on to the next account or member (riskRefused leaves
// them in). Another provider's same words are its own.
func siwcNotEligible(p provider.Provider, status int, body []byte) bool {
	if p.Account == nil || p.Account.Agent != provider.ChatGPTAPIID {
		return false
	}
	return provider.SIWCNotEligible(status, wordsOf(body))
}

// claudeOffWords are Anthropic's, and Claude Code's, words for an account
// that can serve nothing more: its organization disabled ("API Error: 400
// {"type":"error","error":{"type":"invalid_request_error","message":"This
// organization has been disabled."}}", Claude Code's errors page; the
// same as a 403 permission_error), the claude.ai account put on hold
// ("Your account is on hold and can't use Claude Code. View details or
// appeal: https://claude.ai/restricted", account_on_hold), and an
// organization that turned off Claude subscription sign-in for Claude
// Code (oauth_org_not_allowed; the API's "OAuth authentication is
// currently not allowed for this organization."), and a flagged account's
// "Your account can't receive replies from Claude right now" (Claude's
// apps show it as 「您的账户暂时无法接收 Claude 的回复」; RiverOnVenus on X
// got 403s in a group with it; the English words are from a user's report,
// not Anthropic's docs). Either apostrophe, or "cannot". None is about the
// model or what was asked: the same request is served by another account.
var claudeOffWords = lazyre.New(`(?i)this organization has been disabled|account is on hold and can(?:'|\x{2019}|no)t use Claude|organization has disabled Claude subscription access|OAuth authentication is currently not allowed for this organization|account can(?:'|\x{2019}|no)t receive (?:replies|responses) from Claude`)

// claudeAccountOff says Anthropic turned p, a Claude subscription account
// or a key on Anthropic's own API, off (claudeOffWords). Read as any
// failure, a disabled account answered 400 and its group stopped there,
// its next members never asked (Ramon317317 on X: a Claude account
// flagged mid-use, and the group didn't move on); now it rests as one its
// vendor restricted, until an appeal, and the request goes on to the
// next member and the provider's other accounts (riskRefused leaves them
// in). A relay's same words are about the relay's own account behind it,
// and its other keys may still answer: read as any failure there.
func claudeAccountOff(p provider.Provider, status int, body []byte) bool {
	if status < 400 || status >= 500 {
		return false
	}
	if a := p.Account; a != nil {
		if a.Agent != "claude" {
			return false
		}
	} else if provider.HostOf(p.Base(provider.Anthropic)) != "api.anthropic.com" {
		return false
	}
	return claudeOffWords.Match(wordsOf(body))
}

// googleToS is Google's 403 PERMISSION_DENIED for a Code Assist account it
// suspended: "This service has been disabled in this account for violation
// of Terms of Service. Please submit an appeal to continue using this
// product." (bestony on Discord, an Antigravity account, 11-06).
var googleToS = lazyre.New(`(?i)disabled in this account for violation of Terms of Service`)

// googleSuspended says Google suspended p, an account signed in to
// Antigravity or Gemini CLI, for its terms (googleToS): the account, not
// the model or the request, until an appeal goes through. Read as any
// failure, it rested a minute, doubling to ten, and was asked again, and
// refused, every ten minutes for good. Another vendor's same words are its
// own, and aren't read so.
func googleSuspended(p provider.Provider, status int, body []byte) bool {
	if status != http.StatusForbidden || !googleSignIn(p) {
		return false
	}
	return googleToS.Match(wordsOf(body))
}

// googleSignIn says p is signed in to Google's Code Assist with a Google
// account: the built-in Antigravity or Gemini CLI account, or the
// community plugin's that does the same, the Antigravity plugin's (OAuth),
// agy-cli's (Google's own agy program) or agy-tui's (the same agy, driven
// through its own interactive mode). A plugin account's Agent is
// "plugin", so a suspended plugin account was read as an unknown failure
// and asked again every few minutes (plugins#1148). agy-tui was left out:
// its "Third-party quota reached" on Opus rested the whole account, and
// Gemini 4 Neon, its own pool 97% left, was answered Opus's 429 from the
// rest in 10 ms until the reset (plugins#2093, evan-hakuya).
func googleSignIn(p provider.Provider) bool {
	switch accountAgent(p) {
	case "antigravity", "gemini":
		return true
	}
	switch p.PluginProvider() {
	case "antigravity", "agy-cli", "agy-tui":
		return true
	}
	return false
}

// isWorkBuddy is whether p is a WorkBuddy account, either build's: the
// built-in's, or the WorkBuddy plugin's.
func isWorkBuddy(p provider.Provider) bool {
	return p.OnWorkBuddy()
}

// wbModelStateCode is WorkBuddy's 400 "Invalid request parameters".
// WorkBuddy's own error-code list puts it with 14003 and 1001 as "多与模型
// 侧状态有关" (mostly about the model's state) and says to switch models
// first ("优先切换模型重试", workbuddy.ai/docs/zh/workbuddy/
// From-Beginner-to-Expert-Guide/FAQ, 常见错误码说明).
const wbModelStateCode = 11133

// wbModelState says p, a WorkBuddy account (isWorkBuddy), answered 400 with
// code 11133 (wbModelStateCode), in any envelope WorkBuddy or its plugin
// sends it: the top-level code, data's, error's, or error's internal_code.
// It ended a group at that member with four left, while the same model had
// answered the same session five minutes before (#8096, aEgoist). The
// group's next member is asked, as after any failure another member may
// answer (holdWriter.failed), and nobody rests (restAfterMarked): it is the
// model's moment, not the account's. Another vendor's 400 with the same
// code or words is its own, and still ends the route.
func wbModelState(p provider.Provider, status int, body []byte) bool {
	if status != http.StatusBadRequest || !isWorkBuddy(p) {
		return false
	}
	var v map[string]any
	if json.Unmarshal(body, &v) != nil {
		return false
	}
	codes := []any{v["code"]}
	for _, k := range []string{"data", "error"} {
		if in, ok := v[k].(map[string]any); ok {
			codes = append(codes, in["code"], in["internal_code"])
		}
	}
	for _, c := range codes {
		switch c := c.(type) {
		case float64:
			if c == wbModelStateCode {
				return true
			}
		case string:
			if strings.TrimSpace(c) == strconv.Itoa(wbModelStateCode) {
				return true
			}
		}
	}
	return false
}

// modelMoment is the rest of a failure that is the model's moment, not the
// account's (WorkBuddy's 400 11133, wbModelState, #8096; its queue,
// wbQueued, #11492): the account is
// as good as it was, so none is set aside and the failure counts nowhere.
func modelMoment(why string, status int, now time.Time) Rest {
	return Rest{Why: why, Status: status, By: "off", Until: now}
}

// openRouterSharedPool says an OpenRouter free model was refused by the
// provider's shared pool, rather than by OpenRouter's account-wide free tier.
func openRouterSharedPool(body []byte) bool {
	var reply struct {
		Error struct {
			Metadata struct {
				LimitSource string `json:"limit_source"`
			} `json:"metadata"`
		} `json:"error"`
	}
	return json.Unmarshal(body, &reply) == nil && reply.Error.Metadata.LimitSource == "upstream_provider_shared_pool"
}

// Rest is why a candidate sits out after a failure, and until when.
type Rest struct {
	Why    string    `json:"why"`    // failCredit, failQuota, failRate, failOther
	Status int       `json:"status"` // what it answered
	Until  time.Time `json:"until"`
	// By is what set how long: "credit" (half an hour, a key longer each
	// time again: creditLadder), "retry-after" (the
	// vendor's own headers), "resets" (the time Claude Code gave), "window"
	// (the allowance window it filled renews), "quota" (no word of when),
	// "cooldown" (a minute), "backoff" (longer each time it fails again,
	// or is rate limited again as soon as it is back), "restricted" (the
	// vendor restricted the account: two hours, or until lifted by hand),
	// "disabled" (the vendor disabled the account for its terms, Vendor
	// names it: until the user acts, disabledRest), "ineligible" (OpenAI
	// won't let a ChatGPT API account share its plan, siwcNotEligible:
	// until the user acts, disabledRest),
	// "turned-away" (xAI refused the account three requests in a row, or
	// denied it its chat endpoint: a quarter of an hour, twice as long each
	// time again, not asked meanwhile; Failures how many in a row,
	// restTurnedAway),
	// "off" (no rest: its provider is set not to rest after an unknown
	// failure, provider.RestCapOff), "once" (no rest: an account a
	// provider keeps at once failed a 5xx the first time in a row, its
	// failure counted; keepAtOnce), "rate-off" (no rest: rate limited,
	// nothing says its quota is used up, and its provider rests only for
	// that, provider.RateRestOff), "suspended" (an Azure key that
	// answered before refused 401: a day, or until its probe answers),
	// "overloaded" (its vendor too busy for the model: from 30s, twice as
	// long each spell again up to 10 minutes, Failures the spells in a
	// row; restOverload), "plan" (the account's plan doesn't have the
	// model: from half an hour up to a day, Failures how many times in a
	// row, or until the plan is read as another; planLacks).
	By       string `json:"by"`
	Failures int    `json:"failures,omitempty"` // in a row, for a backoff
	// Conversations: how many are held from it, By "conversation"
	// (ConversationHoldsUnder)
	Conversations int `json:"conversations,omitempty"`
	// Key is what it rests by, for the app to lift the rest (Unrest)
	Key string `json:"key,omitempty"`
	// Model: the one model resting, when the account or key still
	// answers its others (a pooled allowance, a model it doesn't serve);
	// "" for the account or key as a whole. The app shows the rest on
	// that model's rows only (#1960: Antigravity's Claude & GPT pool used
	// up showed gemini-3.8-flash, in a pool of its own, as out too).
	Model string `json:"model,omitempty"`
	// Link: where the vendor said to verify the account, for failVerify
	Link string `json:"link,omitempty"`
	// Vendor: who disabled the account, for a "disabled" rest ("Google"),
	// for its row to say so
	Vendor string `json:"vendor,omitempty"`
	// Probed: a key resting after an outage that names no time (a 5xx, its
	// vendor unreachable) is asked again in the background, and its rest
	// lifted as soon as it answers (rest_probe.go)
	Probed bool `json:"probed,omitempty"`
	// Error: what the vendor said, for the app to show beside "failed"
	// (GanHei37443 on X: three WorkBuddy accounts each "failed · back in
	// 16s", and nothing on the row said why)
	Error string `json:"error,omitempty"`
	// Rate: the vendor called it a rate (frequency) limit and named when
	// it lifts (rateUntilSaid). It rests as out of quota until then, and
	// the app says rate limited, not quota used up: WorkBuddy's "您的使用
	// 量已超出频率限制，将在 … 重置，您也可以切换其他模型继续使用" rests
	// one model of an account with credits left (taoxiaoxin on Discord)
	Rate bool `json:"rate,omitempty"`

	// the subscription account resting, when it is one; agent "" and its
	// provider.KeyAllowanceID for a key out of its own windows
	agent, user string
	said        string    // the error it gave, for a failVerify held
	hold        time.Time // until when a failVerify is answered without asking
	// a key out of its allowance or credit for as long as magpie guessed,
	// the vendor and the user naming no time, is held (quotaHeld) once it
	// was refused so twice in a row, not on the first refusal (first),
	// and asked again from askAt, a minute on: zoecats on Discord, a local
	// aggregator's "quota exhausted" for the moment it switched upstreams
	// held every request for 15 minutes or more
	first bool
	askAt time.Time
	// unserved: the vendor said it doesn't serve this model on this key or
	// account (modelRefused, codeAssistModelMissing). Held after a second
	// refusal in a row (unservedHeld, first), so a client retrying a dead
	// model doesn't hammer the vendor on every retry (AlanOpsLab,
	// plugins#2780: 29 404 INVALID_MODEL_ID calls in a minute).
	unserved bool
	// unsaid: one model of a key limited in words that don't say whose
	// limit it is (unsaidLimit). While it rests, another model of the key
	// refused so too rests the key.
	unsaid bool
	// there: another computer's magpie refused one of its models
	// (remoteModelRest). It routes that model there and holds its own
	// rests, and what it serves under a name can change at any moment (a
	// group moved to another vendor), so its refusal out of quota or
	// credit is never given again here without asking it (quotaHeld):
	// asked, it answers from its own hold at once, or from what it serves
	// now
	there bool
	// out, outHeader: a ChatGPT account's refusal as the backend gave it
	// (codexOutRefusal) and its x-codex-* windows, for a turn held on it
	// (timedHeld) to be told as Codex is told on its own sign-in
	out       []byte
	outHeader http.Header
}

// asksAt is when r, a key's rest out of its allowance or credit, has it
// asked again: at once after its first refusal, a minute on when magpie
// guessed how long it is out, else when it is back. Any other rest asks
// when it ends.
func (r Rest) asksAt(now time.Time) time.Time {
	switch {
	case r.first:
		return now
	case !r.askAt.IsZero() && r.askAt.Before(r.Until):
		return r.askAt
	}
	return r.Until
}

// renewed lifts the rests of a subscription account whose windows were
// just started again, as a reading of them (Allowances) finds one it was
// full in full no more: out of quota no longer. Only its rests out of
// quota, or failed with a window full ("window"), are lifted, and a
// ChatGPT account's out of its credits, which it needs no more with its
// window back; and of them only what no vendor gave the time of: a
// refusal's own word ("resets", "retry-after") stands till a window truly
// starts again (restarted), or a reset is spent — not till a reading
// merely finds the window less than full, which the vendor's usage can
// say while its own refusal stands, and lifted on that the account was
// tried and refused again every few minutes till its reset (#2718). One
// for a rate limit, another's credit or a verification stays. Told agent
// "", it is a key (provider.KeyAllowanceID) whose windows a reading found
// full no more — its limit raised, or its usage reset — and its rest out
// of them is lifted; a key's other rests aren't noted by it.
func renewed(agent, user string) {
	liftRests(agent, user, false)
}

// eased has the rests out of quota (or a ChatGPT account's credit, as
// liftRests) that a vendor gave the time of asked once again
// (askOnRenewalLocked) when a reading finds room for the rest's model
// that the reading before didn't show: the account's window clearly
// roomier, though not renewed by renewed's rule (a plan upgraded, or a
// reset moved sooner, with no reading having found the window full
// first), or a reading the user asked for of an account routing reads
// nothing of (agy-cli's). mayne_wong on X: an agy-cli account refused
// till a reset 115h on, its plan upgraded, answered that refusal locally
// till magpie restarted. A rest of a model the reading still finds full
// is not asked; nothing is lifted: refused again, the new rest holds as
// the vendor says.
func eased(agent, user string, room func(model string) bool) {
	restingUntil.Lock()
	defer restingUntil.Unlock()
	now := time.Now()
	for k, r := range restingUntil.note {
		if !easedAsks(r, agent, user) || !room(r.Model) {
			continue
		}
		askOnRenewalLocked(k, r, now)
	}
}

// easedAsks is whether r is a rest of user of agent that an eased reading
// with room for its model asks again: out of quota (or a ChatGPT
// account's credit), till a time the vendor gave, or another account's
// out of its credit on creditLadder (creditAsked).
func easedAsks(r Rest, agent, user string) bool {
	return r.agent == agent && strings.EqualFold(r.user, user) && ((r.Why == failQuota || r.Why == failCredit && agent == "codex") && (r.By == "resets" || r.By == "retry-after") || creditAsked(r))
}

// accountCredit says r, c's rest, is an account's out of its credit on
// creditLadder: a subscription's or a plugin's account other than a
// ChatGPT one, whose credit comes back with its plan (chatgptCreditRest).
func accountCredit(c *candidate, r Rest) bool {
	a := c.p.Account
	return a != nil && a.UsageAgent() != "codex" && ladderRest(r) && !r.there
}

// creditAsked says r is an account's rest out of its credit on
// creditLadder (accountCredit), which a reading of the account's windows
// finding it renewed or roomier has asked once again (askOnRenewalLocked)
// rather than lifted: a top-up or a new package reads so, and so does a
// window of the plan renewing while the credit is still spent, which an
// account refused again pays for with one try, its rung kept.
func creditAsked(r Rest) bool {
	return r.agent != "" && r.agent != "codex" && ladderRest(r) && !r.there
}

// restarted lifts what a reading's word alone may not: the rests the
// vendor itself gave the time of. Told as renewed is, when a window
// stands started again in fact, or a reset was spent.
func restarted(agent, user string) {
	liftRests(agent, user, true)
	if agent == "codex" {
		liftCodexHold(user)
	}
}

// liftRests lifts an account's rests out of quota, or of a window read
// full: those no vendor timed by renewed's word alone, and those it did
// only by restarted's.
func liftRests(agent, user string, vendorTill bool) {
	defer saveDropped() // after the lock is let go
	restingUntil.Lock()
	defer restingUntil.Unlock()
	now := time.Now()
	for k, r := range restingUntil.note {
		if r.agent == agent && strings.EqualFold(r.user, user) && creditAsked(r) {
			// asked again, not lifted (creditAsked)
			askOnRenewalLocked(k, r, now)
			continue
		}
		if r.agent != agent || !strings.EqualFold(r.user, user) || !(r.Why == failQuota || r.By == "window" || r.Why == failCredit && agent == "codex") {
			continue
		}
		if timed := r.By == "resets" || r.By == "retry-after"; vendorTill != timed {
			if timed && r.Why != failRate {
				askOnRenewalLocked(k, r, now)
			}
			continue
		}
		delete(restingUntil.m, k)
		delete(restingUntil.note, k)
		liftedLocked(k, now)
	}
	dropOver(agent, user, now, func(n LimitNotice) bool { return vendorTill == !n.Until.IsZero() })
}

// windowMoved ends an account's rests out of quota till a time the vendor
// gave when that time is one of was, the resets of windows a reading has
// just found started again (provider.OnMoved): the refusal was for a window
// that has ended, whatever it was last read at. A rest till another time
// stands, to be asked again once at most (eased).
func windowMoved(agent, user string, was []time.Time) {
	named := func(until time.Time) bool {
		return slices.ContainsFunc(was, func(t time.Time) bool { return provider.SameReset(t, until) })
	}
	if agent == "codex" {
		liftCodexHoldTill(user, named)
	}
	defer saveDropped() // after the lock is let go
	restingUntil.Lock()
	defer restingUntil.Unlock()
	now := time.Now()
	for k, r := range restingUntil.note {
		if r.agent != agent || !strings.EqualFold(r.user, user) || !(r.Why == failQuota || r.Why == failCredit && agent == "codex") {
			continue
		}
		if !(r.By == "resets" || r.By == "retry-after") || !named(restingUntil.m[k]) {
			continue
		}
		delete(restingUntil.m, k)
		delete(restingUntil.note, k)
		liftedLocked(k, now)
	}
	dropOver(agent, user, now, func(n LimitNotice) bool { return !n.Until.IsZero() && named(n.Until) })
}

// askOnRenewalLocked has a rest the vendor gave the time of, out of quota
// or credit, asked again once, without lifting it, when a reading of its
// windows finds the one it was out of full no more while the time the
// vendor named still stands: a reset bought on the vendor's side (Zhipu's
// 重置卡, RookieRicardoR on X) renews the window there, and every request
// was answered with the refusal till the time it named, the vendor never
// asked. The rest stands (#2718: the vendor's usage can say less than full
// while its refusal does too), so a pick that keeps off a resting account
// still does; only the hold is let go (asksAt), for the next request to
// ask. Once for each time the vendor named: refused again with the same
// time, the new rest holds till it, whatever readings say, as before.
func askOnRenewalLocked(k string, r Rest, now time.Time) {
	until, ok := restingUntil.m[k]
	if !ok || !now.Before(until) || restingUntil.renewAsked[k].Equal(until) {
		return
	}
	if restingUntil.renewAsked == nil {
		restingUntil.renewAsked = map[string]time.Time{}
	}
	for x, t := range restingUntil.renewAsked {
		if !now.Before(t) {
			delete(restingUntil.renewAsked, x)
		}
	}
	restingUntil.renewAsked[k] = until
	r.first, r.askAt = false, now
	restingUntil.note[k] = r
}

// creditsKnown lifts the rests out of its allowance of a ChatGPT account
// found to go on past it on credits (provider.OnCredits), whatever time
// the refusal named: a turn turned away before magpie knew of the credits
// — bought once the plan ran out, or its reading failed or not come yet —
// rested the account until its window renewed, days on, while Codex by
// itself goes on on them (@123xtv03k on X). A rate limit's rest, or one
// out of the credits themselves, stands; so does Codex's own hold of a
// relayed turn for them. A plugin's account is lifted the same way, once
// its plugin says it goes on past a used-up window on credits (a Kiro
// month used up while a bonus has credits left): rested until the month
// renewed, it sat out the bonus Kiro would have spent.
func creditsKnown(agent, user string) {
	if agent != "codex" && !strings.HasPrefix(agent, "plugin:") {
		return
	}
	restingUntil.Lock()
	now := time.Now()
	for k, r := range restingUntil.note {
		if r.agent != agent || !strings.EqualFold(r.user, user) || !(r.Why == failQuota || r.By == "window") {
			continue
		}
		delete(restingUntil.m, k)
		delete(restingUntil.note, k)
		liftedLocked(k, now)
	}
	restingUntil.Unlock()
	saveDropped()
	codexHolds.Lock()
	if h, ok := codexHolds.m[strings.ToLower(user)]; ok && h.why == failQuota {
		delete(codexHolds.m, strings.ToLower(user))
	}
	codexHolds.Unlock()
}

func init() {
	provider.OnRenewed(renewed)
	provider.OnStarted(restarted)
	provider.OnEased(eased)
	provider.OnMoved(windowMoved)
	provider.OnCredits(creditsKnown)
}

// staleAllowance is provider.StaleAllowance, swapped in tests.
var staleAllowance = provider.StaleAllowance

// codexMayBeUsedUp is provider.CodexMayBeUsedUp, swapped in tests.
var codexMayBeUsedUp = provider.CodexMayBeUsedUp

// awaitAllowance is provider.AwaitAllowance, swapped in tests.
var awaitAllowance = provider.AwaitAllowance

// allowanceWait is how long a quota rest made before the account's
// windows were read waits for a reading to narrow it (narrowWhenRead).
const allowanceWait = time.Minute

// narrowing counts the narrowWhenRead still waiting, for a test to wait on.
var narrowing sync.WaitGroup

// narrowWhenRead narrows an account's quota rest, made while its windows
// were unknown (a start, or a reading that failed), to the model alone
// once a reading says the model's pool is the one used up (#2036,
// Ziqi-Cui): Factory's Standard pool used up leaves Droid Core's models
// in. A reading that says nothing of pools, or none in time, leaves the
// account's rest as it is, and so does a rest lifted or made again since.
// It waits off the request, which has failed over already. await and
// read are awaitAllowance and allowances as they were when the rest was
// made: a test swaps them, and a goroutine an earlier test left reading
// the package vars raced the next test's swap (#8873).
func narrowWhenRead(c *candidate, r Rest, await func(context.Context, string, string) bool, read func(string) map[string]provider.Allowance) {
	defer narrowing.Done()
	defer contained("the reading of an account's allowance")
	ctx, done := context.WithTimeout(context.Background(), allowanceWait)
	defer done()
	if !await(ctx, r.agent, r.user) || !c.pooledIn(read, time.Now()) {
		return
	}
	id, rid := c.restKey(), c.restID()
	restingUntil.Lock()
	defer restingUntil.Unlock()
	if now, ok := restingUntil.note[id]; !ok || now.Why != failQuota || !restingUntil.m[id].Equal(r.Until) {
		return
	}
	delete(restingUntil.m, id)
	delete(restingUntil.note, id)
	r.Key, r.Model = rid, c.model
	if until, ok := restingUntil.m[rid]; !ok || until.Before(r.Until) {
		restingUntil.m[rid] = r.Until
		restingUntil.note[rid] = r
	}
}

// keyAllowance and staleKeyAllowance are provider.KeyAllowance and
// provider.StaleKeyAllowance, swapped in tests.
var (
	keyAllowance      = provider.KeyAllowance
	staleKeyAllowance = provider.StaleKeyAllowance
	// remoteSeat is provider.RemoteSeat, swapped in tests
	remoteSeat = provider.RemoteSeat
)

// RestOf is why what rests by key — a provider's id, or its id#key — is
// passed over now, while it is.
func RestOf(key string) (Rest, bool) { return restOf(key) }

// RestsUnder are the rests in force now of what rests by a key starting
// with prefix — a subscription's accounts by "<provider>@", each its own
// (provider@user) and each of its models' (provider@user/model) — with
// Key, and Model for a model's, filled in, soonest back first. The
// Providers page shows them on the account's row (maxleebeta on Discord:
// WorkBuddy's 429 "将在 … 重置" rested a model with credits left, and
// nothing there said so).
func RestsUnder(prefix string) []Rest {
	restingUntil.Lock()
	defer restingUntil.Unlock()
	now := time.Now()
	var out []Rest
	for k, until := range restingUntil.m {
		if !strings.HasPrefix(k, prefix) || !now.Before(until) {
			continue
		}
		r := restingUntil.note[k]
		r.Key, r.Until = k, until
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b Rest) int {
		return cmp.Or(a.Until.Compare(b.Until), strings.Compare(a.Key, b.Key))
	})
	return out
}

// Unrest lifts the rest of what rests by key — an account just verified
// with its vendor, say — so the next request asks it again: rate limited
// with Sink on, it is no longer sent to the back of the order either.
// The lift is told to the Routing page (TraceState.Lifted), wherever it
// was asked for. False when it wasn't resting.
func (s *Server) Unrest(key string) bool {
	restingUntil.Lock()
	_, ok := restingUntil.m[key]
	kept := keptRest(restingUntil.note[key])
	delete(restingUntil.m, key)
	delete(restingUntil.note, key)
	liftedLocked(key, time.Now())
	restingUntil.Unlock()
	forgetLacks(key, true) // asked again, its models too (lacking)
	liftXAI(key)           // and what xAI refused on it (xaiRefusals)
	saveDropped()
	if kept {
		saveRests()
	}
	unsink(key)
	s.trace.lifted()
	s.lanes.signal() // a request waiting in a full lane may go to it now (waitMate)
	return ok
}

// UnrestAll lifts every rest of what rests by key: its own and each of its
// models' (restID, key/model). A key whose value was replaced (#1869) is
// asked again for all of them. It returns how many it lifted.
func (s *Server) UnrestAll(key string) int {
	restingUntil.Lock()
	n, now, kept := 0, time.Now(), false
	for k := range restingUntil.m {
		if k == key || strings.HasPrefix(k, key+"/") {
			kept = kept || keptRest(restingUntil.note[k])
			delete(restingUntil.m, k)
			delete(restingUntil.note, k)
			liftedLocked(k, now)
			n++
		}
	}
	liftedLocked(key, now)
	restingUntil.Unlock()
	forgetLacks(key, true)
	liftXAI(key)
	// and the notices of its models whose rests ended already
	for _, n := range LimitNoticesUnder(key + "/") {
		if dropNotice(n.Key) {
			noticesDropped.Store(true)
		}
	}
	saveDropped()
	if kept {
		saveRests()
	}
	unsinkAll(key)
	s.trace.lifted()
	s.lanes.signal() // a request waiting in a full lane may go to it now (waitMate)
	return n
}

// verifyHeld is the error to give again, without asking, for a candidate
// its vendor refused a moment ago until the account is verified: rested
// whole, or only its model where that is how it rests (a Remote magpie's
// model, remoteModelRest).
func verifyHeld(c *candidate) (string, bool) {
	r, ok := restOf(c.restKey())
	if !ok && c.restID() != c.restKey() {
		r, ok = restOf(c.restID())
	}
	if !ok || r.Why != failVerify || r.said == "" || !time.Now().Before(r.hold) {
		return "", false
	}
	return r.said, true
}

// restrictedHeld is the refusal to give again, without asking, and its
// status, for a candidate resting as one its vendor restricted
// (failRestricted), while it rests: whole, or its model alone where that
// is how it rests (a Remote magpie's model). Left the last one, it was
// asked by every request all the same, as restLast and probeOne keep one
// resting member for a request to get a real answer, and refused by every
// one (leowang on Discord: two Antigravity accounts Google had suspended,
// 23 and 22 tries, none answered, while the rest was meant to cost one
// refused request each per restrictedRest). The refusal is the answer:
// no wait mends it, and the vendor's risk control counts each request
// against the account. Its rest ending, or lifted on the Routing page,
// it is asked again. An account xAI turned away (By "turned-away") is held
// the same, told when it is asked again. The rest comes back, its Status
// and Error as they are given.
func restrictedHeld(c *candidate) (Rest, bool) {
	r, ok := restOf(c.restKey())
	if !ok && c.restID() != c.restKey() {
		r, ok = restOf(c.restID())
	}
	if !ok || r.Why != failRestricted && r.By != byTurnedAway || r.said == "" {
		return Rest{}, false
	}
	if r.Status < 400 {
		r.Status = http.StatusForbidden
	}
	r.Error = r.said
	if r.By == byTurnedAway {
		r.Error = heldSaid(r, time.Now())
	}
	return r, true
}

// resetsIn is how long until a used-up ChatGPT account is back, as its
// refusal says: {"error":{"type":"usage_limit_reached","resets_at":<unix>,
// "resets_in_seconds":<n>}}. A stream's error frame is kept as its error
// object alone (holdWriter.errBody), so the same members on the body
// itself count too: doubao-work ends a stream begun with reasoning with
// {"error":{"status":429,"resets_at":<the 1st of next month>}}, and read
// only under "error" that rest was the 15 minutes guessed for no word of
// a reset (aaron0x10 on X). Zero when it doesn't say.
func resetsIn(body []byte, now time.Time) time.Duration {
	type said struct {
		At int64 `json:"resets_at"`
		In int64 `json:"resets_in_seconds"`
	}
	var e struct {
		Error said `json:"error"`
		said
	}
	if json.Unmarshal(body, &e) != nil {
		return 0
	}
	for _, s := range []said{e.Error, e.said} {
		if t := time.Unix(s.At, 0); s.At > 0 && t.After(now) {
			return t.Sub(now)
		}
		if s.In > 0 {
			return time.Duration(s.In) * time.Second
		}
	}
	return 0
}

// resetsAt is how long until a used-up subscription is back, as its
// refusal says: Claude Code's "usage limit reached|<unix>", ChatGPT's
// resets_at / resets_in_seconds, or a time written beside the word for
// coming back (resetsWritten). Zero when it doesn't say, and when only
// the request a relay echoes in its error says it (provider.Unechoed,
// #10873): that is the session's words, not the vendor's.
func resetsAt(body []byte, now time.Time) time.Duration {
	body = provider.Unechoed(body)
	if m := resetsWords.FindSubmatch(body); m != nil {
		if n, _ := strconv.ParseInt(string(m[1]), 10, 64); time.Unix(n, 0).After(now) {
			return time.Unix(n, 0).Sub(now)
		}
	}
	if d := resetsIn(body, now); d > 0 {
		return d
	}
	if d := resetsWritten(body, now); d > 0 {
		return d
	}
	if d := resetsZhipu(body, now); d > 0 {
		return d
	}
	return resetsAfter(body)
}

// zhipuResets: Zhipu's 1308 and 1310 (Z.ai and bigmodel.cn, GLM Coding
// Plan), as its error code pages give them: "Usage limit reached for 5
// hour. Your limit will reset at 2026-09-22 01:18:11", "Weekly/Monthly
// Limit Exhausted. Your limit will reset at …", "已达到 5 小时的使用上限。
// 您的限额将在 … 重置". The time has no zone; it is Beijing's (a 1308
// received at 2026-09-21T17:17:32Z said 01:18:11, 39 seconds later read as
// UTC+8, 8 hours later as UTC). Read with resetsWhen's offset alone, it was
// not read at all, and the key rested a quarter of an hour, not until the
// time Z.ai named (Player on Discord: "reset at 2026-10-15 20:12", "not
// asked again before 17:12"). Only these words, then a whole date and a
// time to the minute at least, with no digit, colon or zone after it.
var zhipuResets = lazyre.New(`(?:\bYour limit will reset at|您的限额将在)\s*(\d{4})-(\d{2})-(\d{2})[ T](\d{2}):(\d{2})(?::(\d{2}))?(\s*\S{0,3})`)

// heldClock is when a key or model held out of its allowance is asked
// again, as an error put in words says it. The agent reading it, or a
// Remote magpie's user, may be on another clock than this magpie's, so the
// offset goes with it: "20:12 UTC+8" today, else "Oct 16 09:00 UTC+8".
// Without it a magpie on UTC+8 said "not asked again before 17:12" to a
// user who couldn't tell whose 17:12 it was (Player on Discord). A time
// less than heldSeconds off has its seconds: WorkBuddy AI's limit back at
// 16:23:19 was answered "not asked again before 16:23" at 16:23:01 and on,
// which read as the account asked before its time (plugins#2668).
func heldClock(t, now time.Time) string { return heldClockIn(t, now, time.Local) }

// heldSeconds is how near a time heldClock says is for its seconds to be
// said too.
const heldSeconds = 10 * time.Minute

// heldClockIn is heldClock on the clock of loc.
func heldClockIn(t, now time.Time, loc *time.Location) string {
	t, now = t.In(loc), now.In(loc)
	clock := "15:04"
	if t.Sub(now) < heldSeconds {
		// a part of a second counts as one, as Retry-After has it
		t, clock = t.Add(time.Second-1).Truncate(time.Second), "15:04:05"
	}
	s := t.Format("Jan 2 " + clock)
	if y, m, d := t.Date(); now.Year() == y && now.Month() == m && now.Day() == d {
		s = t.Format(clock)
	}
	_, off := t.Zone()
	sign := "+"
	if off < 0 {
		sign, off = "-", -off
	}
	z := fmt.Sprintf("UTC%s%d", sign, off/3600)
	if m := off % 3600 / 60; m > 0 {
		z += fmt.Sprintf(":%02d", m)
	}
	return s + " " + z
}

// zhipuZone is the zone Zhipu writes its reset times in.
var zhipuZone = time.FixedZone("UTC+8", 8*3600)

// resetsZhipu is how long until the time a Zhipu 1308 or 1310 names
// (zhipuResets), read in Beijing's time. Zero when there is none, it isn't
// a real date, it is written with a zone of its own (resetsWritten reads
// those), it has passed, or it is further off than longestSaid.
func resetsZhipu(body []byte, now time.Time) time.Duration {
	m := zhipuResets.FindSubmatch(wordsOf(body))
	if m == nil {
		return 0
	}
	// cut in its seconds ("20:12:1"), or a zone after it: not this form
	if after := bytes.TrimLeft(m[7], " "); len(after) > 0 && (after[0] >= '0' && after[0] <= '9' || after[0] == ':' || after[0] == '+' || after[0] == '-' || bytes.HasPrefix(bytes.ToUpper(after), []byte("UTC")) || bytes.HasPrefix(bytes.ToUpper(after), []byte("GMT")) || after[0] == 'Z') {
		return 0
	}
	n := make([]int, 6)
	for i, g := range m[1:7] {
		if len(g) > 0 {
			n[i], _ = strconv.Atoi(string(g))
		}
	}
	y, mo, d, h, mi, sec := n[0], n[1], n[2], n[3], n[4], n[5]
	t := time.Date(y, time.Month(mo), d, h, mi, sec, 0, zhipuZone)
	if t.Year() != y || int(t.Month()) != mo || t.Day() != d || t.Hour() != h || t.Minute() != mi || t.Second() != sec {
		return 0
	}
	if w := t.Sub(now); w > 0 && w <= longestSaid(body) {
		return w
	}
	return 0
}

// resetsInWords: a refusal that says how long until it is back in days,
// hours and minutes, as Factory's 402 does: "You've reached your weekly
// standard usage limit (resets in 0h 19min)" (#1979). At least one of
// them, each a number and its unit, and nothing else between.
var resetsInWords = lazyre.New(`(?i)\bresets? in (?:(\d+)\s*d(?:ays?)?\b\s*)?(?:(\d+)\s*h(?:ours?|rs?)?\b\s*)?(?:(\d+)\s*m(?:in(?:utes?|s)?)?\b)?`)

// quotaResetAfter: Antigravity's (Google Code Assist's) 429 for a model's
// allowance used up, which writes how long until it is back as Go prints
// a duration: "You have exhausted your capacity on this model. Your quota
// will reset after 3h19m30s." Unread, the account rested the quarter of
// an hour of a quota that says nothing, and the account first in order
// was asked again, and refused, every 15 minutes for the hours or days
// its quota was out (Dani Ariyanto on Discord, 10-24). agy's own notice
// for an account's quota used up says it the same way: "Individual quota
// reached. Please upgrade your subscription to increase your limits.
// Resets in 1h18m40s." (@Airan_FS on X, through the agy-cli plugin), which
// resetsInWords can't read, as no word ends after its "h". Its notice
// for the account's third-party (Claude and GPT-OSS) quota used up says it
// so too: "Third-party quota reached. Please switch to Gemini models or
// upgrade your subscription to increase your limits. Resets in 3h22m19s."
// (@Airan_FS on X, 11-23).
var quotaResetAfter = lazyre.New(`(?i)\b(?:quota will reset after|(?:individual|third-party) quota reached\b[^\n]{0,160}?\bresets in) ((?:\d+h)?(?:\d+m)?(?:\d+(?:\.\d+)?s)?)`)

// resetsAfter is how long the refusal says until it is back
// (resetsInWords, quotaResetAfter, soonWords), held to longestWritten. Zero when it
// doesn't say.
func resetsAfter(body []byte) time.Duration {
	body = wordsOf(body)
	if d := spanWritten(resetsInWords.FindSubmatch(body)); d > 0 {
		return d
	}
	if m := quotaResetAfter.FindSubmatch(body); m != nil && len(m[1]) > 0 {
		if d, err := time.ParseDuration(string(m[1])); err == nil && d > 0 && d <= longestWritten {
			return d
		}
	}
	return soonWritten(body)
}

// soonWords: a refusal that says in seconds, or in Chinese minutes, how
// long until it is back: "try again in 30 seconds", "retry after 20s",
// "resets in 45 secs", "请 1 分钟后重试", "30秒后再试". The English minutes,
// hours and days are resetsInWords' and tryAgainIn's.
var soonWords = lazyre.New(`(?i)\b(?:resets? (?:in|after)|try again in|retry (?:in|after))\s*(\d+(?:\.\d+)?)\s*(?:s|secs?|seconds?)\b|(\d+)\s*(秒|分钟)钟?\s*(?:之?后)`)

// soonest is the longest a refusal may say it is back in for a 429 to be
// a rate limit waited out, not a plan used up: as long as a provider's
// patience can be set to wait (provider.PatienceLongest).
const soonest = time.Duration(provider.PatienceLongest) * time.Second

// soonWritten is the seconds, or Chinese minutes, a refusal says until it
// is back (soonWords). Zero when it doesn't say.
func soonWritten(body []byte) time.Duration {
	m := soonWords.FindSubmatch(body)
	switch {
	case m == nil:
		return 0
	case len(m[1]) > 0:
		n, _ := strconv.ParseFloat(string(m[1]), 64)
		return time.Duration(n * float64(time.Second))
	}
	n, _ := strconv.Atoi(string(m[2]))
	if string(m[3]) == "分钟" {
		return time.Duration(n) * time.Minute
	}
	return time.Duration(n) * time.Second
}

// backIn is how long a refusal says in words until it is back: resetsAfter,
// or a "try again in" (tryAgainIn). Zero when it doesn't say.
func backIn(body []byte) time.Duration {
	body = wordsOf(body)
	if d := resetsAfter(body); d > 0 {
		return d
	}
	return spanWritten(tryAgainIn.FindSubmatch(body))
}

// backSoon says a refusal says it is back within soonest.
func backSoon(body []byte) bool {
	d := backIn(body)
	return d > 0 && d <= soonest
}

// clineModelLimited says c, a provider whose requests reach Cline's API,
// was refused for one free model's own daily limit (clineFreeLimit).
func clineModelLimited(c *candidate, body []byte) bool {
	return c.p.ClinePinnable() && clineFreeLimit.Match(wordsOf(body))
}

// clineBackIn is how long Cline's free-model refusal says until the model
// is back (tryAgainIn), held to longestWritten. Zero for another refusal,
// or one that doesn't say.
func clineBackIn(c *candidate, body []byte) time.Duration {
	if !clineModelLimited(c, body) {
		return 0
	}
	return spanWritten(tryAgainIn.FindSubmatch(wordsOf(body)))
}

// spanWritten is the days, hours and minutes a match of resetsInWords or
// tryAgainIn names, held to longestWritten. Zero when it names none.
func spanWritten(m [][]byte) time.Duration {
	if m == nil || len(m[1])+len(m[2])+len(m[3]) == 0 {
		return 0
	}
	var d time.Duration
	for i, unit := range []time.Duration{24 * time.Hour, time.Hour, time.Minute} {
		if n, err := strconv.Atoi(string(m[i+1])); err == nil {
			d += time.Duration(n) * unit
		}
	}
	if d > longestWritten {
		return 0
	}
	return d
}

// longestWritten is the furthest off a reset time written in words is
// believed: WorkBuddy's frequency limits come back within the day, and a
// time further off than a week is more likely a misreading than a reset.
const longestWritten = 7 * 24 * time.Hour

// longestMonthly is the furthest off a written reset of a month's
// allowance is believed, and the longest an account or key out of one
// sits out: a month, and days over. Ark's monthly quota used up on the
// 22nd resets on the 31st, 9 days off; held to the week, it was read as
// no reset and asked again every quotaRest till the month turned (#3276).
const longestMonthly = 35 * 24 * time.Hour

// longestSaid is the furthest off a reset time a refusal writes is
// believed: longestMonthly when it says its allowance is a month's
// (monthlyWords), else longestWritten.
func longestSaid(body []byte) time.Duration {
	if monthlyWords.Match(wordsOf(body)) {
		return longestMonthly
	}
	return longestWritten
}

// resetsWritten is how long until the time a refusal names in words
// (resetsWhen), read in the offset it is written with. Zero when there is
// none, it isn't a real date, it has passed, or it is further off than
// longestSaid.
func resetsWritten(body []byte, now time.Time) time.Duration {
	m := resetsWhen.FindSubmatch(wordsOf(body))
	if m == nil {
		return resetsOnDate(body, now)
	}
	// the offset after UTC or GMT, else as Go prints it (Ark's +0800 CST)
	sign, oh, om := m[7], m[8], m[9]
	if len(sign) == 0 {
		sign, oh, om = m[10], m[11], m[12]
	}
	n := make([]int, 8)
	for i, g := range [][]byte{m[1], m[2], m[3], m[4], m[5], m[6], oh, om} {
		if len(g) > 0 {
			n[i], _ = strconv.Atoi(string(g))
		}
	}
	y, mo, d, h, mi, sec, offH, offM := n[0], n[1], n[2], n[3], n[4], n[5], n[6], n[7]
	if offH > 14 || offM > 59 {
		return 0
	}
	off := offH*3600 + offM*60
	if string(sign) == "-" {
		off = -off
	}
	t := time.Date(y, time.Month(mo), d, h, mi, sec, 0, time.FixedZone("", off))
	// a date time.Date had to carry over (2026-13-45, 24:61) isn't one
	if t.Year() != y || int(t.Month()) != mo || t.Day() != d || t.Hour() != h || t.Minute() != mi || t.Second() != sec {
		return 0
	}
	if w := t.Sub(now); w > 0 && w <= longestSaid(body) {
		return w
	}
	return 0
}

// resetsOnDate is how long until the date and time a refusal writes
// (resetsDated), in UTC and the offset after it, if any. Zero when there is
// none, its month isn't one, it isn't a real date, it has passed, or it is
// further off than longestSaid: the rest is then what it would have been
// without it, never "forever".
func resetsOnDate(body []byte, now time.Time) time.Duration {
	m := resetsDated.FindSubmatch(wordsOf(body))
	if m == nil {
		return 0
	}
	num := func(g []byte) int {
		n, _ := strconv.Atoi(string(g))
		return n
	}
	var y, mo, d int
	switch {
	case len(m[3]) > 0: // 8 Dec 2026
		y, mo, d = num(m[3]), monthNamed(m[2]), num(m[1])
	case len(m[6]) > 0: // Dec 8, 2026
		y, mo, d = num(m[6]), monthNamed(m[4]), num(m[5])
	default: // 2026-12-08
		y, mo, d = num(m[7]), num(m[8]), num(m[9])
	}
	h, mi, sec := num(m[10]), num(m[11]), num(m[12])
	offH, offM := num(m[14]), num(m[15])
	if mo == 0 || offH > 14 || offM > 59 {
		return 0
	}
	off := offH*3600 + offM*60
	if string(m[13]) == "-" {
		off = -off
	}
	t := time.Date(y, time.Month(mo), d, h, mi, sec, 0, time.FixedZone("", off))
	// a date time.Date had to carry over (31 Feb, 24:61) isn't one
	if t.Year() != y || int(t.Month()) != mo || t.Day() != d || t.Hour() != h || t.Minute() != mi || t.Second() != sec {
		return 0
	}
	if w := t.Sub(now); w > 0 && w <= longestSaid(body) {
		return w
	}
	return 0
}

// monthNamed is the month an English name or its abbreviation of three
// letters or more names ("Dec", "Sept", "December"), else 0.
func monthNamed(w []byte) int {
	name := strings.ToLower(strings.TrimSuffix(string(w), "."))
	if len(name) < 3 {
		return 0
	}
	if name == "sept" {
		return 9
	}
	for mo := time.January; mo <= time.December; mo++ {
		if strings.HasPrefix(strings.ToLower(mo.String()), name) {
			return int(mo)
		}
	}
	return 0
}

const restErrorRunes = 300

// restAfter sets a failed candidate aside for as long as its failure says.
func (s *Server) restAfter(c *candidate, status int, header http.Header, body []byte) Rest {
	return s.restAfterMarked(*c, status, header, body, openRouterSharedPool(body))
}

// restAfterMarked keeps an upstream routing fact through gateway error
// translation without putting it in the response sent to the client.
func (s *Server) restAfterMarked(c candidate, status int, header http.Header, body []byte, sharedPool bool) Rest {
	// what the vendor said, not the request a relay echoes in its error
	// (provider.Unechoed, #10873)
	body = provider.Unechoed(body)
	// an error carried under a 200 rests as its own status would, and
	// says that status where the rest is shown — first among equals the
	// one its stream's error frame named outright (#4855)
	status = failedNamed(header, carriedStatus(status, body))
	// the wait its body carries counts as one its headers said: the
	// ChatGPT backend's overload says it there (#9332)
	header = withCarriedWait(header, body)
	now := time.Now()
	d := fallbackCooldown
	why := failureOf(&c, status, body)
	if c.retryDeclined && remoteSessionCap(c.p, status, body) {
		// Existing conversations can still use the key (#10166).
		return Rest{Why: why, Status: status, By: "off", Until: now}
	}
	if imageLimitRefused(status, body) {
		// The provider is fine for smaller or fewer images (#7870, #10284);
		// only this request exceeds its cap, so a group may try a sibling
		// without cooling it.
		return Rest{Why: why, Status: status, By: "off", Until: now}
	}
	if scopeRefused(status, body) {
		// the key lacks this endpoint's scope and serves the others: only
		// this request fails, and the key isn't set aside for it
		return Rest{Why: why, Status: status, By: "off", Until: now}
	}
	if why == failOther && azureSuspended(&c, status) {
		// an Azure key that answered before, refused 401: its
		// subscription disabled for its credit spent, back when Azure
		// enables it again (azure_suspended.go)
		why = failSuspended
	}
	if why == failCut {
		// a plugin ended the turn on purpose, its upstream's stream having
		// died mid-call (plugins#38): the account is as good as it was, the
		// request is asked again, and no rest and no failure counted (#2873)
		return Rest{Why: why, Status: status, By: "off", Until: now}
	}
	if c.off {
		// an account or key turned off, pinned (pinOff): routing leaves it
		// out as it is, and a rest would stand over it once it is on
		return Rest{Why: why, Status: status, By: "off", Until: now}
	}
	if c.p.PassesErrors() {
		// the user leaves its errors to the client (errors=pass): none of
		// its keys is set aside for one, and the next request is asked
		// as this one was
		return Rest{Why: why, Status: status, By: "off", Until: now}
	}
	if header.Get(zdrHeader) != "" || zdrRefused(status, body) {
		// Command Code's Zero Data Retention setting refused the request:
		// the model and the account are as good as they were, and answer
		// as soon as the switch is off
		return Rest{Why: why, Status: status, By: "off", Until: now}
	}
	if retentionRefused(status, body) {
		// the account's data retention mode at Bedrock refused the model:
		// nothing else is affected, and it answers once the mode is set
		return Rest{Why: why, Status: status, By: "off", Until: now}
	}
	if s.offlineFailure(&c, status, body) {
		// this computer had no network: the provider is as good as it
		// was, and is asked again once the network is back (offline.go)
		return Rest{Why: failOffline, Status: status, By: "off", Until: now}
	}
	if why == failUnreached {
		// a subscription account's request got no reply from its
		// vendor's host (unreached.go): every account of it goes the same
		// way and would have failed the same. Rested, each one asked in
		// turn sat out a minute and more for the network's doing (Conan
		// on Discord: six ChatGPT Team accounts "502 · failed" on EOF)
		return Rest{Why: failUnreached, Status: status, By: "off", Until: now}
	}
	if loopedBack(&c, status) {
		// a remote magpie the request came back to: the way is closed
		// for this request, not the remote (remote_loop.go)
		return Rest{Why: why, Status: status, By: "off", Until: now}
	}
	if provider.LocalFolderRefused(status, body) {
		// it works in a folder on the computer magpie runs on, and the
		// agent asking isn't connected there (local_folder.go), a Remote
		// magpie's word for one of its own included: it answers the next
		// agent that is
		return Rest{Why: why, Status: status, By: "off", Until: now}
	}
	if lanUnreached(&c, status, body) {
		// a Remote magpie on a network this computer isn't on now: it
		// is passed over while it can't be reached, and asked again the
		// moment it can (lan_reach.go)
		return Rest{Why: why, Status: status, By: "off", Until: now}
	}
	if regionRefused(status, wordsOf(body)) {
		// the vendor refused where the request came from (regionWords):
		// the network's doing, and the edge's the connection reached, not
		// the account's. Every account asked on that connection was
		// refused the same, and all of them rested, while a new
		// connection answered seconds later (#5182). None is set aside
		// and the failure counts nowhere; the next try goes out on a new
		// connection (regionFresh)
		return Rest{Why: why, Status: status, By: "off", Until: now}
	}
	if conversationHeld(status, body) {
		return Rest{Why: failHeld, Status: status, By: "off", Until: now}
	}
	if legalRefused(status, body) {
		// a 451: the vendor won't serve this request's content, which the
		// same account serves the moment a word of it changes (Winnie7572
		// on X). Not the account's doing: none is set aside, wherever the
		// 451 is read (a System One group, a stream's late error frame)
		return Rest{Why: failRefused, Status: status, By: "off", Until: now}
	}
	if host := pluginHostFail(status, body); host != "" || why == failLocalCapacity || why == failRuntime || why == failUnsafe || why == failNotLoaded || why == failStuck {
		// magpie's own plugin host, out of slots (#10946), without its
		// Bun (#11615), holding back a plugin with a hole, without the
		// plugin (#11746) or ended as stuck: not the provider's doing, so
		// never rest or count failures
		return Rest{Why: cmp.Or(host, why), Status: status, By: "off", Until: now}
	}
	if agyToolsUnloaded(&c, body) {
		// agy-cli's agy never took the request's tools from the bridge's
		// own MCP server (agyToolsUnloadedWords): this computer's doing,
		// not the account's, and agy-cli has tried it in new agy already.
		// Rested, an account GoldenLoaf12h signed in stood "unavailable"
		// for a slow start of the server; none is set aside, and the next
		// one is asked
		return Rest{Why: why, Status: status, By: "off", Until: now}
	}
	if status == http.StatusForbidden && provider.HarnessOnly(wordsOf(body)) {
		// OpenRouter serving a free model only to the agent apps it lists
		// (provider.HarnessOnly): the app the request came from was
		// turned away, not the key, whose other models answer as before,
		// nor the model, which another agent's request may be served. Read
		// as the key's 403 it set every OpenRouter model aside
		// (Wade111999 on X); none is set aside and the failure counts
		// nowhere
		return Rest{Why: why, Status: status, By: "off", Until: now}
	}
	if status == http.StatusBadRequest && signatureRefused.Match(wordsOf(body)) || historyRefused(status, body) {
		// Google turned a thought signature away as one it didn't give
		// (signatureRefused), or a relay a signed turn as not the one it
		// signed (historyRefused, #9566): the history's doing, not the
		// account's. A group that moved from Vertex AI to AI Studio was
		// refused on every account alike (mimi001234); none is set aside
		return Rest{Why: why, Status: status, By: "off", Until: now}
	}
	if wbModelState(c.p, status, body) || wbQueued(c.p, status, body) {
		return modelMoment(why, status, now)
	}
	if sessionIDRequired(status, body) {
		return modelMoment(why, status, now)
	}
	if status == http.StatusBadGateway && bodyHas(body, openCodeBare) {
		// OpenCode's bare 400 (openCodeBareRefusal, #3740) is about the
		// request, not the key: the key's other requests go through, so
		// none is set aside and the failure counts nowhere
		return Rest{Why: why, Status: status, By: "off", Until: now}
	}
	if status >= http.StatusBadRequest {
		// 400, 403 (Factory's content_policy_rejected), 422 (NVIDIA NIM's
		// content safety screening), 451, or a 502 wrapping Anthropic's
		// safeguards refusal (#10216): read from the vendor's error object
		if _, ok := policyRefusal(body); ok || xaiRefusal(c.p, status, body).content {
			// the safety filter refused the request's content (#3274:
			// Codex's 400 cyber_policy), read from the vendor's error
			// object, never from words a body may echo of the request:
			// any account is refused it alike, so none is set aside and
			// the failure counts nowhere. The serve loop doesn't rest a
			// refusal it reads (failRefused); this holds for every other
			// route that rests one
			return Rest{Why: failRefused, Status: status, By: "off", Until: now}
		}
	}
	// read before the allowance is asked again below: out of a pool that
	// counts some models only, the account's others are still in theirs
	// (Cursor's Auto with Other Models used up)
	pooled := why == failQuota && c.pooled(now)
	// and none to tell from: the account rests, narrowed once read (#2036)
	unread := why == failQuota && c.p.Account != nil && len(allowances(c.p.Account.UsageAgent())[c.p.Account.User]) == 0
	// or read before the model's own window filled: its pool is among them,
	// no window known full, and the refusal (Claude Code's "You've hit
	// your limit" names no window) may be that pool's. The reading asked
	// for below tells (Fable's week used up, the other weekly quota left:
	// kaitokiku on X)
	if !unread && why == failQuota && !pooled && c.p.Account != nil && c.model != "" && c.full(now).IsZero() {
		unread = allowances(c.p.Account.UsageAgent())[c.p.Account.User].Scoped(c.windowsModel())
	}
	// a model the key's plan doesn't serve rests alone, counted by itself
	// (#1235): the key's other models are still served. So does a ZCode
	// trial entry zcode.z.ai's firewall blocked (zcodeTrialBlocked): the
	// account's GLM Coding Plan goes to another host
	modelUnserved := why == failOther && (modelRefused(status, body) || codeAssistModelMissing(c.p, status, body))
	unserved := modelUnserved || why == failOther && zcodeTrialBlocked(&c, status, body)
	// the vendor too busy for the request: the model's moment, not the
	// account's fault (vendorOverloaded)
	overloaded := why == failOther && !unserved && c.model != "" && vendorOverloaded(status, body)
	// its provider rests only for a quota used up (rate_rest_off.go): a
	// 429 that names none is one when a window is at 100%, spent till then,
	// and otherwise a moment's, for which it doesn't rest
	var spent time.Time
	rateOff := false
	if c.p.RestsOnlySpent() && (why == failRate || why == failOther && status == http.StatusTooManyRequests && !unserved) {
		if spent = c.spentTill(sharedPool, now); !spent.IsZero() {
			why, pooled = failQuota, c.spentPooled(now)
		} else {
			rateOff = passingRate(header, body, now)
		}
	}
	if spent.IsZero() {
		// nothing says whose limit it is: the model's, till another of
		// the key's is refused so too (unsaid_limit.go)
		c.limits = unsaidLimit(&c, why, status, header, body, now)
	}
	said := c.p.MaskError(provider.APIError(body, http.StatusText(status)))
	r := Rest{Why: why, Status: status, By: "cooldown", Error: clipRunes(strings.TrimSpace(said), restErrorRunes)}
	if hint := c.p.RefusalHint(status, body); hint != "" {
		// a key at Anthropic's own API out of its organization's
		// credit, or a ClinePass key Cline doesn't take: the key's row
		// says what that means, after the vendor's words
		// (provider.RefusalHint)
		r.Error += " — " + hint
	}
	// out of allowance or credit for as long as magpie guessed: the vendor
	// named no time, nor did the user (asksAt)
	guessed := false
	// a failure counted past the account's, for its model alone (below)
	modelBackoff := false
	// a failure rested by a full window that counts some models only
	// (below): that model is out, not the account
	windowModel := false
	if why == failProxy {
		// the account is as good as it was; the proxy is the user's to start
		return r
	}
	if c.p.LimitRestOff && (why == failQuota || why == failCredit || why == failRate || status == http.StatusTooManyRequests) {
		// the user set it never to rest for a limit (provider.LimitRestOff;
		// zoecats on Discord: a local aggregator says "quota exhausted"
		// for the moment it switches upstreams, and the next request goes
		// through): not set aside, sunk or counted, and asked as ever. A
		// key refused, a model not served or a plain failure rests it as
		// before
		r.By, r.Until = "off", now
		return r
	}
	if rateOff {
		// neither rested nor counted. It still sinks where the user has
		// the rate limited sent to the back, and its windows are read
		// again, for the one that filled since
		if why == failRate {
			c.sinkRated(header, body, sharedPool, now)
		}
		c.rereadRated(now)
		r.By, r.Until = "rate-off", now
		return r
	}
	if why == failCredit || why == failQuota {
		// the vendor's words, for quotaHeld to give again
		r.said = said
	}
	if modelUnserved {
		// the vendor's words, for unservedHeld to give again
		r.unserved = true
		r.said = provider.APIError(body, http.StatusText(status))
	}
	if codexOutRefusal(c.p, provider.Responses, status, body) {
		r.out = append([]byte(nil), body...)
		r.outHeader = http.Header{}
		for k, vs := range header {
			if strings.HasPrefix(strings.ToLower(k), "x-codex-") {
				r.outHeader[k] = slices.Clone(vs)
			}
		}
	}
	switch why {
	case failCredit:
		d, r.By, guessed = creditRest, "credit", true
		if a := c.p.Account; a != nil && a.UsageAgent() == "codex" {
			// a ChatGPT account out of the credits its plan gives: they
			// come again with the plan, and the account answers again
			// once its own window renews, whichever comes first. Until the
			// time the refusal names, else the window its reading has
			// full (read whatever the credits it said it held: they are
			// what ran out), else a while; a reading that finds the window
			// renewed lifts it (renewed)
			al, _ := c.allowance()
			if w := resetsAt(body, now); w > 0 {
				d, r.By = w, "resets"
			} else if w := resetsNoted(header, now); w > 0 {
				d, r.By = w, "resets"
			} else if t := al.Full(c.windowsModel(), provider.SpentShareOf(c.p.Routing), now); !t.IsZero() {
				d, r.By = t.Sub(now), "window"
			} else if w := retryAfter(header, now); w > chatgptCreditRest {
				d, r.By = w, "retry-after"
			} else {
				d = chatgptCreditRest
			}
			d, guessed = min(d, longestMonthly), false
		} else if !remoteModelRest(&c, why, header) {
			// a key out of money, or a subscription's or plugin's account
			// out of its credit: longer each time it is refused so again
			// (creditLadder). Rested by the id the rest is kept under
			// below; another computer's magpie rests its model for it, as
			// before. An account's rest is asked again before it ends only
			// when a reading of its windows finds it renewed or roomier
			// (renewed, eased): a WorkBuddy account answering 429
			// insufficient_quota 「额度已用尽」 for its credit package
			// rested a flat half hour, was asked and refused again every
			// half hour for good, and on each request when the rest of
			// its group rested too (FarSignalX on X)
			id := c.restKey()
			if c.p.PaidBesideFree(c.model) || c.p.FreeBesidePaid(c.model) || modelLimited(&c, why, body) || c.limits != scopeKey {
				id = c.restID()
			}
			d, r.By, r.Failures, guessed = creditBackoff(id, header, body, now)
		}
	case failQuota:
		// a plugin's account refused so again once that moment is over
		// (creditsRefusedAgain) rests as one with no credits, below
		again := c.creditsRefusedAgain(now)
		if c.onCredits() && !again {
			// a Codex account that holds credits refused as out of its
			// allowance: at the moment a window is used up ChatGPT may
			// turn a turn away before it spends the credits, and the next
			// goes through on them (Zhenzhen on Discord: a new session
			// answered at once). Benched until the window renews, days
			// off, it would leave its credits unspent; it is asked again
			// after a moment instead, and the reading asked for again
			// below tells whether it still holds them
			d, r.By = fallbackCooldown, "credits"
			if t := c.creditsStanding(now); !t.IsZero() {
				// a plugin's account asked while that moment stands (the
				// last one left) keeps its end: moved on by each
				// refusal, it would never be over (creditsRefusedAgain)
				d = t.Sub(now)
			}
			break
		}
		// out of quota is out until the quota comes back: when the refusal
		// says (Claude Code's time, ChatGPT's resets_at — noted by
		// keepRetry once the error is put in words), else when the window
		// it filled renews, else as long as the vendor's headers ask — and
		// only a header is held to the longest wait, as a rate limit's
		// would be (#147: a ChatGPT account out until 21:34 read as back
		// "in 59 minutes", the resets_at turned Retry-After and cut to an
		// hour, then was tried, refused and benched again)
		d, r.By = quotaRest, "quota"
		// as long as the user set for this provider (#1772: Ollama
		// Cloud's weekly limit says nothing of when it renews), or until
		// the time of day they said its allowance comes back (#2008: a
		// free tier's daily quota)
		own := c.p.OwnQuotaRest(now)
		if own > 0 {
			d = own
		}
		if w := max(resetsAt(body, now), resetsNoted(header, now)); !spent.IsZero() && spent.Sub(now) >= w {
			// a rate limit's own reset, sooner than the window it is
			// out of, says nothing of the window
			d, r.By = spent.Sub(now), "window"
		} else if w := resetsAt(body, now); w > 0 {
			d, r.By = w, "resets"
		} else if w := clineBackIn(&c, body); w > 0 {
			d, r.By = w, "resets"
		} else if w := resetsNoted(header, now); w > 0 {
			d, r.By = w, "resets"
		} else if t := c.full(now); !t.IsZero() {
			d, r.By = t.Sub(now), "window"
		} else if t := c.creditsWindow(again, now); !t.IsZero() {
			d, r.By = t.Sub(now), "window"
		} else if w := retryAfter(header, now); w > 0 && (w < longestWait || own <= w) {
			// a "try again in" cut to the longest wait asked for longer
			// still: the user's own longer rest stands then (#2008: a
			// daily quota's Retry-After of an hour or more had the seat
			// asked again every hour, whatever rest the user set)
			d, r.By = w, "retry-after"
		}
		if out := vercelPassOut(c.p, status, body); out == "window" && (r.By == "quota" || r.By == "retry-after") {
			// the 5-hour window's Retry-After is when it renews: trusted
			// past the hour a header is held to (vercelPassOut)
			if w := retryAfterSaid(header, now); w > 0 && own <= w {
				d, r.By = min(w, vercelWindow), "retry-after"
			}
		} else if out == "month" && r.By == "quota" && own <= 0 {
			// the pass's credits until the next billing cycle, which
			// the key can't read: the ladder's next rung (vercelPassOut)
			d, r.Failures = copilotBackoff(&c, now)
		}
		if r.By == "quota" && own <= 0 && copilotQuotaOut(c.p, status, body) {
			// GitHub's 402 is the account's allowance spent, for the
			// month (copilotQuotaOut): no moment's refusal to ask again
			// in a minute, but the next rung of its ladder, held from
			// the first refusal (copilotHeld)
			d, r.Failures = copilotBackoff(&c, now)
		}
		// a month's allowance whose refusal named its reset is out till
		// then, past the week's cap (#3276); nothing else is held longer
		guessed = r.By == "quota" && own <= 0 && r.Failures == 0
		longest := longestQuota
		if r.By == "resets" && monthlyWords.Match(wordsOf(body)) {
			longest = longestMonthly
		}
		d = min(d, longest)
	case failRate:
		d, r.By, r.Failures = s.rateRest(&c, header, body, sharedPool, now)
		// rate limited with quota left: to the back, where the order sinks
		c.sinkRated(header, body, sharedPool, now)
	case failRestricted:
		// out until the vendor lifts it: an appeal, not a wait (#1849).
		// Its words, for restrictedHeld to give again while it rests
		d, r.By = restrictedRest, "restricted"
		if googleSuspended(c.p, status, body) {
			// disabled for Google's terms: out until the user checks it
			// again or removes it, its row saying so (disabledRest)
			d, r.By, r.Vendor = disabledRest, "disabled", "Google"
		}
		if by := c.p.SuspendedBy(status, body); by != "" {
			// suspended or banned, its vendor says, and nothing of when it
			// won't be: out as one disabled is
			d, r.By, r.Vendor = disabledRest, "disabled", by
		} else if c.p.XAIDenied(status, body) {
			d, r.Failures = restDenied(&c, now)
			r.By, r.Vendor = byTurnedAway, "xAI"
		}
		r.said = said
		if siwcNotEligible(c.p, carriedStatus(status, body), body) {
			// OpenAI won't let the ChatGPT account share its plan: out
			// until the user checks it again or removes it, its row and
			// the agent told what that means and what works instead
			d, r.By, r.Vendor = disabledRest, "ineligible", "OpenAI"
			if !strings.Contains(r.Error, provider.SIWCNotEligibleHint) {
				r.Error += " — " + provider.SIWCNotEligibleHint
			}
			r.said += " — " + provider.SIWCNotEligibleHint
		}
	case failSuspended:
		// until it answers again: asked in the background (probeable)
		d, r.By = suspendedRest, "suspended"
	case failVerify:
		d, r.By = verifyRest, "verify"
		// the error as the agent was given it, and the link in it
		r.said, r.hold = provider.APIError(body, ""), now.Add(verifyHold)
		if !json.Valid(body) {
			link, _ := provider.Verification(body)
			r.said = provider.VerifyMessage(string(body), link)
		}
		r.Link, _ = provider.Verification([]byte(r.said))
	default:
		// the provider set never to rest after a failure that says nothing
		// of why (provider.RestCapOff; Kismet Alan on Discord: a relay's
		// or an account pool's unknown errors come now and then, and the
		// next request often goes through): it isn't set aside, nor its
		// failure counted. A key refused, a model not served, or a window
		// full still rests it, as they say why
		if c.p.NoFailRest() && why == failOther && !unserved && status != http.StatusUnauthorized && status != http.StatusForbidden && (c.p.Account == nil || c.full(now).IsZero()) {
			r.By, r.Until = "off", now
			return r
		}
		if overloaded {
			// the vendor's servers too busy for anyone (celestial_eagle_99230
			// on Discord: ChatGPT's 529 server_is_overloaded on gpt-6-sol
			// rested eight Plus accounts each up to the 10-minute cap,
			// "failed 5 times in a row", and left nothing to answer). It
			// says nothing of the account: no failure is counted on its
			// ladder, and its model alone sits out on it, on a ladder of
			// its own (restOverload). Flat at 30s, an account that
			// answered 529 for days was asked again every half a minute,
			// and more as each of Codex's retries asked it (希莉綾 on
			// Discord: two ChatGPT Business accounts banned after days of
			// 529s)
			d, r.By, r.Failures = restOverload(&c, header, now)
			break
		}
		if modelUnserved && planLacks(&c, status, header, body, now) {
			// until the user buys a plan: not asked every ten minutes
			d, r.Failures = planRest(&c, c.restID(), now)
			r.By = byPlan
			break
		}
		counted := c.restKey()
		if unserved {
			counted = c.restID()
		}
		// failing again while it still rests for a failure of this kind —
		// asked all the same, as the last one left, or by the request's
		// own patience going over every account again — keeps the count
		// where it is, as a rate limit does (rateRest): it climbs once a
		// rest has ended and it fails again. Before, one request whose
		// model failed alike on every account (a 5xx, asked a dozen times
		// over by patience) counted each account a dozen times and rested
		// them all the 10-minute cap at once (ly on Discord: seven Codex
		// accounts on gpt-6-astra, all resting minutes)
		again := backingOff(counted, now) || !unserved && c.model != "" && backingOff(c.restID(), now)
		routed.Lock()
		if !again {
			routed.failures[counted]++
		}
		n := max(routed.failures[counted], 1)
		// the model's own count too, which only its own answer clears: on
		// an account serving several models, a sibling's answer clears
		// the account's count, and a model that keeps failing between
		// them rested a minute forever (#2241, weizsw). Counted past the
		// account's, a sibling answered since it last did, so the failure
		// is the model's: it climbs its own ladder and rests alone. A
		// candidate naming no model has no sibling to tell apart
		if !unserved && c.model != "" {
			if !again {
				routed.failures[c.restID()]++
			}
			if own := routed.failures[c.restID()]; own > n {
				n, modelBackoff = own, true
			}
		}
		routed.Unlock()
		capAt := longestRetry
		if c.p.Account == nil && why == failOther && !unserved && status == http.StatusUnauthorized {
			capAt = longestKeyAuth
		}
		d, r.By, r.Failures = min(fallbackCooldown<<min(n-1, 11), c.p.RestCapOr(capAt)), "backoff", n
		// a subscription that failed with a window full is out of it,
		// whatever it said; a key isn't: a relay out of accounts for
		// everyone (sub2api's 503) says nothing of the key's own windows.
		// Held to the longest an account out of quota sits out: the window
		// is the vendor's reading, and one read a year off (a /usage date
		// with no year) would bench the account until someone noticed.
		// Not a refusal (401, 403) that names no quota: one that did is
		// failQuota already, and a plain 403 is about the key or the
		// request, so a cached reading of 98% benched a working account
		// until its window reset (plugins#243, zygs1083-dotcom)
		if t := c.full(now); !t.IsZero() && c.p.Account != nil && !unserved && status != http.StatusUnauthorized && status != http.StatusForbidden {
			d, r.By, modelBackoff = min(t.Sub(now), longestQuota), "window", false
			// and when every full window that counts the model counts
			// some models only (Pooled), the model rests, not the
			// account: its other models are still in theirs
			// (plugins#817, zane668: ZCode's GLM-5.3 bucket spent, its
			// "exceed quota limit" read as a reply that did not stream,
			// rested the account a day, GLM-5.3-Flash's own bucket with
			// 71% left with it). A window of the whole account full
			// rests the account, as before
			windowModel = c.pooled(now)
		}
		if r.By == "backoff" && status >= http.StatusInternalServerError && c.reserve == 0 && c.p.AtOnce() > 0 {
			// one of the accounts a provider keeps at once (keepAtOnce)
			// failed with a 5xx that says nothing of it, as a gateway
			// page between the vendor and its servers does: once is
			// counted and not rested. A rest hands its seat to a reserve
			// for the whole rest, and every request, the conversations
			// on it, new ones and its subagents went to the reserve and
			// spent its allowance (NiroD721 on X: one 502 on a Codex
			// subagent's request, accounts at once 1). The request goes
			// on to the reserve all the same; the next one asks it
			// first, and a second failure in a row rests it from a
			// minute, as the ladder does
			if n == 1 {
				// Key, for unforbid to take the count back when an alike
				// failure on a mate says the request was at fault
				r.By, r.Until, r.Failures, r.Key = "once", now, n, c.restKey()
				return r
			}
			d = min(fallbackCooldown<<min(n-2, 10), c.p.RestCapOr(longestRetry))
		}
	}
	// an account is kept by the agent its usage is asked of: a plugin's
	// by the plugin's provider ("plugin:grok"), not by "plugin"
	if a := c.p.Account; a != nil && why != failOther && why != failVerify && why != failRestricted {
		staleAllowance(a.UsageAgent(), a.User) // ask again what it has left
		if why == failQuota && a.UsageAgent() == "codex" {
			// the account Codex is signed in to may be out: the Codex app
			// greys its Send till it knows magpie is its provider
			codexMayBeUsedUp(a.User)
		}
	} else if a == nil && why != failOther && why != failVerify && why != failRestricted && why != failSuspended {
		staleKeyAllowance(c.p) // a key that reads its windows, too
	}
	if most := c.p.LimitRestMost(); most > 0 && d > most && (why == failQuota || why == failCredit || why == failRate || r.By == "window") {
		// the user set the most a limit rests it (provider.LimitRestCap,
		// #1421, LoneFireBlossom): a time the vendor named, a window read
		// full or magpie's own guess, each held to it. A key refused, a
		// model not served or a failure that keeps on is as before
		d = most
	}
	r.Until = onWall(now.Add(d))
	if a := c.p.Account; a != nil {
		r.agent, r.user = a.UsageAgent(), a.User
	} else if why == failQuota {
		// a key out of its own windows is back as soon as they are read
		// full no more, not only when they start again: its owner may
		// raise its limit, or reset its usage
		r.user = provider.KeyAllowanceID(c.p)
	}
	id := c.restKey()
	// OpenRouter identifies a provider's shared pool separately from its
	// account-wide free-tier limit. Only the former leaves sibling models ready.
	if why == failRate && c.isOpenRouterFree() && sharedPool {
		id = c.restID()
	}
	// a refusal that names its reset and points to the account's other
	// models is the model's limit: the others still answer (WorkBuddy's
	// "您也可以切换其他模型继续使用", #1669)
	if pooled || unserved || modelBackoff || windowModel || overloaded || why == failQuota && resetsWhen.Match(wordsOf(body)) && otherModels.Match(wordsOf(body)) {
		id = c.restID()
	}
	// a free model's allowance spent, the key's paid model offered, is the
	// free model's (Token Harbor, Boss_Xiaoyin on X)
	if why == failQuota && paidModelOffered.Match(wordsOf(body)) {
		id = c.restID()
	}
	// Cline's daily limit of one free model is that model's: its others,
	// free or the plan's, still answer (#1398, wuasakura)
	if why == failQuota && clineModelLimited(&c, body) {
		id = c.restID()
	}
	// a ZCode Start Plan trial entry ended or spent is that entry's: the
	// account's GLM Coding Plan models still answer (#3661)
	if why == failQuota && zcodeTrialRefused(&c, status, body) {
		id = c.restID()
	}
	// and so is its 3012: zcode.z.ai's, not the GLM Coding Plan's host's
	if zcodeTrialRestricted(&c, why) {
		id = c.restID()
	}
	// a relay's 429 that names the model whose credentials cooled down, a
	// vendor's that names the model it limits (modelNamed), or
	// Antigravity's for the model's pool (antigravityPoolSpent), is
	// that model's: its siblings on the same key still answer upstream,
	// and the model's own sentence rests with the model, not on every
	// sibling's refusal (#3039)
	if modelLimitedBy(&c, why, header, body) {
		id = c.restID()
	}
	// out of credit, or of a quota, on a model that costs credits where
	// the subscription serves other models free is that model's: the free
	// ones draw on no credits, and the account still serves them (Creat.wu
	// on Discord: WorkBuddy AI's 14018 "Credits exhausted" on glm-5.3-flash
	// rested the account, and its free models went nowhere; Winnie7572 on
	// X and tkhs101's #7496: OpenCode Go's weekly limit on a paid model
	// rested the key, and its free models, which Go still served, were
	// answered the kept 429 in a millisecond). A free model the vendor
	// refuses all the same rests on its own refusal, which says nothing
	// of the paid ones (ggbdpq). Its rate limit is its own too (xzhih on
	// X): a 429 on hy4-flash-free held glm-5.3, which the key's windows
	// still had room for, for the rate limit's time
	if (why == failCredit || why == failQuota) && (c.p.PaidBesideFree(c.model) || c.p.FreeBesidePaid(c.model)) || freeRateAlone(&c, why) {
		id = c.restID()
	}
	if remoteModelRest(&c, why, header) {
		id, r.there = c.restID(), true
	}
	if c.limits != scopeKey && id == c.restKey() {
		id, r.unsaid = c.restID(), c.limits == scopeUnsaid
	}
	r.Key = id
	if id == c.restID() {
		r.Model = c.model
	}
	// Token Pass's 5-hour window used up is its allowance, not a rate,
	// whatever its type says (vercelPassOut)
	r.Rate = rateUntilSaid(why, r.By, body) && vercelPassOut(c.p, status, body) == ""
	r.Probed = probeable(&c, r, header, now) && !probeMissed(id, now)
	restingUntil.Lock()
	if why == failQuota || why == failCredit {
		// out for as long as magpie guessed: refused so the time before
		// too, it is held from now on, and asked again a minute on; a
		// refusal on its own is asked once more. A time the vendor named,
		// or the user set, holds it from the first
		if guessed {
			prev, had := restingUntil.note[id]
			r.first = !had || prev.Why != failQuota && prev.Why != failCredit
			r.askAt = now.Add(fallbackCooldown)
			if accountCredit(&c, r) {
				// an account out of its credit says so of the account,
				// not of a relay's moment: held till its rest ends
				// (quotaHeld), or a reading has it asked (renewed, eased)
				r.first, r.askAt = false, r.Until
			}
		}
	}
	confirmedUnserved := false
	if modelUnserved {
		// refused as a model it doesn't serve: asked once more to confirm
		// (first; keeps a single bad relay channel from holding the model,
		// and lets a lone second try still ask), then held until the rest
		// ends (unservedHeld), so a client retrying a dead model doesn't
		// hammer the vendor (AlanOpsLab, plugins#2780). Once the rest ends
		// and it fails again (prev.unserved still noted), it holds from
		// that refusal; Unrest or an answer clears the note.
		prev, had := restingUntil.note[id]
		r.first = !had || !prev.unserved
		confirmedUnserved = had && prev.unserved && prev.first
	}
	kept := keptRest(r) || keptRest(restingUntil.note[id])
	// a failure answering while a longer rest still stands doesn't shorten
	// it (#3289, wjq990112): a 429 resting for the minute it starts at used
	// to replace the half-hour rest a 402 out of credit had taken a moment
	// before, and the account was asked again as soon as it ended, refused,
	// and rested again, round after round. Whichever rest ends later
	// stands, as a slow start's does here, and a rest narrowed to a model
	// keeps the longer of the two. A time magpie only guessed (askAt set:
	// a quota or credit refusal that named none) gives way to the same
	// refusal's time the vendor names later, though it is sooner: the
	// vendor's word is what the guess stood in for
	prev := restingUntil.note[id]
	named := !prev.askAt.IsZero() && prev.Why == r.Why && (r.By == "resets" || r.By == "retry-after")
	if until, ok := restingUntil.m[id]; !ok || !until.After(r.Until) || named || confirmedUnserved {
		if confirmedUnserved && ok && until.After(r.Until) {
			r.Until = until
		}
		restingUntil.m[id] = r.Until
		restingUntil.note[id] = r
	}
	standing := restingUntil.m[id]
	restingUntil.Unlock()
	if a := c.p.Account; a != nil && a.UsageAgent() == "claude" && why == failQuota && id == c.restKey() {
		// a Claude account rested whole for its allowance is out for the
		// switch too, till the same time (claude-limits.json): it moved
		// Claude Code onto an account the gateway had set aside. A rest
		// of one model (Fable's own limit) leaves the account in
		provider.NoteClaudeOut(a.User, standing, r.said, r.By == "resets" || r.By == "window" || r.By == "retry-after")
	} else if a != nil && a.UsageAgent() == "claude" && why == failQuota && id == c.restID() {
		// and rested for its model's family alone (Anthropic's "You've
		// hit your Fable limit"), it is out for that family alone: the
		// switch still takes it as a spare for Claude Code on Opus
		provider.NoteClaudeModelOut(a.User, c.model, standing, r.said, r.By == "resets" || r.By == "window" || r.By == "retry-after")
	}
	if (id == c.restKey() || r.unsaid) && (why == failQuota || why == failCredit) {
		// a pool routed Until used up goes on from it, though it renews
		// before the pool's next request (dzxx0496); one model of it
		// refused leaves the account in use for the others, but where
		// the refusal doesn't say whose quota it is (unsaidLimit)
		routes.Drained(c.rest)
	}
	if kept {
		saveRests() // a magpie started again rests it out, and climbs on
	}
	if r.Probed {
		s.probeLater(c.p, r, now)
	}
	// shown on its row till the limit is over, past its rest
	noteLimit(r, header, body, now)
	if unread && id == c.restKey() && id != c.restID() {
		narrowing.Add(1)
		go narrowWhenRead(&c, r, awaitAllowance, allowances)
	}
	return r
}

// rateUntilSaid says a refusal read as out of quota until the time it
// names (by "resets") calls itself a rate or frequency limit (rateWords,
// words in a link apart): the app words its rest as rate limited, with
// that time. How long it rests, and what it rests, are a quota's.
func rateUntilSaid(why, by string, body []byte) bool {
	return why == failQuota && by == "resets" && rateWords.Match(stripURLs(wordsOf(body)))
}

// vendorOverloaded says a failure is the vendor's servers too busy for
// the request — a 529 (Anthropic's overloaded_error, the ChatGPT backend's
// server_is_overloaded), or a 5xx whose words say overloaded (Gemini's
// 503 "The model is overloaded") — which any account of it would have
// met alike (saidOverloaded).
func vendorOverloaded(status int, body []byte) bool {
	if pluginHostFail(status, body) != "" {
		return false
	}
	w := wordsOf(body)
	return saidOverloaded(status, string(w)) || demandRefused(status, w)
}

// demandRefused says a refusal, its words w (wordsOf), is the vendor too
// busy for anyone just now (demanded), under any status but a 401's
// sign-in or a 402's payment.
func demandRefused(status int, w []byte) bool {
	return status >= 400 && status != http.StatusUnauthorized && status != http.StatusPaymentRequired && demanded(w)
}

// demanded says an error's words (wordsOf) are the vendor too busy for
// anyone just now (demandWords), and say nothing of a balance or an
// allowance spent (brokeWords, spentSaidWords). Words in a link don't
// count, nor a CDN's guess at its origin (originGuess).
func demanded(w []byte) bool {
	w = stripURLs(errScanBytes(w))
	if hasFoldASCII(w, "origin") {
		w = originGuess.ReplaceAll(w, nil)
	}
	return demandWords.Match(w) && !brokeWords.Match(w) && !spentSaidWords.Match(w)
}

// restFail is how a try's row words the failure its rest r was for: the
// vendor too busy for the request (vendorOverloaded) says so, as a told
// failure does (toldFail), where r's Why is failOther, rather than "403 ·
// failed".
func restFail(r Rest, status int, body []byte) string {
	if r.Why == failOther && vendorOverloaded(status, body) {
		return failOverloaded
	}
	return r.Why
}

// modelCooledDown is a relay's refusal of one model whose pooled
// credentials cooled down (modelCooling) or are spent (poolSpent): out of quota, credit or rate,
// the limit is that model's on the relay, and the key's other models are
// still asked (#3039). Its rest, its ladder and its sink are the model's,
// as a remote magpie's are (remoteModelRest).
func modelCooledDown(why string, body []byte) bool {
	if why != failQuota && why != failCredit && why != failRate {
		return false
	}
	w := wordsOf(body)
	return modelCooling.Match(w) || poolSpent.Match(w)
}

// modelLimited says a refusal for want of quota, credit or rate is the
// model's own, not the key's or account's: a relay's pooled credentials of
// the model cooled down (modelCooledDown), the vendor's words name the
// model it limited (modelNamed), or Antigravity's quota of the model's
// pool is used up (antigravityPoolSpent).
func modelLimited(c *candidate, why string, body []byte) bool {
	return modelCooledDown(why, body) || modelNamed(c, why, body) || antigravityPoolSpent(c, why, body)
}

// antigravityPoolQuota is Antigravity's refusal of a model whose quota pool
// is used up, in agy's words ("Individual quota reached. Please upgrade
// your subscription to increase your limits. Resets in 1h18m40s.", or, for
// the Claude and GPT-OSS pool, "Third-party quota reached. Please switch to
// Gemini models or upgrade your subscription to increase your limits.
// Resets in 3h22m19s.", which the agy-cli plugin relays) or Code Assist's
// ("You have exhausted your capacity on this model. Your quota will reset
// after 3h19m30s.").
//
// The agy plugins frame each quota refusal of a model as "Antigravity
// quota reached: …" or "Antigravity quota or rate limit reached: …", and
// agy words the third-party pool's newer notice by its window ("5-hour
// third-party usage limit reached. Switch to Gemini models …",
// plugins#2371). CNYellowMaster on X (magpie 0.1.6650, agy-tui 0.1.86):
// the 首选账号's Gemini pool at 0%, its "agy-tui: Antigravity quota or rate
// limit reached: RESOURCE_EXHAUSTED (code 429): Resource has been
// exhausted (e.g. check quota)." matched none of these, so it rested the
// whole account, Claude and GPT with 86% left too. Google has no
// allowance of the whole Antigravity account to run out, so each of them
// is the model's pool; the one account-wide refusal, AI credits too low,
// is worded apart and still rests the account.
//
// agy-tui 0.1.92 (plugins#2702) words a bare RESOURCE_EXHAUSTED, one with
// no reset, as "agy-tui: Antigravity rate limited (RESOURCE_EXHAUSTED, no
// reset given)", without "quota", so it reads as a rate limit's short rest
// and not a quota's (one conversation Antigravity turned away swept 8
// accounts, each rested 15 minutes). It is the same 429 of the model's
// pool, so it rests the model for that short time, not the account
// (#10633).
var antigravityPoolQuota = lazyre.New(`(?i)\b(?:individual|third-party) quota reached\b|\bexhausted your capacity on this model\b|\bantigravity quota (?:or rate limit )?reached\b|\bantigravity rate limited\b|\b\d+-(?:hour|day|week|month) (?:[a-z-]+ ){0,3}usage limit reached\b`)

// antigravityPoolSpent says a quota refusal is Antigravity's for the
// model's pool, not the account's: Google counts an Antigravity account's
// quota per pool of models (Claude and GPT in one, Gemini's apart), and
// has no allowance of the whole account to run out. It rests the model,
// so the account's other pools are still asked. BruceLu73129013 on X
// (agy-cli 0.1.87): Opus used up rested the account, and Gemini 4 Carbon,
// its quota left, was answered the same 429 from the rest (timedHeld).
// The retired built-in's readings told the pools apart (Pooled); agy-cli's
// windows are display only (aside), so routing has no reading to narrow
// the rest by, and the refusal's own words are what tell it. Only a
// Google sign-in's (googleSignIn): another vendor's "individual quota
// reached" says nothing of pools, and rests what it always did.
//
// A relay that serves an agy-cli account behind a key (an OpenAI-compatible
// provider of its own name, another magpie behind a relay that drops
// magpie's headers) passes the same refusal on in the plugin's own framing,
// "agy bridge: Antigravity quota reached: …" (agyBridgeQuota), or Code
// Assist's "exhausted your capacity on this model". That is the model's
// pool upstream too, not the key's allowance at the relay, so it rests the
// model on that key (mayne_wong on X, magpie 0.1.5515: a relay's "agy
// bridge … out of its allowance" 429 rested the whole key for 115h, and
// every other model on it was answered the kept 429). Antigravity's bare
// words from any other provider still rest what they always did.
func antigravityPoolSpent(c *candidate, why string, body []byte) bool {
	if c.model == "" || why != failQuota && why != failRate {
		return false
	}
	words := wordsOf(body)
	if googleSignIn(c.p) {
		return antigravityPoolQuota.Match(words)
	}
	return agyBridgeQuota.Match(words)
}

// agyBridgeQuota is the agy-cli plugin's quota refusal as a relay passes it
// on ("agy bridge: Antigravity quota reached: Individual quota reached. …
// Resets in 115h…"), the agy-tui plugin's ("agy-tui: Antigravity quota
// reached: Third-party quota reached. …", plugins#2093), or Code Assist's,
// which names the model itself. Each plugin's framing of a model's 429
// ("… Antigravity quota or rate limit reached: RESOURCE_EXHAUSTED …", or
// a quota notice in agy's newer words) is the pool's as well, and so is
// agy-tui's bare 429 with no reset, "agy-tui: Antigravity rate limited
// (RESOURCE_EXHAUSTED, no reset given)" (plugins#2702, #10633).
var agyBridgeQuota = lazyre.New(`(?i)\bagy(?: bridge|-tui): antigravity (?:quota (?:or rate limit )?reached|rate limited)\b|\bexhausted your capacity on this model\b`)

// agyToolsUnloadedWords are agy-cli's words for a session whose agy never
// listed the request's tools: "agy bridge: agy never loaded the request's 15
// tools: the bridge's MCP server, which agy starts through this plugin's own
// `nc` shim …, didn't answer within 20s" (502), or agy gave up on that
// server, or no shim it can run could be written ("agy bridge: agy can't
// load the request's N tools", 501). The server and its shim are the
// plugin's own, on this computer; the account isn't asked anything until
// they answer (GoldenLoaf12h on X).
var agyToolsUnloadedWords = lazyre.New(`(?i)\bagy bridge: agy (?:never loaded|can't load) the request's \d+ tools?\b`)

// agyToolsUnloaded says a plugin's failure is agy-cli's tool bridge not
// reaching agy (agyToolsUnloadedWords). A key's, a relay passing the words
// on, still rests as it would: the relay's computer is the one to mend.
func agyToolsUnloaded(c *candidate, body []byte) bool {
	return c.p.IsPlugin() && agyToolsUnloadedWords.Match(wordsOf(body))
}

// modelLimitedBy is modelLimited, and a Claude account's plain rate limit
// (claudeModelRate) too, which the reply's headers help tell.
func modelLimitedBy(c *candidate, why string, header http.Header, body []byte) bool {
	return modelLimited(c, why, body) || claudeModelRate(c, why, header, body)
}

// claudeModelRate says a Claude account's 429 rate_limit_error, which names
// no window, is the limit of the model it was sent for: Anthropic counts
// rate limits per model (kaitokiku on X: Fable rate limited rested the
// account, and Opus showed "限流 · 42 分钟后恢复" with it, though Opus
// answered). A refusal of the account's allowance rests the account: the
// 5-hour, session, weekly or usage words (failQuota, never failRate), or
// anthropic-ratelimit-unified headers whose representative claim is a
// window that counts every model.
func claudeModelRate(c *candidate, why string, header http.Header, body []byte) bool {
	if why != failRate || c.model == "" || c.p.Account == nil || c.p.Account.UsageAgent() != "claude" {
		return false
	}
	if claim := strings.ToLower(header.Get("anthropic-ratelimit-unified-representative-claim")); claim != "" {
		switch claim {
		case "five_hour", "seven_day", "overage", "session", "weekly":
			return false
		}
	}
	return !claudeWindowWords.Match(bytes.ToLower(wordsOf(body)))
}

// modelNamed says a rate or quota refusal names c's model in the vendor's
// words, as the vendors that count per model do: OpenAI's "Rate limit
// reached for gpt-4o in organization … on tokens per min", Groq's "Rate
// limit reached for model `llama-3.3-70b-versatile` … on tokens per day",
// Gemini's quota failure with the model in its quotaDimensions (#2120324393599729686,
// WJaunita45604 on X). The limit is that model's, on that key or account:
// its other models are still asked, where the whole key used to rest until
// the one model came back. A refusal that names no model, or another, is the
// key's or account's, but for a provider whose limits magpie knows nothing
// of (unsaidLimit); and so is one for want of credit, a balance every model
// draws on.
func modelNamed(c *candidate, why string, body []byte) bool {
	if c.model == "" || why != failRate && why != failQuota {
		return false
	}
	words := bytes.ToLower(wordsOf(body))
	name := strings.ToLower(c.model)
	if namesModel(words, name) || claudeFamilyLimit(c, name, words) {
		return true
	}
	// a name the router prefixed (vendor/model) is said without it
	if i := strings.LastIndexByte(name, '/'); i >= 0 && i < len(name)-1 {
		return namesModel(words, name[i+1:])
	}
	return false
}

// claudeFamilyLimit says a Claude account's refusal is its own limit for
// the family of model, as Claude Code words it: "You've reached your Fable
// limit. Run /usage-credits to continue or switch models with /model"
// (YsiCing on X: Opus was refused with it, its quota left). The family is
// the word between "your" and "limit", found in the model's id. The
// account-wide windows say "usage", "session", "weekly", "5-hour"
// or nothing ("You've hit your limit"), and rest the account.
func claudeFamilyLimit(c *candidate, model string, words []byte) bool {
	if c.p.Account == nil || c.p.Account.UsageAgent() != "claude" {
		return false
	}
	m := claudeFamilyWords.FindSubmatch(words)
	if m == nil {
		return false
	}
	switch fam := string(m[1]); fam {
	case "usage", "session", "weekly", "monthly", "daily", "hourly", "rate", "plan", "message", "credit", "credits", "free", "extra", "overage":
		return false
	default:
		return strings.Contains(model, fam)
	}
}

// namesModel says name stands in words as a whole id: not the front of a
// longer one (gpt-4o in gpt-4o-mini), nor the end of one. A full stop or
// colon that ends a sentence still ends the id.
func namesModel(words []byte, name string) bool {
	n := []byte(name)
	if len(n) == 0 {
		return false
	}
	idByte := func(b byte) bool {
		return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '-' || b == '_' || b == '.'
	}
	for from := 0; ; {
		i := bodyIndexBytes(words[from:], n)
		if i < 0 {
			return false
		}
		i += from
		end := i + len(n)
		from = i + 1
		if i > 0 && (idByte(words[i-1]) || words[i-1] == ':' && i > 1 && idByte(words[i-2])) {
			continue
		}
		if end < len(words) {
			b := words[end]
			if idByte(b) && !(b == '.' && (end+1 == len(words) || !idByte(words[end+1]))) {
				continue
			}
		}
		return true
	}
}

// remoteModelRest says a refusal for want of quota, credit or rate rests
// only the model it was about, when it came from another computer's magpie
// (a Remote magpie provider, LAN share): that magpie serves each of its
// models from its own providers and rests them itself, so one of them out
// of quota there says nothing of the others (bigsteven on Discord: the
// remote's 429 for one model rested every model on it for the 3 hours it
// named). A restricted account, or one its vendor wants verified first, is
// that computer's account too, on the model it serves there (#1849: the
// restricted one says so in magpie's own words, which no vendor uses, so
// the refusal is read whoever answered). Its key refused, or the computer
// unreachable, still rests it whole, and so does the key's own limit there
// (keyLimited's 429, with remoteKeyLimitHeader), which refuses every model
// alike (#2077). A magpie added by hand, as an OpenAI-compatible provider
// of its own name, is one all the same: its reply names the provider that
// answered there (providerHeader, which keepRetry notes as
// answeredThereHeader), as no vendor's does (lagrangepoint1813
// on Discord: "Remote Magpie: Claude Code: You've hit your session
// limit" answered every model of it for the five hours it named).
func remoteModelRest(c *candidate, why string, header http.Header) bool {
	if !c.p.IsRemoteMagpie() && header.Get(answeredThereHeader) == "" || header.Get(remoteKeyLimitHeader) != "" || header.Get(keyLimitThereHeader) != "" {
		return false
	}
	return why == failQuota || why == failCredit || why == failRate || why == failRestricted || why == failVerify
}

// restSlow counts a slow start — let go for no first token in its group's
// FirstToken — against the candidate's model on its account or key
// (restID), and rests that model there from the slowRests'th in a row: a
// minute, twice as long each time after, up to the provider's rest cap.
// One alone rests nothing, a long prompt being slow to start anywhere; a
// run ends when the model answers there (servedCandidate) or slowForget
// passes with none. Its other models and the account's other mates are
// asked as before (小八 on Discord: WorkBuddy's kimi-k3-1 and glm-5.3,
// out of a per-model token limit the vendor never named, stalled 15 times
// in 17 minutes, each request waiting 30s for it before the fallback
// answered). A slow start while it rests for one keeps the count where it
// is, so one request's tries don't stretch it. A provider set never to
// rest after a failure that says nothing of why (RestCapOff) isn't
// rested, nor its slow starts counted.
func restSlow(c *candidate, now time.Time) (Rest, bool) {
	if c.p.NoFailRest() || c.off {
		return Rest{}, false
	}
	id := c.restID()
	prev, resting := restOf(id)
	routed.Lock()
	run := routed.slow[id]
	if now.Sub(run.at) >= slowForget {
		run.n = 0
	}
	if !resting || prev.Why != failSlow || run.n == 0 {
		run.n++
	}
	run.at = now
	routed.slow[id] = run
	routed.Unlock()
	if run.n < slowRests {
		return Rest{}, false
	}
	d, by := min(fallbackCooldown<<min(run.n-slowRests, 10), c.p.RestCapOr(longestRetry)), "cooldown"
	if run.n > slowRests {
		by = "backoff"
	}
	r := Rest{Why: failSlow, Status: http.StatusGatewayTimeout, Until: onWall(now.Add(d)), By: by, Failures: run.n, Key: id, Model: c.model}
	if a := c.p.Account; a != nil {
		r.agent, r.user = a.UsageAgent(), a.User
	}
	restingUntil.Lock()
	if until, ok := restingUntil.m[id]; ok && until.After(r.Until) {
		// resting longer already, for what another failure said
		kept := restingUntil.note[id]
		kept.Until = until
		restingUntil.Unlock()
		return kept, true
	}
	ladder := keptRest(restingUntil.note[id])
	restingUntil.m[id] = r.Until
	restingUntil.note[id] = r
	restingUntil.Unlock()
	if ladder {
		saveRests() // its ended ladder rest is a slow one's now
	}
	return r, true
}

// restOverload is how long c's model sits out on its account after its
// vendor said it is overloaded (vendorOverloaded), By "overloaded", and
// how many overloads in a row that makes: overloadRest() the first time,
// twice as long for each one after, up to 20 times that (10 minutes),
// each a fifth longer or shorter at random; never shorter than the vendor's
// Retry-After, or the one its body carries (withCarriedWait), up to
// overloadRestMost. Overloaded again while it still
// rests (asked all the same, as the last one left, or by another request
// that took it before the rest) keeps the count where it is, so one
// request's tries don't climb it; it climbs once a rest is over and the
// vendor is still overloaded. The run ends when the model answers there
// (servedCandidate), or overloadForget passes with no overload.
func restOverload(c *candidate, header http.Header, now time.Time) (time.Duration, string, int) {
	id := c.restID()
	prev, resting := restOf(id)
	routed.Lock()
	run := routed.overloads[id]
	overloadStep(&run, resting && prev.By == "overloaded", now)
	routed.overloads[id] = run
	routed.Unlock()
	return overloadRestFor(run, header, now), "overloaded", run.n
}

// overloadStep moves run, a model's overloads in a row on one account,
// on by an overload at now: a new spell after overloadForget, the same
// step while it still rests for one (resting), one step up otherwise.
func overloadStep(run *slowRun, resting bool, now time.Time) {
	if now.Sub(run.at) >= overloadForget {
		run.n = 0
	}
	if !resting || run.n == 0 {
		run.n++
	}
	run.at = now
}

// overloadRestFor is how long run's step rests the model (restOverload).
func overloadRestFor(run slowRun, header http.Header, now time.Time) time.Duration {
	d := min(overloadRest()<<min(run.n-1, 10), 20*overloadRest())
	d = time.Duration(float64(d) * overloadJitter())
	if w := retryAfter(header, now); w > d {
		d = min(w, overloadRestMost)
	}
	return d
}

// overloadRest is the first rest of a model its vendor said is
// overloaded: 30 times retryPause, 30s, as the patience's longest pause
// (replanLongest).
func overloadRest() time.Duration { return 30 * retryPause }

// overloadJitter spreads an overload rest ±20%, so a pool's accounts
// don't come back together (a variable for tests to set the order they
// come back in, TestGroupAsksAMemberBackAfterTheRound)
var overloadJitter = func() float64 { return 0.8 + 0.4*rand.Float64() }

// forgetOverload lifts c's overload rest and starts its ladder over:
// what was overloaded is no longer where c is asked (a Remote magpie
// saved at another address while a request to it waited, le13ure on X).
func forgetOverload(c *candidate) {
	for _, key := range []string{c.restKey(), c.restID()} {
		if r, ok := restOf(key); ok && overloadRested(r) {
			clearRest(key)
		}
	}
	routed.Lock()
	delete(routed.overloads, c.restID())
	routed.Unlock()
}

// overloadRested says r is a rest its vendor's overload took
// (restOverload).
func overloadRested(r Rest) bool {
	return r.By == "overloaded"
}

// unservedRested says r is a rest after its vendor said it doesn't serve
// the model on this key or account (modelRefused, codeAssistModelMissing).
func unservedRested(r Rest) bool {
	return r.unserved && r.said != ""
}

// backingOff says key still rests after a failure that said nothing of
// why (failOther), whose count a failure now would climb.
func backingOff(key string, now time.Time) bool {
	restingUntil.Lock()
	defer restingUntil.Unlock()
	until, ok := restingUntil.m[key]
	return ok && now.Before(until) && restingUntil.note[key].Why == failOther
}

// freeRateAlone says whether a rate limit is the model's alone because
// it is a free model beside paid ones (OpenCode Go's hy4-flash-free beside
// glm-5.3, xzhih on X): its rest, its backoff count and its sink are kept
// to the model, so the paid models the key still has room for go on.
func freeRateAlone(c *candidate, why string) bool {
	return why == failRate && c.p.FreeBesidePaid(c.model)
}

// vendorSaidWhen says whether a 429's headers or body name a time it is
// limited till, as rateRest reads them.
func vendorSaidWhen(header http.Header, body []byte) bool {
	now := time.Now()
	return max(retryAfter(header, now), resetsNoted(header, now), resetsAt(body, now)) > 0
}

// rateRest is how long a rate-limited candidate sits out: as long as the
// vendor says (Retry-After, a reset header or a reset time in its error),
// and a minute when it says nothing. One limited again as soon as its rest
// is over sits out twice as long as the last time, up to longestRateRest,
// until it answers: a free model WorkBuddy keeps refusing with 429 while
// the account still has credits was asked every minute, a request lost
// each time before the next model of the group was (01huadalang). Failing
// again while still resting — tried anyway, the last one left — keeps the
// count where it is, so one request's own retries don't stretch it.
func (s *Server) rateRest(c *candidate, header http.Header, body []byte, sharedPool bool, now time.Time) (time.Duration, string, int) {
	id := c.restKey()
	if c.isOpenRouterFree() && sharedPool || remoteModelRest(c, failRate, header) || modelLimitedBy(c, failRate, header, body) || freeRateAlone(c, failRate) || c.limits != scopeKey {
		id = c.restID()
	}
	n := 1
	restingUntil.Lock()
	if prev, ok := restingUntil.note[id]; ok && prev.Why == failRate {
		until := restingUntil.m[id]
		switch {
		case now.Before(until):
			n = max(prev.Failures, 1)
		case now.Sub(until) < rateForget:
			n = max(prev.Failures, 1) + 1
		}
	}
	restingUntil.Unlock()
	d, by := min(fallbackCooldown<<min(n-1, 10), c.p.RestCapOr(longestRateRest)), "cooldown"
	if n > 1 {
		by = "backoff"
	}
	// a Retry-After is held to the longest wait, as any vendor's "try
	// again in" is; a time the refusal names for when the account is back
	// (resetsAt, or as keepRetry noted it) is a statement of when it is,
	// believed as far as out of quota believes it: the same words rested
	// 8 days read as out of quota and an hour read as a rate limit (#1669)
	said, saidBy := retryAfter(header, now), "retry-after"
	if w := resetsNoted(header, now); w > said {
		said, saidBy = min(w, longestQuota), "resets"
	}
	if w := resetsAt(body, now); w > said {
		said, saidBy = min(w, longestQuota), "resets"
	}
	if said > 0 && said >= d {
		d, by = said, saidBy
	}
	return d, by, n
}

// full is when a subscription — or a key that reads its own windows —
// whose allowance, as last known, has a window used up for the
// candidate's model renews; zero otherwise. Used up is all but
// (usedShare), except In order: there an account at 98% is still tried in
// its turn, and one that fails then isn't benched until its week renews
// unless the vendor said it was out (#530). A Codex account that goes on
// on its credits is never: a window used up doesn't stop it (onCredits);
// nor is a key whose vendor goes on past its windows on a balance it
// holds (Kimi Code's booster, #5721).
func (c *candidate) full(now time.Time) time.Time {
	return c.fullAt(provider.SpentShareOf(c.p.Routing), now)
}

// fullAt is full with a window used up at share.
func (c *candidate) fullAt(share float64, now time.Time) time.Time {
	a, _ := c.allowance()
	if spendsCredits(&c.p, a) || c.p.Account == nil && a.OnCredits() {
		return time.Time{}
	}
	full := a.Full(c.windowsModel(), share, now)
	// a Claude account Claude Code said is out for the model's family
	// alone ("You've hit your Fable limit", claude-limits.json: from the
	// warm-up, a /usage run or a refusal it wrote) is full for that
	// family's models till the reset it named, and not for the others
	if acct := c.p.Account; acct != nil && acct.UsageAgent() == "claude" {
		if t := provider.ClaudeModelOutUntil(acct.User, c.model, now); t.After(full) {
			full = t
		}
	}
	return full
}

// usedUp: by its last reading a window of c's for the model is used up
// (full), and nothing says it goes on past it. A Codex account the user
// lets spend its credits may go on on them though its reading says none:
// ChatGPT may say it holds them on the refusal alone (@123xtv03k on X,
// TestCodexCreditsHeardOnTheRefusal), so it is asked in its place and
// rests if refused. One that is used up goes behind every one with room
// (behindOthers, spentBehind).
func (c *candidate) usedUp(now time.Time) bool {
	if acct := c.p.Account; acct != nil && acct.UsageAgent() == "codex" && provider.CodexCredits(acct.User) {
		return false
	}
	return !c.full(now).IsZero()
}

// onCredits: c is a Codex account that goes on past its allowance on its
// credits, as its last reading says, and the user lets it spend them
// (provider.CodexCredits): its allowance used up, the vendor spends the
// credits, so it isn't benched until the window renews (豆子 on Discord).
func (c *candidate) onCredits() bool {
	a, _ := c.allowance()
	return spendsCredits(&c.p, a)
}

// creditsAgain says whether c, refused with status and body, is asked
// again at once: a Codex account on its credits (onCredits) that the
// vendor said is out of its allowance. At the moment a window is used
// up ChatGPT may refuse the turn before it goes on to the credits; the
// next request is answered on them. A plugin's account held past that
// moment (creditsHeld) is not.
func creditsAgain(c *candidate, status int, body []byte) bool {
	return status == http.StatusTooManyRequests && failure(status, body) == failQuota && c.onCredits() && !c.creditsHeld(time.Now())
}

// creditsRefusedAgain: c is a plugin's account on its credits (onCredits)
// refused out of quota once more after the moment's rest the last such
// refusal took ("credits") is over, with no answer between (clearRest
// drops that rest's note). ChatGPT answers the next turn on the credits;
// a plugin's vendor may keep refusing till the window renews, with
// credits held: the user turned its auto-deduct off, or the credits
// don't pay for the model (#9534). Asked every minute, it was refused
// every minute till then. Read under the rest's id, the model's for a
// refusal that names it, as for the account's.
func (c *candidate) creditsRefusedAgain(now time.Time) bool {
	if c.p.Account == nil || !strings.HasPrefix(c.p.Account.UsageAgent(), "plugin:") || !c.onCredits() {
		return false
	}
	restingUntil.Lock()
	defer restingUntil.Unlock()
	for _, id := range []string{c.restKey(), c.restID()} {
		r, ok := restingUntil.note[id]
		until, had := restingUntil.m[id]
		if ok && had && r.Why == failQuota && r.By == "credits" && !now.Before(until) {
			return true
		}
	}
	return false
}

// creditsStanding is when the moment's rest ("credits") of c, a plugin's
// account, ends while it still stands; zero otherwise.
func (c *candidate) creditsStanding(now time.Time) time.Time {
	if c.p.Account == nil || !strings.HasPrefix(c.p.Account.UsageAgent(), "plugin:") {
		return time.Time{}
	}
	restingUntil.Lock()
	defer restingUntil.Unlock()
	for _, id := range []string{c.restKey(), c.restID()} {
		r, ok := restingUntil.note[id]
		if until, had := restingUntil.m[id]; ok && had && r.Why == failQuota && r.By == "credits" && now.Before(until) {
			return until
		}
	}
	return time.Time{}
}

// creditsWindow is, for a plugin's account refused on its credits again
// (creditsRefusedAgain, again), when the window its last reading has
// used up for the model renews, read as for an account with no credits:
// full is zero for one on them. Zero otherwise.
func (c *candidate) creditsWindow(again bool, now time.Time) time.Time {
	if !again {
		return time.Time{}
	}
	a, _ := c.allowance()
	return a.Full(c.windowsModel(), provider.SpentShareOf(c.p.Routing), now)
}

// creditsHeld: c is a plugin's account on its credits resting out of
// quota for longer than a moment (creditsRefusedAgain's rest): asked all
// the same, as the last one left, its refusal is not asked again at once
// (creditsAgain), as the vendor refuses it till then.
func (c *candidate) creditsHeld(now time.Time) bool {
	if c.p.Account == nil || !strings.HasPrefix(c.p.Account.UsageAgent(), "plugin:") {
		return false
	}
	for _, id := range []string{c.restKey(), c.restID()} {
		if r, ok := restOf(id); ok && r.Why == failQuota && r.By != "credits" && now.Before(r.Until) {
			return true
		}
	}
	return false
}

// spendsCredits is onCredits for the account of p, whose allowance is a:
// a Codex account the user lets spend them, or a plugin's account whose
// plugin says it goes on past a window on credits it holds
// (plugin.UsageWindow.Credits).
func spendsCredits(p *provider.Provider, a provider.Allowance) bool {
	if p.Account == nil || !a.OnCredits() {
		return false
	}
	ag := p.Account.UsageAgent()
	return ag == "codex" && provider.CodexCredits(p.Account.User) || strings.HasPrefix(ag, "plugin:")
}

// creditsLast: c is a Codex account on its credits (onCredits) that the
// user set to spend them only after everything else
// (provider.CodexCreditsLast), and by its last reading a window for the
// model is used up, where an account set not to spend them is held: it
// goes on on its credits now, so it is tried after every candidate that
// isn't (restLast), in its place among those that are. A call ChatGPT
// counts in no window (freeOnChatGPT) spends no credits, so it stays.
// Asked for gokoshiki on Discord: a subscription, then an API key, then
// the subscription's credits.
func (c *candidate) creditsLast(now time.Time) bool {
	acct := c.p.Account
	if acct == nil || acct.UsageAgent() != "codex" || !provider.CodexCreditsLast(acct.User) || freeOnChatGPT(c.model, acct.Plan) {
		return false
	}
	return c.pastWindows(now)
}

// pastWindows: by its last reading a window of c's for the model is used
// up, where an account not let spend credits is held, and c goes on past
// it on its credits (spendsCredits).
func (c *candidate) pastWindows(now time.Time) bool {
	a, _ := c.allowance()
	return spendsCredits(&c.p, a) && a.CapHeld(c.windowsModel(), provider.WindowCaps{Credits: true}, now) != nil
}

// creditsBehind: c is a plugin's account gone on past its windows on
// credits it holds (pastWindows), which its vendor spends after them and
// which last longer: a Kiro trial's run a year, the plan's credits end at
// the month's reset. Its provider's accounts not so are asked before it
// (weigh), so no plan's credits are lost unspent while a trial's are spent.
func (c *candidate) creditsBehind(now time.Time) bool {
	return c.p.Account != nil && strings.HasPrefix(c.p.Account.UsageAgent(), "plugin:") && c.pastWindows(now)
}

// behindOthers is cs with those on credits that go behind (creditsBehind)
// after the others with room, and before those used up with nothing to go
// on with (usedUp), each in its order, and the rest keys of those on
// credits. One used up goes behind whatever the routing, with or without
// one on credits: any window of it read used up, the week as much as the
// five hours. Before, only Quota first's own tiers (and Until used up's)
// put it there, and In order, In turn, by weight, Free first and Speed
// first sent it requests in its turn while another had room
// (gaubeebangeel on X: an Open Design account's 7 days used up, its 5
// hours not, was still sent requests, which Open Design answers on the
// wallet). It is never dropped: when it is the only one, or every one is
// used up, it is still asked, its refusal resting it as before.
func behindOthers(cs []candidate, now time.Time) ([]candidate, map[string]bool) {
	first := 0
	for first < len(cs) && !cs[first].creditsBehind(now) && !cs[first].usedUp(now) {
		first++
	}
	if first == len(cs) {
		return cs, nil // as nearly every request finds them: nothing copied
	}
	ahead := append(make([]candidate, 0, len(cs)), cs[:first]...)
	var behind, spent []candidate
	var keys map[string]bool
	for i := first; i < len(cs); i++ {
		c := &cs[i]
		switch {
		case c.creditsBehind(now):
			behind = append(behind, cs[i:i+1]...)
			if keys == nil {
				keys = map[string]bool{}
			}
			keys[c.rest] = true
		case c.usedUp(now):
			spent = append(spent, cs[i:i+1]...)
		default:
			ahead = append(ahead, cs[i:i+1]...)
		}
	}
	if len(behind) == 0 && (len(spent) == 0 || len(ahead) == 0) {
		return cs, nil
	}
	return append(append(ahead, behind...), spent...), keys
}

// allowance is the candidate's allowance as last known: a subscription
// account's, or a key's own windows when magpie reads them (a sub2api
// key's limits, provider.KeyAllowance). ok is false when it isn't known.
func (c *candidate) allowance() (provider.Allowance, bool) {
	if a := c.p.Account; a != nil {
		al, ok := allowances(a.UsageAgent())[a.User]
		return al, ok
	}
	return keyAllowance(c.p)
}

// windowsModel is the id c's allowance counts: an account's windows
// name the vendor's own model, even when the user lists it by another
// id; a key's quota groups name the listed model (#8661)
func (c *candidate) windowsModel() string {
	if c.p.Account == nil {
		return c.model
	}
	return c.p.OwnModelID(c.model)
}

// keepRetry passes on, with a vendor's error, what it said about when to
// try again: restAfter reads it to rest the candidate that long, and an
// agent given the error reads it too. When it said so in the error itself
// (ChatGPT's resets_at), that goes on as Retry-After.
func keepRetry(dst, src http.Header, body []byte) {
	for k, vs := range src {
		l := strings.ToLower(k)
		// retry-after-ms too, which OpenCode's gateway can send and
		// OpenCode reads first (retryAfterSaid)
		if l == "retry-after" || l == "retry-after-ms" || strings.Contains(l, "ratelimit") && strings.Contains(l, "reset") {
			dst[k] = vs
		}
	}
	now := time.Now()
	if d := resetsAt(body, now); d > 0 {
		// the error the agent gets says it in words, not resets_at: the
		// time goes on beside it, for restAfter to rest it that long
		dst.Set(resetsHeader, strconv.FormatInt(now.Add(d).Unix(), 10))
		if dst.Get("Retry-After") == "" {
			// a part of a second counts as one: a client that waits what it
			// is told isn't back before the vendor's time
			dst.Set("Retry-After", strconv.Itoa(int((d+time.Second-1)/time.Second)))
		}
	}
	if src.Get(remoteKeyLimitHeader) != "" {
		// another magpie's gateway key is over its own limit: noted for
		// restAfter, which rests that magpie whole (remoteModelRest), as
		// the held try's header is all it reads (#2791, ggbdpq: the
		// marker was left out, and the key's limit rested one model). A
		// note, not the marker, so a magpie this one answers doesn't read
		// another's key limit as this one's
		dst.Set(keyLimitThereHeader, "1")
	}
	if who := src.Get(providerHeader); who != "" {
		// another magpie refused it, naming its provider that did: this
		// magpie's own name for the provider goes in the same header
		// (noteMember), so it is noted beside it, for restAfter
		dst.Set(answeredThereHeader, who)
	}
	if note, ok := policyRefusal(body); ok {
		// the error the agent gets keeps the vendor's words but not its
		// code (bio_policy): that it was the safety filter goes on beside
		// it, for settle to try the next account (#248)
		dst.Set(refusedHeader, note)
	}
	if zdrCoded.Match(provider.Unechoed(body)) {
		// the error the agent gets may lose Command Code's code: that it
		// was its Zero Data Retention setting goes on beside it
		dst.Set(zdrHeader, "1")
	}
	if src.Get(shapeToldHeader) != "" {
		// a plugin said another member may take the request
		// (notePluginShape): noted for the routing loop
		dst.Set(shapeToldHeader, "1")
	}
}

// keepRetryOut is keepRetry onto a reply that goes to the client as it
// is, with no holdWriter to drop magpie's own notes.
func keepRetryOut(dst, src http.Header, body []byte) {
	keepRetry(dst, src, body)
	dst.Del(answeredThereHeader)
	dst.Del(shapeToldHeader)
	dst.Del(keyLimitThereHeader)
}

// keyLimitThereHeader carries, from keepRetry to restAfter, that another
// magpie refused with its gateway key's own limit (remoteKeyLimitHeader).
const keyLimitThereHeader = "X-Magpie-Key-Limit-There"

// A remote gateway key refuses a new conversation before routing.
// Match keySessionsSaid, distinct from a provider's own session limit.
func remoteSessionCap(p provider.Provider, status int, body []byte) bool {
	return status == http.StatusTooManyRequests && p.IsRemoteMagpie() &&
		bytes.Contains(body, []byte("its limit of conversations at once (Sessions at once)"))
}

// routedThere says a failure was another magpie's (a Remote magpie's)
// answer after its own routing had its turn: its same-one retries, its
// patience and its group's other members, which it was asked in full
// (answeredThereHeader). Asked again from here, every one of them ran
// again: one agent request sent the vendor 35 asks over 174s where the
// remote alone would have made 7 over 33s (YeYaka88 on X). It isn't asked
// again by this magpie's same-one retries or patience; this magpie's own
// other members still are, and a remote that couldn't be reached, or
// refused before routing, can still be tried unless it declined a retry.
func routedThere(header http.Header) bool {
	return header.Get(answeredThereHeader) != ""
}

// askedInFull says a failure came of a try that asked all it could: another
// magpie's after its own routing (routedThere), or a Claude account's after
// both the interactive mode and claude -p, in the stream its client waits
// on (askedTwiceHeader). Neither is asked again; other members still are.
func askedInFull(header http.Header) bool {
	return routedThere(header) || header.Get(askedTwiceHeader) != ""
}

// askedTwiceHeader carries, from the Claude bridge to the routing loop,
// that a turn's message the interactive mode didn't take was told to claude
// -p in the same stream already (relayFailing): its failure there, a 502
// that passes by its words, had the account asked again all the same.
const askedTwiceHeader = "X-Magpie-Asked-Twice"

// answeredThereHeader carries, from keepRetry to restAfter, the provider
// another magpie named on its refusal (providerHeader): the refusal is
// that magpie's model's (remoteModelRest).
const answeredThereHeader = "X-Magpie-Answered-There"

// refusedHeader carries, from keepRetry to settle, that an error status
// was the safety filter refusing the request, and what it said.
const refusedHeader = "X-Magpie-Refused"

// resetsHeader carries, from keepRetry to restAfter, when a subscription
// out of quota said it's back. A held error that is passed on after all
// leaves it out; one written straight to the agent carries it, harmlessly.
const resetsHeader = "X-Magpie-Resets-At"

// namedStatusHeader carries, from a relayed stream's error frame to the
// routing loop and restAfter, the status the frame named for itself
// (#4855): a plugin that already sent its 200 can only say what went
// wrong in the frame, and the status it names there — not the one its
// message's words guess — is what the failure rests as. The client never
// sees it.
const namedStatusHeader = "X-Magpie-Named-Status"

// failedNamed is status, or the status a relayed stream's error frame named
// for itself (#4855, namedStatusHeader), which the failure reads as.
func failedNamed(h http.Header, status int) int {
	if n, err := strconv.Atoi(h.Get(namedStatusHeader)); err == nil && n >= 400 && n < 600 {
		return n
	}
	return status
}

// resetsNoted is how long until the time keepRetry noted, if it did.
func resetsNoted(h http.Header, now time.Time) time.Duration {
	n, err := strconv.ParseInt(h.Get(resetsHeader), 10, 64)
	if err != nil || !time.Unix(n, 0).After(now) {
		return 0
	}
	return time.Unix(n, 0).Sub(now)
}

// carriedWaitHeaders are the headers a failure's body may carry its wait
// in (withCarriedWait).
var carriedWaitHeaders = []string{"Retry-After-Ms", "Retry-After"}

// withCarriedWait is header with the wait a failure's body carries in a
// headers object of its own, when the reply's headers say none: the
// ChatGPT backend's server_is_overloaded says how long to stay away
// there, {"error":{"code":"server_is_overloaded",…,"headers":
// {"retry-after":"371","retry-after-ms":"371000"}}}, over HTTP, in a
// stream's response.failed (whose failure body is that error object,
// eventOf) and beside an error event's error. Codex waits it out before
// it asks again (codex-rs sse/responses_error.rs, retry_after_header),
// and a WebSocket's error frame had its headers read so already
// (codexSocketError). Unread, an overloaded seat rested 30s, 60s, 120s
// and was asked again in each of its 5 or 6 minutes, and answered 529
// every time (DongMou85990 on X, #9332). header itself when the body
// carries nothing, or the reply said a wait of its own.
func withCarriedWait(header http.Header, body []byte) http.Header {
	for _, k := range carriedWaitHeaders {
		if header.Get(k) != "" {
			return header
		}
	}
	b := bytes.TrimSpace(body)
	if len(b) == 0 || b[0] != '{' || !bytes.Contains(b, []byte(`"headers"`)) {
		return header
	}
	// the first value alone: a stream's failure says its message after
	// the error object (eventOf)
	var first json.RawMessage
	if json.NewDecoder(bytes.NewReader(b)).Decode(&first) != nil {
		return header
	}
	var out http.Header
	for _, path := range []string{"error.headers", "response.error.headers", "headers"} {
		gjson.GetBytes(first, path).ForEach(func(k, v gjson.Result) bool {
			for _, name := range carriedWaitHeaders {
				if strings.EqualFold(k.String(), name) && (v.Type == gjson.String || v.Type == gjson.Number) {
					if out == nil {
						out = header.Clone()
						if out == nil {
							out = http.Header{}
						}
					}
					if out.Get(name) == "" {
						out.Set(name, v.String())
					}
				}
			}
			return true
		})
	}
	if out == nil {
		return header
	}
	return out
}

// retryAfter is when a vendor says to try again: Retry-After, in seconds
// or as a date, or the reset headers of OpenAI's and Anthropic's kind.
func retryAfter(h http.Header, now time.Time) time.Duration {
	return min(retryAfterSaid(h, now), longestWait)
}

// retryAfterSaid is retryAfter as the vendor said it, not held to the
// longest wait: the time a limit's notice is shown till (limitEnd).
func retryAfterSaid(h http.Header, now time.Time) time.Duration {
	var d time.Duration
	// retry-after-ms first, as OpenCode's client reads its gateway's
	// refusals (packages/ai/src/route/executor.ts, retryAfterMs, v2.4.4)
	// and OpenAI's and Anthropic's SDKs read theirs: a free model Zen
	// refused for 90 seconds rested 15 minutes (CorrectRoad on X)
	if v := h.Get("Retry-After-Ms"); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil && n > 0 && !math.IsInf(n, 0) {
			d = time.Duration(min(n, float64(math.MaxInt64/int64(time.Millisecond))) * float64(time.Millisecond))
		}
	}
	if v := h.Get("Retry-After"); v != "" && d <= 0 {
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			d = time.Duration(n * float64(time.Second))
		} else if t, err := http.ParseTime(v); err == nil {
			d = t.Sub(now)
		}
	}
	for k, vs := range h {
		k = strings.ToLower(k)
		if d > 0 || len(vs) == 0 || !strings.Contains(k, "reset") || !strings.Contains(k, "ratelimit") {
			continue
		}
		if base, ok := strings.CutSuffix(k, "-reset"); ok && strings.Contains(base, "ratelimit-unified") && h.Get(base+"-status") != "rejected" {
			// an allowance window that didn't refuse (allowed,
			// allowed_warning, or no status said) only says when it
			// renews, not when to try again: magpie says a Claude
			// account's kept 5-hour window on every reply of its own
			// (limitHeaders), and a passing 502 beside it was taken to
			// say "hours", so it was never asked again after a moment
			// (#8824). A window Anthropic rejected says when it is back
			continue
		}
		v := vs[0]
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			d = max(d, t.Sub(now))
		} else if w, err := time.ParseDuration(v); err == nil {
			d = max(d, w)
		} else if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 1e9 {
			d = max(d, time.Unix(n, 0).Sub(now))
		}
	}
	if d <= 0 {
		return 0
	}
	return d
}

var allowances = provider.Allowances

// Shares of an allowance past which an account is kept for when the others
// can't take a request (routes.LowShare, routes.UsedShare).
const (
	lowShare  = routes.LowShare
	usedShare = routes.UsedShare
)

// route orders one provider's candidates as its routing says.
func route(p provider.Provider, cs []candidate, model string, from provider.Protocol) []candidate {
	cs, _ = weighAs(&p, cs, model, from, takesTurn)
	return cs
}

// weighing is what one provider's candidates were ordered by: the share of
// its allowance each account has used and when that renews, and the tokens
// each served lately. The routing trace shows the same.
type weighing struct {
	lefts map[allowanceKey]left // the allowance of each account and model

	tokens map[string]float64 // least used: tokens each served lately
	calls  map[string]float64 // least used, of a media request: those each answered lately (servedMedia)

	// free is each seat's model costing nothing there, by rest key: filled
	// only when the routing weighs by it (routes.Strategy.ByFree)
	free map[string]bool

	// expires is when each free seat's quota is first lost (routes.Expires),
	// by rest key: filled only when the routing weighs by plan
	// (routes.Strategy.ByPlan, Free quota by expiry), a paid seat's too
	// when it weighs by price as well (Free, then cheapest)
	expires map[string]time.Time

	// speed is each seat's speed lately, by restID (a group's heads can
	// be two models on one key): its ms to the first token, its tokens a
	// second, and its upload's bytes a second where this request's size
	// counted (uploadOf). Filled only when the routing weighs by it
	// (routes.Strategy.BySpeed)
	speed map[string][3]float64

	// price is what each seat's model costs at the request's time, by
	// restID (a group's heads can be two models on one key): filled only
	// when the routing weighs by it (routes.Strategy.ByPrice)
	price map[string]seatPrice

	// behind is the accounts on credits weigh put after the others
	// (creditsBehind), by rest key
	behind map[string]bool
	// window is each seat's model's context window, by restID: filled
	// only when the routing weighs by it (routes.Strategy.ByWindow)
	window map[string]int
}

// seatPrice is a seat's price at the request's time, as Cheapest weighed
// it and the trace tells it: a million tokens in and a million out, and
// whether that is its vendor's peak-hour price.
// priceClock is the hour Cheapest prices at; a test holds it.
var priceClock = time.Now

type seatPrice struct {
	in, out, cache float64
	peak           bool
	// a media request's (provider.UnitPrice): by is what each is the price
	// of when that isn't tokens of text, free when its model is said to
	// cost nothing there
	by   string
	each float64
	free bool
}

// tell is pr as the trace tells it.
func (pr seatPrice) tell() *SeatPrice {
	sp := &SeatPrice{Input: pr.in, Output: pr.out, CacheRead: pr.cache, Peak: pr.peak, Free: pr.free, Each: pr.each}
	if pr.by != "" {
		_, sp.Unit, _ = strings.Cut(pr.by, ":")
		switch {
		case sp.Unit == catalog.UnitToken:
			sp.Unit = "token"
		case sp.Unit == catalog.UnitSecond && strings.HasPrefix(pr.by, "audio."):
			sp.Unit, sp.Each = "minute", pr.each*60 // as its vendors price it
		}
	}
	return sp
}

func seatPriceOf(c *candidate, set *settings.Settings, at time.Time) (seatPrice, bool) {
	if c.media {
		u, ok := c.p.UnitPriceAt(set, c.model, at)
		return seatPrice{in: u.In, out: u.Out, by: u.By, each: u.Price, free: u.Free}, ok
	}
	pr, ok := c.p.PriceAt(set, c.model, at)
	if !ok {
		return seatPrice{}, false
	}
	peak := pr.Peak.At(at)
	pr = pr.In(at)
	return seatPrice{in: pr.Input, out: pr.Output, cache: pr.CacheRead, peak: peak}, true
}

// sameUnit is whether Cheapest can rank cs by their prices: always for a
// chat, whose models are all priced by the token; for a media request only
// when those that cost something are priced by the same thing
// (seatPrice.by). One with no price known goes last either way.
func sameUnit(cs []candidate, price map[string]seatPrice) bool {
	by, some := "", false
	for _, c := range cs {
		if !c.media {
			continue
		}
		pr, ok := price[c.restID()]
		switch {
		case !ok, pr.free:
		case some && pr.by != by:
			return false
		default:
			by, some = pr.by, true
		}
	}
	return true
}

type allowanceKey struct {
	rest, model string
}

func (c *candidate) allowanceKey() allowanceKey {
	return allowanceKey{c.rest, c.model}
}

type left struct {
	used float64
	// freePlan: a Remote magpie's member whose card is of an account
	// signed in to a free plan there (provider.RemoteSeat), or any
	// account holding free quota not used up, on whatever plan
	// (provider.Allowance.FreeLeft); this magpie's own accounts' plans
	// are told by Account.Plan
	freePlan bool
	// weekLow: used is at lowShare or more for its budget windows alone,
	// no rate cap of it near full (Allowance.CapUsed, routes.Seat.WeekLow)
	weekLow bool
	renews  []time.Time
	// fullest: when the window used is the share of renews
	// (Allowance.Fullest), zero when not known
	fullest time.Time
	// fullestName: that window's name, when more than one counts the model
	fullestName string
	soon        []time.Time // renews as Smart ranks them (Allowance.Renewal)
	// unreached: how many of soon's windows Smart passes over, as they
	// can't be used up before they renew any more (Allowance.Unreached)
	unreached int
	lost      time.Time // when the first of what its windows have left is lost (Allowance.LostAt)
	lapsing   float64   // points of used lost soon unspent (Allowance.Lapsing)
	lapse     time.Time // when the soonest of what is left is lost (Allowance.Lapse)
	pace      float64   // weekly pace: share of its week left per hour until it renews
	due       time.Time // when the window that pace went by renews; zero when not known
	// restarts: when an auto-used reset starts its windows again
	// (Allowance.Restarts), zero when none will; dueRestart: due is that,
	// sooner than the window renews by itself; dueExpiry: due is when
	// credits in it expire, sooner than it renews (Allowance.Pace)
	restarts              time.Time
	dueRestart, dueExpiry bool
	// dueShort: pace went by a short window beside the week, due is when
	// it renews and dueLeft its own share left then (Allowance.PaceShort)
	dueShort bool
	dueLeft  float64
	// the count used is the share of, when the vendor counts it so
	// (Allowance.Count): amount of of, in unit
	amount, of float64
	unit       string
	// credits: a Codex account that goes on on its credits once its
	// allowance is used up (spendsCredits); first: one set to spend them
	// before another account (provider.CodexCreditsFirst)
	credits, first bool
	// bal is a prepaid wallet's balance in balUnit (Allowance.Left,
	// #3950); balIn says whose wallet it is, provider and unit, and is
	// empty when no balance was told: routes.Seat.LeftIn
	bal            float64
	balUnit, balIn string
}

// learns: c is a subscription whose allowance isn't known yet, of an agent
// that tells it as it answers (Claude Code's rate_limit_event; a ChatGPT
// account's x-codex-* headers, provider.NoteCodexLimits). A Codex account
// only while it hasn't answered lately (codexAnswered): its reply makes it
// known when it tells the week, and one that told nothing isn't sent
// every request first. Not known and kept after those known, an account
// whose usage can't be read was never sent one, under Use before expiry
// (a whole week ahead of it) and Smart alike (peterpark8527 on Discord).
func learns(c *candidate, lefts map[allowanceKey]left) bool {
	if _, known := lefts[c.allowanceKey()]; known || c.p.Account == nil {
		return false
	}
	switch c.p.Account.Agent {
	case "claude":
		return true
	case "codex":
		// only behind one known: of accounts none known, the order stands,
		// and no week is started before it is needed
		return len(lefts) > 0 && !codexAnsweredLately(c.p.Account.UsageAgent(), c.p.Account.User, time.Now())
	}
	return false
}

// weighAs orders one provider's candidates as its routing says, and tells
// what it went by: a plugin's accounts gone on past their windows on
// credits behind the others (creditsBehind), unless the user picks the
// account; with Sink on, those rate limited with quota left behind the
// others (sink.go). A group's heads keep the group's order: a member's
// trial is spent before the next member.
// With at looksOnly it is for a preview (PlanGroup): the routing's strategy
// orders cs from its pool's state and changes none of it (routes.Peek),
// another magpie's card isn't asked for again, and a strategy a plugin
// registered isn't run — it may keep state of its own — so its pool is
// left in its listed order. With at retakesTurn the request ordered the pool
// once already (turning).
func weighAs(p *provider.Provider, cs []candidate, model string, from provider.Protocol, at turning) ([]candidate, weighing) {
	cs, wg := weighRouted(p, cs, model, from, at)
	if p.Routing != provider.Manual && !strings.HasPrefix(p.ID, provider.GroupPrefix) {
		cs, wg.behind = behindOthers(cs, time.Now())
	}
	if sinks(p.Sink, p.Routing) {
		cs = sinkLast(cs)
	}
	return cs, wg
}

// routingOf is how a pool routed so is routed now. A routing no strategy
// serves (routes.Find: plugins/rotation off) is its listed order, In
// order's, and so is what the core does for one besides ordering it: a
// turn's mark, spreading a group's sessions, sending the rate limited back
// and a group's heads.
func routingOf(routing string) string {
	if routing == "" || routing == provider.Manual || routing == provider.Dynamic || routes.Served(routing) {
		return routing
	}
	return provider.Ordered
}

// keepsWeek: routed so, a pool keeps an account running low on its week
// alone with those that have room (routes.Seat.WeekLow): Smart, Use
// before expiry and Before expiry, one by one (which picks as Use before
// expiry does), which spend what a reset would lose.
func keepsWeek(routing string) bool {
	r := routingOf(routing)
	return r == "" || r == provider.Pace || r == provider.PaceDrain
}

// goesRound: routed so, a pool goes round by itself (in turn, by weight),
// so its first is marked as the turn's and the rate limited aren't sent
// back.
func goesRound(routing string) bool {
	r := routingOf(routing)
	return r == provider.Rotate || r == provider.Weighted
}

// weighRouted is weigh by the routing alone.
func weighRouted(p *provider.Provider, cs []candidate, model string, from provider.Protocol, at turning) ([]candidate, weighing) {
	dry := at == looksOnly
	var wg weighing
	if len(cs) == 0 {
		return cs, wg
	}
	// each account's own agent's: a group weighs accounts of several. One
	// alone is weighed against nobody, but what it has left is still
	// told: the Routing page shows it (#1016)
	known := map[string]map[string]provider.Allowance{}
	var remoteFree map[allowanceKey]bool
	// when a free model's own tokens are lost (Allowance.FreeEnds), for a
	// routing that spends free quota by it (ByPlan)
	var freeEnds map[allowanceKey]time.Time
	now := time.Now()
	wg.lefts = map[allowanceKey]left{}
	for i := range cs {
		c := &cs[i]
		var a provider.Allowance
		var ok, free bool
		whose := c.p.ID       // whose wallet a balance is in
		m := c.windowsModel() // the model as its allowance counts it
		if c.p.IsRemoteMagpie() {
			// another magpie's: by the card of its provider serving the
			// model there, as last read from it (#6708, zzh11223311 on X);
			// read again in the background only when there is another to
			// weigh it against
			a, m, free, ok = remoteSeat(c.p, c.model, len(cs) > 1 && !dry)
		} else if c.p.Account == nil {
			// a key that reads its own windows is weighed by them as an
			// account is; any other key isn't known
			a, ok = keyAllowance(c.p)
		} else {
			ag := c.p.Account.UsageAgent()
			whose = ag
			if _, had := known[ag]; !had {
				known[ag] = allowances(ag)
			}
			a, ok = known[ag][c.p.Account.User]
		}
		if t := a.FreeEnds(m, now); ok && !t.IsZero() {
			if freeEnds == nil {
				freeEnds = map[allowanceKey]time.Time{}
			}
			freeEnds[c.allowanceKey()] = t
		}
		if ok && a.Applies(m) {
			u, r := a.For(m, now)
			pc, due := a.Pace(m, now)
			amt, of, unit := a.Count(m, now)
			rs := a.Restarts(now)
			l := left{used: u, renews: r, fullest: a.Fullest(m, now), fullestName: a.FullestName(m, now), soon: a.Renewal(m, now), lost: a.LostAt(m, now), unreached: a.Unreached(m, now), lapse: a.Lapse(m, now), lapsing: a.Lapsing(m, now), pace: pc, due: due, amount: amt, of: of, unit: unit,
				restarts: rs, dueRestart: !rs.IsZero() && due.Equal(rs), credits: spendsCredits(&c.p, a)} // one not known counts as unused
			l.dueExpiry = !l.dueRestart && !l.lapse.IsZero() && due.Equal(l.lapse)
			l.dueLeft, l.dueShort = a.PaceShort(m, now)
			l.weekLow = u >= lowShare && u < usedShare && a.CapUsed(m, now) < lowShare
			l.first = l.credits && c.p.Account.UsageAgent() == "codex" && provider.CodexCreditsFirst(c.p.Account.User)
			if b, bu, has := a.Left(m); has {
				// a wallet's figure is weighed only against the same
				// provider's in the same unit (routes.Seat.LeftIn)
				l.bal, l.balUnit, l.balIn = b, bu, whose+"\x00"+bu
			}
			l.freePlan = free || a.FreeLeft(m)
			wg.lefts[c.allowanceKey()] = l
		} else if free {
			if remoteFree == nil {
				remoteFree = map[allowanceKey]bool{}
			}
			remoteFree[c.allowanceKey()] = true
		}
	}
	if len(cs) < 2 {
		return cs, wg
	}
	// the routing's strategy orders them (internal/routes): Smart, or one
	// a plugin registered; one not registered leaves them in their order
	st, ok := routes.Find(p.Routing)
	if ok && dry {
		st, ok = builtinStrategy(p.Routing)
	}
	if !ok {
		return cs, wg
	}
	seats := make([]routes.Seat, len(cs))
	// a media request is weighed by those each answered lately, not by
	// the tokens its chats used (servedMedia)
	byCalls := cs[0].media && p.Routing == provider.LeastUsed
	routed.Lock()
	used := routed.used
	if byCalls {
		used = routed.calls
	}
	for i := range cs {
		c := &cs[i]
		l, known := wg.lefts[c.allowanceKey()]
		pace := l.pace
		if !known && c.p.Account != nil {
			pace = provider.FreshPace
		}
		seats[i] = routes.Seat{Key: c.rest, Account: c.p.Account != nil, Known: known, Learns: learns(c, wg.lefts),
			Used: l.used, WeekLow: l.weekLow, Soon: l.soon, Lost: l.lost, Unreached: l.unreached, Lapse: l.lapse, Lapsing: l.lapsing, Pace: pace, Weight: keyWeight(c), Resting: c.rests(), Tokens: used[c.restKey()].now(now), Credits: l.credits, First: l.first,
			Trial: l.credits && c.p.Account != nil && strings.HasPrefix(c.p.Account.UsageAgent(), "plugin:"),
			Left:  l.bal, LeftIn: l.balIn, Spent: spentRest(c), Lead: c.p.UseFirst}
	}
	routed.Unlock()
	if st.ByUse {
		by := map[string]float64{}
		for i := range cs {
			c := &cs[i]
			by[c.rest] = seats[i].Tokens
		}
		if byCalls {
			wg.calls = by
		} else {
			wg.tokens = by
		}
	}
	if st.ByFree {
		// only a routing that weighs by it pays for working it out: it
		// reads each candidate's provider list (provider.FreeModel)
		wg.free = map[string]bool{}
		for i := range cs {
			c := &cs[i]
			free := false
			if c.media {
				free = c.p.FreeSaid(settings.Ref(), c.model)
			} else {
				free = c.p.FreeModel(c.model)
			}
			seats[i].Free, wg.free[c.rest] = free, free
		}
	}
	if st.ByPlan {
		// an account's plan as its vendor or plugin named it
		// (Account.Plan): a free one is spent before a paid one, and the
		// trace tells it free with when its quota is first lost
		if wg.free == nil {
			wg.free = map[string]bool{}
		}
		wg.expires = map[string]time.Time{}
		for i := range cs {
			c := &cs[i]
			seats[i].FreePlan = c.p.Account != nil && provider.FreePlan(c.p.Account.Plan) || wg.lefts[c.allowanceKey()].freePlan || remoteFree[c.allowanceKey()]
			if seats[i].FreePlan {
				wg.free[c.rest] = true
			}
			// a model that costs nothing there spends no credits: what it
			// loses first is its own free tokens, where the account's
			// plugin says when those end (Allowance.FreeEnds)
			if t := freeEnds[c.allowanceKey()]; seats[i].Free && !t.IsZero() {
				seats[i].Lost, seats[i].Lapse = t, time.Time{}
			}
			// and a paid one's too where its price is weighed with it
			// (Free, then cheapest: of two alike, the soonest lost first)
			if wg.free[c.rest] || st.ByPrice {
				if t := routes.Expires(seats[i]); !t.IsZero() {
					wg.expires[c.rest] = t
				}
			}
		}
	}
	if st.BySpeed {
		// a map lookup each (speed.go): what was measured as answers
		// ended, never the usage history
		speeds.look()
		wg.speed = map[string][3]float64{}
		for i := range cs {
			c := &cs[i]
			if c.media || c.decides {
				// no answer of these is timed, so no turn is spent on
				// finding out: a chat's speed says nothing of a picture's,
				// and a decision goes by what chats told of the model
				seats[i].Untimed = true
				if c.media {
					continue
				}
			}
			seats[i].TTFT, seats[i].TPS = speedOf(c, now)
			var up float64
			seats[i].Upload, up = uploadOf(c, now)
			wg.speed[c.restID()] = [3]float64{seats[i].TTFT, seats[i].TPS, up}
		}
	}
	if st.ByPrice {
		// priced as Usage would count a call made now: the hour decides
		// a peak-billed vendor's price and a rate window's (provider.PriceAt)
		set, at := settings.Ref(), priceClock()
		wg.price = map[string]seatPrice{}
		for i := range cs {
			c := &cs[i]
			pr, ok := seatPriceOf(c, set, at)
			if !ok {
				continue
			}
			seats[i].Priced, seats[i].Cost, seats[i].CacheCost = true, pr.in+pr.out, pr.cache
			if pr.by != "" {
				seats[i].Cost = pr.each * 1e6 // a million, so a second's price isn't within Cheapest's hair of another's
			}
			wg.price[c.restID()] = pr
		}
		if !sameUnit(cs, wg.price) {
			// an image's price and a million tokens' rank nothing: those
			// that cost something count alike, after the free ones and
			// before one with no price known
			for i := range cs {
				c := &cs[i]
				if seats[i].Priced && !wg.price[c.restID()].free {
					seats[i].Cost, seats[i].CacheCost = 1, 0
				}
			}
		}
	}
	if st.ByWindow {
		// the window: the provider's own, else the catalog's (windowIn);
		// roomy has already left out those that can't take the request
		// at all (roomIn: a ChatGPT account takes up to its list's max)
		served := lazy.Value(provider.Served)
		wg.window = map[string]int{}
		for i := range cs {
			c := &cs[i]
			seats[i].Window = windowIn(served, c.p, c.model)
			wg.window[c.restID()] = seats[i].Window
		}
	}
	pool := at.of(p.ID, p.Routing)
	order := routes.Apply(st, pool, seats)
	out := make([]candidate, 0, len(cs))
	for _, i := range order {
		out = append(out, cs[i:i+1]...)
	}
	if st.BySpeed && !dry {
		// a request Speed first counted toward its next probe: each
		// candidate says so, for affinity to take it back (speedKept)
		if counted, probed := routes.Probing(seats, order); counted {
			for i := range out {
				out[i].probes = append(slices.Clip(out[i].probes), speedProbe{pool: pool, probed: probed, lead: probed && i == 0})
			}
		}
	}
	cs = out
	if st.Exact {
		return cs, wg
	}
	if p.Account == nil {
		sort.SliceStable(cs, func(i, j int) bool { return keyFit(&cs[i].p, cs[i].model, from) < keyFit(&cs[j].p, cs[j].model, from) })
	}
	return cs, wg
}
