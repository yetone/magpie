package plugin

import (
	"context"
	"net/url"
	"os"
	"strings"
	"time"
)

// A Discover page's README, from the copy the community repo's `tagged`
// workflow keeps (readmes/<key>.md on its dist branch, passed on by
// usemagpie.ai/api/plugins/readme) before npm or GitHub: npm puts a human
// check in front of some networks and answers a page that isn't the
// package's, so the README never came (River_WLan on X). Where the copy
// isn't there, or doesn't answer in readmeCacheWait, npm and GitHub are
// asked as they were.

// readmeBases is where a README's copy is asked, in order; moved by tests.
// A %s is the package's key (readmeKey), url-escaped as the site wants it.
var readmeBases = []string{
	"https://usemagpie.ai/api/plugins/readme?name=%s",
	"https://raw.githubusercontent.com/magpie-community/plugins/dist/readmes/%s.md",
}

// readmeCacheWait is how long the addresses may take in all: the copy is a
// small file, and a slow one is as good as none beside npm's own 12
// seconds, which npm still needs most of when the copy says nothing.
var readmeCacheWait = 5 * time.Second

// readmeNextAfter is how long an address is asked alone.
var readmeNextAfter = 1500 * time.Millisecond

// readmeKey is what a package is filed under in the copy: its npm name
// ("@scope/name" is the folder @scope's name.md) or "github/owner/repo" for
// one installed from a repository. "" when the spec is neither.
func readmeKey(spec string) string {
	if repo := githubRepo(spec); repo != "" && strings.HasPrefix(spec, "github:") {
		return "github/" + repo
	}
	if pkgName.MatchString(spec) {
		return spec
	}
	return ""
}

// cachedReadme is the README the workflow kept for spec, false when it has
// none (or isn't asked: MAGPIE_PLUGIN_CATALOG=off keeps to the vendors).
// The next address is asked once the one before it has none or has said
// nothing for readmeNextAfter, and the first one with the README is heard:
// one after the other, two that hang took 10 of the page's 12 seconds and
// left npm 2.
func cachedReadme(ctx context.Context, spec string) (string, bool) {
	key := readmeKey(spec)
	if key == "" || os.Getenv("MAGPIE_PLUGIN_CATALOG") == "off" {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, readmeCacheWait)
	defer cancel()
	got := make(chan string, len(readmeBases)) // "": it has none
	ask := func(base string) {
		arg := key
		if strings.Contains(base, "?") {
			arg = url.QueryEscape(key)
		}
		b, err := fetchJSON(ctx, strings.Replace(base, "%s", arg, 1), 256<<10)
		if s := strings.TrimSpace(string(b)); err != nil || s == "" || looksLikeHTML(s) {
			b = nil
		}
		got <- string(b)
	}
	next := time.NewTimer(0)
	defer next.Stop()
	for asked, none := 0, 0; none < len(readmeBases); {
		select {
		case <-next.C:
			if asked < len(readmeBases) {
				go ask(readmeBases[asked])
				asked++
				next.Reset(readmeNextAfter)
			}
		case s := <-got:
			if s != "" {
				return s, true
			}
			none++
			next.Reset(0)
		case <-ctx.Done():
			return "", false
		}
	}
	return "", false
}

// looksLikeHTML is a page standing in for the file: a captive portal's or a
// human check's, never a README the workflow wrote.
func looksLikeHTML(s string) bool {
	l := strings.ToLower(s[:min(len(s), 256)])
	return strings.HasPrefix(l, "<!doctype") || strings.HasPrefix(l, "<html")
}
