package catalog

import (
	"context"
	"net/http"

	"github.com/yetone/magpie/internal/redirect"
)

type listLimitKey struct{}

// WithListLimited is ctx with limited called with the URL of each request
// for a model list made under it that is answered 429, too many requests,
// also when the list is read elsewhere after it: whoever has more to ask
// of that host leaves it for now (a provider's other keys, #9997).
func WithListLimited(ctx context.Context, limited func(url string)) context.Context {
	return context.WithValue(ctx, listLimitKey{}, limited)
}

// listRefused is the error of a request for a model list answered with
// another status than 200, body b.
func listRefused(ctx context.Context, url string, res *http.Response, b []byte) *ListError {
	if limited, ok := ctx.Value(listLimitKey{}).(func(string)); ok && res.StatusCode == http.StatusTooManyRequests {
		limited(url)
	}
	msg := errorMessage(b)
	// a redirect the key wasn't sent on to (redirect.Keep): where it
	// points is the base URL to set instead
	if to := redirect.Where(res); to != "" {
		msg = "it redirects to " + to + ", where the key isn't sent"
	}
	return &ListError{URL: url, Status: res.StatusCode, StatusText: res.Status, Msg: msg}
}
