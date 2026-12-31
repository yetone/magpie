package gateway

import (
	"bytes"
	"io"

	"golang.org/x/net/html"
)

// An HTML page is anyone's, and an HTML parser writes elements the page
// doesn't have: formatting left open (<b>, <font>, …) is opened again in
// each paragraph after it, as browsers do it, and html.Parse sets no limit.
// <p>, 480 <b>, each with an attribute of its own, and then <p>x over and
// over made 480 elements out of every 4 bytes: 36 KB of page took 590 MB,
// and a page may be webFetchRead long. So html.Parse is given the page as
// pageTags writes it: only what htmlText reads, at most pageMostTags tags,
// and formatting as plain elements, which nothing opens again.

// pageMostTags is how many tags of a page are read, the start and the end
// ones together. What comes after them is left out, as what comes after
// webFetchRead bytes is. The first 5 MiB of the HTML and ECMAScript
// standards, each one page, have some 250,000.
const pageMostTags = 300_000

// pageTree is the tree of the page r holds.
func pageTree(r io.Reader) (*html.Node, error) {
	return html.Parse(&pageTags{z: html.NewTokenizer(r)})
}

// pageTags reads a page's tags and text and writes them again for
// html.Parse. All text is escaped, so whatever the parser takes for a tag
// is one that was counted here.
type pageTags struct {
	z    *html.Tokenizer
	buf  bytes.Buffer
	tags int
	drop bool     // the text to come is a script's, or another's nobody reads
	svg  []string // the <svg> it is in, and what in it holds HTML again
	done bool
}

// pageCode is <code> under a name the parser has no rules for.
const pageCode = "x-code"

// pageFormat is the name the parser is given for the formatting it would
// open again in the next paragraph, "" for any other tag. htmlText reads
// all of it as plain text but <code>, and gives <a> its link; <a> stays,
// the parser never has two open.
func pageFormat(tag string) string {
	switch tag {
	case "b", "big", "em", "font", "i", "nobr", "s", "small", "strike", "strong", "tt", "u":
		return "span"
	case "code":
		return pageCode
	}
	return ""
}

// pageRaw is whether the tokenizer reads what is in tag as text up to its
// end tag, and whether htmlText leaves that text out.
func pageRaw(tag string) (raw, unread bool) {
	switch tag {
	case "script", "style", "iframe", "noscript", "textarea":
		return true, true
	case "title", "xmp", "noembed", "noframes", "plaintext":
		return true, false
	}
	return false, false
}

// pageLeavesSVG is whether tag is HTML that ends an <svg> it is found in.
func pageLeavesSVG(tag string) bool {
	switch tag {
	case "b", "big", "blockquote", "body", "br", "center", "code", "dd", "div", "dl", "dt", "em", "embed",
		"h1", "h2", "h3", "h4", "h5", "h6", "head", "hr", "i", "img", "li", "listing", "menu", "meta", "nobr",
		"ol", "p", "pre", "ruby", "s", "small", "span", "strong", "strike", "sub", "sup", "table", "tt", "u",
		"ul", "var":
		return true
	}
	return false
}

// pageInSVG is whether tag, in an <svg>, holds HTML.
func pageInSVG(tag string) bool {
	return tag == "foreignobject" || tag == "desc" || tag == "title"
}

func (t *pageTags) Read(p []byte) (int, error) {
	for t.buf.Len() == 0 {
		if t.done {
			return 0, io.EOF
		}
		t.next()
	}
	return t.buf.Read(p)
}

// next writes the page's next tag or text, or nothing where it isn't read.
func (t *pageTags) next() {
	switch t.z.Next() {
	case html.ErrorToken:
		t.done = true
	case html.TextToken:
		if !t.drop && len(t.svg) == 0 {
			t.buf.WriteString(html.EscapeString(string(t.z.Text())))
		}
		t.drop = false
	case html.DoctypeToken:
		t.buf.WriteString(t.z.Token().String())
	case html.StartTagToken:
		t.start(false)
	case html.SelfClosingTagToken:
		t.start(true)
	case html.EndTagToken:
		t.end()
	}
}

// count is false once the page has had its tags.
func (t *pageTags) count() bool {
	t.tags++
	t.done = t.done || t.tags > pageMostTags
	return !t.done
}

func (t *pageTags) start(closed bool) {
	b, more := t.z.TagName()
	tag := string(b)
	t.drop = false
	if t.inSVG(tag, closed) {
		return
	}
	raw, unread := pageRaw(tag)
	switch {
	case tag == "textarea":
		// it closes a <select> left open
		if t.count() {
			t.buf.WriteString("<textarea></textarea>")
		}
		t.drop = true
		return
	case unread:
		t.drop = true
		return
	case raw && tag != "title":
		return
	case tag == "frameset":
		// the parser would read nothing after it, a <noframes> without its tag
		// among the rest
		return
	}
	if !t.count() {
		return
	}
	name := tag
	if n := pageFormat(tag); n != "" {
		name, closed = n, false
	}
	t.buf.WriteString("<" + name)
	seen := [4]bool{}
	for more {
		var k, v []byte
		k, v, more = t.z.TagAttr()
		i := -1
		switch string(k) {
		case "hidden":
			i = 0
		case "aria-hidden":
			i = 1
		case "href":
			if tag == "a" {
				i = 2
			}
		case "alt":
			if tag == "img" {
				i = 3
			}
		}
		if i >= 0 && !seen[i] {
			seen[i] = true
			t.buf.WriteString(" " + string(k) + `="` + html.EscapeString(string(v)) + `"`)
		}
	}
	if closed {
		t.buf.WriteByte('/')
	}
	t.buf.WriteByte('>')
}

func (t *pageTags) end() {
	b, _ := t.z.TagName()
	tag := string(b)
	t.drop = false
	if t.outSVG(tag) {
		return
	}
	if raw, _ := pageRaw(tag); raw && tag != "title" {
		return
	}
	if !t.count() {
		return
	}
	if n := pageFormat(tag); n != "" {
		tag = n
	}
	t.buf.WriteString("</" + tag + ">")
}

// inSVG is whether the start tag is a drawing's, which isn't read: an
// <svg>, or something in one.
func (t *pageTags) inSVG(tag string, closed bool) bool {
	for n := len(t.svg); n > 0 && t.svg[n-1] == "svg" && pageLeavesSVG(tag); n-- {
		t.svg = t.svg[:n-1]
	}
	n := len(t.svg)
	if n == 0 && tag != "svg" {
		return false
	}
	drawn := n > 0 && t.svg[n-1] == "svg"
	if drawn {
		// a drawing's <style/> or <title> is a tag as any other
		t.z.NextIsNotRawText()
	}
	if !closed && (tag == "svg" || drawn && pageInSVG(tag)) {
		if n >= pageMostSVG {
			t.done = true
			return true
		}
		t.svg = append(t.svg, tag)
	}
	return true
}

// pageMostSVG is how deep drawings are followed into each other; html.Parse
// itself refuses a page deeper than this.
const pageMostSVG = 512

// outSVG is whether the end tag is a drawing's.
func (t *pageTags) outSVG(tag string) bool {
	n := len(t.svg)
	if n == 0 {
		return false
	}
	if tag == "svg" || pageInSVG(tag) {
		for i := n - 1; i >= 0; i-- {
			if t.svg[i] == tag {
				t.svg = t.svg[:i]
				break
			}
		}
		return true
	}
	if t.svg[n-1] == "svg" && (mdBlock[tag] || tag == "li" || tag == "td" || tag == "th") {
		// what the drawing is in ends, and the drawing with it
		t.svg = t.svg[:0]
		return false
	}
	return true
}
