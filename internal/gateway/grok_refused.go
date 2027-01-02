package gateway

// What xAI's 403 permission-denied does here. xAI gives that one code for
// what a conversation says ("I'm sorry, I can't help with that request.",
// "Content violates usage guidelines.") and for an account it turns away,
// and only the sentence tells them apart. Read as any failure's 403, two
// accounts refusing one request alike took back each other's rest
// (forbiddenAlike), and one account's rest was lifted by whatever other
// conversation it went on answering, so a refused conversation's every
// turn was sent to xAI again, seconds apart, handed on to another provider
// each time (IAn2018cs on X; the account was suspended).
//
// Now a refusal is kept with the conversation, apart from the account's
// rest: the conversation isn't sent to xAI again for a while, longer each
// time it is refused again, and its requests go to the others or, with
// none left, are answered here. A sentence magpie doesn't know could be
// about either, so the conversation is held from the account that said it
// and one more is asked: refused alike there, it is the conversation, and
// answered there, it was the account, which rests. An account refused
// three times in a row, whatever was asked, rests too. What xAI says of
// the account itself (suspended, or turned away from its chat API) is
// provider.SuspendedBy and XAIDenied, restricted accounts here
// (restrictedRefused).

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

const (
	// xaiConvHold is how long a refused conversation isn't sent to who
	// refused it, twice as long each time it is refused again after, up to
	// xaiHoldMost.
	xaiConvHold = 30 * time.Minute
	// xaiRowRest is how long an account rests after xaiRowRefusals in a
	// row, twice as long each time it is refused again after, up to
	// xaiHoldMost.
	xaiRowRest     = 15 * time.Minute
	xaiRowRefusals = 3
	xaiHoldMost    = 6 * time.Hour
	// xaiForget is how far apart refusals still count as in a row, and how
	// long after a hold or a rest ends the next refusal still climbs it.
	xaiForget = 6 * time.Hour
)

// byTurnedAway is the By of an account's rest after xAI's refusals in a row,
// or its chat endpoint's "denied": it isn't asked while it lasts.
const byTurnedAway = "turned-away"

// convRefused begins the note of a refusal that may be about the
// conversation or the account, where refusedNote's "safety filter: " says
// which: the vendor's sentence is one magpie doesn't know.
const convRefused = "refused this conversation: "

// xaiConvLine is the line a magpie ends its error with when xAI refused a
// conversation there (refusedError, xaiHeldError): "magpie: xAI refused
// this conversation (permission-denied) via Grok", its code prefixed
// "safety filter: " when xAI's sentence said it was about the content.
var xaiConvLine = lazyre.New(`(?:^|\n)magpie: xAI refused this conversation \((safety filter: )?([^)\s]+)\) via `)

// xaiContent is what xAI says of a request whose content it refuses: Grok
// Build's and the API's sentences, as their users' reports have them.
var xaiContent = lazyre.New(`(?i)\bI(?:'|\x{2019})m sorry,? (?:but )?I can(?:'|\x{2019}|no)t help with that\b|content violates usage guidelines`)

// xaiNoPermission is the code xAI gives a refusal of either kind.
var xaiNoPermission = lazyre.New(`(?i)\bpermission-denied\b`)

// xaiElse are the refusals under that code that say they are something
// else: another code in their [WKE=…], a team blocked, a sign-in token
// gone stale, or no resources or subscription left. They rest the account
// as they did.
var xaiElse = lazyre.New(`(?i)-blocked:|access token could not be validated|run out of available resources|active Grok subscription`)

// xaiWKE is the code xAI's sentences name themselves: "[WKE=…]".
var xaiWKE = lazyre.New(`(?i)\bWKE=([\w:-]+)`)

// saysElse reports whether xAI's words w say the refusal is something else
// than permission-denied (xaiElse).
func saysElse(w []byte) bool {
	if m := xaiWKE.FindSubmatch(w); m != nil && !bytes.HasPrefix(bytes.ToLower(m[1]), []byte("permission-denied")) {
		return true
	}
	return xaiElse.Match(w)
}

// xaiSaid is what xAI said in refusing a request, zero for none.
type xaiSaid struct {
	content bool   // its sentence says it is about the content
	code    string // "permission-denied", most often
	words   string // its sentence, "" for none
}

func (x xaiSaid) refused() bool { return x.code != "" }

// alike says two accounts were refused with the same code and sentence,
// whatever ids it names.
func (x xaiSaid) alike(y xaiSaid) bool {
	same := func(s string) string {
		return strings.ToLower(strings.Join(strings.Fields(idRun.ReplaceAllString(s, "#")), " "))
	}
	return x.code == y.code && same(x.words) == same(y.words)
}

// why is the refusal's reason, as a refusal's note begins.
func (x xaiSaid) why() string {
	if x.content {
		return refusedNote(x.code)
	}
	return convRefused + x.code
}

// note is the refusal as a try's held failure keeps it.
func (x xaiSaid) note() string {
	if x.words == "" {
		return x.why()
	}
	return x.why() + " — " + x.words
}

// xaiRefusal says an error p answered is xAI refusing what was asked, and
// what it said: one of its sentences about content, from a Grok account or
// a key on api.x.ai, or permission-denied with any sentence that doesn't
// say it is something else, from a Grok account (a key's permission-denied
// is most often what the key may do). Zero for any other reply, and any
// other vendor's.
func xaiRefusal(p provider.Provider, status int, body []byte) xaiSaid {
	if status < 400 || !p.XAI() {
		return xaiSaid{}
	}
	w := wordsOf(body)
	content := xaiContent.Match(w)
	if !content && (p.Account == nil || !xaiNoPermission.Match(w) || saysElse(w) ||
		modelRefused(status, body) || failureOf(&candidate{p: p}, status, body) != failOther) {
		return xaiSaid{}
	}
	said := xaiSaid{content: content, code: "permission-denied"}
	if content && !xaiNoPermission.Match(w) {
		// a code of its own, a sentence at times
		said.code = "content"
		if code := vendorCode(body); code != "" && !strings.ContainsAny(code, " )") {
			said.code = code
		}
	}
	// a Responses error event is read as its code, then its message
	// (streamEvent's errOf)
	said.words = clipRunes(strings.TrimSpace(strings.TrimPrefix(provider.VendorWords(body), said.code)), 1000)
	return said
}

// settleXAI reads a try that failed with xAI refusing what was asked
// (xaiRefusal), by its error status or by its stream's error event before
// any of it went to the agent: it goes to the next as a safety filter's
// refusal does, whatever the agent's own API keeps of xAI's code.
func (h *holdWriter) settleXAI() {
	if h.passing || h.code() < 400 {
		return
	}
	if !h.xai.refused() {
		h.xai = xaiRefusal(h.p, h.code(), h.errBody())
	}
	if h.xai.refused() && !h.refused {
		h.failure, h.failMsg, h.refused = refusedStatus, h.xai.note(), true
	}
}

// streamRefusal reads p's own error event in a stream, its code and its
// words, as the 403 it is: xAI refusing what was asked, or, in told, the
// words with magpie's hint after them when p turns the account away
// (provider.TurnedAwayHint). An event's code goes no further than here (the
// error it is told or booked as keeps the words), so the hint is what
// reads as the account's from here on. told is msg for any other.
func streamRefusal(p provider.Provider, code, msg string) (said xaiSaid, told string) {
	body, _ := json.Marshal(map[string]string{"code": code, "error": msg})
	if hint := p.TurnedAwayHint(http.StatusForbidden, body); hint != "" {
		return xaiSaid{}, msg + " — " + hint
	}
	return xaiRefusal(p, http.StatusForbidden, body), msg
}

// noteStreamRefusal is streamRefusal for the reply w is written through,
// which keeps what xAI refused (holdWriter.xai). It gives the words to tell
// on, and whether asking again changes nothing.
func noteStreamRefusal(w http.ResponseWriter, p provider.Provider, code, msg string) (told string, final bool) {
	said, told := streamRefusal(p, code, msg)
	if h := holdOf(w); h != nil && said.refused() {
		h.xai = said
	}
	return told, said.refused() || told != msg
}

// refusalFail is the failure a refused try is kept as: the safety filter's,
// the provider's own plugin holding the conversation back, or a failure no
// one knows the why of.
func refusalFail(note string) string {
	if strings.HasPrefix(note, convRefused) {
		return failOther
	}
	if strings.HasPrefix(note, heldNote) {
		return failHeld
	}
	return failRefused
}

// xaiMark is a conversation held from an account that refused it, or from
// all of xAI.
type xaiMark struct {
	at    time.Time // when it was refused last
	until time.Time
	n     int // refused so many times, each after the hold before
	said  xaiSaid
}

func (m xaiMark) standing(now time.Time) bool { return now.Before(m.until) }

// again is m refused once more at now: a hold that still stands stays as
// it is, for requests under way together to count once.
func (m xaiMark) again(said xaiSaid, now time.Time) xaiMark {
	if m.standing(now) {
		return m
	}
	if m.n > 0 && now.Sub(m.until) > xaiForget {
		m.n = 0
	}
	m.n++
	m.at, m.said, m.until = now, said, now.Add(xaiLadder(xaiConvHold, m.n))
	return m
}

// xaiLadder is first, twice as long for each of the n after the first, up
// to xaiHoldMost.
func xaiLadder(first time.Duration, n int) time.Duration {
	return min(first<<min(max(n-1, 0), 10), xaiHoldMost)
}

// xaiAccount is an account that refused a conversation: its mark there,
// and what its rest needs when another account answers it.
type xaiAccount struct {
	xaiMark
	model       string
	status      int
	name        string // its provider's, for the error given again
	agent, user string
}

// xaiConv is a conversation xAI refused: who did, by their rest key, and
// the hold from every one of xAI's.
type xaiConv struct {
	all xaiMark
	by  map[string]xaiAccount
}

// over says none of the conversation's holds counts any more.
func (v *xaiConv) over(now time.Time) bool {
	if now.Sub(v.all.until) <= xaiForget {
		return false
	}
	for _, a := range v.by {
		if now.Sub(a.until) <= xaiForget {
			return false
		}
	}
	return true
}

// xaiRow is an account's refusals in a row, by the conversations of
// whoever asks.
type xaiRow struct {
	times []time.Time // the ones within xaiForget
	n     int         // in a row, those before too
	rung  int         // rests taken, each after the one before
	until time.Time   // the last rest's end
}

// refused counts a refusal at now and gives the rest it makes, if any, the
// third in a row's or, sure, the first's.
func (r *xaiRow) refused(now time.Time, sure bool) (rest time.Duration, ok bool) {
	if now.Before(r.until) {
		return r.until.Sub(now), true // it was asked before it rested
	}
	kept := r.times[:0]
	for _, t := range r.times {
		if now.Sub(t) <= xaiForget {
			kept = append(kept, t)
		}
	}
	r.times = kept
	if r.rung > 0 && now.Sub(r.until) > xaiForget {
		r.rung = 0
	}
	if len(r.times) == 0 && r.rung == 0 {
		r.n = 0
	}
	r.times = append(r.times, now)
	r.n++
	if !sure && r.rung == 0 && len(r.times) < xaiRowRefusals {
		return 0, false
	}
	return r.climb(now)
}

// climb rests the account at now, longer than its rest before; not one
// that rests already.
func (r *xaiRow) climb(now time.Time) (rest time.Duration, ok bool) {
	if now.Before(r.until) {
		return 0, false
	}
	r.rung++
	d := xaiLadder(xaiRowRest, r.rung)
	r.until = now.Add(d)
	return d, true
}

// xaiRefusals is what xAI refused, in memory: the conversations, by
// refusedKeyOf, and the accounts' refusals in a row, by rest key.
var xaiRefusals = struct {
	sync.Mutex
	convs map[string]*xaiConv
	rows  map[string]*xaiRow
}{convs: map[string]*xaiConv{}, rows: map[string]*xaiRow{}}

// xaiConvKey is the conversation's key (refusedKeyOf) when the request
// names one, "" for one nothing tells from another's.
func xaiConvKey(key string) string {
	if key == "refused|" || strings.HasPrefix(key, "refused||agent:") {
		return ""
	}
	return key
}

// anyXAIRefused says a conversation xAI refused is kept, for a request to
// skip naming its own when none is.
func anyXAIRefused() bool {
	xaiRefusals.Lock()
	defer xaiRefusals.Unlock()
	return len(xaiRefusals.convs) > 0
}

// noteXAIRefused keeps c's refusal of the conversation conv: held from all
// of xAI for a sentence about its content, or one another of its accounts
// gave too, and otherwise from c's account alone. c's account rests when
// it is its third in a row. all says no other xAI account is to be asked.
func noteXAIRefused(conv string, c *candidate, status int, said xaiSaid, now time.Time) (rest Rest, rested, all bool) {
	key := c.restKey()
	xaiRefusals.Lock()
	row := xaiRefusals.rows[key]
	if row == nil {
		row = &xaiRow{}
		xaiRefusals.rows[key] = row
	}
	d, rested := row.refused(now, false)
	n := row.n
	a := xaiAccount{model: c.model, status: status, name: c.p.Name, xaiMark: xaiMark{said: said}}
	if acct := c.p.Account; acct != nil {
		a.agent, a.user = acct.UsageAgent(), acct.User
	}
	all = said.content
	if conv != "" {
		all = markXAIConv(conv, key, a, now)
	}
	xaiRefusals.Unlock()
	if rested {
		rest = restTurnedAway(key, a, d, n, now)
	}
	return rest, rested, all
}

// markXAIConv is noteXAIRefused's mark on the conversation, with
// xaiRefusals held.
func markXAIConv(conv, key string, a xaiAccount, now time.Time) (all bool) {
	said := a.said
	v := xaiRefusals.convs[conv]
	if v == nil || v.over(now) {
		if len(xaiRefusals.convs) >= 4096 {
			for k, o := range xaiRefusals.convs {
				if o.over(now) {
					delete(xaiRefusals.convs, k)
				}
			}
			if len(xaiRefusals.convs) >= 4096 {
				clear(xaiRefusals.convs)
			}
		}
		v = &xaiConv{by: map[string]xaiAccount{}}
		xaiRefusals.convs[conv] = v
	}
	all = said.content || v.all.n > 0 && now.Sub(v.all.until) <= xaiForget
	n := 0
	for k, o := range v.by {
		if k != key && now.Sub(o.until) <= xaiForget && o.said.alike(said) {
			all, n = true, max(n, o.n-1)
		}
	}
	a.xaiMark = v.by[key].again(said, now)
	v.by[key] = a
	if all {
		if v.all.n == 0 {
			// as long as the longest its accounts held it for
			v.all.n, v.all.until = max(n, a.n-1), now
		}
		v.all = v.all.again(said, now)
	}
	return all
}

// xaiHeld is the hold c's conversation is under, when c is one of xAI's
// and it stands: from all of xAI, or from c's account.
func xaiHeld(conv string, c *candidate, now time.Time) (m xaiMark, all, ok bool) {
	if conv == "" || !c.p.XAI() {
		return m, false, false
	}
	xaiRefusals.Lock()
	defer xaiRefusals.Unlock()
	v := xaiRefusals.convs[conv]
	if v == nil {
		return m, false, false
	}
	if v.all.standing(now) {
		return v.all, true, true
	}
	a, ok := v.by[c.restKey()]
	return a.xaiMark, false, ok && a.standing(now)
}

// xaiHold is a candidate its conversation is held from, and the hold.
type xaiHold struct {
	xaiMark
	c   candidate
	all bool // from all of xAI
}

// refusedByXAI says a hold of the conversation conv's stands.
func refusedByXAI(conv string, now time.Time) bool {
	xaiRefusals.Lock()
	defer xaiRefusals.Unlock()
	v := xaiRefusals.convs[conv]
	if v == nil {
		return false
	}
	if v.all.standing(now) {
		return true
	}
	for _, a := range v.by {
		if a.standing(now) {
			return true
		}
	}
	return false
}

// notHeldByXAI is cs without those the conversation is held from.
func notHeldByXAI(cs []candidate, conv string, now time.Time) []candidate {
	var out []candidate
	for _, c := range cs {
		if _, _, held := xaiHeld(conv, &c, now); !held {
			out = append(out, c)
		}
	}
	return out
}

// otherThanXAI is cs without xAI's accounts and keys.
func otherThanXAI(cs []candidate) []candidate {
	var out []candidate
	for _, c := range cs {
		if !c.p.XAI() {
			out = append(out, c)
		}
	}
	return out
}

// leftOut says c's account isn't asked while its rest lasts: suspended or
// disabled by its vendor until it is checked again, or turned away by xAI.
func leftOut(c *candidate) bool {
	r, ok := restrictedHeld(c)
	return ok && (r.By == byTurnedAway || r.By == "disabled" || r.By == "ineligible")
}

// passXAIHeld leaves out of a request the ones xAI's hold keeps its
// conversation from (xaiHeld), while another is there to ask; pl's left
// has them, each marked Refused. moved reports whether the first changed.
// With none but them, and accounts out until they are checked again
// (leftOut), the list stays, and the last answers the hold.
func passXAIHeld(cs []candidate, pl planned, conv string, now time.Time) (_ []candidate, _ planned, moved bool) {
	if conv == "" {
		return cs, pl, false
	}
	parallel := len(pl.order) == len(cs)
	var keep []candidate
	var order, left []Weighed
	for i, c := range cs {
		_, _, held := xaiHeld(conv, &c, now)
		if !held {
			keep = append(keep, c)
		}
		if !parallel {
			continue
		}
		if w := pl.order[i]; held {
			w.Refused = true
			left = append(left, w)
		} else {
			order = append(order, w)
		}
	}
	if len(keep) == len(cs) || !someOf(keep, func(c *candidate) bool { return !leftOut(c) }) {
		return cs, pl, false
	}
	if parallel {
		pl.order, pl.left = order, append(pl.left[:len(pl.left):len(pl.left)], left...)
	}
	return keep, pl, keep[0].rest != cs[0].rest || keep[0].model != cs[0].model
}

// xaiAnswered is c, one of xAI's, answering the conversation conv in a try
// begun at began: the accounts that refused it before, with the same model
// and a sentence that doesn't say why, were turned away themselves, and
// rest; its holds go. A try already under way when the conversation was
// refused, its title's, say, tells nothing of the refusal.
func xaiAnswered(conv string, c *candidate, began, now time.Time) {
	if conv == "" || !c.p.XAI() {
		return
	}
	type owed struct {
		key  string
		a    xaiAccount
		rest time.Duration
		n    int
	}
	var rests []owed
	xaiRefusals.Lock()
	v := xaiRefusals.convs[conv]
	if v == nil || v.all.at.After(began) {
		xaiRefusals.Unlock()
		return
	}
	for k, a := range v.by {
		if a.at.After(began) || k != c.restKey() && a.model != c.model {
			continue
		}
		delete(v.by, k)
		if k == c.restKey() || a.said.content || !a.standing(now) {
			continue
		}
		row := xaiRefusals.rows[k]
		if row == nil {
			// it answered another conversation since
			row = &xaiRow{n: 1}
			xaiRefusals.rows[k] = row
		}
		if d, ok := row.climb(now); ok {
			rests = append(rests, owed{key: k, a: a, rest: d, n: row.n})
		}
	}
	if len(v.by) == 0 {
		delete(xaiRefusals.convs, conv)
	} else {
		v.all = xaiMark{}
	}
	xaiRefusals.Unlock()
	for _, o := range rests {
		restTurnedAway(o.key, o.a, o.rest, o.n, now)
	}
}

// restTurnedAway rests the account key is for d, after n refusals in a row:
// it isn't asked while it rests, and a rest that ends later stands.
func restTurnedAway(key string, a xaiAccount, d time.Duration, n int, now time.Time) Rest {
	words := cmp.Or(a.said.words, a.said.code)
	r := Rest{Why: failOther, Status: a.status, Until: onWall(now.Add(d)), By: byTurnedAway, Vendor: "xAI", Failures: n, Key: key,
		Error: clipRunes(words, restErrorRunes), said: a.name + ": " + words, agent: a.agent, user: a.user}
	restingUntil.Lock()
	if until, ok := restingUntil.m[key]; ok && until.After(r.Until) {
		kept := restingUntil.note[key]
		kept.Until = until
		restingUntil.Unlock()
		return kept
	}
	ladder := keptRest(restingUntil.note[key])
	restingUntil.m[key], restingUntil.note[key] = r.Until, r
	restingUntil.Unlock()
	if ladder {
		saveRests() // its ended ladder rest is this one's now
	}
	return r
}

// restDenied is how long c rests after xAI denied it its chat endpoint, on
// the ladder of its refusals in a row, from the first, and how many those
// are.
func restDenied(c *candidate, now time.Time) (time.Duration, int) {
	xaiRefusals.Lock()
	defer xaiRefusals.Unlock()
	row := xaiRefusals.rows[c.restKey()]
	if row == nil {
		row = &xaiRow{}
		xaiRefusals.rows[c.restKey()] = row
	}
	d, _ := row.refused(now, true)
	return d, row.n
}

// heldSaid is the error given again for an account turned away (r), with
// why it wasn't asked and when it is again.
func heldSaid(r Rest, now time.Time) string {
	why := ""
	if r.Why == failOther && r.Failures > 1 {
		why = fmt.Sprintf("%s refused this account's last %d requests: ", r.Vendor, r.Failures)
	}
	return fmt.Sprintf("%s (%snot asked again before %s)", r.said, why, heldClock(r.Until, now))
}

// xaiHeldNote says until when a refused conversation isn't sent to xAI, or
// to the account that refused it, and what to do instead.
func xaiHeldNote(m xaiMark, all bool, now time.Time) string {
	who := "this xAI account"
	if all {
		who = "xAI"
	}
	return fmt.Sprintf("This conversation isn't sent to %s again before %s: start a new conversation, use another provider's model, or press Try now in magpie's Providers page", who, heldClock(m.until, now))
}

// xaiHeldError answers a request of a refused conversation in xAI's place,
// c being the last there is to ask: xAI's words, and magpie's line, which
// another magpie reads as a refusal too (xaiConvLine).
func xaiHeldError(c *candidate, m xaiMark, all bool, now time.Time) string {
	line := c.p.Name + ": " + cmp.Or(m.said.words, m.said.code)
	if m.said.words != "" && !strings.Contains(m.said.words, m.said.code) {
		line += " (" + m.said.code + ")"
	}
	why := strings.TrimPrefix(m.said.why(), convRefused)
	return line + magpieSays + fmt.Sprintf("xAI refused this conversation (%s) via %s earlier, so this request wasn't sent. ", why, c.p.Name) + xaiHeldNote(m, all, now)
}

// xaiServed ends the refusals in a row of the account key is for: it
// answered (served).
func xaiServed(key string) {
	xaiRefusals.Lock()
	delete(xaiRefusals.rows, key)
	xaiRefusals.Unlock()
}

// liftXAI forgets what xAI refused on what rests by key, an account's or
// one of its models': the user has it asked again (Unrest), the
// conversations it refused too.
func liftXAI(key string) {
	is := func(account string) bool { return key == account || strings.HasPrefix(key, account+"/") }
	xaiRefusals.Lock()
	defer xaiRefusals.Unlock()
	for k := range xaiRefusals.rows {
		if is(k) {
			delete(xaiRefusals.rows, k)
		}
	}
	for conv, v := range xaiRefusals.convs {
		for k := range v.by {
			if is(k) {
				delete(xaiRefusals.convs, conv)
				break
			}
		}
	}
}

// ConversationHoldsUnder are the accounts and keys whose rest key starts
// with prefix that refused a conversation still held from them (xaiHeld),
// one for each with the hold that ends first, Conversations how many: By
// "conversation", for the GUI's account and key rows. None is a rest: other
// conversations go there as before.
func ConversationHoldsUnder(prefix string) []Rest {
	now, held := time.Now(), map[string]Rest{}
	xaiRefusals.Lock()
	for _, v := range xaiRefusals.convs {
		for k, a := range v.by {
			until := a.until
			if v.all.standing(now) && v.all.until.After(until) {
				until = v.all.until
			}
			if !strings.HasPrefix(k, prefix) || !now.Before(until) {
				continue
			}
			r := held[k]
			if r.Key == "" || until.Before(r.Until) {
				r = Rest{Why: refusalFail(a.said.note()), Status: a.status, By: "conversation", Vendor: "xAI", Key: k, Until: until, Conversations: r.Conversations, Error: cmp.Or(a.said.words, a.said.code)}
			}
			r.Conversations++
			held[k] = r
		}
	}
	xaiRefusals.Unlock()
	return slices.SortedFunc(maps.Values(held), func(a, b Rest) int { return strings.Compare(a.Key, b.Key) })
}

// ConversationHoldOf is the one of the account or key key rests by, if any.
func ConversationHoldOf(key string) (Rest, bool) {
	for _, r := range ConversationHoldsUnder(key) {
		if r.Key == key {
			return r, true
		}
	}
	return Rest{}, false
}
