package gateway

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// codexHolds are the ChatGPT accounts Codex's turns are relayed on as they
// came (codexUpstreamOn: Codex's own sign-in, or the account a compaction
// goes to) that ChatGPT refused with a 429 naming when they are back. The
// accounts loop rests and holds its own (timedHeld); a relayed turn has no
// candidate to rest, so it is held here: hsjzg58958 on X, an account
// limited for 300 seconds was asked again every time Codex tried again,
// till ChatGPT flagged it. Keyed by the account's user, lower case; a
// model the backend said is overloaded is held alone, under the user and
// the model (codexOverKey, noteCodexOverload).
var codexHolds struct {
	sync.Mutex
	m map[string]codexHold
	// over: each such model's overloads in a row (restOverload's ladder)
	over map[string]slowRun
}

// codexHold is a refusal given again without asking until it ends.
type codexHold struct {
	until  time.Time
	status int
	why    string // failRate, failQuota, failCredit or "overloaded"
	body   []byte // as ChatGPT said it, for Codex to show as it would
	ctype  string
	codex  http.Header // its x-codex-* windows, which Codex reads beside it
}

// codexHoldKey is who a turn relayed to base on on goes to, for its hold;
// "" for one not held: Codex's API key, which OpenAI's platform limits
// by its own headers Codex reads, or a sign-in magpie can't name.
func codexHoldKey(base string, on *provider.Provider) string {
	if base != provider.CodexBase {
		return ""
	}
	if on != nil {
		if on.Account == nil || on.LimitRestOff {
			return ""
		}
		return strings.ToLower(on.Account.User)
	}
	who, ok := provider.CodexSignedIn()
	if !ok {
		return ""
	}
	return strings.ToLower(who)
}

// noteCodexHold holds who after ChatGPT refused a turn with res's 429,
// when it named for how long (vendorSaidWhen), as rateRest reads it.
// onCredits: the account goes on past its allowance on credits
// (relayOnCredits), so one refused as out of it is held only a moment, as
// the accounts loop rests one (fallbackCooldown, "credits"), not until
// the window renews with its credits unspent.
// most, when not 0, is the most the user set a limit rests the account
// (provider.LimitRestCap, #1421).
// onlySpent: the user has it rest only for a quota used up
// (provider.RateRestOff), so a rate limit back within farWait holds
// nothing, as the accounts loop rests nothing for one.
func noteCodexHold(who string, status int, header http.Header, body []byte, onCredits, onlySpent bool, most time.Duration) {
	if who == "" || status != http.StatusTooManyRequests || !vendorSaidWhen(header, body) {
		return
	}
	why := failure(status, body)
	if why != failRate && why != failQuota && why != failCredit {
		return
	}
	now := time.Now()
	d := retryAfter(header, now)
	d = max(d, min(resetsNoted(header, now), longestQuota), min(resetsAt(body, now), longestQuota))
	if onlySpent && why == failRate && passingRate(header, body, now) {
		return
	}
	if onCredits && why == failQuota {
		d = min(d, fallbackCooldown)
	}
	if most > 0 {
		d = min(d, most)
	}
	if d <= 0 {
		return
	}
	codexHolds.Lock()
	defer codexHolds.Unlock()
	if codexHolds.m == nil {
		codexHolds.m = map[string]codexHold{}
	}
	if h, ok := codexHolds.m[who]; ok && h.until.After(now.Add(d)) {
		return // a longer hold stands
	}
	windows := http.Header{}
	for k, vs := range header {
		if strings.HasPrefix(strings.ToLower(k), "x-codex-") {
			windows[k] = slices.Clone(vs)
		}
	}
	codexHolds.m[who] = codexHold{until: onWall(now.Add(d)), status: status, why: why, body: append([]byte(nil), body...), ctype: header.Get("Content-Type"), codex: windows}
}

// codexOverKey is the hold of who's model, held for an overload; "" for
// one not held.
func codexOverKey(who, model string) string {
	if who == "" || model == "" {
		return ""
	}
	return who + "/" + model
}

// noteCodexOverload holds who's model after the ChatGPT backend said it
// is overloaded (vendorOverloaded) and the turn's retries were spent, on
// the accounts loop's ladder for it (restOverload): overloadRest() the
// first time, doubling each time after its rest, a Retry-After honoured
// (the one its body carries too, withCarriedWait, #9332)
// up to overloadRestMost. Overloaded again while it still rests keeps
// the step. Before, Codex's one account was asked again every turn, up
// to 1+lastRetries times each, for as long as the overload lasted
// (#9333). After the first rest a real Codex's turn asks it once a rest
// (codexOverloadGoing).
func noteCodexOverload(who, model string, status int, header http.Header, body []byte) {
	key := codexOverKey(who, model)
	if key == "" {
		return
	}
	now := time.Now()
	codexHolds.Lock()
	defer codexHolds.Unlock()
	if codexHolds.m == nil {
		codexHolds.m = map[string]codexHold{}
	}
	if codexHolds.over == nil {
		codexHolds.over = map[string]slowRun{}
	}
	h, resting := codexHolds.m[key]
	resting = resting && now.Before(h.until)
	run := codexHolds.over[key]
	overloadStep(&run, resting, now)
	codexHolds.over[key] = run
	until := onWall(now.Add(overloadRestFor(run, withCarriedWait(header, body), now)))
	if resting && h.until.After(until) {
		return // a longer hold stands
	}
	codexHolds.m[key] = codexHold{until: until, status: status, why: "overloaded", body: append([]byte(nil), body...)}
}

// codexOverloadGoing says who's model was overloaded when last asked, its
// spell not ended by an answer (codexOverloadAnswered) or by
// overloadForget: at the next 529 a real Codex, which asks again for one
// by itself, is told at once rather than the account asked again.
func codexOverloadGoing(who, model string, now time.Time) bool {
	key := codexOverKey(who, model)
	if key == "" {
		return false
	}
	codexHolds.Lock()
	defer codexHolds.Unlock()
	run, ok := codexHolds.over[key]
	return ok && run.n > 0 && now.Sub(run.at) < overloadForget
}

// codexOverloadAnswered ends who's model's overload run: it answered.
func codexOverloadAnswered(who, model string) {
	key := codexOverKey(who, model)
	if key == "" {
		return
	}
	codexHolds.Lock()
	defer codexHolds.Unlock()
	delete(codexHolds.over, key)
	delete(codexHolds.m, key)
}

// codexHeld is who's hold, while it lasts.
func codexHeld(who string, now time.Time) (codexHold, bool) {
	if who == "" {
		return codexHold{}, false
	}
	codexHolds.Lock()
	defer codexHolds.Unlock()
	h, ok := codexHolds.m[who]
	if ok && !now.Before(h.until) {
		delete(codexHolds.m, who)
		ok = false
	}
	return h, ok
}

// liftCodexHold ends user's hold out of its allowance or credits: a reset
// spent for it, or its window started again (restarted). A rate limit's
// stands: a new window says nothing of it.
func liftCodexHold(user string) {
	liftCodexHoldTill(user, func(time.Time) bool { return true })
}

// liftCodexHoldTill is liftCodexHold for a hold whose end till picks.
func liftCodexHoldTill(user string, till func(until time.Time) bool) {
	codexHolds.Lock()
	defer codexHolds.Unlock()
	who := strings.ToLower(user)
	if h, ok := codexHolds.m[who]; ok && h.why != failRate && till(h.until) {
		delete(codexHolds.m, who)
	}
}

// writeCodexHeld answers a turn on a held account as ChatGPT did, with
// when it is back as Retry-After, and says so in the request log. A
// model held for an overload is answered as the accounts loop answers
// one resting so (overloadHeld).
func (s *Server) writeCodexHeld(w http.ResponseWriter, r *http.Request, h codexHold, base string, on *provider.Provider, model string, start time.Time) {
	wait := time.Until(h.until)
	w.Header().Set("Retry-After", strconv.Itoa(int((wait+time.Second-1)/time.Second)))
	what := "rate limited"
	switch h.why {
	case "overloaded":
		what = "overloaded"
	case failQuota, failCredit:
		what = "out of its allowance"
	}
	said := provider.APIError(h.body, http.StatusText(h.status)) + " (" + what + ": not asked again before " + heldClock(h.until, time.Now()) + ")"
	if h.why == "overloaded" {
		writeError(w, provider.Responses, h.status, said)
	} else {
		for k, vs := range h.codex {
			w.Header()[k] = vs
		}
		w.Header().Set("Content-Type", cmp.Or(h.ctype, "application/json"))
		notAPage(w.Header())
		w.WriteHeader(h.status)
		w.Write(h.body)
	}
	s.record(Call{Time: start, From: provider.Responses, To: provider.Responses, Model: model,
		Provider: "openai", Agent: callerOf(r).agent, Kind: callKind(r.Header), Status: h.status,
		Millis: time.Since(start).Milliseconds(), Error: codexWho(base, on) + ": " + said, headers: headerLogOf(r.Context())})
}
