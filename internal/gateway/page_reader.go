package gateway

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// A page web_fetch or the chat page's read_url reads may be read by a
// search API a plugin gives, when it reads pages too (its read hook) and
// the user picked it in Settings › Web search's Read pages with
// (settings.PageReader; iwinux on Discord: a crawler such as Search1API's
// reads what magpie's own fetch can't). It is asked as a search is: with
// its keys in their order, or its provider's accounts when it signs in,
// a key it refuses resting for its searches too, and a row of the request
// log for each ask (kind web_fetch). The URL goes to the plugin, and from
// it to the vendor, only when it names a public address, judged as
// magpie's own fetch judges it (publicPage): one at this computer or its
// network is never handed on. When the reader fails, or reads no text,
// magpie's own fetch reads the page. No model turn ever reads one.

// pageReaderTimeout is how long the chosen reader has, over all its keys,
// before magpie's own fetch reads the page with its own webFetchTimeout.
const pageReaderTimeout = 20 * time.Second

// runPluginRead and runPluginReadAs ask a plugin's read hook in the host
// (a test's has no host).
var (
	runPluginRead   = plugin.RunRead
	runPluginReadAs = plugin.RunReadAs
)

// pageReader is the search API Settings' Read pages with names, while it
// can be asked: on the list, ready and on, and a plugin's that reads.
func pageReader() (provider.SearchAPI, provider.SearchVendor, bool) {
	id := settings.Ref().PageReader
	if id == "" {
		return provider.SearchAPI{}, provider.SearchVendor{}, false
	}
	v, ok := provider.SearchVendorOf(id)
	if !ok || v.Plugin == "" || !v.Reads {
		return provider.SearchAPI{}, provider.SearchVendor{}, false
	}
	for _, a := range provider.SearchAPIs() {
		if a.Vendor == id {
			return a, v, true
		}
	}
	return provider.SearchAPI{}, provider.SearchVendor{}, false
}

// publicPage is whether u names a public address: an address that is
// one, or a name every address of which is (a fake-IP resolver's answer
// counts, as for publicTransport). fetchPrivate is left out: a host the
// user lets magpie's own fetch reach is still theirs, and not handed to a
// vendor. A name that doesn't resolve is not known to be public.
func publicPage(ctx context.Context, u *url.URL) bool {
	host := u.Hostname()
	if host == "" {
		return false
	}
	if a, err := netip.ParseAddr(host); err == nil {
		return publicAddr(a.Unmap())
	}
	addrs, err := lookupIP(ctx, host)
	if err != nil {
		return false
	}
	addrs = dropLoon(addrs)
	if len(addrs) == 0 {
		return false
	}
	return fakeAnswer(addrs) || allAllowed(fetchAllow{}, addrs)
}

// readPage reads u for web_fetch and read_url: with the reader picked
// (pageReader) first when u is public, then with magpie's own fetch
// (fetchPage). Each has its own time.
func (s *Server) readPage(ctx context.Context, u *url.URL) (title, text, final string, err error) {
	if a, v, ok := pageReader(); ok && publicPage(ctx, u) {
		rctx, cancel := context.WithTimeout(ctx, pageReaderTimeout)
		got, err := s.askReader(rctx, a, v, u.String())
		cancel()
		if err == nil {
			final := u.Redacted()
			if f, perr := url.Parse(got.URL); perr == nil && (f.Scheme == "http" || f.Scheme == "https") && f.Host != "" {
				final = f.Redacted()
			}
			text := got.Text
			if len(text) > webFetchRead {
				text = strings.ToValidUTF8(text[:webFetchRead], "")
			}
			return fetchClip(got.Title, webFetchTitle), text, final, nil
		}
	}
	fctx, cancel := context.WithTimeout(ctx, webFetchTimeout)
	defer cancel()
	return fetchPage(fctx, u)
}

// readTry is one way to ask a reader: a key (or none), or an account of
// the provider it signs in as.
type readTry struct {
	id      string // how its rest is known: the key, or searchAccountID
	key     string
	account string // its key in the plugin host's sign-ins
	user    string // the account as shown
	p       *provider.Provider
}

// askReader has the API read page, as askSearchAPIKeys asks it to search:
// each key (or account) in the API's order, the next one only after a
// refusal, which rests it.
func (s *Server) askReader(ctx context.Context, a provider.SearchAPI, v provider.SearchVendor, page string) (plugin.ReadPage, error) {
	var tries []readTry
	pick := a
	if v.Auth != "" {
		name, p := provider.SearchSignIn(v)
		var cs []candidate
		if p != nil {
			cs = searchAccounts(*p)
		}
		if len(cs) == 0 {
			err := fmt.Errorf("not signed in to %s: sign in to it on Providers", name)
			s.logSearch(ctx, usage.Record{Kind: kindWebFetch, Requested: a.Name()}, page, time.Now(), 0, err)
			return plugin.ReadPage{}, err
		}
		for _, c := range cs {
			q := c.p
			tries = append(tries, readTry{id: searchAccountID(q), account: q.PluginAccountKey(), user: q.Account.User, p: &q})
		}
		pick = provider.SearchAPI{Vendor: a.Vendor, Pick: provider.SearchPickOrder}
	} else {
		keys := a.Keys()
		if len(keys) == 0 {
			keys = []string{""}
		}
		for _, k := range keys {
			tries = append(tries, readTry{id: k, key: k})
		}
	}
	ids := make([]string, len(tries))
	for i, t := range tries {
		ids[i] = t.id
	}
	var errs []error
	for _, i := range searchKeyOrder(pick, ids, time.Now()) {
		t := tries[i]
		var got plugin.ReadPage
		var err error
		for attempt := 0; ; attempt++ {
			c := ctx
			if t.p != nil {
				c = t.p.Via(c)
			}
			c, _ = withSearchWire(c, t.key)
			c, cancel := context.WithTimeout(c, pageReaderTimeout/2)
			start := time.Now()
			got, err = s.askPluginRead(c, a, v, page, t)
			cancel()
			rec := usage.Record{Kind: kindWebFetch, Requested: a.Name()}
			switch {
			case t.account != "":
				rec.ProviderKeyID, rec.ProviderKeyName = searchKeyID(a.Vendor, t.id), t.user
			case t.key != "":
				rec.Host = provider.HostOf(a.Base())
				rec.ProviderKeyID, rec.ProviderKeyName = searchKeyID(a.Vendor, t.key), provider.MaskSearchKey(t.key)
			default:
				rec.Host = provider.HostOf(a.Base())
			}
			found := 0
			if err == nil {
				found = 1
			}
			s.logSearch(c, rec, page, start, found, err)
			if err == nil || attempt >= searchTransientRetries || !searchTransient(ctx, err) || !waitSearchRetry(ctx, attempt) {
				break
			}
		}
		if err == nil {
			wakeSearchKey(a.Vendor, t.id)
			return got, nil
		}
		var r searchRefused
		refused := errors.As(err, &r)
		if refused && t.id != "" {
			d, why := searchRestFor(a.Vendor, r.status, r.retryAfter, time.Now())
			restSearchKey(a.Vendor, t.id, d, why, time.Now())
		}
		if len(tries) > 1 {
			if t.account != "" {
				err = fmt.Errorf("account %s: %w", t.p.AccountShown(t.user), err)
			} else {
				err = fmt.Errorf("%s: %w", keyLabel(i, t.key), err)
			}
		}
		errs = append(errs, err)
		if !refused {
			break
		}
	}
	return plugin.ReadPage{}, errors.Join(errs...)
}

// kindWebFetch is the kind of a reader's row in the request log.
const kindWebFetch = "web_fetch"

// askPluginRead asks the plugin's read hook once, with t's key or as its
// account, and keeps the exchange as a search's (notePluginSearch).
func (s *Server) askPluginRead(ctx context.Context, a provider.SearchAPI, v provider.SearchVendor, page string, t readTry) (plugin.ReadPage, error) {
	var got plugin.ReadPage
	var err error
	if t.account != "" {
		got, err = runPluginReadAs(ctx, v.Plugin, v.PluginID, page, t.account)
	} else {
		got, err = runPluginRead(ctx, v.Plugin, v.PluginID, page, t.key, a.Base())
	}
	asked := map[string]any{"hook": "read", "provider": v.PluginID, "url": page}
	if t.key != "" {
		asked["key"] = provider.MaskSearchKey(t.key)
	}
	if t.account != "" {
		asked["account"] = t.user
	}
	if b := a.Base(); b != "" && t.account == "" {
		asked["base"] = b
	}
	notePluginSearch(ctx, v.Plugin, asked, map[string]any{"page": got}, err)
	if err != nil {
		var r plugin.SearchRefused
		if errors.As(err, &r) {
			msg := r.Msg
			if t.key != "" {
				msg = strings.ReplaceAll(msg, t.key, provider.MaskSearchKey(t.key))
			}
			if keyRefusal(r.Status) {
				return got, searchRefused{r.Status, msg, r.RetryAfter}
			}
			if r.Status > 0 {
				return got, searchFailed{r.Status, msg}
			}
			return got, errors.New(msg)
		}
		if ctx.Err() != nil {
			return got, errors.New("no answer in time")
		}
		if t.key != "" {
			return got, errors.New(strings.ReplaceAll(err.Error(), t.key, provider.MaskSearchKey(t.key)))
		}
		return got, err
	}
	if strings.TrimSpace(got.Text) == "" {
		return got, errors.New("it read no text")
	}
	return got, nil
}
