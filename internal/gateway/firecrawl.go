package gateway

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/lazyre"
)

// magpie's web search in Firecrawl's shape, for an app that searches with
// an API of its own list and takes an address for it (anan_0615 on X:
// DeepTutor asked for another search key, though magpie had a search set
// up). DeepTutor's Firecrawl posts to the address as it is written, so
// magpie's connection gives it this one (internal/agent/deeptutor.go).
//
// It is the web_search tool of magpie's MCP server by another road, and
// held to the same rules: another computer needs a shared magpie and a
// gateway key, a web page is turned away, a key held to some MCP servers
// or tools needs magpie-web-search's web_search among them (a key for
// models only has none), a key's limits hold it (keyLimited), and a call,
// one that failed with why included, is the same row of the request log.
//
// Only the search is answered. scrapeOptions is passed over: a row says
// what the search said of its page, and the page's own text isn't read for
// it (Firecrawl's markdown). So are the fields that narrow a search (tbs,
// categories): magpie's searchers have no such setting in common.

// FirecrawlPath is the root of Firecrawl's API here, FirecrawlSearchPath
// the one request of it magpie answers.
const (
	FirecrawlPath       = "/firecrawl"
	FirecrawlSearchPath = FirecrawlPath + "/v2/search"
)

// searchReportKey holds, for a search that wants what the searcher's model
// said of the pages apart from the pages, the string it is put in
// (searchWith). A search API has no such report: its pages' text is on
// their hits.
type searchReportKey struct{}

// firecrawlPage is a page found, as Firecrawl's search names one.
type firecrawlPage struct {
	URL         string `json:"url"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

// firecrawlSearch answers Firecrawl's search with magpie's.
func (s *Server) firecrawlSearch(w http.ResponseWriter, r *http.Request) {
	if !mcpServes(w, r, "magpie's web search", searchMCPServer) {
		return
	}
	if who := access.Caller(r.Context()); !who.MCPAllows(searchMCPServer, searchMCPTool) {
		firecrawlError(w, http.StatusForbidden, keyMCPToolRefused(who, searchMCPServer, searchMCPTool))
		return
	}
	body, ok := readMCPBody(w, r, 1<<20)
	if !ok {
		return
	}
	var q struct {
		Query   string            `json:"query"`
		Limit   json.RawMessage   `json:"limit"`
		Sources []json.RawMessage `json:"sources"`
	}
	if err := json.Unmarshal(body, &q); err != nil {
		firecrawlError(w, http.StatusBadRequest, "the request isn't a Firecrawl search: "+err.Error())
		return
	}
	if q.Query = strings.TrimSpace(q.Query); q.Query == "" {
		firecrawlError(w, http.StatusBadRequest, "the search needs a query")
		return
	}
	if len(q.Sources) > 0 && !slices.ContainsFunc(q.Sources, firecrawlWeb) {
		firecrawlError(w, http.StatusNotImplemented, "magpie searches web pages only, not Firecrawl's images or news")
		return
	}
	use := &mcpUse{server: searchMCPServer}
	start := time.Now()
	var report string
	ctx := context.WithValue(r.Context(), mcpUseKey{}, use)
	ctx = context.WithValue(ctx, searchReportKey{}, &report)
	count := searchCountArg(q.Limit)
	_, hits, err := s.searchAsked(ctx, r, q.Query, count, nil)
	var pages []firecrawlPage
	if err == nil {
		if count != nil {
			ctx = withSearchCount(ctx, *count)
		}
		if pages = firecrawlPages(hits, report, searchCount(ctx)); len(pages) == 0 {
			err = searchAskedError(errFoundNothing)
		}
	}
	agent, server, prov, model := use.get()
	failed := ""
	if err != nil {
		failed = err.Error()
	}
	logMCPCall(r, agent, server, r.URL.Path, searchMCPTool, prov, model, start, time.Since(start), failed)
	if err != nil {
		// never an empty list: with no search set up, or one that failed,
		// it would read as a web with nothing on the question
		status := http.StatusBadGateway
		if errors.Is(err, errNoSearcher) || errors.Is(err, errSearchOff) {
			status = http.StatusServiceUnavailable
		}
		firecrawlError(w, status, failed)
		return
	}
	for i := range pages {
		// what was masked on the way out is the asker's own (searchMCPRun)
		pages[i] = firecrawlPage{restored(pages[i].URL, false), restored(pages[i].Title, false), restored(pages[i].Description, false)}
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"web": pages}})
}

// firecrawlOther answers the rest of Firecrawl's API: what is asked isn't
// served, which a 404 would tell as a wrong address.
func firecrawlOther(w http.ResponseWriter, r *http.Request) {
	firecrawlError(w, http.StatusNotImplemented, "magpie doesn't support "+r.Method+" "+r.URL.Path+": of Firecrawl's API it answers the search only (POST "+FirecrawlSearchPath+")")
}

// firecrawlError is an error as Firecrawl's API says one.
func firecrawlError(w http.ResponseWriter, status int, why string) {
	writeJSON(w, status, map[string]any{"success": false, "error": why})
}

// firecrawlWeb is whether one of a search's sources, "web" or
// {"type":"web"}, is the web's pages.
func firecrawlWeb(raw json.RawMessage) bool {
	var name string
	var o struct {
		Type string `json:"type"`
	}
	json.Unmarshal(raw, &name)
	json.Unmarshal(raw, &o)
	return cmp.Or(name, o.Type) == "web"
}

// reportURL is an address in a searcher's report; a bracket or
// punctuation after it is cut by reportPages.
var reportURL = lazyre.New(`https?://[^\s<>"'\x60\]}|\\\x{80}-\x{10ffff}]+`)

// reportPages are the pages a searcher's report names, for a searcher that
// says no list of what it found: titled as the report's own markdown link
// is, else by the address.
func reportPages(report string) []Hit {
	var out []Hit
	for _, at := range reportURL.FindAllStringIndex(report, -1) {
		u := strings.TrimRight(report[at[0]:at[1]], ".,;:!?*_")
		for strings.HasSuffix(u, ")") && strings.Count(u, ")") > strings.Count(u, "(") {
			u = strings.TrimRight(strings.TrimSuffix(u, ")"), ".,;:!?*_")
		}
		title := u
		if before, ok := strings.CutSuffix(report[:at[0]], "]("); ok {
			if i := strings.LastIndexAny(before, "[\n"); i >= 0 && before[i] == '[' && strings.TrimSpace(before[i+1:]) != "" {
				title = strings.TrimSpace(before[i+1:])
			}
		}
		out = append(out, Hit{Title: title, URL: u})
	}
	return out
}

// firecrawlPages are the pages of a search, each once and at most most,
// with what the search said of each. A search API said it on the hit. A
// searcher's model said it in its report, whose lines name their pages by
// address: each line goes to the pages it names; one that names none to
// the page named before it in its paragraph, else to the next one there,
// else to the one named last before the paragraph, or the first named
// after it, or the first page when it names none. The pages the report
// names come first, in its order: it is what answers the question. No line
// is left out but one with nothing except a page's title and address, and
// nothing is added to them.
func firecrawlPages(hits []Hit, report string, most int) []firecrawlPage {
	if len(hits) == 0 {
		hits = reportPages(report)
	}
	var pages []firecrawlPage
	at := map[string]int{}
	for _, h := range hits {
		k := pageKey(h.URL)
		if k == "" {
			continue
		}
		i, ok := at[k]
		if !ok {
			i = len(pages)
			at[k] = i
			pages = append(pages, firecrawlPage{URL: h.URL, Title: cmp.Or(strings.TrimSpace(h.Title), h.URL)})
		}
		if pages[i].Description == "" {
			pages[i].Description = strings.TrimSpace(h.Cited)
		}
	}
	if len(pages) == 0 {
		return nil
	}
	if strings.TrimSpace(report) != "" {
		pages = reported(pages, report)
	}
	return pages[:min(len(pages), max(most, 1))]
}

// reported is pages with the report's lines put on the ones they are of,
// those it names first (firecrawlPages).
func reported(pages []firecrawlPage, report string) []firecrawlPage {
	type line struct {
		text string
		para int
		on   []int
	}
	var lines []line
	para := 0
	for _, t := range strings.Split(report, "\n") {
		if strings.TrimSpace(t) == "" {
			para++
			continue
		}
		lines = append(lines, line{strings.TrimRight(t, " \t\r"), para, namedOn(t, pages)})
	}
	// the nearest line that names a page after each, then before
	next := make([]int, len(lines))
	for i, n := len(lines)-1, -1; i >= 0; i-- {
		if len(lines[i].on) > 0 {
			n = i
		}
		next[i] = n
	}
	said := make([][]string, len(pages))
	var order []int
	before := -1
	for i, l := range lines {
		on := l.on
		if len(on) > 0 {
			before = i
		} else {
			switch n := next[i]; {
			case before >= 0 && (lines[before].para == l.para || n < 0 || lines[n].para != l.para):
				on = lines[before].on[len(lines[before].on)-1:]
			case n >= 0:
				on = lines[n].on[:1]
			default:
				on = []int{0}
			}
		}
		for _, p := range on {
			if !slices.Contains(order, p) {
				order = append(order, p)
			}
			if len(l.on) == 0 || !onlyNames(l.text, pages[p]) {
				said[p] = append(said[p], l.text)
			}
		}
	}
	for p := range pages {
		if !slices.Contains(order, p) {
			order = append(order, p)
		}
	}
	out := make([]firecrawlPage, 0, len(pages))
	for _, p := range order {
		page := pages[p]
		text := strings.Join(said[p], "\n")
		// what the searcher quoted of the page, unless the lines have it
		if q := page.Description; text != "" && (q == "" || strings.Contains(text, q)) {
			page.Description = text
		} else if text != "" {
			page.Description = text + "\n" + q
		}
		out = append(out, page)
	}
	return out
}

// namedOn are the pages a line names by their address, in its order.
func namedOn(line string, pages []firecrawlPage) []int {
	type found struct{ page, at int }
	var on []found
	for i, p := range pages {
		if n := urlIn(line, strings.TrimSuffix(p.URL, "/")); n >= 0 {
			on = append(on, found{i, n})
		}
	}
	slices.SortStableFunc(on, func(a, b found) int { return cmp.Compare(a.at, b.at) })
	out := make([]int, len(on))
	for i, f := range on {
		out[i] = f.page
	}
	return out
}

// onlyNames is whether a line has nothing but the page's title and address.
func onlyNames(line string, p firecrawlPage) bool {
	line = strings.ReplaceAll(line, strings.TrimSuffix(p.URL, "/"), "")
	line = strings.ReplaceAll(line, p.Title, "")
	return strings.IndexFunc(line, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) || r == utf8.RuneError }) < 0
}
