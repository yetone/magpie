package gateway

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/gwbudget"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// limitClock is the time a gateway key's limit is checked at: the window
// a request counts in and when its 429 says the key resets. A variable for
// the tests.
var limitClock = time.Now

// remoteKeyLimitHeader marks a 429 as the gateway key's own limit, not a
// provider's: a magpie that uses this one as a remote rests its key on it,
// and only its model on any other refusal (#2077).
const remoteKeyLimitHeader = "X-Magpie-Limit-Reset"

// keyLimited holds a gateway key's requests to its limit (#585, see
// package budget for the rules): one that would go over is refused with a
// 429 before any provider is asked, saying the key, the limit and when it
// resets; one let in holds a reservation until it ends. A realtime
// session's upgrade (a GET) is held as a request is, its reservation for
// as long as the session lasts. A key with a limit
// while plugins/budget is off is refused with a 503, and nothing is sent. Reads, the
// bridge's tool callbacks and counting tokens cost nothing and pass.
//
// A limit of some models (access.Limit.Models) holds a request that names
// one of them here, and its spent ones are put on the request's caller
// (access.Identity.Spent), for every route to leave their models out of
// its candidates: a routing group's request goes on to the others, and
// counting tokens on a spent one is refused as serving it would be.
func keyLimited(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who := access.Caller(r.Context())
		limits := who.Limits()
		if who.Issuer != nil {
			limits = append(slices.Clone(limits), who.Issuer.Limits()...)
		}
		// a realtime session is opened by a GET and spends as a chat does
		rt := realtimeUpgrade(r)
		if !who.Limited() || r.Method != http.MethodPost && !rt || strings.HasPrefix(r.URL.Path, "/_magpie/") || strings.HasPrefix(r.URL.Path, "/mcp/") || r.URL.Path == KeysPath {
			next.ServeHTTP(w, r)
			return
		}
		scoped := slices.ContainsFunc(limits, (*access.Limit).Scoped)
		if strings.HasSuffix(r.URL.Path, "/count_tokens") {
			if scoped {
				r = withSpent(r, who, limitClock())
			}
			next.ServeHTTP(w, r)
			return
		}
		size, model := r.ContentLength, ""
		// a compressed body (#1223) is reserved at its decoded size and model
		costCap := slices.ContainsFunc(limits, func(l *access.Limit) bool { return l.Cost > 0 })
		if rt {
			// no body: the model is named in the query
			size, model = 0, strings.TrimSpace(r.URL.Query().Get("model"))
		} else if enc := r.Header.Get("Content-Encoding"); costCap || scoped || size < 0 || (enc != "" && !strings.EqualFold(enc, "identity")) {
			// a turn on Codex's own path reads to its own limit (codexBackend)
			var most int64
			if strings.HasPrefix(r.URL.Path, CodexPath+"/") {
				most = codexBodyLimit()
			}
			b, status, err := readBoundedRequestBody(w, r, requestLimits{body: most})
			if err != nil {
				writeError(w, protoOfPath(r.URL.Path), status, err.Error())
				return
			}
			r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(b)), int64(len(b))
			size, model = int64(len(b)), budget.ModelOf(b)
		}
		// a Gemini call names its model in its path, not its body: held
		// at that model's price, and to a limit of it (#8933)
		if m, ok := geminiPathModel(r.URL.Path); ok && model == "" {
			model = m
		}
		// before it is looked up for its price, and that kept by its name
		if err := nameFits(model); err != nil {
			writeError(w, protoOfPath(r.URL.Path), http.StatusBadRequest, err.Error())
			return
		}
		now := limitClock()
		if scoped {
			// before the request's own reservation, which would count it
			// spent on the model it holds
			r = withSpent(r, who, now)
		}
		release, err := reserveFor(who, size, model, now)
		if err != nil {
			status, errType := http.StatusServiceUnavailable, "gateway_key_limit_off"
			var refused gwbudget.Refusal
			if errors.As(err, &refused) {
				status, errType = http.StatusTooManyRequests, "gateway_key_limit"
				w.Header().Set("Retry-After", strconv.Itoa(refused.RetryAfter(now)))
				// a limit of some models rests a remote's model, not its key
				if b, ok := refused.(*budget.Refusal); !ok || len(b.Models) == 0 {
					w.Header().Set(remoteKeyLimitHeader, refused.ResetAt().Format(time.RFC3339))
				}
			}
			// the Anthropic and OpenAI SDKs would otherwise retry a 429 or 503
			w.Header().Set("X-Should-Retry", "false")
			writeError(w, protoOfPath(r.URL.Path), status, err.Error())
			keyTurnedAway(r, now, model, status, errType, err.Error())
			return
		}
		defer release()
		next.ServeHTTP(w, r)
	})
}

// keyTurnedAway writes the usage row of a request its key's limit turned
// away. Not inlined, for its row's 1 KB not to be on the stack of every
// request that passes.
//
//go:noinline
func keyTurnedAway(r *http.Request, at time.Time, model string, status int, errType, msg string) {
	c := callerOf(r)
	appendUsage(r, usage.Record{Time: at, Agent: c.agent, Via: c.via, Requested: model, Status: status, Rejected: true,
		Error: msg, ErrType: errType, Endpoint: r.URL.Path, Session: sessionOf(r.Header), NativeSession: nativeSessionOf(r.Header)})
}

// withSpent is r with its caller's spent limits of some models on it
// (access.Identity.Spent), as the limiter serving who tells them; r as it
// is when none serves (a request it holds is refused by reserveFor).
func withSpent(r *http.Request, who access.Identity, now time.Time) *http.Request {
	l, err := gwbudget.Limiting(who)
	if err != nil || l == nil {
		return r
	}
	sp, ok := l.(gwbudget.Spender)
	if !ok {
		return r
	}
	if who.Spent = sp.Spent(who, now); len(who.Spent) == 0 {
		return r
	}
	return r.WithContext(access.WithIdentity(r.Context(), who))
}

// reserveFor holds a request of who's to its key's limits through the
// gateway's budget point (gwbudget): its release, or why it isn't let in,
// a gwbudget.Refusal or, for a key held to a limit while no limiter serves
// it, gwbudget.ErrUnlimited. A request without a limit is let in as it is.
func reserveFor(who access.Identity, size int64, model string, now time.Time) (release func(), err error) {
	l, err := gwbudget.Limiting(who)
	if err != nil {
		return nil, err
	}
	if l == nil {
		return func() {}, nil
	}
	release, refused := l.Reserve(who, size, model, now)
	if refused != nil {
		return nil, refused
	}
	return release, nil
}

// geminiPathModel is the model of a call to /v1beta/models/{model}:{method},
// as gemini reads it: up to the last colon, since a model's id may hold one
// (an ollama tag) and a method never does.
func geminiPathModel(path string) (string, bool) {
	call, ok := strings.CutPrefix(path, "/v1beta/models/")
	if !ok {
		return "", false
	}
	i := strings.LastIndex(call, ":")
	if i <= 0 {
		return "", false
	}
	return call[:i], true
}

// protoOfPath is the API a path is of, for an error said its way.
func protoOfPath(path string) provider.Protocol {
	switch {
	case strings.HasSuffix(path, "/messages"):
		return provider.Anthropic
	case strings.HasPrefix(path, "/v1beta/"):
		return provider.Gemini
	case strings.HasSuffix(path, "/responses"), strings.HasSuffix(path, "/responses/compact"):
		return provider.Responses
	}
	return provider.Chat
}

// keyLimit answers GET /v1/magpie/limit: the calling gateway key's limit,
// what it has used and when it resets; {"limited":false} for a key with
// none or a request without one. "limits" is each of a key's limits
// (#2227), and "limit" the one holding it most (budget.Binding), which is
// what a magpie from before them reads.
//
// A key held to a budget, models or accounts is told so as well, so this
// agrees with the quotas and the status line (steven_4422: a key held to
// Claude's models read {"limited":false} here and 403 gateway_key_held
// there): "heldTo" what holds it ("budget", "models", "accounts"),
// "models" the models it may use, and "quotas" whether it is told any
// quota, with "quotaProviders" the providers it is told those of
// (scopeQuotas). An account is not named: a key its owner tells no quota
// is told no account either. A key held to nothing has none of these.
// "mcp" is the MCP servers and tools a key may use, when its owner chose
// some. "full" says the caller may use all of this magpie (fullCaller).
func (s *Server) keyLimit(w http.ResponseWriter, r *http.Request) {
	// the key's own hold, not its agent's choice of account (#8635)
	who := access.Caller(r.Context()).BeforeAgent()
	out := map[string]any{"limited": false, "key": who.KeyName}
	if fullCaller(r, who) {
		out["full"] = true
	}
	if heldKey(who) {
		var heldTo []string
		if who.Limited() {
			heldTo = append(heldTo, "budget")
		}
		if len(who.Models) > 0 && !who.AccountModels {
			heldTo = append(heldTo, "models")
		}
		if len(who.Accounts) > 0 {
			heldTo = append(heldTo, "accounts")
		}
		out["heldTo"], out["quotas"] = heldTo, who.Quotas
		if len(who.Models) > 0 {
			out["models"] = who.Models
		}
		if who.Quotas {
			out["quotaProviders"] = newQuotaScope(who, provider.Catalog()).providers()
		}
	}
	// an issued key is held to the limits of the key it was issued under
	// too, which count every key issued under it: "issuerLimits"
	var issuerLimits []budget.Status
	if who.KeyID != "" && who.Issuer != nil && len(who.Issuer.Limits()) > 0 {
		issuerLimits = forHolder(budget.All(access.Key{ID: who.Issuer.KeyID, Name: who.Issuer.KeyName, Limit: who.Issuer.Limit, More: who.Issuer.More}, limitClock()))
		out["issuerLimits"] = issuerLimits
	}
	// "mcp", the MCP servers and tools a key is held to (access.Key.MCP)
	if who.KeyID != "" && len(who.MCP) > 0 {
		out["mcp"] = who.MCP
	}
	if !who.Expires.IsZero() {
		out["expires"] = who.Expires
	}
	// "maxConcurrency", how many of its requests may be in flight at once
	// (key_slots.go), and its issuer's; "noQueue" when one past it is
	// turned away at once rather than wait
	if who.KeyID != "" && who.MaxConcurrency > 0 {
		out["maxConcurrency"] = who.MaxConcurrency
		if who.NoQueue {
			out["noQueue"] = true
		}
	}
	if who.KeyID != "" && who.Issuer != nil && who.Issuer.MaxConcurrency > 0 {
		out["issuerMaxConcurrency"] = who.Issuer.MaxConcurrency
		if who.Issuer.NoQueue {
			out["issuerNoQueue"] = true
		}
	}
	// "maxSessions", how many of its conversations may be active at once
	// (session_cap.go), and its issuer's
	if who.KeyID != "" && who.MaxSessions > 0 {
		out["maxSessions"] = who.MaxSessions
	}
	if who.KeyID != "" && who.Issuer != nil && who.Issuer.MaxSessions > 0 {
		out["issuerMaxSessions"] = who.Issuer.MaxSessions
	}
	// "skydive", how many minutes a day its Skydive sessions may go on
	// (skydive_time.go), and its issuer's; "usedSeconds" is left out when
	// it can't be read
	if s := skydiveToday(&who); s != nil {
		out["skydive"] = s
	}
	if s := skydiveToday(who.Issuer); s != nil {
		out["issuerSkydive"] = s
	}
	if !who.Limited() {
		writeJSON(w, 200, out)
		return
	}
	var all []budget.Status
	if len(who.Limits()) > 0 {
		all = forHolder(budget.All(access.Key{ID: who.KeyID, Name: who.KeyName, Limit: who.Limit, More: who.More}, limitClock()))
	}
	for _, st := range issuerLimits {
		st.Issuer = true
		all = append(all, st)
	}
	out["limited"], out["limit"], out["limits"] = true, budget.Binding(all), all
	writeJSON(w, 200, out)
}

// forHolder is limits as the key's holder, who may be someone else on the
// network, is told them, at /v1/magpie/me too: an "account" limit says its
// window and not whose, the account being the owner's subscription, often
// an email (#8362), and a usage log that can't be read isn't said where.
func forHolder(limits []budget.Status) []budget.Status {
	for i := range limits {
		limits[i].Account, limits[i].UnreadFile = "", nil
		if limits[i].Unread != "" {
			limits[i].Unread = usage.LogUnreadable
		}
	}
	return limits
}

// fullCaller: the caller may use all of this magpie, as its owner does:
// this computer with no key, or a key held to no budget, model, account
// or MCP server, neither read-only nor the Magpie Browser extension's,
// not issued under another, never expiring and with no cap on requests or
// conversations at once, while magpie is shared. Another magpie adding this one as its
// Remote magpie with such a key takes its MCP servers, skills and prompts
// too (library.AddedRemote; starballl on X: a hub's, set up once there);
// a key held to anything was made to give someone a part, and is not.
func fullCaller(r *http.Request, who access.Identity) bool {
	if who.KeyID == "" {
		return local(r)
	}
	return (local(r) || sharedWith(r)) && wholeKey(who)
}

// wholeKey: who's key is held to nothing (fullCaller), so it is the
// owner's own to use.
func wholeKey(who access.Identity) bool {
	return !heldKey(who) && len(who.MCP) == 0 && !who.ReadOnly && !who.Browser &&
		who.Issuer == nil && who.Expires.IsZero() && who.MaxConcurrency == 0 && who.MaxSessions == 0
}

// refuseLent answers 403 to a key that isn't the owner's own to act with,
// where what is asked can't be taken back or replaces this magpie: one held
// to a budget, models or accounts (heldKey), and a short-lived one
// (access.IssueKey), made for one agent or one CI job, whatever else it is
// held to. So does access: such a key never holds a right to manage magpie
// (adminOf). what says what the key doesn't do; it says whether it did.
func refuseLent(w http.ResponseWriter, r *http.Request, what string) bool {
	who := access.Caller(r.Context())
	why := "held to a budget, models or accounts"
	if !heldKey(who) {
		if who.Issuer == nil && who.Expires.IsZero() {
			return false
		}
		why = "a short-lived one, made for one agent or one job"
	}
	writeJSON(w, http.StatusForbidden, map[string]any{"error": map[string]any{
		"message": "this gateway key is " + why + ", so it " + what + ": use a key with full access",
		"type":    "permission_error", "code": provider.KeyHeldCode}})
	return true
}

// ownersClient: what this caller's client says of itself may stand for the
// owner's. It is one with no key, let on as this computer is, or with a key
// held to nothing. A client on a key made to give someone a part says what
// its holder likes: the version of Codex it named went out in every request
// of the owner's ChatGPT accounts until magpie was restarted.
func ownersClient(who access.Identity) bool {
	return who.KeyID == "" || wholeKey(who)
}
