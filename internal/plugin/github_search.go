package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/ghtoken"
)

// GitHub's search gives one query 1000 results at most, whatever its
// total_count says. With 1049 repositories tagged, 633 of them with no
// stars, a zero-star repository tagged a moment ago sat past the
// 1000th and never showed (liuarui on plugins#2727). So a query GitHub
// has taggedCap or more for is asked in slices of fewer each: stars:0
// and stars:>0, and a slice still that big cut by when its
// repositories were created, till each slice is under the cap. The
// slices are merged, each repository once, the most starred first.
//
// What one refresh costs: a first page of the whole query, and when
// that says taggedCap or more, every page of each slice, plus a first
// page for each slice that had to be cut again. With 1053 tagged on
// 12-19 (634 with no stars, 419 with some) that is 1+7+5 = 13
// searches, where the one query took 10; a stars:0 slice over the cap
// costs about four more for its cut (1500 of them: 22 in all).
// GitHub lets 10 searches a minute through without a token (30 with
// one), so a page refused for the rate limit waits for its minute,
// when that is within taggedLimitWait, and is asked once more. Pages
// are asked taggedSearchAtOnce at a time.

const (
	// taggedQuery is the search every slice narrows
	taggedQuery = "topic:" + Topic + " archived:false fork:false"
	// taggedCap is the most results GitHub's search gives one query
	taggedCap = 1000
)

var (
	// taggedSearchAtOnce is how many pages of the search are asked at once
	taggedSearchAtOnce = 3
	// taggedLimitWait is the longest a search refused for GitHub's rate
	// limit waits for it to lift before it is asked again
	taggedLimitWait = 65 * time.Second
	// taggedEpoch is the earliest a tagged repository can have been
	// created: GitHub opened in 2008
	taggedEpoch = time.Date(2008, 1, 1, 0, 0, 0, 0, time.UTC)
)

// searchItem is a repository as GitHub's search names it.
type searchItem struct {
	FullName      string    `json:"full_name"`
	HTMLURL       string    `json:"html_url"`
	Description   string    `json:"description"`
	Homepage      string    `json:"homepage"`
	Stars         int       `json:"stargazers_count"`
	DefaultBranch string    `json:"default_branch"`
	Pushed        time.Time `json:"pushed_at"`
	Created       time.Time `json:"created_at"`
	Archived      bool      `json:"archived"`
	Fork          bool      `json:"fork"`
	Owner         struct {
		Login     string `json:"login"`
		AvatarURL string `json:"avatar_url"`
	} `json:"owner"`
	License *struct {
		SPDX string `json:"spdx_id"`
	} `json:"license"`
}

// taggedPartial is the search answering in part: a slice of it didn't
// answer, so the repositories it holds aren't known, and the list keeps
// those the last one had.
type taggedPartial struct{ err error }

func (e *taggedPartial) Error() string {
	return "GitHub's search for " + Topic + " answered in part: " + e.err.Error()
}

func (e *taggedPartial) Unwrap() error { return e.err }

// errTooMany is a slice GitHub has taggedCap or more for that can't be
// cut any finer.
var errTooMany = errors.New("over 1000 repositories in one slice of the search")

// searcher asks the slices of one search.
type searcher struct {
	ctx context.Context
	sem chan struct{}
}

type searchPage struct {
	Total int          `json:"total_count"`
	Items []searchItem `json:"items"`
}

// page is one page of q, most starred first. A page GitHub refused for
// its rate limit is asked once more when the limit lifts within
// taggedLimitWait.
func (s *searcher) page(q string, page int) (searchPage, error) {
	s.sem <- struct{}{}
	defer func() { <-s.sem }()
	v := url.Values{"q": {q}, "sort": {"stars"}, "order": {"desc"},
		"per_page": {strconv.Itoa(taggedPage)}, "page": {strconv.Itoa(page)}}
	u := githubAPI + "/search/repositories?" + v.Encode()
	for try := 0; ; try++ {
		sc, cancel := context.WithTimeout(s.ctx, taggedSearch)
		b, err := fetchJSON(sc, u, 4<<20)
		cancel()
		var lim ghtoken.Limited
		if err != nil && try == 0 && errors.As(err, &lim) && !lim.Until.IsZero() && time.Until(lim.Until) <= taggedLimitWait {
			t := time.NewTimer(max(time.Until(lim.Until), 0) + time.Second)
			select {
			case <-t.C:
				continue
			case <-s.ctx.Done():
				t.Stop()
			}
		}
		if err != nil {
			return searchPage{}, err
		}
		var p searchPage
		if err := json.Unmarshal(b, &p); err != nil {
			return searchPage{}, err
		}
		return p, nil
	}
}

// createdIn is q narrowed to repositories created from lo to hi, both
// included, to the second.
func createdIn(q string, lo, hi time.Time) string {
	const f = "2006-01-02T15:04:05Z"
	return q + " created:" + lo.UTC().Format(f) + ".." + hi.UTC().Format(f)
}

// slice is every repository q finds: its pages when GitHub has fewer
// than taggedCap for it, else its slices'. dated is whether q is cut by
// created already, lo to hi. first is q's first page when it was asked
// already. The error is a page or slice that didn't answer, when what is
// given is only part of q's.
func (s *searcher) slice(q string, dated bool, lo, hi time.Time, first *searchPage) ([]searchItem, error) {
	ask := q
	if dated {
		ask = createdIn(q, lo, hi)
	}
	if first == nil {
		p, err := s.page(ask, 1)
		if err != nil {
			return nil, err
		}
		first = &p
	}
	if first.Total >= taggedCap {
		return s.split(q, dated, lo, hi, first.Items)
	}
	// the first page is there however few it holds
	pages := max(min((first.Total+taggedPage-1)/taggedPage, taggedCap/taggedPage), 1)
	got := make([][]searchItem, pages+1)
	got[1] = first.Items
	errs := make([]error, pages+1)
	var wg sync.WaitGroup
	for n := 2; n <= pages; n++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			p, err := s.page(ask, n)
			got[n], errs[n] = p.Items, err
		}(n)
	}
	wg.Wait()
	var out []searchItem
	for _, l := range got {
		out = append(out, l...)
	}
	return out, errors.Join(errs...)
}

// split asks q's slices, in an order that keeps their results the most
// starred first: by stars, and a slice by stars that is still too big
// by when its repositories were created. stars:0 is asked before
// stars:>0, so a repository starred between the two is in the second.
// seen is q's own first page, kept after the slices' answers for when
// one of them doesn't answer.
func (s *searcher) split(q string, dated bool, lo, hi time.Time, seen []searchItem) ([]searchItem, error) {
	if !dated && !strings.Contains(q, " stars:") {
		none, err0 := s.slice(q+" stars:0", false, lo, hi, nil)
		some, err1 := s.slice(q+" stars:>0", false, lo, hi, nil)
		return append(append(some, none...), seen...), errors.Join(err1, err0)
	}
	type span struct{ lo, hi time.Time }
	var spans []span
	if !dated {
		// from GitHub's start to tomorrow; but what was created before
		// the first page's earliest is a slice of its own, most often
		// empty, so the rest is cut where the repositories are, not
		// halfway through years with none
		lo, hi = taggedEpoch, time.Now().UTC().Add(24*time.Hour).Truncate(time.Second)
		if first, ok := earliest(seen, lo, hi); ok && first.After(lo) {
			spans = append(spans, span{lo, first.Add(-time.Second)})
			lo = first
		}
	}
	if hi.Sub(lo) < 2*time.Second {
		return seen, fmt.Errorf("%w: %s", errTooMany, createdIn(q, lo, hi))
	}
	mid := splitAt(seen, lo, hi)
	spans = append(spans, span{lo, mid}, span{mid.Add(time.Second), hi})
	got := make([][]searchItem, len(spans))
	errs := make([]error, len(spans))
	var wg sync.WaitGroup
	for i, sp := range spans {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i], errs[i] = s.slice(q, true, sp.lo, sp.hi, nil)
		}()
	}
	wg.Wait()
	var out []searchItem
	for _, l := range got {
		out = append(out, l...)
	}
	return append(out, seen...), errors.Join(errs...)
}

// earliest is when the first of seen created from lo to hi was.
func earliest(seen []searchItem, lo, hi time.Time) (time.Time, bool) {
	var at time.Time
	for _, it := range seen {
		if c := it.Created.UTC().Truncate(time.Second); !c.Before(lo) && !c.After(hi) && (at.IsZero() || c.Before(at)) {
			at = c
		}
	}
	return at, !at.IsZero()
}

// splitAt is where a slice created from lo to hi is cut in two, lo to
// the second it gives and the rest: at the median of when the
// repositories of its first page were created, so that the halves hold
// about as many each. The first page is GitHub's pick of the slice, not
// a fair sample of it, so the cut stays within the middle half of the
// span: a page of the slice's oldest moves it a quarter on, never one
// page's worth, and a slice is cut in a few rounds whatever the page.
// Halfway when the page says nothing; never hi, so either half is
// smaller than the slice.
func splitAt(seen []searchItem, lo, hi time.Time) time.Time {
	var at []time.Time
	for _, it := range seen {
		if c := it.Created.UTC().Truncate(time.Second); !c.Before(lo) && !c.After(hi) {
			at = append(at, c)
		}
	}
	q := hi.Sub(lo) / 4
	mid := lo.Add(2 * q)
	if len(at) > 0 {
		sort.Slice(at, func(i, j int) bool { return at[i].Before(at[j]) })
		mid = at[(len(at)-1)/2]
	}
	if from := lo.Add(q); mid.Before(from) {
		mid = from
	}
	if to := hi.Add(-q); mid.After(to) {
		mid = to
	}
	mid = mid.Truncate(time.Second)
	if mid.Before(lo) {
		mid = lo
	}
	if last := hi.Add(-time.Second); mid.After(last) {
		mid = last
	}
	return mid
}

// searchTagged is every repository GitHub's search finds tagged with
// Topic, each once, the most starred first. err is the search not
// answering at all; partial is a slice of it that didn't, when items is
// only part of what is tagged.
func searchTagged(ctx context.Context) (items []searchItem, partial error, err error) {
	s := &searcher{ctx: ctx, sem: make(chan struct{}, taggedSearchAtOnce)}
	first, err := s.page(taggedQuery, 1)
	if err != nil {
		return nil, nil, err
	}
	l, perr := s.slice(taggedQuery, false, time.Time{}, time.Time{}, &first)
	listed := map[string]bool{}
	for _, it := range l {
		// a repository starred between two pages can show on both
		if k := strings.ToLower(it.FullName); !listed[k] {
			listed[k] = true
			items = append(items, it)
		}
	}
	// slices come back each the most starred first; merged, so are they
	if first.Total >= taggedCap || perr != nil {
		sort.SliceStable(items, func(i, j int) bool { return items[i].Stars > items[j].Stars })
	}
	if perr != nil {
		partial = &taggedPartial{perr}
	}
	return items, partial, nil
}
