package gateway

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

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// retrieveTimeout bounds an embeddings or rerank call: a vendor answers
// one in seconds, a long batch in a minute or two.
const retrieveTimeout = 3 * time.Minute

// retrieve serves the retrieval APIs (#765): POST /v1/embeddings in
// OpenAI's shape and POST /v1/rerank in the shape Cohere, Jina and Voyage
// share. Neither is a chat, so neither is translated: the body goes to the
// model's provider at its OpenAI-style base + path as the agent sent it,
// the model id the provider's own, and the vendor's answer comes back as
// it said it. The call is recorded and its tokens counted like a turn's.
func (s *Server) retrieve(path, operation string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, admitted := s.requestBody(w, r, provider.Chat)
		if !admitted {
			return
		}
		start := time.Now()
		var req map[string]json.RawMessage
		if json.Unmarshal(body, &req) != nil || req == nil {
			writeError(w, provider.Chat, 400, "the body isn't a JSON object")
			return
		}
		var asked string
		json.Unmarshal(req["model"], &asked)
		if asked == "" {
			writeError(w, provider.Chat, 400, "name the model: \"model\" is a magpie model id, as /v1/models lists them")
			return
		}
		s.serveRetrieval(w, r, path, operation, start, asked, &jsonRetrieval{req: req, embeds: path == "/embeddings"})
	}
}

// retrieval is a retrieval request as read: what goes to a vendor for each
// model it may be asked of.
type retrieval interface {
	// mask masks what goes to the vendors, and gives the writer that puts
	// the masked values back in their answer, what it swapped, and the
	// text it sent
	mask(ctx context.Context, w http.ResponseWriter) (http.ResponseWriter, func(), maskHits, string, error)
	// forModel is the body and its Content-Type for the provider's own id
	// of the model
	forModel(model string) ([]byte, string, error)
	// answerType is the Content-Type the vendor's answer goes back with,
	// given the one it came with
	answerType(got string) string
}

// refusingRetrieval is a retrieval request only some providers can be
// sent: refuses is why p can't, "" when it can (decisionRequest).
type refusingRetrieval interface {
	refuses(p provider.Provider) string
}

// countedRetrieval is a retrieval request whose answer's usage is read
// its own way, cached tokens apart (decisionRequest).
type countedRetrieval interface {
	counted(b []byte) Usage
}

// jsonRetrieval is an embeddings or rerank body: a JSON object. embeds
// is an embeddings one, which Vertex AI's Gemini embedding models are
// asked in their own shape (vertex_embeddings.go).
type jsonRetrieval struct {
	req    map[string]json.RawMessage
	embeds bool
}

func (j *jsonRetrieval) mask(ctx context.Context, w http.ResponseWriter) (http.ResponseWriter, func(), maskHits, string, error) {
	// masked once, as the settings say: a document a reranker gives back
	// has its secrets again
	all, _ := json.Marshal(j.req)
	w, all, done, hits, err := redactedHits(ctx, w, all)
	json.Unmarshal(all, &j.req)
	return w, done, hits, string(all), err
}

// answerType is JSON, whatever a vendor labels it.
func (j *jsonRetrieval) answerType(string) string { return "application/json" }

func (j *jsonRetrieval) forModel(model string) ([]byte, string, error) {
	j.req["model"], _ = json.Marshal(model)
	out, err := json.Marshal(j.req)
	return out, "application/json", err
}

// chosenRetrieval is a request Settings picks the model of when it names
// none: chosen is that pick, nil when it named one.
type chosenRetrieval interface{ chosen() *audioChoice }

// serveRetrieval routes a retrieval request for the model asked to its
// provider, or over a group's members, and passes the answer back.
//
// again is true when nothing was written: Automatic's pick (chosenRetrieval)
// turned out retired by its vendor and is another model now, for the caller
// to ask.
func (s *Server) serveRetrieval(w http.ResponseWriter, r *http.Request, path, operation string, start time.Time, asked string, req retrieval) (again bool) {
	who := callerOf(r)
	call := Call{Time: start, From: provider.Chat, Agent: who.agent, Via: who.via, Model: asked, headers: headerLogOf(r.Context())}
	sawRequest(r, agentOf(r))
	kind := retrievalKind(operation)
	// a model the user disabled (#1867), or a group of them all: not one
	// whose chat models are disabled and that has a model of this API left
	msg, off := idOff(asked)
	if off && !provider.DisabledUnknown() {
		if _, ms, isGroup := mediaMembers(asked, kind); isGroup && len(ms) > 0 {
			off = false
		} else if !provider.IsGroupRef(asked) && bareRef(asked) {
			if p, model, ok := mediaGroupFirst(asked, kind); ok {
				if _, moff := modelOff(p, model, asked); !moff {
					off = false
				}
			}
		}
	}
	if off {
		msg = toldOff(r, asked, msg)
		call.Status, call.Error = 403, msg
		writeError(w, provider.Chat, 403, msg)
		call.refused = true // asked nobody (failedCallLine)
		s.record(call)
		return
	}
	p, model, ok := resolveRetrievalModel(asked, kind)
	if _, _, isGroup := mediaMembers(asked, kind); ok && !isGroup {
		if msg, off := modelOff(p, model, asked); off {
			msg = toldOff(r, asked, msg)
			call.Status, call.Error = 403, msg
			writeError(w, provider.Chat, 403, msg)
			call.refused = true
			s.record(call)
			return
		}
	}
	if !ok {
		msg := unknownRetrieval(r, asked, kind)
		if off, isOff := provider.SwitchedOff(asked); isOff && nameTold(r, asked) {
			msg = switchedOff(r, off, asked)
		}
		call.Status, call.Error = 404, msg
		writeError(w, provider.Chat, 404, msg)
		call.refused = true
		s.record(call)
		return
	}
	g, ms, isGroup := mediaMembers(asked, kind)
	if isGroup {
		r = heldByGroup(r, g) // held to the group's accounts, if it is
		// a group in it bound to other gateway keys is out of it
		p, model, ms = openLead(r, p, model, ms)
	}
	keyWho, keyHeld := keyHolds(r)
	if isGroup && !groupGiven(r, keyWho, keyHeld, g, ms) || keyHeld && !isGroup && !modelAllowed(keyWho, p, model) {
		st, msg := keyModelRefusal(w, keyWho, asked)
		if isGroup {
			st, msg = groupRefusal(w, keyWho, asked, g, ms)
		}
		call.Status, call.Error = st, msg
		writeError(w, provider.Chat, st, msg)
		call.refused = true
		s.record(call)
		return
	}
	if isGroup {
		// a model a pause rule holds for now is left out, as for a chat
		var paused []provider.Paused
		if ms, paused = provider.PausedOut(g.Live(), ms, ruleAgentOf(r), "", ruleClock(), amountUsed); len(ms) == 0 && len(paused) > 0 {
			st, msg, back := pausedRefusal(asked, paused, withKey(r.Context()), ruleClock())
			retryAfterOn(w, back)
			call.Status, call.Error = st, msg
			writeError(w, provider.Chat, st, msg)
			call.refused = true
			s.record(call)
			return
		}
		// and one kept for rules, which are for chats
		var reserved []provider.RuleOnly
		if ms, reserved = provider.RuleOnlyOut(g, ms, provider.NoRules); len(ms) == 0 && len(reserved) > 0 {
			call.Status, call.Error = 400, ruleOnlyRecord(reserved)
			writeError(w, provider.Chat, 400, ruleOnlyError(asked, reserved))
			call.refused = true
			s.record(call)
			return
		}
		if len(paused)+len(reserved) > 0 {
			p, model = ms[0].Provider, ms[0].Model // not one left out, when planning finds none
		}
	}
	call.To = provider.Chat
	// a routing group's members are tried as its routing orders them,
	// each account or key of theirs too (#773), the next asked when one
	// fails: a member that serves no such API (404), one out of quota
	// (429) or one whose vendor fails; a model is asked on its own
	tries := []candidate{{p: p, model: model}}
	var rows []Weighed // tries as the plan weighed them
	if isGroup {
		cs, pl := s.planMediaGroup(keyRouted(access.Caller(r.Context()), g.Live()), ms)
		if len(cs) > 0 {
			tries, rows = cs, pl.order
		} else if slices.ContainsFunc(pl.left, func(w Weighed) bool { return w.HeldBy != "" }) {
			// every account a group in it may use is none it has
			msg := groupsHeldError(asked, pl.left)
			call.Status, call.Error = 403, msg
			writeError(w, provider.Chat, 403, msg)
			call.refused = true
			s.record(call)
			return
		}
	} else {
		// a model of one provider goes over its keys or accounts as a
		// chat does, never on one whose own list of models leaves it
		// out (#1657)
		cs, pl, code, msg := s.onKeysPlanned(r, p, model, asked, planned{media: true})
		if code != 0 {
			call.Status, call.Error = code, msg
			writeError(w, provider.Chat, code, msg)
			call.refused = true
			s.record(call)
			return
		}
		tries, rows = cs, pl.order
	}
	// a group's members the key may not go to through it are left out
	// (groupKeeps): those a spent limit of the key's counts
	if keyHeld && isGroup {
		keeps := groupKeeps(keyWho, g, ms)
		tries = lessThose(tries, func(c *candidate) bool { return !keeps[c.p.ID+"/"+c.model] })
		if len(tries) == 0 {
			st, msg := keyGroupRefusal(w, keyWho, asked, ms)
			call.Status, call.Error = st, msg
			writeError(w, provider.Chat, st, msg)
			call.refused = true
			s.record(call)
			return
		}
	}
	// the accounts or keys the calling key may not use are left out of
	// the tries too (#905): a group's members through it no less
	if keyWho, held := accountHolds(r); held {
		tries = lessThose(tries, func(c *candidate) bool { return !accountAllowed(keyWho, c) })
		if len(tries) == 0 {
			msg := keyAccountsError(keyWho, asked)
			call.Status, call.Error = 403, msg
			writeError(w, provider.Chat, 403, msg)
			call.refused = true
			s.record(call)
			return
		}
	}
	// nor those that work in a folder on this computer, for an agent that
	// isn't connected here (local_folder.go)
	tries, _, staysHere := notElsewhere(r.Context(), tries, planned{})
	if len(tries) == 0 && len(staysHere) > 0 {
		msg := provider.LocalFolderError(staysHere[0].p, asked)
		call.Status, call.Error = http.StatusForbidden, msg
		writeError(w, provider.Chat, http.StatusForbidden, msg)
		call.refused = true
		s.record(call)
		return
	}
	seats := seatsOf(tries, rows)
	tries = probeOne(tries) // of those resting, only the one back soonest (#1799)
	skipped := passedOver(staysHere)
	_, audio := audioWords[kind]
	retired := false // a try's vendor said it no longer serves the model
	went := asked    // the model the last try asked for
	// the Routing page lists it as it does a chat, each account, key or
	// member asked a try of its one route (sideRoute)
	var grp *GroupRef
	if isGroup {
		grp = groupRef(g, ms)
	}
	side := s.beginMedia(r, start, asked, tries[0].p.ID, grp)
	side.seats(seats)
	// unless every try is on this machine or the local network, set
	// to go unmasked (provider.SkipsRedaction)
	if someOf(tries, func(c *candidate) bool { return !c.unmasked() }) {
		var done func()
		var err error
		var hits maskHits
		var sent string
		w, done, hits, sent, err = req.mask(r.Context(), w)
		defer done()
		if err != nil { // fails closed
			call.Status, call.Error = maskStatus(err), err.Error()
			side.end(tries[0].p, tries[0].model, call.Status, err, Usage{})
			writeError(w, provider.Chat, call.Status, err.Error())
			s.record(call)
			return
		}
		what := "embeddings"
		switch req.(type) {
		case *audioForm, *speechRequest:
			what = "audio"
		case *decisionRequest:
			what = "decisions"
		}
		// the record names the try that had it last, not the first
		// planned (noteMaskedUntil)
		masked, noted := noteMaskedUntil(r, what, hits, sent, side.id(), tries[0].p.ID, asked)
		noteRulesAlone(r, hits)
		side.masked(masked)
		defer func() { noted(call.Provider, went) }()
	}
	asker := &backAsker{}
	defer asker.let()
	for i, c := range tries {
		last := i == len(tries)-1
		if asker.take(&c) != nil && !last {
			// another request is asking whether it is back (back_ask.go)
			skipped = append(skipped, c.label()+": "+backAskedSaid)
			continue
		}
		call.Provider, went = c.p.ID, c.model
		// what the vendor is asked for, and its shape is told by: its own
		// id of a model the user lists by another (cheez_ai on X)
		own := c.p.OwnModelID(c.model)
		base := strings.TrimRight(c.p.OpenAIBase(), "/")
		if _, ok := req.(*decisionRequest); ok {
			// the Decisions URL the user gave the key, else the same base (#5749)
			base = strings.TrimRight(c.p.DecisionsBase(), "/")
		}
		tried := side.try(c)
		msg := ""
		// asked in the vendor's own shape where it has no OpenAI-style one
		// (Gemini's speech, speech_gemini.go)
		var nat *vendorAsk
		if nr, ok := req.(nativeRetrieval); ok {
			nat, msg = nr.nativeAt(c.p, own)
		}
		if msg == "" && nat == nil {
			if base == "" {
				if kind == catalog.ServesEmbedding && embeddingProtocolRestricted(c.p.KeyProtocol) {
					msg = fmt.Sprintf("%s's key is restricted to the %s protocol and cannot serve OpenAI-style embeddings", c.p.Name, c.p.KeyProtocol)
				} else {
					msg = fmt.Sprintf("%s has no OpenAI-style API for %s", c.p.Name, path)
				}
			} else if rr, ok := req.(refusingRetrieval); ok {
				msg = rr.refuses(c.p) // never sent, so never a 404 of the vendor's
			}
		}
		if msg != "" {
			tried(400, errors.New(msg))
			if !last {
				skipped = append(skipped, c.label()+": "+msg)
				continue
			}
			call.Status, call.Error, call.Millis = 400, msg, time.Since(start).Milliseconds()
			call.Fallback = strings.Join(skipped, "; ")
			side.end(c.p, c.model, 400, errors.New(msg), Usage{})
			writeError(w, provider.Chat, 400, msg)
			s.record(call)
			return
		}
		var (
			out   []byte
			ctype string
			err   error
		)
		if nat != nil {
			out, ctype = nat.body, cmp.Or(nat.ctype, "application/json")
		} else {
			if a, ok := req.(*audioForm); ok {
				a.held = judgedNames(r, c.p)
			}
			if out, ctype, err = req.forModel(own); err == nil && ctype == "application/json" {
				out = heldBody(r, c.p, provider.Chat, own, out)
			}
		}
		if err != nil {
			tried(400, err)
			side.end(c.p, c.model, 400, err, Usage{})
			call.Status, call.Error, call.Millis = 400, err.Error(), time.Since(start).Milliseconds()
			writeError(w, provider.Chat, 400, err.Error())
			s.record(call)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), retrieveTimeout)
		// the headers the user gave the model
		ctx = provider.WithModel(ctx, c.p.ID, c.model)
		// asked by its own id: a retrieval body never carries an upstream name
		ctx = provider.WithSentName(ctx, c.p.ID, own)
		// the headers of the vendor's reply passed on (#4145)
		var heard heardHeaders
		ctx = withReplySink(ctx, c.p.ID, heard.put)
		var b []byte
		var got string
		var code int
		var res *http.Response // a streamed answer, not read yet
		var natIn, natOut int
		var live liveAnswer // res's audio in the client's shape
		if st, ok := req.(streamedRetrieval); ok && st.streams() && nat == nil {
			res, b, got, code, err = s.retrieveOpen(ctx, c.p, provider.Chat, base+path, ctype, "", out)
		} else if nat != nil && nat.live != nil {
			res, b, got, code, err = s.retrieveOpenSigned(ctx, c.p, nat.proto, nat.url, ctype, cmp.Or(nat.accept, "application/json"), out, nat.sign)
			if res != nil {
				if live, got, err = nat.live(res); err != nil {
					res.Body.Close()
					res, code, err = nil, 502, fmt.Errorf("%s: %w", provider.HostOf(nat.url), err)
				}
			}
		} else if nat != nil {
			// whole, then put in the client's shape
			if nat.exchange != nil {
				b, code, err = nat.exchange(s.metered(c.p.Via(ctx), c.p, ""), &http.Client{Transport: s.client.Transport, CheckRedirect: provider.KeepsCredentials})
			} else {
				b, got, code, err = s.retrieveSigned(ctx, c.p, nat.proto, nat.url, ctype, cmp.Or(nat.accept, "application/json"), out, nat.sign)
			}
			if err == nil {
				if b, got, natIn, natOut, err = nat.answer(ctx, b); err != nil {
					code, err = 502, fmt.Errorf("%s: %w", provider.HostOf(nat.url), err)
				}
			}
		} else {
			b, got, code, err = s.retrieveAs(ctx, c.p, provider.Chat, base+path, ctype, out)
		}
		if res == nil {
			cancel()
		} else {
			defer cancel() // once the answer is copied
		}
		if err != nil {
			if msg := c.p.MaskError(err.Error()); msg != err.Error() {
				err = errors.New(msg)
			}
		}
		tried(code, err)
		call.Millis = time.Since(start).Milliseconds()
		if err == nil {
			servedSideKey(&c)
			servedMedia(&c)
			asker.answered()
			if audio {
				provider.Unretire(c.p.ID, c.model)
			}
		} else if r.Context().Err() == nil {
			s.restSuspendedSide(&c, code, err.Error())
			if audio && retiredItself(code, b, own) {
				retired = true
				provider.Retire(c.p.ID, c.model)
			}
		}
		if err != nil && !last && r.Context().Err() == nil {
			skipped = append(skipped, c.label()+": "+err.Error())
			continue
		}
		code, err = agentLeft(r, code, err)
		code, err = windowTold(w.Header(), c.p, code, err)
		call.Status = code
		in, outTokens := retrievedTokens(b), answeredTokens(b)
		if nat != nil {
			in, outTokens = natIn, natOut
		}
		var cached Usage // the cache's share, when the answer tells it
		if cr, ok := req.(countedRetrieval); ok && res == nil && err == nil {
			cached = cr.counted(b)
			in, outTokens = cached.Input, cached.Output
		}
		if res != nil {
			// passed on as it comes: audio, or SSE, is never held whole
			heard.into(w.Header())
			w.Header().Set("Content-Type", req.answerType(got))
			notAPage(w.Header())
			w.WriteHeader(code)
			var cut error
			if live != nil {
				_, _, cut = copyAnswer(w, live)
				in, outTokens = live.tokens()
			} else {
				in, outTokens, cut = copyAnswer(w, res.Body)
			}
			res.Body.Close()
			call.Millis = time.Since(start).Milliseconds()
			if cut != nil {
				call.Error = "the answer was cut off: " + cut.Error()
				if code, cut = agentLeft(r, code, cut); code == usage.StatusCanceled {
					call.Status, call.Error, err = code, cut.Error(), cut
				}
			}
		}
		call.Usage.Input, call.Usage.Output = in, outTokens
		call.Usage.CacheRead, call.Usage.CacheWrite = cached.CacheRead, cached.CacheWrite
		call.Fallback = strings.Join(skipped, "; ")
		providerKeyID, providerKeyName := "", ""
		if c.p.Account == nil && c.p.Key != "" {
			providerKeyID, providerKeyName = provider.KeyID(c.p.Key), c.p.KeyName
		}
		side.end(c.p, c.model, code, err, Usage{Input: in, Output: outTokens, CacheRead: cached.CacheRead, CacheWrite: cached.CacheWrite})
		// Speech costs by its characters, a transcription by its length
		// (tmr11235 on X), and an answer its agent left is made all the same.
		var cost *float64
		if mr, ok := req.(mediaRetrieval); ok && (err == nil && code < 400 || res != nil) {
			cost = mediaCost(c.p, c.model, start, mr.mediaUse(b, in, outTokens))
		}
		rec := usage.Record{RouteID: side.id(), Operation: operation, Time: start, Agent: call.Agent, Via: call.Via, Provider: c.p.ID, Host: c.p.Where(), Model: c.model, Requested: asked, ProviderKeyID: providerKeyID, ProviderKeyName: providerKeyName, ProviderAccount: accountOf(c.p),
			Input: in, Output: outTokens, CacheRead: cached.CacheRead, CacheWrite: cached.CacheWrite, Millis: call.Millis, Status: code, Session: sessionOf(r.Header), OwnCost: cost}
		canceledOn(&rec, code, err)
		appendUsage(r, rec)
		if err != nil && res == nil {
			msg := err.Error()
			if audio && !isGroup && code != usage.StatusCanceled {
				var pick *audioChoice
				if cr, ok := req.(chosenRetrieval); ok {
					pick = cr.chosen()
				}
				if retired && r.Context().Err() == nil && pick.after() {
					again = true
				} else {
					msg = endedSaid(c.p, c.model, kind, pick, retired, code, msg)
				}
			}
			call.Error = msg
			s.record(call)
			if again {
				return true
			}
			if len(skipped) > 0 {
				msg += " (tried first: " + call.Fallback + ")"
			}
			heard.into(w.Header())
			writeError(w, provider.Chat, code, msg)
			return
		}
		s.record(call)
		if res != nil {
			return
		}
		heard.into(w.Header())
		w.Header().Set("Content-Type", req.answerType(got))
		notAPage(w.Header())
		w.WriteHeader(code)
		w.Write(b)
		return
	}
	return false
}

// resolveRetrievalModel also finds a model of kind's that a list of
// kind's models shows (servedModels: /v1/models?kind=, an agent's
// embedding picker, EmbeddingModelsFor) and a preset plan's, by
// provider/model or by its bare id. Such models stay out of agents'
// chat-model lists, so the general resolver does not otherwise see them
// there. That includes a provider set to Select none, which serves no
// chat model while its embedding and rerank models are listed and handed
// to agents: Alma's Memory asked for Qwen (China)'s by the id magpie gave
// it and was told magpie knew no such model (南京最清纯 on Discord). An
// image model of such a key is served the same way (resolveDrawing).
func resolveRetrievalModel(id, kind string) (provider.Provider, string, bool) {
	if p, model, ok := mediaGroupFirst(id, kind); ok {
		return p, model, true
	}
	if !bareRef(id) {
		if p, model, ok := provider.Resolve(id); ok {
			return p, model, true
		}
		if pid, model, ok := strings.Cut(id, "/"); ok {
			if p, err := provider.Find(pid); err == nil && p.On() && !p.DecideOnly() && listsRetrieval(*p, kind, model) {
				return *p, model, true
			}
		}
		return provider.Provider{}, "", false
	}
	var best provider.Provider
	bestRank := bareMediaRankNone
	for _, p := range provider.All() {
		if !p.On() || p.DecideOnly() {
			continue
		}
		if listsRetrieval(p, kind, id) || slices.ContainsFunc(p.PlanRetrieval(kind), func(m catalog.Model) bool { return m.ID == id }) {
			rank := retrievalRank(p, id)
			if rank < bestRank {
				best, bestRank = p, rank
				if bestRank == bareMediaRankOpen {
					return best, id, true
				}
			}
		}
	}
	if p, model, ok := resolvedAhead(id, bestRank); ok {
		return p, model, true
	}
	if bestRank < bareMediaRankNone {
		return best, id, true
	}
	return provider.Provider{}, "", false
}

// EmbeddingListed is whether /v1/models?kind=embedding lists p's
// embedding model to a caller held to nothing: false where every key that
// could serve it is held to an API with no OpenAI-style endpoint (#9957).
// The Gateway page lists p's embedding models by it, as the gateway does.
func EmbeddingListed(p provider.Provider) func(string) bool {
	if can := embeddingKeyAllows(p, access.Identity{}); can != nil {
		return can
	}
	return func(string) bool { return true }
}

// embeddingKeyAllows filters discovery when a key's protocol can remove
// the endpoint serveRetrieval needs (#9957). Use the per-model keys the
// request can try, as onKeys does.
func embeddingKeyAllows(p provider.Provider, who access.Identity) func(string) bool {
	if p.Key == "" || p.Account != nil || p.IsVertex() {
		return nil // Vertex embeddings can use their own API
	}
	if !embeddingProtocolRestricted(p.KeyProtocol) && !slices.ContainsFunc(p.Keys, func(k provider.KeyAccount) bool {
		return k.Key != "" && !k.Off && embeddingProtocolRestricted(k.Protocol)
	}) {
		return nil
	}
	return func(model string) bool {
		keys, _, _, _ := p.KeysFor(model, nil)
		return slices.ContainsFunc(keys, func(k provider.KeyOn) bool {
			if !who.AllowsAccount(p.ID, provider.KeyID(k.Key)) {
				return false
			}
			on := p.WithKey(k.KeyAccount)
			return strings.TrimRight(on.OpenAIBase(), "/") != ""
		})
	}
}

func embeddingProtocolRestricted(proto provider.Protocol) bool {
	return proto != "" && proto != provider.Chat
}

// listsRetrieval is whether a list of kind's models shows p's model
// (servedModels), unticked or not: one unticked is still served when
// named.
func listsRetrieval(p provider.Provider, kind, model string) bool {
	return slices.ContainsFunc(servedModels(p, kind), func(m catalog.Model) bool { return m.ID == model })
}

// retrieveFrom posts body to url as the provider signs its requests, and
// reads the answer; a failure's code is the vendor's, with its message.
func (s *Server) retrieveFrom(ctx context.Context, p provider.Provider, url string, body []byte) ([]byte, int, error) {
	b, _, code, err := s.retrieveAs(ctx, p, provider.Chat, url, "application/json", body)
	return b, code, err
}

// retrieveAs is retrieveFrom with a body of its own Content-Type, a
// multipart form's with its boundary, signed as a request of proto's; it
// also gives the answer's.
func (s *Server) retrieveAs(ctx context.Context, p provider.Provider, proto provider.Protocol, url, ctype string, body []byte) ([]byte, string, int, error) {
	accept := ""
	if ctype == "application/json" {
		accept = "application/json"
	}
	return s.retrieveSigned(ctx, p, proto, url, ctype, accept, body, nil)
}

// retrieveSigned is retrieveAs with sign, when set, signing the request
// in place of p.Sign (a vendorAsk's).
func (s *Server) retrieveSigned(ctx context.Context, p provider.Provider, proto provider.Protocol, url, ctype, accept string, body []byte, sign func(http.Header)) ([]byte, string, int, error) {
	res, b, got, code, err := s.retrieveOpenSigned(ctx, p, proto, url, ctype, accept, body, sign)
	if res == nil {
		return b, got, code, err
	}
	defer res.Body.Close()
	b, err = io.ReadAll(io.LimitReader(res.Body, 256<<20))
	if err != nil {
		return nil, "", 502, err
	}
	return b, got, code, nil
}

// retrieveOpen posts body as retrieveAs does, with an Accept of its own
// (none when empty). A success's answer is left unread in res, for the
// caller to read and close; a failure's is read into b, res nil.
func (s *Server) retrieveOpen(ctx context.Context, p provider.Provider, proto provider.Protocol, url, ctype, accept string, body []byte) (*http.Response, []byte, string, int, error) {
	return s.retrieveOpenSigned(ctx, p, proto, url, ctype, accept, body, nil)
}

func (s *Server) retrieveOpenSigned(ctx context.Context, p provider.Provider, proto provider.Protocol, url, ctype, accept string, body []byte, sign func(http.Header)) (*http.Response, []byte, string, int, error) {
	ctx = s.metered(p.Via(ctx), p, "") // counted against its MaxRPM (rpm.go)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, nil, "", 500, err
	}
	req.Header.Set("Content-Type", ctype)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	// magpie's, or the agent's own where the provider passes it on (#1851)
	stampUA(ctx, p, req.Header)
	if p.IsRemoteMagpie() {
		req.Header.Set("User-Agent", "magpie/"+Version)
		passOnCaller(ctx, req)
		passOnUA(req, callerUA(ctx))
		if err := passOnHold(ctx, req, p); err != nil {
			return nil, nil, "", http.StatusForbidden, err
		}
	}
	if sign != nil {
		sign(req.Header)
	} else {
		signBody := body
		if !strings.HasPrefix(ctype, "application/json") {
			signBody = nil
		}
		if err := p.Sign(ctx, req, proto, signBody); err != nil {
			return nil, nil, "", 502, err
		}
	}
	res, err := p.Do(s.client, req)
	if err == nil && sign == nil && proto == provider.Gemini {
		// a relay's Gemini API that takes the key as a Bearer token alone
		// (provider/gemini_relay.go, #9764)
		res, err = provider.RetryGeminiBearer(p, req, res, func(q *http.Request) (*http.Response, error) { return p.Do(s.client, q) })
	}
	heardReply(ctx, p, res)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, "", 504, fmt.Errorf("%s didn't answer in %s", p.Name, retrieveTimeout)
		}
		return nil, nil, "", 502, err
	}
	got := res.Header.Get("Content-Type")
	if res.StatusCode < 300 {
		return res, nil, got, res.StatusCode, nil
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 256<<20))
	if err != nil {
		return nil, nil, "", 502, err
	}
	hint := ""
	if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusMethodNotAllowed {
		hint = " — " + p.Name + " may not serve this API"
	}
	return nil, b, got, res.StatusCode, fmt.Errorf("%s: %d %s%s%s", provider.HostOf(url), res.StatusCode, http.StatusText(res.StatusCode), errorSaid(b), hint)
}

// retrievedTokens is what an answer says it counted: OpenAI's
// prompt_tokens, Jina's and Voyage's total_tokens, or Cohere's billed
// input tokens.
func retrievedTokens(b []byte) int {
	var a struct {
		Usage struct {
			Prompt int `json:"prompt_tokens"`
			Input  int `json:"input_tokens"`
			Total  int `json:"total_tokens"`
		} `json:"usage"`
		Meta struct {
			Billed struct {
				Input int `json:"input_tokens"`
			} `json:"billed_units"`
		} `json:"meta"`
	}
	if json.Unmarshal(b, &a) != nil {
		return 0
	}
	for _, n := range []int{a.Usage.Prompt, a.Usage.Input, a.Usage.Total, a.Meta.Billed.Input} {
		if n > 0 {
			return n
		}
	}
	return 0
}
