// Package urlmemo parses a URL once while it is asked for again.
//
// A Providers refresh asks each provider's bases the same questions
// (MiniMax's host, the balance probe's origins, Ark's flex tier, Tencent's
// region, a loopback address, Vercel's gateway), each with url.Parse of
// the same few strings, ~500 URLs a refresh. Parse gives the URL parsed
// the first time instead.
package urlmemo

import (
	"net/url"
	"strings"
	"sync"
)

// Parse is url.Parse(raw), from what an earlier Parse of raw made. The
// URL is the caller's own copy: changing it changes nothing held. Its
// User, when set, is shared, and a *url.Userinfo is never changed.
func Parse(raw string) (url.URL, error) {
	memo.RLock()
	e, ok := memo.of[raw]
	memo.RUnlock()
	if ok {
		return e.u, e.err
	}
	var e2 parsed
	if u, err := url.Parse(raw); err != nil {
		e2.err = err
	} else {
		e2.u = *u
	}
	memo.Lock()
	if memo.of == nil || len(memo.of) >= memoCap {
		memo.of = make(map[string]parsed)
	}
	memo.of[strings.Clone(raw)] = e2
	memo.Unlock()
	return e2.u, e2.err
}

type parsed struct {
	u   url.URL
	err error
}

// memo is what Parse made, by the string it parsed: at most memoCap,
// emptied when full.
var memo struct {
	sync.RWMutex
	of map[string]parsed
}

const memoCap = 1024
