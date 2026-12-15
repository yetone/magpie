package provider

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"time"

	"github.com/yetone/magpie/internal/netproxy"
)

// An account's own read (accountJSON: a ChatGPT account's usage and its
// rate-limit resets, the ChatGPT app's twin list, Command Code's plan) is
// one GET, tried twice when the way to the vendor fails under it.
//
// Every ChatGPT account's read goes to the one backend host over
// HTTP/1.1 (codexBackend), whose transport keeps two idle connections to
// it. HTTP/2's connections are pinged (netproxy.HTTP2Health); HTTP/1.1
// has nothing that finds an idle one whose path died while it sat in the
// pool (a proxy's way out gone, a NAT forgetting the flow), and Go hands
// it to the next request, which then waited the read's whole 20 seconds
// for an answer that never came. Go tries a request again on its own only
// when it went out on a connection used before and nothing came back; one
// dropped as it was dialled (a proxy turning one of a burst away) failed
// at once. With many accounts read at once, a few of them said they
// couldn't reach ChatGPT while the others read, a refresh read them, and
// a minute later it happened again (蛋仔 on Discord, 12-14).
//
// So a try waits accountTry for its answer to begin, and a try the way
// failed under (a transport error, not the vendor's answer, not the
// caller's own time running out) is made once more after a short pause,
// on a connection dialled for it alone (netproxy.Fresh), never the pool's
// next one. A read that fails again is told as the second try failed.

// accountTry is how long one try waits for its answer to begin. Two tries
// and the pause between fit in a read's subscriptionTimeout; the backend
// answers a usage read in about a second.
var accountTry = 8 * time.Second

// accountRetryPause is the pause before the second try, up to twice it
// with jitter, so accounts failed in one burst don't dial again as one.
var accountRetryPause = 250 * time.Millisecond

// accountGet sends an account's GET to url with token and headers, and
// gives the answer, whatever its status, or the second try's error.
func accountGet(ctx context.Context, url, token string, headers map[string]string) (*http.Response, error) {
	res, err := accountTryGet(ctx, url, token, headers)
	if err == nil || !wayFailed(ctx, err) {
		return res, err
	}
	pause := accountRetryPause + rand.N(accountRetryPause+1)
	select {
	case <-time.After(pause):
	case <-ctx.Done():
		return nil, err
	}
	return accountTryGet(netproxy.Fresh(ctx), url, token, headers)
}

// accountTryGet is one try: its answer, read under ctx, or why none came
// within accountTry.
func accountTryGet(ctx context.Context, url, token string, headers map[string]string) (*http.Response, error) {
	tctx, cancel := context.WithCancelCause(ctx)
	wait := accountTry
	stall := time.AfterFunc(wait, func() { cancel(fmt.Errorf("no answer within %s, timed out", wait)) })
	req, err := http.NewRequestWithContext(tctx, http.MethodGet, url, nil)
	if err != nil {
		stall.Stop()
		cancel(nil)
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := Keyed(http.DefaultClient).Do(req)
	stall.Stop() // the answer began: its body is read under ctx alone
	if err != nil {
		cancel(nil)
		return nil, err
	}
	res.Body = &cancelOnClose{ReadCloser: res.Body, cancel: cancel}
	return res, nil
}

// wayFailed says err, a try's, failed on the way to the vendor, and
// another try may get through: a transport error, but not one ctx's end
// or hold made (the caller gave up, or the read isn't to be sent at all),
// nor a certificate turned down, which would be turned down again.
func wayFailed(ctx context.Context, err error) bool {
	var ue *url.Error
	if !errors.As(err, &ue) || ctx.Err() != nil || netproxy.Held(ctx) != nil {
		return false
	}
	var cv *tls.CertificateVerificationError
	var ua x509.UnknownAuthorityError
	var hn x509.HostnameError
	var ci x509.CertificateInvalidError
	return !errors.As(err, &cv) && !errors.As(err, &ua) && !errors.As(err, &hn) && !errors.As(err, &ci)
}

// cancelOnClose ends a try's context once its answer's body is closed.
type cancelOnClose struct {
	io.ReadCloser
	cancel context.CancelCauseFunc
}

func (b *cancelOnClose) Close() error {
	err := b.ReadCloser.Close()
	b.cancel(nil)
	return err
}
