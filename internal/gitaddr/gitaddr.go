// Package gitaddr reads the user part of a git address, so what magpie
// keeps of one (the library's library.json, the plugin host's
// plugins.json and bun's package.json) never holds a token typed as its
// user name (#8178, #8194).
package gitaddr

import "strings"

// strippable are the schemes whose user part is left out: http(s), and
// the git+http(s) bun and npm take. An SSH address keeps its user, as
// that is who it signs in as, and git://, file:// and the rest carry
// none that is a secret.
var strippable = map[string]bool{"http": true, "https": true, "git+http": true, "git+https": true}

// WithoutUser is addr without the user part of an http(s) address, the
// rest as written: https://ghp_…@host/group/repo is https://host/group/repo,
// git+https://ghp_…@host/x.git#v1 is git+https://host/x.git#v1, and
// ghp_…@host/group/repo typed without https:// is host/group/repo. A
// password goes with the user (HasPassword tells a caller that refuses
// one). git's credential helper signs in without either. An SSH address
// (ssh://git@…, git@host:path) keeps its user, and anything else is given
// back as it is.
func WithoutUser(addr string) string {
	i := strings.Index(addr, "://")
	if i < 0 {
		host, rest, ok := strings.Cut(addr, "/")
		if at := strings.LastIndex(host, "@"); ok && at >= 0 && !strings.ContainsAny(host, ":\\") && strings.Contains(host[at+1:], ".") {
			return host[at+1:] + "/" + rest
		}
		return addr
	}
	if !strippable[strings.ToLower(addr[:i])] {
		return addr
	}
	auth := addr[i+3:]
	end := strings.IndexAny(auth, "/?#")
	if end < 0 {
		end = len(auth)
	}
	at := strings.LastIndex(auth[:end], "@")
	if at < 0 {
		return addr
	}
	return addr[:i+3] + auth[at+1:]
}

// HasPassword is whether addr is an http(s) address with a password in
// its user part (https://me:ghp_…@host/…), which a caller refuses rather
// than leaves out: one typed with a password was meant to sign in with.
func HasPassword(addr string) bool {
	i := strings.Index(addr, "://")
	if i < 0 || !strippable[strings.ToLower(addr[:i])] {
		return false
	}
	auth := addr[i+3:]
	end := strings.IndexAny(auth, "/?#")
	if end < 0 {
		end = len(auth)
	}
	at := strings.LastIndex(auth[:end], "@")
	return at >= 0 && strings.Contains(auth[:at], ":")
}
