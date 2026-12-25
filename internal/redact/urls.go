package redact

import (
	"fmt"
	"strings"
)

// urlTexts are the keys of an answer's words, which are words even where
// they start with a URL: the prompt as the vendor revised it, say.
var urlTexts = map[string]bool{"prompt": true, "revised_prompt": true, "text": true, "message": true}

// urlValue says s, under key in an answer of images or videos, is a URL
// (Writer.KeepURLs). It is told by what it is, not by its key: vendors
// name theirs url, video_url, last_frame_url and more. What follows the
// scheme isn't looked at, so a URL with a space in it is one as well.
func urlValue(key, s string) bool {
	if urlTexts[key] {
		return false
	}
	s = strings.TrimSpace(s)
	return len(s) > 7 && strings.EqualFold(s[:7], "http://") || len(s) > 8 && strings.EqualFold(s[:8], "https://")
}

// valueless is the URL u without the values masked before, now or when
// it is read again: u as the vendor wrote it, but where that holds
// something a value would be put back for, spelled so that nothing is.
// An agent told "download it from there" writes the URL into a call of
// its own, and a placeholder in that call is put back as any is. A
// server reads %5F as the _ it is, so the URL still names the same thing.
func valueless(g *given, u string) string {
	has := func(s string) bool {
		out, _ := restoreNoting(g, s, false, nil, nil, false)
		return out != s
	}
	if !has(u) {
		return u
	}
	if t := strings.ReplaceAll(u, "_", "%5F"); !has(t) {
		return t
	}
	// a made-up key in a value's own form (Shape) has no _ to go by:
	// everything past the host is spelled out, and the host too where it
	// is what holds one
	at := strings.Index(u, "://") + len("://")
	if i := strings.IndexAny(u[at:], "/?#"); i >= 0 && !has(u[:at+i]) {
		at += i
	}
	var b strings.Builder
	b.WriteString(u[:at])
	for i := at; i < len(u); i++ {
		switch c := u[i]; {
		case c == '%' && i+2 < len(u): // encoded already
			b.WriteString(u[i : i+3])
			i += 2
		case isWordByte(c) || c == '-':
			fmt.Fprintf(&b, "%%%02X", c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}
