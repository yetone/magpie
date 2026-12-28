package gateway

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/yetone/magpie/internal/access"
)

// A reply tells the agent on this computer how magpie routed it: which of
// the user's providers answered (X-Magpie-Provider), which model of it
// (X-Magpie-Model, a group's member or a fallback's; #822), the route it is
// in (X-Magpie-Route, routeHeader), and when a subscription out of quota is
// back (X-Magpie-Resets-At). A caller the
// gateway is shared with is told none of it: one with a gateway key, or
// from another computer (the LAN, Tailscale, a tunnel, a share). It was
// given models to use, not a view of the owner's subscriptions, and a key
// held to a group or an alias learned from every reply which provider
// and member stood behind it (an X user sharing magpie asked how to take
// the headers off). Another magpie is still told: its Remote magpie
// provider reads them to rest the model that refused (answeredThere), as
// it reads the tier it was sent at (stampTier), and its Routing page the
// route the request is in here (routeHeader). Its User-Agent says so,
// which a key's holder can claim too, so the headers keep a request's
// key from no one who sets out to read them; the default is that nobody
// is shown them by accident.
//
// Nor is it told who the owner is at a vendor, and here another magpie
// isn't either: nothing reads these there. The native route hands a
// vendor's answer back as it came (native.go), and an API key's answer
// names the organization, project or account the key is of: OpenAI's
// Openai-Organization and Openai-Project, Anthropic's
// Anthropic-Organization-Id, the ChatGPT account's id. A caller asked a
// model; who pays for it is the owner's (the X user who asked about the
// headers didn't want a remote caller to see account information).
var (
	routingNotes = []string{providerHeader, modelHeader, resetsHeader, routeHeader}
	ownerNotes   = []string{"Openai-Organization", "Openai-Project", "Anthropic-Organization-Id", "Chatgpt-Account-Id"}
	untoldNotes  = append(append([]string{}, routingNotes...), ownerNotes...)
)

// routingUntold takes routingNotes and ownerNotes off the replies to a
// caller that isn't this computer's own, and only ownerNotes off another
// magpie's. It sits under callerGuard, so the request's key is known, and
// above every route, so no handler's reply keeps them.
func routingUntold(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ownCaller(r) {
			next.ServeHTTP(w, r)
			return
		}
		u := &untoldWriter{ResponseWriter: w, notes: untoldNotes}
		if magpieAsks(r) {
			u.notes = ownerNotes
		}
		r, u.names = untoldNames(r)
		next.ServeHTTP(u, r)
		u.finish()
	})
}

// ownCaller: r is from an agent on this computer with no gateway key. A
// request from another computer is known by what lanGuard, in front of
// every listener, found (sharedWith: it came with a key from the LAN, a
// tunnel or Tailscale), not by its address again here: a request handed
// to Handler without lanGuard (httptest's, at 192.0.2.1) is this
// computer's own.
func ownCaller(r *http.Request) bool {
	return !sharedWith(r) && access.Caller(r.Context()).KeyID == ""
}

// untoldWriter takes notes off the reply's header as it goes out.
type untoldWriter struct {
	http.ResponseWriter
	notes []string
	wrote bool

	// names are those the caller isn't told, nil for one told them all. A
	// refusal's code and body are held till it ends and go out without
	// them (told_names.go).
	names   *hiddenNames
	refused int // the held refusal's status
	held    []byte
	cut     bool // more of it came than is held: each write by itself
}

func (u *untoldWriter) untell() {
	h := u.ResponseWriter.Header()
	for _, k := range u.notes {
		h.Del(k)
	}
}

func (u *untoldWriter) WriteHeader(code int) {
	if u.refused != 0 {
		return
	}
	if u.names != nil && !u.wrote && code >= 400 && plainBody(u.ResponseWriter.Header()) {
		u.refused, u.wrote = code, true
		return
	}
	u.untell()
	if code >= 200 || code == http.StatusSwitchingProtocols {
		u.wrote = true
	}
	u.ResponseWriter.WriteHeader(code)
}

// plainBody says a body under h is read as it is written.
func plainBody(h http.Header) bool {
	enc := h.Get("Content-Encoding")
	return enc == "" || strings.EqualFold(enc, "identity")
}

// finish sends the refusal held, its request answered.
func (u *untoldWriter) finish() {
	if u.refused == 0 || u.cut {
		return
	}
	u.send()
}

func (u *untoldWriter) send() {
	b, h := u.names.body(u.held), u.ResponseWriter.Header()
	switch {
	case h.Get("Content-Length") == "" || len(u.held) == 0:
	case u.cut:
		h.Del("Content-Length")
	default:
		h.Set("Content-Length", strconv.Itoa(len(b)))
	}
	u.untell()
	u.ResponseWriter.WriteHeader(u.refused)
	if u.held = nil; len(b) > 0 {
		_, _ = u.ResponseWriter.Write(b)
	}
}

func (u *untoldWriter) Write(b []byte) (int, error) {
	if u.refused != 0 {
		if u.cut {
			if _, err := u.ResponseWriter.Write(u.names.body(b)); err != nil {
				return 0, err
			}
			return len(b), nil
		}
		if u.held = append(u.held, b...); len(u.held) > refusalMost {
			u.cut = true
			u.send()
		}
		return len(b), nil
	}
	if !u.wrote {
		u.untell()
		u.wrote = true
	}
	return u.ResponseWriter.Write(b)
}

// Flush sends the header first when nothing was written yet, as
// net/http would, so they are taken off before.
func (u *untoldWriter) Flush() {
	if u.refused != 0 && !u.cut {
		return
	}
	if !u.wrote {
		u.untell()
		u.wrote = true
	}
	_ = http.NewResponseController(u.ResponseWriter).Flush()
}

// Unwrap lets http.ResponseController and the websocket's Accept reach
// the connection's own writer (deadlines, Hijack).
func (u *untoldWriter) Unwrap() http.ResponseWriter { return u.ResponseWriter }
