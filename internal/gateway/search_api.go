package gateway

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// When no provider can search, magpie's web_search tool is answered by a
// search API the user gave a key to (#419): what it found goes to the
// model as it came, each page's title, address and what it says, with no
// model asked to read it first.

// searchHits is how many pages a search API is asked for when the search
// names no count and the user set none (settings.SearchCount), and
// searchHitsMost the most one may name (web_search's count): Brave and
// Tavily take no more than 20.
const (
	searchHits     = settings.SearchCountDefault
	searchHitsMost = settings.SearchCountMost
)

type searchCountKey struct{}

// withSearchCount is ctx with the search in it asking for n pages, held
// to 1 through searchHitsMost.
func withSearchCount(ctx context.Context, n int) context.Context {
	return context.WithValue(ctx, searchCountKey{}, min(max(n, 1), searchHitsMost))
}

// searchCount is how many pages the search in ctx asks for: the count it
// named (withSearchCount), else the count the user set in Settings › Web
// search (#5545), searchHits when they set none.
func searchCount(ctx context.Context) int {
	if n, ok := ctx.Value(searchCountKey{}).(int); ok {
		return n
	}
	return settings.Ref().SearchPages()
}

// pageText is the most of a page's text a hit carries.
const pageText = 1500

// foundPage is one page a search API found.
type foundPage struct {
	Title, URL, Text string
	Age              string // how old the search said it is, "" when it didn't
}

// canSearch is whether magpie can answer its web_search tool: plugins/search
// is on (searchServed), and a provider searches for it, or a search API
// does.
func canSearch() bool {
	if !searchServed() {
		return false
	}
	if _, _, ok := searcher(); ok {
		return true
	}
	return len(provider.SearchAPIs()) > 0
}

// CanSearch is canSearch for the agents' rows: whether a web_search
// server tool asked of any model here is answered.
func CanSearch() bool { return canSearch() }

// Searcher names the provider and model magpie searches with for a model
// that can't, "" when none can.
func Searcher() string {
	if p, m, ok := searcher(); ok {
		return searcherName(p, m)
	}
	return ""
}

// searcherName is a searcher by its provider and model; a Kimi Code plan,
// which searches with no model, and a ChatGPT account by the backend's
// search, by its name.
func searcherName(p provider.Provider, model string) string {
	if model == "" || model == codexSearchModel {
		return p.Name
	}
	if e, ok := provider.ServedEntryOf(p.ID + "/" + model); ok && e.Name != "" {
		model = e.Name
	}
	return p.Name + " · " + model
}

// AutoSearcher names the provider and model magpie picks to search with
// when Settings names none, "" when none can.
func AutoSearcher() string {
	if p, m, ok := autoSearcher(); ok {
		return searcherName(p, m)
	}
	return ""
}

// NamedSearchModel is the model the searcher Settings names searches with,
// as "<provider>/<model>": what an agent's own web search row asks, so a
// search goes to the searcher the user picked rather than first to the
// agent's model (dsh, 我只会玩单机 on Discord). "" when Settings names
// none, provider search is off, the one named can't be used, or it
// searches with no model (a Kimi Code plan's search service).
func NamedSearchModel() string {
	p, m, why := chosenSearcher()
	if p == nil || why != "" || m == "" || m == codexSearchModel {
		return ""
	}
	return p.ID + "/" + m
}

// SearcherUnused is why the searcher Settings names isn't used (one of
// the Searcher* reasons), "" when it is or none is named.
func SearcherUnused() string {
	_, _, why := chosenSearcher()
	return why
}

// apiSearch asks the search APIs, in their order, until one answers. Two
// or more marked mix (SearchAPI.Mix, #2845) are asked first, together,
// and what they found is merged (askSearchAPIsTogether); the others are
// asked, in order, only when none of those found anything.
func (s *Server) apiSearch(ctx context.Context, query string) (string, []Hit, error) {
	query, err := maskedQuery(ctx, query, nil)
	if err != nil {
		return "", nil, err
	}
	var errs []error
	apis := provider.SearchAPIs()
	if mixed := slices.DeleteFunc(slices.Clone(apis), func(a provider.SearchAPI) bool { return !a.Mix }); len(mixed) > 1 {
		pages, err := s.askSearchAPIsTogether(ctx, mixed, query)
		if len(pages) > 0 {
			said, hits := pagesSaid(pages)
			return said, hits, nil
		}
		errs = append(errs, err)
		apis = slices.DeleteFunc(apis, func(a provider.SearchAPI) bool { return a.Mix })
	}
	for _, a := range apis {
		pages, err := s.askSearchAPIKeys(ctx, a, query)
		pages = pagesIn(ctx, pages)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", a.Name(), err))
			continue
		}
		if len(pages) == 0 {
			errs = append(errs, fmt.Errorf("%s found nothing", a.Name()))
			continue
		}
		said, hits := pagesSaid(pages)
		return said, hits, nil
	}
	return "", nil, errors.Join(errs...)
}

// searchMixMost is the most pages a mixed search gives the model: two
// search APIs' worth of the count the search asks for (searchCount: the
// one it named, else the user's, 6 by default), never more than one
// search may name (searchHitsMost).
func searchMixMost(ctx context.Context) int {
	return min(2*searchCount(ctx), searchHitsMost)
}

// searchMixWait is how long a mixed search waits for its other search APIs
// once one has found pages. One that never answers is given three times
// 30 s when it is asked alone (searchTransientRetries), and held the pages
// already found for all of it.
var searchMixWait = 10 * time.Second

// askSearchAPIsTogether asks each search API at once, each with its own
// keys and timeouts as when it is asked alone (askSearchAPIKeys), and
// merges what they found (mixedPages). One that fails or finds nothing
// leaves the others' pages, as does one still out searchMixWait after the
// first pages found, which is given up on; the error says what each of
// those said.
func (s *Server) askSearchAPIsTogether(ctx context.Context, apis []provider.SearchAPI, query string) ([]foundPage, error) {
	found := make([][]foundPage, len(apis))
	errs := make([]error, len(apis))
	ctx, giveUp := context.WithCancel(ctx)
	defer giveUp()
	var first sync.Once
	var wait *time.Timer // set in first, read once every ask has returned
	var wg sync.WaitGroup
	for i, a := range apis {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer brokeAs("a search on "+a.Name(), &errs[i])
			pages, err := s.askSearchAPIKeys(ctx, a, query)
			pages = pagesIn(ctx, pages)
			switch {
			case err != nil:
				errs[i] = fmt.Errorf("%s: %w", a.Name(), err)
			case len(pages) == 0:
				errs[i] = fmt.Errorf("%s found nothing", a.Name())
			default:
				first.Do(func() { wait = time.AfterFunc(searchMixWait, giveUp) })
			}
			found[i] = pages
		}()
	}
	wg.Wait()
	if wait != nil {
		wait.Stop()
	}
	return mixedPages(found, searchMixMost(ctx)), errors.Join(errs...)
}

// mixedPages takes the search APIs' pages in turn, in the APIs' order:
// each one's first, then each one's second. A page an earlier one gave is
// left out (by pageKey), and there are at most most of them.
func mixedPages(found [][]foundPage, most int) []foundPage {
	var out []foundPage
	seen := map[string]bool{}
	for rank := 0; len(out) < most; rank++ {
		more := false
		for _, pages := range found {
			if rank >= len(pages) {
				continue
			}
			more = true
			if k := pageKey(pages[rank].URL); !seen[k] && len(out) < most {
				seen[k] = true
				out = append(out, pages[rank])
			}
		}
		if !more {
			break
		}
	}
	return out
}

// pageKey is a page's address as two search APIs may write it apart: host
// in lower case, http and https alike, without its fragment or a closing
// slash.
func pageKey(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return strings.TrimSpace(raw)
	}
	u.Scheme, u.Host, u.Fragment, u.RawFragment = "https", strings.ToLower(u.Host), "", ""
	// Only a literal slash ends a path segment; %2F is part of its name.
	path := u.EscapedPath()
	if strings.HasSuffix(path, "/") {
		path = strings.TrimSuffix(path, "/")
		u.Path = strings.TrimSuffix(u.Path, "/")
	}
	u.RawPath = strings.ReplaceAll(path, "%2f", "%2F")
	return u.String()
}

// askSearchAPIKeys asks a search API with its keys, in searchKeyOrder:
// on to the next while one is refused (out of credit, rate limited,
// turned away; #1477), which then rests (searchRestFor). Anything else, such as
// no answer in time, isn't about the key, and the next isn't tried.
func (s *Server) askSearchAPIKeys(ctx context.Context, a provider.SearchAPI, query string) ([]foundPage, error) {
	if v, ok := provider.SearchVendorOf(a.Vendor); ok && v.Plugin != "" && v.Auth != "" {
		return s.askSearchSignedIn(ctx, a, v, query)
	}
	keys := a.Keys()
	if len(keys) == 0 {
		keys = []string{""}
	}
	var errs []error
	for _, i := range searchKeyOrder(a, keys, time.Now()) {
		one := a
		one.Key = keys[i]
		var pages []foundPage
		var err error
		for attempt := 0; ; attempt++ {
			c, _ := withSearchWire(ctx, one.Key)
			c, cancel := context.WithTimeout(c, searchTimeout/4)
			start := time.Now()
			pages, err = s.askSearchAPI(c, one, query)
			cancel()
			s.logSearchAPI(c, one, query, start, len(pages), err)
			if err == nil || attempt >= searchTransientRetries || !searchTransient(ctx, err) || !waitSearchRetry(ctx, attempt) {
				break
			}
		}
		if err == nil {
			wakeSearchKey(a.Vendor, keys[i])
			return pages, nil
		}
		var r searchRefused
		refused := errors.As(err, &r)
		if refused && keys[i] != "" {
			d, why := searchRestFor(a.Vendor, r.status, r.retryAfter, time.Now())
			restSearchKey(a.Vendor, keys[i], d, why, time.Now())
		}
		if len(keys) > 1 {
			err = fmt.Errorf("%s: %w", keyLabel(i, keys[i]), err)
		}
		errs = append(errs, err)
		if !refused {
			break
		}
	}
	return nil, errors.Join(errs...)
}

// logSearchAPI writes the request log's row of one ask of a search API
// with one key (usage.SourceSearch; cybercaius on Discord: which search
// API each search used, and how much, couldn't be seen): the API by name,
// where it was asked, the key masked, how long it took and how it ended.
func (s *Server) logSearchAPI(ctx context.Context, a provider.SearchAPI, query string, start time.Time, found int, err error) {
	rec := usage.Record{Requested: a.Name(), Host: provider.HostOf(a.Base())}
	if a.Key != "" {
		rec.ProviderKeyID, rec.ProviderKeyName = searchKeyID(a.Vendor, a.Key), provider.MaskSearchKey(a.Key)
	}
	s.logSearch(ctx, rec, query, start, found, err)
}

// logSearch writes rec, a search magpie ran with a search API or a plan's
// own search service, as the request log's row of it: the agent it was
// for, how long it took and how it ended (200, the API's refusal, the
// error, "found nothing"). The query is never kept, nor said in the
// error: the row may go to another computer the usage syncs with. The
// ask is a request of the Routing page's and Recent calls', its exchange
// kept by the request archive when it is on (keepSearch).
func (s *Server) logSearch(ctx context.Context, rec usage.Record, query string, start time.Time, found int, err error) {
	// a read of a page (kindWebFetch) says so; every other row is a search
	rec.Time, rec.Agent, rec.Kind, rec.Source = start, "magpie", cmp.Or(rec.Kind, "web_search"), usage.SourceSearch
	rec.Millis = time.Since(start).Milliseconds()
	if f := searchFor(ctx); f != nil && f.Agent != "" {
		rec.Agent = f.Agent
	}
	f, _ := ctx.Value(adviseForKey{}).(adviseFor)
	rec.Session, rec.NativeSession = cmp.Or(rec.Session, f.session), cmp.Or(rec.NativeSession, f.native)
	who := access.Caller(ctx)
	rec.CallerKeyID, rec.CallerKeyName, rec.CallerIssuerID = who.KeyID, who.KeyName, who.IssuerID()
	switch {
	case err != nil && found == 0 && errors.Is(err, errFoundNothing):
		rec.Error = "found nothing"
	case err != nil:
		said := err.Error()
		var ue *url.Error // its URL holds the query of an API asked by GET
		if errors.As(err, &ue) {
			said = ue.Op + " " + provider.HostOf(ue.URL) + ": " + ue.Err.Error()
		}
		if q := strings.TrimSpace(query); q != "" {
			for _, form := range []string{q, url.QueryEscape(q), url.PathEscape(q)} {
				said = strings.ReplaceAll(said, form, "…")
			}
		}
		rec.Error = keepMsg(said)
		var r searchRefused
		var sf searchFailed
		switch {
		case errors.As(err, &r):
			rec.Status = r.status
		case errors.As(err, &sf):
			rec.Status = sf.status
		}
	case found == 0:
		rec.Error = "found nothing"
	default:
		rec.Status = http.StatusOK
	}
	s.keepSearch(ctx, &rec, start)
	budget.Append(keptRow(rec))
}

// searchRefused is a search API's refusal of the key it was asked with,
// by its status: 401/403 turned away, 402/432/433 out of credit (Tavily's
// plan and pay-as-you-go limits), 429 rate limited.
type searchRefused struct {
	status     int
	msg        string
	retryAfter string // its Retry-After, "" when it said none
}

func (e searchRefused) Error() string { return e.msg }

// searchFailed is a search API's non-key-refusal HTTP error (such as 400
// or a transient 5xx): unlike searchRefused it never rests the key/account,
// while preserving the upstream status for logging and transient retries (#10225).
type searchFailed struct {
	status int
	msg    string
}

func (e searchFailed) Error() string { return e.msg }

var (
	searchTransientRetries = 2
	searchRetryWait        = 500 * time.Millisecond
)

// searchTransient reports whether err is an explicit transient upstream
// failure worth retrying briefly on the same key/account (#10225): 408,
// 502/503/504, per-attempt timeout while the caller's ctx is live, or an
// upstream "temporarily unavailable" / gateway message. Hard 500s, key
// refusals, and caller cancellations still fail fast or rotate immediately.
func searchTransient(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil {
		return false
	}
	var r searchRefused
	if errors.As(err, &r) {
		return false
	}
	var sf searchFailed
	if errors.As(err, &sf) {
		switch sf.status {
		case http.StatusRequestTimeout, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return true
		}
		return searchTransientText(sf.msg)
	}
	if err.Error() == "no answer in time" || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	return searchTransientText(err.Error())
}

func searchTransientText(msg string) bool {
	low := strings.ToLower(msg)
	return strings.Contains(low, "temporarily unavailable") ||
		strings.Contains(low, "service unavailable") ||
		strings.Contains(low, "bad gateway") ||
		strings.Contains(low, "gateway timeout")
}

func waitSearchRetry(ctx context.Context, attempt int) bool {
	d := searchRetryWait * time.Duration(attempt+1)
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// keyRefusal is whether an answer's status is about the key it was asked
// with (searchRefused).
func keyRefusal(status int) bool {
	switch status {
	case 401, 402, 403, 429, 432, 433:
		return true
	}
	return false
}

// pagesSaid is what the pages a search found say, as its model is given
// it, and the pages as the client hears of them.
func pagesSaid(pages []foundPage) (string, []Hit) {
	var b strings.Builder
	var hits []Hit
	for i, p := range pages {
		fmt.Fprintf(&b, "%d. %s — %s\n", i+1, p.Title, p.URL)
		if p.Text != "" {
			b.WriteString(p.Text + "\n")
		}
		b.WriteString("\n")
		hits = append(hits, Hit{Title: p.Title, URL: p.URL, PageAge: p.Age, Cited: p.Text})
	}
	return strings.TrimSpace(b.String()), hits
}

// askSearchAPI asks one search API for the query.
func (s *Server) askSearchAPI(ctx context.Context, a provider.SearchAPI, query string) ([]foundPage, error) {
	if v, ok := provider.SearchVendorOf(a.Vendor); ok && v.Plugin != "" {
		return s.askPluginSearch(ctx, a, v, query)
	}
	n := searchCount(ctx)
	var r *http.Request
	var err error
	var sent []byte
	post := func(path string, body any) {
		b, _ := json.Marshal(body)
		sent = b
		if r, err = http.NewRequestWithContext(ctx, http.MethodPost, a.Base()+path, bytes.NewReader(b)); err == nil {
			r.Header.Set("Content-Type", "application/json")
		}
	}
	getAt := func(at string, q url.Values) {
		r, err = http.NewRequestWithContext(ctx, http.MethodGet, at+"?"+q.Encode(), nil)
	}
	get := func(path string, q url.Values) { getAt(a.Base()+path, q) }
	switch a.Vendor {
	case "tavily":
		body := map[string]any{"query": query, "max_results": n}
		if a.Depth == provider.SearchDepthAuto {
			// auto_parameters lets Tavily pick search_depth, topic and
			// time_range per query (#10799); sending search_depth beside
			// it would override auto_parameters
			body["auto_parameters"] = true
		} else {
			body["search_depth"] = cmp.Or(a.Depth, "basic")
		}
		post("/search", body)
	case "brave":
		get("/res/v1/web/search", url.Values{"q": {query}, "count": {fmt.Sprint(n)}})
	case "exa":
		post("/search", map[string]any{"query": query, "numResults": n,
			"contents": map[string]any{"text": map[string]any{"maxCharacters": pageText}}})
	case "firecrawl":
		post("/v2/search", map[string]any{"query": query, "limit": n})
	case "deepseek":
		// DeepSeek's Search API takes a query of 1 to 128 characters
		// (api-docs.deepseek.com/guides/search); its page text is its
		// summary, so need_content is left false
		post("/v1/tools/search", map[string]any{"query": firstRunes(query, deepseekQueryMax), "count": n})
	case "ollama":
		// Ollama's web search (docs.ollama.com/capabilities/web-search)
		// gives at most 10 results a call; the reply is cut to n below
		post("/api/web_search", map[string]any{"query": query, "max_results": min(n, 10)})
	case "volcengine":
		// Doubao Search Custom (volcengine.com/docs/87772/2272953): a
		// query of 1 to 100 characters, web pages only, and only those
		// with a URL (NeedUrl leaves out its 火山如意 cards, which have none)
		post("/search_api/web_search", map[string]any{"Query": firstRunes(query, volcQueryMax), "SearchType": "web",
			"Count": n, "Filter": map[string]any{"NeedUrl": true}})
	case "wsa":
		// Tencent Cloud's Yuanbao Search by its service API key
		// (cloud.tencent.com/document/product/1806/130615): Cnt is one of
		// 10/20/30/40/50 (cloud.tencent.com/document/api/1806/121811), and
		// a smaller one is turned away, so the fewest that covers n, cut
		// to n below
		post("/SearchPro", map[string]any{"Query": query, "Cnt": wsaCntFor(n)})
	case "tinyfish":
		// TinyFish's Search API (docs.tinyfish.ai/search-api/reference): a
		// GET at its root with the query; it takes no count, answers a
		// page of about 10, cut to n below
		get("/", url.Values{"query": {query}})
	case "jina":
		// Jina Reader's s.jina.ai search (s.jinaai.cn in China,
		// jina-ai/reader#1237): X-Respond-With: no-content asks for the
		// SERP's snippets without crawling each page
		post("/", map[string]any{"q": query, "num": n})
	case "contextdev":
		// Context.dev's Web Search (docs.context.dev/api-reference/
		// web-scraping/search): a query of 1 to 500 characters and 1 to
		// 100 results; no markdownOptions or highlightsOptions, which cost
		// more and need a key, so its pages are their descriptions
		post("/v1/web/search", map[string]any{"query": firstRunes(query, contextDevQueryMax), "numResults": n})
	case "keenable":
		// Keenable's Search API (docs.keenable.ai/api-reference/search):
		// with a key POST /v1/search, without one its keyless twin
		// /v1/search/public, the same body and reply; 1 to 50 results,
		// each snippet capped to what a page is given here (it runs to
		// thousands of characters otherwise)
		path := "/v1/search"
		if a.Key == "" {
			path = "/v1/search/public"
		}
		post(path, map[string]any{"query": query, "max_results": min(n, 50), "snippet_max_length": pageText})
	case "searxng":
		get("/search", url.Values{"q": {query}, "format": {"json"}})
	case "you":
		// with a key, its Search API; without one, its free search (#1626),
		// at an address of the user's own when one is set
		switch {
		case a.Key != "":
			post("/v1/search", map[string]any{"query": query, "count": n})
		case a.URL != "":
			get("/v1/agents/search", url.Values{"query": {query}, "count": {fmt.Sprint(n)}})
		default:
			getAt(provider.YouFreeSearch, url.Values{"query": {query}, "count": {fmt.Sprint(n)}})
		}
	default:
		return nil, fmt.Errorf("magpie can't ask %q", a.Vendor)
	}
	if err != nil {
		return nil, err
	}
	r.Header.Set("Accept", "application/json")
	r.Header.Set("User-Agent", SearchAgent)
	if a.Vendor == "you" {
		// the tag You.com asked for, to tell magpie's searches apart (#1626)
		r.Header.Set("User-Agent", SearchAgent+" youdotcom-integration/yetone-magpie")
	}
	if a.Vendor == "jina" {
		r.Header.Set("X-Respond-With", "no-content")
	}
	if a.Vendor == "keenable" && a.Key == "" {
		// its keyless search needs the app named, or it answers 400
		// "Missing app identifier" (docs.keenable.ai/api-reference)
		r.Header.Set("X-Keenable-Title", "magpie")
	}
	if a.Key != "" {
		switch a.Vendor {
		case "brave":
			r.Header.Set("X-Subscription-Token", a.Key)
		case "exa", "you", "tinyfish", "keenable":
			r.Header.Set("X-API-Key", a.Key)
		default:
			r.Header.Set("Authorization", "Bearer "+a.Key)
		}
	}
	// the key goes to the address the API is set at (#1580) and nowhere
	// else: Go drops only Authorization on a redirect to another host,
	// never Brave's or Exa's own key headers, so such a redirect isn't
	// followed, and its answer is said as the error it is
	c := *s.client
	c.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if next.URL.Scheme != via[0].URL.Scheme || next.URL.Host != via[0].URL.Host {
			return http.ErrUseLastResponse
		}
		return nil
	}
	res, err := c.Do(r)
	res = tapSearch(ctx, r, sent, res)
	if err != nil {
		if ctx.Err() != nil {
			return nil, errors.New("no answer in time")
		}
		return nil, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode >= 300 && res.StatusCode < 400 && res.Header.Get("Location") != "" {
		return nil, fmt.Errorf("%s: it sends the search on to %s, which isn't given its key; set that address instead", res.Status, res.Header.Get("Location"))
	}
	status := res.StatusCode
	var volcMsg string
	switch a.Vendor {
	case "volcengine":
		// its error is in ResponseMetadata.Error, a code beside the
		// status, and may come with a 200
		status, volcMsg = volcSearchError(b, status)
	case "wsa":
		// Tencent Cloud's is in Response.Error, its HTTP status 200
		status, volcMsg = wsaSearchError(b, status)
	}
	if status >= 300 {
		msg := provider.APIError(b, res.Status)
		if volcMsg != "" {
			msg = volcMsg
		}
		if a.Vendor == "you" || a.Vendor == "keenable" {
			// You.com's error is a code ("payment_required"), its message
			// beside it the words; Keenable's error is a heading ("Rate
			// limit exceeded"), its message what happened and until when
			var e struct{ Message string }
			if json.Unmarshal(b, &e) == nil && e.Message != "" {
				msg = e.Message
			}
		}
		if a.Vendor == "jina" {
			// Jina's ParamValidationError puts the status number ("40001")
			// in message and the words in readableMessage
			var e struct {
				Status          int    `json:"status"`
				Message         string `json:"message"`
				ReadableMessage string `json:"readableMessage"`
			}
			if json.Unmarshal(b, &e) == nil && e.ReadableMessage != "" && (e.Message == "" || e.Message == fmt.Sprint(e.Status)) {
				msg = e.ReadableMessage
			}
		}
		if a.Vendor == "contextdev" {
			if m := contextDevMessage(b, status, a.Key != ""); m != "" {
				msg = m
			}
		}
		// an API that says the key back in its error doesn't get it into
		// magpie's logs or the model's turn
		if a.Key != "" {
			msg = strings.ReplaceAll(msg, a.Key, provider.MaskSearchKey(a.Key))
		}
		if keyRefusal(status) {
			return nil, searchRefused{status, msg, res.Header.Get("Retry-After")}
		}
		return nil, searchFailed{status, msg}
	}
	pages, err := readSearchAPI(a.Vendor, b)
	if err != nil {
		return nil, fmt.Errorf("unexpected reply: %w", err)
	}
	if len(pages) > n {
		pages = pages[:n]
	}
	return pages, nil
}

// runPluginSearch asks a plugin's search API in the host (a test's has no host).
var runPluginSearch = plugin.RunSearch

// askPluginSearch asks a search API a plugin gives (its search hook) in the
// plugin host. It is asked as a built-in is: from askSearchAPIKeys, so with
// the user's keys in their order, the same time to answer, the same rest of
// a key it refused (the plugin throws an error with a status) and the same
// row in the request log; and with the query apiSearch masked. What it
// found is cut and cleaned as a built-in's pages are.
func (s *Server) askPluginSearch(ctx context.Context, a provider.SearchAPI, v provider.SearchVendor, query string) ([]foundPage, error) {
	n := searchCount(ctx)
	got, err := runPluginSearch(ctx, v.Plugin, v.PluginID, query, n, a.Key, a.Base())
	notePluginSearch(ctx, v.Plugin, pluginSearchAsked(v, query, n, a.Base(), a.Key, ""), map[string]any{"results": got}, err)
	if err != nil {
		var r plugin.SearchRefused
		if errors.As(err, &r) {
			msg := r.Msg
			if a.Key != "" {
				msg = strings.ReplaceAll(msg, a.Key, provider.MaskSearchKey(a.Key))
			}
			if keyRefusal(r.Status) {
				return nil, searchRefused{r.Status, msg, r.RetryAfter}
			}
			if r.Status > 0 {
				return nil, searchFailed{r.Status, msg}
			}
			return nil, errors.New(msg)
		}
		if ctx.Err() != nil {
			return nil, errors.New("no answer in time")
		}
		if a.Key != "" {
			err = errors.New(strings.ReplaceAll(err.Error(), a.Key, provider.MaskSearchKey(a.Key)))
		}
		return nil, err
	}
	return pluginPages(got, n), nil
}

// pluginPages are the pages a plugin's search found, cut and cleaned as a
// built-in's are, at most n.
func pluginPages(got []plugin.SearchPage, n int) []foundPage {
	var pages []foundPage
	for _, r := range got {
		if r.URL == "" {
			continue
		}
		title := searchPlain(r.Title)
		if title == "" {
			title = r.URL
		}
		pages = append(pages, foundPage{Title: title, URL: r.URL, Text: clipText(searchPlain(r.Text), pageText), Age: r.Age})
		if len(pages) == n {
			break
		}
	}
	return pages
}

// readSearchAPI reads the pages out of a search API's reply.
func readSearchAPI(vendor string, b []byte) ([]foundPage, error) {
	switch vendor {
	case "you":
		return readYouSearch(b)
	case "volcengine":
		return readVolcSearch(b)
	case "wsa":
		return readWSASearch(b)
	case "contextdev":
		return readContextDevSearch(b)
	}
	type result struct {
		Title         string `json:"title"`
		URL           string `json:"url"`
		Content       string `json:"content"`
		Description   string `json:"description"`
		Text          string `json:"text"`
		Markdown      string `json:"markdown"`
		Summary       string `json:"summary"`       // deepseek: its longer text for a model
		Snippet       string `json:"snippet"`       // deepseek: its short one; tinyfish's and keenable's only text
		Date          string `json:"date"`          // deepseek: RFC 3339, or null; tinyfish: news and some web pages; jina: age or date
		PublishedTime string `json:"publishedTime"` // jina: when the page says it was published
		PublishedAt   string `json:"published_at"`  // keenable: RFC 3339, left out when unknown
	}
	var out struct {
		Results []result `json:"results"` // tavily, exa, searxng, deepseek, ollama, tinyfish, keenable
		Web     struct {
			Results []result `json:"results"`
		} `json:"web"` // brave
		Data json.RawMessage `json:"data"` // firecrawl: {web: […]}, or […] on its v1; jina: […]
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	rs := out.Results
	switch vendor {
	case "brave":
		rs = out.Web.Results
	case "firecrawl":
		var v2 struct {
			Web []result `json:"web"`
		}
		if json.Unmarshal(out.Data, &v2) != nil || v2.Web == nil {
			json.Unmarshal(out.Data, &rs)
		} else {
			rs = v2.Web
		}
	case "jina":
		if len(out.Data) > 0 && string(out.Data) != "null" {
			if err := json.Unmarshal(out.Data, &rs); err != nil {
				return nil, err
			}
		}
	}
	var pages []foundPage
	for _, r := range rs {
		if r.URL == "" {
			continue
		}
		text := r.Content
		for _, t := range []string{r.Summary, r.Text, r.Description, r.Markdown, r.Snippet} {
			if text == "" {
				text = t
			}
		}
		title := searchPlain(r.Title)
		if title == "" {
			title = r.URL
		}
		age := cmp.Or(r.Date, r.PublishedTime, r.PublishedAt)
		pages = append(pages, foundPage{Title: title, URL: r.URL, Text: clipText(searchPlain(text), pageText), Age: age})
	}
	return pages, nil
}

// deepseekQueryMax is the most characters DeepSeek's Search API takes in a
// query; a longer one is turned away with 400.
const deepseekQueryMax = 128

// volcQueryMax is the most characters Doubao Search takes in a query.
const volcQueryMax = 100

// contextDevQueryMax is the most characters Context.dev's Web Search takes
// in a query; a longer one is turned away with 400.
const contextDevQueryMax = 500

// readContextDevSearch reads Context.dev's Web Search reply: results[] of
// url, title and description (its snippet, "" when it has none), each with
// a markdown and a highlights object that are empty unless asked for.
func readContextDevSearch(b []byte) ([]foundPage, error) {
	var out struct {
		Results []struct {
			URL         string `json:"url"`
			Title       string `json:"title"`
			Description string `json:"description"`
		} `json:"results"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	var pages []foundPage
	for _, r := range out.Results {
		if r.URL == "" {
			continue
		}
		title := searchPlain(r.Title)
		if title == "" {
			title = r.URL
		}
		pages = append(pages, foundPage{Title: title, URL: r.URL, Text: clipText(searchPlain(r.Description), pageText)})
	}
	return pages, nil
}

// contextDevMessage is what a Context.dev error says: its message, or the
// list of issues a request it turned away has in its place, each as
// "path: message". Its 401 NOT_FOUND for a key it doesn't know can say only
// that an endpoint wasn't found (docs.context.dev/optimization/
// troubleshooting), so with a key that one says the key is wrong; with
// none, NOT_FOUND is a refusal its message explains (docs.context.dev/
// keyless). "" when the body has no message.
func contextDevMessage(b []byte, status int, keyed bool) string {
	var e struct {
		Code    string          `json:"error_code"`
		Message json.RawMessage `json:"message"`
	}
	if json.Unmarshal(b, &e) != nil || len(e.Message) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(e.Message, &s) == nil {
		switch {
		case !keyed || status != http.StatusUnauthorized:
		case e.Code == "NOT_FOUND":
			return "the API key is wrong or was removed (" + s + ")"
		case e.Code == "DISABLED":
			return "the API key is turned off (" + s + ")"
		}
		return s
	}
	var issues []struct {
		Path    []any  `json:"path"`
		Message string `json:"message"`
	}
	if json.Unmarshal(e.Message, &issues) != nil {
		return ""
	}
	var said []string
	for _, i := range issues {
		var path []string
		for _, p := range i.Path {
			path = append(path, fmt.Sprint(p))
		}
		if len(path) > 0 {
			said = append(said, strings.Join(path, ".")+": "+i.Message)
		} else if i.Message != "" {
			said = append(said, i.Message)
		}
	}
	return strings.Join(said, "; ")
}

// volcSearchError is the status a Doubao Search reply stands for, and its
// error's words: its ResponseMetadata.Error, read by its code, as a key
// turned away (403), out of credit (402) or rate limited (429), or as
// the status it came with; a reply with no error is its own status.
func volcSearchError(b []byte, status int) (int, string) {
	var out struct {
		ResponseMetadata struct {
			Error *struct {
				CodeN   int
				Code    string
				Message string
			}
		}
	}
	if json.Unmarshal(b, &out) != nil || out.ResponseMetadata.Error == nil {
		return status, ""
	}
	e := out.ResponseMetadata.Error
	code := e.CodeN
	if code == 0 {
		code, _ = strconv.Atoi(e.Code)
	}
	msg := strings.TrimSpace(fmt.Sprintf("%d %s", code, e.Message))
	switch code {
	case 10401, 10403, 10409:
		// a key it doesn't know, a service not opened for it, a plan's
		// key that can't search the web this way
		return 403, msg
	case 10406, 10408, 10410, 10412:
		// the free searches spent and none paid for, no plan, a plan
		// spent
		return 402, msg
	case 700429:
		return 429, msg
	}
	if status < 300 {
		status = 502
	}
	return status, msg
}

// readVolcSearch reads Doubao Search's reply: its pages under
// Result.WebResults, each with a Summary (what its docs give a model:
// the page's text about the query) and a short Snippet.
func readVolcSearch(b []byte) ([]foundPage, error) {
	type hit struct {
		Title, Url, Summary, Snippet, PublishTime string
	}
	var out struct {
		Result *struct {
			WebResults []hit
		}
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	if out.Result == nil {
		return nil, errors.New("no Result in it")
	}
	var pages []foundPage
	for _, h := range out.Result.WebResults {
		if h.Url == "" {
			continue
		}
		text := h.Summary
		if strings.TrimSpace(text) == "" {
			text = h.Snippet
		}
		title := searchPlain(h.Title)
		if title == "" {
			title = h.Url
		}
		age := h.PublishTime
		if strings.HasPrefix(age, "1970-01-01") {
			// its time for a page it has none for
			age = ""
		}
		pages = append(pages, foundPage{Title: title, URL: h.Url, Text: clipText(searchPlain(text), pageText), Age: age})
	}
	return pages, nil
}

// wsaCntFor is the Cnt Yuanbao Search is asked for to find n pages: the
// fewest of the 10/20/30/40/50 it takes that covers n.
func wsaCntFor(n int) int { return min(max((n+9)/10*10, 10), 50) }

// wsaSearchError is the status a Yuanbao Search (Tencent Cloud) reply
// stands for, and its error's words. Tencent Cloud answers 200 whenever
// the request was handled (cloud.tencent.com/document/api/1806/121818),
// its error in Response.Error {Code, Message}, so the code decides: one
// about the key or the service not opened for it is a key turned away
// (403), one about an account in arrears (ResourceUnavailable, "请检查账号
// 是否欠费") or a spent quota out of credit (402), a frequency limit
// rate limited (429). Any other code is a plain error.
func wsaSearchError(b []byte, status int) (int, string) {
	var out struct {
		Response struct {
			Error *struct{ Code, Message string }
		}
	}
	if json.Unmarshal(b, &out) != nil || out.Response.Error == nil || out.Response.Error.Code == "" {
		return status, ""
	}
	e := out.Response.Error
	msg := strings.TrimSpace(e.Code + " " + e.Message)
	code, _, _ := strings.Cut(e.Code, ".")
	switch code {
	case "AuthFailure", "UnauthorizedOperation", "ResourceNotFound":
		// a key it doesn't take ("请检查服务密钥 API KEY 是否正确"), or
		// the service not opened ("用户资源未开通")
		return 403, msg
	case "ResourceUnavailable", "LimitExceeded", "ResourceInsufficient":
		return 402, msg
	case "RequestLimitExceeded":
		return 429, msg
	}
	if status < 300 {
		status = 502
	}
	return status, msg
}

// readWSASearch reads Yuanbao Search's reply: Response.Pages, each page
// a JSON object in a string, with its title, url, date, passage (its
// standard summary, in every edition) and content (a summary for the
// query, not in its 极速版).
func readWSASearch(b []byte) ([]foundPage, error) {
	var out struct {
		Response *struct {
			Pages []string
		}
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	if out.Response == nil || out.Response.Pages == nil {
		return nil, errors.New("no Response.Pages in it")
	}
	var pages []foundPage
	for _, s := range out.Response.Pages {
		var h struct {
			Title, URL, Date, Passage, Content string
		}
		if json.Unmarshal([]byte(s), &h) != nil || h.URL == "" {
			continue
		}
		text := h.Passage
		if strings.TrimSpace(searchPlain(text)) == "" || searchPlain(text) == searchPlain(h.Title) {
			// a passage that is only its title says less than its content
			if c := searchPlain(h.Content); c != "" {
				text = h.Content
			}
		}
		title := searchPlain(h.Title)
		if title == "" {
			title = h.URL
		}
		pages = append(pages, foundPage{Title: title, URL: h.URL, Text: clipText(searchPlain(text), pageText), Age: h.Date})
	}
	return pages, nil
}

// firstRunes is s cut to at most n characters, with nothing added.
func firstRunes(s string, n int) string {
	i := 0
	for at := range s {
		if i == n {
			return s[:at]
		}
		i++
	}
	return s
}

// readYouSearch reads You.com's reply, free or keyed alike: its pages
// under results.web, then results.news, each with a description and the
// snippets that matched.
func readYouSearch(b []byte) ([]foundPage, error) {
	type hit struct {
		Title       string   `json:"title"`
		URL         string   `json:"url"`
		Description string   `json:"description"`
		Snippets    []string `json:"snippets"`
		PageAge     string   `json:"page_age"`
	}
	var out struct {
		Results *struct {
			Web  []hit `json:"web"`
			News []hit `json:"news"`
		} `json:"results"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	if out.Results == nil {
		return nil, errors.New("no results in it")
	}
	var pages []foundPage
	for _, h := range append(out.Results.Web, out.Results.News...) {
		if h.URL == "" {
			continue
		}
		text := strings.Join(h.Snippets, " ")
		if text == "" {
			text = h.Description
		}
		title := searchPlain(h.Title)
		if title == "" {
			title = h.URL
		}
		pages = append(pages, foundPage{Title: title, URL: h.URL, Text: clipText(searchPlain(text), pageText), Age: h.PageAge})
	}
	return pages, nil
}

// Match common search markup, not comparisons or type parameters.
var searchTags = lazyre.New(`(?i)</?(?:strong|em|b|i|u|mark|span|code|br|p|div|a|sup|sub|small|s|del|ins|pre|h[1-6]|ul|ol|li|img|blockquote|cite|font)(?:\s+(?:[^<>"']|"[^"]*"|'[^']*')*)?/?>`)

// searchPlain is a search API's text without the tags it marks matches with
// (Brave's <strong>), on one line.
func searchPlain(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(searchTags.ReplaceAllString(s, ""))), " ")
}

// clipText cuts s to at most n bytes, at a rune.
func clipText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}
