package gateway

import (
	"cmp"
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// A request passed on to another computer's magpie (a Remote magpie
// provider) goes as magpie's own, with magpie's User-Agent and the other
// magpie's key, so that magpie knew it only as "magpie" (Jorben on Discord).
// It now names the agent it came from (AgentHeader) and the computer
// (ViaHeader), and the other magpie keeps them in its usage, as "Claude
// Code · via <computer>". They are a label and nothing more: what magpie
// does with the request — the models an agent is shown, its stand-ins, a
// routing group's rules — still goes by who sent it, and they are taken
// only from a magpie's request (its User-Agent), one a client on the
// network could send only with the key anyway, and could name itself any
// agent by its User-Agent as well. No vendor is ever sent them: they come
// off every request as it arrives, and go on only to a remote magpie.
const (
	AgentHeader = "X-Magpie-Agent"
	ViaHeader   = "X-Magpie-Via"
	// ViaIDHeader is the stable usage.Computer id of the magpie that
	// originated the forwarded request (#10790), so the serving magpie can
	// deduplicate synced usage even when the sender's display name was set
	// by hand or Via fell back to the caller's IP address.
	ViaIDHeader = "X-Magpie-Via-ID"
	// HopsHeader is how many magpies a request was passed on through
	// before it came here. Two magpies each the other's remote (cdredfox
	// on Discord), or one that is its own (a Remote magpie provider sync
	// brought to the computer it names, hanslin1666), could pass a request
	// round and round, masked again on each pass: one passed on through
	// catalog.MaxVia magpies is answered 508 Loop Detected instead.
	HopsHeader = "X-Magpie-Hops"
	// ClientUAHeader is the User-Agent the agent sent, on a request
	// passed on to a remote magpie as magpie's own: that magpie sends its
	// key+URL providers the agent's, as this one would have (nb5p on
	// Discord). Taken, like AgentHeader, only from a magpie's request.
	ClientUAHeader = "X-Magpie-User-Agent"
	// ClaudeCacheTTLHeader is how long the prompt cache of a Claude Code
	// request is to be kept, as the user of the computer Claude Code runs
	// on picked it: "5m", "1h", or "default" for no pick. Claude Code
	// marks a five-minute cache with no ttl, picked or not, so the other
	// magpie's Claude relay can't tell a pick from its marks
	// (claudeTTLOf, runTTLFor; linkaww). Taken only from a magpie's
	// request.
	ClaudeCacheTTLHeader = "X-Magpie-Claude-Cache-TTL"
	// MaskedAsHeader says the magpie that passed a request on masked it
	// already, by the settings masking.Fingerprint names: this one masks
	// it again only when its own differ (maskedBefore). Taken only from a
	// magpie's request.
	MaskedAsHeader = "X-Magpie-Masked-As"
	// ViaChainHeader is the computers a request came through before it
	// reached this one, comma-separated: the agent's first (ViaHeader's),
	// then each magpie that passed it on. A plugin is told them
	// (tellCaller). A magpie that sends only ViaHeader is taken as a chain
	// of that one. Taken only from a magpie's request.
	ViaChainHeader = "X-Magpie-Via-Chain"
)

// caller is who a request is recorded as: its agent, and the computer it
// was passed on from, "" for this one. session and native are the session
// the caller named (sessionOf's X-Magpie-Session, and the agent's own
// header nativeSessionOf takes, by its name), passed on to a remote magpie
// with the request (#672).
type caller struct {
	agent, via, viaID string
	session           string
	native            [2]string // header, value
	// compact is DSH's compaction mark as it came, passed on with the
	// session so the other magpie records the call as one (#2505)
	compact string
	// ua is the User-Agent the request came with, as it came: the one a
	// provider that passes the agent's on is sent (userAgentFor). From
	// another magpie, the agent's it named (ClientUAHeader), relayed true.
	ua      string
	relayed bool
	// keepTurn: another magpie asked that its Responses turn be kept
	// though it says store false (KeepTurnHeader, remote_delta.go)
	keepTurn bool
	// hops: the magpies the request was passed on through before this
	// one (HopsHeader)
	hops int
	// cacheTTL is the Claude Code cache lifetime another magpie named
	// (ClaudeCacheTTLHeader); claudeHere, that the request is Claude
	// Code's on this computer, whose user's pick is read here
	// (claudeTTLOf)
	cacheTTL   string
	claudeHere bool
	// maskedAs: the magpie that passed it on masked it by the settings
	// this fingerprint names (MaskedAsHeader)
	maskedAs string
	// chain: the computers the request came through before this one, via
	// first (ViaChainHeader); none for this computer's own
	chain []string
	// selves: the magpies the request was passed on through, by their
	// catalog.Self, the one that sent it here last; of a model list, the
	// magpie asking for it (provider.SelvesHeader, remote_loop.go)
	selves []string
	// elsewhere: the agent is on another computer (agentElsewhere), and
	// so is the folder it names
	elsewhere bool
	// api: the API the agent speaks, as the magpie that passed the request
	// on named it (provider.CallerAPIHeader), "" when none did
	// (withClientAPI)
	api provider.Protocol
}

// agentElsewhere: the agent r is from works on another computer, c what
// its headers say of it. r's connection was made there, or came through a
// proxy or tunnel (ownComputer), or a magpie on another computer passed it
// on, over a forwarded port too. A second magpie on this computer that
// shares its settings is this computer's.
func agentElsewhere(r *http.Request, c caller) bool {
	if !ownComputer(r) {
		return true
	}
	if c.via == "" {
		return false
	}
	id, _ := usage.Computer()
	return c.viaID != id
}

type callerCtx struct{}

// remoteHeld holds a request another magpie sent to the accounts of this
// magpie's that the request is held to there (provider.RemoteHeldHeader,
// equinox0253 on Discord: B's key for one of A's ChatGPT accounts), on
// top of the key this magpie knows it by: access.Identity.HeldByRemote,
// which only narrows, so a header anyone sends can take nothing more
// than the key allows. Every route that picks an account asks that one
// identity, as it asks a routing group's or an agent's hold. The reply
// says it held (provider.RemoteHoldsHeader): a magpie from before says
// nothing, and the one asking sends it no request so held.
func remoteHeld(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		vs := r.Header.Values(provider.RemoteHeldHeader)
		if len(vs) == 0 {
			next.ServeHTTP(w, r)
			return
		}
		r.Header.Del(provider.RemoteHeldHeader)
		w.Header().Set(provider.RemoteHoldsHeader, "1")
		var entries []string
		for _, v := range vs {
			for _, a := range strings.Split(v, ",") {
				if a = strings.TrimSpace(a); a != "" && a != provider.RemoteHoldsAsk {
					entries = append(entries, a)
				}
			}
		}
		if len(entries) == 0 {
			next.ServeHTTP(w, r)
			return
		}
		who := access.Caller(r.Context()).HeldByRemote(entries)
		next.ServeHTTP(w, r.WithContext(access.WithIdentity(r.Context(), who)))
	})
}

// passOnHold puts on req, a request to the Remote magpie p, the accounts
// of p's own ctx's caller is held to (access.Identity.RemoteHeld), for p
// to hold it to them (remoteHeld there), and takes off any it carried.
// It fails, and nothing may be sent, when the caller is held to some of
// p's accounts and p hasn't said it holds a request to them: a magpie
// from before would serve the request on any account its key allows.
func passOnHold(ctx context.Context, req *http.Request, p provider.Provider) error {
	req.Header.Del(provider.RemoteHeldHeader)
	held, ok := access.Caller(ctx).RemoteHeld(p.ID)
	if !ok {
		return nil
	}
	if !provider.RemoteHolds(ctx, p) {
		name := cmp.Or(p.Name, p.ID)
		return fmt.Errorf("this request is held to some of %s's own accounts, and %s hasn't said it holds a request to them (a magpie from before, or not reached): update magpie there", name, name)
	}
	req.Header.Set(provider.RemoteHeldHeader, strings.Join(held, ","))
	return nil
}

// withCaller notes on each request who it is recorded as, and takes the
// headers that said so off it.
func withCaller(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := callerFrom(r)
		if cameBack(c.selves) {
			writeError(w, protoOfPath(r.URL.Path), http.StatusLoopDetected, cameBackError)
			return
		}
		if c.hops >= catalog.MaxVia {
			writeError(w, protoOfPath(r.URL.Path), http.StatusLoopDetected, "this request went round magpies that are each other's Remote magpie "+strconv.Itoa(c.hops)+" times: on one of them, turn off or remove the Remote magpie provider that points back")
			return
		}
		ctx := context.WithValue(r.Context(), callerCtx{}, c)
		if searchingFrom(r) {
			// another magpie's search: only the model itself searches
			ctx = context.WithValue(ctx, searchingKey{}, true)
		}
		r.Header.Del(AgentHeader)
		r.Header.Del(ViaHeader)
		r.Header.Del(ViaIDHeader)
		r.Header.Del(SearchingHeader)
		r.Header.Del(KeepTurnHeader)
		r.Header.Del(HopsHeader)
		r.Header.Del(ClientUAHeader)
		r.Header.Del(ClaudeCacheTTLHeader)
		r.Header.Del(MaskedAsHeader)
		r.Header.Del(ViaChainHeader)
		r.Header.Del(provider.SelvesHeader)
		r.Header.Del(provider.CallerAPIHeader)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// callerFrom reads who r is recorded as from its headers, before withCaller
// takes magpie's own off: the one rule for every place that names a
// request's agent (usage, sessions, the routing trace, the masking log,
// the requests in flight), so another magpie's request is shown as the
// agent that made it there, never as "magpie" (linkaww on Discord: the
// masking log named magpie where usage named Pi).
func callerFrom(r *http.Request) caller {
	c := caller{agent: agentOf(r), session: boundedSession(r.Header.Get(SessionHeader)), ua: r.Header.Get("User-Agent")}
	if dshCompacts(r.Header) {
		c.compact = boundedSession(r.Header.Get(dshCompactHeader))
	}
	for _, h := range sessionHeaders {
		if v := boundedSession(sessionIn(r.Header, h)); v != "" {
			c.native = [2]string{h, v}
			break
		}
	}
	c.keepTurn = keepTurnAsks(r)
	if magpieAsks(r) || r.Header.Get(provider.DrawersHeader) != "" {
		// a magpie's request, or its model list (asked as "magpie", with
		// provider.listHeaders): either can only take away from what it
		// is given here
		c.selves = selvesOf(r.Header.Get(provider.SelvesHeader))
	}
	if magpieAsks(r) {
		if n, err := strconv.Atoi(strings.TrimSpace(r.Header.Get(HopsHeader))); err == nil && n > 0 {
			c.hops = min(n, 1<<20)
		}
		if v := r.Header.Get(ClientUAHeader); v != "" && len(v) <= 1024 && !magpiesOwn(v) {
			c.ua, c.relayed = v, true
		}
		switch v := r.Header.Get(ClaudeCacheTTLHeader); v {
		case "5m", "1h", "default":
			c.cacheTTL = v
		}
		if v := strings.TrimSpace(r.Header.Get(MaskedAsHeader)); len(v) <= 128 {
			c.maskedAs = v
		}
		c.api = protocolNamed(r.Header.Get(provider.CallerAPIHeader))
		if a := label(r.Header.Get(AgentHeader)); a != "" {
			c.agent = usage.AgentOf(a)
			c.via = label(r.Header.Get(ViaHeader))
			if c.via == "" {
				c.via, _, _ = net.SplitHostPort(r.RemoteAddr)
			}
			if id := strings.ToLower(strings.TrimSpace(r.Header.Get(ViaIDHeader))); usage.ValidComputer(id) {
				c.viaID = id
			}
			c.chain = chainOf(r.Header.Get(ViaChainHeader), c.via)
		}
	} else {
		// Claude Code, known by its token or its User-Agent; Claude
		// Desktop's keeps a settings.json of its own
		c.claudeHere = (c.agent == "claude" || fromClaudeCode(r.Header)) && c.agent != "claude-desktop" && local(r)
	}
	c.elsewhere = agentElsewhere(r, c)
	return c
}

// chainOf is the computers a ViaChainHeader names, when it is a fit one
// beginning at via (the agent's computer); else via alone, as an older
// magpie says no more.
func chainOf(v, via string) []string {
	if via == "" {
		return nil
	}
	var chain []string
	for p := range strings.SplitSeq(v, ",") {
		if p = label(p); p == "" || len(chain) == catalog.MaxVia {
			chain = nil
			break
		}
		chain = append(chain, p)
	}
	if len(chain) == 0 || chain[0] != via {
		return []string{via}
	}
	return chain
}

// claudeTTLOf is how long the prompt cache of c's request is to be kept,
// as the user of the computer its Claude Code runs on picked it: "5m",
// "1h", "default" for no pick, "" when unknown (not Claude Code's, from
// a magpie that didn't say, or Claude Code's settings.json unreadable).
// Claude Code on this computer: this computer's pick, as claudeRunTTL
// reads it.
func claudeTTLOf(c caller) string {
	if c.cacheTTL == "" && c.agent == "claude-desktop" {
		// Claude Desktop reaches magpie with a gateway key, which Claude
		// Code takes for an API key and marks five minutes with no ttl
		// (its docs: automatic is 1 hour on a subscription, 5 minutes on an
		// API key), though magpie's run is on a subscription. Its marks
		// can't say a pick, so none is read from them: the run keeps
		// Claude Code's own default (DIYgod on X)
		return "default"
	}
	if c.cacheTTL != "" || !c.claudeHere {
		return c.cacheTTL
	}
	if !claudeSettingsKnown() {
		return ""
	}
	if ttl := claudePickedTTL(os.Environ()); ttl != "" {
		return ttl
	}
	return "default"
}

// callerOf is who the request is recorded as.
func callerOf(r *http.Request) caller {
	if c, ok := r.Context().Value(callerCtx{}).(caller); ok {
		return c
	}
	c := caller{agent: agentOf(r)}
	c.elsewhere = agentElsewhere(r, c)
	return c
}

// ruleAgentOf is the agent a group's rules (pause, send-to, agents=)
// match r by: for a request another magpie passed on, the agent it was
// for there, as usage records it, not "magpie", the one that sent it
// here (#8885); for any other, and for magpie's own ask made for it
// (search, vision, the router, which keep its context), the agent that
// sent it (agentOf), as before.
func ruleAgentOf(r *http.Request) string {
	if c := callerOf(r); c.via != "" && c.agent != "" && !ownAsked(r) {
		return c.agent
	}
	return agentOf(r)
}

// label is a header's name for an agent or a computer, if it is a fit one
// to show: short, one word of printable characters.
func label(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || len(v) > 64 || strings.IndexFunc(v, func(r rune) bool { return !unicode.IsPrint(r) || unicode.IsSpace(r) }) >= 0 {
		return ""
	}
	return v
}

// boundedSession is a session header's value as magpie keeps it: trimmed,
// at most 128 bytes, as sessionOf takes it.
func boundedSession(v string) string {
	v = strings.TrimSpace(v)
	return v[:min(len(v), 128)]
}

// passOnCaller names, on a request to a remote magpie, the agent it is for
// and the computer it comes from: the one it was passed on from, else this.
// The session the caller named goes on too, as it named it — magpie's
// X-Magpie-Session and the agent's own header (session_id, …) — so the
// other magpie records the call under it and keeps a conversation on its
// account by it rather than by its first message (#672). Only a remote
// magpie is sent them; a vendor never is. It is asked, too, to name the
// vendor's model in its reply, as it did before a reply named the model
// asked for: this magpie records what served the call from it (served,
// swapped, routed; TestRemoteMagpieGroupNotSwapped), and gives its own
// agent the name it asked for itself.
func passOnCaller(ctx context.Context, req *http.Request) {
	req.Header.Set(responseModelHeader, "vendor")
	if keepTurnAsked(ctx) {
		// the turn kept though it says store false (remote_delta.go)
		req.Header.Set(KeepTurnHeader, magpieUA())
	}
	c, ok := ctx.Value(callerCtx{}).(caller)
	req.Header.Set(HopsHeader, strconv.Itoa(c.hops+1))
	// the magpies it came through, and this one, for the remote to leave
	// out a way back to any of them (remote_loop.go)
	req.Header.Set(provider.SelvesHeader, strings.Join(append(slices.Clip(c.selves), catalog.Self()), ","))
	req.Header.Del(MaskedAsHeader)
	if fp := maskedAsOf(ctx); fp != "" {
		// masked here already: the other magpie, masking by the same
		// settings, doesn't again
		req.Header.Set(MaskedAsHeader, fp)
	}
	req.Header.Del(provider.CallerAPIHeader)
	if api := clientAPI(ctx); api != "" {
		// the API the agent speaks, for a plugin there (withClientAPI)
		req.Header.Set(provider.CallerAPIHeader, string(api))
	}
	if !ok {
		return
	}
	if c.session != "" {
		req.Header.Set(SessionHeader, c.session)
	}
	if c.native[0] != "" {
		req.Header.Set(c.native[0], c.native[1])
	}
	if c.compact != "" {
		req.Header.Set(dshCompactHeader, c.compact)
	}
	if v := claudeTTLOf(c); v != "" {
		req.Header.Set(ClaudeCacheTTLHeader, v)
	}

	if c.agent == "" {
		return
	}
	req.Header.Set(AgentHeader, c.agent)
	var selfID, selfName string
	if c.via == "" || hostName() == "" {
		selfID, selfName = usage.Computer()
	}
	viaID := c.viaID
	if viaID == "" && c.via == "" {
		viaID = selfID
	}
	if viaID != "" {
		req.Header.Set(ViaIDHeader, viaID)
	}
	chain := c.chain
	if h := cmp.Or(hostName(), label(selfName)); h != "" {
		chain = append(slices.Clip(chain), h)
	}
	if c.via == "" && len(chain) > 0 {
		c.via = chain[0]
	}
	if c.via != "" {
		req.Header.Set(ViaHeader, c.via)
	}
	if len(chain) > 0 {
		req.Header.Set(ViaChainHeader, strings.Join(chain, ","))
	}
}

// hostName is this computer's name as people know it (MacBook-Pro, not
// MacBook-Pro.local).
var hostName = sync.OnceValue(func() string {
	h, _ := os.Hostname()
	h, _, _ = strings.Cut(h, ".")
	return label(h)
})
