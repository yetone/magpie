package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/source"
)

// A network that lets github.com through and nothing else (a company's
// allow list: ssharpcc on X) can't reach usemagpie.ai's feed. When the
// default feed fails, the newest release is read from GitHub itself:
// yetone/magpie-releases' API, or, when the API is rate-limited, the
// release page's redirect and the SHA256SUMS beside the files. Nothing
// is configured. The result goes through Release.verify like the feed's,
// and here a release must be signed whatever its version: the feed is the
// only thing that may carry an unsigned old release, and this isn't the
// feed. The files themselves are on github.com (Asset.GitHub), which
// download already takes, with its API route.
//
// The Stable and Daily channels are the site's choice (a release a week,
// a release a day), which GitHub's own release list can't give. The site
// makes the pick and .github/workflows/channels.yml copies it each hour to
// GitHub, as <channel>.json on yetone/magpie's channels branch
// (channelsRepo, channelsRef): on Stable or Daily the release GitHub gives
// is that pick's tag, never the newest (coldin04 on X: GitHub only on
// Daily still asked usemagpie.ai, and couldn't update without it). The
// pick names a version and nothing else; what is installed is held to the
// signature as any other release is.

// releaseRepo is where releases are published.
const releaseRepo = "yetone/magpie-releases"

// feedWait is how long the feed has to answer when GitHub stands behind
// it: a network that drops usemagpie.ai's packets would otherwise hold
// the check for the client's ten minutes. A var for tests.
var feedWait = 20 * time.Second

// siteFeed is the default feed; a var for tests.
var siteFeed = Site + "/api/latest"

// maxSmall bounds SHA256SUMS and its signature.
const maxSmall = 1 << 20

// channelsRepo and channelsRef are where GitHub keeps each channel's pick:
// <channel>.json ({"version": "0.1.5000", "urgent": false}) on that
// branch. Vars for tests.
var (
	channelsRepo = "yetone/magpie"
	channelsRef  = "channels"
)

// fallsBack says whether a failed feed goes on to GitHub: the default
// feed, on every channel, and not an ask already cancelled.
func fallsBack(ctx context.Context) bool {
	return ctx.Err() == nil && Feed() == siteFeed && Source() == ""
}

// githubOnly says whether the release is read from GitHub alone, with no
// try at the feed: Settings' GitHub only, on the default feed, on every
// channel (Stable's and Daily's pick read from GitHub too).
func githubOnly() bool {
	return Feed() == siteFeed && Source() == settings.UpdateSourceGitHub
}

// githubLatest is channel's release as GitHub gives it, verified: the
// newest on every version (""), the pick GitHub keeps on Stable or Daily.
func githubLatest(ctx context.Context, lang, channel string) (*Release, error) {
	want := ""
	if channel != "" {
		v, err := githubPick(ctx, channel)
		if err != nil {
			return nil, err
		}
		want = "v" + v
	}
	return githubRelease(ctx, lang, want)
}

// githubRelease is want's release ("v0.1.5000") as GitHub gives it,
// verified, or the newest when want is "".
func githubRelease(ctx context.Context, lang, want string) (*Release, error) {
	tag, notes, page, files, err := githubTag(ctx, want)
	if err != nil {
		return nil, err
	}
	base := fmt.Sprintf("%s/%s/releases/download/%s/", githubWeb, releaseRepo, tag)
	sums, err := githubFile(ctx, base+"SHA256SUMS", files["SHA256SUMS"].api)
	if err != nil {
		return nil, err
	}
	sig, err := githubFile(ctx, base+"SHA256SUMS.sig", files["SHA256SUMS.sig"].api)
	if err != nil {
		return nil, fmt.Errorf("%s has no signature: %w", tag, err)
	}
	rel := &Release{
		Version: strings.TrimPrefix(tag, "v"),
		Notes:   InLang(notes, lang),
		URL:     page,
		Assets:  map[string]Asset{},
		Signed:  &Signed{Sums: sums, Sig: strings.TrimSpace(sig)},
	}
	if parse(rel.Version) == nil {
		return nil, fmt.Errorf("GitHub's release tag %q is no version", tag)
	}
	// the names come from the signed list; verify() drops any other and
	// gives each file its hash
	for _, line := range strings.Split(sums, "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		name := strings.TrimPrefix(f[1], "*")
		if name == "" || strings.ContainsAny(name, `/\`) || name == "SHA256SUMS" || name == "SHA256SUMS.sig" {
			continue
		}
		u := base + url.PathEscape(name)
		rel.Assets[name] = Asset{URL: u, GitHub: u, API: files[name].api, Size: files[name].size}
	}
	if err := rel.verify(); err != nil {
		return nil, err
	}
	return rel, nil
}

type ghFile struct {
	api  string
	size int64
}

// githubPick is the version GitHub keeps as channel's pick (Stable or
// Daily), read from the API, else from github.com (through the mirror the
// user gave). A pick that can't be read is an error, never the newest
// release: that would hand a week's releases to someone who chose one.
func githubPick(ctx context.Context, channel string) (string, error) {
	name := url.PathEscape(channel) + ".json"
	b, err := githubSmall(ctx,
		smallTry{u: fmt.Sprintf("%s/repos/%s/contents/%s?ref=%s", githubAPI, channelsRepo, name, url.QueryEscape(channelsRef)), accept: "application/vnd.github.raw"},
		smallTry{u: mirrored(mirrorOf(ctx), fmt.Sprintf("%s/%s/raw/%s/%s", githubWeb, channelsRepo, channelsRef, name))})
	if err != nil {
		return "", fmt.Errorf("the %s channel's release on GitHub: %w", channel, err)
	}
	var pick struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal([]byte(b), &pick); err != nil {
		return "", fmt.Errorf("the %s channel's release on GitHub: %w", channel, err)
	}
	v := strings.TrimPrefix(strings.TrimSpace(pick.Version), "v")
	if parse(v) == nil {
		return "", fmt.Errorf("the %s channel's release on GitHub names no version (%q)", channel, pick.Version)
	}
	return v, nil
}

// githubTag is the release's tag, notes, page and the files the API
// lists: want's ("v0.1.5000"), or the newest when want is "". The API is
// asked first; limited or unreachable, want stands as it is, and the
// newest comes from the release page's redirect, the tag alone.
func githubTag(ctx context.Context, want string) (tag, notes, page string, files map[string]ghFile, err error) {
	files = map[string]ghFile{}
	which := "latest"
	if want != "" {
		which = "tags/" + url.PathEscape(want)
	}
	req, err := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s/repos/%s/releases/%s", githubAPI, releaseRepo, which), nil)
	if err != nil {
		return
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	res, aerr := source.Do(client, req)
	if aerr == nil {
		defer res.Body.Close()
		if res.StatusCode == 200 {
			var gh struct {
				Tag    string `json:"tag_name"`
				Body   string `json:"body"`
				Page   string `json:"html_url"`
				Assets []struct {
					Name string `json:"name"`
					URL  string `json:"url"`
					Size int64  `json:"size"`
				} `json:"assets"`
			}
			if derr := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&gh); derr == nil && gh.Tag != "" && (want == "" || gh.Tag == want) {
				for _, a := range gh.Assets {
					if strings.HasPrefix(a.URL, githubAPI+"/") {
						files[a.Name] = ghFile{api: a.URL, size: a.Size}
					}
				}
				return gh.Tag, gh.Body, gh.Page, files, nil
			}
		} else {
			aerr = fmt.Errorf("GitHub's API: %s", res.Status)
		}
	}
	if want != "" {
		// the tag is known: its files are fetched by their github.com
		// address, and their names come from the signed list
		return want, "", fmt.Sprintf("%s/%s/releases/tag/%s", githubWeb, releaseRepo, want), files, nil
	}
	// the release page: /releases/latest redirects to /releases/tag/<tag>
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	pr, err := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s/%s/releases/latest", githubWeb, releaseRepo), nil)
	if err != nil {
		return
	}
	pres, perr := source.Do(&c, pr)
	if perr != nil {
		err = fmt.Errorf("GitHub: %w", errors.Join(aerr, perr))
		return
	}
	defer pres.Body.Close()
	loc, _ := url.Parse(pres.Header.Get("Location"))
	if loc != nil {
		if i := strings.LastIndex(loc.Path, "/releases/tag/"); i >= 0 {
			tag = strings.Trim(loc.Path[i+len("/releases/tag/"):], "/")
		}
	}
	if tag == "" || strings.Contains(tag, "/") {
		tag = ""
		err = fmt.Errorf("GitHub's release page named no release (%s)", pres.Status)
		if aerr != nil {
			err = fmt.Errorf("%w; the API: %v", err, aerr)
		}
		return
	}
	return tag, "", fmt.Sprintf("%s/%s/releases/tag/%s", githubWeb, releaseRepo, tag), files, nil
}

// githubFile reads a small release file from its github.com address (the
// mirror the user gave in front of it), else through the API route when
// that is known. Its bytes are trusted for nothing until the signature
// over them is checked.
func githubFile(ctx context.Context, raw, api string) (string, error) {
	return githubSmall(ctx, smallTry{u: mirrored(mirrorOf(ctx), raw)}, smallTry{u: api, accept: "application/octet-stream"})
}

// smallTry is one address githubSmall asks, with the Accept it asks in
// ("" for none).
type smallTry struct{ u, accept string }

// githubSmall reads a small file from the first of tries that gives it;
// an empty address is passed over.
func githubSmall(ctx context.Context, tries ...smallTry) (string, error) {
	var errs []error
	for _, try := range tries {
		if try.u == "" {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, "GET", try.u, nil)
		if err != nil {
			return "", err
		}
		if try.accept != "" {
			req.Header.Set("Accept", try.accept)
		}
		res, err := source.Do(client, req)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, maxSmall+1))
		res.Body.Close()
		switch {
		case res.StatusCode != 200:
			errs = append(errs, fmt.Errorf("%s: %s", hostOf(try.u), res.Status))
		case err != nil:
			errs = append(errs, err)
		case len(b) > maxSmall:
			errs = append(errs, fmt.Errorf("%s: too large", try.u))
		default:
			return string(b), nil
		}
	}
	return "", errors.Join(errs...)
}
