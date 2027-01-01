package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// AlphaSearchPath is where Codex's own web search, its web.run tool, goes:
// "alpha/search" under the model provider's base URL, so /v1/alpha/search
// on magpie's provider and CodexPath+"/alpha/search" when Codex is signed in
// to ChatGPT. Codex offers web.run since 0.143 for a provider that sends
// x-openai-actor-authorization, as magpie's does, on a model whose catalog
// entry says use_responses_lite, as a ChatGPT account's do in magpie
// (codexcat copies Codex's own entry). Unanswered, the 404 ended the turn:
// Codex takes any failure of web.run as fatal (anton on Discord).
const AlphaSearchPath = "/alpha/search"

// alphaSearchRequest is the part of Codex's SearchRequest magpie reads; the
// rest goes on to the ChatGPT backend as it came.
type alphaSearchRequest struct {
	Model    string `json:"model"`
	Commands struct {
		SearchQuery []alphaQuery `json:"search_query"`
		ImageQuery  []alphaQuery `json:"image_query"`
	} `json:"commands"`
	Settings struct {
		// Codex's web_search mode: false "cached", true "live"
		ExternalWebAccess json.RawMessage `json:"external_web_access"`
		// the sites its config holds every search to
		Filters struct {
			AllowedDomains []string `json:"allowed_domains"`
			BlockedDomains []string `json:"blocked_domains"`
		} `json:"filters"`
	} `json:"settings"`
}

type alphaQuery struct {
	Q       string   `json:"q"`
	Domains []string `json:"domains"`
}

// alphaSearchReply is Codex's SearchResponse: output is what the model is
// shown as the tool's result.
type alphaSearchReply struct {
	EncryptedOutput *string `json:"encrypted_output"`
	Output          string  `json:"output"`
}

// alphaSearch answers POST /v1/alpha/search. A ChatGPT account's model
// goes to the ChatGPT backend's search, as Codex sends it there itself,
// on the account's sign-in. Any other model's search_query is searched as
// magpie searches for a model that can't (webSearch). What magpie can't
// do is said in the tool's output with a 200, which the model reads; a
// failure status would end the turn.
func (s *Server) alphaSearch(w http.ResponseWriter, r *http.Request) {
	body, ok := s.readRequestBody(w, r, provider.Responses, 0)
	if !ok {
		return
	}
	s.alphaSearchBody(w, r, body)
}

func (s *Server) alphaSearchBody(w http.ResponseWriter, r *http.Request, body []byte) {
	var q alphaSearchRequest
	if err := json.Unmarshal(body, &q); err != nil {
		writeError(w, provider.Responses, http.StatusBadRequest, "magpie couldn't read the web search request: "+err.Error())
		return
	}
	if q.Model == "" {
		writeError(w, provider.Responses, http.StatusBadRequest, "the web search request names no model")
		return
	}
	note := ""
	if ons, model := chatGPTSearchers(r, q.Model); len(ons) > 0 {
		ts := make([]searchTarget, len(ons))
		for i, on := range ons {
			ts[i] = searchTarget{p: on, model: model, url: provider.CodexBase + AlphaSearchPath}
		}
		answered, why := s.alphaSearchOn(w, r, body, ts)
		if answered {
			return
		}
		// a failure would end the turn: magpie searches in its place
		log.Printf("web search on ChatGPT for %s: %s", q.Model, logWords(why))
		note = "ChatGPT's web search failed (" + why + "); magpie searched in its place.\n\n"
	} else if ts := s.relaySearchers(r, q.Model); len(ts) > 0 {
		answered, why := s.alphaSearchOn(w, r, body, ts)
		if answered {
			return
		}
		log.Printf("web search on %s for %s: %s", ts[0].p.Name, q.Model, logWords(why))
		note = ts[0].p.Name + "'s web search failed (" + why + "); magpie searched in its place.\n\n"
	}
	s.alphaSearchHere(w, r, q, note)
}

// searchTarget is where a web.run search goes: the provider, its model
// as it knows it, and the address its search is at.
type searchTarget struct {
	p     provider.Provider
	model string
	url   string
}

// upstreamSearches is whether p answers Codex's web.run itself, at
// alpha/search under its Responses address: a key+URL provider set to
// search the web by itself (Searches, #359), as a relay of OpenAI's API
// or of the ChatGPT backend does. Such a relay's web.run was searched by
// magpie, and the relay's own search never used (YIXIE233 on X). A
// partner's word (provider.PresetSearches) is not read: it is about the
// web_search tools, and CoreCode, which runs both, has no alpha/search,
// so its web.run is magpie's search as before.
func upstreamSearches(p provider.Provider) bool {
	return p.Account == nil && !p.IsPlugin() && p.Searches && p.Base(provider.Responses) != ""
}

// relaySearchers is where a web.run search for model goes when a provider
// set to search by itself serves it (upstreamSearches): the model's
// provider, or the members of a routing group, in the order a turn of
// the model is routed, those that search by themselves alone. None when
// the one a turn goes to first can't, or Settings has magpie search for
// every model (magpieSearches): magpie searches then, as before.
func (s *Server) relaySearchers(r *http.Request, model string) []searchTarget {
	who, keyHeld := keyHolds(r)
	ref := model
	if !provider.IsGroupRef(ref) {
		if gid, ok := keyGroupFor(r, ref); ok {
			ref = gid
		}
	}
	var cs []candidate
	if provider.IsGroupRef(ref) {
		g, ms, ok := provider.FindGroup(ref)
		if !ok {
			return nil
		}
		if withGatewayKey(r) && groupShut(who, g, ms) {
			return nil // bound to other gateway keys
		}
		ms = openMembers(r, ms) // less a group in it that is
		if keyHeld {
			keep := groupKeeps(who, g, ms)
			ms = slices.DeleteFunc(slices.Clone(ms), func(m provider.Member) bool { return !keep[m.Provider.ID+"/"+m.Model] })
		}
		ms, _ = provider.RuleOnlyOut(g, ms, provider.NoRules)
		cs, _ = s.planGroup(keyRouted(access.Caller(r.Context()), g.Live()), ms, provider.Responses)
	} else {
		p, bare, ok := provider.Resolve(model)
		if !ok || keyHeld && !modelAllowed(who, p, bare) {
			return nil
		}
		cs = s.candidates(p, bare, provider.Responses)
	}
	var out []searchTarget
	for _, c := range cs {
		if !accountAllowed(who, &c) {
			continue
		}
		if !upstreamSearches(c.p) || magpieSearches(r.Context(), c.p) {
			if len(out) == 0 {
				return nil // the turn goes to one that can't: magpie's
			}
			continue
		}
		out = append(out, searchTarget{p: c.p, model: c.model, url: c.p.Base(provider.Responses) + AlphaSearchPath})
	}
	return out
}

// chatGPTSearchers is the ChatGPT accounts a web search for model may go
// to, the one it is served on first and those resting or with a revoked
// sign-in last, with the model as the backend knows it: none when model
// isn't a ChatGPT account's, or the calling key may use none of them.
func chatGPTSearchers(r *http.Request, model string) ([]provider.Provider, string) {
	p, bare, ok := provider.Resolve(model)
	if !ok || p.Account == nil || p.Account.Agent != "codex" {
		return nil, ""
	}
	who, keyHeld := keyHolds(r)
	if keyHeld && !modelAllowed(who, p, bare) {
		return nil, ""
	}
	var all []provider.Provider
	if !p.OwnPaused() {
		all = append(all, p)
	}
	all = append(all, p.AlsoOn()...)
	var ready, later []provider.Provider
	signedOut := provider.SignedOut() // revoked or refused its refresh (signed_out.go)
	for _, o := range all {
		c := candidate{p: o, model: bare, rest: o.ID}
		if !accountAllowed(who, &c) {
			continue
		}
		if c.rests() || signedOut.Out(&o) {
			later = append(later, o)
			continue
		}
		ready = append(ready, o)
	}
	return append(ready, later...), bare
}

// alphaSearchOn sends the search to each target in turn — the ChatGPT
// backend on each account, or a provider that searches by itself — the
// next asked when one is refused, limited or fails, and relays the
// answer as it is. It says whether one answered: when none did, nothing
// is written, and the search is magpie's (alphaSearchHere), with why
// returned.
func (s *Server) alphaSearchOn(w http.ResponseWriter, r *http.Request, body []byte, ts []searchTarget) (bool, string) {
	start := time.Now()
	// as written only when every account it may be asked on is set to go
	// unmasked (provider.SkipsRedaction, isee1_1 on Discord); magpie's own
	// search in its place masks its query itself (maskedQuery)
	if len(ts) > 0 && !slices.ContainsFunc(ts, func(t searchTarget) bool { return !t.p.SkipsRedaction() }) {
		return s.alphaSearchAsked(w, r, body, ts, start)
	}
	w, body, unmask, hits, err := redactedHits(r.Context(), w, body)
	defer unmask()
	if err != nil {
		return false, err.Error()
	}
	noteMasked(r, "search", hits, sentOf(hits, body), 0, "openai", ts[0].model)
	noteRulesAlone(r, hits)
	return s.alphaSearchAsked(w, r, body, ts, start)
}

// alphaSearchAsked is alphaSearchOn once body is as it goes.
func (s *Server) alphaSearchAsked(w http.ResponseWriter, r *http.Request, body []byte, ts []searchTarget, start time.Time) (bool, string) {
	var errs []string
	for _, t := range ts {
		on, model := t.p, t.model
		who := on.Name + ": "
		if on.Account != nil {
			who = "OpenAI (" + on.AccountShown(on.Account.User) + "): "
		}
		ctx := on.Via(r.Context())
		// the level Codex may name beside the search, within the calling
		// key's (key_levels.go)
		asked := s.namedWithinKeyLevels(r.Context(), body, on, model)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.url, bytes.NewReader(withModel(asked, model)))
		if err != nil {
			errs = append(errs, who+err.Error())
			continue
		}
		for k, vs := range r.Header {
			if codexHeader(k) {
				req.Header[k] = vs
			}
		}
		if on.Account != nil {
			// the model searched on, as the body names it
			provider.CodexTurnModelHeader(req.Header, req.URL.Path, model)
		}
		if on.Account == nil {
			// a relay is asked as Codex asks it: its originator, and its
			// User-Agent where the provider passes it on
			if o := r.Header.Get("originator"); o != "" {
				req.Header.Set("originator", o)
			}
			req.Header.Set("User-Agent", userAgentFor(on, r.Header.Get("User-Agent")))
			orcaAsTUI(req.Header)
		}
		req.Header.Set("Content-Type", "application/json")
		// a nil body: the search is answered in JSON, not streamed
		if err := on.Sign(ctx, req, provider.Responses, nil); err != nil {
			errs = append(errs, who+err.Error())
			continue
		}
		// a sign-in its vendor revoked isn't sent again (#1793)
		if why, revoked := provider.RevokedSignIn(on.Account, req); revoked {
			errs = append(errs, who+why)
			continue
		}
		res, err := s.client.Do(req)
		if err != nil {
			if r.Context().Err() != nil {
				return true, ""
			}
			errs = append(errs, who+err.Error())
			continue
		}
		noteSignIn(ctx, on.Account, req, res)
		c := Call{Time: start, From: provider.Responses, To: provider.Responses, Model: model, Provider: on.ID,
			Agent: callerOf(r).agent, Via: callerOf(r).via, Kind: "web_search", Status: res.StatusCode}
		if res.StatusCode < 200 || res.StatusCode > 299 {
			msg, _ := io.ReadAll(io.LimitReader(res.Body, 4<<10))
			res.Body.Close()
			errs = append(errs, who+res.Status+": "+strings.TrimSpace(string(msg)))
			c.Millis, c.Error = time.Since(start).Milliseconds(), res.Status
			s.record(c)
			continue
		}
		passHead(w, res.Header, hopHeader)
		w.WriteHeader(res.StatusCode)
		io.Copy(w, res.Body)
		res.Body.Close()
		c.Millis = time.Since(start).Milliseconds()
		s.record(c)
		return true, ""
	}
	return false, strings.Join(errs, "; ")
}

// alphaSearchHere answers a search for a model no ChatGPT account serves:
// its search_query and image_query searched as magpie searches for a
// model that can't, the findings the tool's output. Opening, clicking or
// finding in a page is the ChatGPT backend's alone, and said so.
func (s *Server) alphaSearchHere(w http.ResponseWriter, r *http.Request, q alphaSearchRequest, note string) {
	type query struct {
		text  string
		sites *searchScope
	}
	var all Request // the sites every search is held to
	all.holdSearch(q.Settings.Filters.AllowedDomains, q.Settings.Filters.BlockedDomains)
	if why := all.sitesRefused(); why != "" {
		writeJSON(w, http.StatusOK, alphaSearchReply{Output: note + why})
		return
	}
	var queries []query
	for _, x := range append(q.Commands.SearchQuery, q.Commands.ImageQuery...) {
		text := strings.TrimSpace(x.Q)
		if text == "" {
			continue
		}
		one := query{text: text}
		var own Request
		own.holdSearch(x.Domains, nil)
		if all.WebSearchScoped || own.WebSearchScoped {
			one.sites = scopeHeldTo(bothSites(own.SearchAllowed, all.SearchAllowed), all.SearchBlocked)
		}
		queries = append(queries, one)
	}
	if len(queries) == 0 {
		writeJSON(w, http.StatusOK, alphaSearchReply{Output: note + "magpie can only search the web for " + q.Model + ": give web.run a search_query. Opening, clicking or finding in a page goes to the ChatGPT backend, for a ChatGPT account's model in magpie."})
		return
	}
	if n := len(queries); n > lookupsMost {
		note += fmt.Sprintf("magpie searched for the first %d of these %d queries.\n\n", lookupsMost, n)
		queries = queries[:lookupsMost]
	}
	ctx := withWebAccess(context.WithValue(r.Context(), searchForKey{}, &CallFor{Agent: callerOf(r).agent, Model: q.Model}), q.Settings.ExternalWebAccess)
	ctx = withAdviseFor(ctx, r.Header)
	var said []string
	for _, one := range queries {
		query, ctx := one.text, ctx
		if one.sites != nil {
			ctx = withScope(ctx, one.sites)
		}
		found, _, err := s.webSearch(ctx, query)
		if err != nil {
			if r.Context().Err() != nil {
				return
			}
			log.Printf("web search for %s: %s", q.Model, logWords(err.Error()))
			msg := "magpie couldn't search the web for " + query + ": " + err.Error()
			if errors.Is(err, errNoSearcher) {
				msg += ": add a search API in magpie's Settings → Models → Web search (or magpie search add <api> <key>), or a provider that can search"
			}
			said = append(said, msg)
			continue
		}
		if len(queries) > 1 {
			found = "Search: " + query + "\n" + found
		}
		said = append(said, found)
	}
	writeJSON(w, http.StatusOK, alphaSearchReply{Output: note + strings.Join(said, "\n\n")})
}
