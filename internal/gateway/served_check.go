package gateway

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// Which model a ChatGPT account served (蛋仔 on Discord, with many
// ChatGPT accounts: is one of them given a lesser model?).
//
// What the ChatGPT backend says of it is the model it ran the turn on,
// in an `openai-model` header (or `x-openai-model`): on the HTTP reply,
// on a socket's handshake, and in a stream event's `headers` or its
// response's `headers`. Codex reads it there and, when it names another
// model than the one asked for, tells the user the turn was moved to
// another model (an account flagged for one kind of use is moved to an
// older model). The reply's `model` field names the model asked for
// either way, so a record that kept only that said nothing was moved.
// Each record now keeps the header's model as Served when it names
// another, and the ledger's swap mark, the request log and the account
// rows below read it as they read any other.
//
// What no field says is a lesser model answering under the asked-for
// name with the header naming the asked-for model too. What magpie can
// see differ then is how the reply was written, its speed and how much it
// reasoned, and in a check the top_p it says it ran at (served_top_p.go),
// each set beside the user's other accounts on the same model. Those are
// shown as numbers and a hint ("unlike your other accounts"), never as a
// verdict, and they say nothing when every account is served the same
// lesser model.

// servedModelHeaders are the headers the ChatGPT backend names the model
// that ran a turn in, as Codex reads them.
var servedModelHeaders = [...]string{"Openai-Model", "X-Openai-Model"}

// servedHeader is the model h names as the one that ran the turn, "" for
// none.
func servedHeader(h http.Header) string {
	for _, k := range servedModelHeaders {
		if v := strings.TrimSpace(h.Get(k)); v != "" {
			return v
		}
	}
	return ""
}

// servedInEvent is the model a Responses stream event names in its
// response's headers or, past that, its own, as Codex reads them
// (response_model: the response's win); "" for none.
func servedInEvent(b []byte) string {
	for _, path := range [...]string{"response.headers", "headers"} {
		var m string
		gjson.GetBytes(b, path).ForEach(func(k, v gjson.Result) bool {
			if strings.EqualFold(k.String(), "openai-model") || strings.EqualFold(k.String(), "x-openai-model") {
				m = strings.TrimSpace(v.String())
			}
			return m == ""
		})
		if m != "" {
			return m
		}
	}
	return ""
}

// chatGPTServed is the model the ChatGPT backend said it ran the call
// ctx is for on: the header of the last try answered, when that try went
// to the ChatGPT backend; "" otherwise.
func chatGPTServed(ctx context.Context) string {
	l := headerLogOf(ctx)
	if l == nil {
		return ""
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := len(l.tries) - 1; i >= 0; i-- {
		t := l.tries[i]
		if t.status < 200 || t.status >= 300 || t.url == nil {
			continue
		}
		if !atChatGPT(t.url) {
			return "" // answered elsewhere
		}
		return servedHeader(t.got)
	}
	return ""
}

// atChatGPT is whether u is the ChatGPT backend's (provider.CodexBase).
func atChatGPT(u *url.URL) bool {
	base, err := url.Parse(provider.CodexBase)
	if err != nil || base.Host == "" || u == nil {
		return false
	}
	return strings.EqualFold(u.Host, base.Host) && strings.HasPrefix(u.Path, base.Path)
}

// What Codex is told of the model that ran its turn. Codex compares the
// backend's header with the model it asked for, and when they differ
// tells its user the turn was moved to the header's model (its account
// flagged, "routed to … as a fallback"). Two things stood between that
// and what the backend said:
//
//   - A turn magpie served on one of its ChatGPT accounts passed on only
//     the reply's request ids, so a turn the backend moved to an older
//     model reached Codex as if it ran as asked. The user saw a lesser
//     model's answer under the model they picked, and nothing said why
//     (ZiziBuilding and haoshen dong: "the same account through magpie is
//     dumber"); on Codex's own sign-in the same turn was told.
//   - A turn magpie itself put on another model (a subagent on its lead's
//     model, a resumed one on the model it was spawned with) went on with
//     the backend's header naming the model magpie sent, and Codex,
//     comparing it with the one it asked for, told its user the account
//     was flagged when nothing was.
//
// So Codex is told the backend's model when it names another model than
// the one magpie sent, and never of the model magpie sent when that isn't
// the one Codex asked for: what magpie moved is magpie's, shown in its
// own trace. A header naming the very model Codex asked for goes as it
// came (codex-rs logs a match, no more).

// backendMovedTo is the model the ChatGPT backend's reply got says ran a
// turn magpie sent on model sent, when that is another model; "" when it
// names none or the one sent.
func backendMovedTo(sent string, got http.Header) string {
	if m := servedHeader(got); m != "" && usage.Swapped(sent, m) {
		return m
	}
	return ""
}

type codexAskedKey struct{}

// withCodexAsked is r noting model as the one Codex asked for, before
// magpie put the turn on any other.
func withCodexAsked(r *http.Request, model string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), codexAskedKey{}, model))
}

// codexAskedOf is the model Codex asked for, "" when not noted.
func codexAskedOf(ctx context.Context) string {
	m, _ := ctx.Value(codexAskedKey{}).(string)
	return m
}

// servedOnlyMoved takes the served-model headers off h, a reply going to
// Codex for a turn it asked on model asked and magpie sent on model sent,
// when they name the model sent and that isn't the one asked for: Codex
// would read magpie's move as the backend's.
func servedOnlyMoved(h http.Header, asked, sent string) {
	m := servedHeader(h)
	if m == "" || backendMovedTo(sent, h) != "" {
		return
	}
	if asked == "" {
		asked = sent
	}
	if strings.EqualFold(m, asked) {
		return
	}
	for _, k := range servedModelHeaders {
		h.Del(k)
	}
}

// servedFromHeader sets rec's Served to the model the ChatGPT backend's
// header named, when that is another model than the one asked for and
// the record doesn't name another already (the reply's own word on a
// swap is never hidden).
func servedFromHeader(ctx context.Context, rec *usage.Record) {
	if rec.Model == "" || rec.Served != "" && usage.Swapped(rec.Model, rec.Served) {
		return
	}
	if m := chatGPTServed(ctx); m != "" && usage.Swapped(rec.Model, m) {
		rec.Served = m
	}
}

// What the account rows say, read from the calls already made: no call
// is made for it.
const (
	// servedWithin is how far back the calls are read
	servedWithin = 7 * 24 * time.Hour
	// servedLatest is how many of an account's latest answered calls to
	// a model a reroute is judged on, and servedMovedLeast how many of
	// them have to have been moved, half of them at least
	servedLatest     = 20
	servedMovedLeast = 2
	// servedSpeedLeast is how many calls with a speed each side needs
	// before an account's speed is set beside the others', and
	// servedSpeedApart how far apart the two have to be to be told
	servedSpeedLeast = 10
	servedSpeedApart = 1.5
	// servedTokensLeast is how many tokens a call has to have written
	// for its speed to count: a short reply's is mostly noise
	servedTokensLeast = 20
	servedStatsFresh  = 2 * time.Minute
)

// ServedAccount is what an account's recent calls to one model say.
// Moved: how many of its latest (Latest) were answered by another model,
// which Served names (the one most often). TPS is the median speed its
// replies were written at, Others the median of the provider's other
// accounts on the same model and tier, each counted over SpeedN and
// OthersN calls. Reasoning is the median reasoning tokens a call took.
// Verdict: "moved" when the backend said so on most of its latest
// calls, "slower" or "faster" when its speed is that far from the
// others', "" for neither.
type ServedAccount struct {
	Account   string  `json:"account"`
	Model     string  `json:"model"`
	N         int     `json:"n"`
	Latest    int     `json:"latest"`
	Moved     int     `json:"moved"`
	Served    string  `json:"served,omitempty"`
	TPS       float64 `json:"tps,omitempty"`
	SpeedN    int     `json:"speed_n,omitempty"`
	Others    float64 `json:"others_tps,omitempty"`
	OthersN   int     `json:"others_n,omitempty"`
	Tier      string  `json:"tier,omitempty"`
	Reasoning int     `json:"reasoning,omitempty"`
	Verdict   string  `json:"verdict,omitempty"`
}

// ServedStatsResult is ServedAccount for each account and model of a
// provider, and the models its accounts were asked for most, most first.
type ServedStatsResult struct {
	Provider string          `json:"provider"`
	Accounts []ServedAccount `json:"accounts"`
	Models   []string        `json:"models"`
}

var servedStatsMemo struct {
	sync.Mutex
	at  map[string]time.Time
	out map[string]ServedStatsResult
}

// ServedStats reads the provider's calls of the last week, at most once
// in servedStatsFresh.
func ServedStats(providerID string) ServedStatsResult {
	servedStatsMemo.Lock()
	if at, ok := servedStatsMemo.at[providerID]; ok && time.Since(at) < servedStatsFresh {
		out := servedStatsMemo.out[providerID]
		servedStatsMemo.Unlock()
		return out
	}
	servedStatsMemo.Unlock()
	var recs []usage.Record
	// magpie's own calls only: a reported call's account is a label its
	// app wrote, never a call magpie saw the account serve
	usage.Visit(time.Now().Add(-servedWithin), func(r usage.Record) {
		if r.Provider == providerID && r.ProviderAccount != "" && r.Model != "" && !r.IsReported() && !r.Failed() && r.Status < 400 {
			recs = append(recs, r)
		}
	})
	out := servedStatsOf(providerID, recs)
	servedStatsMemo.Lock()
	if servedStatsMemo.at == nil {
		servedStatsMemo.at, servedStatsMemo.out = map[string]time.Time{}, map[string]ServedStatsResult{}
	}
	servedStatsMemo.at[providerID], servedStatsMemo.out[providerID] = time.Now(), out
	servedStatsMemo.Unlock()
	return out
}

// decodeSpeed is the speed r's reply was written at, tokens a second, and
// false for one too short to tell.
func decodeSpeed(r usage.Record) (float64, bool) {
	n, w := r.Decode()
	if n < servedTokensLeast || w <= 0 {
		return 0, false
	}
	return float64(n) / (float64(w) / 1000), true
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := slices.Clone(xs)
	slices.Sort(s)
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

// servedStatsOf is ServedStats over recs, the provider's answered calls
// in the order they were made.
func servedStatsOf(providerID string, recs []usage.Record) ServedStatsResult {
	out := ServedStatsResult{Provider: providerID, Accounts: []ServedAccount{}, Models: []string{}}
	type key struct{ account, model string }
	type speedKey struct{ account, model, tier string }
	byAcct := map[key][]usage.Record{}
	var order []key
	speeds := map[speedKey][]float64{}
	models := map[string]int{}
	for _, r := range recs {
		k := key{strings.ToLower(r.ProviderAccount), r.Model}
		if _, ok := byAcct[k]; !ok {
			order = append(order, k)
		}
		byAcct[k] = append(byAcct[k], r)
		models[r.Model]++
		if v, ok := decodeSpeed(r); ok {
			sk := speedKey{k.account, r.Model, cmp.Or(r.TierServed, r.TierSent)}
			speeds[sk] = append(speeds[sk], v)
		}
	}
	for _, k := range order {
		rs := byAcct[k]
		a := ServedAccount{Account: rs[len(rs)-1].ProviderAccount, Model: k.model, N: len(rs)}
		latest := rs[max(0, len(rs)-servedLatest):]
		a.Latest = len(latest)
		other := map[string]int{}
		var reasoning []float64
		for _, r := range latest {
			if r.Served != "" && relayAnother(providerID, r.Model, r.Served) {
				a.Moved++
				other[r.Served]++
			}
			if r.Reasoning > 0 {
				reasoning = append(reasoning, float64(r.Reasoning))
			}
		}
		for m, n := range other {
			if a.Served == "" || n > other[a.Served] || n == other[a.Served] && m < a.Served {
				a.Served = m
			}
		}
		a.Reasoning = int(median(reasoning))
		// the tier the account was asked at most, set beside the other
		// accounts' calls at that tier
		var tier string
		for sk, v := range speeds {
			if sk.account == k.account && sk.model == k.model {
				if n, m := len(v), len(speeds[speedKey{k.account, k.model, tier}]); n > m || n == m && sk.tier < tier {
					tier = sk.tier
				}
			}
		}
		mine := speeds[speedKey{k.account, k.model, tier}]
		var others []float64
		for sk, v := range speeds {
			if sk.account != k.account && sk.model == k.model && sk.tier == tier {
				others = append(others, v...)
			}
		}
		a.Tier, a.SpeedN, a.OthersN = tier, len(mine), len(others)
		a.TPS, a.Others = median(mine), median(others)
		switch {
		case a.Moved >= servedMovedLeast && 2*a.Moved >= a.Latest:
			a.Verdict = "moved"
		case a.SpeedN < servedSpeedLeast || a.OthersN < servedSpeedLeast || a.TPS <= 0 || a.Others <= 0:
		case a.TPS >= a.Others*servedSpeedApart:
			a.Verdict = "faster"
		case a.TPS*servedSpeedApart <= a.Others:
			a.Verdict = "slower"
		}
		out.Accounts = append(out.Accounts, a)
	}
	for m := range models {
		out.Models = append(out.Models, m)
	}
	slices.SortFunc(out.Models, func(a, b string) int {
		return cmp.Or(models[b]-models[a], strings.Compare(a, b))
	})
	if len(out.Models) > 8 {
		out.Models = out.Models[:8]
	}
	return out
}

// ServedProbe is what one account's check call found: the model the
// backend said answered it when that is another (Served, Moved), how
// much it reasoned and wrote, how fast, and whether that speed is unlike
// the other accounts' in the same check (Unlike: "slower", "faster").
// A reply that isn't the count asked for is a failed check (Wrong): a
// right answer, however slow, is not. Slow is told as the time it took
// and beside the others' speed, never as another model, which only the
// backend's word says (Moved). TopP is the top_p a ChatGPT account's reply
// named, and OthersTopP the others' when that is another (tellTopP).
// Named is given for a ChatGPT account asked alone only: the model the backend
// said it ran the call on, the one asked for or another, "" when it said
// none, and Moved rests on it alone.
type ServedProbe struct {
	Account   string  `json:"account"`
	ID        string  `json:"id"`
	OK        bool    `json:"ok"`
	Error     string  `json:"error,omitempty"`
	Wrong     bool    `json:"wrong,omitempty"`
	Served    string  `json:"served,omitempty"`
	Moved     bool    `json:"moved,omitempty"`
	Named     string  `json:"named,omitempty"`
	Reasoning int     `json:"reasoning,omitempty"`
	Output    int     `json:"output,omitempty"`
	TPS       float64 `json:"tps,omitempty"`
	TTFT      int64   `json:"ttft_ms,omitempty"`
	Millis    int64   `json:"ms"`
	Unlike    string  `json:"unlike,omitempty"`

	TopP       float64 `json:"top_p,omitempty"`
	OthersTopP float64 `json:"others_top_p,omitempty"`

	tier, effort string // what its call went at
}

// ServedCheckResult is a check of one model on the accounts asked of one
// provider. Lone is one ChatGPT account asked alone, which is told by the
// backend's word alone (ServedProbe.Named).
type ServedCheckResult struct {
	Provider string        `json:"provider"`
	Model    string        `json:"model"`
	Effort   string        `json:"effort,omitempty"`
	Lone     bool          `json:"lone,omitempty"`
	Accounts []ServedProbe `json:"accounts"`
}

// servedUnlikeLeast is how many accounts a check needs answered before
// one's speed is set beside the others'.
const servedUnlikeLeast = 3

// CheckServed asks model once on each subscription account of
// providerID that is on, pinned to it, three at a time, with the relay
// check's count call: a short reply with a known answer and enough tokens
// for a speed. accounts, when not nil, are the only ones asked, and
// effort, when not "", is the level each is asked at: a vendor may answer
// one level as another model and not the next (噜噜噜~ on Discord). It
// costs what the calls cost, so it is made only when the user asks for it. Moved rests only on what the backend said served the
// call; the speeds are set side by side, and one far from the others'
// median is told as unlike them, as a top_p other than the others' is, a
// hint and no more.
func (s *Server) CheckServed(ctx context.Context, providerID, model, effort string, accounts []string) ServedCheckResult {
	out := ServedCheckResult{Provider: providerID, Model: model, Effort: effort, Accounts: []ServedProbe{}}
	p, err := provider.Find(providerID)
	if err != nil {
		return out
	}
	var nums []string
	for i := 1; i <= relayCountTo; i++ {
		nums = append(nums, strconv.Itoa(i))
	}
	count := "Write the whole numbers from 1 to " + strconv.Itoa(relayCountTo) + " in order, separated by single spaces, and nothing else."
	// one turned off takes no request, a pinned one included
	off := map[string]bool{}
	for _, k := range p.TestPicks() {
		off[strings.ToLower(k.ID)] = k.Off
	}
	for _, a := range p.AccountIDs() {
		left := accounts != nil && !slices.ContainsFunc(accounts, func(u string) bool { return strings.EqualFold(u, a.User) })
		if !a.Key && !left && !off[strings.ToLower(a.User)] {
			out.Accounts = append(out.Accounts, ServedProbe{Account: a.User, ID: a.ID})
		}
	}
	// a ChatGPT account asked alone has no other to be set beside: it is
	// told by the backend's word alone
	out.Lone = p.Account != nil && p.Account.Agent == "codex" && len(out.Accounts) == 1
	ref := providerID + "/" + model
	var wg sync.WaitGroup
	slots := make(chan struct{}, 3)
	for i := range out.Accounts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			pr := &out.Accounts[i]
			defer func() {
				if panicked("a check of what is served", recover()) {
					pr.OK, pr.Error = false, errBroke.Error()
				}
			}()
			hear := &topPHearing{}
			part, rec := s.relayCallRec(ctx, ref, count, effort, false, providerID+"/"+pr.ID, hear)
			pr.Millis, pr.OK, pr.Error = part.Millis, part.OK, part.Error
			if part.OK && strings.Join(strings.Fields(part.Got), " ") != strings.Join(nums, " ") {
				// answered wrong: the check failed, whatever model answered
				pr.OK, pr.Wrong, pr.Error = false, true, "the reply was not the count asked for"
			}
			if rec == nil {
				return
			}
			if !strings.EqualFold(rec.ProviderAccount, pr.Account) {
				pr.OK, pr.Error = false, "another account answered"
				return
			}
			served, said := rec.Served, hear.named()
			switch {
			case out.Lone:
				pr.Named, served = said, said
			case served == "" || !relayAnother(providerID, model, served):
				// the call is translated, and its record has no word a
				// stream event's headers carry
				served = said
			}
			if served != "" && relayAnother(providerID, model, served) {
				pr.Served, pr.Moved = served, true
			} else {
				pr.TopP, pr.tier, pr.effort = hear.topP(), cmp.Or(rec.TierServed, rec.TierSent), rec.Effort
			}
			pr.Reasoning, pr.Output, pr.TTFT = rec.Reasoning, rec.Output, rec.TTFT
			if v, ok := decodeSpeed(*rec); ok {
				pr.TPS = v
			}
		}()
	}
	wg.Wait()
	unlikeOthers(out.Accounts)
	tellTopP(out.Accounts)
	return out
}

// unlikeOthers marks each probe whose speed is servedSpeedApart from the
// median of the others', once servedUnlikeLeast have one.
func unlikeOthers(ps []ServedProbe) {
	for i := range ps {
		pr := &ps[i]
		if pr.TPS <= 0 {
			continue
		}
		var others []float64
		for j, o := range ps {
			if j != i && o.TPS > 0 {
				others = append(others, o.TPS)
			}
		}
		if len(others)+1 < servedUnlikeLeast {
			continue
		}
		switch m := median(others); {
		case pr.TPS >= m*servedSpeedApart:
			pr.Unlike = "faster"
		case pr.TPS*servedSpeedApart <= m:
			pr.Unlike = "slower"
		}
	}
}
