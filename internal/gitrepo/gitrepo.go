// Package gitrepo tells which git repository a folder is in, by its remote's
// address, from the files git keeps there: no git process is started. A
// project's memories (internal/memory) and the Usage page's projects are
// keyed by it.
package gitrepo

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/yetone/magpie/internal/provider"
)

// Root is the folder holding the .git git finds from dir, and the folder
// that holds its repository's config (provider.GitAt: a linked worktree's
// common one): "" when dir isn't in a repository. A .git git doesn't take,
// an empty folder say, is passed over as git passes it over; a .git file
// that names no repository ends the walk in none, as git stops there. A
// .git that can't be read ends the walk at its folder, with the error: no
// repository further up is guessed at.
func Root(dir string) (root, common string, err error) {
	for d := dir; ; {
		p := filepath.Join(d, ".git")
		switch git, common, err := provider.GitAt(p); {
		case err != nil:
			return d, p, err
		case git == "no":
			return "", "", nil
		case git == "yes":
			return d, common, nil
		}
		up := filepath.Dir(d)
		if up == d {
			return "", "", nil
		}
		d = up
	}
}

// Origin is the url of [remote "origin"] in a git config file, else of the
// first remote it has; "" with none.
func Origin(config string) (string, error) {
	b, err := provider.GitFile(config)
	if err != nil {
		return "", err
	}
	section, first, origin := "", "", ""
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			section = strings.ToLower(strings.Join(strings.Fields(strings.Trim(line, "[]")), " "))
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || !strings.HasPrefix(section, "remote ") || strings.ToLower(strings.TrimSpace(k)) != "url" {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"`)
		if first == "" {
			first = v
		}
		if section == `remote "origin"` && origin == "" {
			origin = v
		}
	}
	if origin != "" {
		return origin, nil
	}
	if first == "" {
		return "", sc.Err()
	}
	return first, nil
}

// RemoteKey is a git remote's address as a project key, the same for each
// way of writing it: https://github.com/a/b.git, git@github.com:a/b and
// ssh://git@github.com/a/b all are github.com/a/b. "" for a local path.
// Memories are kept under it, so what it answers for an address stays;
// Key is the one for what leaves this computer.
func RemoteKey(u string) string {
	u = strings.TrimSpace(u)
	if u == "" {
		return ""
	}
	if i := strings.Index(u, "://"); i >= 0 {
		scheme := strings.ToLower(u[:i])
		if scheme == "file" {
			return ""
		}
		u = u[i+3:]
		if at := strings.LastIndex(strings.SplitN(u, "/", 2)[0], "@"); at >= 0 {
			u = u[at+1:]
		}
		host, path, _ := strings.Cut(u, "/")
		if h, _, ok := strings.Cut(host, ":"); ok {
			host = h // a port
		}
		u = host + "/" + path
	} else if host, path, ok := strings.Cut(u, ":"); ok && !strings.Contains(host, "/") && len(host) > 1 {
		// scp-like: [user@]host:path (a one-letter host is a Windows drive)
		if at := strings.LastIndex(host, "@"); at >= 0 {
			host = host[at+1:]
		}
		u = host + "/" + strings.TrimPrefix(path, "/")
	} else {
		return ""
	}
	u = strings.TrimSuffix(strings.TrimRight(u, "/"), ".git")
	host, path, _ := strings.Cut(u, "/")
	if host == "" || path == "" {
		return ""
	}
	return strings.ToLower(host) + "/" + path
}

// Name is a key's repository, without the host and owner.
func Name(key string) string {
	key = strings.TrimRight(key, "/")
	return key[strings.LastIndex(key, "/")+1:]
}

// sshPorts are the hosts' own second names, for SSH over the HTTPS port.
var sshPorts = map[string]string{
	"ssh.github.com":       "github.com",
	"altssh.gitlab.com":    "gitlab.com",
	"altssh.bitbucket.org": "bitbucket.org",
}

// Key is a git remote's address as host/owner/repo, fit to leave this
// computer: never a user, a password or a token, nor a path on this
// computer or in someone's home on a server. "" for an address with
// anything in it that isn't plainly a host and a repository's path; it is
// RemoteKey's answer for the rest, but for a host ~/.ssh/config gives
// another name (sshHost), which no other computer knows by that name.
func Key(u string) string {
	u = strings.TrimSpace(u)
	host, path, user, ssh, abs := "", "", "", false, false
	if scheme, rest, ok := strings.Cut(u, "://"); ok {
		switch strings.ToLower(scheme) {
		case "https", "http", "git":
		case "ssh", "git+ssh", "ssh+git":
			ssh = true
		default: // file://, a remote helper's ext::…
			return ""
		}
		host, path, _ = strings.Cut(rest, "/")
		if at := strings.LastIndex(host, "@"); at >= 0 {
			user, host = host[:at], host[at+1:]
		}
		if h, port, ok := strings.Cut(host, ":"); ok {
			if strings.Trim(port, "0123456789") != "" {
				return ""
			}
			host = h
		}
	} else {
		// scp-like: [user@]host:path (a one-letter host is a Windows drive)
		host, path, ok = strings.Cut(u, ":")
		if !ok || len(host) < 2 || strings.ContainsAny(host, `/\`) {
			return ""
		}
		if at := strings.LastIndex(host, "@"); at >= 0 {
			user, host = host[:at], host[at+1:]
		}
		ssh, abs = true, strings.HasPrefix(path, "/")
		path = strings.TrimPrefix(path, "/")
	}
	if ssh {
		host = sshHost(host)
	}
	host = strings.ToLower(host)
	if h := sshPorts[host]; h != "" {
		host = h
	}
	path = strings.TrimSuffix(strings.TrimRight(path, "/"), ".git")
	if !hostOK(host, ssh) || !pathOK(path) || len(host)+len(path) > 300 {
		return ""
	}
	// git@github.com:home/x is an owner called home; a git user's home on
	// a server is only an absolute path's
	if ssh && (user != "git" || abs) && inHome(path) {
		return ""
	}
	return host + "/" + path
}

// hostOK is whether h is a host's name or IPv4 address and nothing more,
// and not this computer's own (localhost, or "file", which file:/srv/x
// reads as). A last part with a dash is no domain's: over SSH it is an
// alias, often with an account in it (github.com-work, github-work).
func hostOK(h string, ssh bool) bool {
	if h == "file" || h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasPrefix(h, "127.") || h == "0.0.0.0" {
		return false
	}
	labels := strings.Split(h, ".")
	if last := labels[len(labels)-1]; strings.Contains(last, "-") && !strings.HasPrefix(last, "xn--") && (ssh || len(labels) > 1) {
		return false
	}
	for _, l := range labels {
		if l == "" || strings.HasPrefix(l, "-") || strings.HasSuffix(l, "-") {
			return false
		}
		for _, r := range l {
			if !('a' <= r && r <= 'z' || '0' <= r && r <= '9' || r == '-' || r == '_') {
				return false
			}
		}
	}
	return true
}

// pathOK is whether p is a repository's path on its host as people name
// them. An @, a :, a ?, a # or a % is where a token or a query can be.
func pathOK(p string) bool {
	for _, s := range strings.Split(p, "/") {
		if s == "" || s == "." || s == ".." {
			return false
		}
		for i, r := range s {
			if !(unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("-_.+", r) || r == '~' && i == 0) {
				return false
			}
		}
	}
	return true
}

// inHome is whether p, on a server signed in to over SSH, is in someone's
// home there, which names them.
func inHome(p string) bool {
	first, _, _ := strings.Cut(p, "/")
	switch strings.ToLower(first) {
	case "home", "users", "root":
		return true
	}
	return strings.HasPrefix(first, "~")
}

// sshHost is the host ~/.ssh/config says name stands for (its Host entry's
// HostName), name itself without one: a second account's
// git@github-work:a/b is github.com's a/b.
func sshHost(name string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return name
	}
	f, err := os.Open(filepath.Join(home, ".ssh", "config"))
	if err != nil {
		return name
	}
	defer f.Close()
	in := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		w := strings.FieldsFunc(sc.Text(), func(r rune) bool { return unicode.IsSpace(r) || r == '=' || r == '"' })
		if len(w) < 2 {
			continue
		}
		switch strings.ToLower(w[0]) {
		case "host":
			in = false
			for _, h := range w[1:] {
				in = in || strings.EqualFold(h, name)
			}
		case "match":
			in = false
		case "hostname":
			if in {
				return strings.ReplaceAll(w[1], "%h", name)
			}
		}
	}
	return name
}
