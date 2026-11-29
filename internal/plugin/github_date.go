package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"sync"
	"time"
)

// githubDates keeps what githubDate found for a spec, a date or none, for
// githubDateTTL: a plugin's details opened again don't ask GitHub again,
// which answers 60 requests an hour without a token (#1942).
var githubDates struct {
	sync.Mutex
	m map[string]githubDated
}

type githubDated struct{ at, asked time.Time }

const githubDateTTL = 30 * time.Minute

// githubDateKept is githubDate, read once a githubDateTTL. A lookup the
// caller gave up on is not kept, so the next one asks again.
func githubDateKept(ctx context.Context, spec string) time.Time {
	key := githubAPI + "\n" + spec
	githubDates.Lock()
	d, ok := githubDates.m[key]
	githubDates.Unlock()
	if ok && time.Since(d.asked) < githubDateTTL {
		return d.at
	}
	at := githubDate(ctx, spec)
	if ctx.Err() == nil {
		githubDates.Lock()
		if githubDates.m == nil {
			githubDates.m = map[string]githubDated{}
		}
		githubDates.m[key] = githubDated{at, time.Now()}
		githubDates.Unlock()
	}
	return at
}

// githubDate prefers a release's publication date, then the tag's own
// date (the commit date for lightweight tags). Failure leaves callers'
// existing dates intact. A pinned ref never borrows another release's date.
func githubDate(ctx context.Context, spec string) time.Time {
	repo, _, ref := gitSource(spec)
	if repo == "" {
		return time.Time{}
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	base := githubAPI + "/repos/" + repo
	read := func(path string, v any) error {
		b, err := fetchJSON(ctx, base+path, 1<<20)
		if err != nil {
			return err
		}
		return json.Unmarshal(b, v)
	}
	var release struct {
		Published time.Time `json:"published_at"`
	}
	path := "/releases/latest"
	if ref != "" {
		path = "/releases/tags/" + url.PathEscape(ref)
	}
	err := read(path, &release)
	if err == nil && !release.Published.IsZero() {
		return release.Published
	}
	if err != nil && !errors.Is(err, errNotFound) {
		return time.Time{}
	}
	if ref == "" {
		var tags []struct {
			Name string `json:"name"`
		}
		if read("/tags?per_page=1", &tags) != nil || len(tags) == 0 {
			return time.Time{}
		}
		ref = tags[0].Name
	}
	var tag struct {
		Object struct {
			Type string `json:"type"`
			SHA  string `json:"sha"`
		} `json:"object"`
	}
	if read("/git/ref/tags/"+url.PathEscape(ref), &tag) != nil {
		return time.Time{}
	}
	// Bound nested annotated tags as well as the total request time.
	for range 5 {
		if !hexSHA.MatchString(tag.Object.SHA) {
			return time.Time{}
		}
		switch tag.Object.Type {
		case "tag":
			var annotated struct {
				Tagger struct {
					Date time.Time `json:"date"`
				} `json:"tagger"`
				Object struct {
					Type string `json:"type"`
					SHA  string `json:"sha"`
				} `json:"object"`
			}
			if read("/git/tags/"+tag.Object.SHA, &annotated) != nil {
				return time.Time{}
			}
			if !annotated.Tagger.Date.IsZero() {
				return annotated.Tagger.Date
			}
			tag.Object = annotated.Object
		case "commit":
			var commit struct {
				Committer struct {
					Date time.Time `json:"date"`
				} `json:"committer"`
			}
			if read("/git/commits/"+tag.Object.SHA, &commit) == nil {
				return commit.Committer.Date
			}
			return time.Time{}
		default:
			return time.Time{}
		}
	}
	return time.Time{}
}
