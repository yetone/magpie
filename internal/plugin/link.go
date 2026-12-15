package plugin

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// A plugin link, magpie://plugin?name=<package or github:owner/repo>, opens
// the window's Plugins page on that plugin's sheet: what it is, who published
// it and its README, with Install for the reader to press. Nothing is
// installed by the link itself. A plugin's own page asks the same of the
// window by magpie.openPlugin(name) (pagebridge.js).

// IsLink is whether link is a magpie://plugin link, well formed or not.
func IsLink(link string) bool {
	u, err := url.Parse(strings.TrimSpace(link))
	return err == nil && strings.EqualFold(u.Scheme, "magpie") && linkAction(u) == "plugin"
}

func linkAction(u *url.URL) string {
	if u.Host != "" {
		return strings.ToLower(u.Host)
	}
	// magpie:plugin?… or magpie:///plugin?…
	return strings.ToLower(strings.Trim(u.Opaque+u.Path, "/"))
}

// ParseLink is the plugin a magpie://plugin link names: an npm package's
// name or github:owner/repo. No version, ref, path, other git host or URL,
// which a link from a web page has no business choosing for the reader.
func ParseLink(link string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || !strings.EqualFold(u.Scheme, "magpie") || linkAction(u) != "plugin" {
		return "", errors.New("not a magpie://plugin link")
	}
	name := u.Query().Get("name")
	if name == "" {
		return "", errors.New("magpie://plugin links name a plugin: magpie://plugin?name=<npm package or github:owner/repo>")
	}
	if !LinkName(name) {
		return "", fmt.Errorf("%q is not an npm package's name or github:owner/repo", name)
	}
	return name, nil
}

// LinkName is whether s is a plugin name a link may open: an npm package's
// name (NPMName) or a GitHub repository (github:owner/repo, GitHubSpec).
func LinkName(s string) bool {
	return NPMName(s) || GitHubSpec(s)
}

// NPMName is whether s is an npm package's name, scoped or not, as
// npm takes a new one: lower case, URL-safe, at most 214 characters.
func NPMName(s string) bool {
	return len(s) <= 214 && pkgName.MatchString(s)
}

var githubSpecRe = lazyre.New(`^github:[A-Za-z0-9][A-Za-z0-9_.-]{0,38}/[A-Za-z0-9_.-]{1,100}$`)

// GitHubSpec is whether s is a github:owner/repo plugin spec, with no ref,
// path traversal or .git suffix.
func GitHubSpec(s string) bool {
	if len(s) > 214 || !githubSpecRe.MatchString(s) {
		return false
	}
	owner, repo, ok := strings.Cut(strings.TrimPrefix(s, "github:"), "/")
	if !ok || strings.Contains(owner, "..") || strings.Contains(repo, "..") {
		return false
	}
	if repo == "." || repo == ".." || strings.HasSuffix(strings.ToLower(repo), ".git") {
		return false
	}
	return true
}
