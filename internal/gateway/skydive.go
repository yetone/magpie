package gateway

// A Skydive session: ChatGPT's desktop model watches a computer's screen
// and uses its mouse and keyboard over WebRTC. magpie takes part in its
// first step alone, the exchange of the two sides' addresses:
//
//	POST <ChatGPT's origin>/realtime/sd
//	{"session": {"type": "skydive", "model": "sd-fast", …},
//	 "transport": {"type": "webrtc", "sdp": "<the client's offer>"}}
//	→ 201 {"session": {"id": …}, "transport": {"type": "webrtc", "sdp": "<the answer>"}}
//
// The picture, the sound and the model's commands then go between the
// client and OpenAI directly. magpie never sees them, so it can neither
// mask nor count them, nor end the session; what asks for one of those
// is refused here (skydiveBarred).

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
	usage.Saw(agentOf(r))
	refuse := func(code int, msg string) {
		call.Status, call.Error, call.Millis = code, msg, time.Since(start).Milliseconds()
		writeError(w, provider.Chat, code, msg)
		s.record(call)
	}
	// turnAway is refuse before ChatGPT is asked: magpie's own
	turnAway := func(code int, msg string) {
		call.refused = true
		refuse(code, msg)
	}
	if !settings.Shared().Skydive {
		turnAway(http.StatusForbidden, "Skydive is off in magpie: turn it on in magpie's Skydive page")
		return
	}
	if msg := skydiveBarred(access.Caller(r.Context())); msg != "" {
		turnAway(http.StatusForbidden, msg)
		return
	}
	body, admitted := s.requestBody(w, r, provider.Chat)
	if !admitted {
		return
	}
	named, ok := skydiveNamed(body)
	if !ok {
		turnAway(http.StatusBadRequest, `name the model in the offer's session.model: "sd-fast" or "sd-ultrafast"`)
		return
	}
	if !provider.SkydiveModel(named) {
		turnAway(http.StatusBadRequest, fmt.Sprintf("%q isn't a Skydive model: session.model is \"sd-fast\" or \"sd-ultrafast\"", named))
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
			turnAway(http.StatusNotFound, switchedOff(off, asked))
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
	tries, pl, code, msg := s.onKeysPlanned(r, p, model, asked)
	keyWho, accHeld := accountHolds(r)
	if pin := strings.TrimSpace(r.Header.Get(AccountHeader)); pin != "" {
		// the one account named, and no other in its place, as a chat's
		_, keyHeld := keyHolds(r)
		tries, _, code, msg = pinTo(pin, tries, pl, provider.Chat, !keyHeld && !accHeld, pinScopeOf(r))
	} else if code == 0 && accHeld {
		tries = slices.DeleteFunc(tries, func(c candidate) bool { return !accountAllowed(keyWho, c) })
		if len(tries) == 0 {
			code, msg = http.StatusForbidden, keyAccountsError(keyWho, asked)
		}
	}
	if code != 0 {
		turnAway(code, msg)
		return
	}
	// of those resting, only the one back soonest (#1799)
	tries = skydiveOrder(probeOne(tries))

	side := s.beginSide(r, start, asked, tries[0].p.ID, nil)
	var skipped []string
	for i, c := range tries {
		tried := side.try(c)
		call.Provider = c.p.ID
		// the other models the offer names, for a key held to some
		// (key_model_fields.go)
		ans, err := s.skydiveOffer(r.Context(), c.p, c.model, heldBody(r, c.p, provider.Chat, c.model, body))
		if err != nil {
			if msg := c.p.MaskError(err.Error()); msg != err.Error() {
				err = errors.New(msg)
			}
		}
		tried(ans.status, err)
		if err != nil && i < len(tries)-1 && r.Context().Err() == nil && skydiveNext(ans.status) {
			skipped = append(skipped, c.label()+": "+err.Error())
			continue
		}
		if err == nil {
			servedSideKey(c)
		}
		call.Status, call.Millis, call.Fallback = ans.status, time.Since(start).Milliseconds(), strings.Join(skipped, "; ")
		side.end(c.p, c.model, ans.status, err, Usage{})
		appendUsage(r, usage.Record{RouteID: side.id(), Operation: "skydive", Time: start, Agent: call.Agent, Via: call.Via,
			Provider: c.p.ID, Host: c.p.Where(), Model: c.model, Requested: asked, ProviderAccount: accountOf(c.p),
			Millis: call.Millis, Status: ans.status, Session: sessionOf(r.Header)})
		if err != nil {
			msg := err.Error()
			if len(skipped) > 0 {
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
		w.WriteHeader(ans.status)
		w.Write(ans.body)
		return
	}
}

// skydiveBarred is why who may open no Skydive session, "" when it may. A
// key's limit counts what its requests spend, and a key set to mask has
// its secrets taken out of them; magpie can do neither for a session that
// goes past it, so such a key gets none rather than one it doesn't hold.
func skydiveBarred(who access.Identity) string {
	limited, masks := false, false
	for id := &who; id != nil; id = id.Issuer {
		limited = limited || len(id.Limits()) > 0
		masks = masks || id.Redact == access.RedactOn
	}
	switch {
	case limited:
		return fmt.Sprintf("the gateway key %q has a limit, and magpie can't count what a Skydive session uses: use a key without one", who.KeyName)
	case masks:
		return "this caller's requests are set to be masked, and magpie can't mask what a Skydive session sees of the screen"
	}
	return ""
}

// skydiveOrder puts the accounts whose plan has Skydive first, Pro's and
// then a workspace's, each in the order it came: ChatGPT answers any
// other 403. None is left out, since what a plan has is ChatGPT's to say.
func skydiveOrder(cs []candidate) []candidate {
	rank := func(c candidate) int {
		if c.p.Account == nil {
			return 2
		}
		plan := strings.ToLower(c.p.Account.Plan)
		switch {
		case strings.HasPrefix(plan, "pro"):
			return 0
		case strings.Contains(plan, "business"), strings.Contains(plan, "team"), strings.Contains(plan, "enterprise"):
			return 1
		}
		return 2
	}
	slices.SortStableFunc(cs, func(a, b candidate) int { return cmp.Compare(rank(a), rank(b)) })
	return cs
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
	// this isn't one, and it passes for no client of OpenAI's
	h := http.Header{}
	for _, k := range []string{"Authorization", "Chatgpt-Account-Id"} {
		if v := req.Header.Get(k); v != "" {
			h.Set(k, v)
		}
	}
	h.Set("Content-Type", "application/json")
	h.Set("User-Agent", "skydive-client/1.0")
	h.Set("X-Skydive-Preview", "1")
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
