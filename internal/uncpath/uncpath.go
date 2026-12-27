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
	"net/netip"
	"os"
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
