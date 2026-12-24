package gateway

import (
	"context"
	"net/http"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/masking"
)

// lateMask is how a request serve has masked, or was told not to, takes
// what magpie adds to it afterwards: an image's description, an advisor's
// advice, a web search's findings, a page read. Each comes from an ask of
// magpie's own, whose answer has its values put back (an email covered in
// the picture, a password the advisor was asked about), or from the web,
// and goes on to the request's own vendor, which was sent placeholders.
type lateMask struct {
	whole  bool            // the user set where it goes to go unmasked
	route  string          // where it goes (maskedRoute), "" when not known
	caller access.Identity // whose it is: a key has its own say (maskingFor)

	mu   sync.Mutex
	hits maskHits // what was masked in what was added
}

type lateMaskKey struct{}

// withLateMask is r with l for what is added to it (lateMasked), as r's
// caller is masked. Each serve sets its own, so an ask of magpie's own
// never takes the outer request's.
func withLateMask(r *http.Request, l *lateMask) *http.Request {
	l.caller = access.Caller(r.Context())
	return r.WithContext(context.WithValue(r.Context(), lateMaskKey{}, l))
}

// lateMaskOf is ctx's request's lateMask, nil when serve set none.
func lateMaskOf(ctx context.Context) *lateMask {
	l, _ := ctx.Value(lateMaskKey{}).(*lateMask)
	return l
}

// lateMasked is s, a text magpie adds to ctx's request, masked as the
// request was: a value has one placeholder, so one the request already had
// goes as the same one, and the next turn, whose history has s in it, is
// masked to the same words. A ctx with no lateMask masks as its caller's
// settings say. It fails closed: s isn't to be added on an error, which
// is a maskBlocked for a value the user set to hold a request back.
func lateMasked(ctx context.Context, s string) (string, error) {
	if strings.TrimSpace(s) == "" {
		return s, nil
	}
	l := lateMaskOf(ctx)
	if l != nil {
		if l.whole {
			return s, nil
		}
		ctx = masking.WithRoute(access.WithIdentity(ctx, l.caller), l.route)
	}
	_, masked, h, err := maskTextHits(ctx, s)
	if err != nil {
		return "", err
	}
	if l != nil {
		l.mu.Lock()
		l.hits.add(h)
		l.mu.Unlock()
	}
	return masked, nil
}

// lateMaskedResult is res, a tool's result magpie answers its model with,
// its text masked. One that can't be masked is an error that says no more
// than that: why (maskBlocked) has the value's first characters in it.
func lateMaskedResult(ctx context.Context, res Part) Part {
	s, err := lateMasked(ctx, res.Text)
	if err != nil {
		res.Text, res.IsError = lateHeldBack, true
		return res
	}
	res.Text = s
	return res
}

// lateHeldBack answers a tool call whose result can't go to the model.
const lateHeldBack = "The result was held back by the user's privacy settings. Go on without it."

// take is what was masked since it was last taken.
func (l *lateMask) take() maskHits {
	l.mu.Lock()
	defer l.mu.Unlock()
	h := l.hits
	l.hits = maskHits{}
	return h
}

// any says something was masked and not taken.
func (l *lateMask) any() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.hits.n > 0
}

// lateWriter is w putting back the values of what is masked late in a
// request that came masked by another magpie, whose own values that magpie
// puts back: w itself, and nothing to do at the end, where nothing masks.
func lateWriter(ctx context.Context, w http.ResponseWriter) (http.ResponseWriter, func()) {
	_, m, err := maskingFor(ctx)
	if m == nil || err != nil {
		return w, func() {}
	}
	return m.Writer(w)
}
