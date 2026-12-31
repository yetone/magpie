package gateway

// A Skydive session: ChatGPT's desktop model watches a computer's screen
// and uses its mouse and keyboard over WebRTC. It starts with an exchange
// of the two sides' addresses:
//
//	POST <ChatGPT's origin>/realtime/sd
//	{"session": {"type": "skydive", "model": "sd-fast", …},
//	 "transport": {"type": "webrtc", "sdp": "<the client's offer>"}}
//	→ 201 {"session": {"id": …}, "transport": {"type": "webrtc", "sdp": "<the answer>"}}
//
// The picture, the sound and the model's commands then go through the
// gateway too, which is each side's far end (skydive_open.go): it notes
// what is typed and done, and masks what is typed. It can neither mask the
// picture nor count what a session uses, so what asks for one of those is
// refused here (skydiveBarred).
//
// All that is of ChatGPT's own models, sd-*. An offer that names another
// one goes to no vendor: the gateway is the session's far end itself, and
// that model works the screen (skydive_models.go).

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

const (
	// skydiveWait is how long ChatGPT is given to answer an offer; a
	// client waits longer, so the next account still has its turn.
	skydiveWait = 15 * time.Second
	// skydiveAnswer is the longest answer passed on: an SDP and an id.
	skydiveAnswer = 8 << 20
)

// skydiveAccountHeader tells the user's own client on this computer which
// account serves its session, as AccountHeader pins one
// ("<provider>/<id>"), since the session's use is that account's.
const skydiveAccountHeader = AccountHeader

// skydive serves POST /v1/realtime/sd and /realtime/sd.
func (s *Server) skydive(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	who := callerOf(r)
	call := Call{Time: start, From: provider.Chat, To: provider.Chat, Agent: who.agent, Via: who.via, headers: headerLogOf(r.Context())}
	sawAgent(agentOf(r))
	refuse := func(code int, msg string) {
		call.Status, call.Error, call.Millis = code, msg, time.Since(start).Milliseconds()
		writeError(w, provider.Chat, code, msg)
		s.record(call)
	}
	// turnAway is refuse before ChatGPT is asked: magpie's own
	turnAway := func(code int, msg string) {
		call.refused = true
		SkydiveRecord.Add("gateway: an offer is turned away, HTTP %d", code) // msg may name an account or a key
		refuse(code, msg)
	}
	if !settings.Ref().Skydive {
		turnAway(http.StatusForbidden, "Skydive is off in magpie: turn it on in magpie's Skydive page")
		return
	}
	if code, msg := skydiveSpent(w, access.Caller(r.Context())); code != 0 {
		turnAway(code, msg)
		return
	}
	if err := s.skydives.room(skydiveWhose(r)); err != nil {
		turnAway(skydiveRefusal(err), err.Error())
		return
	}
	body, admitted := s.requestBody(w, r, provider.Chat)
	if !admitted {
		return
	}
	named, ok := skydiveNamed(body)
	if !ok {
		turnAway(http.StatusBadRequest, `name the model in the offer's session.model: "sd-fast" or "sd-ultrafast" for ChatGPT's own, or the id of any other model magpie serves that sees images`)
		return
	}
	if err := nameFits(named); err != nil { // the session's, which isn't the body's model
		turnAway(http.StatusBadRequest, err.Error())
		return
	}
	if !provider.SkydiveModel(named) {
		s.skydiveByModel(w, r, &call, named, body, turnAway)
		return
	}
	if msg := skydiveBarred(access.Caller(r.Context())); msg != "" {
		turnAway(http.StatusForbidden, msg)
		return
	}
	asked := "codex/" + named
	call.Model = asked
	if msg, off := idOff(asked); off {
		turnAway(http.StatusForbidden, toldOff(r, asked, msg))
		return
	}
	p, model, ok := provider.Resolve(asked)
	if !ok || p.SkydiveURL() == "" {
		if off, isOff := provider.SwitchedOff(asked); isOff && nameTold(r, asked) {
			turnAway(http.StatusNotFound, switchedOff(r, off, asked))
			return
		}
		turnAway(http.StatusNotFound, "a Skydive session needs a ChatGPT account: sign one in on magpie's Providers page")
		return
	}
	if msg, off := modelOff(p, model, asked); off {
		turnAway(http.StatusForbidden, toldOff(r, asked, msg))
		return
	}
	if keyWho, held := keyHolds(r); held && !modelAllowed(keyWho, p, model) {
		st, msg := keyModelRefusal(w, keyWho, asked)
		turnAway(st, msg)
		return
	}
	tries, pl, code, msg := s.onKeysPlanned(r, p, model, asked, planned{})
	seats := skydiveSeats(tries, pl.order, p.Routing)
	keyWho, accHeld := accountHolds(r)
	if pin := strings.TrimSpace(r.Header.Get(AccountHeader)); pin != "" {
		// the one account named, and no other in its place, as a chat's
		_, keyHeld := keyHolds(r)
		tries, _, code, msg = pinTo(pin, tries, pl, provider.Chat, !keyHeld && !accHeld, pinScopeOf(r))
	} else if code == 0 && accHeld {
		tries = lessThose(tries, func(c *candidate) bool { return !accountAllowed(keyWho, c) })
		if len(tries) == 0 {
			code, msg = http.StatusForbidden, keyAccountsError(keyWho, asked)
		}
	}
	if code != 0 {
		turnAway(code, msg)
		return
	}
	// of those resting, only the one back soonest (#1799)
	tries, left := probeLeft(tries)
	tries = skydiveOrder(tries, seats, skydiveTakesTurns(p.Routing))

	side := s.sideFor(r, Route{Time: start, Model: asked, Provider: tries[0].p.ID, Skydive: true})
	side.seats(seatsOf(slices.Concat(tries, left), pl.order))
	call.Route = side.id()
	var skipped []string
	for i, c := range tries {
		call.Provider = c.p.ID
		// the other models the offer names, for a key held to some
		// (key_model_fields.go)
		sess, err := s.skydives.begin(r, side, c, heldBody(r, c.p, provider.Chat, c.model, body))
		if err != nil { // magpie's own: this account isn't asked
			st := skydiveRefusal(err)
			side.end(c.p, c.model, st, err, Usage{})
			SkydiveRecord.Add("gateway: no session is opened, HTTP %d", st)
			call.Fallback, call.refused = strings.Join(skipped, "; "), i == 0
			refuse(st, err.Error())
			return
		}
		call.in = nil
		call.RequestBody, call.RequestTruncated = sess.asked()
		tried := side.try(c)
		ans, err := s.skydiveOffer(r.Context(), c.p, c.model, sess.offer)
		window := ofWindow(err)
		if err != nil {
			sess.drop()
			if msg := c.p.MaskError(err.Error()); msg != err.Error() {
				err = errors.New(msg)
			}
		}
		tried(ans.status, err)
		skydiveTried(i+1, len(tries), ans.status, time.Since(start), err)
		if err != nil && i < len(tries)-1 && r.Context().Err() == nil && skydiveNext(ans.status) {
			skipped = append(skipped, c.label()+": "+err.Error())
			skydiveMoved(&tries[i+1], tries[:i+1])
			continue
		}
		if err == nil {
			servedSideKey(&c)
			if ans.body, err = sess.answer(ans.body); err != nil {
				ans.status = http.StatusBadGateway
			} else if sess.bridge != nil {
				call.told = sess.notes
			}
		}
		if window != nil {
			ans.status, err = windowTold(w.Header(), c.p, ans.status, window)
		}
		ans.status, err = agentLeft(r, ans.status, err)
		call.Status, call.Millis, call.Fallback = ans.status, time.Since(start).Milliseconds(), strings.Join(skipped, "; ")
		side.end(c.p, c.model, ans.status, err, Usage{})
		rec := usage.Record{RouteID: side.id(), Operation: "skydive", Time: start, Agent: call.Agent, Via: call.Via,
			Provider: c.p.ID, Host: c.p.Where(), Model: c.model, Requested: asked, ProviderAccount: accountOf(c.p),
			Millis: call.Millis, Status: ans.status, Session: sessionOf(r.Header)}
		canceledOn(&rec, ans.status, err)
		appendUsage(r, rec)
		if err != nil {
			msg := err.Error()
			if len(skipped) > 0 && msg != usage.AgentCanceled {
				msg += " (tried first: " + call.Fallback + ")"
			}
			refuse(ans.status, msg)
			return
		}
		s.record(call)
		if local(r) && access.Caller(r.Context()).KeyID == "" {
			if pin := skydiveAccount(c.p); pin != "" {
				w.Header().Set(skydiveAccountHeader, pin)
			}
		}
		w.Header().Set("Content-Type", cmp.Or(ans.ctype, "application/json"))
		notAPage(w.Header())
		w.WriteHeader(ans.status)
		w.Write(ans.body)
		return
	}
}

// skydiveBarred is why who may open no Skydive session, "" when it may. A
// key's limit counts what its requests spend, which ChatGPT doesn't say of
// a session, so a key with one has sessions only for the time it is given
// (access.Key.SkydiveMinutes). A key set to mask has the pictures it sends masked too, which
// can't be done for a session's moving one, so such a key gets none rather
// than one it doesn't hold.
func skydiveBarred(who access.Identity) string {
	limited, masks := false, false
	for id := &who; id != nil; id = id.Issuer {
		limited = limited || len(id.Limits()) > 0 && id.SkydiveMinutes == 0
		masks = masks || id.Redact == access.RedactOn
	}
	switch {
	case limited:
		return fmt.Sprintf("the gateway key %q has a limit, and magpie can't count what a Skydive session uses: give the key Skydive minutes a day in magpie, or use one without a limit", who.KeyName)
	case masks:
		return "this caller's requests are set to be masked, and magpie can't mask what a Skydive session sees of the screen"
	}
	return ""
}

// skydiveSeat is what an account's place in line for a session goes by,
// besides when it last had one.
type skydiveSeat struct {
	plan   int  // skydivePlan's
	rests  bool // sits out after a failure, or its allowance is used up
	behind bool // routing keeps it behind another, never to be given a turn
	low    bool // little is left on it while another may have more
}

// skydiveSeats are cs's, by candidate.who; order is the plan's, in step
// with cs. Going round takes one low on its allowance as any other, as it
// does for a chat (after).
func skydiveSeats(cs []candidate, order []Weighed, routing string) map[string]skydiveSeat {
	out, now := map[string]skydiveSeat{}, time.Now()
	for i, c := range cs {
		seat := skydiveSeat{plan: skydivePlan(c.p), rests: !c.full(now).IsZero()}
		if i < len(order) {
			seat.rests = seat.rests || order[i].Rest != nil
			seat.behind = order[i].Aside || standsIn(order, i) || lastBehind(order, i) || busyBehind(order, i) || windowBehind(order, i)
			seat.low = routingOf(routing) != provider.Rotate && !readyForNew(order, i)
		}
		out[c.who()] = seat
	}
	return out
}

// skydiveNoPlan is skydivePlan's for a plan not known to have Skydive.
const skydiveNoPlan = 2

// skydivePlan is the place of p's plan among those ChatGPT opens a session
// on: Pro's, then a workspace's. It answers any other 403.
func skydivePlan(p provider.Provider) int {
	if p.Account == nil {
		return skydiveNoPlan
	}
	plan := strings.ToLower(p.Account.Plan)
	switch {
	case strings.HasPrefix(plan, "pro"):
		return 0
	case strings.Contains(plan, "business"), strings.Contains(plan, "team"), strings.Contains(plan, "enterprise"), plan == "ent26":
		return 1
	}
	return skydiveNoPlan
}

// skydiveOrder is the order cs are asked in: the accounts whose plan has
// Skydive first, of them one that rests behind those that don't, then
// Pro's before a workspace's. None is left out, since what a plan has is
// ChatGPT's to say. Alike in that, with turns, the one whose last session
// is longest ago is first, and its turn is taken here, so that of two
// offers at once each gets an account of its own. The rest stay in the
// order they came, routing's.
func skydiveOrder(cs []candidate, seats map[string]skydiveSeat, turns bool) []candidate {
	if len(cs) == 0 {
		return cs
	}
	no := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	sticks.Lock()
	last := map[string]time.Time{}
	if turns {
		for _, c := range cs {
			if st, ok := stickOf(skydiveTurnKey(&c)); ok {
				last[c.who()] = st.at
			}
		}
	}
	slices.SortStableFunc(cs, func(a, b candidate) int {
		x, y := seats[a.who()], seats[b.who()]
		if n := cmp.Or(cmp.Compare(no(x.plan == skydiveNoPlan), no(y.plan == skydiveNoPlan)), cmp.Compare(no(x.rests), no(y.rests)), cmp.Compare(x.plan, y.plan)); n != 0 || !turns {
			return n
		}
		if n := cmp.Or(cmp.Compare(no(x.behind), no(y.behind)), cmp.Compare(no(x.low), no(y.low))); n != 0 || x.behind || x.rests {
			return n
		}
		return last[a.who()].Compare(last[b.who()])
	})
	skydiveTook(cs[0])
	sticks.Unlock()
	noteSticks()
	return cs
}

// skydiveMoved notes that an offer refused by the accounts asked goes on
// to next. The refused have had their turn after it: one ChatGPT keeps
// refusing would otherwise be first in line every time.
func skydiveMoved(next *candidate, refused []candidate) {
	sticks.Lock()
	skydiveTook(append([]candidate{*next}, refused...)...)
	sticks.Unlock()
	noteSticks()
}

// skydiveTook gives each of cs its turn, in that order, after every turn
// taken before. Call it with sticks locked. The turns are kept as a
// conversation's account is, so a restart goes on with the round.
func skydiveTook(cs ...candidate) {
	at := time.Now()
	for k, st := range sticks.m {
		if strings.HasPrefix(k, skydiveTurnScope) && !st.at.Before(at) {
			at = st.at.Add(1) // a clock that hasn't moved since
		}
	}
	for i, c := range cs {
		keepStick(skydiveTurnKey(&c), stick{rest: c.rest, who: c.who(), model: c.model, at: at.Add(time.Duration(i)), pin: pinOf(c.p)}, at)
	}
}

// skydiveTurnScope is what sticks keeps the turns under, one an account:
// both models take from one allowance.
const skydiveTurnScope = "codex/skydive|"

func skydiveTurnKey(c *candidate) string { return skydiveTurnScope + c.who() }

// skydiveTakesTurns says whether, routed so, accounts alike take turns at
// a session: those routings that spread conversations (spreadsSessions),
// and In turn. Any other is an order the user chose, kept as it is.
func skydiveTakesTurns(routing string) bool {
	return routingOf(routing) == provider.Rotate || spreadsSessions(provider.AffinitySession, routing)
}

// skydiveNext says another account may do what this one's answer refused:
// its plan, its sign-in, its allowance or its backend, and not the offer.
func skydiveNext(status int) bool {
	switch status {
	case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden, http.StatusTooManyRequests:
		return true
	}
	return status >= 500
}

// skydiveAccount is p's account as AccountHeader names one, "" when it
// has no id.
func skydiveAccount(p provider.Provider) string {
	if p.Account == nil {
		return ""
	}
	for _, a := range p.AccountIDs() {
		if a.ID != "" && strings.EqualFold(a.User, p.Account.User) {
			return p.ID + "/" + a.ID
		}
	}
	return ""
}

// skydiveReply is what ChatGPT answered an offer with; status is set for
// an error too.
type skydiveReply struct {
	status int
	ctype  string
	body   []byte
}

// skydiveVersion is the version of ChatGPT's own Skydive whose protocol
// internal/skydive speaks. OpenAI goes by it, not by the offer alone, for what
// the model may ask of the client.
const skydiveVersion = "26.1217.1002610"

// skydiveOffer sends the client's offer, as it wrote it, on p's account.
func (s *Server) skydiveOffer(ctx context.Context, p provider.Provider, model string, body []byte) (skydiveReply, error) {
	to := p.SkydiveURL()
	if to == "" {
		return skydiveReply{status: http.StatusBadRequest}, fmt.Errorf("%s isn't a ChatGPT account, which a Skydive session needs", p.Name)
	}
	ctx, cancel := context.WithTimeout(provider.WithModel(ctx, p.ID, model), skydiveWait)
	defer cancel()
	ctx = s.metered(p.Via(ctx), p, "") // counted against its MaxRPM (rpm.go)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, to, bytes.NewReader(body))
	if err != nil {
		return skydiveReply{status: http.StatusInternalServerError}, err
	}
	if err := p.Sign(ctx, req, provider.Responses, nil); err != nil {
		return skydiveReply{status: http.StatusBadGateway}, err
	}
	// the account's sign-in alone, of all a Codex request is signed with:
	// this isn't one. What asks is said to be no app of OpenAI's; the version
	// says which of the protocol's features it knows, and without one the
	// model isn't given those the offer names since (computer.inspect)
	h := http.Header{}
	for _, k := range []string{"Authorization", "Chatgpt-Account-Id"} {
		if v := req.Header.Get(k); v != "" {
			h.Set(k, v)
		}
	}
	h.Set("Content-Type", "application/json")
	h.Set("User-Agent", "skydive-client/1.0")
	h.Set("X-Skydive-Preview", "1")
	h.Set("OAI-Client-Version", skydiveVersion)
	req.Header = h

	var res *http.Response
	if why, revoked := provider.RevokedSignIn(p.Account, req); revoked {
		res = revokedReply(req, why)
	} else if res, err = p.Do(s.client, req); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return skydiveReply{status: http.StatusGatewayTimeout}, fmt.Errorf("%s didn't answer in %s", provider.HostOf(to), skydiveWait)
		}
		return skydiveReply{status: http.StatusBadGateway}, err
	}
	noteSignIn(ctx, p.Account, req, res)
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, skydiveAnswer+1))
	if err != nil {
		return skydiveReply{status: http.StatusBadGateway}, fmt.Errorf("%s: the answer was cut off: %w", provider.HostOf(to), err)
	}
	if res.StatusCode >= 300 {
		return skydiveReply{status: res.StatusCode}, fmt.Errorf("%s: %d %s%s%s", provider.HostOf(to), res.StatusCode, http.StatusText(res.StatusCode), errorSaid(b), skydiveHint(res.StatusCode))
	}
	if len(b) > skydiveAnswer {
		return skydiveReply{status: http.StatusBadGateway}, fmt.Errorf("%s: the answer is over %d MiB", provider.HostOf(to), skydiveAnswer>>20)
	}
	return skydiveReply{status: res.StatusCode, ctype: res.Header.Get("Content-Type"), body: b}, nil
}

// skydiveHint is what the user can do about a refusal ChatGPT gives no
// reason for.
func skydiveHint(status int) string {
	if status == http.StatusForbidden {
		return " — the account's plan or region may not have Skydive"
	}
	return ""
}

// skydiveNamed is the model an offer names. A session that names two is
// turned away: ChatGPT might take the other one. (Of two sessions the last
// alone is left by now, onceNamed.)
func skydiveNamed(body []byte) (string, bool) {
	var o, session map[string]json.RawMessage
	var last string
	if json.Unmarshal(body, &o) != nil || json.Unmarshal(o["session"], &session) != nil || json.Unmarshal(session["model"], &last) != nil {
		return "", false
	}
	first := gjson.GetBytes(body, "session.model")
	return last, first.Type == gjson.String && first.Str == last
}
