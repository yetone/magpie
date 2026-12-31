// Package uncpath keeps magpie's tools from opening a path on a stranger's
// computer. On Windows, opening \\host\share\x connects to host and signs in
// there: the host is sent the user's name and a hash of their password
// (NTLM) before it says whether x is there. The path a tool is given is
// written by a model, which may have read it on a web page, and the tools
// that only read are ones agents run without asking. An artifact's page
// writes paths as well, in its desktop calls, and nobody is asked before the
// ones that need no permission.
//
// Only Windows opens such a path so; elsewhere nothing is refused.
package uncpath

import (
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// GOOS is the system the paths are opened on; a var for the tests of the
// tools that ask.
var GOOS = runtime.GOOS

// Refusal is why path p, as a model gave it, isn't opened: "" when it may
// be. A drive letter's is (one mapped to a share is the user's own doing),
// and so is WSL's, one on the local network, on the domain the user is
// signed in to and on the computer their home folder is on. The caller
// asks before p is opened, or a link in it followed, in any way.
func Refusal(p string) string {
	if GOOS != "windows" {
		return ""
	}
	return OnWindows(p)
}

// OnWindows is Refusal for a path that a program on Windows may open,
// whatever this one runs on: the browser's, where magpie runs in WSL.
func OnWindows(p string) string {
	return refusal(p, os.Getenv("USERDNSDOMAIN"), homeHost())
}

// AddressOnWindows is OnWindows for an address a browser on Windows may
// open: "" for every one but a file: address that names a computer, which
// the browser opens as the path it stands for (file://host/share is
// \\host\share). It is read as Chrome and Edge read one there, who take a
// computer's name after any number of slashes but three.
func AddressOnWindows(address string) string {
	// tabs and line ends are dropped wherever they are, spaces at the ends
	u := strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, address)
	for {
		u = strings.TrimFunc(u, func(r rune) bool { return r <= ' ' || r == '\ufeff' || unicode.IsSpace(r) })
		rest, source := cutFold(u, "view-source:")
		if !source {
			break
		}
		u = rest
	}
	rest, file := cutFold(u, "file:")
	if !file {
		return ""
	}
	rest = strings.ReplaceAll(rest, `\`, "/")
	name := strings.TrimLeft(rest, "/")
	if len(name) > 1 && letter(name[0]) && (name[1] == ':' || name[1] == '|') && (len(name) == 2 || name[2] == '/') {
		return "" // a drive's
	}
	if len(rest)-len(name) == 3 {
		// a path of this computer's, unless its dots leave //host/share
		if name = pastDots(name); !strings.HasPrefix(name, "/") {
			return ""
		}
		name = strings.TrimLeft(name, "/")
	}
	return OnWindows(`\\` + name)
}

// cutFold is s without prefix, written in any case, and whether it had it.
func cutFold(s, prefix string) (string, bool) {
	if len(s) < len(prefix) || !strings.EqualFold(s[:len(prefix)], prefix) {
		return s, false
	}
	return s[len(prefix):], true
}

// pastDots is an address's path, less its first slash, with its . and ..
// carried out as a browser does: a// keeps its empty name.
func pastDots(p string) string {
	var out []string
	for _, part := range strings.Split(p, "/") {
		switch strings.ReplaceAll(strings.ToLower(part), "%2e", ".") {
		case ".":
		case "..":
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
		default:
			out = append(out, part)
		}
	}
	return strings.Join(out, "/")
}

// Elsewhere is whether p, opened on Windows, leads to another computer than
// this one and those the folders own are on, or is a device path. It is for a
// page's path, which has no business outside its folders whoever is asked:
// where the path is relative or on a drive it says no, and p is judged by its
// name alone. Asked before p is opened, or a link in it followed, in any way.
func Elsewhere(p string, own ...string) bool {
	if GOOS != "windows" {
		return false
	}
	host, network, ok := hostOf(p)
	if !ok || !network {
		return !ok
	}
	return !slices.ContainsFunc(own, func(dir string) bool {
		h, network, ok := hostOf(dir)
		return ok && network && named(h) == named(host)
	})
}

// LedAway is why p isn't opened when a file in the folder from names it (a
// .git file's gitdir, a git folder's commondir): "" when it may be. The
// folder is one someone else may have made and the user only unpacked, so p
// is held to what Refusal is, but for one on the computer from is on. p is
// given as the file has it: cleaned or joined, a path can lose what tells it.
func LedAway(p, from string) string {
	if why := Refusal(p); why != "" && Elsewhere(p, from) {
		return why
	}
	return ""
}

// GitLedAway is LedAway for what git, started in dir, would open to find its
// repository: the folder that the nearest .git names when it is a file, and
// the one that folder shares with other worktrees. "" too for what can't be
// read, which git can't follow either.
func GitLedAway(dir string) string {
	if GOOS != "windows" {
		return ""
	}
	_, _, why := GitFolders(dir)
	return why
}

// GitFolders are the folder git, started in dir, keeps its repository in and
// the one that shares with other worktrees (the same one, mostly), both ""
// where there is none, or why one of them isn't opened.
func GitFolders(dir string) (own, common, why string) {
	for d := filepath.Clean(dir); ; {
		own := filepath.Join(d, ".git")
		fi, err := os.Stat(own)
		if err == nil && !fi.IsDir() {
			to, ok := strings.CutPrefix(line(own), "gitdir: ")
			if !ok {
				return "", "", ""
			}
			if why := LedAway(to, d); why != "" {
				return "", "", why
			}
			if own = to; !filepath.IsAbs(own) {
				own = filepath.Join(d, own)
			}
		}
		if err == nil {
			common := line(filepath.Join(own, "commondir"))
			if why := LedAway(common, d); why != "" {
				return "", "", why
			}
			if common == "" {
				common = own
			} else if !filepath.IsAbs(common) {
				common = filepath.Join(own, common)
			}
			if _, err := os.Lstat(filepath.Join(own, "HEAD")); err == nil || !fi.IsDir() {
				return own, common, ""
			}
			// a .git folder that is no repository: git looks further up
		}
		up := filepath.Dir(d)
		if up == d {
			return "", "", ""
		}
		d = up
	}
}

// line is what the file at path holds, less the line ends it ends in, as git
// reads a .git file and a commondir; "" when it can't be read or is too long
// to be a path.
func line(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 1<<16))
	if err != nil || len(b) == 1<<16 {
		return ""
	}
	return strings.TrimRight(string(b), "\r\n")
}

// named is host as it is compared: WSL's shares have two names.
func named(host string) string {
	if h := strings.ToLower(host); h != "wsl$" {
		return h
	}
	return "wsl.localhost"
}

// homeHost is the computer the user's home folder is on, "" for this one.
func homeHost() string {
	home, _ := os.UserHomeDir()
	host, _, _ := hostOf(home)
	return host
}

func refusal(p, domain, home string) string {
	host, network, ok := hostOf(p)
	switch {
	case !ok:
		return "opens no device path: " + p + " isn't a file on one of this computer's drives. Give the file's path with its drive letter (C:\\…)"
	case !network || near(host, domain, home):
		return ""
	}
	return "opens nothing on " + host + ": Windows would send that computer the user's sign-in. " +
		"Copy the file to this computer, or have the user map the share to a drive letter, and give that path"
}

// hostOf is the computer p names, and whether it names one: a path with a
// drive letter or a relative one doesn't. ok is false for a device path
// (\\.\…, \\?\…, \??\…) that isn't a drive's or a share's: a pipe, or a
// way to a share by another name (\\?\GLOBALROOT\Device\Mup\host\share).
func hostOf(p string) (host string, network, ok bool) {
	p = strings.ReplaceAll(p, "/", `\`)
	rest := strings.TrimLeft(p, `\`)
	slashes := len(p) - len(rest)
	parts := strings.FieldsFunc(rest, func(r rune) bool { return r == '\\' })
	first := ""
	if len(parts) > 0 {
		first = parts[0]
	}
	switch {
	case slashes == 2 && (first == "." || first == "?"), slashes == 1 && first == "??":
		parts = parts[1:]
		// \\.\C:\..\UNC\host is \\.\UNC\host to Windows
		if len(parts) == 0 || slices.ContainsFunc(parts, dots) {
			return "", false, false
		}
		first = parts[0]
		if len(first) == 2 && first[1] == ':' && letter(first[0]) || len(first) > 7 && strings.EqualFold(first[:7], "Volume{") {
			return "", false, true
		}
		if !strings.EqualFold(first, "UNC") || len(parts) < 2 {
			return "", false, false
		}
		return parts[1], true, true
	case slashes < 2:
		return "", false, true
	}
	if len(parts) > 1 && dots(parts[1]) {
		return "", false, false
	}
	return first, true, true
}

// dots is whether part is . or .., as Windows reads it: it drops the
// spaces and dots a name ends in.
func dots(part string) bool { return strings.TrimRight(part, ". ") == "" }

func letter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// lan are the endings of names that are only ever a local network's: no
// public name ends in one.
var lan = []string{".local", ".lan", ".home", ".corp", ".internal", ".intranet", ".localdomain", ".home.arpa"}

// near is whether host is one the user's sign-in may go to: this computer
// (WSL's shares too), one on the local network, their domain's (domain,
// what Windows says they are signed in to) or home. One written in any way
// not known here is not.
func near(host, domain, home string) bool {
	h := strings.ToLower(host)
	switch {
	case h == "":
		return false
	case h == "wsl$", h == "wsl.localhost", home != "" && h == strings.ToLower(home):
		return true
	}
	if ip, err := netip.ParseAddr(h); err == nil {
		return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()
	}
	// a name and nothing else: evil.com@SSL@443 is a web folder's, and a
	// dot can be written as a character that isn't one (evil。com)
	if strings.ContainsFunc(h, func(r rune) bool {
		return !(r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsMark(r))
	}) {
		return false
	}
	if !strings.Contains(h, ".") {
		// an address as one number (\\3232235777, \\0xc0a80101) is no name
		_, err := strconv.ParseUint(h, 0, 64)
		return err != nil
	}
	if d := strings.ToLower(strings.Trim(domain, ".")); strings.Contains(d, ".") && (h == d || strings.HasSuffix(h, "."+d)) {
		return true
	}
	return slices.ContainsFunc(lan, func(end string) bool { return strings.HasSuffix(h, end) && len(h) > len(end) })
}
